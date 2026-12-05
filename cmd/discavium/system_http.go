package main

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

// 任意 OS/SQLite 错误正文可能含私有路径、元数据或值；普通结构化日志只记录类型。
// 操作者本机 CLI/具体对象详情仍保留必要错误证据，分享前须另行检查。
func logErrorType(err error) string { return fmt.Sprintf("%T", err) }

func registerSystemRoutes(mux *http.ServeMux, s *archive.Store, mount *virtualmount.Manager, port int) {
	started := time.Now()
	// 仅校验启动参数草稿，不保存、不重启、不改变现有快照。
	mux.HandleFunc("POST /api/system/config/validate", func(w http.ResponseWriter, r *http.Request) {
		var draft *struct {
			Port    int                   `json:"port"`
			Virtual archive.VirtualConfig `json:"virtual_config"`
		}
		if !decodeManagementJSON(w, r, &draft) {
			return
		}
		if draft == nil || draft.Port < 1 || draft.Port > 65535 {
			http.Error(w, "启动端口无效", http.StatusBadRequest)
			return
		}
		if err := draft.Virtual.Validate(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		v := draft.Virtual
		writeJSON(w, map[string]any{
			"restart_required": draft.Port != port || v != s.VirtualConfig(),
			"args":             []string{"-port", strconv.Itoa(draft.Port), "-virtual-handles", strconv.Itoa(v.MaxHandles), "-virtual-image-mib", strconv.Itoa(v.ImageMiB), "-virtual-header-mib", strconv.Itoa(v.HeaderMiB), "-virtual-builders", strconv.Itoa(v.Builders), "-virtual-naming", v.Naming},
		})
	})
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
		build := currentBuildVersion()
		writeJSON(w, map[string]any{
			"build":    build,
			"service":  map[string]any{"status": "ok", "port": port, "loopback_only": true, "uptime_seconds": int64(time.Since(started).Seconds()), "go_version": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH},
			"database": database, "database_available": err == nil,
			"mount": mount.Diagnostics(), "virtual_config": s.VirtualConfig(),
			"limits":  map[string]int{"snapshot_releases": archive.MaxVirtualSnapshotReleases, "snapshot_tracks": archive.MaxVirtualSnapshotTracks, "snapshot_preparations": 1},
			"runtime": map[string]any{"heap_alloc_bytes": mem.HeapAlloc, "go_sys_bytes": mem.Sys, "goroutines": runtime.NumGoroutine(), "gomaxprocs": runtime.GOMAXPROCS(0)},
		})
	})
}
