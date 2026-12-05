package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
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
	first, err := s.VerifyFile(ctx, f.ID)
	check(t, err)
	sum := sha256.Sum256([]byte("one"))
	if first.Outcome != "baseline" || first.Digest != hex.EncodeToString(sum[:]) || first.VersionID != f.VersionID {
		t.Fatal(first)
	}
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
	fourth, err := s.VerifyFile(ctx, f.ID)
	check(t, err)
	if fourth.Outcome != "baseline" || fourth.Digest != third.Digest {
		t.Fatal(fourth)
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
}

func TestVerificationMigrationFromV1(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(data, "discavium.db"))
	check(t, err)
	_, err = db.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)")
	check(t, err)
	_, err = db.Exec(migration)
	check(t, err)
	sum := sha256.Sum256([]byte(migration))
	_, err = db.Exec("INSERT INTO schema_migrations VALUES(1,?)", hex.EncodeToString(sum[:]))
	check(t, err)
	_, err = db.Exec("INSERT INTO archive(name,created_at) VALUES('existing','fixture')")
	check(t, err)
	check(t, db.Close())
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 1 || groups[0].Name != "existing" {
		t.Fatal(groups)
	}
	var count int
	check(t, s.db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count))
	if count != len(schemaMigrations()) {
		t.Fatal(count)
	}
	check(t, s.db.QueryRow("SELECT count(*) FROM file_verification").Scan(&count))
	if count != 0 {
		t.Fatal(count)
	}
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
