package main

import (
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerAssociationRoutes(mux *http.ServeMux, s *archive.Store) {
	registerChildList(mux, "/api/archive-release-links/{id}/local-match-history", s.LocalMatchHistory)
	mux.HandleFunc("GET /api/local-match-receipts/{key}", func(w http.ResponseWriter, r *http.Request) {
		receipt, err := s.LocalMatchReceipt(r.Context(), r.PathValue("key"))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, receipt)
	})
	registerChildList(mux, "/api/releases/{id}/archive-links", s.ArchiveReleaseLinks)
	registerChildList(mux, "/api/release-tracks/{id}/asset-links", s.TrackAssetLinks)
	registerChildList(mux, "/api/release-tracks/{id}/recording-links", s.TrackRecordingLinks)
	mux.HandleFunc("POST /api/releases/{id}/archive-links", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v struct {
			ArchiveID int64  `json:"archive_id"`
			Coverage  string `json:"coverage"`
		}
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		link, err := s.ConfirmArchiveRelease(r.Context(), v.ArchiveID, id, v.Coverage)
		associationResponse(w, link, err)
	})
	mux.HandleFunc("POST /api/release-tracks/{id}/asset-links", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v struct {
			ArchiveReleaseLinkID int64 `json:"archive_release_link_id"`
			ArchiveMemberID      int64 `json:"archive_member_id"`
			VersionID            int64 `json:"content_version_id"`
		}
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		link, err := s.ConfirmTrackAsset(r.Context(), id, v.ArchiveReleaseLinkID, v.ArchiveMemberID, v.VersionID)
		associationResponse(w, link, err)
	})
	mux.HandleFunc("POST /api/release-tracks/{id}/recording-links", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v struct {
			RecordingID int64 `json:"recording_id"`
			Position    int64 `json:"position"`
		}
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		link, err := s.ConfirmTrackRecording(r.Context(), id, v.RecordingID, v.Position)
		associationResponse(w, link, err)
	})
	mux.HandleFunc("DELETE /api/archive-release-links/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if err := s.EndArchiveRelease(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/track-asset-links/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if err := s.EndTrackAsset(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/cue-track-groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if err := s.EndCUECompositeTrack(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/track-recording-links/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		if err := s.EndTrackRecording(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func associationResponse(w http.ResponseWriter, id int64, err error) {
	if err != nil {
		managementError(w, err)
		return
	}
	writeJSON(w, map[string]int64{"id": id})
}
