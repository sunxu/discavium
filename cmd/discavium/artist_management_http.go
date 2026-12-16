package main

import (
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerArtistManagementRoutes(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("GET /api/collection-scope/profiles", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.CollectionScopeProfiles(r.Context())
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
