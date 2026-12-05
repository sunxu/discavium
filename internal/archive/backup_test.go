package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestOnlineBackup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, root := t.TempDir(), t.TempDir()
	original := filepath.Join(root, "original.log")
	check(t, os.WriteFile(original, []byte("original"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	_, err = s.db.ExecContext(ctx, "INSERT INTO artist(name) VALUES('0'); INSERT INTO release(title) VALUES('0')")
	check(t, err)
	// 在同一事务中改变两项管理事实。独立备份连接只能取得一致的组合。
	stop := make(chan struct{})
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		for i := 1; ; i++ {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			tx, err := s.db.BeginTx(ctx, nil)
			if err == nil {
				value := strconv.Itoa(i)
				_, err = tx.ExecContext(ctx, "UPDATE artist SET name=?", value)
				if err == nil {
					_, err = tx.ExecContext(ctx, "UPDATE release SET title=?", value)
				}
				if err == nil {
					err = tx.Commit()
				} else {
					_ = tx.Rollback()
				}
			}
			if i == 1 {
				close(started)
			}
			if err != nil {
				done <- err
				return
			}
			// 给予备份读连接完成快照的机会，避免持续写入造成饥饿。
			time.Sleep(time.Millisecond)
		}
	}()
	<-started
	dir, manifest, err := s.CreateBackup(ctx)
	close(stop)
	check(t, <-done)
	check(t, err)
	if manifest.FormatVersion != 1 || manifest.SchemaVersion != len(schemaMigrations()) || manifest.DatabaseBytes <= 0 {
		t.Fatal(manifest)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	check(t, err)
	var saved BackupManifest
	check(t, json.Unmarshal(raw, &saved))
	if saved != manifest {
		t.Fatal("清单不一致")
	}
	path := filepath.Join(dir, "discavium.db")
	contents, err := os.ReadFile(path)
	check(t, err)
	sum := sha256.Sum256(contents)
	if manifest.DatabaseSHA256 != hex.EncodeToString(sum[:]) || manifest.DatabaseBytes != int64(len(contents)) {
		t.Fatal("备份字节或校验不一致")
	}
	db, err := sql.Open("sqlite", backupURI(path, "ro"))
	check(t, err)
	defer db.Close()
	var a, b string
	check(t, db.QueryRowContext(ctx, "SELECT artist.name,release.title FROM artist,release").Scan(&a, &b))
	if a != b {
		t.Fatal("备份不一致", a, b)
	}
	var n int
	check(t, db.QueryRowContext(ctx, "SELECT count(*) FROM location_binding").Scan(&n))
	if n != 1 {
		t.Fatal("档案登记丢失", n)
	}
	after, err := os.ReadFile(original)
	check(t, err)
	if string(after) != "original" {
		t.Fatal("原件变化")
	}
	second, _, err := s.CreateBackup(ctx)
	check(t, err)
	if second == dir {
		t.Fatal("覆盖已有备份")
	}
	cancelled, stopCancelled := context.WithCancel(ctx)
	stopCancelled()
	if _, _, err = s.CreateBackup(cancelled); err == nil {
		t.Fatal("已取消任务成功")
	}
	matches, err := filepath.Glob(filepath.Join(s.dataDir, "backup-*"))
	check(t, err)
	if len(matches) != 2 {
		t.Fatal("失败任务残留", matches)
	}
}
