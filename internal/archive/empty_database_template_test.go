package archive

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// 只存在于测试二进制。一次使用真实生产 Open 初始化，关闭后仅缓存不可变主文件字节。
// 不缓存 Store/连接，不共享可变数据库，不复制 WAL/SHM；不跨测试进程或 Schema 复用。
var emptyTestDatabase struct {
	once sync.Once
	data []byte
	err  error
}

func emptyTestDatabaseBytes(t *testing.T) ([]byte, error) {
	t.Helper()
	emptyTestDatabase.once.Do(func() {
		start := time.Now()
		dir := t.TempDir()
		s, err := Open(t.Context(), dir)
		if err != nil {
			emptyTestDatabase.err = err
			return
		}
		var busy, logFrames, checkpointed int
		err = s.db.QueryRowContext(t.Context(), "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed)
		closeErr := s.Close()
		if err != nil || closeErr != nil || busy != 0 || logFrames != 0 || checkpointed != 0 {
			emptyTestDatabase.err = errors.Join(err, closeErr, fmt.Errorf("空库 checkpoint 未完整结束: %d/%d/%d", busy, logFrames, checkpointed))
			return
		}
		path := filepath.Join(dir, "discavium.db")
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
				emptyTestDatabase.err = fmt.Errorf("空库残留附属文件: %s (%v)", suffix, err)
				return
			}
		}
		emptyTestDatabase.data, emptyTestDatabase.err = os.ReadFile(path)
		t.Logf("CI_TEST_COST fixture=empty_db_template phase=build bytes=%d elapsed_ms=%d", len(emptyTestDatabase.data), time.Since(start).Milliseconds())
	})
	return emptyTestDatabase.data, emptyTestDatabase.err
}

// 调用方必须提供本测试自己的空目录；独占创建，不覆写任何已有数据库。
func openEmptyTestDatabase(t *testing.T, dir string) (*Store, error) {
	t.Helper()
	raw, err := emptyTestDatabaseBytes(t)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	path := filepath.Join(dir, "discavium.db")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	n, writeErr := f.Write(raw)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil || n != len(raw) {
		return nil, errors.Join(writeErr, closeErr, fmt.Errorf("空库副本写入长度不符: %d/%d", n, len(raw)))
	}
	copyMS := time.Since(start).Milliseconds()
	start = time.Now()
	// 仍走生产 Open 的文件边界、Schema checksum、外键、递归触发器与 WAL 配置。
	s, err := Open(t.Context(), dir)
	t.Logf("CI_TEST_COST fixture=empty_db_template phase=clone copy_ms=%d open_ms=%d bytes=%d", copyMS, time.Since(start).Milliseconds(), len(raw))
	return s, err
}

func TestIndependentEmptyDatabaseTemplate(t *testing.T) {
	ctx := t.Context()
	start := time.Now()
	fresh, err := Open(ctx, t.TempDir())
	check(t, err)
	freshMS := time.Since(start).Milliseconds()
	defer fresh.Close()
	dirA, dirB := t.TempDir(), t.TempDir()
	a, err := openEmptyTestDatabase(t, dirA)
	check(t, err)
	defer a.Close()
	b, err := openEmptyTestDatabase(t, dirB)
	check(t, err)
	defer b.Close()
	raw, err := emptyTestDatabaseBytes(t)
	check(t, err)
	template := bytes.Clone(raw)
	// 同一份实际 DDL、触发器、Schema checksum、初始代际与连接级保护。
	schema := func(s *Store) []string {
		rows, err := s.db.QueryContext(ctx, "SELECT type||':'||name||':'||coalesce(sql,'') FROM sqlite_master ORDER BY type,name")
		check(t, err)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var v string
			check(t, rows.Scan(&v))
			out = append(out, v)
		}
		check(t, rows.Err())
		return out
	}
	want := schema(fresh)
	epoch := readProjectionTestEpoch(t, fresh.db, 0)
	for _, s := range []*Store{a, b} {
		if !reflect.DeepEqual(schema(s), want) || readProjectionTestEpoch(t, s.db, 0) != epoch {
			t.Fatal("空库 Schema 或初始代际不同")
		}
		var fk, recursive, busy int
		var mode, integrity string
		check(t, s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk))
		check(t, s.db.QueryRowContext(ctx, "PRAGMA recursive_triggers").Scan(&recursive))
		check(t, s.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy))
		check(t, s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode))
		check(t, s.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity))
		if fk != 1 || recursive != 1 || busy != 5000 || mode != "wal" || integrity != "ok" {
			t.Fatal("连接或完整性保护不同", fk, recursive, busy, mode, integrity)
		}
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&n))
		if n != 0 {
			t.Fatal("空库外键错误", n)
		}
		if _, err := s.db.ExecContext(ctx, "INSERT INTO disc(release_id) VALUES(999999)"); err == nil {
			t.Fatal("外键保护无效")
		}
	}
	r, err := a.CreateRelease(ctx, Release{Title: "only A"})
	check(t, err)
	for _, s := range []*Store{fresh, b} {
		rows, err := s.Releases(ctx, 0, 50)
		check(t, err)
		if len(rows) != 0 || readProjectionTestEpoch(t, s.db, 0) != epoch {
			t.Fatal("不同管理库发生状态泄漏", rows)
		}
	}
	r2, err := b.CreateRelease(ctx, Release{Title: "only B"})
	check(t, err)
	if r2.ID != r.ID {
		t.Fatal("序列未从独立基线起步")
	}
	got, err := a.Release(ctx, r.ID)
	check(t, err)
	if got.Title != "only A" || !bytes.Equal(raw, template) {
		t.Fatal("副本或模板被其他测试修改")
	}
	infoA, err := os.Stat(filepath.Join(dirA, "discavium.db"))
	check(t, err)
	infoB, err := os.Stat(filepath.Join(dirB, "discavium.db"))
	check(t, err)
	if os.SameFile(infoA, infoB) {
		t.Fatal("副本共享同一物理文件身份")
	}
	if _, err := openEmptyTestDatabase(t, dirA); err == nil {
		t.Fatal("错误覆盖已存在的管理库")
	}
	t.Logf("V050_TEST_DATABASE_TEMPLATE_PASS fresh_open_ms=%d isolated=true schema=true epoch=true foreign_keys=true wal=true recursive_triggers=true no_overwrite=true immutable=true pilot_only=true", freshMS)
}
