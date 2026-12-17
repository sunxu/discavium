package main

import (
	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
	"net/http"
)

func registerCatalogVersionRoutes(mux *http.ServeMux, source interface {
	musicBrainzQuerySource
	cachedMusicBrainzDetail
}, s *archive.Store) {
	mux.HandleFunc("GET /api/release-groups/{id}/catalog-identity", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.GroupCatalogIdentity(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/group-versions", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			GroupID int64 `json:"group_id"`
			Offset  int   `json:"offset"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 1024) || !musicBrainzDeadline(w) {
			return
		}
		identity, err := s.GroupCatalogIdentity(r.Context(), in.GroupID)
		if err != nil {
			managementError(w, err)
			return
		}
		if identity.State != "confirmed" {
			managementError(w, archive.ErrReleaseConflict)
			return
		}
		result, err := source.Search(r.Context(), musicbrainz.SearchQuery{GroupMBID: identity.MBID, Offset: in.Offset})
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		out, err := s.CatalogVersions(r.Context(), in.GroupID, identity.MBID, result)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/group-version-preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			GroupID int64  `json:"group_id"`
			ID      string `json:"id"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 1024) {
			return
		}
		var out archive.CatalogVersionImportPreview
		err := source.WithCachedDetail(r.Context(), in.ID, func(snapshot musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewCatalogVersion(r.Context(), in.GroupID, snapshot)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})

}
