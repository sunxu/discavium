package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

const maxCollectionReferenceTracks = 500
const maxCollectionReferenceBytes = 4 << 20

// 参考是用户明确确认适用于本发行版的登记轨集合，不是官方资料或物理原抓证明。
type CollectionReferenceTrack struct {
	DiscID         int64   `json:"disc_id"`
	DiscNumber     *int64  `json:"disc_number"`
	DiscRawNumber  *string `json:"disc_raw_number"`
	TrackID        int64   `json:"track_id"`
	TrackNumber    *int64  `json:"track_number"`
	TrackRawNumber *string `json:"track_raw_number"`
	Title          *string `json:"title"`
}

type CollectionReferencePreview struct {
	ReleaseID     int64                      `json:"release_id"`
	PriorRevision int64                      `json:"prior_revision"`
	Tracks        []CollectionReferenceTrack `json:"tracks"`
	StructureHash string                     `json:"structure_hash"`
	Token         string                     `json:"token"`
}

type CollectionReferenceRequest struct {
	RequestKey string `json:"request_key"`
	Token      string `json:"token"`
	Confirmed  bool   `json:"confirmed"`
}

type CollectionReference struct {
	ID          int64                      `json:"id"`
	RequestKey  string                     `json:"request_key"`
	ConfirmedAt string                     `json:"confirmed_at"`
	Source      string                     `json:"source"`
	Preview     CollectionReferencePreview `json:"preview"`
}

type CollectionReferenceStatus struct {
	State            string               `json:"state"`
	Reference        *CollectionReference `json:"reference"`
	CoveredTracks    *int64               `json:"covered_tracks"`
	CompleteArchives *int64               `json:"complete_archives"`
}

func referenceDigest(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if len(raw) > maxCollectionReferenceBytes {
		return "", ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// 不将 A1 等原始位置解释成数值，也不以标题或数组索引替代缺失位置。
func referencePosition(number *int64, raw *string) string {
	if number != nil && *number > 0 {
		return strconv.FormatInt(*number, 10)
	}
	if raw != nil {
		return strings.TrimSpace(*raw)
	}
	return ""
}

func readCollectionReferencePreview(ctx context.Context, tx *sql.Tx, id int64) (CollectionReferencePreview, error) {
	out := CollectionReferencePreview{ReleaseID: id}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	if _, err := readRelease(ctx, tx, id); err != nil {
		return out, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM collection_reference WHERE release_id=?", id).Scan(&out.PriorRevision); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.number,d.raw_number,t.id,t.number,t.raw_number,t.title FROM disc d
 LEFT JOIN release_track t ON t.disc_id=d.id WHERE d.release_id=? ORDER BY d.id,t.id LIMIT ?`, id, maxCollectionReferenceTracks+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	discNumbers := make(map[string]int64)
	positions := make(map[[2]string]bool)
	structure := make([]CollectionReferenceTrack, 0)
	for rows.Next() {
		var v CollectionReferenceTrack
		var trackID sql.NullInt64
		if err = rows.Scan(&v.DiscID, &v.DiscNumber, &v.DiscRawNumber, &trackID, &v.TrackNumber, &v.TrackRawNumber, &v.Title); err != nil {
			return CollectionReferencePreview{}, err
		}
		discPosition, trackPosition := referencePosition(v.DiscNumber, v.DiscRawNumber), referencePosition(v.TrackNumber, v.TrackRawNumber)
		if discPosition == "" || trackPosition == "" || !trackID.Valid || len(out.Tracks) == maxCollectionReferenceTracks {
			return CollectionReferencePreview{}, ErrInvalidReleaseData
		}
		v.TrackID = trackID.Int64
		pair := [2]string{discPosition, trackPosition}
		if other, ok := discNumbers[discPosition]; ok && other != v.DiscID || positions[pair] {
			return CollectionReferencePreview{}, ErrInvalidReleaseData
		}
		discNumbers[discPosition] = v.DiscID
		positions[pair] = true
		out.Tracks = append(out.Tracks, v)
		v.Title = nil
		structure = append(structure, v)
	}
	if err = rows.Err(); err != nil {
		return CollectionReferencePreview{}, err
	}
	if err = rows.Close(); err != nil {
		return CollectionReferencePreview{}, err
	}
	if len(out.Tracks) == 0 {
		return CollectionReferencePreview{}, ErrInvalidReleaseData
	}
	// 标题修正不使已确认的轨身份集合失效，但首次确认必须基于实际审核内容。
	out.StructureHash, err = referenceDigest(structure)
	if err != nil {
		return CollectionReferencePreview{}, err
	}
	out.Token, err = referenceDigest(out)
	return out, err
}

func (s *Store) PreviewCollectionReference(ctx context.Context, id int64) (CollectionReferencePreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CollectionReferencePreview{}, err
	}
	defer tx.Rollback()
	out, err := readCollectionReferencePreview(ctx, tx, id)
	if err != nil {
		return CollectionReferencePreview{}, err
	}
	return out, tx.Commit()
}

func scanCollectionReference(row interface{ Scan(...any) error }) (CollectionReference, error) {
	var out CollectionReference
	var releaseID int64
	var raw string
	if err := row.Scan(&out.ID, &releaseID, &out.RequestKey, &out.ConfirmedAt, &raw); err != nil {
		return out, err
	}
	if len(raw) > maxCollectionReferenceBytes {
		return CollectionReference{}, ErrInvalidReleaseData
	}
	if err := json.Unmarshal([]byte(raw), &out.Preview); err != nil {
		return CollectionReference{}, err
	}
	if out.Preview.ReleaseID != releaseID {
		return CollectionReference{}, ErrReleaseConflict
	}
	out.Source = "manual_release_review"
	return out, nil
}

const collectionReferenceColumns = "id,release_id,request_key,confirmed_at,preview_json"

func (s *Store) ConfirmCollectionReference(ctx context.Context, id int64, input CollectionReferenceRequest) (CollectionReference, error) {
	var out CollectionReference
	if id <= 0 || !input.Confirmed || !validBatchKey(input.RequestKey) || len(input.Token) != 64 {
		return out, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(input.Token); err != nil {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = scanCollectionReference(tx.QueryRowContext(ctx, "SELECT "+collectionReferenceColumns+" FROM collection_reference WHERE request_key=?", input.RequestKey))
	if err == nil {
		if out.Preview.ReleaseID != id || out.Preview.Token != input.Token {
			return CollectionReference{}, ErrReleaseConflict
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CollectionReference{}, err
	}
	p, err := readCollectionReferencePreview(ctx, tx, id)
	if err != nil {
		return CollectionReference{}, err
	}
	if p.Token != input.Token {
		return CollectionReference{}, ErrReleaseConflict
	}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > maxCollectionReferenceBytes {
		return CollectionReference{}, ErrInvalidReleaseData
	}
	out = CollectionReference{RequestKey: input.RequestKey, ConfirmedAt: associationStamp(), Source: "manual_release_review", Preview: p}
	res, err := tx.ExecContext(ctx, "INSERT INTO collection_reference(release_id,request_key,preview_json,confirmed_at) VALUES(?,?,?,?)", id, input.RequestKey, string(raw), out.ConfirmedAt)
	if err != nil {
		return CollectionReference{}, err
	}
	out.ID, err = res.LastInsertId()
	if err != nil {
		return CollectionReference{}, err
	}
	return out, tx.Commit()
}

// 只在参考的固定轨身份与位置仍适用时计算覆盖。跨档案并集与单档案覆盖分别查询。
func (s *Store) CollectionReferenceStatus(ctx context.Context, id int64) (CollectionReferenceStatus, error) {
	out := CollectionReferenceStatus{State: "unknown"}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readCollectionReferenceStatus(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readCollectionReferenceStatus(ctx context.Context, tx *sql.Tx, id int64) (CollectionReferenceStatus, error) {
	out := CollectionReferenceStatus{State: "unknown"}
	if _, err := readRelease(ctx, tx, id); err != nil {
		return out, err
	}
	ref, err := scanCollectionReference(tx.QueryRowContext(ctx, "SELECT "+collectionReferenceColumns+" FROM collection_reference WHERE release_id=? ORDER BY id DESC LIMIT 1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Reference = &ref
	out.State = "stale"
	p, err := readCollectionReferencePreview(ctx, tx, id)
	if errors.Is(err, ErrInvalidReleaseData) {
		return out, nil
	}
	if err != nil {
		return CollectionReferenceStatus{}, err
	}
	if p.StructureHash != ref.Preview.StructureHash {
		return out, nil
	}
	var covered, complete int64
	query := `WITH valid_links AS (` + collectionValidLinks() + `), covered_links AS (` + collectionCoveredLinks + `)
 SELECT (SELECT count(DISTINCT track_id) FROM covered_links),
 (SELECT count(*) FROM (SELECT archive_release_link_id FROM covered_links GROUP BY archive_release_link_id HAVING count(DISTINCT track_id)=?))`
	if err = tx.QueryRowContext(ctx, query, id, len(ref.Preview.Tracks)).Scan(&covered, &complete); err != nil {
		return CollectionReferenceStatus{}, err
	}
	out.State, out.CoveredTracks, out.CompleteArchives = "confirmed", &covered, &complete
	return out, nil
}

func (s *Store) CollectionReferenceHistory(ctx context.Context, id, after int64, limit int) ([]CollectionReference, error) {
	if id <= 0 || !validReleasePage(after, limit) {
		return nil, ErrInvalidReleaseData
	}
	// 清单较大，独立分页限制；不加载不必要的历史。
	if limit > 20 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+collectionReferenceColumns+" FROM collection_reference WHERE release_id=? AND id>? ORDER BY id LIMIT ?", id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CollectionReference, 0)
	for rows.Next() {
		v, err := scanCollectionReference(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
