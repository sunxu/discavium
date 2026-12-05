package main

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/archive"
)

func registerArchiveRoutes(mux *http.ServeMux, s *archive.Store) {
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
