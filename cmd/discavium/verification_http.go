package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

// 显式选定的位置及版本；不接受路径、不自动遍历整个存储。
func registerVerificationRoutes(mux *http.ServeMux, s *archive.Store, serviceCtx context.Context) {
	mux.HandleFunc("GET /api/files/copy-comparison", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		left, le := strconv.ParseInt(q.Get("left"), 10, 64)
		right, re := strconv.ParseInt(q.Get("right"), 10, 64)
		if le != nil || re != nil || len(q) != 2 || len(q["left"]) != 1 || len(q["right"]) != 1 || left <= 0 || right <= 0 {
			http.Error(w, "校验证据选择无效", http.StatusBadRequest)
			return
		}
		out, err := s.CompareVerifiedCopies(r.Context(), left, right)
		switch {
		case errors.Is(err, archive.ErrInvalidReleaseData):
			http.Error(w, "请选择不同位置的校验证据", http.StatusBadRequest)
		case errors.Is(err, sql.ErrNoRows):
			http.Error(w, "校验证据不存在", http.StatusNotFound)
		case err != nil:
			http.Error(w, "校验证据对照未完成", http.StatusConflict)
		default:
			writeJSON(w, out)
		}
	})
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
