package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

// 显式选定的位置及版本；不接受路径、不自动遍历整个存储。
func registerVerificationRoutes(mux *http.ServeMux, s *archive.Store, serviceCtx context.Context) {
	mux.HandleFunc("POST /api/files/verify-batch", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Targets []archive.VerificationTarget `json:"targets"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			http.Error(w, "校验参数无效", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(serviceCtx, cancel)
		defer stop()
		if serviceCtx.Err() != nil {
			http.Error(w, "服务正在停止", http.StatusServiceUnavailable)
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		out, err := s.VerifyBatch(ctx, req.Targets)
		switch {
		case errors.Is(err, archive.ErrInvalidVerificationBatch):
			http.Error(w, "校验集合无效", http.StatusBadRequest)
		case errors.Is(err, archive.ErrVerificationBusy):
			http.Error(w, "已有校验正在执行", http.StatusConflict)
		case err != nil:
			http.Error(w, "校验未完成", http.StatusConflict)
		default:
			writeJSON(w, out)
		}
	})
}
