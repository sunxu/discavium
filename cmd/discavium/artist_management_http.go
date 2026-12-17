package main

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/archive"
)

func registerArtistManagementRoutes(mux *http.ServeMux, s *archive.Store) {
	registerCollectionTargetRoutes(mux, s)
	mux.HandleFunc("GET /api/collection-scope/profiles", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.CollectionScopeProfiles(r.Context())
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/collection-scope/profiles", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name  string    `json:"name"`
			Types *[]string `json:"types"`
		}
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		if in.Types == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.CreateCollectionScopeProfile(r.Context(), in.Name, *in.Types)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("PUT /api/collection-scope/default", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ProfileID         int64 `json:"profile_id"`
			ExpectedDefaultID int64 `json:"expected_default_id"`
		}
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		if err := s.SetDefaultCollectionScopeProfile(r.Context(), in.ProfileID, in.ExpectedDefaultID); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/collection-scope/profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if err := s.DeleteCollectionScopeProfile(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/collection-scope/preview", func(w http.ResponseWriter, r *http.Request) {
		var in archive.CollectionScopeChange
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		out, err := s.PreviewCollectionScopeChange(r.Context(), in)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/collection-scope/confirm", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Change      archive.CollectionScopeChange `json:"change"`
			EvidenceKey string                        `json:"evidence_key"`
			RequestKey  string                        `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		out, err := s.ConfirmCollectionScopeChange(r.Context(), in.Change, in.EvidenceKey, in.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/artist-management/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.ArtistManagement(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/artist-management/local", func(w http.ResponseWriter, r *http.Request) {
		var in archive.LocalManagedArtistRequest
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		out, err := s.CreateLocalManagedArtist(r.Context(), in)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
}

// 这些入口只新增未关联原件的资料或操作共享配置指针，不修改已有音频依赖。
func isCollectionMetadataOnlyWrite(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost:
		const evidencePrefix = "/api/releases/"
		const reopenSuffix = "/collection-evidence/reopen"
		if strings.HasPrefix(r.URL.Path, evidencePrefix) && strings.HasSuffix(r.URL.Path, reopenSuffix) {
			id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, evidencePrefix), reopenSuffix), 10, 64)
			return err == nil && id > 0
		}
		switch r.URL.Path {
		case "/api/artist-management/profile-preview", "/api/artist-management/local", "/api/musicbrainz/artist-confirm", "/api/musicbrainz/artist-directory-confirm", "/api/collection-scope/profiles", "/api/collection-scope/preview", "/api/collection-scope/confirm", "/api/collection-targets/preview", "/api/collection-targets/confirm", "/api/collection-group-candidates/preview", "/api/collection-group-candidates/confirm":
			return true
		}
	case http.MethodPut:
		return r.URL.Path == "/api/collection-scope/default"
	case http.MethodDelete:
		const prefix = "/api/collection-scope/profiles/"
		if strings.HasPrefix(r.URL.Path, prefix) {
			id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, prefix), 10, 64)
			return err == nil && id > 0
		}
	}
	return false
}
