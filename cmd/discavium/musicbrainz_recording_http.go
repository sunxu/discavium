package main

import (
	"errors"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func registerMusicBrainzRecordingRoutes(mux *http.ServeMux, source cachedMusicBrainzDetail, s *archive.Store) {
	mux.HandleFunc("POST /api/musicbrainz/recording-preview", func(w http.ResponseWriter, r *http.Request) {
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
		var out archive.MusicBrainzRecordingReview
		err := source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewMusicBrainzRecordings(r.Context(), input.ReleaseID, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/recording-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ReleaseID int64 `json:"release_id"`
			archive.ReviewedMusicBrainzRecordings
		}
		if !decodeManagementJSONLimit(w, r, &input, 4096) {
			return
		}
		if input == nil || input.ReleaseID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmMusicBrainzRecordings(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzRecordings, nil)
		if errors.Is(err, archive.ErrReleaseConflict) {
			err = source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var e error
				out, e = s.ConfirmMusicBrainzRecordings(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzRecordings, &detail)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/musicbrainz-recordings/{key}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.MusicBrainzRecordingReceipt(r.Context(), id, r.PathValue("key"))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
}
