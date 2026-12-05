package main

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

// 任意 OS/SQLite 错误正文可能含私有路径、元数据或值；普通结构化日志只记录类型。
// 操作者本机 CLI/具体对象详情仍保留必要错误证据，分享前须另行检查。
func logErrorType(err error) string { return fmt.Sprintf("%T", err) }

func registerSystemRoutes(mux *http.ServeMux, s *archive.Store, mount *virtualmount.Manager, port int) {
	started := time.Now()
	mux.HandleFunc("GET /api/system/diagnostics", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		db, err := s.DatabaseDiagnostics(ctx)
		var database *archive.DatabaseDiagnostics
		if err == nil {
			database = &db
		}
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		writeJSON(w, map[string]any{
			"service":  map[string]any{"status": "ok", "port": port, "loopback_only": true, "uptime_seconds": int64(time.Since(started).Seconds()), "go_version": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH},
			"database": database, "database_available": err == nil,
			"mount":    mount.Diagnostics(), "virtual_config": s.VirtualConfig(),
			"limits":   map[string]int{"snapshot_releases": archive.MaxVirtualSnapshotReleases, "snapshot_tracks": archive.MaxVirtualSnapshotTracks, "snapshot_preparations": 1},
			"runtime":  map[string]any{"heap_alloc_bytes": mem.HeapAlloc, "go_sys_bytes": mem.Sys, "goroutines": runtime.NumGoroutine(), "gomaxprocs": runtime.GOMAXPROCS(0)},
		})
	})
}
