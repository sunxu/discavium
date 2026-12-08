package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileVerificationConflict(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.log")
	check(t, os.WriteFile(path, []byte("one"), 0600))
	info, err := os.Stat(path)
	check(t, err)
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	f := files[0]
	expectReview := func(state string, want bool) {
		t.Helper()
		rows, err := s.ListFileReview(ctx, state, 0, 1)
		check(t, err)
		if want && (len(rows) != 1 || rows[0].ID != f.ID) || !want && len(rows) != 0 {
			t.Fatal("待核查状态不符", state, rows)
		}
	}
	expectReview("no_baseline", true)
	expectReview("observation_attention", false)
	first, err := s.VerifyFile(ctx, f.ID)
	check(t, err)
	sum := sha256.Sum256([]byte("one"))
	if first.Outcome != "baseline" || first.Digest != hex.EncodeToString(sum[:]) || first.VersionID != f.VersionID {
		t.Fatal(first)
	}
	expectReview("no_baseline", false)
	expectReview("observation_attention", false)
	second, err := s.VerifyFile(ctx, f.ID)
	check(t, err)
	if second.Outcome != "match" || second.Digest != first.Digest {
		t.Fatal(second)
	}
	check(t, os.WriteFile(path, []byte("two"), 0600))
	check(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	third, err := s.VerifyFile(ctx, f.ID)
	if !errors.Is(err, ErrContentConflict) || third.Outcome != "conflict" || third.Digest == first.Digest {
		t.Fatal(third, err)
	}
	if _, err = s.VerifyFile(ctx, f.ID); err == nil {
		t.Fatal("冲突位置仍可建立新基准")
	}
	expectReview("no_baseline", false)
	expectReview("observation_attention", true)
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if files[0].ObservationState != "content_conflict" {
		t.Fatal(files)
	}
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if files[0].VersionID == f.VersionID {
		t.Fatal("冲突后复用旧版本")
	}
	expectReview("no_baseline", true)
	expectReview("observation_attention", false)
	fourth, err := s.VerifyFile(ctx, f.ID)
	check(t, err)
	if fourth.Outcome != "baseline" || fourth.Digest != third.Digest {
		t.Fatal(fourth)
	}
	expectReview("no_baseline", false)
	rows, err := s.ListFileReview(ctx, "no_baseline", f.ID, 1)
	check(t, err)
	if len(rows) != 0 {
		t.Fatal("分页不应返回旧位置", rows)
	}
	if _, err := s.ListFileReview(ctx, "offline", 0, 1); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未知筛选应拒绝", err)
	}
	history, err := s.Verifications(ctx, f.ID, 0, 100)
	check(t, err)
	if len(history) != 4 || history[0] != first || history[2] != third || history[3] != fourth {
		t.Fatal(history)
	}
	got, err := os.ReadFile(path)
	check(t, err)
	if string(got) != "two" {
		t.Fatal("校验修改原件")
	}
	t.Log("V050_FILE_REVIEW_PASS baseline=true conflict_separate=true new_version=true old_evidence_excluded=true read_only=true")
}

func TestVerificationRejectsChangedOrRunning(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.log")
	check(t, os.WriteFile(path, []byte("one"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	id := files[0].ID
	res, err := s.db.Exec("INSERT INTO scan_run(storage_id,started_at,state) VALUES(?,'fixture','running')", scan.StorageID)
	check(t, err)
	task, err := res.LastInsertId()
	check(t, err)
	if _, err = s.VerifyFile(ctx, id); err == nil {
		t.Fatal("扫描竞争时仍校验")
	}
	rows, err := s.ListFileReview(ctx, "observation_attention", 0, 1)
	check(t, err)
	if len(rows) != 1 || rows[0].ID != id {
		t.Fatal("正在扫描的登记应提示复查", rows)
	}
	check(t, s.AbandonScan(ctx, task))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	check(t, os.WriteFile(path, []byte("different length"), 0600))
	if _, err = s.VerifyFile(ctx, id); err == nil {
		t.Fatal("已变化位置仍校验")
	}
	history, err := s.Verifications(ctx, id, 0, 100)
	check(t, err)
	if len(history) != 0 {
		t.Fatal(history)
	}
}
