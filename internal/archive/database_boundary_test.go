package archive

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFreshDatabaseBoundary(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(ctx, dir)
	check(t, err)
	groups, err := s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 0 {
		t.Fatal("新库含虚构管理资料", groups)
	}
	g, err := s.CreateGroup(ctx, "新版档案")
	check(t, err)
	check(t, s.Close())
	check(t, checkCurrentDatabaseHeader(filepath.Join(dir, "discavium.db")))
	s, err = Open(ctx, dir)
	check(t, err)
	defer s.Close()
	groups, err = s.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 1 || groups[0].ID != g.ID {
		t.Fatal("新版重启丢失事实", groups)
	}
	backup, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	verified, err := VerifyBackup(ctx, backup)
	check(t, err)
	if verified != manifest {
		t.Fatal("备份清单变化")
	}
	target, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, target)
	check(t, err)
	defer restored.Close()
	groups, err = restored.Groups(ctx, 0, 100)
	check(t, err)
	if len(groups) != 1 || groups[0].ID != g.ID {
		t.Fatal("新版独立恢复事实变化", groups)
	}
	t.Log("V050_FRESH_DATABASE_PASS initialized=true reopen=true current_backup=true isolated_restore=true")
}

func TestRejectLegacyDatabaseWithoutWrites(t *testing.T) {
	// 以当前初始化脚本的不同前缀构造无新版格式标识的库；不宣称 028 之后是历史精确 Schema。
	for _, version := range []int{1, 4, 8, 9, 24, 33, len(schemaMigrations())} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			ctx := t.Context()
			dir := t.TempDir()
			path := filepath.Join(dir, "discavium.db")
			db, err := sql.Open("sqlite", backupURI(path, "rwc"))
			check(t, err)
			tx, err := db.BeginTx(ctx, nil)
			check(t, err)
			_, err = tx.ExecContext(ctx, "CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)")
			check(t, err)
			for i, script := range schemaMigrations()[:version] {
				_, err = tx.ExecContext(ctx, script)
				check(t, err)
				sum := sha256.Sum256([]byte(script))
				_, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations VALUES(?,?)", i+1, hex.EncodeToString(sum[:]))
				check(t, err)
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO archive(name,created_at) VALUES('旧档案','fixture')")
			check(t, err)
			check(t, tx.Commit())
			check(t, db.Close())
			before, err := os.ReadFile(path)
			check(t, err)
			if s, err := Open(ctx, dir); !errors.Is(err, ErrLegacyDatabase) {
				if s != nil {
					s.Close()
				}
				t.Fatal("旧库未被拒绝", err)
			}
			if _, _, err := BackupDirectory(ctx, dir); !errors.Is(err, ErrLegacyDatabase) {
				t.Fatal("旧库备份入口未拒绝", err)
			}
			after, err := os.ReadFile(path)
			check(t, err)
			entries, err := os.ReadDir(dir)
			check(t, err)
			if !bytes.Equal(before, after) || len(entries) != 1 {
				t.Fatal("拒绝过程改变旧库或目录")
			}
			if version == len(schemaMigrations()) {
				// 旧完整库及清单具有有效摘要，但没有新格式标识，必须拒绝恢复。
				sum := sha256.Sum256(before)
				m := BackupManifest{FormatVersion: 1, SchemaVersion: version, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), DatabaseBytes: int64(len(before)), DatabaseSHA256: hex.EncodeToString(sum[:])}
				body, err := json.Marshal(m)
				check(t, err)
				check(t, os.WriteFile(filepath.Join(dir, "manifest.json"), body, 0600))
				parent := t.TempDir()
				if _, err = VerifyBackup(ctx, dir); !errors.Is(err, ErrLegacyDatabase) {
					t.Fatal("旧完整备份未拒绝", err)
				}
				if _, err = RestoreBackup(ctx, dir, parent); !errors.Is(err, ErrLegacyDatabase) {
					t.Fatal("旧完整备份恢复未拒绝", err)
				}
				items, err := os.ReadDir(parent)
				check(t, err)
				if len(items) != 0 {
					t.Fatal("拒绝恢复仍产生目录")
				}
				after, err = os.ReadFile(path)
				check(t, err)
				if !bytes.Equal(before, after) {
					t.Fatal("旧备份内容变化")
				}
			}
		})
	}
	t.Log("V050_LEGACY_REJECT_PASS unmarked_schemas=7 source_unchanged=true no_sidecars=true no_restore=true")
}

func TestFreshDatabaseRejectsOrphanJournal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "discavium.db")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		log := path + suffix
		check(t, os.WriteFile(log, []byte("保留旧日志"), 0600))
		if s, err := Open(t.Context(), dir); err == nil {
			s.Close()
			t.Fatal("孤立日志目录被初始化", suffix)
		}
		got, err := os.ReadFile(log)
		check(t, err)
		if string(got) != "保留旧日志" {
			t.Fatal("旧日志变化")
		}
		if _, err = os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("创建了数据库", err)
		}
		check(t, os.Remove(log))
	}
}
