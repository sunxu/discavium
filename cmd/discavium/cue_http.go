package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
)

// 资料检查、采样预览与正式确认分离，不接受任意文件路径。
func registerCUERoutes(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("POST /api/archives/ungrouped-cue-inspect", func(w http.ResponseWriter, r *http.Request) {
		var input *archive.UngroupedCUERequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		p, err := s.InspectUngroupedCUE(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-cue-availability", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var input *archive.UngroupedCUEAvailabilityRequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		result, err := s.InspectUngroupedCUEAvailability(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /api/archives/ungrouped-cue-plan", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var input *archive.UngroupedCUEPlanRequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		p, err := s.PreviewUngroupedCUEPlan(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
	mux.HandleFunc("POST /api/archives/{id}/cue-inspect", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *archive.CUEInspectionRequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.ArchiveID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		p, err := s.InspectCUE(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
	mux.HandleFunc("POST /api/archives/{id}/cue-registration-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *archive.CUEPreviewRequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.ArchiveID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		p, err := s.PreviewCUERegistration(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
	mux.HandleFunc("POST /api/archives/{id}/cue-preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *archive.CUEPreviewRequest
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.ArchiveID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		p, err := s.PreviewCUE(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
	mux.HandleFunc("POST /api/archives/{id}/cue-confirm", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var input *archive.ReviewedCUE
		if !decodeManagementJSON(w, r, &input) {
			return
		}
		if input == nil || input.Preview.ArchiveID != id {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		p, err := s.ConfirmCUE(ctx, *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
}

func cueHTTPError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "CUE 操作取消或超时；确认结果未知时请重试同一请求", http.StatusRequestTimeout)
	case errors.Is(err, cue.ErrEncodingAmbiguous):
		http.Error(w, "CUE 编码存在歧义，请明确选择编码", http.StatusConflict)
	case errors.Is(err, cue.ErrEncoding):
		http.Error(w, "CUE 编码无效或不支持", http.StatusUnprocessableEntity)
	case errors.Is(err, ape.ErrDecoder):
		http.Error(w, "APE 解码组件或音频读取不可用；请核对同目录交付组件及固定音源，保留原审核请求，恢复后重试", http.StatusConflict)
	case errors.Is(err, archive.ErrCUEPlan):
		http.Error(w, "CUE 结构、文件引用或采样区间不支持", http.StatusUnprocessableEntity)
	case errors.Is(err, archive.ErrVirtualPreparationBusy), errors.Is(err, archive.ErrVirtualSourceUnavailable), errors.Is(err, archive.ErrContentConflict):
		http.Error(w, "CUE 来源不可用、已变化或存在准备任务", http.StatusConflict)
	default:
		managementError(w, err)
	}
}
