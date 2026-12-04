package main

import (
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerTagPreviewRoutes(mux *http.ServeMux, s *archive.Store) {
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
}
