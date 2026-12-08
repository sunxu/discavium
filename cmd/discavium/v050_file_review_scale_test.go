package main

import (
	"context"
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
	registerVerificationRoutes(mux, s, context.Background())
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

func TestV050RetainedFileReviewScale(t *testing.T) {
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
		{"no_baseline_first", "/api/files/review?state=no_baseline&limit=100", true, first},
		{"no_baseline_deep", fmt.Sprintf("/api/files/review?state=no_baseline&limit=100&after=%d", size-100), true, deep},
		{"no_baseline_end", "/api/files/review?state=no_baseline&limit=100&after=100000", true, empty},
		{"observation_attention_empty", "/api/files/review?state=observation_attention&limit=100", true, empty},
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
		t.Logf("V050_FILE_REVIEW_SCALE releases=%d tracks=%d files=%d query=%s rows=%d samples=%d cold_p95_ms=%.3f warm_p95_ms=%.3f correct=true", size, size, size, c.name, len(c.want), samples, cp, wp)
		if cp > 3000 || wp > 1000 {
			t.Errorf("%s 超出批准候选时延目标", c.name)
		}
	}
	info, err := os.Stat(filepath.Join(data, "discavium.db"))
	v050ScaleQueryCheck(t, err)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("V050_QUERY_ENV os=%s arch=%s go=%s db_bytes=%d heap_live_bytes=%d rss_bytes=%d cold=connection_only fixture=retained_audio_retained_database no_audio_generation=true", runtime.GOOS, runtime.GOARCH, runtime.Version(), info.Size(), m.HeapAlloc, capacityRSS())
	if !t.Failed() {
		t.Log("V050_FILE_REVIEW_SCALE_PASS releases=100000 tracks=100000 cases=4 samples_per_mode=20 http_handler=true correct=true approved_latency_targets=true connection_cold=true source_reused=true retained_database=true")
	}
}
