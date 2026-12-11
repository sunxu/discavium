package main

import (
	"context"
	"net/http"
	"strconv"

	"github.com/sunxu/discavium/internal/archive"
)

func registerMetadataRoutes(mux *http.ServeMux, s *archive.Store) {
	const detailEditPath = "/api/releases/{id}/metadata/detail-edit"
	mux.HandleFunc("GET "+detailEditPath, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.ReleaseDetailEdit(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("PUT "+detailEditPath, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *archive.ReleaseDetailEditRequest
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil || v.Expected == nil || v.Value == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		if err := s.SetReleaseDetailEdit(r.Context(), id, *v); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	const editionPath = "/api/releases/{id}/metadata/edition-details"
	mux.HandleFunc("GET "+editionPath, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := s.ReleaseEditionDetails(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("PUT "+editionPath, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *archive.ReleaseEditionDetails
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		if err := s.SetReleaseEditionDetails(r.Context(), id, *v); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	registerReleaseBatchRoutes(mux, s)
	registerChildList(mux, "/api/releases/{id}/metadata/batches", s.MetadataBatches)
	mux.HandleFunc("POST /api/releases/{id}/metadata/parent-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *archive.ParentImpactConfirm
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmParentImpact(r.Context(), id, *v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/metadata/parent-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *archive.ParentImpactRequest
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.PreviewParentImpact(r.Context(), id, *v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/metadata/batch-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *archive.MetadataBatchRequest
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.PreviewMetadataBatch(r.Context(), id, *v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/metadata/batch-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *archive.MetadataBatchConfirm
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmMetadataBatch(r.Context(), id, *v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/releases/{id}/metadata/batches/{batch}/restore", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		batchID, err := strconv.ParseInt(r.PathValue("batch"), 10, 64)
		if err != nil || batchID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		var v *struct{}
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.RestoreMetadataBatch(r.Context(), id, batchID)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/metadata/batches/{batch}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		batchID, err := strconv.ParseInt(r.PathValue("batch"), 10, 64)
		if err != nil || batchID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.MetadataBatchReceipt(r.Context(), id, batchID)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	for _, target := range []struct{ path, kind string }{
		{"/api/releases/{id}/metadata", "release"},
		{"/api/discs/{id}/metadata", "disc"},
		{"/api/release-tracks/{id}/metadata", "track"},
	} {
		mux.HandleFunc("GET "+target.path, func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			v, err := s.MetadataFields(r.Context(), target.kind, id)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, v)
		})
		mux.HandleFunc("PUT "+target.path, func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.MetadataFields
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			if err := s.SetMetadataFields(r.Context(), target.kind, id, *v); err != nil {
				managementError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("GET "+target.path+"/raw", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			q := r.URL.Query()
			track, err1 := strconv.ParseInt(q.Get("track_id"), 10, 64)
			member, err2 := strconv.ParseInt(q.Get("archive_member_id"), 10, 64)
			version, err3 := strconv.ParseInt(q.Get("content_version_id"), 10, 64)
			if err1 != nil || err2 != nil || err3 != nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			v, err := s.MetadataRawTags(r.Context(), target.kind, id, archive.MetadataRawSource{TrackID: track, TagSource: archive.TagSource{MemberID: member, VersionID: version}})
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, v)
		})
		mux.HandleFunc("POST "+target.path+"/adopt", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.MetadataAdoption
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			if err := s.AdoptMetadata(r.Context(), target.kind, id, *v); err != nil {
				managementError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("POST "+target.path+"/restore", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.MetadataRestoreRequest
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			if err := s.RestoreMetadata(r.Context(), target.kind, id, *v); err != nil {
				managementError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("PUT "+target.path+"/mode", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.MetadataModeRequest
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			if err := s.SetMetadataMode(r.Context(), target.kind, id, *v); err != nil {
				managementError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		registerChildList(mux, target.path+"/mode-history", func(ctx context.Context, id, after int64, limit int) ([]archive.MetadataModeChange, error) {
			return s.MetadataModeHistory(ctx, target.kind, id, after, limit)
		})
		mux.HandleFunc("GET "+target.path+"/effective", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			v, err := s.EffectiveMetadata(r.Context(), target.kind, id)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, v)
		})
		mux.HandleFunc("GET "+target.path+"/sources", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			v, err := s.MetadataCurrentChanges(r.Context(), target.kind, id)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, v)
		})
		if target.kind != "disc" {
			mux.HandleFunc("POST "+target.path+"/restore-credits", func(w http.ResponseWriter, r *http.Request) {
				id, ok := managementID(w, r)
				if !ok {
					return
				}
				var v *archive.CreditRestoreRequest
				if !decodeManagementJSON(w, r, &v) {
					return
				}
				if v == nil {
					managementError(w, archive.ErrInvalidReleaseData)
					return
				}
				if err := s.RestoreCredits(r.Context(), target.kind, id, *v); err != nil {
					managementError(w, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
			mux.HandleFunc("POST "+target.path+"/adopt-credit", func(w http.ResponseWriter, r *http.Request) {
				id, ok := managementID(w, r)
				if !ok {
					return
				}
				var v *archive.CreditAdoption
				if !decodeManagementJSON(w, r, &v) {
					return
				}
				if v == nil {
					managementError(w, archive.ErrInvalidReleaseData)
					return
				}
				if err := s.AdoptCredit(r.Context(), target.kind, id, *v); err != nil {
					managementError(w, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
			registerChildList(mux, target.path+"/credit-history", func(ctx context.Context, id, after int64, limit int) ([]archive.CreditHistory, error) {
				return s.CreditHistory(ctx, target.kind, id, after, limit)
			})
		}
		registerChildList(mux, target.path+"/history", func(ctx context.Context, id, after int64, limit int) ([]archive.MetadataChange, error) {
			return s.MetadataChanges(ctx, target.kind, id, after, limit)
		})
	}
}
