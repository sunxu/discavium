package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

const backupAPI = "/api/system/backups"

// 同一服务只运行一个备份、验证或恢复；不建立后台队列。
// 大库超过本机 Web 工作预算可用已有 CLI，取消沿用备份核心的清理行为。
func registerBackupRoutes(mux *http.ServeMux, s *archive.Store, service context.Context) {
	var gate sync.Mutex
	work := func(next func(http.ResponseWriter, *http.Request, context.Context)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !gate.TryLock() {
				http.Error(w, "已有备份操作，请核查结果后重试", http.StatusConflict)
				return
			}
			defer gate.Unlock()
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
			defer cancel()
			stop := context.AfterFunc(service, cancel)
			defer stop()
			deadline, _ := ctx.Deadline()
			_ = http.NewResponseController(w).SetWriteDeadline(deadline.Add(5 * time.Second))
			next(w, r, ctx)
		}
	}
	fail := func(w http.ResponseWriter, err error) {
		slog.Error("备份操作失败", "error_type", logErrorType(err))
		switch {
		case errors.Is(err, archive.ErrInvalidReleaseData):
			http.Error(w, "备份名称或参数无效", http.StatusBadRequest)
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			http.Error(w, "操作取消或超时，请核查目录再重试", http.StatusRequestTimeout)
		default:
			http.Error(w, "备份操作未通过，请检查备份完整性、目录身份、旧挂载状态及空间；可用本机 CLI 查看具体错误", http.StatusConflict)
		}
	}
	type receipt struct {
		Name      string                 `json:"name"`
		Directory string                 `json:"directory"`
		Manifest  archive.BackupManifest `json:"manifest"`
	}
	mux.HandleFunc("GET "+backupAPI, func(w http.ResponseWriter, r *http.Request) {
		items, err := s.LocalBackups(r.Context(), r.URL.Query().Get("after"), 100)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, items)
	})
	mux.HandleFunc("GET "+backupAPI+"/inventory", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.LocalBackupInventory(r.Context(), r.URL.Query().Get("after"), 100)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, items)
	})
	mux.HandleFunc("POST "+backupAPI, work(func(w http.ResponseWriter, r *http.Request, ctx context.Context) {
		var request *struct{}
		if !decodeManagementJSON(w, r, &request) {
			return
		}
		if request == nil {
			fail(w, archive.ErrInvalidReleaseData)
			return
		}
		dir, manifest, err := s.CreateBackup(ctx)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, receipt{filepath.Base(dir), dir, manifest})
	}))
	mux.HandleFunc("POST "+backupAPI+"/verify", work(func(w http.ResponseWriter, r *http.Request, ctx context.Context) {
		var request *struct {
			Name string `json:"name"`
		}
		if !decodeManagementJSON(w, r, &request) {
			return
		}
		if request == nil {
			fail(w, archive.ErrInvalidReleaseData)
			return
		}
		dir, manifest, err := s.VerifyLocalBackup(ctx, request.Name)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, receipt{request.Name, dir, manifest})
	}))
	mux.HandleFunc("POST "+backupAPI+"/restore", work(func(w http.ResponseWriter, r *http.Request, ctx context.Context) {
		var request *struct {
			Name           string `json:"name"`
			ExpectedSHA256 string `json:"expected_sha256"`
		}
		if !decodeManagementJSON(w, r, &request) {
			return
		}
		if request == nil {
			fail(w, archive.ErrInvalidReleaseData)
			return
		}
		dir, err := s.RestoreLocalBackup(ctx, request.Name, request.ExpectedSHA256)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]string{"restored_data_dir": dir})
	}))
}
