package ape

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

// TestRealAlbumReference 仅使用已授权本地样本与此前独立参考摘要，不提交音乐或路径。
func TestRealAlbumReference(t *testing.T) {
	path, reference, cuePath := os.Getenv("APE_TEST_REAL_SOURCE"), os.Getenv("APE_TEST_REAL_REFERENCE"), os.Getenv("APE_TEST_REAL_CUE")
	if path == "" || reference == "" || cuePath == "" {
		t.Skip("真实私有音源仅在已授权验证环境使用")
	}
	f, d := openFixture(t, path)
	format := d.Format()
	hash := sha256.New()
	if _, e := io.Copy(hash, io.NewSectionReader(f, 0, 1<<62)); e != nil {
		t.Fatal(e)
	}
	before := fmt.Sprintf("%x", hash.Sum(nil))
	if before != "ac4feaaa93efab26814bd0e4ac71b65954913e81271e2417ab5cf782e9e2ee7a" {
		t.Fatal("音源身份与固定参考不符")
	}
	raw, e := os.ReadFile(cuePath)
	if e != nil {
		t.Fatal(e)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "f9dc3d9bb75412f39737945357e31854d2e21fef057f34ed0a4caf84a095aad9" {
		t.Fatal("CUE 身份不符")
	}
	p, _, e := cue.DecodePlan(raw, cue.EncodingGB18030, []cue.Source{{Name: filepath.Base(path), Samples: format.Samples, Rate: int(format.Rate), Bits: int(format.Bits), Channels: int(format.Channels)}}, cue.AppendGap, false)
	if e != nil {
		t.Fatal("现有 CUE 采样计划：", e)
	}
	type trackRow struct {
		Track                   int
		Start, End, VirtualSize int64
		SHA256                  string `json:"sha256"`
		Size                    int64  `json:"virtual_size"`
	}
	var tracks []trackRow
	rawRefs, e := os.ReadFile(filepath.Join(reference, "tracks.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(rawRefs, &tracks); e != nil {
		t.Fatal(e)
	}
	if len(tracks) != len(p.Tracks) || len(tracks) != 12 {
		t.Fatal("曲目计数")
	}
	views := make(map[int]*Wave)
	for i, row := range tracks {
		spans := p.Tracks[i].Spans
		if len(spans) != 1 || spans[0].Start != row.Start || spans[0].End != row.End || spans[0].Source != 0 {
			t.Fatalf("曲目 %d 独立区间不一致", row.Track)
		}
		v, e := NewWave(d, row.Start, row.End)
		if e != nil || v.Size() != row.Size {
			t.Fatalf("曲目 %d 大小错误 %v", row.Track, e)
		}
		views[row.Track] = v
	}
	type readRow struct {
		Track                              int
		Offset, Requested, Actual, Samples int64
		SHA256                             string `json:"sha256"`
		SampleCount                        int64  `json:"samples_requested"`
	}
	file, e := os.Open(filepath.Join(reference, "reads.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	var durations []float64
	checks := 0
	var first float64
	var firstBytes uint64
	for sc.Scan() {
		var row readRow
		if e = json.Unmarshal(sc.Bytes(), &row); e != nil {
			t.Fatal(e)
		}
		v := views[row.Track]
		b := make([]byte, row.Requested)
		beg := time.Now()
		readBefore := d.ReadBytes()
		n, e := v.ReadAt(b, row.Offset)
		ms := float64(time.Since(beg).Microseconds()) / 1000
		if e != nil && e != io.EOF {
			t.Fatal(e)
		}
		if int64(n) != row.Actual || fmt.Sprintf("%x", sha256.Sum256(b[:n])) != row.SHA256 {
			t.Fatalf("随机读 %d/%d/%d 摘要不符", row.Track, row.Offset, row.Requested)
		}
		if checks == 0 {
			first = ms
			firstBytes = d.ReadBytes() - readBefore
		}
		checks++
		if row.SampleCount > 0 {
			durations = append(durations, ms)
		}
	}
	if e = sc.Err(); e != nil {
		t.Fatal(e)
	}
	if checks != 208 || len(durations) != 172 {
		t.Fatal("参考断言数量")
	}
	sort.Float64s(durations)
	t.Logf("真实 APE 208/208，首末曲读 %.3fms，读取压缩字节 %d，P50 %.3fms P95 %.3fms MAX %.3fms", first, firstBytes, durations[(len(durations)+1)/2-1], durations[(len(durations)*95+99)/100-1], durations[len(durations)-1])
	// 从同一授权文件新建第二独立句柄，交错读取各自真实区间。
	_, d2 := openFixture(t, path)
	v2, e := NewWave(d2, tracks[0].Start, tracks[0].End)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []*Wave{views[12], v2, views[6], v2} {
		b := make([]byte, 65536)
		if _, e := v.ReadAtContext(context.Background(), b, 44); e != nil {
			t.Fatal(e)
		}
	}
	d2.Close()
	// 全碟逐轨流式比对参考 PCM，不在磁盘产生拆轨或 PCM 文件。
	for _, row := range tracks {
		h := sha256.New()
		n, e := io.CopyBuffer(h, io.NewSectionReader(views[row.Track], 44, row.Size-44), make([]byte, 256<<10))
		if e != nil || n != row.Size-44 || fmt.Sprintf("%x", h.Sum(nil)) != row.SHA256 {
			t.Fatalf("曲目 %d 全轨 PCM 不符 %v", row.Track, e)
		}
		t.Logf("曲目 %d 全轨 PCM PASS", row.Track)
	}
	hash.Reset()
	if _, e := io.Copy(hash, io.NewSectionReader(f, 0, 1<<62)); e != nil || fmt.Sprintf("%x", hash.Sum(nil)) != before {
		t.Fatal("原始音频改变")
	}
	after, e := os.ReadFile(cuePath)
	if e != nil || fmt.Sprintf("%x", sha256.Sum256(after)) != "f9dc3d9bb75412f39737945357e31854d2e21fef057f34ed0a4caf84a095aad9" {
		t.Fatal("CUE 改变")
	}
}
