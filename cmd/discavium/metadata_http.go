package main

import (
	"context"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerMetadataRoutes(mux *http.ServeMux, s *archive.Store) {
	for _, target := range []struct{ path, kind string }{
		{"/api/releases/{id}/metadata", "release"},
		{"/api/discs/{id}/metadata", "disc"},
		{"/api/release-tracks/{id}/metadata", "track"},
	} {
		mux.HandleFunc("GET "+target.path, func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			v, err := s.MetadataFields(r.Context(), target.kind, id)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, v)
		})
		mux.HandleFunc("PUT "+target.path, func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.MetadataFields
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			if err := s.SetMetadataFields(r.Context(), target.kind, id, *v); err != nil {
				managementError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		registerChildList(mux, target.path+"/history", func(ctx context.Context, id, after int64, limit int) ([]archive.MetadataChange, error) {
			return s.MetadataChanges(ctx, target.kind, id, after, limit)
		})
	}
}
