package main

import (
	"context"
	"database/sql"
	"net/http"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/virtualmount"
)

type libraryTreeItem struct {
	CursorID  int64  `json:"cursor_id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	FileCount int    `json:"file_count"`
	TrackID   int64  `json:"track_id,omitempty"`
	HiddenID  int64  `json:"hidden_id,omitempty"`
}

type libraryIssueItem struct {
	CursorID int64 `json:"cursor_id"`
	archive.VirtualLibraryIssue
	Current *archive.VirtualIssueDisplay `json:"current,omitempty"`
}

// 单个有限生命周期的拟输出视图，树按目录分页；不向浏览器发送全量清单。
type libraryPreviewView struct {
	id           string
	snapshot     *archive.VirtualSnapshot
	tree         map[string][]*libraryTreeItem
	issues       []libraryIssueItem
	impact       *archive.VirtualLibraryImpact
	namingSample []archive.VirtualFile
}

func buildLibraryPreviewView(generation uint64, preparation archive.VirtualLibraryPreparation, published virtualmount.Snapshot) (*libraryPreviewView, error) {
	if preparation.Snapshot == nil {
		return nil, archive.ErrReleaseConflict
	}
	v := &libraryPreviewView{id: strconv.FormatUint(generation, 10) + "-" + preparation.Snapshot.ID(),
		snapshot: preparation.Snapshot, issues: []libraryIssueItem{}}
	files := preparation.Snapshot.Files()
	if len(files) > archive.MaxVirtualSnapshotTracks {
		return nil, archive.ErrInvalidReleaseData
	}
	v.namingSample = slices.Clone(files[:min(8, len(files))])
	var err error
	v.tree, err = buildLibraryPreviewTree(files)
	if err != nil {
		return nil, err
	}
	for i, issue := range preparation.Issues {
		v.issues = append(v.issues, libraryIssueItem{CursorID: int64(i + 1), VirtualLibraryIssue: issue})
	}
	if published != nil {
		impact, err := archive.CompareVirtualLibraryOutput(published.Files(), files)
		if err != nil {
			return nil, err
		}
		v.impact = &impact
	}
	return v, nil
}

func buildLibraryPreviewTree(files []archive.VirtualFile) (map[string][]*libraryTreeItem, error) {
	tree := map[string][]*libraryTreeItem{"": {}}
	dirs := map[string]*libraryTreeItem{}
	seen := map[string]bool{}
	for _, f := range files {
		if f.Path == "" || seen[f.Path] || path.Clean(f.Path) != f.Path || path.IsAbs(f.Path) {
			return nil, archive.ErrReleaseConflict
		}
		seen[f.Path] = true
		parts := strings.Split(f.Path, "/")
		parent := ""
		for _, name := range parts[:len(parts)-1] {
			full := name
			if parent != "" {
				full = parent + "/" + name
			}
			item := dirs[full]
			if item == nil {
				item = &libraryTreeItem{Name: name, Path: full, Directory: true}
				dirs[full] = item
				tree[parent] = append(tree[parent], item)
				tree[full] = []*libraryTreeItem{}
			}
			item.FileCount++
			parent = full
		}
		item := &libraryTreeItem{Name: parts[len(parts)-1], Path: f.Path, FileCount: 1, TrackID: f.TrackID, HiddenID: f.HTOAConfirmationID}
		if f.HTOAConfirmationID > 0 {
			item.TrackID = 0
		}
		tree[parent] = append(tree[parent], item)
	}
	for _, children := range tree {
		sort.Slice(children, func(i, j int) bool {
			a, b := children[i], children[j]
			if a.Directory != b.Directory {
				return a.Directory
			}
			return a.Name < b.Name
		})
		for i, child := range children {
			child.CursorID = int64(i + 1)
		}
	}
	return tree, nil
}

func previewPage[T any](items []T, after int64, limit int) []T {
	if after >= int64(len(items)) {
		return []T{}
	}
	return items[int(after):min(int(after)+limit, len(items))]
}

func registerLibraryPreviewRoutes(mux *http.ServeMux, s *archive.Store, mount *virtualmount.Manager, previews *virtualPreviewCache, operation *sync.Mutex) {
	const base = mountAPI + "/config-preview"
	mux.HandleFunc("POST "+base, tryMountOperation(operation, func(w http.ResponseWriter, r *http.Request) {
		var draft *archive.VirtualLibraryConfig
		if !decodeManagementJSON(w, r, &draft) {
			return
		}
		if draft == nil {
			virtualMountError(w, archive.ErrInvalidReleaseData)
			return
		}
		ctx, cancel := libraryMountContext(w, r)
		defer cancel()
		generation := previews.clear()
		var view *libraryPreviewView
		err := mount.WithPublishedSnapshot(ctx, func(old virtualmount.Snapshot) error {
			previous, _ := old.(*archive.VirtualSnapshot)
			prepared, err := s.PreviewVirtualLibrarySnapshot(ctx, *draft, previous)
			if err != nil {
				return err
			}
			view, err = buildLibraryPreviewView(generation, prepared, old)
			return err
		})
		if err != nil {
			virtualMountError(w, err)
			return
		}
		if err := ctx.Err(); err != nil {
			virtualMountError(w, err)
			return
		}
		if !previews.storeLibrary(generation, view) {
			virtualMountError(w, archive.ErrReleaseConflict)
			return
		}
		var counts *archive.VirtualLibraryImpactCounts
		if view.impact != nil {
			counts = &view.impact.Counts
		}
		writeJSON(w, map[string]any{"preview_id": view.id, "stats": view.snapshot.Stats(), "issue_count": len(view.issues),
			"naming_sample": view.namingSample, "impact": counts})
	}))
	viewFor := func(w http.ResponseWriter, r *http.Request) *libraryPreviewView {
		view := previews.getLibrary(r.PathValue("id"))
		if view == nil {
			http.Error(w, "预览已失效，请重新计算", http.StatusNotFound)
		}
		return view
	}
	mux.HandleFunc("GET "+base+"/{id}/tree", func(w http.ResponseWriter, r *http.Request) {
		view := viewFor(w, r)
		if view == nil {
			return
		}
		servePageWithError(w, r, func(_ context.Context, after int64, limit int) ([]*libraryTreeItem, error) {
			items, ok := view.tree[r.URL.Query().Get("parent")]
			if !ok {
				return nil, sql.ErrNoRows
			}
			return previewPage(items, after, limit), nil
		}, func(err error) { virtualMountError(w, err) })
	})
	// 游标只对当前预览有效。返回上一个工作区时按精确身份重新定位，
	// 不接受旧游标、显示标题或只匹配发行的近似结果。
	mux.HandleFunc("GET "+base+"/{id}/issues/locate", func(w http.ResponseWriter, r *http.Request) {
		view := viewFor(w, r)
		if view == nil {
			return
		}
		query := r.URL.Query()
		releaseID, releaseErr := strconv.ParseInt(query.Get("release_id"), 10, 64)
		trackID, trackErr := strconv.ParseInt(query.Get("track_id"), 10, 64)
		reason := query.Get("reason")
		if releaseErr != nil || releaseID <= 0 || trackErr != nil || trackID < 0 || reason == "" {
			virtualMountError(w, archive.ErrInvalidReleaseData)
			return
		}
		rows := []libraryIssueItem{}
		for _, item := range view.issues {
			if item.ReleaseID == releaseID && item.TrackID == trackID && item.Reason == reason {
				rows = append(rows, item)
				if len(rows) > 1 { // 多个匹配时不得猜测具体问题。
					break
				}
			}
		}
		writeJSON(w, rows)
	})
	mux.HandleFunc("GET "+base+"/{id}/issues", func(w http.ResponseWriter, r *http.Request) {
		view := viewFor(w, r)
		if view == nil {
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]libraryIssueItem, error) {
			rows := view.issues
			if raw := r.URL.Query().Get("group_id"); raw != "" {
				id, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || id <= 0 {
					return nil, archive.ErrInvalidReleaseData
				}
				rows = []libraryIssueItem{}
				for _, item := range view.issues {
					if item.GroupID == id {
						rows = append(rows, item)
					}
				}
			}
			items := slices.Clone(previewPage(rows, after, limit))
			issues := []archive.VirtualIssue{}
			for _, item := range items {
				if item.TrackID > 0 {
					issues = append(issues, archive.VirtualIssue{TrackID: item.TrackID, Reason: item.Reason})
				}
			}
			current, err := s.DescribeVirtualIssues(ctx, issues)
			if err != nil {
				return nil, err
			}
			byTrack := map[int64]*archive.VirtualIssueDisplay{}
			for i := range current {
				byTrack[current[i].TrackID] = &current[i]
			}
			for i := range items {
				items[i].Current = byTrack[items[i].TrackID]
			}
			return items, nil
		}, func(err error) { virtualMountError(w, err) })
	})
	mux.HandleFunc("GET "+base+"/{id}/impact", func(w http.ResponseWriter, r *http.Request) {
		view := viewFor(w, r)
		if view == nil {
			return
		}
		if view.impact == nil {
			http.Error(w, "没有可比较的实际挂载", http.StatusConflict)
			return
		}
		servePage(w, r, func(_ context.Context, after int64, limit int) ([]archive.VirtualLibraryChange, error) {
			return previewPage(view.impact.Changes, after, limit), nil
		})
	})
}
