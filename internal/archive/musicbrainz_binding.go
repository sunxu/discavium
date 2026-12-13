package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type MusicBrainzBindingPreview struct {
	Release    Release                     `json:"release"`
	Credits    []ArtistCredit              `json:"credits"`
	Discs      []localDiscEvidence         `json:"discs"`
	Source     musicbrainz.Release         `json:"source"`
	FetchedAt  string                      `json:"fetched_at"`
	Token      string                      `json:"token"`
	BindingID  int64                       `json:"binding_id,omitempty"`
	Candidates []MusicBrainzTrackCandidate `json:"candidates,omitempty"`
}

type ReviewedMusicBrainzBinding struct {
	RequestKey  string `json:"request_key"`
	ReleaseMBID string `json:"release_mbid"`
	Token       string `json:"token"`
}

type MusicBrainzBindingReceipt struct {
	ID          int64                     `json:"id"`
	RequestKey  string                    `json:"request_key"`
	Namespace   string                    `json:"namespace"`
	License     string                    `json:"license"`
	ConfirmedAt string                    `json:"confirmed_at"`
	Preview     MusicBrainzBindingPreview `json:"preview"`
}

type MusicBrainzBindingRecord struct {
	Receipt MusicBrainzBindingReceipt `json:"receipt"`
	EndedAt *string                   `json:"ended_at"`
}

// 仅本版精确身份绑定，不限制长期业务模型的相关或部分映射。
// 已导入身份与活动手工绑定互斥，不借此合并或重写任何实体。
func checkMusicBrainzBindingAvailable(ctx context.Context, tx *sql.Tx, releaseID int64, mbid string) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM external_identity WHERE namespace='musicbrainz' AND object_type='release' AND ended_at IS NULL AND (release_id=? OR external_id=?))", releaseID, mbid).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrReleaseConflict
	}
	return nil
}

func readMusicBrainzBindingPreview(ctx context.Context, tx *sql.Tx, releaseID int64, source musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzBindingPreview, error) {
	var out MusicBrainzBindingPreview
	if releaseID <= 0 || !source.Value.ValidCore() || source.Value.StructureState() != "returned_positions_complete" {
		return out, ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, source.FetchedAt); err != nil {
		return out, ErrInvalidReleaseData
	}
	if err := checkMusicBrainzBindingAvailable(ctx, tx, releaseID, source.Value.ID); err != nil {
		return out, err
	}
	return readMusicBrainzBindingEvidence(ctx, tx, releaseID, source, 0)
}

// 活动绑定复核复用同一结构证据，不改写历史绑定凭据。
func readMusicBrainzBindingEvidence(ctx context.Context, tx *sql.Tx, releaseID int64, source musicbrainz.SourceResult[musicbrainz.Release], activeID int64) (MusicBrainzBindingPreview, error) {
	var out MusicBrainzBindingPreview
	r, err := readRelease(ctx, tx, releaseID)
	if err != nil {
		return out, err
	}
	credits, err := readCredits(ctx, tx, releaseID, "release", "release_artist_credit", "release_id")
	if err != nil {
		return out, err
	}
	discs, err := readDiscs(ctx, tx, releaseID, 0, 51)
	if err != nil {
		return out, err
	}
	if len(discs) > 50 {
		return out, ErrInvalidReleaseData
	}
	out = MusicBrainzBindingPreview{Release: r, Credits: credits, Discs: []localDiscEvidence{}, Source: source.Value, FetchedAt: source.FetchedAt, BindingID: activeID}
	total := 0
	for _, disc := range discs {
		tracks, err := readReleaseTracks(ctx, tx, disc.ID, 0, 101)
		if err != nil {
			return MusicBrainzBindingPreview{}, err
		}
		total += len(tracks)
		if total > 100 {
			return MusicBrainzBindingPreview{}, ErrInvalidReleaseData
		}
		out.Discs = append(out.Discs, localDiscEvidence{Disc: disc, Tracks: tracks})
	}
	// 绑定令牌同时保护已有关系的解除/重建与人工字段往返修改。
	if activeID != 0 {
		out.Candidates, err = readMusicBrainzTrackCandidates(ctx, tx, out)
		if err != nil {
			return MusicBrainzBindingPreview{}, err
		}
	}
	var revision, bindingRevision, trackRevision, mappingRevision int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM metadata_change WHERE release_id=?", releaseID).Scan(&revision); err != nil {
		return MusicBrainzBindingPreview{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM external_confirmation WHERE namespace='musicbrainz' AND operation='bind' AND (release_id=? OR external_release_id=?)", releaseID, source.Value.ID).Scan(&bindingRevision); err != nil {
		return MusicBrainzBindingPreview{}, err
	}
	if activeID != 0 {
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(m.id),0) FROM metadata_change m WHERE m.track_id IN (SELECT t.id FROM release_track t JOIN disc d ON d.id=t.disc_id WHERE d.release_id=?) OR m.disc_id IN (SELECT id FROM disc WHERE release_id=?)", releaseID, releaseID).Scan(&trackRevision); err != nil {
			return MusicBrainzBindingPreview{}, err
		}
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM external_confirmation WHERE operation='map' AND parent_binding_id=?", activeID).Scan(&mappingRevision); err != nil {
			return MusicBrainzBindingPreview{}, err
		}
	}
	raw, err := json.Marshal(struct {
		Preview         MusicBrainzBindingPreview
		Revision        int64
		BindingRevision int64
		TrackRevision   int64
		MappingRevision int64
	}{out, revision, bindingRevision, trackRevision, mappingRevision})
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzBindingPreview{}, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	out.Token = hex.EncodeToString(sum[:])
	return out, nil
}

func (s *Store) PreviewMusicBrainzBinding(ctx context.Context, releaseID int64, source musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzBindingPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return MusicBrainzBindingPreview{}, err
	}
	defer tx.Rollback()
	out, err := readMusicBrainzBindingPreview(ctx, tx, releaseID, source)
	if err != nil {
		return MusicBrainzBindingPreview{}, err
	}
	return out, tx.Commit()
}

// 当前活动发行绑定的只读复核。必须使用新鲜可信缓存，不能以旧绑定
// 收据代替当前本地结构或当前返回的外部 Track MBID。
func (s *Store) PreviewMusicBrainzBoundTracks(ctx context.Context, releaseID, bindingID int64, source musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzBindingPreview, error) {
	var out MusicBrainzBindingPreview
	if releaseID <= 0 || bindingID <= 0 || !source.Value.ValidCore() || source.Value.StructureState() != "returned_positions_complete" {
		return out, ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, source.FetchedAt); err != nil {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readMusicBrainzBoundTrackPreview(ctx, tx, releaseID, bindingID, source)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readMusicBrainzBoundTrackPreview(ctx context.Context, tx *sql.Tx, releaseID, bindingID int64, source musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzBindingPreview, error) {
	var out MusicBrainzBindingPreview
	if releaseID <= 0 || bindingID <= 0 || !source.Value.ValidCore() || source.Value.StructureState() != "returned_positions_complete" {
		return out, ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, source.FetchedAt); err != nil {
		return out, ErrInvalidReleaseData
	}
	var active bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM external_confirmation c JOIN external_identity i ON i.request_key=c.request_key WHERE c.id=? AND c.namespace='musicbrainz' AND c.operation='bind' AND c.release_id=? AND c.external_release_id=? AND i.object_type='release' AND i.release_id=c.release_id AND i.external_id=c.external_release_id AND i.ended_at IS NULL)", bindingID, releaseID, source.Value.ID).Scan(&active)
	if err != nil {
		return out, err
	}
	if !active {
		return out, ErrReleaseConflict
	}
	return readMusicBrainzBindingEvidence(ctx, tx, releaseID, source, bindingID)
}

func (s *Store) ConfirmMusicBrainzBinding(ctx context.Context, releaseID int64, input ReviewedMusicBrainzBinding, source *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzBindingReceipt, error) {
	var out MusicBrainzBindingReceipt
	if releaseID <= 0 || !validBatchKey(input.RequestKey) || len(input.ReleaseMBID) != 36 || len(input.Token) != 64 {
		return out, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return out, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var savedID int64
	var savedHash, savedReceipt string
	savedID, savedHash, savedReceipt, err = readExternalConfirmation(ctx, tx, "musicbrainz", "bind", input.RequestKey)
	if err == nil {
		if savedID != releaseID || savedHash != hash {
			return out, ErrReleaseConflict
		}
		if err := json.Unmarshal([]byte(savedReceipt), &out); err != nil {
			return MusicBrainzBindingReceipt{}, err
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if source == nil || source.Value.ID != input.ReleaseMBID {
		return out, ErrReleaseConflict
	}
	p, err := readMusicBrainzBindingPreview(ctx, tx, releaseID, *source)
	if err != nil {
		return out, err
	}
	if p.Token != input.Token {
		return out, ErrReleaseConflict
	}
	out = MusicBrainzBindingReceipt{RequestKey: input.RequestKey, Namespace: "musicbrainz", License: "CC0-1.0", ConfirmedAt: associationStamp(), Preview: p}
	out.ID, err = insertExternalConfirmation(ctx, tx, "musicbrainz", "bind", input.RequestKey, hash, input.ReleaseMBID, releaseID, "{}", out.ConfirmedAt)
	if err != nil {
		return MusicBrainzBindingReceipt{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,release_id,request_key,operation) VALUES('musicbrainz','release',?,?,?,'bind')", input.ReleaseMBID, releaseID, input.RequestKey); err != nil {
		return MusicBrainzBindingReceipt{}, err
	}
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzBindingReceipt{}, ErrInvalidReleaseData
	}
	res, err := tx.ExecContext(ctx, "UPDATE external_confirmation SET receipt_json=? WHERE id=?", string(raw), out.ID)
	if err != nil {
		return MusicBrainzBindingReceipt{}, err
	}
	if err := releaseUpdateResult(res); err != nil {
		return MusicBrainzBindingReceipt{}, err
	}
	return out, tx.Commit()
}

// 解除只终止身份绑定，不删除已采用资料，不复活任何旧关系。
func (s *Store) EndMusicBrainzBinding(ctx context.Context, releaseID, bindingID int64) error {
	if releaseID <= 0 || bindingID <= 0 {
		return ErrInvalidReleaseData
	}
	res, err := s.db.ExecContext(ctx, "UPDATE external_identity SET ended_at=? WHERE namespace='musicbrainz' AND operation='bind' AND release_id=? AND request_key=(SELECT request_key FROM external_confirmation WHERE id=?) AND ended_at IS NULL", associationStamp(), releaseID, bindingID)
	if err != nil {
		return err
	}
	return releaseUpdateResult(res)
}

// 只读当前关系，不查询外部来源。
func (s *Store) MusicBrainzActiveBinding(ctx context.Context, releaseID int64) (MusicBrainzBindingReceipt, error) {
	var out MusicBrainzBindingReceipt
	if releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT c.receipt_json FROM external_confirmation c JOIN external_identity i ON i.request_key=c.request_key WHERE c.namespace='musicbrainz' AND c.operation='bind' AND c.release_id=? AND i.ended_at IS NULL", releaseID).Scan(&raw); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}

// MusicBrainzReleaseIdentitySummary 只投影发行身份账本，不据导入回执推断活动身份。
// 历史解除与当前身份分别表达；同一读事务中核对确认凭据，不加载大体积外部快照。
type MusicBrainzReleaseIdentitySummary struct {
	State        string `json:"state"`
	MBID         string `json:"mbid,omitempty"`
	HistoryCount int    `json:"history_count"`
}

func (s *Store) MusicBrainzReleaseIdentity(ctx context.Context, releaseID int64) (MusicBrainzReleaseIdentitySummary, error) {
	out := MusicBrainzReleaseIdentitySummary{State: "unregistered"}
	if releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM release WHERE id=?)", releaseID).Scan(&exists); err != nil {
		return out, err
	}
	if !exists {
		return out, sql.ErrNoRows
	}
	var activeCount, mismatch int
	var operation, mbid string
	err = tx.QueryRowContext(ctx, `SELECT
		count(CASE WHEN i.ended_at IS NULL THEN 1 END),
		count(CASE WHEN i.ended_at IS NOT NULL THEN 1 END),
		count(CASE WHEN c.id IS NULL THEN 1 END),
		coalesce(max(CASE WHEN i.ended_at IS NULL THEN i.operation END),''),
		coalesce(max(CASE WHEN i.ended_at IS NULL THEN i.external_id END),'')
		FROM external_identity i LEFT JOIN external_confirmation c ON c.request_key=i.request_key
		AND c.namespace=i.namespace AND c.operation=i.operation AND c.release_id=i.release_id AND c.external_release_id=i.external_id
		WHERE i.namespace='musicbrainz' AND i.object_type='release' AND i.release_id=?`, releaseID).Scan(&activeCount, &out.HistoryCount, &mismatch, &operation, &mbid)
	if err != nil {
		return out, err
	}
	// 反向核对确认凭据缺少身份的异常；不能误报未登记。
	var missing int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM external_confirmation c
		WHERE c.namespace='musicbrainz' AND c.operation IN ('import','bind') AND c.release_id=?
		AND NOT EXISTS(SELECT 1 FROM external_identity i WHERE i.request_key=c.request_key AND i.namespace=c.namespace AND i.object_type='release' AND i.release_id=c.release_id AND i.external_id=c.external_release_id AND i.operation=c.operation)`, releaseID).Scan(&missing)
	if err != nil {
		return out, err
	}
	switch {
	case mismatch > 0 || missing > 0 || activeCount > 1:
		out.State = "conflict"
	case activeCount == 1 && operation == "import":
		out.State = "imported"
		out.MBID = mbid
	case activeCount == 1 && operation == "bind":
		out.State = "bound"
		out.MBID = mbid
	case activeCount != 0:
		out.State = "conflict"
	case out.HistoryCount > 0:
		out.State = "ended"
	}
	return out, tx.Commit()
}

// 历史按明确 ID 读取，不在普通发行查询中展开大体积来源。
type MusicBrainzBindingHistoryItem struct {
	ID          int64   `json:"id"`
	MBID        string  `json:"mbid"`
	ConfirmedAt string  `json:"confirmed_at"`
	EndedAt     *string `json:"ended_at"`
}

func (s *Store) MusicBrainzBindingHistory(ctx context.Context, releaseID, after int64, limit int) ([]MusicBrainzBindingHistoryItem, error) {
	if releaseID <= 0 || after < 0 || limit <= 0 || limit > 100 {
		return nil, ErrInvalidReleaseData
	}
	rows, err := s.db.QueryContext(ctx, "SELECT c.id,c.external_release_id,c.confirmed_at,i.ended_at FROM external_confirmation c JOIN external_identity i ON i.request_key=c.request_key WHERE c.namespace='musicbrainz' AND c.operation='bind' AND c.release_id=? AND c.id>? ORDER BY c.id LIMIT ?", releaseID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MusicBrainzBindingHistoryItem{}
	for rows.Next() {
		var v MusicBrainzBindingHistoryItem
		if err := rows.Scan(&v.ID, &v.MBID, &v.ConfirmedAt, &v.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) MusicBrainzBindingEvidence(ctx context.Context, releaseID, id int64) (MusicBrainzBindingRecord, error) {
	var out MusicBrainzBindingRecord
	if releaseID <= 0 || id <= 0 {
		return out, ErrInvalidReleaseData
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT c.receipt_json,i.ended_at FROM external_confirmation c JOIN external_identity i ON i.request_key=c.request_key WHERE c.namespace='musicbrainz' AND c.operation='bind' AND c.release_id=? AND c.id=?", releaseID, id).Scan(&raw, &out.EndedAt); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out.Receipt)
	return out, err
}
