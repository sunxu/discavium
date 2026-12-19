package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

type cachedMusicBrainzDetail interface {
	WithCachedDetail(context.Context, string, func(musicbrainz.SourceResult[musicbrainz.Release]) error) error
}

// 确认入口仅接受键、MBID和证据摘要；外部详情由服务端会话提供。
func registerMusicBrainzImportRoutes(mux *http.ServeMux, source cachedMusicBrainzDetail, s *archive.Store) {
	registerMusicBrainzBindingRoutes(mux, source, s)
	registerMusicBrainzRecordingRoutes(mux, source, s)
	mux.HandleFunc("POST /api/musicbrainz/ungrouped-preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var input *struct {
			ReleaseMBID string                    `json:"release_mbid"`
			Sources     []archive.UngroupedSource `json:"sources"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 32768) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		var out archive.UngroupedMusicBrainzPreview
		err := source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewUngroupedMusicBrainz(r.Context(), input.Sources, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/ungrouped-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *archive.ReviewedArchive
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.MusicBrainz == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		// 优先返回已确认历史；无论缓存是否存在，不进行新联网查询。
		out, err := s.ConfirmUngroupedArchiveWithMusicBrainz(r.Context(), *input, nil)
		if errors.Is(err, archive.ErrReleaseConflict) {
			err = source.WithCachedDetail(r.Context(), input.MusicBrainz.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var e error
				out, e = s.ConfirmUngroupedArchiveWithMusicBrainz(r.Context(), *input, &detail)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/ungrouped-cue-preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var input *struct {
			Plan        archive.UngroupedCUEPlanRequest `json:"plan"`
			Token       string                          `json:"token"`
			ReleaseMBID string                          `json:"release_mbid"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 32768) {
			return
		}
		if input == nil || len(input.Token) != 64 || input.Plan.TargetDiscID != 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		plan, err := s.PreviewUngroupedCUEForExternal(ctx, input.Plan, input.Token)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		if plan.Token != input.Token {
			managementError(w, archive.ErrReleaseConflict)
			return
		}
		var out archive.UngroupedCUEMusicBrainzPreview
		err = source.WithCachedDetail(ctx, input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewUngroupedCUEMusicBrainz(ctx, plan, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/ungrouped-cue-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *archive.ReviewedArchive
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.CUE == nil || input.CUE.External == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		out, err := s.ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx, *input, source.WithCachedDetail)
		if err != nil {
			var sourceErr *musicbrainz.Error
			if errors.As(err, &sourceErr) {
				musicBrainzImportError(w, err)
			} else {
				cueHTTPError(w, err)
			}
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/cue-track-comparison", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var input *archive.CUEMusicBrainzComparisonRequest
		if !decodeManagementJSONLimit(w, r, &input, 32768) {
			return
		}
		if input == nil || input.MediumPosition <= 0 || input.Preview.ArchiveID <= 0 || len(input.Token) != 64 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		// 先读取固定本地采样预览，避免在读原件时持有外部会话缓存锁。
		plan, err := s.PreviewCUERegistration(ctx, input.Preview)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		if plan.Preview.Token != input.Token {
			managementError(w, archive.ErrReleaseConflict)
			return
		}
		var out archive.CUEExternalComparison
		err = source.WithCachedDetail(ctx, input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = archive.CompareReviewedCUEMusicBrainz(plan, *input, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/import-preview", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ID string `json:"id"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 1024) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		var preview archive.MusicBrainzImportPreview
		err := source.WithCachedDetail(r.Context(), input.ID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var err error
			preview, err = archive.BuildMusicBrainzImportPreview(detail)
			return err
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, preview)
	})
	mux.HandleFunc("POST /api/musicbrainz/import-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *archive.ReviewedMusicBrainzImport
		if !decodeManagementJSONLimit(w, r, &input, 4096) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		// 重放已确认凭据不需要启用外部来源；不进行任何新联网查询。
		out, err := s.ConfirmMusicBrainzImport(r.Context(), *input, nil)
		if errors.Is(err, archive.ErrReleaseConflict) {
			err = source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var e error
				out, e = s.ConfirmMusicBrainzImport(r.Context(), *input, &detail)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	// 只读比较与明确采用复用同一受控会话；不接受浏览器自报来源值。
	mux.HandleFunc("POST /api/musicbrainz/field-preview", func(w http.ResponseWriter, r *http.Request) {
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
		var out archive.MusicBrainzFieldPreview
		err := source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
			var e error
			out, e = s.PreviewMusicBrainzFields(r.Context(), input.ReleaseID, detail)
			return e
		})
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/musicbrainz/field-confirm", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ReleaseID int64 `json:"release_id"`
			archive.ReviewedMusicBrainzFields
		}
		if !decodeManagementJSONLimit(w, r, &input, 4096) {
			return
		}
		if input == nil || input.ReleaseID <= 0 {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmMusicBrainzFields(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzFields, nil)
		if errors.Is(err, archive.ErrReleaseConflict) {
			err = source.WithCachedDetail(r.Context(), input.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var e error
				out, e = s.ConfirmMusicBrainzFields(r.Context(), input.ReleaseID, input.ReviewedMusicBrainzFields, &detail)
				return e
			})
		}
		if err != nil {
			musicBrainzImportError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/musicbrainz-fields/{key}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.MusicBrainzFieldAdoptionReceipt(r.Context(), id, r.PathValue("key"))
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/releases/{id}/musicbrainz-import", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.MusicBrainzImportReceipt(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
}

func musicBrainzImportError(w http.ResponseWriter, err error) {
	var sourceErr *musicbrainz.Error
	if errors.As(err, &sourceErr) {
		if sourceErr.Kind == musicbrainz.Review {
			http.Error(w, "来源详情已失效，请重新明确查询和审核", http.StatusConflict)
			return
		}
		musicBrainzError(w, err)
		return
	}
	managementError(w, err)
}
