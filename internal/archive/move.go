package archive

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"
)

const missingMoveQuery = observationQuery + ` AND b.observation_state='unseen_unverified'
 AND EXISTS (SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='complete' AND r.id>b.last_seen_scan)
 AND NOT EXISTS (SELECT 1 FROM file_verification v WHERE v.binding_id=b.id AND v.outcome='conflict')`

type FileMove struct {
	ID                   int64  `json:"id"`
	SourceLocationID     int64  `json:"source_location_id"`
	TargetLocationID     int64  `json:"target_location_id"`
	OriginalFileID       int64  `json:"original_file_id"`
	NewVersionID         int64  `json:"new_version_id"`
	SourceVerificationID int64  `json:"source_verification_id"`
	TargetVerificationID int64  `json:"target_verification_id"`
	ConfirmedAt          string `json:"confirmed_at"`
}

// 仅装饰既有拒绝原因，不改变移动/缺失的判断，也不暴露底层路径。
type pathCheckError struct {
	reason string
	cause  error
}

func (e *pathCheckError) Error() string { return e.cause.Error() }
func (e *pathCheckError) Unwrap() error { return e.cause }

func pathCheckFailure(reason string, err error) error {
	return &pathCheckError{reason: reason, cause: err}
}

func rootCheckFailure(err error) error {
	switch {
	case errors.Is(err, os.ErrPermission):
		return pathCheckFailure("root_access_error", err)
	case errors.Is(err, os.ErrNotExist):
		return pathCheckFailure("root_path_not_visible", err)
	default:
		return pathCheckFailure("root_unverified", err)
	}
}

func fileCheckFailure(err error) error {
	switch {
	case errors.Is(err, os.ErrPermission):
		return pathCheckFailure("file_access_error", err)
	case errors.Is(err, os.ErrNotExist):
		return pathCheckFailure("file_path_not_visible", err)
	default:
		return pathCheckFailure("file_unverified", err)
	}
}

// 复核授权根及路径。只接受普通目录链；旧位置必须现场不可见，
// 而不是因为权限失败、掉线、链接或旧扫描而被当作已移动。
func (s *Store) checkMovePath(x verifySource, missing bool) error {
	canonical, err := CanonicalDir(x.root)
	if err != nil {
		return rootCheckFailure(err)
	}
	if canonical != x.root || Overlap(canonical, s.dataDir) || !fs.ValidPath(x.path) || x.path == "." {
		return pathCheckFailure("unsafe_registered_path", errors.New("登记根或相对路径已变化"))
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return rootCheckFailure(err)
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return rootCheckFailure(err)
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return rootCheckFailure(err)
	}
	key, err := observedKey(dir, info)
	if err != nil || key != x.rootKey {
		reason := "root_identity_conflict"
		if err != nil {
			reason = "root_identity_unknown"
		}
		return pathCheckFailure(reason, errors.New("根身份观察值冲突"))
	}
	management, err := os.Stat(s.dataDir)
	if err != nil || os.SameFile(info, management) {
		return pathCheckFailure("unsafe_management_boundary", errors.New("管理目录边界异常"))
	}
	checkRoot := func() error {
		current, err := os.Stat(canonical)
		if err != nil || !os.SameFile(info, current) {
			return pathCheckFailure("root_changed_during_check", errors.New("根目录已变化"))
		}
		return nil
	}
	parts := strings.Split(x.path, "/")
	for i := range parts {
		rel := strings.Join(parts[:i+1], "/")
		st, err := root.Lstat(rel)
		if missing && errors.Is(err, os.ErrNotExist) {
			return checkRoot()
		}
		if err != nil {
			return fileCheckFailure(err)
		}
		if i < len(parts)-1 {
			if !st.IsDir() || os.SameFile(st, management) {
				return pathCheckFailure("unsafe_directory_chain", errors.New("目录链不安全"))
			}
			f, err := root.Open(rel)
			if err != nil {
				return fileCheckFailure(err)
			}
			actual, err := f.Stat()
			if err != nil {
				f.Close()
				return fileCheckFailure(err)
			}
			k, err := observedKey(f, actual)
			f.Close()
			if err != nil || !os.SameFile(st, actual) || deviceKey(k) != deviceKey(key) {
				return pathCheckFailure("directory_identity_conflict", errors.New("目录设备或身份变化"))
			}
			continue
		}
		if missing {
			return pathCheckFailure("file_still_present", errors.New("旧位置仍存在，不允许确认移动"))
		}
		if !st.Mode().IsRegular() {
			return pathCheckFailure("not_regular_file", errors.New("目标不是普通文件"))
		}
		f, err := root.Open(rel)
		if err != nil {
			return fileCheckFailure(err)
		}
		actual, err := f.Stat()
		if err != nil {
			f.Close()
			return fileCheckFailure(err)
		}
		k, err := observedKey(f, actual)
		f.Close()
		if err != nil || !os.SameFile(st, actual) || k != x.key || deviceKey(k) != deviceKey(key) || actual.Size() != x.size || actual.ModTime().UnixNano() != x.mtime {
			return pathCheckFailure("file_observation_conflict", errors.New("目标文件观察变化"))
		}
		return checkRoot()
	}
	return pathCheckFailure("unsafe_registered_path", errors.New("无效路径"))
}

// ConfirmMove 是人工确认的管理关系调整，不执行物理移动。
// 新位置完整字节校验在写事务外；保留旧位置、旧版本及两份真实校验证据。
func (s *Store) ConfirmMove(ctx context.Context, sourceID, targetID int64) (FileMove, error) {
	var out FileMove
	if sourceID <= 0 || targetID <= 0 || sourceID == targetID {
		return out, errors.New("源及目标位置 ID 无效")
	}
	source, err := readVerifySource(s.db.QueryRowContext(ctx, missingMoveQuery, sourceID))
	if err != nil {
		return out, err
	}
	target, err := readVerifySource(s.db.QueryRowContext(ctx, verifyQuery, targetID))
	if err != nil {
		return out, err
	}
	if source.size != target.size {
		return out, errors.New("源及目标字节长度不同")
	}
	if err = s.checkMovePath(source, true); err != nil {
		return out, err
	}
	if err = s.checkMovePath(target, false); err != nil {
		return out, err
	}
	// VerifyFile 复用已批准校验链，结果保存后再次核查登记及现场。
	v, err := s.VerifyFile(ctx, targetID)
	if err != nil {
		return out, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE storage_location SET scan_state=scan_state WHERE id=? AND scan_state='complete'", source.storage)
	if err != nil {
		return out, err
	}
	if err = exactlyOne(res); err != nil {
		return out, err
	}
	currentSource, err := readVerifySource(tx.QueryRowContext(ctx, missingMoveQuery, sourceID))
	if err != nil || currentSource != source {
		return out, errors.New("源登记已变化")
	}
	currentTarget, err := readVerifySource(tx.QueryRowContext(ctx, verifyQuery, targetID))
	if err != nil || currentTarget != target || v.VersionID != target.version {
		return out, errors.New("目标登记已变化")
	}
	var sourceFile, targetFile int64
	err = tx.QueryRowContext(ctx, "SELECT original_file_id FROM location_binding WHERE id=?", source.binding).Scan(&sourceFile)
	if err != nil {
		return out, err
	}
	err = tx.QueryRowContext(ctx, "SELECT original_file_id FROM location_binding WHERE id=?", target.binding).Scan(&targetFile)
	if err != nil {
		return out, err
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM location_binding WHERE original_file_id=? AND ended_at IS NULL`, sourceFile).Scan(&count)
	if err != nil || count != 1 || sourceFile == targetFile {
		return out, errors.New("源有其他有效位置或身份冲突")
	}
	// 仅接纳未曾归档的独立候选；有历史业务关系的对象不做合并。
	err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM archive_member WHERE original_file_id=?)+(SELECT count(*) FROM location_binding WHERE original_file_id=?)`, targetFile, targetFile).Scan(&count)
	if err != nil || count != 1 {
		return out, errors.New("目标已有独立档案或位置历史，拒绝合并")
	}
	sourceEvidence, digest, err := baselineEvidence(ctx, tx, source.binding)
	if err != nil || digest != v.Digest {
		return out, errors.New("缺少源历史基准或字节校验不同")
	}
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM file_verification WHERE id=? AND binding_id=? AND scan_id=? AND byte_length=? AND digest=? AND outcome IN ('baseline','match')`, v.ID, target.binding, target.scan, target.size, digest).Scan(&count)
	if err != nil || count != 1 {
		return out, errors.New("目标校验证据不适用")
	}
	if err = s.checkMovePath(source, true); err != nil {
		return out, err
	}
	if err = s.checkMovePath(target, false); err != nil {
		return out, err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	for _, binding := range []int64{source.binding, target.binding} {
		res, err = tx.ExecContext(ctx, "UPDATE location_binding SET ended_at=? WHERE id=? AND ended_at IS NULL", stamp, binding)
		if err != nil {
			return out, err
		}
		if err = exactlyOne(res); err != nil {
			return out, err
		}
	}
	res, err = tx.ExecContext(ctx, "UPDATE file_location SET retired_at=? WHERE id=? AND retired_at IS NULL", stamp, sourceID)
	if err != nil {
		return out, err
	}
	if err = exactlyOne(res); err != nil {
		return out, err
	}
	// 物理观察字段属于目标；新版本仍归属于源 OriginalFile。
	res, err = tx.ExecContext(ctx, `INSERT INTO content_version(original_file_id,byte_length,mtime_ns,observed_key,format,parse_state,metadata_json,parse_error)
 SELECT ?,byte_length,mtime_ns,observed_key,format,parse_state,metadata_json,parse_error FROM content_version WHERE id=?`, sourceFile, target.version)
	if err != nil {
		return out, err
	}
	if err = exactlyOne(res); err != nil {
		return out, err
	}
	version, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	res, err = tx.ExecContext(ctx, "INSERT INTO location_binding(location_id,original_file_id,version_id,last_seen_scan,observation_state) VALUES(?,?,?,?,'observed_unverified')", targetID, sourceFile, version, target.scan)
	if err != nil {
		return out, err
	}
	binding, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	res, err = tx.ExecContext(ctx, "INSERT INTO file_move(source_verification_id,target_verification_id,source_binding_id,target_binding_id,new_binding_id,confirmed_at) VALUES(?,?,?,?,?,?)", sourceEvidence, v.ID, source.binding, target.binding, binding, stamp)
	if err != nil {
		return out, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return FileMove{id, sourceID, targetID, sourceFile, version, sourceEvidence, v.ID, stamp}, nil
}

func (s *Store) Moves(ctx context.Context, after int64, limit int) ([]FileMove, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("分页参数无效")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,a.location_id,b.location_id,c.original_file_id,c.version_id,m.source_verification_id,m.target_verification_id,m.confirmed_at
 FROM file_move m JOIN location_binding a ON a.id=m.source_binding_id
 JOIN location_binding b ON b.id=m.target_binding_id JOIN location_binding c ON c.id=m.new_binding_id
 WHERE m.id>? ORDER BY m.id LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]FileMove, 0)
	for rows.Next() {
		var m FileMove
		if err = rows.Scan(&m.ID, &m.SourceLocationID, &m.TargetLocationID, &m.OriginalFileID, &m.NewVersionID, &m.SourceVerificationID, &m.TargetVerificationID, &m.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
