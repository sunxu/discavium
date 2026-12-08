package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

// 显式选定的位置及版本；不接受路径、不自动遍历整个存储。
func registerVerificationRoutes(mux *http.ServeMux, s *archive.Store, serviceCtx context.Context) {
	mux.HandleFunc("GET /api/files/review", func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["state"]) != 1 || (q.Get("state") != "no_baseline" && q.Get("state") != "observation_attention") {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		for key, values := range q {
			if (key != "state" && key != "after" && key != "limit") || len(values) != 1 || values[0] == "" {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Entry, error) {
			return s.ListFileReview(ctx, q.Get("state"), after, limit)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/files/copy-candidates", func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		id, idErr := strconv.ParseInt(q.Get("verification_id"), 10, 64)
		if err != nil || idErr != nil || id <= 0 || len(q["verification_id"]) != 1 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		for key, values := range q {
			if (key != "verification_id" && key != "after" && key != "limit") || len(values) != 1 || values[0] == "" {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.VerifiedCopyCandidate, error) {
			return s.ListVerifiedCopyCandidates(ctx, id, after, limit)
		}, func(err error) { managementError(w, err) })
	})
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
	mux.HandleFunc("GET /api/copy-confirmations", func(w http.ResponseWriter, r *http.Request) {
		servePageWithError(w, r, s.CopyConfirmations, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("POST /api/copy-confirmations", func(w http.ResponseWriter, r *http.Request) {
		var in *archive.ReviewedCopyConfirmation
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		if in == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmVerifiedCopies(r.Context(), *in)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/copy-confirmations/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.CopyConfirmationStatus(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("DELETE /api/copy-confirmations/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if err := s.EndCopyConfirmation(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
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
