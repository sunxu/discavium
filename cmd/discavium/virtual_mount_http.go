package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

const mountAPI = "/api/virtual-mount"

func markMountChanges(next http.Handler, mount *virtualmount.Manager) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, mountAPI) && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			// Even an uncertain response may have committed a change.
			defer mount.MarkDirty()
		}
		next.ServeHTTP(w, r)
	})
}

func virtualMountError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, archive.ErrVirtualPreparationBusy):
		http.Error(w, "已有虚拟快照准备任务，请重试", http.StatusConflict)
	case errors.Is(err, virtualmount.ErrBusy), errors.Is(err, virtualmount.ErrState), errors.Is(err, virtualmount.ErrUncertain), errors.Is(err, archive.ErrVirtualMountPath), errors.Is(err, archive.ErrReleaseConflict):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		http.Error(w, "操作超时；请检查实际挂载状态", http.StatusRequestTimeout)
	default:
		managementError(w, err)
	}
}

// Mount preparation may require reading up to the bounded snapshot limit.
// Only these explicit requests get a longer response deadline.
func mountContext(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	return context.WithTimeout(r.Context(), 2*time.Minute)
}

func registerVirtualMountRoutes(mux *http.ServeMux, s *archive.Store, mount *virtualmount.Manager) {
	mux.HandleFunc("GET "+mountAPI, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, mount.Status())
	})
	type selection struct {
		ReleaseIDs []int64 `json:"release_ids"`
	}
	mux.HandleFunc("POST "+mountAPI+"/preview", func(w http.ResponseWriter, r *http.Request) {
		var req *selection
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		v, err := s.PrepareVirtualSnapshot(ctx, req.ReleaseIDs)
		if err != nil {
			virtualMountError(w, err)
			return
		}
		writeJSON(w, map[string]any{"snapshot_id": v.ID(), "files": v.Files(), "issues": v.Issues(), "stats": v.Stats()})
	})
	mux.HandleFunc("POST "+mountAPI+"/mount", func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			selection
			Path string `json:"path"`
		}
		if !decodeManagementJSON(w, r, &req) {
			return
		}
		if req == nil || req.Path == "" {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		if err := mount.Mount(ctx, req.Path, req.ReleaseIDs); err != nil {
			virtualMountError(w, err)
			return
		}
		writeJSON(w, mount.Status())
	})
	for name, action := range map[string]func(context.Context) error{"check": mount.CheckPending, "refresh": mount.Refresh, "unmount": mount.Unmount} {
		mux.HandleFunc("POST "+mountAPI+"/"+name, func(w http.ResponseWriter, r *http.Request) {
			var req *struct{}
			if !decodeManagementJSON(w, r, &req) {
				return
			}
			if req == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			ctx, cancel := mountContext(w, r)
			defer cancel()
			if err := action(ctx); err != nil {
				virtualMountError(w, err)
				return
			}
			writeJSON(w, mount.Status())
		})
	}
}

// Do not close the database or kill a serving mount on Ctrl-C. Keep the
// existing session and reservation until a normal unmount is confirmed.
func shutdownMount(mount *virtualmount.Manager) {
	mount.BeginShutdown()
	last := ""
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := mount.Unmount(ctx)
		cancel()
		if err == nil {
			return
		}
		if err.Error() != last {
			slog.Warn("等待安全卸载；请关闭正在使用虚拟曲库的程序", "error_type", logErrorType(err))
			last = err.Error()
		}
		time.Sleep(500 * time.Millisecond)
	}
}
