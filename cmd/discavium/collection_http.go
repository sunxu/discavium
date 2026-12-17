package main

import (
	"context"
	"net/http"
	"strconv"

	"github.com/sunxu/discavium/internal/archive"
)

func registerCollectionRoutes(mux *http.ServeMux, s *archive.Store) {
	registerGroupCandidateRoutes(mux, s)
	mux.HandleFunc("GET /api/collections/artists", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("view") == "management" {
			servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.ManagedArtistRow, error) {
				return s.ManagedArtistList(ctx, r.URL.Query().Get("q"), r.URL.Query().Get("filter"), r.URL.Query().Get("sort"), after, limit)
			}, func(err error) { managementError(w, err) })
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.CollectionArtist, error) {
			return s.CollectionArtists(ctx, r.URL.Query().Get("q"), r.URL.Query().Get("sort"), after, limit)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/collections/artists/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.CollectionArtistSummary(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/collections/tracks", func(w http.ResponseWriter, r *http.Request) {
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.CollectionTrack, error) {
			return s.CollectionTracks(ctx, r.URL.Query().Get("q"), after, limit)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/collections/albums", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.CollectionAlbum, error) {
			return s.CollectionAlbumsFiltered(ctx, q.Get("q"), q.Get("holding"), q.Get("after_kind"), after, limit)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/collections/albums/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.CollectionAlbumDetail(r.Context(), r.PathValue("kind"), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/releases", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Release, error) {
			return s.SearchReleases(ctx, r.URL.Query().Get("q"), after, limit)
		})
	})
	mux.HandleFunc("GET /api/collections/summary", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.CollectionSummary(r.Context())
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/archives/{id}/collection", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.ArchiveCollection(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("PUT /api/archives/{id}/collection", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v archive.CollectionUpdate
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		out, err := s.SetArchiveCollection(r.Context(), id, v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	registerChildList(mux, "/api/archives/{id}/collection-changes", s.CollectionChanges)
	mux.HandleFunc("GET /api/releases/{id}/collection-archives", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.HeldArchiveCoverage, error) {
			return s.HeldArchiveCoveragePage(ctx, id, after, limit)
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("GET /api/releases/{id}/collection-state", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.ReleaseCollectionState(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/collection-evidence", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		state := r.URL.Query().Get("state")
		if state != "" && state != "needs_review" {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.IndependentCollectionEvidence, error) {
			return s.ReleaseIndependentCollectionEvidencePage(ctx, id, after, limit, state == "needs_review")
		}, func(err error) { managementError(w, err) })
	})
	mux.HandleFunc("POST /api/releases/{id}/collection-evidence/exclude", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Evidence   archive.IndependentCollectionEvidence `json:"evidence"`
			RequestKey string                                `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		result, err := s.ExcludeIndependentCollectionEvidence(r.Context(), id, req.Evidence, req.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /api/releases/{id}/collection-evidence/reopen", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Evidence   archive.IndependentCollectionEvidence `json:"evidence"`
			RequestKey string                                `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ReopenIndependentCollectionEvidence(r.Context(), id, req.Evidence, req.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/collection-evidence/undo-recheck", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Evidence   archive.IndependentCollectionEvidence `json:"evidence"`
			RequestKey string                                `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.UndoIndependentEvidenceRecheck(r.Context(), id, req.Evidence, req.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/collection-evidence/undo-confirmation", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Evidence   archive.IndependentCollectionEvidence `json:"evidence"`
			RequestKey string                                `json:"request_key"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.UndoIndependentEvidenceConfirmation(r.Context(), id, req.Evidence, req.RequestKey)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/collection-evidence/{evidence}/history", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		evidence, err := strconv.ParseInt(r.PathValue("evidence"), 10, 64)
		if err != nil || evidence <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.EvidenceReviewHistory(r.Context(), id, evidence)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/collection-reference-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.PreviewCollectionReference(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/releases/{id}/collection-reference", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.CollectionReferenceStatus(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("POST /api/releases/{id}/collection-reference", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v archive.CollectionReferenceRequest
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		out, err := s.ConfirmCollectionReference(r.Context(), id, v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	registerChildList(mux, "/api/releases/{id}/collection-reference-history", s.CollectionReferenceHistory)
	mux.HandleFunc("GET /api/releases/{id}/collection", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.ReleaseCollection(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
}
