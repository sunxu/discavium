package main

import (
	"encoding/json"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerReleasePreferenceRoutes(mux *http.ServeMux, s *archive.Store) {
	const path = "/api/release-groups/{id}/preference"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.ReleasePreference(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("PUT "+path, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v struct {
			ExpectedRevision *int64          `json:"expected_revision"`
			ReleaseID        json.RawMessage `json:"release_id"`
		}
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		var target *int64
		if v.ExpectedRevision == nil || json.Unmarshal(v.ReleaseID, &target) != nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ChangeReleasePreference(r.Context(), id, *v.ExpectedRevision, target)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	registerChildList(mux, path+"/changes", s.ReleasePreferenceChanges)
}
