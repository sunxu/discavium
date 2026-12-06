package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
)

const maxProjectionRecordBytes = 2*maxFrozenProjectionBytes + 4096

type projectionGeneration struct {
	global, release int64
}

// 发行版不存在不是有效的空投影；调用方必须在准备前读取代际。
func readProjectionGeneration(ctx context.Context, db metadataReader, releaseID int64) (projectionGeneration, error) {
	var g projectionGeneration
	err := db.QueryRowContext(ctx, `SELECT e.generation,coalesce(g.generation,0)
 FROM release r CROSS JOIN virtual_projection_epoch e
 LEFT JOIN virtual_projection_release g ON g.release_id=r.id
 WHERE r.id=? AND e.singleton=1`, releaseID).Scan(&g.global, &g.release)
	return g, err
}

// 状态与最终不可用原因分开：现场检查失败时，State.Reason 可能为空。
// 临时不可用记录只能用于完整性对照，P0-C 必须重新准备，不得永久命中。
type projectionRecord struct {
	state  virtualSnapshotState
	issue  string
	normal *frozenVirtualTrack
	hidden *frozenVirtualTrack
}

type projectionRecordWire struct {
	State  virtualSnapshotState
	Issue  string
	Normal json.RawMessage
	Hidden json.RawMessage
}

func validProjectionIssue(reason string) bool {
	switch reason {
	case "missing_asset_link", "source_location_unavailable", "unsupported_source_range", "source_site_unavailable",
		"source_unavailable", "source_ambiguous", "source_conflict", "unsupported_flac_layout":
		return true
	default:
		return false
	}
}

func validateProjectionRecord(r projectionRecord) error {
	if r.state.TrackID <= 0 {
		return ErrReleaseConflict
	}
	if r.issue != "" {
		if !validProjectionIssue(r.issue) || r.normal != nil || r.hidden != nil ||
			(r.state.Reason != "" && r.state.Reason != r.issue) {
			return ErrReleaseConflict
		}
		return nil
	}
	if r.state.Reason != "" || r.normal == nil || r.normal.file.TrackID != r.state.TrackID ||
		r.normal.file.HTOAConfirmationID != 0 || r.normal.file.Path != r.state.Path ||
		r.normal.file.Dependency != r.state.Dependency || (r.hidden == nil) != (r.state.HTOADependency == "") {
		return ErrReleaseConflict
	}
	if r.hidden != nil && (r.hidden.file.TrackID != r.state.TrackID || r.hidden.file.HTOAConfirmationID <= 0 ||
		r.hidden.file.Dependency != r.state.HTOADependency || r.hidden.file.Path == r.normal.file.Path) {
		return ErrReleaseConflict
	}
	return nil
}

func encodeProjectionRecord(r projectionRecord, naming string) ([]byte, [32]byte, error) {
	if err := validateProjectionRecord(r); err != nil {
		return nil, [32]byte{}, err
	}
	w := projectionRecordWire{State: r.state, Issue: r.issue}
	if r.normal != nil {
		b, _, err := encodeFrozenProjection(*r.normal, naming)
		if err != nil {
			return nil, [32]byte{}, err
		}
		w.Normal = b
	}
	if r.hidden != nil {
		b, _, err := encodeFrozenProjection(*r.hidden, naming)
		if err != nil {
			return nil, [32]byte{}, err
		}
		w.Hidden = b
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return nil, [32]byte{}, err
	}
	if len(raw) > maxProjectionRecordBytes {
		return nil, [32]byte{}, ErrVirtualResourceLimit
	}
	return raw, sha256.Sum256(raw), nil
}

func decodeProjectionRecord(raw []byte, digest [32]byte, naming string) (projectionRecord, error) {
	var out projectionRecord
	if len(raw) == 0 || len(raw) > maxProjectionRecordBytes || sha256.Sum256(raw) != digest {
		return out, ErrReleaseConflict
	}
	var w projectionRecordWire
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&w); err != nil {
		return out, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return out, ErrReleaseConflict
	}
	out.state, out.issue = w.State, w.Issue
	for _, item := range []struct {
		raw  json.RawMessage
		dest **frozenVirtualTrack
	}{{w.Normal, &out.normal}, {w.Hidden, &out.hidden}} {
		if len(item.raw) == 0 || bytes.Equal(item.raw, []byte("null")) {
			continue
		}
		f, err := decodeFrozenProjection(item.raw, sha256.Sum256(item.raw), naming)
		if err != nil {
			return projectionRecord{}, err
		}
		*item.dest = &f
	}
	if err := validateProjectionRecord(out); err != nil {
		return projectionRecord{}, err
	}
	return out, nil
}

// 复用已有完整快照作为投影来源，首个切片仅接收明确的单发行版。
// 不接受不完整的曲目集合、重复文件或遗漏的不可用状态。
func snapshotProjectionRecords(v *VirtualSnapshot) ([]projectionRecord, error) {
	if len(v.releaseIDs) != 1 {
		return nil, ErrInvalidReleaseData
	}
	records := make([]projectionRecord, len(v.states))
	byTrack := make(map[int64]*projectionRecord, len(records))
	for i, state := range v.states {
		if byTrack[state.TrackID] != nil {
			return nil, ErrReleaseConflict
		}
		records[i].state = state
		byTrack[state.TrackID] = &records[i]
	}
	for _, issue := range v.issues {
		r := byTrack[issue.TrackID]
		if r == nil || r.issue != "" {
			return nil, ErrReleaseConflict
		}
		r.issue = issue.Reason
	}
	for _, entry := range v.entries {
		r := byTrack[entry.file.TrackID]
		if r == nil {
			return nil, ErrReleaseConflict
		}
		f := entry
		if f.file.HTOAConfirmationID != 0 {
			if r.hidden != nil {
				return nil, ErrReleaseConflict
			}
			r.hidden = &f
		} else {
			if r.normal != nil {
				return nil, ErrReleaseConflict
			}
			r.normal = &f
		}
	}
	for _, r := range records {
		if err := validateProjectionRecord(r); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// 原子替换整份发行版投影。事务内核对准备前代际及当前曲目集合；
// SQLite 竞争写入失败时整次回滚，绝不把旧计算绑定到新代际。
func (s *Store) replaceReleaseProjection(ctx context.Context, releaseID int64, expected projectionGeneration, records []projectionRecord) error {
	if len(records) > MaxVirtualSnapshotTracks {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := readProjectionGeneration(ctx, tx, releaseID)
	if err != nil {
		return err
	}
	if current != expected {
		return ErrReleaseConflict
	}
	ids, err := readVirtualSnapshotIDs(ctx, tx, []int64{releaseID}, MaxVirtualSnapshotTracks)
	if err != nil {
		return err
	}
	if len(ids) != len(records) {
		return ErrReleaseConflict
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM virtual_projection_manifest WHERE release_id=?", releaseID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO virtual_projection_manifest
 (release_id,global_generation,release_generation,format_version,output_version,naming,track_count) VALUES(?,?,?,?,?,?,?)`,
		releaseID, expected.global, expected.release, frozenProjectionVersion, VirtualOutputVersion, s.virtualConfig.Naming, len(records))
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO virtual_projection_record(release_id,track_id,payload,digest) VALUES(?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	files := 0
	for i, r := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.state.TrackID != ids[i] {
			return ErrReleaseConflict
		}
		if r.normal != nil {
			files++
		}
		if r.hidden != nil {
			files++
		}
		if files > MaxVirtualSnapshotTracks {
			return ErrInvalidReleaseData
		}
		raw, digest, err := encodeProjectionRecord(r, s.virtualConfig.Naming)
		if err != nil {
			return err
		}
		if _, err = stmt.ExecContext(ctx, releaseID, ids[i], raw, digest[:]); err != nil {
			return err
		}
	}
	if err := stmt.Close(); err != nil {
		return err
	}
	return tx.Commit()
}

// 仅加载当前代际的完整投影；缺失或过期为 miss，损坏为错误。
// 这里不证明外部文件未变，尚未接入挂载。P0-C 另行保留现场核查。
func (s *Store) loadReleaseProjection(ctx context.Context, releaseID int64) ([]projectionRecord, bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	g, err := readProjectionGeneration(ctx, tx, releaseID)
	if err != nil {
		return nil, false, err
	}
	var count int
	err = tx.QueryRowContext(ctx, `SELECT track_count FROM virtual_projection_manifest
 WHERE release_id=? AND global_generation=? AND release_generation=?
 AND format_version=? AND output_version=? AND naming=?`, releaseID, g.global, g.release,
		frozenProjectionVersion, VirtualOutputVersion, s.virtualConfig.Naming).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	ids, err := readVirtualSnapshotIDs(ctx, tx, []int64{releaseID}, MaxVirtualSnapshotTracks)
	if err != nil {
		return nil, false, err
	}
	if len(ids) != count {
		return nil, false, ErrReleaseConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT track_id,
 CASE WHEN length(payload) BETWEEN 1 AND ? THEN payload END,digest
 FROM virtual_projection_record WHERE release_id=? ORDER BY track_id`, maxProjectionRecordBytes, releaseID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	records := make([]projectionRecord, 0, count)
	files := 0
	for rows.Next() {
		var id int64
		var raw, hash []byte
		if err := rows.Scan(&id, &raw, &hash); err != nil {
			return nil, false, err
		}
		if len(records) >= len(ids) || id != ids[len(records)] || len(hash) != 32 {
			return nil, false, ErrReleaseConflict
		}
		var digest [32]byte
		copy(digest[:], hash)
		r, err := decodeProjectionRecord(raw, digest, s.virtualConfig.Naming)
		if err != nil {
			return nil, false, err
		}
		if r.state.TrackID != id {
			return nil, false, ErrReleaseConflict
		}
		if r.normal != nil {
			files++
		}
		if r.hidden != nil {
			files++
		}
		if files > MaxVirtualSnapshotTracks {
			return nil, false, ErrReleaseConflict
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if err := rows.Close(); err != nil {
		return nil, false, err
	}
	if len(records) != len(ids) {
		return nil, false, ErrReleaseConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return records, true, nil
}
