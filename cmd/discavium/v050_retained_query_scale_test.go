package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

func v050ScaleQueryCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type v050ScaleQueryCase struct {
	name  string
	path  string
	files bool
	want  []int64
}

func v050ScaleExpectedPage(size, after int64, include func(int64) bool) []int64 {
	out := make([]int64, 0, 100)
	for i := after + 1; i <= size && len(out) < 100; i++ {
		if include(i) {
			out = append(out, i)
		}
	}
	return out
}

func v050ScaleQueryHandler(s *archive.Store) http.Handler {
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	registerReleaseRoutes(mux, s)
	return localAPIHandler(mux, "localhost:18590", "localhost:18590")
}

// 计时覆盖真实 HTTP 路由、Store 查询、JSON 序列化；不包含网络传输或浏览器绘制。
func v050ScaleQueryOnce(t *testing.T, h http.Handler, c v050ScaleQueryCase) time.Duration {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, c.path, nil)
	r.Host = "localhost:18590"
	w := httptest.NewRecorder()
	start := time.Now()
	h.ServeHTTP(w, r)
	elapsed := time.Since(start)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", c.name, w.Code, w.Body.String())
	}
	var rows []struct {
		ID         int64 `json:"id"`
		LocationID int64 `json:"location_id"`
	}
	v050ScaleQueryCheck(t, json.Unmarshal(w.Body.Bytes(), &rows))
	got := make([]int64, 0, len(rows))
	for _, row := range rows {
		if c.files {
			got = append(got, row.LocationID)
		} else {
			got = append(got, row.ID)
		}
	}
	if !reflect.DeepEqual(got, c.want) {
		t.Fatalf("%s: 分页结果不符合独立编号真值 got=%v want=%v", c.name, got, c.want)
	}
	return elapsed
}

func v050ScaleP95(samples []time.Duration) float64 {
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	// nearest-rank，第 ceil(0.95*n) 个样本。
	return float64(samples[(95*len(samples)+99)/100-1]) / float64(time.Millisecond)
}

func TestV050RetainedReleaseQueryScale(t *testing.T) {
	data := os.Getenv("DISCAVIUM_V050_QUERY_DATA")
	if data != "/mnt/discavium-v050-query-data" {
		t.Fatal("仅允许显式隔离新版管理库")
	}
	ctx := t.Context()
	raw, err := os.ReadFile(filepath.Join(data, "release_ids.json"))
	v050ScaleQueryCheck(t, err)
	var ids []int64
	v050ScaleQueryCheck(t, json.Unmarshal(raw, &ids))
	const size int64 = 100000
	const samples = 20
	if int64(len(ids)) != size {
		t.Fatal("发行数量不符", len(ids))
	}
	for i, id := range ids {
		if id != int64(i+1) {
			t.Fatal("历史编号真值不符", i, id)
		}
	}
	all := func(int64) bool { return true }
	first := v050ScaleExpectedPage(size, 0, all)
	deep := v050ScaleExpectedPage(size, size-100, all)
	empty := []int64{}
	cases := []v050ScaleQueryCase{
		{"legacy_first", "/api/releases?limit=100", false, first},
		{"legacy_deep", fmt.Sprintf("/api/releases?limit=100&after=%d", size-100), false, deep},
		{"legacy_rare", "/api/releases?limit=100&q=99999", false, []int64{size}},
		{"legacy_empty", "/api/releases?limit=100&q=absent-token", false, empty},
		{"typed_first", "/api/releases/query?limit=100", false, first},
		{"typed_deep", fmt.Sprintf("/api/releases/query?limit=100&after=%d", size-100), false, deep},
		{"typed_width", "/api/releases/query?limit=100&title=%EF%BC%A3%EF%BC%93%20%EF%BC%A1%EF%BC%AC%EF%BC%A2%EF%BC%B5%EF%BC%AD", false, first},
		{"typed_rare", "/api/releases/query?limit=100&title=99999", false, []int64{size}},
		{"typed_empty", "/api/releases/query?limit=100&q=absent-token", false, empty},
		{"typed_combined", "/api/releases/query?limit=100&title=99999&ungrouped=true&holding=unknown", false, []int64{size}},
		{"holding_unknown", "/api/releases/query?limit=100&holding=unknown", false, first},
		{"holding_held", "/api/releases/query?limit=100&holding=held", false, empty},
		{"holding_unassociated", "/api/releases/query?limit=100&holding=unassociated", false, empty},
		{"source_conflict", "/api/releases/query?limit=100&source_conflict=true", false, empty},
		{"unassociated_track", "/api/releases/query?limit=100&unassociated_track=true", false, empty},
		{"typed_exact_last", "/api/releases/query?limit=100&id=100000", false, []int64{size}},
		{"typed_exact_wrong_title", "/api/releases/query?limit=100&id=100000&title=absent-token", false, empty},
	}
	for _, c := range cases {
		cold := make([]time.Duration, 0, samples)
		warm := make([]time.Duration, 0, samples)
		for i := 0; i < samples; i++ {
			s, err := archive.Open(ctx, data)
			v050ScaleQueryCheck(t, err)
			h := v050ScaleQueryHandler(s)
			// 沿用 N09 的连接冷定义，不清 OS 缓存，不包含 Open。
			cold = append(cold, v050ScaleQueryOnce(t, h, c))
			warm = append(warm, v050ScaleQueryOnce(t, h, c))
			v050ScaleQueryCheck(t, s.Close())
		}
		cp, wp := v050ScaleP95(cold), v050ScaleP95(warm)
		t.Logf("V050_QUERY_SCALE releases=%d tracks=%d files=%d query=%s rows=%d samples=%d cold_p95_ms=%.3f warm_p95_ms=%.3f correct=true", size, size, size, c.name, len(c.want), samples, cp, wp)
		if cp > 3000 || wp > 1000 {
			t.Errorf("%s 超出批准候选时延目标", c.name)
		}
	}
	info, err := os.Stat(filepath.Join(data, "discavium.db"))
	v050ScaleQueryCheck(t, err)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("V050_QUERY_ENV os=%s arch=%s go=%s db_bytes=%d heap_live_bytes=%d rss_bytes=%d cold=connection_only fixture=retained_audio_new_database no_audio_generation=true", runtime.GOOS, runtime.GOARCH, runtime.Version(), info.Size(), m.HeapAlloc, capacityRSS())
	if !t.Failed() {
		t.Log("V050_QUERY_SCALE_PASS releases=100000 tracks=100000 cases=17 samples_per_mode=20 http_handler=true correct=true approved_latency_targets=true connection_cold=true source_reused=true new_database=true")
	}
}

func TestV050RetainedReleaseQuerySeed(t *testing.T) {
	data := os.Getenv("DISCAVIUM_V050_QUERY_DATA")
	if data != "/mnt/discavium-v050-query-data" {
		t.Fatal("仅允许显式隔离新版管理库")
	}
	entries, err := os.ReadDir(data)
	v050ScaleQueryCheck(t, err)
	if len(entries) != 0 {
		t.Fatal("不得覆盖已有新版夹具")
	}
	root := "/mnt/discavium-capacity-fixture/source"
	entries, err = os.ReadDir(root)
	v050ScaleQueryCheck(t, err)
	if len(entries) != 100000 {
		t.Fatal("历史普通原件数量不符", len(entries))
	}
	ctx := t.Context()
	s, err := archive.Open(ctx, data)
	v050ScaleQueryCheck(t, err)
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	start := time.Now()
	ids, sources := capacityMountRegister(t, ctx, s, root, 100000)
	if len(ids) != 100000 || len(sources) != 100000 {
		t.Fatal("新版登记不完整", len(ids), len(sources))
	}
	for i, id := range ids {
		if id != int64(i+1) {
			t.Fatal("新版独立编号真值不符", i, id)
		}
	}
	v050ScaleQueryCheck(t, s.Close())
	s = nil
	body, err := json.Marshal(ids)
	v050ScaleQueryCheck(t, err)
	v050ScaleQueryCheck(t, os.WriteFile(filepath.Join(data, "release_ids.json"), body, 0600))
	t.Logf("V050_RETAINED_QUERY_SEED_PASS releases=100000 tracks=100000 sources=100000 seed_ms=%d no_originals_generated=true new_database=true", time.Since(start).Milliseconds())
}
