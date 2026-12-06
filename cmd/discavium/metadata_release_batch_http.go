package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

const releaseBatchAPI = "/api/release-batches"

func registerReleaseBatchRoutes(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("GET "+releaseBatchAPI, func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, s.ReleaseBatches)
	})
	mux.HandleFunc("POST "+releaseBatchAPI+"/preview", func(w http.ResponseWriter, r *http.Request) {
		var v *archive.ReleaseBatchRequest
		if !decodeManagementJSONLimit(w, r, &v, 16384) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.PreviewReleaseBatch(r.Context(), *v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST "+releaseBatchAPI+"/confirm", func(w http.ResponseWriter, r *http.Request) {
		var v *archive.ReleaseBatchConfirm
		if !decodeManagementJSONLimit(w, r, &v, 16384) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.ConfirmReleaseBatch(r.Context(), *v)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET "+releaseBatchAPI+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		out, err := s.ReleaseBatchReceipt(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST "+releaseBatchAPI+"/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *struct{}
		if !decodeManagementJSONLimit(w, r, &v, 1024) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := s.RestoreReleaseBatch(r.Context(), id)
		if err != nil {
			var conflict *archive.ReleaseBatchRestoreConflict
			if errors.As(err, &conflict) {
				http.Error(w, fmt.Sprintf("发行版 #%d 已有后续编辑或影响范围不再有效；整批未恢复，请查看该成员的字段与历史", conflict.ReleaseID), http.StatusConflict)
				return
			}
			managementError(w, err)
			return
		}
		writeJSON(w, out)
	})
}
