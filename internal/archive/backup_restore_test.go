package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestIsolatedBackupRestore(t *testing.T) {
	ctx := context.Background()
	root, data, parent := t.TempDir(), t.TempDir(), t.TempDir()
	original := filepath.Join(root, "source.log")
	check(t, os.WriteFile(original, []byte("source"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	_, err = s.db.ExecContext(ctx, "INSERT INTO artist(name) VALUES('artist'); INSERT INTO release(title) VALUES('release')")
	check(t, err)
	_, err = s.db.ExecContext(ctx, "INSERT INTO scan_run(storage_id,started_at,state) VALUES(?,'test','running')", scan.StorageID)
	check(t, err)
	_, err = s.db.ExecContext(ctx, "UPDATE storage_location SET scan_state='running' WHERE id=?", scan.StorageID)
	check(t, err)
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	got, err := VerifyBackup(ctx, dir)
	check(t, err)
	if got != manifest {
		t.Fatal("清单变化")
	}
	if _, err = RestoreBackup(ctx, dir, root); err == nil {
		t.Fatal("允许恢复至原件目录")
	}
	if _, err = RestoreBackup(ctx, dir, data); err == nil {
		t.Fatal("允许恢复至原管理目录")
	}
	restored, err := RestoreBackup(ctx, dir, parent)
	check(t, err)
	r, err := Open(ctx, restored)
	check(t, err)
	defer r.Close()
	after, err := r.List(ctx, 0, 10)
	check(t, err)
	if len(after) != 1 || after[0] != files[0] {
		t.Fatal("恢复身份变化")
	}
	var name, title, state string
	check(t, r.db.QueryRow("SELECT artist.name,release.title FROM artist,release").Scan(&name, &title))
	check(t, r.db.QueryRow("SELECT scan_state FROM storage_location").Scan(&state))
	if name != "artist" || title != "release" || state != "abandoned" {
		t.Fatal("恢复管理资料或任务状态异常")
	}
	check(t, s.db.QueryRow("SELECT scan_state FROM storage_location").Scan(&state))
	if state != "running" {
		t.Fatal("原库任务状态变化")
	}
	var n int
	check(t, r.db.QueryRow("SELECT count(*) FROM scan_run WHERE state='running'").Scan(&n))
	if n != 0 {
		t.Fatal("恢复假运行任务")
	}
	got, err = VerifyBackup(ctx, dir)
	check(t, err)
	if got != manifest {
		t.Fatal("备份被恢复操作修改")
	}
	body, err := os.ReadFile(original)
	check(t, err)
	if string(body) != "source" {
		t.Fatal("原件变化")
	}
	path := filepath.Join(dir, "discavium.db")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	check(t, err)
	_, err = f.Write([]byte("damage"))
	check(t, err)
	check(t, f.Close())
	if _, err = VerifyBackup(ctx, dir); err == nil {
		t.Fatal("损坏备份通过验证")
	}
	if _, err = RestoreBackup(ctx, dir, parent); err == nil {
		t.Fatal("损坏备份恢复成功")
	}
	entries, err := os.ReadDir(parent)
	check(t, err)
	if len(entries) != 1 {
		t.Fatal("失败恢复残留或修改有效目录", entries)
	}
}
