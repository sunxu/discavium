package main

import (
	"context"
	"net/http"
	"runtime"
	"strconv"
	"sync"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

const libraryConfigAPI = mountAPI + "/configs"

func registerVirtualLibraryRoutes(mux *http.ServeMux, s *archive.Store, mount *virtualmount.Manager, previews *virtualPreviewCache, operation *sync.Mutex) {
	registerLibraryPreviewRoutes(mux, s, mount, previews, operation)
	mux.HandleFunc("GET "+mountAPI+"/album-options", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var id int64
		if raw := q.Get("artist_id"); raw != "" {
			var err error
			id, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 0 {
				virtualMountError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.CollectionAlbum, error) {
			return s.CollectionAlbumsForArtist(ctx, q.Get("q"), q.Get("after_kind"), after, limit, id)
		}, func(err error) { virtualMountError(w, err) })
	})
	mux.HandleFunc("GET "+libraryConfigAPI, func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.VirtualLibraryConfig, error) {
			return s.VirtualLibraryConfigs(ctx, after, limit)
		})
	})
	mux.HandleFunc("GET "+libraryConfigAPI+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		cfg, err := s.VirtualLibraryConfig(r.Context(), id)
		if err != nil {
			virtualMountError(w, err)
			return
		}
		writeJSON(w, cfg)
	})
	mux.HandleFunc("GET "+mountAPI+"/last-path", func(w http.ResponseWriter, r *http.Request) {
		path, err := s.LastVirtualLibraryMountPath(r.Context())
		if err != nil {
			virtualMountError(w, err)
			return
		}
		writeJSON(w, map[string]string{"path": path, "os": runtime.GOOS})
	})
	save := func(w http.ResponseWriter, r *http.Request) {
		var cfg *archive.VirtualLibraryConfig
		if !decodeManagementJSON(w, r, &cfg) {
			return
		}
		if cfg == nil {
			virtualMountError(w, archive.ErrInvalidReleaseData)
			return
		}
		if r.Method == http.MethodPost {
			if cfg.ID != 0 || cfg.Revision != 0 {
				virtualMountError(w, archive.ErrInvalidReleaseData)
				return
			}
		} else {
			id, ok := managementID(w, r)
			if !ok {
				return
			}
			if cfg.ID != id || cfg.Revision <= 0 {
				virtualMountError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		var old archive.VirtualLibraryConfig
		var err error
		if cfg.ID > 0 {
			old, err = s.VirtualLibraryConfig(r.Context(), cfg.ID)
			if err != nil {
				virtualMountError(w, err)
				return
			}
		}
		out, err := s.SaveVirtualLibraryConfig(r.Context(), *cfg)
		if err != nil {
			virtualMountError(w, err)
			return
		}
		if old != out {
			previews.clear()
		}
		if old.ID > 0 && old.Settings != out.Settings {
			status, err := mount.TryStatus()
			if err != nil || status.ConfigID == out.ID {
				mount.MarkDirty()
			}
		}
		writeJSON(w, out)
	}
	mux.HandleFunc("POST "+libraryConfigAPI, tryMountOperation(operation, save))
	mux.HandleFunc("PUT "+libraryConfigAPI+"/{id}", tryMountOperation(operation, save))
	mux.HandleFunc("POST "+libraryConfigAPI+"/{id}/copy", tryMountOperation(operation, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Revision int64 `json:"revision"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || req.Revision <= 0 {
			virtualMountError(w, archive.ErrInvalidReleaseData)
			return
		}
		cfg, err := s.CopyVirtualLibraryConfig(r.Context(), id, req.Revision)
		if err != nil {
			virtualMountError(w, err)
			return
		}
		previews.clear()
		writeJSON(w, cfg)
	}))
	mux.HandleFunc("DELETE "+libraryConfigAPI+"/{id}", tryMountOperation(operation, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var req *struct {
			Revision int64 `json:"revision"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || req.Revision <= 0 {
			virtualMountError(w, archive.ErrInvalidReleaseData)
			return
		}
		status, err := mount.TryStatus()
		if err != nil {
			virtualMountError(w, err)
			return
		}
		if err = s.DeleteVirtualLibraryConfig(r.Context(), id, req.Revision, status.ConfigID); err != nil {
			virtualMountError(w, err)
			return
		}
		previews.clear()
		w.WriteHeader(http.StatusNoContent)
	}))
	// 主操作接受当前草稿而非前端自行拼接 release_ids。合法草稿先保存，
	// 后续准备/挂载失败不回滚用户的管理配置，也不冒充实际已发布状态。
	mux.HandleFunc("POST "+mountAPI+"/apply", tryMountOperation(operation, func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			Config archive.VirtualLibraryConfig `json:"config"`
			Path   string                       `json:"path"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || req.Config.ID <= 0 || req.Config.Revision <= 0 || req.Path == "" {
			virtualMountError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := libraryMountContext(w, r)
		defer cancel()
		previews.clear()
		defer previews.clear()
		var saved archive.VirtualLibraryConfig
		var prepared archive.VirtualLibraryPreparation
		err := mount.ApplyConfiguredWithDraft(ctx, req.Path, req.Config.ID, func(ctx context.Context) error {
			var err error
			saved, err = s.SaveVirtualLibraryConfig(ctx, req.Config)
			return err
		}, func(ctx context.Context, old virtualmount.Snapshot) (virtualmount.Snapshot, error) {
			var err error
			previous, _ := old.(*archive.VirtualSnapshot)
			prepared, err = s.PrepareVirtualLibrarySnapshot(ctx, saved.ID, saved.Revision, previous)
			if err != nil {
				return nil, err
			}
			return prepared.Snapshot, nil
		})
		if err != nil {
			// 客户端失败后必须重新取得保存配置和实际挂载状态。
			virtualMountError(w, err)
			return
		}
		status := mount.Status()
		if status.State != "mounted" || status.ConfigID != saved.ID {
			virtualMountError(w, virtualmount.ErrState)
			return
		}
		// 仅实际成功后记录规范路径；即使记录失败也不撤销已发布会话。
		if err := s.RememberVirtualLibraryMountPath(ctx, status.Path); err != nil {
			virtualMountError(w, err)
			return
		}
		status.ReleaseIDs = nil
		writeJSON(w, map[string]any{"config": saved, "status": status, "audio_stats": prepared.AudioStats, "audio_work": prepared.AudioWork, "issue_count": len(prepared.Issues)})
	}))
}
