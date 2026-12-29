package archive

import "context"

// 遍历中发现的异常条目；rel 与 reason 在发现时确定，observedAt 为发现时间（UTC）。
// id 与 scan_id 由 finish 事务写入时补齐，不在此携带。
type pendingScanAnomaly struct {
	rel        string
	reason     string
	observedAt string
}

// ScanAnomaly 是扫描发现的异常文件记录：符号链接与非常规文件按文件保留路径与原因，不静默丢弃。
type ScanAnomaly struct {
	ID           int64  `json:"id"`
	ScanID       int64  `json:"scan_id"`
	RelativePath string `json:"relative_path"`
	Reason       string `json:"reason"`
	ObservedAt   string `json:"observed_at"`
}

// 按发现顺序返回单次扫描的异常记录。CLI/HTTP 暴露不属于本切片范围。
func (s *Store) ScanAnomalies(ctx context.Context, scanID int64) ([]ScanAnomaly, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,scan_id,relative_path,reason,observed_at FROM scan_anomaly WHERE scan_id=? ORDER BY id`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScanAnomaly
	for rows.Next() {
		var a ScanAnomaly
		if err = rows.Scan(&a.ID, &a.ScanID, &a.RelativePath, &a.Reason, &a.ObservedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
