package main

import (
	"context"
	"database/sql"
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

func stage5QueryCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// 仅用真实迁移后的管理表构造确定性登记观察及发行结构。
// 不生成十万音频、不访问原件、不建立虚假音频关联。
func stage5QueryFixture(t *testing.T, ctx context.Context, data string, size int64) {
	t.Helper()
	s, err := archive.Open(ctx, data)
	stage5QueryCheck(t, err)
	stage5QueryCheck(t, s.Close())
	db, err := sql.Open("sqlite", filepath.Join(data, "discavium.db"))
	stage5QueryCheck(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, "PRAGMA foreign_keys=ON")
	stage5QueryCheck(t, err)
	tx, err := db.BeginTx(ctx, nil)
	stage5QueryCheck(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id+1 FROM n WHERE id<?)
INSERT INTO release(id,title,label,catalog_number)
SELECT id, CASE WHEN id%10=0 THEN 'common-title '||id ELSE 'album '||id END,
'fixture label', CASE WHEN id=? THEN 'tail-needle' ELSE printf('CAT-%06d',id) END FROM n`, size, size)
	stage5QueryCheck(t, err)
	_, err = tx.ExecContext(ctx, "INSERT INTO storage_location(id,root_path,root_key) VALUES(1,?,'fixture-root')", t.TempDir())
	stage5QueryCheck(t, err)
	for _, query := range []string{
		"INSERT INTO disc(id,release_id,number) SELECT id,id,1 FROM release",
		"INSERT INTO release_track(id,disc_id,number,title) SELECT id,id,1,'Track' FROM release",
		"INSERT INTO scan_run(id,storage_id,started_at,finished_at,state) VALUES(1,1,'fixture','fixture','complete')",
		"INSERT INTO original_file(id) SELECT id FROM release",
		"INSERT INTO content_version(id,original_file_id,byte_length,mtime_ns,observed_key,format,parse_state) SELECT id,id,32,0,'fixture','unknown','unsupported' FROM release",
		"INSERT INTO file_location(id,storage_id,relative_path,path_key) SELECT id,1,printf('album-%02d/track-%06d.log',id%8,id),printf('album-%02d/track-%06d.log',id%8,id) FROM release",
		"INSERT INTO location_binding(id,location_id,original_file_id,version_id,last_seen_scan,observation_state) SELECT id,id,id,id,1,'observed_unverified' FROM release",
		"INSERT INTO archive(id,name,created_at) SELECT id,'archive '||id,'fixture' FROM release WHERE id%20<>0",
		"INSERT INTO archive_member(archive_id,original_file_id,confirmed_at) SELECT id,id,'fixture' FROM archive",
	} {
		_, err = tx.ExecContext(ctx, query)
		stage5QueryCheck(t, err)
	}
	stage5QueryCheck(t, tx.Commit())
}

type stage5QueryCase struct {
	name  string
	path  string
	files bool
	want  []int64
}

func stage5ExpectedPage(size, after int64, include func(int64) bool) []int64 {
	out := make([]int64, 0, 100)
	for i := after + 1; i <= size && len(out) < 100; i++ {
		if include(i) {
			out = append(out, i)
		}
	}
	return out
}

func stage5QueryHandler(s *archive.Store) http.Handler {
	mux := http.NewServeMux()
	registerArchiveRoutes(mux, s)
	registerReleaseRoutes(mux, s)
	return localAPIHandler(mux, "localhost:18590", "localhost:18590")
}

// 计时覆盖真实 HTTP 路由、Store 查询、JSON 序列化；不包含网络传输或浏览器绘制。
func stage5QueryOnce(t *testing.T, h http.Handler, c stage5QueryCase) time.Duration {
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
	stage5QueryCheck(t, json.Unmarshal(w.Body.Bytes(), &rows))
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

func stage5P95(samples []time.Duration) float64 {
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	// nearest-rank，第 ceil(0.95*n) 个样本。
	return float64(samples[(95*len(samples)+99)/100-1]) / float64(time.Millisecond)
}

func TestStage5ManagementQueryScale(t *testing.T) {
	if os.Getenv("DISCAVIUM_STAGE5_QUERY_SCALE") != "1" {
		t.Skip("仅在有限规模测量执行")
	}
	ctx := context.Background()
	const samples = 20
	for _, size := range []int64{1000, 10000, 100000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			data := t.TempDir()
			start := time.Now()
			stage5QueryFixture(t, ctx, data, size)
			setupMS := time.Since(start).Milliseconds()
			all := func(int64) bool { return true }
			common := func(i int64) bool { return i%10 == 0 }
			pending := func(i int64) bool { return i%20 == 0 }
			cases := []stage5QueryCase{
				{"release_first", "/api/releases?limit=100", false, stage5ExpectedPage(size, 0, all)},
				{"release_deep", fmt.Sprintf("/api/releases?limit=100&after=%d", size/2), false, stage5ExpectedPage(size, size/2, all)},
				{"release_common", "/api/releases?limit=100&q=common-title", false, stage5ExpectedPage(size, 0, common)},
				{"release_rare", "/api/releases?limit=100&q=tail-needle", false, []int64{size}},
				{"release_empty", "/api/releases?limit=100&q=absent-token", false, []int64{}},
				{"ungrouped_all", "/api/archives/ungrouped-files?limit=100", true, stage5ExpectedPage(size, 0, pending)},
				{"ungrouped_directory", "/api/archives/ungrouped-files?limit=100&storage_id=1&dir=album-04", true, stage5ExpectedPage(size, 0, func(i int64) bool { return pending(i) && i%8 == 4 })},
			}
			for _, c := range cases {
				cold := make([]time.Duration, 0, samples)
				warm := make([]time.Duration, 0, samples)
				for i := 0; i < samples; i++ {
					s, err := archive.Open(ctx, data)
					stage5QueryCheck(t, err)
					h := stage5QueryHandler(s)
					// 冷指新 Store/SQLite 连接上的首次请求；不清除 OS 页缓存，
					// 不包含数据库 Open 或迁移校验，不能称物理磁盘冷启动。
					cold = append(cold, stage5QueryOnce(t, h, c))
					warm = append(warm, stage5QueryOnce(t, h, c))
					stage5QueryCheck(t, s.Close())
				}
				coldP95, warmP95 := stage5P95(cold), stage5P95(warm)
				t.Logf("N09_QUERY_SCALE releases=%d tracks=%d files=%d ungrouped=%d query=%s rows=%d samples=%d cold_p95_ms=%.3f warm_p95_ms=%.3f correct=true", size, size, size, size/20, c.name, len(c.want), samples, coldP95, warmP95)
				if coldP95 > 3000 || warmP95 > 1000 {
					t.Errorf("%s 超出批准候选时延目标", c.name)
				}
			}
			info, err := os.Stat(filepath.Join(data, "discavium.db"))
			stage5QueryCheck(t, err)
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			t.Logf("N09_QUERY_ENV os=%s arch=%s go=%s releases=%d setup_ms=%d db_bytes=%d heap_live_bytes=%d heap_system_bytes=%d cold=connection_only no_audio=true", runtime.GOOS, runtime.GOARCH, runtime.Version(), size, setupMS, info.Size(), m.HeapAlloc, m.HeapSys)
		})
	}
	if !t.Failed() {
		t.Log("N09_QUERY_SCALE_PASS sizes=1000,10000,100000 cases=7 samples_per_mode=20 http_handler=true correct=true approved_latency_targets=true connection_cold=true")
	}
}
