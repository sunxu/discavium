package main

import (
	"errors"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func registerArtistProfileRoutes(mux *http.ServeMux, source musicBrainzArtistSource, s *archive.Store) {
	mux.HandleFunc("GET /api/artist-management/{id}/profile", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.ArtistProfile(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/artist-profile-source", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ArtistID int64 `json:"artist_id"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 1024) || !musicBrainzDeadline(w) {
			return
		}
		p, err := s.ArtistProfile(r.Context(), in.ArtistID)
		if err != nil {
			managementError(w, err)
			return
		}
		if p.MBID == "" {
			managementError(w, archive.ErrReleaseConflict)
			return
		}
		snap, err := source.LookupArtist(r.Context(), p.MBID)
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		out, err := s.ArtistProfileSource(r.Context(), in.ArtistID, snap)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/artist-management/profile-preview", func(w http.ResponseWriter, r *http.Request) {
		var change archive.ArtistProfileChange
		if !decodeManagementJSONLimit(w, r, &change, 65536) {
			return
		}
		var out archive.ArtistProfilePreview
		var err error
		if len(change.Adopt) == 0 {
			out, err = s.PreviewArtistProfile(r.Context(), change, nil)
		} else {
			err = source.WithCachedArtist(r.Context(), change.SourceMBID, func(snap musicbrainz.SourceResult[musicbrainz.CatalogArtist]) error {
				var e error
				out, e = s.PreviewArtistProfile(r.Context(), change, &snap)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/artist-management/profile-confirm", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Change      archive.ArtistProfileChange `json:"change"`
			EvidenceKey string                      `json:"evidence_key"`
			RequestKey  string                      `json:"request_key"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 65536) {
			return
		}
		out, err := s.ConfirmArtistProfile(r.Context(), in.Change, in.EvidenceKey, in.RequestKey, nil)
		if errors.Is(err, archive.ErrReleaseConflict) && len(in.Change.Adopt) > 0 {
			err = source.WithCachedArtist(r.Context(), in.Change.SourceMBID, func(snap musicbrainz.SourceResult[musicbrainz.CatalogArtist]) error {
				var e error
				out, e = s.ConfirmArtistProfile(r.Context(), in.Change, in.EvidenceKey, in.RequestKey, &snap)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
}
