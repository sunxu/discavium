package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

type musicBrainzDirectorySource interface {
	FetchArtistDirectory(context.Context, string) (musicbrainz.DirectoryPreviewSource, error)
	WithCachedArtistDirectory(context.Context, string, func(musicbrainz.SourceResult[musicbrainz.ArtistDirectory]) error) error
}

func registerArtistDirectoryRoutes(mux *http.ServeMux, source musicBrainzDirectorySource, s *archive.Store) {
	mux.HandleFunc("GET /api/artist-management/{id}/workspace", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		parse := func(key string, def int) (int, error) {
			if !q.Has(key) {
				return def, nil
			}
			return strconv.Atoi(q.Get(key))
		}
		offset, e1 := parse("offset", 0)
		limit, e2 := parse("limit", 50)
		if e1 != nil || e2 != nil || len(q.Get("q")) > 4096 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.FilteredArtistWorkspace(r.Context(), id, archive.ArtistWorkspaceFilter{State: q.Get("filter"), Query: q.Get("q"), Scope: q.Get("scope"), Type: q.Get("type"), Sort: q.Get("sort")}, offset, limit)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("GET /api/artist-management/{id}/directory", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		after, limit := int64(0), 50
		var err error
		if v := r.URL.Query().Get("after"); v != "" {
			after, err = strconv.ParseInt(v, 10, 64)
			if err != nil || after < 0 {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		if v := r.URL.Query().Get("limit"); v != "" {
			limit, err = strconv.Atoi(v)
			if err != nil || limit < 1 || limit > 500 {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		out, err := s.ArtistDirectory(r.Context(), id, after, limit)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/artist-directory-preview", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ArtistID int64 `json:"artist_id"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 1024) || !musicBrainzDeadline(w) {
			return
		}
		mbid, err := s.ArtistDirectoryMBID(r.Context(), in.ArtistID)
		if err != nil {
			managementError(w, err)
			return
		}
		result, err := source.FetchArtistDirectory(r.Context(), mbid)
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		preview, err := s.PreviewArtistDirectory(r.Context(), in.ArtistID, result.Snapshot)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, struct {
			Token   string                   `json:"token"`
			Preview archive.DirectoryPreview `json:"preview"`
		}{Token: result.Token, Preview: preview})
	})
	mux.HandleFunc("POST /api/musicbrainz/artist-directory-confirm", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ArtistID    int64  `json:"artist_id"`
			Token       string `json:"token"`
			EvidenceKey string `json:"evidence_key"`
		}
		if !decodeManagementJSONLimit(w, r, &in, 4096) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		confirmed, err := s.ArtistDirectoryConfirmed(r.Context(), in.ArtistID, in.EvidenceKey)
		if err != nil {
			managementError(w, err)
			return
		}
		if confirmed {
			writeJSON(w, struct {
				Confirmed bool `json:"confirmed"`
			}{true})
			return
		}
		err = source.WithCachedArtistDirectory(r.Context(), in.Token, func(snapshot musicbrainz.SourceResult[musicbrainz.ArtistDirectory]) error {
			return s.ConfirmArtistDirectory(r.Context(), in.ArtistID, snapshot, in.EvidenceKey)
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
		writeJSON(w, struct {
			Confirmed bool `json:"confirmed"`
		}{true})
	})
}
