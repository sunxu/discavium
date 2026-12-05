package main

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/sunxu/discavium/internal/archive"
)

func registerCoverRoutes(mux *http.ServeMux, s *archive.Store) {
	for _, target := range []struct{ path, kind string }{
		{"/api/releases/{id}/cover", "release"},
		{"/api/release-tracks/{id}/cover", "track"},
	} {
		mux.HandleFunc("GET "+target.path, func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			v, err := s.Cover(r.Context(), target.kind, id)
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
			var v *archive.CoverRequest
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			out, err := s.SetCover(r.Context(), target.kind, id, *v)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, out)
		})
		mux.HandleFunc("POST "+target.path+"/preview", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.CoverAdoption
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			image, body, err := s.PreviewCover(r.Context(), target.kind, id, *v)
			if err != nil {
				managementError(w, err)
				return
			}
			w.Header().Set("Content-Type", image.MIME)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Cover-SHA256", image.SHA256)
			_, _ = w.Write(body)
		})
		mux.HandleFunc("POST "+target.path+"/adopt", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			var v *archive.CoverAdoption
			if !decodeManagementJSON(w, r, &v) {
				return
			}
			if v == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			out, err := s.AdoptCover(r.Context(), target.kind, id, *v)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, out)
		})
		mux.HandleFunc("POST "+target.path+"/upload", func(w http.ResponseWriter, r *http.Request) {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || (media != "image/png" && media != "image/jpeg" && media != "application/octet-stream") {
				http.Error(w, "仅接受 JPEG/PNG 图片字节", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, archive.MaxCoverBytes)
			defer r.Body.Close()
			body, err := io.ReadAll(r.Body)
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					http.Error(w, "图片过大", http.StatusRequestEntityTooLarge)
				} else {
					http.Error(w, "图片读取失败", http.StatusBadRequest)
				}
				return
			}
			out, err := s.UploadCover(r.Context(), target.kind, id, body)
			if err != nil {
				managementError(w, err)
				return
			}
			writeJSON(w, out)
		})
		registerChildList(mux, target.path+"/history", func(ctx context.Context, id, after int64, limit int) ([]archive.CoverChange, error) {
			return s.CoverHistory(ctx, target.kind, id, after, limit)
		})
	}
	mux.HandleFunc("GET /api/cover-images/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		media, body, err := s.CoverBytes(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		w.Header().Set("Content-Type", media)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		_, _ = w.Write(body)
	})
}
