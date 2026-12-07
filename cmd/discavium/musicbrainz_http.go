package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 只接受显式文字输入/MBID，不读取 Store、扫描根或音频。
// 外部调用独立响应期限；其他本机 API 保留原 15s 写超时。
type musicBrainzQuerySource interface {
	Status() musicbrainz.ServiceStatus
	Enable(string, string) error
	Disable()
	Search(context.Context, musicbrainz.SearchQuery) (musicbrainz.SourceResult[musicbrainz.SearchResult], error)
	Lookup(context.Context, string) (musicbrainz.SourceResult[musicbrainz.Release], error)
}

func registerMusicBrainzRoutes(mux *http.ServeMux, source musicBrainzQuerySource) {
	mux.HandleFunc("GET /api/musicbrainz/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, source.Status())
	})
	mux.HandleFunc("POST /api/musicbrainz/enable", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			Authorized bool   `json:"authorized"`
			Contact    string `json:"contact"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 4096) {
			return
		}
		if input == nil || !input.Authorized {
			http.Error(w, "需明确授权外部文字查询", http.StatusForbidden)
			return
		}
		// 当前构建使用真实修订标识；联系入口由操作者明确提供，
		// 不将未经核实的项目主页冒充有效联系地址。
		if err := source.Enable(currentBuildVersion().Revision, input.Contact); err != nil {
			musicBrainzError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, source.Status())
	})
	mux.HandleFunc("POST /api/musicbrainz/disable", func(w http.ResponseWriter, r *http.Request) {
		var input *struct{}
		if !decodeManagementJSONLimit(w, r, &input, 1024) {
			return
		}
		if input == nil {
			http.Error(w, "请求无效", http.StatusBadRequest)
			return
		}
		source.Disable()
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, source.Status())
	})
	mux.HandleFunc("POST /api/musicbrainz/search", func(w http.ResponseWriter, r *http.Request) {
		var input *musicbrainz.SearchQuery
		if !decodeManagementJSONLimit(w, r, &input, 8192) {
			return
		}
		if input == nil {
			http.Error(w, "请求无效", http.StatusBadRequest)
			return
		}
		if !musicBrainzDeadline(w) {
			return
		}
		value, err := source.Search(r.Context(), *input)
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		writeJSON(w, value)
	})
	mux.HandleFunc("POST /api/musicbrainz/lookup", func(w http.ResponseWriter, r *http.Request) {
		var input *struct {
			ID string `json:"id"`
		}
		if !decodeManagementJSONLimit(w, r, &input, 1024) {
			return
		}
		if input == nil {
			http.Error(w, "请求无效", http.StatusBadRequest)
			return
		}
		if !musicBrainzDeadline(w) {
			return
		}
		value, err := source.Lookup(r.Context(), input.ID)
		if err != nil {
			musicBrainzError(w, err)
			return
		}
		writeJSON(w, value)
	})
}

func musicBrainzDeadline(w http.ResponseWriter) bool {
	w.Header().Set("Cache-Control", "no-store")
	err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(95 * time.Second))
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		http.Error(w, "无法设置外部查询响应期限", http.StatusServiceUnavailable)
		return false
	}
	return true
}

func musicBrainzError(w http.ResponseWriter, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var e *musicbrainz.Error
	if !errors.As(err, &e) {
		http.Error(w, "MusicBrainz 查询失败", http.StatusBadGateway)
		return
	}
	status := http.StatusBadGateway
	switch e.Kind {
	case musicbrainz.Disabled:
		status = http.StatusForbidden
	case musicbrainz.Invalid:
		status = http.StatusBadRequest
	case musicbrainz.Busy:
		status = http.StatusConflict
	case musicbrainz.RateLimited:
		status = http.StatusTooManyRequests
	case musicbrainz.Canceled:
		status = http.StatusRequestTimeout
	case musicbrainz.Unavailable:
		status = http.StatusServiceUnavailable
	}
	http.Error(w, e.Error(), status)
}

// 仅明确的只读外部查询及临时会话控制不影响虚拟快照。
func isMusicBrainzQuery(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/api/musicbrainz/enable", "/api/musicbrainz/disable", "/api/musicbrainz/search", "/api/musicbrainz/lookup", "/api/musicbrainz/import-preview", "/api/musicbrainz/field-preview", "/api/musicbrainz/binding-preview", "/api/musicbrainz/cue-track-comparison":
		return true
	}
	return false
}
