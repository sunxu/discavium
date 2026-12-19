package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

type ReviewedTagTrack struct {
	Track   ReleaseTrack   `json:"track"`
	Source  TagSource      `json:"source"`
	Credits []ArtistCredit `json:"credits"`
}

type ReviewedTagDisc struct {
	Disc   Disc               `json:"disc"`
	Tracks []ReviewedTagTrack `json:"tracks"`
}

type ReviewedTagRelease struct {
	RequestKey string            `json:"request_key"`
	Release    Release           `json:"release"`
	Credits    []ArtistCredit    `json:"credits"`
	Discs      []ReviewedTagDisc `json:"discs"`
}

type TagImportSource struct {
	TrackID int64 `json:"track_id"`
	TagSource
}

type TagImportReceipt struct {
	RequestKey  string            `json:"request_key"`
	ArchiveID   int64             `json:"archive_id"`
	ReleaseID   int64             `json:"release_id"`
	ConfirmedAt string            `json:"confirmed_at"`
	Sources     []TagImportSource `json:"sources"`
}

// ConfirmTagRelease 只接受用户已审核的字段及明确源版本。
// 不按标签推断身份，不建立 Archive/Release 或 Track/Asset 关联。
// 同一请求键及内容可安全重试；不同内容必须使用新请求键。
func (s *Store) ConfirmTagRelease(ctx context.Context, archiveID int64, input ReviewedTagRelease) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := confirmTagReleaseTx(ctx, tx, archiveID, input)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func confirmTagReleaseTx(ctx context.Context, tx *sql.Tx, archiveID int64, input ReviewedTagRelease) (int64, error) {
	return confirmTagReleaseTxBounded(ctx, tx, archiveID, input, 50)
}

func confirmTagReleaseTxBounded(ctx context.Context, tx *sql.Tx, archiveID int64, input ReviewedTagRelease, maxTracks int) (int64, error) {
	if archiveID <= 0 || len(input.RequestKey) < 16 || len(input.RequestKey) > 128 || strings.TrimSpace(input.RequestKey) != input.RequestKey || len(input.Discs) == 0 || len(input.Discs) > 50 || input.Release.ID != 0 {
		return 0, ErrInvalidReleaseData
	}
	count := 0
	seen := make(map[int64]bool)
	for _, disc := range input.Discs {
		if disc.Disc.ID != 0 || disc.Disc.ReleaseID != 0 || len(disc.Tracks) == 0 {
			return 0, ErrInvalidReleaseData
		}
		count += len(disc.Tracks)
		if count > maxTracks {
			return 0, ErrInvalidReleaseData
		}
		for _, track := range disc.Tracks {
			if track.Track.ID != 0 || track.Track.DiscID != 0 || track.Source.MemberID <= 0 || track.Source.VersionID <= 0 || seen[track.Source.MemberID] {
				return 0, ErrInvalidReleaseData
			}
			seen[track.Source.MemberID] = true
		}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return 0, err
	}
	if len(raw) > 1<<20 {
		return 0, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	var existingID, existingArchive int64
	var existingHash string
	err = tx.QueryRowContext(ctx, "SELECT archive_id,release_id,request_hash FROM tag_import WHERE request_key=?", input.RequestKey).Scan(&existingArchive, &existingID, &existingHash)
	switch {
	case err == nil:
		if existingArchive != archiveID || existingHash != digest {
			return 0, ErrReleaseConflict
		}
		return existingID, nil
	case !errors.Is(err, sql.ErrNoRows):
		return 0, err
	}
	// 重新确认版本与档案成员，防止旧预览静默使用替换后的文件。
	// 只读历史标签仍可预览；本入口需要当前未冲突的登记观察。
	query := "SELECT EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id WHERE m.id=? AND m.archive_id=? AND m.ended_at IS NULL AND v.id=? AND v.format IN ('flac','wav','ape') AND v.parse_state='metadata_parsed' AND v.metadata_json IS NOT NULL AND " + versionObserved("v.id") + " AND NOT " + versionConflicted("v.id") + ")"
	for _, disc := range input.Discs {
		for _, track := range disc.Tracks {
			var allowed bool
			if err = tx.QueryRowContext(ctx, query, track.Source.MemberID, archiveID, track.Source.VersionID).Scan(&allowed); err != nil {
				return 0, err
			}
			if !allowed {
				return 0, ErrReleaseConflict
			}
		}
	}
	release, err := createRelease(ctx, tx, input.Release)
	if err != nil {
		return 0, err
	}
	if input.Credits != nil {
		if err = setCreditsTx(ctx, tx, release.ID, input.Credits, "release", "release_artist_credit", "release_id"); err != nil {
			return 0, err
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO tag_import(request_key,request_hash,archive_id,release_id,confirmed_at) VALUES(?,?,?,?,?)", input.RequestKey, digest, archiveID, release.ID, associationStamp())
	if err != nil {
		return 0, err
	}
	for _, reviewedDisc := range input.Discs {
		disc := reviewedDisc.Disc
		disc.ReleaseID = release.ID
		disc, err = createDisc(ctx, tx, disc)
		if err != nil {
			return 0, err
		}
		for _, reviewedTrack := range reviewedDisc.Tracks {
			track := reviewedTrack.Track
			track.DiscID = disc.ID
			track, err = createReleaseTrack(ctx, tx, track)
			if err != nil {
				return 0, err
			}
			if reviewedTrack.Credits != nil {
				if err = setCreditsTx(ctx, tx, track.ID, reviewedTrack.Credits, "release_track", "track_artist_credit", "track_id"); err != nil {
					return 0, err
				}
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO tag_import_source(track_id,request_key,archive_member_id,content_version_id) VALUES(?,?,?,?)", track.ID, input.RequestKey, reviewedTrack.Source.MemberID, reviewedTrack.Source.VersionID)
			if err != nil {
				return 0, err
			}
		}
	}
	return release.ID, nil
}

// TagImportReceipt 返回来源证据，不表示档案归属或技术验证。
func (s *Store) TagImportReceipt(ctx context.Context, releaseID int64) (TagImportReceipt, error) {
	return readTagImportReceipt(ctx, s.db, releaseID)
}

func readTagImportReceipt(ctx context.Context, db interface {
	metadataReader
	metadataQuerier
}, releaseID int64) (TagImportReceipt, error) {
	var v TagImportReceipt
	if releaseID <= 0 {
		return v, ErrInvalidReleaseData
	}
	err := db.QueryRowContext(ctx, "SELECT request_key,archive_id,release_id,confirmed_at FROM tag_import WHERE release_id=?", releaseID).Scan(&v.RequestKey, &v.ArchiveID, &v.ReleaseID, &v.ConfirmedAt)
	if err != nil {
		return v, err
	}
	rows, err := db.QueryContext(ctx, "SELECT track_id,archive_member_id,content_version_id FROM tag_import_source WHERE request_key=? ORDER BY track_id", v.RequestKey)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Sources = []TagImportSource{}
	for rows.Next() {
		var source TagImportSource
		if err = rows.Scan(&source.TrackID, &source.MemberID, &source.VersionID); err != nil {
			return TagImportReceipt{}, err
		}
		v.Sources = append(v.Sources, source)
	}
	return v, rows.Err()
}
