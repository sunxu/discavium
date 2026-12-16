package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/archive"
	"modernc.org/sqlite"
)

// 服务仍只监听 loopback；Host 校验防 DNS rebinding，写入需明确同源意图。
func localAPIHandler(next http.Handler, addr, localhost string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr && r.Host != localhost {
			http.Error(w, "Host 无效", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			origin := r.Header.Get("Origin")
			site := r.Header.Get("Sec-Fetch-Site")
			if r.Header.Get("X-Discavium-Write") != "1" || (origin != "" && origin != "http://"+r.Host) || (site != "" && site != "same-origin" && site != "none") {
				http.Error(w, "拒绝跨站或未明确授权的写入请求", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func decodeManagementJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	return decodeManagementJSONLimit(w, r, value, 1<<20)
}

func decodeManagementJSONLimit(w http.ResponseWriter, r *http.Request, value any, maxBytes int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "仅接受 application/json", http.StatusUnsupportedMediaType)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(value); err == nil {
		if err = decoder.Decode(new(any)); err == io.EOF {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "请求体过大", http.StatusRequestEntityTooLarge)
	} else {
		http.Error(w, "JSON 请求无效", http.StatusBadRequest)
	}
	return false
}

func managementID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID 无效", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func managementError(w http.ResponseWriter, err error) {
	var sqliteErr *sqlite.Error
	switch {
	case errors.Is(err, archive.ErrInvalidReleaseData):
		http.Error(w, "发行资料参数无效", http.StatusBadRequest)
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "记录不存在", http.StatusNotFound)
	case errors.Is(err, archive.ErrReleaseConflict), errors.As(err, &sqliteErr) && sqliteErr.Code()&255 == 19:
		http.Error(w, "关系或位置冲突", http.StatusConflict)
	default:
		slog.Error("发行资料操作失败", "error_type", logErrorType(err))
		http.Error(w, "操作失败", http.StatusInternalServerError)
	}
}

// 仅复用六类具体实体相同的 HTTP 解码和响应行为，SQL 仍由各业务方法负责。
func registerEntity[T any](mux *http.ServeMux, path string, list func(context.Context, int64, int) ([]T, error), get func(context.Context, int64) (T, error), create func(context.Context, T) (T, error), update func(context.Context, T) error, bindID func(*T, int64) bool) {
	if list != nil {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			servePage(w, r, list)
		})
	}
	mux.HandleFunc("GET "+path+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := get(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var v *T
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		out, err := create(r.Context(), *v)
		if err != nil {
			managementError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, out)
	})
	mux.HandleFunc("PUT "+path+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v *T
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if v == nil || !bindID(v, id) {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		if _, err := get(r.Context(), id); err != nil {
			managementError(w, err)
			return
		}
		if err := update(r.Context(), *v); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func registerNamedSearch[T any](mux *http.ServeMux, path string, search func(context.Context, string, int64, int) ([]T, error)) {
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(q) > 4096 {
			http.Error(w, "搜索条件过长", http.StatusBadRequest)
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]T, error) {
			return search(ctx, q, after, limit)
		})
	})
}

func registerChildList[T any](mux *http.ServeMux, path string, list func(context.Context, int64, int64, int) ([]T, error)) {
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		servePage(w, r, func(ctx context.Context, after int64, limit int) ([]T, error) {
			return list(ctx, id, after, limit)
		})
	})
}

func registerCreditRoutes(mux *http.ServeMux, path string, get func(context.Context, int64) ([]archive.ArtistCredit, error), set func(context.Context, int64, []archive.ArtistCredit) error) {
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		v, err := get(r.Context(), id)
		if err != nil {
			managementError(w, err)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("PUT "+path, func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		var v []archive.ArtistCredit
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		if err := set(r.Context(), id, v); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// 新组合查询使用独立入口；旧 q 与挂载选择语义不变。
func registerReleaseQuery(mux *http.ServeMux, s *archive.Store) {
	mux.HandleFunc("GET /api/releases/query", func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		q := archive.ReleaseQuery{Text: values.Get("q"), Title: values.Get("title"), Artist: values.Get("artist"), Label: values.Get("label"), CatalogNumber: values.Get("catalog_number"), Holding: values.Get("holding")}
		for key, v := range values {
			if len(v) != 1 {
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
			switch key {
			case "q", "title", "artist", "label", "catalog_number", "holding", "after", "limit":
			case "view":
				if v[0] != "collection" {
					managementError(w, archive.ErrInvalidReleaseData)
					return
				}
			case "id", "artist_id", "group_id":
				id, err := strconv.ParseInt(v[0], 10, 64)
				if err != nil || id <= 0 {
					managementError(w, archive.ErrInvalidReleaseData)
					return
				}
				switch key {
				case "id":
					q.ID = id
				case "artist_id":
					q.ArtistID = id
				case "group_id":
					q.GroupID = id
				}
			case "source_conflict", "unassociated_track":
				if v[0] != "true" && v[0] != "false" {
					managementError(w, archive.ErrInvalidReleaseData)
					return
				}
				if key == "source_conflict" {
					q.SourceConflict = v[0] == "true"
				} else {
					q.UnassociatedTrack = v[0] == "true"
				}
			case "ungrouped":
				if v[0] != "true" && v[0] != "false" {
					managementError(w, archive.ErrInvalidReleaseData)
					return
				}
				q.Ungrouped = v[0] == "true"
			default:
				managementError(w, archive.ErrInvalidReleaseData)
				return
			}
		}
		if values.Get("view") == "collection" {
			servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.CollectionRelease, error) {
				return s.CollectionReleases(ctx, q, after, limit)
			}, func(err error) { managementError(w, err) })
			return
		}
		servePageWithError(w, r, func(ctx context.Context, after int64, limit int) ([]archive.Release, error) {
			return s.QueryReleases(ctx, q, after, limit)
		}, func(err error) { managementError(w, err) })
	})
}

func registerReleaseRoutes(mux *http.ServeMux, s *archive.Store) {
	registerReleaseQuery(mux, s)
	registerReleasePreferenceRoutes(mux, s)
	registerAssociationRoutes(mux, s)
	registerTagPreviewRoutes(mux, s)
	registerMetadataRoutes(mux, s)
	registerCoverRoutes(mux, s)
	registerCollectionRoutes(mux, s)
	registerArtistManagementRoutes(mux, s)
	registerNamedSearch(mux, "/api/artists", s.SearchArtists)
	registerEntity(mux, "/api/artists", nil, s.Artist, s.CreateArtist, s.UpdateArtist, func(v *archive.Artist, id int64) bool {
		if v.ID != 0 && v.ID != id {
			return false
		}
		v.ID = id
		return true
	})
	registerNamedSearch(mux, "/api/release-groups", s.SearchReleaseGroups)
	registerEntity(mux, "/api/release-groups", nil, s.ReleaseGroup, s.CreateReleaseGroup, s.UpdateReleaseGroup, func(v *archive.ReleaseGroup, id int64) bool {
		if v.ID != 0 && v.ID != id {
			return false
		}
		v.ID = id
		return true
	})
	registerEntity(mux, "/api/releases", nil, s.Release, s.CreateRelease, s.UpdateRelease, func(v *archive.Release, id int64) bool {
		if v.ID != 0 && v.ID != id {
			return false
		}
		v.ID = id
		return true
	})
	registerEntity(mux, "/api/discs", nil, s.Disc, s.CreateDisc, s.UpdateDisc, func(v *archive.Disc, id int64) bool {
		if v.ID != 0 && v.ID != id {
			return false
		}
		v.ID = id
		return true
	})
	registerEntity(mux, "/api/release-tracks", nil, s.ReleaseTrack, s.CreateReleaseTrack, s.UpdateReleaseTrack, func(v *archive.ReleaseTrack, id int64) bool {
		if v.ID != 0 && v.ID != id {
			return false
		}
		v.ID = id
		return true
	})
	registerNamedSearch(mux, "/api/recordings", s.SearchRecordings)
	registerEntity(mux, "/api/recordings", nil, s.Recording, s.CreateRecording, s.UpdateRecording, func(v *archive.Recording, id int64) bool {
		if v.ID != 0 && v.ID != id {
			return false
		}
		v.ID = id
		return true
	})
	registerChildList(mux, "/api/releases/{id}/discs", s.Discs)
	registerChildList(mux, "/api/discs/{id}/tracks", s.ReleaseTracks)
	registerChildList(mux, "/api/discs/{id}/track-evidence", s.DiscTrackEvidencePage)
	registerReleaseDetailRoutes(mux, s)
	registerChildList(mux, "/api/releases/{id}/group-changes", s.ReleaseGroupChanges)
	registerCreditRoutes(mux, "/api/releases/{id}/credits", s.ReleaseCredits, s.SetReleaseCredits)
	registerCreditRoutes(mux, "/api/release-tracks/{id}/credits", s.TrackCredits, s.SetTrackCredits)
	mux.HandleFunc("PUT /api/releases/{id}/group", func(w http.ResponseWriter, r *http.Request) {
		id, ok := managementID(w, r)
		if !ok {
			return
		}
		// 两个值必须显式提供；null 表示未知或解除，不能把遗漏字段当作清除。
		var v struct {
			Expected json.RawMessage `json:"expected_group_id"`
			Target   json.RawMessage `json:"group_id"`
		}
		if !decodeManagementJSON(w, r, &v) {
			return
		}
		var expected, target *int64
		if json.Unmarshal(v.Expected, &expected) != nil || json.Unmarshal(v.Target, &target) != nil {
			managementError(w, archive.ErrInvalidReleaseData)
			return
		}
		if err := s.ChangeReleaseGroup(r.Context(), id, expected, target); err != nil {
			managementError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
