package main

import (
	"context"
	"net/http"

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
	registerChildList(mux, "/api/releases/{id}/detail-archives", s.ReleaseDetailSourcePage)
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
