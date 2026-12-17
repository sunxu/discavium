package main

import (
	"context"
	"github.com/sunxu/discavium/internal/archive"
	"net/http"
)

func registerGroupCandidateRoutes(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("GET /api/release-groups/{id}/collection-candidates", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.GroupCandidate, error) {
			return s.GroupCandidates(ctx, id, after, limit)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/collection-group-candidates/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		result, err := s.GroupCandidateHistory(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /api/collection-group-candidates/preview", func(w http.ResponseWriter, r *http.Request) {
		var in *archive.GroupCandidateChange
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		if in == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.PreviewGroupCandidate(r.Context(), *in)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/collection-group-candidates/confirm", func(w http.ResponseWriter, r *http.Request) {
		var in *struct {
			Change      archive.GroupCandidateChange `json:"change"`
			EvidenceKey string                       `json:"evidence_key"`
			RequestKey  string                       `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		if in == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmGroupCandidate(r.Context(), in.Change, in.EvidenceKey, in.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
}
