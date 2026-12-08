package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

var ErrContentConflict = errors.New("字节校验与已有基准冲突，需要重新扫描核查")

type Verification struct {
	ID         int64  `json:"id"`
	LocationID int64  `json:"location_id"`
	VersionID  int64  `json:"version_id"`
	Algorithm  string `json:"algorithm"`
	Digest     string `json:"digest"`
	ByteLength int64  `json:"byte_length"`
	ObservedAt string `json:"observed_at"`
	Outcome    string `json:"outcome"`
}

type verifySource struct {
	storage, binding, version, scan, size, mtime int64
	path, key, root, rootKey                     string
}

const observationQuery = `SELECT l.storage_id,b.id,b.version_id,b.last_seen_scan,v.byte_length,v.mtime_ns,l.relative_path,v.observed_key,s.root_path,s.root_key
 FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL
 JOIN content_version v ON v.id=b.version_id JOIN storage_location s ON s.id=l.storage_id
 WHERE l.id=? AND l.retired_at IS NULL AND s.scan_state='complete'
 AND NOT EXISTS (SELECT 1 FROM scan_run WHERE storage_id=s.id AND state='running')`

const verifyQuery = observationQuery + ` AND b.observation_state='observed_unverified'`

// 移动后的基准引用实际读取证据，不制造新的校验记录。
func baselineEvidence(ctx context.Context, tx *sql.Tx, bindingID int64) (int64, string, error) {
	var id int64
	var digest string
	err := tx.QueryRowContext(ctx, `SELECT id,digest FROM file_verification WHERE binding_id=? AND outcome='baseline'
 UNION ALL SELECT v.id,v.digest FROM file_move m JOIN file_verification v ON v.id=m.target_verification_id WHERE m.new_binding_id=?
 ORDER BY id LIMIT 1`, bindingID, bindingID).Scan(&id, &digest)
	return id, digest, err
}

// ListFileReview 只使用当前活动登记及持久证据，不读取原件或推断现场离线、损坏。
// 移动确认引用的基准与 baselineEvidence 保持一致，旧绑定的证据不自动继承。
func (s *Store) ListFileReview(ctx context.Context, state string, after int64, limit int) ([]Entry, error) {
	switch state {
	case "no_baseline":
		return s.listEntries(ctx, after, limit, ` AND NOT EXISTS (SELECT 1 FROM file_verification f WHERE f.binding_id=b.id AND f.outcome='baseline')
 AND NOT EXISTS (SELECT 1 FROM file_move m JOIN file_verification f ON f.id=m.target_verification_id WHERE m.new_binding_id=b.id)`)
	case "observation_attention":
		return s.listEntries(ctx, after, limit, ` AND (b.observation_state<>'observed_unverified'
 OR EXISTS (SELECT 1 FROM storage_location s WHERE s.id=l.storage_id AND s.scan_state<>'complete')
 OR EXISTS (SELECT 1 FROM scan_run r WHERE r.storage_id=l.storage_id AND r.state='running'))`)
	default:
		return nil, ErrInvalidReleaseData
	}
}

func readVerifySource(row *sql.Row) (verifySource, error) {
	var x verifySource
	err := row.Scan(&x.storage, &x.binding, &x.version, &x.scan, &x.size, &x.mtime, &x.path, &x.key, &x.root, &x.rootKey)
	return x, err
}

type cancellableReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cancellableReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// VerifyFile 按需读取一次已登记文件。基准只证明此次实际读取的字节，
// 不证明来源、历史健康状态、PCM 或之后的文件内容；不自动合并身份。
func (s *Store) VerifyFile(ctx context.Context, locationID int64) (Verification, error) {
	if !s.verifyMu.TryLock() {
		return Verification{}, ErrVerificationBusy
	}
	defer s.verifyMu.Unlock()
	return s.verifyFile(ctx, locationID, 0, nil)
}

func (s *Store) verifyFile(ctx context.Context, locationID, expectedVersion int64, remaining *int64) (Verification, error) {
	var out Verification
	if locationID <= 0 {
		return out, errors.New("位置 ID 无效")
	}
	x, err := readVerifySource(s.db.QueryRowContext(ctx, verifyQuery, locationID))
	if err != nil {
		return out, err
	}
	if expectedVersion != 0 && x.version != expectedVersion {
		return out, ErrVerificationVersion
	}
	if remaining != nil {
		// 预留全部可能读取字节（含 EOF 检查）；失败也不返还预算。
		if x.size < 0 || x.size >= *remaining {
			return out, ErrVerificationBudget
		}
		*remaining -= x.size + 1
	}
	canonical, err := CanonicalDir(x.root)
	if err != nil || canonical != x.root || Overlap(canonical, s.dataDir) || !fs.ValidPath(x.path) || x.path == "." {
		return out, errors.New("登记根或相对路径已变化")
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return out, err
	}
	defer root.Close()
	rf, err := root.Open(".")
	if err != nil {
		return out, err
	}
	defer rf.Close()
	ri, err := rf.Stat()
	if err != nil {
		return out, err
	}
	rk, err := observedKey(rf, ri)
	if err != nil || rk != x.rootKey {
		return out, errors.New("根身份观察值冲突")
	}
	info, err := root.Lstat(x.path)
	if err != nil || !info.Mode().IsRegular() {
		return out, errors.New("登记文件不可读或不再是普通文件")
	}
	f, err := root.Open(x.path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return out, err
	}
	key, err := observedKey(f, before)
	if err != nil || !before.Mode().IsRegular() || !os.SameFile(info, before) || key != x.key || deviceKey(key) != deviceKey(rk) || before.Size() != x.size || before.ModTime().UnixNano() != x.mtime {
		return out, errors.New("文件观察已变化，需先重新扫描")
	}
	h := sha256.New()
	reader := cancellableReader{ctx: ctx, r: f}
	n, err := io.CopyN(h, reader, x.size)
	if err != nil {
		return out, err
	}
	var extra [1]byte
	if n != x.size {
		return out, errors.New("读取长度不一致")
	}
	if n, err := reader.Read(extra[:]); n != 0 || err != io.EOF {
		return out, errors.New("读取期间文件长度变化或读取失败")
	}
	stable := func() bool {
		after, e := f.Stat()
		if e != nil || !os.SameFile(before, after) || after.Size() != x.size || after.ModTime().UnixNano() != x.mtime {
			return false
		}
		current, e := root.Lstat(x.path)
		if e != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) || current.Size() != x.size || current.ModTime().UnixNano() != x.mtime {
			return false
		}
		now, e := os.Stat(canonical)
		return e == nil && os.SameFile(ri, now)
	}
	if !stable() {
		return out, errors.New("读取期间观察变化")
	}
	out = Verification{LocationID: locationID, VersionID: x.version, Algorithm: "sha256", Digest: hex.EncodeToString(h.Sum(nil)), ByteLength: x.size, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano), Outcome: "baseline"}
	// 完整读取在事务外执行；短写事务先获得写锁，再核对输入观察。
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Verification{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE storage_location SET scan_state=scan_state WHERE id=? AND scan_state='complete'", x.storage)
	if err != nil {
		return Verification{}, err
	}
	if err = exactlyOne(res); err != nil {
		return Verification{}, err
	}
	current, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, locationID))
	if err != nil || current != x || !stable() {
		return Verification{}, errors.New("校验输入已变化，拒绝保存")
	}
	var baseline string
	_, baseline, err = baselineEvidence(ctx, tx, x.binding)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return Verification{}, err
	case baseline == out.Digest:
		out.Outcome = "match"
	default:
		out.Outcome = "conflict"
	}
	res, err = tx.ExecContext(ctx, "INSERT INTO file_verification(binding_id,scan_id,algorithm,digest,byte_length,observed_at,outcome) VALUES(?,?,?,?,?,?,?)", x.binding, x.scan, out.Algorithm, out.Digest, out.ByteLength, out.ObservedAt, out.Outcome)
	if err != nil {
		return Verification{}, err
	}
	out.ID, err = res.LastInsertId()
	if err != nil {
		return Verification{}, err
	}
	if out.Outcome == "conflict" {
		res, err = tx.ExecContext(ctx, "UPDATE location_binding SET observation_state='content_conflict' WHERE id=? AND ended_at IS NULL", x.binding)
		if err != nil {
			return Verification{}, err
		}
		if err = exactlyOne(res); err != nil {
			return Verification{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Verification{}, err
	}
	if out.Outcome == "conflict" {
		return out, ErrContentConflict
	}
	return out, nil
}

// Verifications 返回实际校验历史，不把旧基准声明为当前有效结果。
func (s *Store) Verifications(ctx context.Context, locationID, after int64, limit int) ([]Verification, error) {
	if locationID <= 0 || after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT v.id,b.location_id,b.version_id,v.algorithm,v.digest,v.byte_length,v.observed_at,v.outcome
 FROM file_verification v JOIN location_binding b ON b.id=v.binding_id WHERE b.location_id=? AND v.id>? ORDER BY v.id LIMIT ?`, locationID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Verification, 0)
	for rows.Next() {
		var v Verification
		if err = rows.Scan(&v.ID, &v.LocationID, &v.VersionID, &v.Algorithm, &v.Digest, &v.ByteLength, &v.ObservedAt, &v.Outcome); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
