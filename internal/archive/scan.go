package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ScanResult struct {
	StorageID       int64  `json:"storage_id"`
	ScanID          int64  `json:"scan_id"`
	State           string `json:"state"`
	Observed        int    `json:"observed"`
	Unchanged       int    `json:"unchanged"`
	NewObservations int    `json:"new_observations"`
	Skipped         int    `json:"skipped"`
	ParseErrors     int    `json:"parse_errors"`
}

// 登记已明确授权的根，拒绝重叠根。第一切片不推断设备身份或跨根副本。
// 根身份观察变化须人工核查；保留旧记录，不作缺失判定。
func (s *Store) Scan(ctx context.Context, path string, full bool) (ScanResult, error) {
	return s.scan(ctx, path, full, 0)
}

func (s *Store) scan(ctx context.Context, path string, full bool, expectedID int64) (out ScanResult, err error) {
	requested := path
	path, e := CanonicalDir(path)
	if e != nil {
		return out, e
	}
	if expectedID != 0 && path != requested {
		return out, errors.New("已登记根的规范路径已变化")
	}
	if Overlap(path, s.dataDir) {
		return out, errors.New("扫描根与管理目录重叠")
	}
	root, e := os.OpenRoot(path)
	if e != nil {
		return out, e
	}
	defer root.Close()
	rootFile, e := root.Open(".")
	if e != nil {
		return out, e
	}
	defer rootFile.Close()
	rootInfo, e := rootFile.Stat()
	if e != nil {
		return out, e
	}
	rootKey, e := observedKey(rootFile, rootInfo)
	if e != nil {
		return out, e
	}
	managementInfo, e := os.Stat(s.dataDir)
	if e != nil {
		return out, e
	}
	if os.SameFile(rootInfo, managementInfo) {
		return out, errors.New("扫描根与管理目录为同一目录")
	}
	rootDevice := deviceKey(rootKey)
	visited := map[string]bool{rootKey: true}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if e = rejectVirtualMountOverlap(ctx, tx, path, rootKey); e != nil {
		return out, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT root_path,root_key FROM storage_location")
	if e != nil {
		return out, e
	}
	var conflict bool
	for rows.Next() {
		var p, k string
		if e = rows.Scan(&p, &k); e != nil {
			rows.Close()
			return out, e
		}
		if p != path && (Overlap(p, path) || k == rootKey) {
			rows.Close()
			return out, errors.New("扫描根与既有授权根重叠或身份观察值相同")
		}
		if p == path && k != rootKey {
			conflict = true
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	if expectedID != 0 {
		var currentPath string
		if e = tx.QueryRowContext(ctx, "SELECT root_path FROM storage_location WHERE id=?", expectedID).Scan(&currentPath); e != nil {
			return out, e
		}
		if currentPath != path {
			return out, errors.New("存储已重新绑定，拒绝旧路径扫描")
		}
	}
	if conflict {
		if _, e = tx.ExecContext(ctx, "UPDATE storage_location SET scan_state='identity_conflict' WHERE root_path=? AND NOT EXISTS (SELECT 1 FROM scan_run WHERE storage_id=storage_location.id AND state='running')", path); e != nil {
			return out, e
		}
		if e = tx.Commit(); e != nil {
			return out, e
		}
		out.State = "identity_conflict"
		return out, errors.New("根身份观察值变化，拒绝沿用旧登记")
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO storage_location(root_path,root_key) VALUES(?,?) ON CONFLICT(root_path) DO NOTHING", path, rootKey); e != nil {
		return out, e
	}
	if e = tx.QueryRowContext(ctx, "SELECT id FROM storage_location WHERE root_path=?", path).Scan(&out.StorageID); e != nil {
		return out, e
	}
	// 部分唯一索引禁止竞争扫描；任务状态是写入栅栏，人工终止后旧任务不可再提交。
	var active int
	if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM scan_run WHERE storage_id=? AND state='running'", out.StorageID).Scan(&active); e != nil {
		return out, e
	}
	if active != 0 {
		return out, errors.New("该存储存在未完成扫描，拒绝竞争扫描")
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	res, e := tx.ExecContext(ctx, "INSERT INTO scan_run(storage_id,started_at,state) VALUES(?,?,'running')", out.StorageID, stamp)
	if e != nil {
		return out, e
	}
	out.ScanID, e = res.LastInsertId()
	if e != nil {
		return out, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE storage_location SET scan_state='running' WHERE id=?", out.StorageID); e != nil {
		return out, e
	}
	if e = tx.Commit(); e != nil {
		return out, e
	}
	out.State = "complete"
	// 异常记录在遍历中发现时即定序与定时间；finish 事务统一写入。
	var anomalies []pendingScanAnomaly
	defer func() {
		if err != nil {
			out.State = "incomplete"
		}
		// 取消后仍记录终止状态；不使用已取消的请求上下文。
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		t, e := s.db.BeginTx(finishCtx, nil)
		if e != nil {
			err = errors.Join(err, e)
			out.State = "incomplete"
			return
		}
		defer t.Rollback()
		if e = requireRunning(finishCtx, t, out.ScanID, out.StorageID); e != nil {
			err = errors.Join(err, e)
			out.State = "incomplete"
			return
		}
		// 符号链接与非常规文件逐文件记录，不静默丢弃；不完整扫描也保留已发现的异常。
		for _, a := range anomalies {
			if _, e = t.ExecContext(finishCtx, `INSERT INTO scan_anomaly(scan_id,relative_path,reason,observed_at) VALUES(?,?,?,?)`, out.ScanID, a.rel, a.reason, a.observedAt); e != nil {
				err = errors.Join(err, e)
				out.State = "incomplete"
				return
			}
		}
		var msg any
		if err != nil {
			msg = err.Error()
		}
		// 无可靠跨扫描设备身份时，仅记录未观察，绝不宣布缺失。
		if out.State == "complete" {
			_, e = t.ExecContext(finishCtx, `UPDATE location_binding SET observation_state='unseen_unverified' WHERE ended_at IS NULL AND last_seen_scan<>? AND location_id IN (SELECT id FROM file_location WHERE storage_id=?)`, out.ScanID, out.StorageID)
			if e != nil {
				err = errors.Join(err, e)
				out.State = "incomplete"
				return
			}
		}
		_, e = t.ExecContext(finishCtx, "UPDATE scan_run SET state=?,finished_at=?,error=? WHERE id=?", out.State, time.Now().UTC().Format(time.RFC3339Nano), msg, out.ScanID)
		if e == nil {
			_, e = t.ExecContext(finishCtx, "UPDATE storage_location SET scan_state=?,last_scan_at=? WHERE id=?", out.State, time.Now().UTC().Format(time.RFC3339Nano), out.StorageID)
		}
		if e == nil {
			e = t.Commit()
		}
		if e != nil {
			err = errors.Join(err, e)
			out.State = "incomplete"
		}
	}()
	err = fs.WalkDir(root.FS(), ".", func(rel string, de fs.DirEntry, walkErr error) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if walkErr != nil {
			return walkErr
		}
		if de.IsDir() {
			if rel == "." {
				return nil
			}
			dir, e := root.Open(rel)
			if e != nil {
				return e
			}
			defer dir.Close()
			info, e := dir.Stat()
			if e != nil {
				return e
			}
			key, e := observedKey(dir, info)
			if e != nil {
				return e
			}
			// os.Root 本身不限制跨挂载点，额外拒绝明显跨设备与目录别名。
			if !info.IsDir() || os.SameFile(info, managementInfo) || deviceKey(key) != rootDevice || visited[key] {
				return errors.New("扫描遇到跨设备目录、管理目录或重复目录身份")
			}
			visited[key] = true
			return nil
		}
		if de.Type()&fs.ModeSymlink != 0 {
			out.Skipped++
			anomalies = append(anomalies, pendingScanAnomaly{rel, "symlink", time.Now().UTC().Format(time.RFC3339Nano)})
			return nil
		}
		info, e := de.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			out.Skipped++
			anomalies = append(anomalies, pendingScanAnomaly{rel, "irregular_file", time.Now().UTC().Format(time.RFC3339Nano)})
			return nil
		}
		changed, parseError, e := s.observe(ctx, root, rel, info, out.StorageID, out.ScanID, full, rootDevice)
		if e != nil {
			return fmt.Errorf("%s: %w", rel, e)
		}
		out.Observed++
		if changed {
			out.NewObservations++
		} else {
			out.Unchanged++
		}
		if parseError {
			out.ParseErrors++
		}
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		now, e := os.Stat(path)
		if e != nil || !os.SameFile(rootInfo, now) {
			err = errors.New("扫描期间根目录身份发生变化或不可访问")
		}
	}
	return out, err
}

type previous struct {
	location, file, version, size, mtime int64
	format, state, key, observation      string
	metadata, parseError                 sql.NullString
}

func (s *Store) observe(ctx context.Context, root *os.Root, rel string, info fs.FileInfo, storage, scan int64, full bool, rootDevice string) (bool, bool, error) {
	var p previous
	// 保持原始路径大小写；不以全平台 lower() 假定文件身份。
	e := s.db.QueryRowContext(ctx, `SELECT l.id,b.original_file_id,b.version_id,v.byte_length,v.mtime_ns,v.format,v.parse_state,v.metadata_json,v.parse_error,v.observed_key,b.observation_state FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL JOIN content_version v ON v.id=b.version_id WHERE l.storage_id=? AND l.path_key=? AND l.retired_at IS NULL`, storage, rel).Scan(&p.location, &p.file, &p.version, &p.size, &p.mtime, &p.format, &p.state, &p.metadata, &p.parseError, &p.key, &p.observation)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return false, false, e
	}
	exists := e == nil
	f, e := root.Open(rel)
	if e != nil {
		return false, false, e
	}
	defer f.Close()
	before, e := f.Stat()
	if e != nil {
		return false, false, e
	}
	if !before.Mode().IsRegular() || !os.SameFile(info, before) || before.Size() != info.Size() || !before.ModTime().Equal(info.ModTime()) {
		return false, false, errors.New("文件在观察期间改变，等待重试")
	}
	key, e := observedKey(f, before)
	if e != nil {
		return false, false, e
	}
	if deviceKey(key) != rootDevice {
		return false, false, errors.New("文件不在授权根的设备观察范围")
	}
	// 未观察后重新出现，即使 L0 一致也不静默沿用原身份。
	sameL0 := exists && p.observation == "observed_unverified" && p.key == key && p.size == before.Size() && p.mtime == before.ModTime().UnixNano()
	if sameL0 && !full && p.state != "parse_error" {
		current, e := root.Stat(rel)
		if e != nil {
			return false, false, e
		}
		if !os.SameFile(before, current) || before.Size() != current.Size() || !before.ModTime().Equal(current.ModTime()) {
			return false, false, errors.New("快速观察期间文件变化")
		}
		tx, e := s.db.BeginTx(ctx, nil)
		if e != nil {
			return false, false, e
		}
		defer tx.Rollback()
		if e = requireRunning(ctx, tx, scan, storage); e != nil {
			return false, false, e
		}
		res, e := tx.ExecContext(ctx, "UPDATE location_binding SET last_seen_scan=?,observation_state='observed_unverified' WHERE location_id=? AND ended_at IS NULL AND version_id=?", scan, p.location, p.version)
		if e == nil {
			e = exactlyOne(res)
		}
		if e == nil {
			e = tx.Commit()
		}
		return false, false, e
	}
	format := identifyAudioFormat(f, before.Size(), strings.TrimPrefix(strings.ToLower(filepath.Ext(rel)), "."))
	state := "registered_only"
	var metadata, parseError sql.NullString
	if supportedAudioFormat(format) {
		m, e := inspectAudio(f, before.Size(), format)
		if e != nil {
			state = "parse_error"
			parseError = sql.NullString{String: e.Error(), Valid: true}
		} else {
			state = "metadata_parsed"
			b, e := json.Marshal(m)
			if e != nil {
				return false, false, e
			}
			metadata = sql.NullString{String: string(b), Valid: true}
		}
	}
	after, e := f.Stat()
	if e != nil {
		return false, false, e
	}
	current, e := root.Stat(rel)
	if e != nil {
		return false, false, e
	}
	if !os.SameFile(before, current) || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || before.Size() != current.Size() || !before.ModTime().Equal(current.ModTime()) {
		return false, false, errors.New("文件在读取期间改变，等待重试")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return false, false, e
	}
	defer tx.Rollback()
	if e = requireRunning(ctx, tx, scan, storage); e != nil {
		return false, false, e
	}
	if exists && sameL0 && format == p.format && state == p.state && metadata == p.metadata && parseError == p.parseError {
		res, e := tx.ExecContext(ctx, "UPDATE location_binding SET last_seen_scan=?,observation_state='observed_unverified' WHERE location_id=? AND ended_at IS NULL AND version_id=?", scan, p.location, p.version)
		if e == nil {
			e = exactlyOne(res)
		}
		if e == nil {
			e = tx.Commit()
		}
		return false, state == "parse_error", e
	}
	// 基础属性变化不能证明同一登记身份；保留旧记录，新建待核查观察。
	// 不自动沿用旧归属、不按相同字节合并；未来可由证据/人工纠错关联。
	if exists {
		res, e := tx.ExecContext(ctx, "UPDATE location_binding SET ended_at=? WHERE location_id=? AND ended_at IS NULL AND version_id=?", time.Now().UTC().Format(time.RFC3339Nano), p.location, p.version)
		if e != nil {
			return false, false, e
		}
		n, e := res.RowsAffected()
		if e != nil || n != 1 {
			return false, false, errors.New("观察绑定发生竞争")
		}
	} else {
		res, e := tx.ExecContext(ctx, "INSERT INTO file_location(storage_id,relative_path,path_key) VALUES(?,?,?)", storage, rel, rel)
		if e != nil {
			return false, false, e
		}
		p.location, e = res.LastInsertId()
		if e != nil {
			return false, false, e
		}
	}
	res, e := tx.ExecContext(ctx, "INSERT INTO original_file DEFAULT VALUES")
	if e != nil {
		return false, false, e
	}
	id, e := res.LastInsertId()
	if e != nil {
		return false, false, e
	}
	res, e = tx.ExecContext(ctx, "INSERT INTO content_version(original_file_id,byte_length,mtime_ns,observed_key,format,parse_state,metadata_json,parse_error) VALUES(?,?,?,?,?,?,?,?)", id, before.Size(), before.ModTime().UnixNano(), key, format, state, metadata, parseError)
	if e != nil {
		return false, false, e
	}
	version, e := res.LastInsertId()
	if e != nil {
		return false, false, e
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO location_binding(location_id,original_file_id,version_id,last_seen_scan,observation_state) VALUES(?,?,?,?,'observed_unverified')", p.location, id, version, scan)
	if e == nil {
		e = tx.Commit()
	}
	return true, state == "parse_error", e
}

// 仅比较平台观察值的设备/卷部分，不把它作为持久设备身份证明。
func deviceKey(key string) string {
	device, _, _ := strings.Cut(key, ":")
	return device
}
