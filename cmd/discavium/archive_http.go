package main

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/archive"
)

func registerArchiveRoutes(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("GET /api/archives/browse", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.GroupBrowsePage)
	})
	mux.HandleFunc("GET /api/archives/{id}/browse", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.GroupBrowseDetail(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	registerChildList(mux, "/api/archives/{id}/related-releases", s.GroupRelatedReleases)
	mux.HandleFunc("GET /api/archives/pending", func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		if kind != "unidentified" && kind != "additional_source" {
			http.Error(w, "待审核档案分类无效", http.StatusBadRequest)
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Group, error) {
			return s.PendingGroups(ctx, kind, after, limit)
		})
	})
	mux.HandleFunc("GET /api/archives/{id}/member-evidence", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.MemberEvidence, error) {
			return s.MemberEvidencePage(ctx, id, after, limit)
		})
	})
	mux.HandleFunc("GET /api/archives/ungrouped-files", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var storageID int64
		dir := q.Get("dir")
		if q.Has("storage_id") || q.Has("dir") {
			id, err := strconv.ParseInt(q.Get("storage_id"), 10, 64)
			if err != nil || id <= 0 || !fs.ValidPath(dir) {
				http.Error(w, "storage_id 或 dir 无效", http.StatusBadRequest)
				return
			}
			storageID = id
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Entry, error) {
			return s.ListUngrouped(ctx, storageID, dir, after, limit)
		})
	})
	mux.HandleFunc("GET /api/archives/ungrouped-candidates", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := strconv.ParseInt(q.Get("storage_id"), 10, 64)
		if err != nil || id <= 0 || !fs.ValidPath(q.Get("dir")) {
			http.Error(w, "storage_id 或 dir 无效", http.StatusBadRequest)
			return
		}
		rows, err := s.ArchiveCandidates(r.Context(), id, q.Get("dir"))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, rows)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-preview", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Sources []archive.UngroupedSource `json:"sources"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			http.Error(w, "预览参数无效", http.StatusBadRequest)
			return
		}
		rows, err := s.UngroupedSuggestions(r.Context(), req.Sources)
		if err != nil {
			managementError(w, err)
			return
		}
		// Display-only duration evidence. Keep UngroupedEvidence's canonical JSON
		// unchanged: the local confirmation digest still uses the original contract.
		type previewRow struct {
			archive.UngroupedEvidence
			SampleRate   uint32 `json:"sample_rate,omitempty"`
			TotalSamples uint64 `json:"total_samples,omitempty"`
		}
		out := make([]previewRow, 0, len(rows))
		for _, row := range rows {
			out = append(out, previewRow{UngroupedEvidence: row, SampleRate: row.SampleRate, TotalSamples: row.TotalSamples})
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-local-candidates", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Sources    []archive.UngroupedSource `json:"sources"`
			Conditions archive.ReleaseQuery      `json:"conditions"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		result, err := s.UngroupedLocalCandidates(r.Context(), req.Sources, req.Conditions)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-cover-candidates", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Sources []archive.UngroupedSource `json:"sources"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		result, err := s.ListUngroupedCovers(ctx, req.Sources)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-cover-preview", func(w http.ResponseWriter, r *http.Request) {
		var req *archive.UngroupedCoverSelection
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		image, body, err := s.PreviewUngroupedCover(r.Context(), *req)
		if err != nil {
			managementError(w, err)
			return
		}
		w.Header().Set("Content-Type", image.MIME)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Cover-SHA256", image.SHA256)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-confirm", func(w http.ResponseWriter, r *http.Request) {
		var req *archive.ReviewedArchive
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			http.Error(w, "确认参数无效", http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		if req.CUE != nil {
			var cancel context.CancelFunc
			ctx, cancel = mountContext(w, r)
			defer cancel()
		}
		receipt, err := s.ConfirmUngroupedArchive(ctx, *req)
		if err != nil {
			if req.CUE != nil {
				cueHTTPError(w, err)
				return
			}
			managementError(w, err)
			return
		}
		writeJSON(w, receipt)
	})
	mux.HandleFunc("POST /api/archives", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Name string `json:"name"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || strings.TrimSpace(req.Name) == "" || len(strings.TrimSpace(req.Name)) > 4096 {
			http.Error(w, "档案名称无效", http.StatusBadRequest)
			return
		}
		group, err := s.CreateGroup(r.Context(), req.Name)
		if err != nil {
			managementError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, group)
	})
	mux.HandleFunc("POST /api/archives/{id}/members", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			FileIDs []int64 `json:"original_file_ids"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || len(req.FileIDs) == 0 || len(req.FileIDs) > 500 {
			http.Error(w, "必须明确选择1至500个原始文件", http.StatusBadRequest)
			return
		}
		for _, fileID := range req.FileIDs {
			if fileID <= 0 {
				http.Error(w, "原始文件ID无效", http.StatusBadRequest)
				return
			}
		}
		if err := s.AddMembers(r.Context(), id, req.FileIDs); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/archives/{id}/members/{member}/end", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		memberID, err := strconv.ParseInt(r.PathValue("member"), 10, 64)
		if err != nil || memberID <= 0 {
			http.Error(w, "成员ID无效", http.StatusBadRequest)
			return
		}
		var req *struct{}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			http.Error(w, "解除参数无效", http.StatusBadRequest)
			return
		}
		if err := s.EndMember(r.Context(), id, memberID); err != nil {
			slog.Warn("档案成员解除未确认", "error_type", logErrorType(err))
			http.Error(w, "未能解除指定关系，请重新读取成员状态", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
