package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type DirectoryGroupChange struct {
	MBID         string `json:"mbid"`
	GroupID      int64  `json:"group_id,omitempty"`
	CurrentTitle string `json:"current_title,omitempty"`
	SourceTitle  string `json:"source_title,omitempty"`
	State        string `json:"state"`
}

type DirectoryPreview struct {
	ArtistID        int64                  `json:"artist_id"`
	ArtistMBID      string                 `json:"artist_mbid"`
	FetchedAt       string                 `json:"fetched_at"`
	PriorSnapshotID int64                  `json:"prior_snapshot_id"`
	KnownCount      int                    `json:"known_count"`
	Changes         []DirectoryGroupChange `json:"changes"`
	EvidenceKey     string                 `json:"evidence_key"`
}

func directorySource(snapshot musicbrainz.SourceResult[musicbrainz.ArtistDirectory]) ([]byte, string, error) {
	if !snapshot.Value.ValidCore() {
		return nil, "", ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, snapshot.FetchedAt); err != nil {
		return nil, "", ErrInvalidReleaseData
	}
	raw, err := json.Marshal(snapshot.Value)
	if err != nil || len(raw) > 9<<20 {
		return nil, "", ErrInvalidReleaseData
	}
	hash := sha256.Sum256(raw)
	return raw, hex.EncodeToString(hash[:]), nil
}

// 只有当前明确关联且唯一的 MBID 可以更新该内部艺术家目录。
func artistDirectoryMBID(ctx context.Context, db artistManagementReader, id int64) (string, error) {
	var mbid string
	var count int
	if id <= 0 {
		return "", ErrInvalidReleaseData
	}
	err := db.QueryRowContext(ctx, `SELECT coalesce(min(external_id),''),count(*) FROM external_identity
 WHERE namespace='musicbrainz' AND object_type='artist' AND artist_id=? AND ended_at IS NULL`, id).Scan(&mbid, &count)
	if err != nil {
		return "", err
	}
	var paused bool
	if err = db.QueryRowContext(ctx, "SELECT paused FROM artist_management WHERE artist_id=?", id).Scan(&paused); err != nil {
		return "", err
	}
	if count != 1 || paused {
		return "", ErrReleaseConflict
	}
	return mbid, nil
}

func (s *Store) ArtistDirectoryMBID(ctx context.Context, id int64) (string, error) {
	return artistDirectoryMBID(ctx, s.db, id)
}

func directoryPreviewTx(ctx context.Context, tx *sql.Tx, id int64, snapshot musicbrainz.SourceResult[musicbrainz.ArtistDirectory], sourceHash string) (DirectoryPreview, error) {
	mbid, err := artistDirectoryMBID(ctx, tx, id)
	if err != nil {
		return DirectoryPreview{}, err
	}
	if snapshot.Value.ArtistID != mbid {
		return DirectoryPreview{}, ErrReleaseConflict
	}
	out := DirectoryPreview{ArtistID: id, ArtistMBID: mbid, FetchedAt: snapshot.FetchedAt, KnownCount: len(snapshot.Value.Groups), Changes: []DirectoryGroupChange{}}
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM artist_directory_snapshot WHERE artist_id=?", id).Scan(&out.PriorSnapshotID); err != nil {
		return out, err
	}
	seen := make(map[string]bool, len(snapshot.Value.Groups))
	seenGroup := make(map[int64]bool)
	for _, g := range snapshot.Value.Groups {
		change := DirectoryGroupChange{MBID: g.ID, SourceTitle: g.Title, State: "new"}
		err = tx.QueryRowContext(ctx, `SELECT g.id,g.title FROM external_identity i JOIN release_group g ON g.id=i.group_id
 WHERE i.namespace='musicbrainz' AND i.object_type='release_group' AND i.external_id=? AND i.ended_at IS NULL`, g.ID).Scan(&change.GroupID, &change.CurrentTitle)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
		if err == nil {
			if seenGroup[change.GroupID] {
				return out, ErrReleaseConflict
			}
			seenGroup[change.GroupID] = true
			change.State = "known"
			if change.CurrentTitle != g.Title {
				change.State = "keep_local_title"
			}
		}
		seen[g.ID] = true
		out.Changes = append(out.Changes, change)
	}
	rows, err := tx.QueryContext(ctx, `SELECT g.id,g.title,json_extract(a.source_json,'$.id') FROM artist_catalog_group a JOIN release_group g ON g.id=a.group_id
 WHERE a.artist_id=? ORDER BY g.id`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var change DirectoryGroupChange
		if err = rows.Scan(&change.GroupID, &change.CurrentTitle, &change.MBID); err != nil {
			return out, err
		}
		if !seen[change.MBID] {
			change.State = "suspected_missing"
			out.Changes = append(out.Changes, change)
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	sort.Slice(out.Changes, func(i, j int) bool { return out.Changes[i].MBID < out.Changes[j].MBID })
	// 冻结完整来源、当前标题、明确身份、上一快照及所有保留项。
	raw, err := json.Marshal(struct {
		Preview    DirectoryPreview
		SourceHash string
	}{out, sourceHash})
	if err != nil {
		return out, err
	}
	hash := sha256.Sum256(raw)
	out.EvidenceKey = hex.EncodeToString(hash[:])
	return out, nil
}

func (s *Store) PreviewArtistDirectory(ctx context.Context, id int64, snapshot musicbrainz.SourceResult[musicbrainz.ArtistDirectory]) (DirectoryPreview, error) {
	_, hash, err := directorySource(snapshot)
	if err != nil {
		return DirectoryPreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return DirectoryPreview{}, err
	}
	defer tx.Rollback()
	out, err := directoryPreviewTx(ctx, tx, id, snapshot, hash)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// ArtistDirectoryConfirmed returns an immutable receipt independently of the transient source cache.
func (s *Store) ArtistDirectoryConfirmed(ctx context.Context, id int64, evidenceKey string) (bool, error) {
	if id <= 0 || len(evidenceKey) != 64 {
		return false, ErrInvalidReleaseData
	}
	if _, err := hex.DecodeString(evidenceKey); err != nil {
		return false, ErrInvalidReleaseData
	}
	var found bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM artist_directory_snapshot WHERE artist_id=? AND evidence_key=?)", id, evidenceKey).Scan(&found)
	return found, err
}

func (s *Store) ConfirmArtistDirectory(ctx context.Context, id int64, snapshot musicbrainz.SourceResult[musicbrainz.ArtistDirectory], evidenceKey string) error {
	raw, hash, err := directorySource(snapshot)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 同一已提交冻结请求可重试；重放不覆盖后来成功目录。
	var priorHash, priorFetched, priorMBID string
	err = tx.QueryRowContext(ctx, "SELECT source_hash,fetched_at,source_mbid FROM artist_directory_snapshot WHERE artist_id=? AND evidence_key=?", id, evidenceKey).Scan(&priorHash, &priorFetched, &priorMBID)
	if err == nil {
		if priorHash != hash || priorFetched != snapshot.FetchedAt || priorMBID != snapshot.Value.ArtistID {
			return ErrReleaseConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	preview, err := directoryPreviewTx(ctx, tx, id, snapshot, hash)
	if err != nil {
		return err
	}
	if evidenceKey != preview.EvidenceKey {
		return ErrReleaseConflict
	}
	before, err := readScopeGroups(ctx, tx, "ac.artist_id=?", id)
	if err != nil {
		return err
	}
	previous := map[int64]bool{}
	for _, g := range before {
		previous[g.GroupID] = g.active(g.Mask, g.Dynamic, g.Paused, g.Excepted)
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `INSERT INTO artist_directory_snapshot(artist_id,source_mbid,source_json,source_hash,evidence_key,fetched_at,confirmed_at,license)
 VALUES(?,?,?,?,?,?,?,'CC0-1.0')`, id, preview.ArtistMBID, string(raw), hash, evidenceKey, snapshot.FetchedAt, stamp)
	if err != nil {
		return err
	}
	snapshotID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	known := make(map[string]DirectoryGroupChange, len(preview.Changes))
	for _, change := range preview.Changes {
		if change.State == "suspected_missing" {
			if _, err = tx.ExecContext(ctx, "UPDATE artist_catalog_group SET suspected_missing=1 WHERE artist_id=? AND group_id=?", id, change.GroupID); err != nil {
				return err
			}
		} else {
			known[change.MBID] = change
		}
	}
	for _, group := range snapshot.Value.Groups {
		groupID := known[group.ID].GroupID
		source, err := json.Marshal(group)
		if err != nil {
			return err
		}
		if groupID == 0 {
			created, err := createReleaseGroup(ctx, tx, ReleaseGroup{Title: group.Title})
			if err != nil {
				return err
			}
			groupID = created.ID
			sum := sha256.Sum256(source)
			res, err := tx.ExecContext(ctx, `INSERT INTO catalog_identity_receipt(object_type,external_id,group_id,source_json,source_hash,fetched_at,confirmed_at,license)
 VALUES('release_group',?,?,?,?,?,?,'CC0-1.0')`, group.ID, groupID, string(source), hex.EncodeToString(sum[:]), snapshot.FetchedAt, stamp)
			if err != nil {
				return err
			}
			receipt, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO external_identity(namespace,object_type,external_id,group_id,catalog_receipt_id,operation)
 VALUES('musicbrainz','release_group',?,?,?,'catalog')`, group.ID, groupID, receipt); err != nil {
				return err
			}
		}
		var officialAt *string
		if group.OfficialEvidence {
			officialAt = &snapshot.FetchedAt
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO artist_catalog_group(artist_id,group_id,observed_snapshot_id,source_json,suspected_missing,official_evidence_at)
 VALUES(?,?,?,?,0,?) ON CONFLICT(artist_id,group_id) DO UPDATE SET observed_snapshot_id=excluded.observed_snapshot_id,source_json=excluded.source_json,suspected_missing=0,official_evidence_at=coalesce(excluded.official_evidence_at,artist_catalog_group.official_evidence_at)`,
			id, groupID, snapshotID, string(source), officialAt); err != nil {
			return err
		}
	}
	after, err := readScopeGroups(ctx, tx, "ac.artist_id=?", id)
	if err != nil {
		return err
	}
	for _, g := range after {
		active := g.active(g.Mask, g.Dynamic, g.Paused, g.Excepted)
		if active != previous[g.GroupID] {
			if _, err = tx.ExecContext(ctx, "INSERT INTO collection_directory_source_event(snapshot_id,artist_id,group_id,active) VALUES(?,?,?,?)", snapshotID, id, g.GroupID, active); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

type ArtistDirectoryEntry struct {
	GroupID            int64                           `json:"group_id"`
	Title              string                          `json:"title"`
	Source             musicbrainz.CatalogReleaseGroup `json:"source"`
	SuspectedMissing   bool                            `json:"suspected_missing"`
	OfficialEvidenceAt string                          `json:"official_evidence_at,omitempty"`
	ScopeType          string                          `json:"scope_type"`
	Excluded           bool                            `json:"excluded"`
}

type ArtistDirectoryPage struct {
	State       string                 `json:"state"`
	FetchedAt   string                 `json:"fetched_at,omitempty"`
	KnownGroups int64                  `json:"known_groups"`
	Items       []ArtistDirectoryEntry `json:"items"`
	HasMore     bool                   `json:"has_more"`
}

func (s *Store) ArtistDirectory(ctx context.Context, id, after int64, limit int) (ArtistDirectoryPage, error) {
	out := ArtistDirectoryPage{State: "unknown", Items: []ArtistDirectoryEntry{}}
	if id <= 0 || !validReleasePage(after, limit) {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var existing int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM artist WHERE id=?", id).Scan(&existing); err != nil {
		return out, err
	}
	err = tx.QueryRowContext(ctx, "SELECT fetched_at FROM artist_directory_snapshot WHERE artist_id=? ORDER BY id DESC LIMIT 1", id).Scan(&out.FetchedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, tx.Commit()
	}
	if err != nil {
		return out, err
	}
	out.State = "known"
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM artist_catalog_group WHERE artist_id=?", id).Scan(&out.KnownGroups); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT g.id,g.title,a.source_json,a.suspected_missing,coalesce(a.official_evidence_at,''),EXISTS(SELECT 1 FROM artist_scope_exception e WHERE e.artist_id=a.artist_id AND e.group_id=a.group_id) FROM artist_catalog_group a JOIN release_group g ON g.id=a.group_id
 WHERE a.artist_id=? AND g.id>? ORDER BY g.id LIMIT ?`, id, after, limit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item ArtistDirectoryEntry
		var raw string
		if err = rows.Scan(&item.GroupID, &item.Title, &raw, &item.SuspectedMissing, &item.OfficialEvidenceAt, &item.Excluded); err != nil {
			return out, err
		}
		if err = json.Unmarshal([]byte(raw), &item.Source); err != nil {
			return out, err
		}
		item.ScopeType = catalogScopeType(item.Source)
		if len(out.Items) == limit {
			out.HasMore = true
			break
		}
		out.Items = append(out.Items, item)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
