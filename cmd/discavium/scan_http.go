package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

// 新授权根及已登记根均复用 CLI 的只读扫描和持久任务栅栏。
// 本服务只有一个 Web 扫描执行槽，不创建无界队列或独立后台调度器。
func registerScanRoutes(mux *http.ServeMux, s *archive.Store, serviceCtx context.Context) {
	slot := make(chan struct{}, 1)
	runScan := func(w http.ResponseWriter, r *http.Request, registered bool, scan func(context.Context) (archive.ScanResult, error)) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(serviceCtx, cancel)
		defer stop()
		if ctx.Err() != nil || serviceCtx.Err() != nil {
			http.Error(w, "服务正在停止", http.StatusServiceUnavailable)
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			http.Error(w, "已有本机 Web 扫描，请完成后重试", http.StatusConflict)
			return
		}
		// 真实曲库扫描可能超过普通 HTTP 响应期限；仅此显式操作放开写期限。
		// 客户端断开或服务停止取消上下文，文件系统阻塞仍可能延迟返回。
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		result, err := scan(ctx)
		if registered && errors.Is(err, sql.ErrNoRows) && result.ScanID == 0 {
			http.Error(w, "登记存储不存在", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Warn("扫描未完成", "storage_id", result.StorageID, "scan_id", result.ScanID, "error_type", logErrorType(err))
			if !registered && result.ScanID == 0 {
				http.Error(w, "授权根登记未完成；请核查目录、身份、重叠边界及现有扫描状态", http.StatusConflict)
				return
			}
		}
		// HTTP 200 表示取得本次执行结果，不表示扫描成功。保留部分观察计数。
		writeJSON(w, map[string]any{"ok": err == nil && result.State == "complete", "result": result})
	}
	mux.HandleFunc("POST /api/storages/scan", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Path       string `json:"path"`
			Authorized bool   `json:"authorized"`
			Full       bool   `json:"full"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || !req.Authorized || len(req.Path) > 4096 || !filepath.IsAbs(req.Path) {
			http.Error(w, "必须明确授权一个绝对目录路径", http.StatusBadRequest)
			return
		}
		runScan(w, r, false, func(ctx context.Context) (archive.ScanResult, error) {
			return s.Scan(ctx, req.Path, req.Full)
		})
	})
	mux.HandleFunc("POST /api/storages/{id}/scan", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Full bool `json:"full"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			http.Error(w, "扫描参数无效", http.StatusBadRequest)
			return
		}
		runScan(w, r, true, func(ctx context.Context) (archive.ScanResult, error) {
			return s.ScanRegistered(ctx, id, req.Full)
		})
	})
	mux.HandleFunc("POST /api/scans/{id}/abandon", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct{}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			http.Error(w, "终止参数无效", http.StatusBadRequest)
			return
		}
		if err := s.AbandonScan(r.Context(), id); err != nil {
			// 旧任务可能已结束，必须重新读取状态，不覆盖后续任务。
			slog.Warn("扫描终止未确认", "scan_id", id, "error_type", logErrorType(err))
			http.Error(w, "未能终止该运行中任务，请重新读取状态", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
