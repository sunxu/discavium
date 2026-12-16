package main

import (
	"net/http"
	"strconv"

	"github.com/sunxu/discavium/internal/archive"
)

func registerCollectionTargetRoutes(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("GET /api/collection-targets", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		parse := func(key string, def int64) (int64, error) {
			if !q.Has(key) {
				return def, nil
			}
			return strconv.ParseInt(q.Get(key), 10, 32)
		}
		offset, e1 := parse("offset", 0)
		limit, e2 := parse("limit", 50)
		artist, e3 := parse("artist_id", 0)
		if e1 != nil || e2 != nil || e3 != nil || len(q.Get("q")) > 4096 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.FilteredCollectionTargets(r.Context(), q.Get("status"), q.Get("q"), q.Get("source"), artist, int(offset), int(limit))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/collection-targets/{key}", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.CollectionTarget(r.Context(), r.PathValue("key"))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/collection-targets/{key}/history", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.CollectionTargetHistory(r.Context(), r.PathValue("key"))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/collection-targets/preview", func(w http.ResponseWriter, r *http.Request) {
		var in archive.ManualTargetChange
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		out, err := s.PreviewManualTargets(r.Context(), in)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/collection-targets/confirm", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Change      archive.ManualTargetChange `json:"change"`
			EvidenceKey string                     `json:"evidence_key"`
			RequestKey  string                     `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &in) {
			return
		}
		out, err := s.ConfirmManualTargets(r.Context(), in.Change, in.EvidenceKey, in.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
}
