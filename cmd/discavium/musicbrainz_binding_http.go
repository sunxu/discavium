package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func registerMusicBrainzBindingRoutes(mux *http.ServeMux, source cachedMusicBrainzDetail, s *archive.Store) {
	mux.HandleFunc("POST /api/musicbrainz/binding-preview", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ReleaseID   int64  `json:"release_id"`
			ReleaseMBID string `json:"release_mbid"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 1024) {
			return
		}
		if input == nil || input.ReleaseID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		var out archive.MusicBrainzBindingPreview
		err := source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewMusicBrainzBinding(r.Context(), input.ReleaseID, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/bound-track-preview", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ReleaseID   int64  `json:"release_id"`
			BindingID   int64  `json:"binding_id"`
			ReleaseMBID string `json:"release_mbid"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 1024) {
			return
		}
		if input == nil || input.ReleaseID <= 0 || input.BindingID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		var out archive.MusicBrainzBindingPreview
		err := source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewMusicBrainzBoundTracks(r.Context(), input.ReleaseID, input.BindingID, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/bound-track-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ReleaseID int64 `json:"release_id"`
			archive.ReviewedMusicBrainzTrackMapping
		}
		if !decodeManagementJSONLimit(w, r, &input, 8192) {
			return
		}
		if input == nil || input.ReleaseID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmMusicBrainzTrackMapping(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzTrackMapping, nil)
		if errors.Is(err, archive.ErrReleaseConflict) {
			err = source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var e error
				out, e = s.ConfirmMusicBrainzTrackMapping(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzTrackMapping, &detail)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	registerChildList(mux, "/api/releases/{id}/musicbrainz-track-mappings", s.MusicBrainzTrackMappingHistory)
	mux.HandleFunc("POST /api/musicbrainz/binding-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ReleaseID int64 `json:"release_id"`
			archive.ReviewedMusicBrainzBinding
		}
		if !decodeManagementJSONLimit(w, r, &input, 4096) {
			return
		}
		if input == nil || input.ReleaseID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmMusicBrainzBinding(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzBinding, nil)
		if errors.Is(err, archive.ErrReleaseConflict) {
			err = source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var e error
				out, e = s.ConfirmMusicBrainzBinding(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzBinding, &detail)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/musicbrainz-binding", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if _, err := s.Release(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		out := struct {
			Imported bool                                      `json:"imported"`
			Active   *archive.MusicBrainzBindingReceipt        `json:"active"`
			Identity archive.MusicBrainzReleaseIdentitySummary `json:"identity"`
		}{}
		identity, err := s.MusicBrainzReleaseIdentity(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		out.Identity = identity
		_, err = s.MusicBrainzImportReceipt(r.Context(), id)
		if err == nil {
			out.Imported = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			managementError(w, err)
			return
		}
		active, err := s.MusicBrainzActiveBinding(r.Context(), id)
		if err == nil {
			out.Active = &active
		} else if !errors.Is(err, sql.ErrNoRows) {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	registerChildList(mux, "/api/releases/{id}/musicbrainz-bindings", s.MusicBrainzBindingHistory)
	mux.HandleFunc("GET /api/releases/{id}/musicbrainz-bindings/{binding}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		binding, err := strconv.ParseInt(r.PathValue("binding"), 10, 64)
		if !ok {
			return
		}
		if err != nil || binding <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.MusicBrainzBindingEvidence(r.Context(), id, binding)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/musicbrainz-bindings/{binding}/end", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		binding, err := strconv.ParseInt(r.PathValue("binding"), 10, 64)
		if err != nil || binding <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		var input *struct{}
		if !decodeManagementJSONLimit(w, r, &input, 1024) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		if err := s.EndMusicBrainzBinding(r.Context(), id, binding); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
