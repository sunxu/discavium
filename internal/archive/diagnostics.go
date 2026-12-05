package archive

import (
	"context"
	"database/sql"
)

// 只提供计数和受控状态，不返回原件路径、标签、错误正文或凭据。
type DatabaseDiagnostics struct {
	SchemaVersion     int    `json:"schema_version"`
	JournalMode       string `json:"journal_mode"`
	Storages          int64  `json:"storages"`
	ReadyStorages     int64  `json:"ready_storages"`
	RunningScans      int64  `json:"running_scans"`
	InterruptedScans  int64  `json:"interrupted_scans"`
	MountReservation  bool   `json:"mount_reservation"`
	SnapshotPreparing bool   `json:"snapshot_preparing"`
}

func (s *Store) DatabaseDiagnostics(ctx context.Context) (DatabaseDiagnostics, error) {
	out := DatabaseDiagnostics{SnapshotPreparing: len(s.prepareSlot) != 0}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	for _, q := range []struct {
		query string
		dest  []any
	}{
		{"SELECT coalesce(max(version),0) FROM schema_migrations", []any{&out.SchemaVersion}},
		{"PRAGMA journal_mode", []any{&out.JournalMode}},
		{"SELECT count(*),count(CASE WHEN scan_state='complete' THEN 1 END) FROM storage_location", []any{&out.Storages, &out.ReadyStorages}},
		{"SELECT count(CASE WHEN state='running' THEN 1 END),count(CASE WHEN state IN ('incomplete','abandoned') THEN 1 END) FROM scan_run", []any{&out.RunningScans, &out.InterruptedScans}},
		{"SELECT EXISTS(SELECT 1 FROM virtual_mount_reservation)", []any{&out.MountReservation}},
	} {
		if err = tx.QueryRowContext(ctx, q.query).Scan(q.dest...); err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}
