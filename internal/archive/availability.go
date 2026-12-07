package archive

import (
	"context"
	"errors"
	"os"
	"time"
)

type Availability struct {
	LocationID       int64  `json:"location_id"`
	VersionID        int64  `json:"version_id"`
	StorageState     string `json:"storage_state"`
	ObservationState string `json:"observation_state"`
	ParseState       string `json:"parse_state"`
	CurrentCheck     string `json:"current_check"`
	CheckReason      string `json:"check_reason"`
	CheckedAt        string `json:"checked_at"`
}

type availabilityInput struct {
	source                           verifySource
	storageState, observation, parse string
	running, covered                 bool
	latestScan                       int64
}

func (s *Store) availabilityInput(ctx context.Context, id int64) (availabilityInput, error) {
	var a availabilityInput
	x := &a.source
	err := s.db.QueryRowContext(ctx, `SELECT l.storage_id,b.id,b.version_id,b.last_seen_scan,v.byte_length,v.mtime_ns,l.relative_path,v.observed_key,s.root_path,s.root_key,s.scan_state,b.observation_state,v.parse_state,
 EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running'),
 EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='complete' AND r.id>b.last_seen_scan),
 coalesce((SELECT max(r.id) FROM scan_run r WHERE r.storage_id=s.id),0)
 FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL
 JOIN content_version v ON v.id=b.version_id JOIN storage_location s ON s.id=l.storage_id
 WHERE l.id=? AND l.retired_at IS NULL`, id).Scan(&x.storage, &x.binding, &x.version, &x.scan, &x.size, &x.mtime, &x.path, &x.key, &x.root, &x.rootKey, &a.storageState, &a.observation, &a.parse, &a.running, &a.covered, &a.latestScan)
	return a, err
}

// CheckAvailability 是按需现场观察，不写入历史、不删除登记、不证明全文件健康。
// 复用移动确认的根身份、目录链和路径边界检查。
func (s *Store) CheckAvailability(ctx context.Context, id int64) (Availability, error) {
	var out Availability
	if id <= 0 {
		return out, errors.New("位置 ID 无效")
	}
	a, err := s.availabilityInput(ctx, id)
	if err != nil {
		return out, err
	}
	out = Availability{
		LocationID: id, VersionID: a.source.version, StorageState: a.storageState,
		ObservationState: a.observation, ParseState: a.parse, CurrentCheck: "needs_rescan", CheckReason: "observation_not_current",
	}
	switch {
	case a.running || a.storageState == "running":
		out.CurrentCheck, out.CheckReason = "scan_in_progress", "not_checked_running_scan"
	case a.storageState == "complete" && a.covered && a.observation == "unseen_unverified":
		// 仅此分支有完整适用扫描证据；现场确认旧路径不存在才报告缺失。
		err = s.checkMovePath(a.source, true)
		if err == nil {
			out.CurrentCheck = "missing_at_check"
		} else if errors.Is(err, os.ErrPermission) {
			out.CurrentCheck = "access_error"
		}
	default:
		err = s.checkMovePath(a.source, false)
		switch {
		case errors.Is(err, os.ErrPermission):
			out.CurrentCheck = "access_error"
		case err == nil && a.storageState == "complete" && a.observation == "observed_unverified":
			out.CurrentCheck = "openable_unverified"
		case a.storageState != "complete":
			out.CurrentCheck = "storage_not_ready"
		}
	}
	// 只报告同一次检查得到的有限原因。根不可见不等于设备离线或文件丢失。
	var failure *pathCheckError
	if errors.As(err, &failure) {
		out.CheckReason = failure.reason
	} else if err != nil {
		out.CheckReason = "check_unverified"
	} else {
		switch out.CurrentCheck {
		case "missing_at_check":
			out.CheckReason = "file_missing_confirmed"
		case "openable_unverified":
			out.CheckReason = "matching_observation"
		case "storage_not_ready":
			out.CheckReason = "storage_scan_incomplete"
		}
	}
	if err = ctx.Err(); err != nil {
		return Availability{}, err
	}
	current, err := s.availabilityInput(ctx, id)
	if err != nil {
		return Availability{}, err
	}
	if current != a {
		return Availability{}, errors.New("查询期间登记或任务状态变化，需重试")
	}
	out.CheckedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return out, nil
}
