package main

import (
	"context"
	"net/http"
	"strconv"

	"github.com/sunxu/discavium/internal/archive"
)

func detailTrackFilters(r *http.Request) (string, bool, bool) {
	values := r.URL.Query()
	for key, v := range values {
		if len(v) != 1 {
			return "", false, false
		}
		switch key {
		case "q", "after", "limit":
		case "unassociated":
			if v[0] != "true" && v[0] != "false" {
				return "", false, false
			}
		default:
			return "", false, false
		}
	}
	return values.Get("q"), values.Get("unassociated") == "true", true
}

func registerReleaseDetailRoutes(mux *http.ServeMux, s *archive.Store) {
	registerFixedSourceReplacementRoutes(mux, s)
	registerChildList(mux, "/api/releases/{id}/detail-archives", s.ReleaseDetailSourcePage)
	mux.HandleFunc("GET /api/releases/{id}/detail-archive-link", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		q := r.URL.Query()
		if len(q) != 1 || len(q["archive_id"]) != 1 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		archiveID, err := strconv.ParseInt(q.Get("archive_id"), 10, 64)
		if err != nil || archiveID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		value, err := s.ReleaseDetailArchiveLink(r.Context(), id, archiveID)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, value)
	})
	registerChildList(mux, "/api/archive-release-links/{id}/detail-locations", s.ReleaseDetailSourceLocations)
	mux.HandleFunc("GET /api/releases/{id}/detail-summary", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		value, err := s.ReleaseDetailSummary(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, value)
	})
	mux.HandleFunc("GET /api/releases/{id}/detail-discs", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		q, unassociated, ok := detailTrackFilters(r)
		if !ok {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.ReleaseDetailDisc, error) {
			return s.ReleaseDetailDiscPage(ctx, id, after, limit, q, unassociated)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/releases/{id}/detail-tracks/{track_id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		trackID, err := strconv.ParseInt(r.PathValue("track_id"), 10, 64)
		if err != nil || trackID <= 0 || r.URL.RawQuery != "" {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		value, err := s.ReleaseDetailTrackEvidence(r.Context(), id, trackID)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, value)
	})
	mux.HandleFunc("GET /api/discs/{id}/detail-tracks", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		q, unassociated, ok := detailTrackFilters(r)
		if !ok {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.DiscTrackEvidence, error) {
			return s.DetailDiscTrackEvidencePage(ctx, id, after, limit, q, unassociated)
		}, func(err error) { managementError(w, err) })
	})
}
