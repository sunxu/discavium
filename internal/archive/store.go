package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

//go:embed 001.sql
var migration string

//go:embed 002.sql
var migration2 string

//go:embed 003.sql
var migration3 string

//go:embed 004.sql
var migration4 string

//go:embed 005.sql
var migration5 string

//go:embed 006.sql
var migration6 string

//go:embed 007.sql
var migration7 string

//go:embed 008.sql
var migration8 string

//go:embed 009.sql
var migration9 string

//go:embed 010.sql
var migration10 string

//go:embed 011.sql
var migration11 string

//go:embed 012.sql
var migration12 string

//go:embed 013.sql
var migration13 string

//go:embed 014.sql
var migration14 string

//go:embed 015.sql
var migration15 string

//go:embed 016.sql
var migration16 string

//go:embed 017.sql
var migration17 string

//go:embed 018.sql
var migration18 string

//go:embed 019.sql
var migration19 string

//go:embed 020.sql
var migration20 string

//go:embed 021.sql
var migration21 string

//go:embed 022.sql
var migration22 string

//go:embed 023.sql
var migration23 string

//go:embed 024.sql
var migration24 string

//go:embed 025.sql
var migration25 string

//go:embed 026.sql
var migration26 string

//go:embed 027.sql
var migration27 string

//go:embed 028.sql
var migration28 string

//go:embed 029.sql
var migration29 string

//go:embed 030.sql
var migration30 string

//go:embed 031.sql
var migration31 string

//go:embed 032.sql
var migration32 string

//go:embed 033.sql
var migration33 string

//go:embed 034.sql
var migration34 string

//go:embed 035.sql
var migration35 string

//go:embed 036.sql
var migration36 string

//go:embed 037.sql
var migration37 string

//go:embed 038.sql
var migration38 string

//go:embed 039.sql
var migration39 string

//go:embed 040.sql
var migration40 string

//go:embed 041.sql
var migration41 string

//go:embed 042.sql
var migration42 string

//go:embed 043.sql
var migration43 string

//go:embed 044.sql
var migration44 string

//go:embed 045.sql
var migration45 string

//go:embed 046.sql
var migration46 string

//go:embed 047.sql
var migration47 string

//go:embed 048.sql
var migration48 string

func schemaMigrations() []string {
	return []string{migration, migration2, migration3, migration4, migration5, migration6, migration7, migration8, migration9, migration10, migration11, migration12, migration13, migration14, migration15, migration16, migration17, migration18, migration19, migration20, migration21, migration22, migration23, migration24, migration25, migration26, migration27, migration28, migration29, migration30, migration31, migration32, migration33, migration34, migration35, migration36, migration37, migration38, migration39, migration40, migration41, migration42, migration43, migration44, migration45, migration46, migration47, migration48}
}

type Store struct {
	db            *sql.DB
	dataDir       string
	virtualConfig VirtualConfig
	prepareSlot   chan struct{}
	verifyMu      sync.Mutex
	cueReview     cueReviewCache
}

// 管理目录须由操作人显式建立；不在扫描目录创建任何文件。
// 复用 SQLite 实验的 URI、连接级外键及 WAL 配置。
func Open(ctx context.Context, dataDir string) (*Store, error) {
	return OpenConfigured(ctx, dataDir, DefaultVirtualConfig())
}

func OpenConfigured(ctx context.Context, dataDir string, config VirtualConfig) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	dir, err := CanonicalDir(dataDir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "discavium.db")
	// 在 SQLite 可能写入之前拒绝已有符号链接、硬链接及非普通文件。
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := checkManagementFile(path + suffix); err != nil {
			return nil, err
		}
	}
	fresh, err := prepareDatabaseFile(path)
	if err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	// REPLACE 的隐式删除也必须失效旧发行范围；每次连接均启用。
	q.Add("_pragma", "recursive_triggers(1)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(e error) (*Store, error) { db.Close(); return nil, e }
	if fresh {
		// 先在默认回滚日志模式下原子初始化，格式标识落入数据库主文件后再启用 WAL。
		if err = initializeSchema(ctx, db); err != nil {
			return fail(err)
		}
		if err = checkCurrentDatabaseHeader(path); err != nil {
			return fail(err)
		}
	} else if _, err = checkMigrationRecords(ctx, db); err != nil {
		return fail(err)
	}
	var mode string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return fail(err)
	}
	if mode != "wal" {
		return fail(fmt.Errorf("未启用 WAL: %s", mode))
	}
	return &Store{db: db, dataDir: dir, virtualConfig: config, prepareSlot: make(chan struct{}, 1)}, nil
}

// initializeSchema 仅供全新数据库使用。既有库只验证当前完整定义，不执行跨版本迁移。
func initializeSchema(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL)"); err != nil {
		return err
	}
	for i, script := range schemaMigrations() {
		sum := sha256.Sum256([]byte(script))
		if _, err = tx.ExecContext(ctx, script); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations VALUES(?,?)", i+1, hex.EncodeToString(sum[:])); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id=%d", currentDatabaseApplicationID)); err != nil {
		return err
	}
	return tx.Commit()
}

// 管理目录必须是可信的独立目录；不承诺抵抗并发恶意替换。
func checkManagementFile(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("管理数据库及附属文件必须是普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return err
	}
	if !actual.Mode().IsRegular() || !os.SameFile(info, actual) || !singleLink(f, actual) {
		return errors.New("管理数据库或附属文件身份异常或存在硬链接")
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }
func CanonicalDir(path string) (string, error) {
	if path == "" {
		return "", errors.New("必须指定目录")
	}
	a, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	a, e = filepath.EvalSymlinks(a)
	if e != nil {
		return "", e
	}
	i, e := os.Stat(a)
	if e != nil {
		return "", e
	}
	if !i.IsDir() {
		return "", errors.New("不是目录")
	}
	return filepath.Clean(a), nil
}

// 保守使用大小写无关比较拒绝重叠授权根；实际文件路径键不盲目小写。
func Overlap(a, b string) bool {
	a, b = strings.ToLower(filepath.Clean(a)), strings.ToLower(filepath.Clean(b))
	contains := func(x, y string) bool {
		r, e := filepath.Rel(x, y)
		return e == nil && (r == "." || r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)))
	}
	return contains(a, b) || contains(b, a)
}

type Entry struct {
	ID               int64  `json:"location_id"`
	StorageID        int64  `json:"storage_id"`
	Path             string `json:"relative_path"`
	OriginalFileID   int64  `json:"original_file_id"`
	VersionID        int64  `json:"version_id"`
	Size             int64  `json:"size"`
	Format           string `json:"format"`
	ParseState       string `json:"parse_state"`
	ObservationState string `json:"observation_state"`
}

// ListDirectory 只预览指定存储下的目录及其子目录的当前登记记录。
// 目录结构不证明档案或来源身份，也不创建任何关联。
func (s *Store) ListDirectory(ctx context.Context, storageID int64, dir string, after int64, limit int) ([]Entry, error) {
	if storageID <= 0 || !fs.ValidPath(dir) {
		return nil, errors.New("存储 ID 或相对目录无效")
	}
	prefix := ""
	if dir != "." {
		prefix = dir + "/"
	}
	return s.listEntries(ctx, after, limit, " AND l.storage_id=? AND substr(l.relative_path,1,length(?))=?", storageID, prefix, prefix)
}

// ListUngrouped 只列出没有活动档案成员关系的当前登记位置。
// 按原始文件身份排除已归组文件，不以路径、标签或字节重复推断来源。
// storageID=0 且 dir="" 表示全部登记根；其他情况仅预览明确选择的目录范围。
// 返回观察状态供审核，不把离线、异常或未验证观察当作可安全确认的文件。
func (s *Store) ListUngrouped(ctx context.Context, storageID int64, dir string, after int64, limit int) ([]Entry, error) {
	return listUngrouped(ctx, s.db, storageID, dir, after, limit)
}

func listUngrouped(ctx context.Context, db entryQueryReader, storageID int64, dir string, after int64, limit int) ([]Entry, error) {
	const ungrouped = " AND NOT EXISTS (SELECT 1 FROM archive_member m WHERE m.original_file_id=b.original_file_id AND m.ended_at IS NULL)"
	if storageID == 0 && dir == "" {
		return listEntries(ctx, db, after, limit, ungrouped)
	}
	if storageID <= 0 || !fs.ValidPath(dir) {
		return nil, errors.New("存储 ID 或相对目录无效")
	}
	prefix := ""
	if dir != "." {
		prefix = dir + "/"
	}
	return listEntries(ctx, db, after, limit, ungrouped+" AND l.storage_id=? AND substr(l.relative_path,1,length(?))=?", storageID, prefix, prefix)
}

// ListOriginalFile 仅列出指定原始文件的当前登记位置及固定版本，不改变任何关联。
func (s *Store) ListOriginalFile(ctx context.Context, originalFileID, after int64, limit int) ([]Entry, error) {
	if originalFileID <= 0 {
		return nil, errors.New("原始文件 ID 无效")
	}
	return s.listEntries(ctx, after, limit, " AND b.original_file_id=?", originalFileID)
}

func (s *Store) List(ctx context.Context, after int64, limit int) ([]Entry, error) {
	return s.listEntries(ctx, after, limit, "")
}

type entryQueryReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *Store) listEntries(ctx context.Context, after int64, limit int, filter string, args ...any) ([]Entry, error) {
	return listEntries(ctx, s.db, after, limit, filter, args...)
}

func listEntries(ctx context.Context, db entryQueryReader, after int64, limit int, filter string, args ...any) ([]Entry, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	// filter 仅由上述固定 SQL 片段提供，用户值始终绑定为参数。
	params := append([]any{after}, args...)
	params = append(params, limit)
	rows, e := db.QueryContext(ctx, `SELECT l.id,l.storage_id,l.relative_path,b.original_file_id,b.version_id,v.byte_length,v.format,v.parse_state,b.observation_state FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL JOIN content_version v ON v.id=b.version_id WHERE l.retired_at IS NULL AND l.id>?`+filter+" ORDER BY l.id LIMIT ?", params...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]Entry, 0)
	for rows.Next() {
		var x Entry
		if e = rows.Scan(&x.ID, &x.StorageID, &x.Path, &x.OriginalFileID, &x.VersionID, &x.Size, &x.Format, &x.ParseState, &x.ObservationState); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

type Storage struct {
	ID         int64   `json:"id"`
	RootPath   string  `json:"root_path"`
	ScanState  string  `json:"scan_state"`
	LastScanAt *string `json:"last_scan_at"`
}

func (s *Store) Storages(ctx context.Context) ([]Storage, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT id,root_path,scan_state,last_scan_at FROM storage_location ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]Storage, 0)
	for rows.Next() {
		var x Storage
		if e = rows.Scan(&x.ID, &x.RootPath, &x.ScanState, &x.LastScanAt); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// 按已登记 ID 扫描，不将不可访问根解释为档案缺失。
// 拒绝重定向到其他规范路径；不创建新的存储登记。
func (s *Store) ScanRegistered(ctx context.Context, id int64, full bool) (ScanResult, error) {
	out := ScanResult{StorageID: id}
	var path string
	if e := s.db.QueryRowContext(ctx, "SELECT root_path FROM storage_location WHERE id=?", id).Scan(&path); e != nil {
		return out, e
	}
	canonical, e := CanonicalDir(path)
	if e == nil && canonical == path {
		return s.scan(ctx, path, full, id)
	}
	state := "unavailable"
	if errors.Is(e, os.ErrPermission) {
		state = "access_error"
	}
	if e == nil {
		state = "identity_conflict"
		e = errors.New("规范路径已变化，拒绝重新绑定")
	}
	out.State = state
	// 不覆盖正在执行的任务状态。
	_, updateErr := s.db.ExecContext(ctx, "UPDATE storage_location SET scan_state=? WHERE id=? AND root_path=? AND NOT EXISTS (SELECT 1 FROM scan_run WHERE storage_id=? AND state='running')", state, id, path, id)
	return out, errors.Join(e, updateErr)
}
