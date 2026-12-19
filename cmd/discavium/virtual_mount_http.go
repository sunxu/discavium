package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
	"github.com/sunxu/discavium/internal/virtualname"
)

const mountAPI = "/api/virtual-mount"

// 十万正 int64 ID 最多约 2 MB；4 MiB 留出 JSON 空白和路径空间。
// 仅挂载选择入口使用，普通管理请求仍为 1 MiB。
const maxMountSelectionBytes = 4 << 20

// 封面预览使用受同源校验保护的 POST，但不修改管理数据或挂载状态。
func isCoverPreviewRequest(r *http.Request) bool {
	p := strings.Split(r.URL.Path, "/")
	return r.Method == http.MethodPost && len(p) == 6 && p[0] == "" && p[1] == "api" &&
		(p[2] == "releases" || p[2] == "release-tracks") && p[3] != "" && p[4] == "cover" && p[5] == "preview"
}

// 备份及隔离恢复不修改当前管理库或挂载快照。
func isBackupOperation(r *http.Request) bool {
	return r.Method == http.MethodPost && (r.URL.Path == backupAPI || r.URL.Path == backupAPI+"/verify" || r.URL.Path == backupAPI+"/restore")
}

// CUE 预览与确认分离：只读预览不使已发布快照变脏。
func isCUEPreviewRequest(r *http.Request) bool {
	p := strings.Split(r.URL.Path, "/")
	return r.Method == http.MethodPost && len(p) == 5 && p[0] == "" && p[1] == "api" && p[2] == "archives" && p[3] != "" && p[4] == "cue-preview"
}

func markMountChanges(next http.Handler, mount *virtualmount.Manager, previews *virtualPreviewCache) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, mountAPI) && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && !isCoverPreviewRequest(r) && !isCUEPreviewRequest(r) && !isBackupOperation(r) && !isMusicBrainzQuery(r) && !isCollectionMetadataOnlyWrite(r) && !(r.Method == http.MethodPost && r.URL.Path == releaseBatchAPI+"/preview") && !(r.Method == http.MethodPost && r.URL.Path == "/api/system/config/validate") {
			previews.clear()
			defer previews.clear()
			// 即使响应不确定，管理修改也可能已经提交。
			defer mount.MarkDirty()
		}
		next.ServeHTTP(w, r)
	})
}

func virtualMountError(w http.ResponseWriter, err error) {
	var rule *virtualname.RuleError
	var pathError *archive.MountPathError
	switch {
	case errors.As(err, &pathError):
		http.Error(w, pathError.Error(), http.StatusConflict)
	case errors.As(err, &rule):
		// Only the naming compiler's domain errors cross this boundary.
		http.Error(w, "命名规则/"+rule.Field+": "+rule.Error(), http.StatusBadRequest)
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

// 极端分布刷新的 Store 准备及两次发布前核验估算约207秒，不含OS动作。
// 同步工作预算5分钟，另留5秒发送结果；普通请求仍使用服务器原期限。
const mountWorkTimeout = 5 * time.Minute

func mountContext(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	return mountContextWithBudget(w, r, mountWorkTimeout)
}

// 配置化操作包含首次冷准备。实测混合十万首冷准备约 863 秒，
// 旧5分钟仅适用于旧入口。保留有界同步请求、取消及唯一准备槽。
const libraryWorkTimeout = 30 * time.Minute

func libraryMountContext(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	return mountContextWithBudget(w, r, libraryWorkTimeout)
}

func mountContextWithBudget(w http.ResponseWriter, r *http.Request, budget time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	deadline, _ := ctx.Deadline()
	_ = http.NewResponseController(w).SetWriteDeadline(deadline.Add(5 * time.Second))
	return ctx, cancel
}

// 不排队、不自动重试。仅串行化本机挂载管理请求，不阻塞已发布文件读取。
func tryMountOperation(gate *sync.Mutex, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !gate.TryLock() {
			http.Error(w, "已有挂载管理操作，请读取实际状态", http.StatusConflict)
			return
		}
		defer gate.Unlock()
		next(w, r)
	}
}

func writeMountStatus(w http.ResponseWriter, mount *virtualmount.Manager) {
	status, err := mount.TryStatus()
	if err != nil {
		virtualMountError(w, err)
		return
	}
	writeJSON(w, status)
}

func registerVirtualMountRoutes(mux *http.ServeMux, s *archive.Store, mount *virtualmount.Manager, previews *virtualPreviewCache) {
	var operation sync.Mutex
	registerVirtualLibraryRoutes(mux, s, mount, previews, &operation)
	mux.HandleFunc("GET "+mountAPI, func(w http.ResponseWriter, r *http.Request) {
		writeMountStatus(w, mount)
	})
	mux.HandleFunc("GET "+mountAPI+"/published/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		servePageWithError(w, r, func(_ context.Context, after int64, limit int) ([]archive.VirtualFile, error) {
			return mount.FilesPage(r.PathValue("id"), after, limit)
		}, func(err error) { virtualMountError(w, err) })
	})
	mux.HandleFunc("GET "+mountAPI+"/published/{id}/issues", func(w http.ResponseWriter, r *http.Request) {
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.VirtualIssueDisplay, error) {
			issues, err := mount.IssuesPage(r.PathValue("id"), after, limit)
			if err != nil {
				return nil, err
			}
			return s.DescribeVirtualIssues(ctx, issues)
		}, func(err error) { virtualMountError(w, err) })
	})
	mux.HandleFunc("GET "+mountAPI+"/previews/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		v := previews.get(r.PathValue("id"))
		if v == nil {
			http.Error(w, "预览已失效，请重新预览", http.StatusNotFound)
			return
		}
		servePage(w, r, func(_ context.Context, after int64, limit int) ([]archive.VirtualFile, error) {
			return v.FilesPage(after, limit), nil
		})
	})
	mux.HandleFunc("GET "+mountAPI+"/previews/{id}/issues", func(w http.ResponseWriter, r *http.Request) {
		v := previews.get(r.PathValue("id"))
		if v == nil {
			http.Error(w, "预览已失效，请重新预览", http.StatusNotFound)
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]archive.VirtualIssueDisplay, error) {
			return s.DescribeVirtualIssues(ctx, v.IssuesPage(after, limit))
		})
	})
	mux.HandleFunc("GET "+mountAPI+"/selection", func(w http.ResponseWriter, r *http.Request) {
		ids, err := s.MountReleaseSelection(r.Context(), r.URL.Query().Get("q"))
		if errors.Is(err, archive.ErrInvalidReleaseData) {
			http.Error(w, "搜索结果超过当前挂载选择上限或搜索条件无效；请缩小范围", http.StatusBadRequest)
			return
		}
		if err != nil {
			virtualMountError(w, err)
			return
		}
		writeJSON(w, ids)
	})
	type selection struct {
		ReleaseIDs []int64 `json:"release_ids"`
	}
	// 显式、有限、同步准备；不会创建会话或预览，不自动挂载。
	for _, name := range []string{"preparation", "prepare"} {
		mux.HandleFunc("POST "+mountAPI+"/"+name, tryMountOperation(&operation, func(w http.ResponseWriter, r *http.Request) {
			var req *selection
			if !decodeManagementJSONLimit(w, r, &req, maxMountSelectionBytes) {
				return
			}
			if req == nil {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			ctx, cancel := mountContext(w, r)
			defer cancel()
			var progress archive.ProjectionPreparationProgress
			var err error
			if name == "prepare" {
				progress, err = s.PrepareProjectionStep(ctx, req.ReleaseIDs)
			} else {
				progress, err = s.ProjectionPreparationStatus(ctx, req.ReleaseIDs)
			}
			if err != nil {
				virtualMountError(w, err)
				return
			}
			writeJSON(w, progress)
		}))
	}
	mux.HandleFunc("POST "+mountAPI+"/preview", tryMountOperation(&operation, func(w http.ResponseWriter, r *http.Request) {
		var req *selection
		if !decodeManagementJSONLimit(w, r, &req, maxMountSelectionBytes) {
			return
		}
		if req == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		generation := previews.clear()
		status, err := mount.TryStatus()
		if err != nil {
			virtualMountError(w, err)
			return
		}
		if status.State != "idle" || status.Closing {
			virtualMountError(w, virtualmount.ErrState)
			return
		}
		v, err := s.PrepareMountSnapshot(ctx, req.ReleaseIDs)
		if err != nil {
			virtualMountError(w, err)
			return
		}
		if ctx.Err() != nil {
			virtualMountError(w, ctx.Err())
			return
		}
		if !previews.store(generation, v) {
			virtualMountError(w, archive.ErrReleaseConflict)
			return
		}
		writeJSON(w, map[string]any{"snapshot_id": v.ID(), "stats": v.Stats()})
	}))
	mux.HandleFunc("POST "+mountAPI+"/mount", tryMountOperation(&operation, func(w http.ResponseWriter, r *http.Request) {
		var req *struct {
			selection
			Path string `json:"path"`
		}
		if !decodeManagementJSONLimit(w, r, &req, maxMountSelectionBytes) {
			return
		}
		if req == nil || req.Path == "" {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := mountContext(w, r)
		defer cancel()
		previews.clear()
		defer previews.clear()
		if err := mount.Mount(ctx, req.Path, req.ReleaseIDs); err != nil {
			virtualMountError(w, err)
			return
		}
		writeMountStatus(w, mount)
	}))
	for name, action := range map[string]func(context.Context) error{"check": mount.CheckPending, "refresh": mount.Refresh, "unmount": mount.Unmount} {
		mux.HandleFunc("POST "+mountAPI+"/"+name, tryMountOperation(&operation, func(w http.ResponseWriter, r *http.Request) {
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
			previews.clear()
			defer previews.clear()
			if err := action(ctx); err != nil {
				virtualMountError(w, err)
				return
			}
			writeMountStatus(w, mount)
		}))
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
