package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

type musicBrainzArtistSource interface {
	SearchArtists(context.Context, musicbrainz.ArtistSearchQuery) (musicbrainz.SourceResult[musicbrainz.ArtistSearchResult], error)
	LookupArtist(context.Context, string) (musicbrainz.SourceResult[musicbrainz.CatalogArtist], error)
	WithCachedArtist(context.Context, string, func(musicbrainz.SourceResult[musicbrainz.CatalogArtist]) error) error
}

func registerArtistCatalogRoutes(mux *http.ServeMux, source musicBrainzArtistSource, s *archive.Store) {
	registerArtistProfileRoutes(mux, source, s)
	mux.HandleFunc("POST /api/musicbrainz/artist-search", func(w http.ResponseWriter, r *http.Request) {
		var in musicbrainz.ArtistSearchQuery
		if !decodeManagementJSONLimit(w, r, &in, 8192) || !musicBrainzDeadline(w) {
			return
		}
		out, err := source.SearchArtists(r.Context(), in)
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/artist-preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID           string `json:"id"`
			BindArtistID int64  `json:"bind_artist_id,omitempty"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 1024) || !musicBrainzDeadline(w) {
			return
		}
		snapshot, err := source.LookupArtist(r.Context(), in.ID)
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		out, err := s.PreviewCatalogArtistBinding(r.Context(), snapshot, in.BindArtistID)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/artist-confirm", func(w http.ResponseWriter, r *http.Request) {
		var in archive.ConfirmCatalogArtistRequest
		if !decodeManagementJSONLimit(w, r, &in, 4096) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		var out archive.ConfirmCatalogArtistResult
		err := source.WithCachedArtist(r.Context(), in.MBID, func(snapshot musicbrainz.SourceResult[musicbrainz.CatalogArtist]) error {
			var err error
			out, err = s.ConfirmCatalogArtist(r.Context(), snapshot, in)
			return err
		})
		if err != nil {
			var sourceErr *musicbrainz.Error
			if errors.As(err, &sourceErr) {
				musicBrainzError(w, err)
			} else {
				managementError(w, err)
			}
			return
		}
		writeJSON(w, out)
	})
}
