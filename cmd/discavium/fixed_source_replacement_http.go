package main

import (
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerFixedSourceReplacementRoutes(mux *http.ServeMux, s *archive.Store) {
	const base = "/api/releases/{id}/fixed-source-replacement"
	mux.HandleFunc("POST "+base+"/local-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *struct {
			ArchiveID int64                      `json:"archive_id"`
			Match     archive.ReviewedLocalMatch `json:"match"`
		}
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.ArchiveID <= 0 || input.Match.ReleaseID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.PreviewLocalFixedSourceReplacement(r.Context(), input.ArchiveID, input.Match)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST "+base+"/local-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *struct {
			ArchiveID   int64                                      `json:"archive_id"`
			Replacement archive.LocalFixedSourceReplacementRequest `json:"replacement"`
		}
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.ArchiveID <= 0 || input.Replacement.Match.ReleaseID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmLocalFixedSourceReplacement(r.Context(), input.ArchiveID, input.Replacement)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST "+base+"/cue-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *archive.ReviewedCUE
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.ExpectedReleaseID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		out, err := s.PreviewCUEFixedSourceReplacement(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST "+base+"/cue-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *archive.CUEFixedSourceReplacementRequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.Review.ExpectedReleaseID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		out, err := s.ConfirmCUEFixedSourceReplacement(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, out)
	})
}
