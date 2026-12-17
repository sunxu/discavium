package archive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type ArchiveReleaseLink struct {
	ID          int64   `json:"id"`
	ArchiveID   int64   `json:"archive_id"`
	ReleaseID   int64   `json:"release_id"`
	Coverage    string  `json:"coverage"`
	ConfirmedAt string  `json:"confirmed_at"`
	EndedAt     *string `json:"ended_at"`
}

func associationStamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// ConfirmArchiveRelease 保存明确人工归属及声明范围，不代表收藏或音频验证。
func (s *Store) ConfirmArchiveRelease(ctx context.Context, archiveID, releaseID int64, coverage string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := confirmArchiveReleaseTx(ctx, tx, archiveID, releaseID, coverage)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// 复用原人工归属语义，使后续审核凭据可与关系同一事务提交。
func confirmArchiveReleaseTx(ctx context.Context, tx *sql.Tx, archiveID, releaseID int64, coverage string) (int64, error) {
	if archiveID <= 0 || releaseID <= 0 || (coverage != "unknown" && coverage != "partial" && coverage != "whole") {
		return 0, ErrInvalidReleaseData
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO archive_release_link(archive_id,release_id,coverage,confirmed_at) VALUES(?,?,?,?) ON CONFLICT(archive_id,release_id) WHERE ended_at IS NULL DO NOTHING", archiveID, releaseID, coverage, associationStamp())
	if err != nil {
		return 0, err
	}
	var id int64
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT id,coverage FROM archive_release_link WHERE archive_id=? AND release_id=? AND ended_at IS NULL", archiveID, releaseID).Scan(&id, &current); err != nil {
		return 0, err
	}
	if current != coverage {
		return 0, ErrReleaseConflict
	}
	return id, nil
}

func (s *Store) ArchiveReleaseLinks(ctx context.Context, releaseID, after int64, limit int) ([]ArchiveReleaseLink, error) {
	if releaseID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,archive_id,release_id,coverage,confirmed_at,ended_at FROM archive_release_link WHERE release_id=? AND id>? ORDER BY id LIMIT ?", releaseID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ArchiveReleaseLink, 0)
	for rows.Next() {
		var v ArchiveReleaseLink
		if err = rows.Scan(&v.ID, &v.ArchiveID, &v.ReleaseID, &v.Coverage, &v.ConfirmedAt, &v.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type TrackRecordingLink struct {
	ExternalRequestKey *string `json:"external_request_key,omitempty"`
	ID                 int64   `json:"id"`
	TrackID            int64   `json:"track_id"`
	RecordingID        int64   `json:"recording_id"`
	Position           int64   `json:"position"`
	ConfirmedAt        string  `json:"confirmed_at"`
	EndedAt            *string `json:"ended_at"`
}

// 录音关联与音频资产关联独立；本切片不推断录音实际范围。
func (s *Store) ConfirmTrackRecording(ctx context.Context, trackID, recordingID, position int64) (int64, error) {
	if trackID <= 0 || recordingID <= 0 || position <= 0 {
		return 0, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := confirmTrackRecordingTx(ctx, tx, trackID, recordingID, position)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func confirmTrackRecordingTx(ctx context.Context, tx *sql.Tx, trackID, recordingID, position int64) (int64, error) {
	if trackID <= 0 || recordingID <= 0 || position <= 0 {
		return 0, ErrInvalidReleaseData
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO track_recording_link(track_id,recording_id,position,confirmed_at) VALUES(?,?,?,?) ON CONFLICT(track_id,position) WHERE ended_at IS NULL DO NOTHING", trackID, recordingID, position, associationStamp())
	if err != nil {
		return 0, err
	}
	var id, current int64
	if err = tx.QueryRowContext(ctx, "SELECT id,recording_id FROM track_recording_link WHERE track_id=? AND position=? AND ended_at IS NULL", trackID, position).Scan(&id, &current); err != nil {
		return 0, err
	}
	if current != recordingID {
		return 0, ErrReleaseConflict
	}
	return id, nil
}

func (s *Store) TrackRecordingLinks(ctx context.Context, trackID, after int64, limit int) ([]TrackRecordingLink, error) {
	if trackID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,track_id,recording_id,position,confirmed_at,ended_at,external_request_key FROM track_recording_link WHERE track_id=? AND id>? ORDER BY id LIMIT ?", trackID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TrackRecordingLink, 0)
	for rows.Next() {
		var v TrackRecordingLink
		if err = rows.Scan(&v.ID, &v.TrackID, &v.RecordingID, &v.Position, &v.ConfirmedAt, &v.EndedAt, &v.ExternalRequestKey); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type TrackAssetLink struct {
	ID                   int64   `json:"id"`
	TrackID              int64   `json:"track_id"`
	AssetID              int64   `json:"asset_id"`
	ArchiveReleaseLinkID int64   `json:"archive_release_link_id"`
	ArchiveMemberID      int64   `json:"archive_member_id"`
	ContentVersionID     int64   `json:"content_version_id"`
	StartFrame           int64   `json:"start_frame"`
	EndFrame             int64   `json:"end_frame"`
	ConfirmedAt          string  `json:"confirmed_at"`
	EndedAt              *string `json:"ended_at"`
	ObservationState     string  `json:"observation_state"`
	CUEGroupAnchorID     *int64  `json:"cue_group_anchor_id,omitempty"`
}

// 固定版本及范围，仅允许已解析且采样数已知的完整分轨 FLAC。
// observed_unverified 仅为登记观察；不证明 PCM、健康状态或现场可播放。
const currentVersionObservation = `EXISTS(
 SELECT 1 FROM location_binding b JOIN file_location l ON l.id=b.location_id
 JOIN storage_location s ON s.id=l.storage_id
 WHERE b.version_id=%s AND b.ended_at IS NULL AND l.retired_at IS NULL
 AND b.observation_state='observed_unverified' AND s.scan_state='complete'
 AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running'))`

const versionConflict = `EXISTS(SELECT 1 FROM location_binding b
 WHERE b.version_id=%s AND (b.observation_state='content_conflict'
 OR EXISTS(SELECT 1 FROM file_verification v WHERE v.binding_id=b.id AND v.outcome='conflict')))`

func (s *Store) ConfirmTrackAsset(ctx context.Context, trackID, archiveLinkID, memberID, versionID int64) (int64, error) {
	if trackID <= 0 || archiveLinkID <= 0 || memberID <= 0 || versionID <= 0 {
		return 0, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := confirmTrackAssetTx(ctx, tx, trackID, archiveLinkID, memberID, versionID)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// 在同一短事务内读取固定版本并复用原关联校验及资产写入。
func confirmTrackAssetTx(ctx context.Context, tx *sql.Tx, trackID, archiveLinkID, memberID, versionID int64) (int64, error) {
	// 已确认的 CUE 区间不能被旧全轨入口静默补成另一活动关联。
	var confirmedRange bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM track_asset_link l JOIN cue_confirmation_track c ON c.track_asset_link_id=l.id JOIN audio_asset a ON a.id=l.asset_id WHERE l.ended_at IS NULL AND (l.track_id=? OR (l.archive_release_link_id=? AND a.content_version_id=?)))", trackID, archiveLinkID, versionID).Scan(&confirmedRange); err != nil {
		return 0, err
	}
	if confirmedRange {
		return 0, ErrReleaseConflict
	}
	return confirmTrackAssetRangeTx(ctx, tx, trackID, archiveLinkID, memberID, versionID, nil)
}

// 已审核 CUE 确认才提供区间；旧入口 nil 保持全轨语义。
type assetSampleRange struct{ start, end int64 }

func confirmTrackAssetRangeTx(ctx context.Context, tx *sql.Tx, trackID, archiveLinkID, memberID, versionID int64, span *assetSampleRange) (int64, error) {
	if trackID <= 0 || archiveLinkID <= 0 || memberID <= 0 || versionID <= 0 {
		return 0, ErrInvalidReleaseData
	}
	v, err := readVersionDetail(ctx, tx, versionID)
	if err != nil {
		return 0, err
	}
	if v.Format != "flac" || v.ParseState != "metadata_parsed" || v.Metadata == nil || v.Metadata.TotalSamples == 0 || v.Metadata.TotalSamples > uint64(1<<63-1) {
		return 0, ErrInvalidReleaseData
	}
	start, end := int64(0), int64(v.Metadata.TotalSamples)
	if span != nil {
		if span.start < 0 || span.end <= span.start || span.end > end {
			return 0, ErrInvalidReleaseData
		}
		start, end = span.start, span.end
	}
	// 精确绑定人工确认的档案关系、成员和版本，不接受跨发行版复用。
	var allowed bool
	query := `SELECT EXISTS(SELECT 1 FROM archive_release_link a
 JOIN archive_member m ON m.archive_id=a.archive_id
 JOIN content_version v ON v.original_file_id=m.original_file_id
 JOIN disc d ON d.release_id=a.release_id
 JOIN release_track t ON t.disc_id=d.id
 WHERE a.id=? AND m.id=? AND v.id=? AND t.id=?
 AND a.ended_at IS NULL AND m.ended_at IS NULL AND ` + versionObserved("v.id") + " AND NOT " + versionConflicted("v.id") + ")"
	if err = tx.QueryRowContext(ctx, query, archiveLinkID, memberID, versionID, trackID).Scan(&allowed); err != nil {
		return 0, err
	}
	if !allowed {
		return 0, ErrReleaseConflict
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO audio_asset(content_version_id,start_frame,end_frame) VALUES(?,?,?) ON CONFLICT(content_version_id,start_frame,end_frame) DO NOTHING", versionID, start, end)
	if err != nil {
		return 0, err
	}
	var assetID int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM audio_asset WHERE content_version_id=? AND start_frame=? AND end_frame=?", versionID, start, end).Scan(&assetID); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO track_asset_link(track_id,asset_id,archive_release_link_id,archive_member_id,confirmed_at) VALUES(?,?,?,?,?) ON CONFLICT(track_id,asset_id,archive_release_link_id,archive_member_id) WHERE ended_at IS NULL DO NOTHING", trackID, assetID, archiveLinkID, memberID, associationStamp())
	if err != nil {
		return 0, err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM track_asset_link WHERE track_id=? AND asset_id=? AND archive_release_link_id=? AND archive_member_id=? AND ended_at IS NULL", trackID, assetID, archiveLinkID, memberID).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func versionObserved(column string) string {
	return fmt.Sprintf(currentVersionObservation, column)
}

func versionConflicted(column string) string {
	return fmt.Sprintf(versionConflict, column)
}

// 只查询数据库观察状态，不现场打开文件；离线不撤销人工历史。
func (s *Store) TrackAssetLinks(ctx context.Context, trackID, after int64, limit int) ([]TrackAssetLink, error) {
	if trackID <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	query := `SELECT l.id,l.track_id,l.asset_id,l.archive_release_link_id,l.archive_member_id,
 a.content_version_id,a.start_frame,a.end_frame,l.confirmed_at,l.ended_at,
 CASE WHEN l.ended_at IS NOT NULL THEN 'ended'
 WHEN ar.ended_at IS NOT NULL THEN 'archive_link_ended'
 WHEN m.ended_at IS NOT NULL THEN 'member_ended'
 WHEN ` + versionConflicted("a.content_version_id") + ` THEN 'content_conflict'
 WHEN NOT EXISTS(SELECT 1 FROM location_binding b JOIN file_location f ON f.id=b.location_id WHERE b.version_id=a.content_version_id AND b.ended_at IS NULL AND f.retired_at IS NULL) THEN 'historical_version'
 WHEN ` + versionObserved("a.content_version_id") + ` THEN 'observed_unverified'
 ELSE 'not_currently_observed' END,
 (SELECT first.track_asset_link_id FROM cue_confirmation_track c JOIN cue_confirmation_track first
 ON first.confirmation_id=c.confirmation_id AND first.cue_track_number=c.cue_track_number AND first.physical_position=0
 WHERE c.track_asset_link_id=l.id AND EXISTS(SELECT 1 FROM cue_confirmation_track sibling WHERE sibling.confirmation_id=c.confirmation_id AND sibling.cue_track_number=c.cue_track_number AND sibling.track_asset_link_id<>c.track_asset_link_id))
 FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id
 JOIN archive_release_link ar ON ar.id=l.archive_release_link_id
 JOIN archive_member m ON m.id=l.archive_member_id
 WHERE l.track_id=? AND l.id>? ORDER BY l.id LIMIT ?`
	rows, err := s.db.QueryContext(ctx, query, trackID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TrackAssetLink, 0)
	for rows.Next() {
		var v TrackAssetLink
		if err = rows.Scan(&v.ID, &v.TrackID, &v.AssetID, &v.ArchiveReleaseLinkID, &v.ArchiveMemberID, &v.ContentVersionID, &v.StartFrame, &v.EndFrame, &v.ConfirmedAt, &v.EndedAt, &v.ObservationState, &v.CUEGroupAnchorID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) EndArchiveRelease(ctx context.Context, id int64) error {
	return s.endAssociation(ctx, id, "archive_release_link")
}

func (s *Store) EndTrackAsset(ctx context.Context, id int64) error {
	if id <= 0 {
		return ErrInvalidReleaseData
	}
	return endTrackAssetWith(ctx, s.db, id)
}

type associationExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func endTrackAssetWith(ctx context.Context, db associationExecutor, id int64) error {
	// 单条解除只对单物理关系有效；复合曲目必须经明确的整组解除入口。
	// 在同一 UPDATE 内判定分组，避免检查与写入之间出现半组关系。
	res, err := db.ExecContext(ctx, `UPDATE track_asset_link SET ended_at=coalesce(ended_at,?)
 WHERE id=? AND NOT EXISTS(
 SELECT 1 FROM cue_confirmation_track c JOIN cue_confirmation_track sibling
 ON sibling.confirmation_id=c.confirmation_id AND sibling.cue_track_number=c.cue_track_number
 AND sibling.track_asset_link_id<>c.track_asset_link_id WHERE c.track_asset_link_id=track_asset_link.id)`, associationStamp(), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 0 {
		return err
	}
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM track_asset_link WHERE id=?)", id).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrReleaseConflict
	}
	return sql.ErrNoRows
}

// EndCUECompositeTrack 只解除明确指定的组首及完整物理组，保留其他关系和历史。
func (s *Store) EndCUECompositeTrack(ctx context.Context, anchor int64) error {
	if anchor <= 0 {
		return ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := endCUECompositeTrackTx(ctx, tx, anchor); err != nil {
		return err
	}
	return tx.Commit()
}
func endCUECompositeTrackTx(ctx context.Context, tx *sql.Tx, anchor int64) error {
	var confirmation, number, track, archiveLink int64
	err := tx.QueryRowContext(ctx, `SELECT c.confirmation_id,c.cue_track_number,l.track_id,l.archive_release_link_id
 FROM cue_confirmation_track c JOIN track_asset_link l ON l.id=c.track_asset_link_id
 WHERE c.track_asset_link_id=? AND c.physical_position=0`, anchor).Scan(&confirmation, &number, &track, &archiveLink)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReleaseConflict
	}
	if err != nil {
		return err
	}
	var count, valid int
	err = tx.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(l.track_id=? AND l.archive_release_link_id=?),0)
 FROM cue_confirmation_track c JOIN track_asset_link l ON l.id=c.track_asset_link_id
 WHERE c.confirmation_id=? AND c.cue_track_number=?`, track, archiveLink, confirmation, number).Scan(&count, &valid)
	if err != nil {
		return err
	}
	if count < 2 || count != valid {
		return ErrReleaseConflict
	}
	res, err := tx.ExecContext(ctx, `UPDATE track_asset_link SET ended_at=coalesce(ended_at,?)
 WHERE id IN (SELECT track_asset_link_id FROM cue_confirmation_track WHERE confirmation_id=? AND cue_track_number=?)`, associationStamp(), confirmation, number)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(count) {
		return ErrReleaseConflict
	}
	return nil
}

func (s *Store) EndTrackRecording(ctx context.Context, id int64) error {
	return s.endAssociation(ctx, id, "track_recording_link")
}

// 仅结束指定关系；固定表名来自三个明确的业务入口。
func (s *Store) endAssociation(ctx context.Context, id int64, table string) error {
	if id <= 0 {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, "UPDATE "+table+" SET ended_at=coalesce(ended_at,?) WHERE id=?", associationStamp(), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}
