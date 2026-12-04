package archive

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAvailabilitySeparatesHistoryFromLiveCheck(t *testing.T) {
	ctx := context.Background()
	data, parent := t.TempDir(), t.TempDir()
	root := filepath.Join(parent, "music")
	check(t, os.Mkdir(root, 0700))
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
	assertState := func(want string) Availability {
		t.Helper()
		a, err := s.CheckAvailability(ctx, id)
		check(t, err)
		if a.CurrentCheck != want || a.VersionID != files[0].VersionID {
			t.Fatal(a, want)
		}
		return a
	}
	assertState("openable_unverified")
	check(t, os.Remove(path))
	assertState("needs_rescan")
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	a := assertState("missing_at_check")
	if a.ObservationState != "unseen_unverified" {
		t.Fatal(a)
	}
	check(t, os.WriteFile(path, []byte("one"), 0600))
	assertState("needs_rescan")
	check(t, os.Remove(path))
	check(t, os.Rename(root, filepath.Join(parent, "moved")))
	// 即使数据库最后扫描成功，现场根不可用也不能报告缺失。
	assertState("needs_rescan")
	if _, err = s.ScanRegistered(ctx, scan.StorageID, false); err == nil {
		t.Fatal("不可访问根扫描成功")
	}
	a = assertState("storage_not_ready")
	if a.StorageState != "unavailable" {
		t.Fatal(a)
	}
	after, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(after) != 1 || after[0].ObservationState != "unseen_unverified" || after[0].OriginalFileID != files[0].OriginalFileID {
		t.Fatal(after)
	}
}

func TestAvailabilityIncompleteAndRunning(t *testing.T) {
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
	check(t, os.Remove(path))
	res, err := s.db.Exec("INSERT INTO scan_run(storage_id,started_at,state) VALUES(?,'fixture','running')", scan.StorageID)
	check(t, err)
	task, err := res.LastInsertId()
	check(t, err)
	a, err := s.CheckAvailability(ctx, id)
	check(t, err)
	if a.CurrentCheck != "scan_in_progress" {
		t.Fatal(a)
	}
	check(t, s.AbandonScan(ctx, task))
	a, err = s.CheckAvailability(ctx, id)
	check(t, err)
	if a.CurrentCheck != "storage_not_ready" {
		t.Fatal(a)
	}
	tasks, err := s.Tasks(ctx, 0, 100)
	check(t, err)
	if len(tasks) != 2 || tasks[1].Error == nil || *tasks[1].Error != "operator abandoned" {
		t.Fatal(tasks)
	}
}

func TestAvailabilityPermissionError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix 权限模式测试")
	}
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.log")
	check(t, os.WriteFile(path, []byte("one"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	check(t, os.Chmod(path, 0))
	defer os.Chmod(path, 0600)
	f, err := os.Open(path)
	if err == nil {
		f.Close()
		t.Skip("当前用户可绕过文件权限")
	}
	a, err := s.CheckAvailability(ctx, files[0].ID)
	check(t, err)
	if a.CurrentCheck != "access_error" || a.ObservationState != "observed_unverified" {
		t.Fatal(a)
	}
}
