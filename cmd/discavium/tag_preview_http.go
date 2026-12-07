package main

import (
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerTagPreviewRoutes(mux *http.ServeMux, s *archive.Store) {
	registerCUERoutes(mux, s)
	mux.HandleFunc("POST /api/archives/{id}/local-candidates", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input struct {
			Sources    []archive.TagSource   `json:"sources"`
			Query      string                `json:"query"`
			Conditions *archive.ReleaseQuery `json:"conditions,omitempty"`
		}
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		var preview archive.LocalCandidatePreview
		var err error
		if input.Conditions != nil {
			if input.Query != "" {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			preview, err = s.LocalReleaseCandidatesQuery(r.Context(), id, input.Sources, *input.Conditions)
		} else {
			preview, err = s.LocalReleaseCandidates(r.Context(), id, input.Sources, input.Query)
		}
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, preview)
	})
	mux.HandleFunc("POST /api/archives/{id}/local-match-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input archive.ReviewedLocalMatch
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		receipt, err := s.ConfirmLocalMatch(r.Context(), id, input)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, receipt)
	})
	mux.HandleFunc("POST /api/archives/{id}/tag-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input struct {
			Sources []archive.TagSource `json:"sources"`
		}
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		preview, err := s.ArchiveTagSuggestions(r.Context(), id, input.Sources)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, preview)
	})
	mux.HandleFunc("POST /api/archives/{id}/tag-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input archive.ReviewedTagRelease
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		releaseID, err := s.ConfirmTagRelease(r.Context(), id, input)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, map[string]int64{"release_id": releaseID})
	})
	mux.HandleFunc("GET /api/releases/{id}/tag-import", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		receipt, err := s.TagImportReceipt(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, receipt)
	})
}
