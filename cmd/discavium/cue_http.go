package main

import (
	"errors"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
)

// 两个入口只转发既有 Store 事务，不接受任意文件路径或直接采样写入。
func registerCUERoutes(mux *http.ServeMux, s *archive.Store) {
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
		p, err := s.PreviewCUE(r.Context(), *input)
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
		p, err := s.ConfirmCUE(r.Context(), *input)
		if err != nil {
			cueHTTPError(w, err)
			return
		}
		writeJSON(w, p)
	})
}

func cueHTTPError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, cue.ErrEncodingAmbiguous):
		http.Error(w, "CUE 编码存在歧义，请明确选择编码", http.StatusConflict)
	case errors.Is(err, cue.ErrEncoding):
		http.Error(w, "CUE 编码无效或不支持", http.StatusUnprocessableEntity)
	case errors.Is(err, archive.ErrCUEPlan):
		http.Error(w, "CUE 结构、文件引用或采样区间不支持", http.StatusUnprocessableEntity)
	case errors.Is(err, archive.ErrVirtualPreparationBusy), errors.Is(err, archive.ErrVirtualSourceUnavailable), errors.Is(err, archive.ErrContentConflict):
		http.Error(w, "CUE 来源不可用、已变化或存在准备任务", http.StatusConflict)
	default:
		managementError(w, err)
	}
}
