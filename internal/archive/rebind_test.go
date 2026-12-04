package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageRebindPreservesRegistration(t *testing.T) {
	ctx := context.Background()
	data, parent := t.TempDir(), t.TempDir()
	oldRoot, newRoot := filepath.Join(parent, "old"), filepath.Join(parent, "new")
	check(t, os.Mkdir(oldRoot, 0700))
	check(t, os.WriteFile(filepath.Join(oldRoot, "track.log"), []byte("original"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	a, err := s.Scan(ctx, oldRoot, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	before := files[0]
	g, err := s.CreateGroup(ctx, "原档案")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, before.OriginalFileID))
	v, err := s.VerifyFile(ctx, before.ID)
	check(t, err)
	check(t, os.Rename(oldRoot, newRoot))
	if _, err = s.ScanRegistered(ctx, a.StorageID, false); err == nil {
		t.Fatal("旧根不可见却扫描成功")
	}
	r, err := s.RebindStorage(ctx, a.StorageID, newRoot)
	check(t, err)
	canonical, err := CanonicalDir(newRoot)
	check(t, err)
	if r.StorageID != a.StorageID || r.NewRoot != canonical || r.PreviousRoot == r.NewRoot {
		t.Fatal(r)
	}
	storages, err := s.Storages(ctx)
	check(t, err)
	if len(storages) != 1 || storages[0].ScanState != "rebind_pending" {
		t.Fatal(storages)
	}
	if _, err = s.VerifyFile(ctx, before.ID); err == nil {
		t.Fatal("未重扫即使用新根校验")
	}
	history, err := s.Rebinds(ctx, 0, 100)
	check(t, err)
	if len(history) != 1 || history[0] != r {
		t.Fatal(history)
	}
	b, err := s.ScanRegistered(ctx, a.StorageID, false)
	check(t, err)
	if b.StorageID != a.StorageID || b.Unchanged != 1 || b.NewObservations != 0 {
		t.Fatal(b)
	}
	files, err = s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 1 || files[0] != before {
		t.Fatal(files)
	}
	w, err := s.VerifyFile(ctx, before.ID)
	check(t, err)
	if w.Outcome != "match" || w.Digest != v.Digest {
		t.Fatal(w)
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(members) != 1 || members[0].OriginalFileID != before.OriginalFileID || members[0].EndedAt != nil {
		t.Fatal(members)
	}
	// 模拟在重绑前读到旧路径、重绑后才进入扫描入口的调用。
	check(t, os.Mkdir(oldRoot, 0700))
	oldCanonical, err := CanonicalDir(oldRoot)
	check(t, err)
	if _, err = s.scan(ctx, oldCanonical, false, a.StorageID); err == nil {
		t.Fatal("旧路径任务错误创建新登记")
	}
	storages, err = s.Storages(ctx)
	check(t, err)
	if len(storages) != 1 || storages[0].RootPath != canonical {
		t.Fatal(storages)
	}
	got, err := os.ReadFile(filepath.Join(newRoot, "track.log"))
	check(t, err)
	if string(got) != "original" {
		t.Fatal("原件被修改")
	}
}

func TestStorageRebindRejectsUnsafeTarget(t *testing.T) {
	ctx := context.Background()
	data, parent := t.TempDir(), t.TempDir()
	oldRoot, newRoot := filepath.Join(parent, "old"), filepath.Join(parent, "new")
	check(t, os.Mkdir(oldRoot, 0700))
	check(t, os.Mkdir(newRoot, 0700))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	a, err := s.Scan(ctx, oldRoot, false)
	check(t, err)
	for _, target := range []string{oldRoot, newRoot, data} {
		if _, err = s.RebindStorage(ctx, a.StorageID, target); err == nil {
			t.Fatal("接受不安全目标", target)
		}
	}
	check(t, os.Remove(newRoot))
	check(t, os.Rename(oldRoot, newRoot))
	res, err := s.db.Exec("INSERT INTO scan_run(storage_id,started_at,state) VALUES(?,'fixture','running')", a.StorageID)
	check(t, err)
	task, err := res.LastInsertId()
	check(t, err)
	if _, err = s.RebindStorage(ctx, a.StorageID, newRoot); err == nil {
		t.Fatal("活动扫描期间仍可重绑")
	}
	check(t, s.AbandonScan(ctx, task))
	check(t, os.Mkdir(oldRoot, 0700))
	if _, err = s.RebindStorage(ctx, a.StorageID, newRoot); err == nil {
		t.Fatal("旧根仍存在时重绑")
	}
	history, err := s.Rebinds(ctx, 0, 100)
	check(t, err)
	if len(history) != 0 {
		t.Fatal(history)
	}
	storages, err := s.Storages(ctx)
	check(t, err)
	oldCanonical, err := CanonicalDir(oldRoot)
	check(t, err)
	if len(storages) != 1 || storages[0].RootPath != oldCanonical {
		t.Fatal(storages)
	}
}
