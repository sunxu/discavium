package archive

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 验证扫描对符号链接与非常规文件逐文件记录异常，不静默丢弃；
// 记录不可修改或删除，且每次扫描独立登记。
func TestScanAnomalyRecords(t *testing.T) {
	ctx := t.Context()
	parent := t.TempDir()
	root, data := filepath.Join(parent, "music"), filepath.Join(parent, "data")
	check(t, os.Mkdir(root, 0700))
	check(t, os.Mkdir(data, 0700))
	check(t, os.WriteFile(filepath.Join(root, "track.bin"), []byte("plain bytes"), 0600))
	symlinkOK := true
	if err := os.Symlink(data, filepath.Join(root, "link")); err != nil {
		t.Logf("测试环境不允许创建符号链接: %v", err)
		symlinkOK = false
	}
	fifoOK := true
	if err := mkfifoFixture(filepath.Join(root, "pipe")); err != nil {
		t.Logf("测试环境不支持命名管道夹具: %v", err)
		fifoOK = false
	}
	if !symlinkOK && !fifoOK {
		t.Skip("测试环境既不支持符号链接也不支持命名管道，无法验证逐文件异常记录")
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	r, err := s.Scan(ctx, root, false)
	check(t, err)
	wantSkipped := 0
	if symlinkOK {
		wantSkipped++
	}
	if fifoOK {
		wantSkipped++
	}
	if r.Observed != 1 || r.Skipped != wantSkipped {
		t.Fatal("扫描计数与夹具不符", r)
	}
	anomalies, err := s.ScanAnomalies(ctx, r.ScanID)
	check(t, err)
	if len(anomalies) != wantSkipped {
		t.Fatal("异常记录与跳过文件不一一对应", anomalies)
	}
	byPath := map[string]ScanAnomaly{}
	for _, a := range anomalies {
		if a.ScanID != r.ScanID || a.ID == 0 {
			t.Fatal("异常记录缺少扫描身份或主键", a)
		}
		if _, e := time.Parse(time.RFC3339Nano, a.ObservedAt); e != nil {
			t.Fatal("异常观察时间不是 RFC3339Nano", a, e)
		}
		byPath[a.RelativePath] = a
	}
	if _, ok := byPath["track.bin"]; ok {
		t.Fatal("常规文件被误记为异常", anomalies)
	}
	if symlinkOK {
		if a, ok := byPath["link"]; !ok || a.Reason != "symlink" {
			t.Fatal("符号链接未按 symlink 记录", anomalies)
		}
	}
	if fifoOK {
		if a, ok := byPath["pipe"]; !ok || a.Reason != "irregular_file" {
			t.Fatal("命名管道未按 irregular_file 记录", anomalies)
		}
	}
	// 记录不可变：UPDATE 与 DELETE 均被触发器拒绝，记录保持完整。
	target := anomalies[0].ID
	if _, err := s.db.ExecContext(ctx, `UPDATE scan_anomaly SET reason='symlink' WHERE id=?`, target); err == nil {
		t.Fatal("接受了异常记录更新")
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM scan_anomaly WHERE id=?`, target); err == nil {
		t.Fatal("接受了异常记录删除")
	}
	kept, err := s.ScanAnomalies(ctx, r.ScanID)
	check(t, err)
	if len(kept) != len(anomalies) {
		t.Fatal("异常记录被修改或删除", kept)
	}
	// 第二次扫描独立登记同一批异常，不覆盖首次记录。
	r2, err := s.Scan(ctx, root, false)
	check(t, err)
	second, err := s.ScanAnomalies(ctx, r2.ScanID)
	check(t, err)
	if len(second) != wantSkipped {
		t.Fatal("第二次扫描未独立登记异常", second)
	}
	first, err := s.ScanAnomalies(ctx, r.ScanID)
	check(t, err)
	if len(first) != wantSkipped {
		t.Fatal("首次扫描异常记录被覆盖", first)
	}
	t.Logf("G34_SCAN_ANOMALY_RECORD_PASS symlink=%t fifo=%t records=%d skipped=%d", symlinkOK, fifoOK, len(anomalies), r.Skipped)
}
