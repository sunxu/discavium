package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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

func TestBackupMigrationMismatch(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	dir, m, err := s.CreateBackup(ctx)
	check(t, err)
	path := filepath.Join(dir, "discavium.db")
	db, err := sql.Open("sqlite", backupURI(path, "rw"))
	check(t, err)
	_, err = db.ExecContext(ctx, "UPDATE schema_migrations SET checksum='wrong' WHERE version=1")
	check(t, err)
	check(t, db.Close())
	body, err := os.ReadFile(path)
	check(t, err)
	sum := sha256.Sum256(body)
	m.DatabaseBytes, m.DatabaseSHA256 = int64(len(body)), hex.EncodeToString(sum[:])
	raw, err := json.Marshal(m)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
	if _, err = VerifyBackup(ctx, dir); err == nil {
		t.Fatal("字节校验匹配但迁移不兼容的备份通过验证")
	}
	parent := t.TempDir()
	if _, err = RestoreBackup(ctx, dir, parent); err == nil {
		t.Fatal("不兼容备份恢复成功")
	}
	entries, err := os.ReadDir(parent)
	check(t, err)
	if len(entries) != 0 {
		t.Fatal("不兼容备份留下恢复文件")
	}
}

func TestBackupMountReservation(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	base, err := CanonicalDir(t.TempDir())
	check(t, err)
	mount := filepath.Join(base, "mount")
	if runtime.GOOS != "windows" {
		check(t, os.Mkdir(mount, 0700))
	}
	_, release, err := s.ReserveVirtualMount(ctx, mount)
	check(t, err)
	dir, _, err := s.CreateBackup(ctx)
	check(t, err)
	if runtime.GOOS == "windows" {
		check(t, os.Mkdir(mount, 0700))
	}
	occupied := filepath.Join(mount, "occupied")
	check(t, os.WriteFile(occupied, []byte("keep"), 0600))
	parent := t.TempDir()
	if _, err = RestoreBackup(ctx, dir, parent); err == nil {
		t.Fatal("旧挂载状态不明仍恢复")
	}
	entries, err := os.ReadDir(parent)
	check(t, err)
	if len(entries) != 0 {
		t.Fatal("失败恢复留下文件")
	}
	body, err := os.ReadFile(occupied)
	check(t, err)
	if string(body) != "keep" {
		t.Fatal("挂载现场被修改")
	}
	check(t, os.Remove(occupied))
	if runtime.GOOS == "windows" {
		check(t, os.Remove(mount))
	}
	target, err := RestoreBackup(ctx, dir, parent)
	check(t, err)
	r, err := Open(ctx, target)
	check(t, err)
	defer r.Close()
	var n int
	check(t, r.db.QueryRow("SELECT count(*) FROM virtual_mount_reservation").Scan(&n))
	if n != 0 {
		t.Fatal("恢复旧挂载会话")
	}
	check(t, s.db.QueryRow("SELECT count(*) FROM virtual_mount_reservation").Scan(&n))
	if n != 1 {
		t.Fatal("恢复解除原库安全栅栏")
	}
	check(t, release())
}
