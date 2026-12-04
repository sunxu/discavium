package archive

import (
	"context"
	"encoding/json"
)

type MetadataBatchSummary struct {
	ID          int64   `json:"id"`
	Kind        string  `json:"kind"`
	Field       string  `json:"field"`
	Operation   string  `json:"operation"`
	ConfirmedAt string  `json:"confirmed_at"`
	RestoredAt  *string `json:"restored_at"`
}

// 只返回有限分页摘要，完整凭据仍按所属发行版和批次 ID 单独读取。
func (s *Store) MetadataBatches(ctx context.Context, releaseID, after int64, limit int) ([]MetadataBatchSummary, error) {
	if releaseID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,batch_kind,request_json,confirmed_at,restored_at FROM metadata_batch WHERE release_id=? AND id>? ORDER BY id LIMIT ?", releaseID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MetadataBatchSummary, 0)
	for rows.Next() {
		var v MetadataBatchSummary
		var raw string
		if err = rows.Scan(&v.ID, &v.Kind, &raw, &v.ConfirmedAt, &v.RestoredAt); err != nil {
			return nil, err
		}
		var request struct {
			Field     string `json:"field"`
			Operation string `json:"operation"`
		}
		if err = json.Unmarshal([]byte(raw), &request); err != nil {
			return nil, err
		}
		v.Field, v.Operation = request.Field, request.Operation
		out = append(out, v)
	}
	return out, rows.Err()
}
