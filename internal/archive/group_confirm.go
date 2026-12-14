package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type ReviewedArchive struct {
	RequestKey            string                        `json:"request_key"`
	Name                  string                        `json:"name"`
	Sources               []UngroupedSource             `json:"sources"`
	Holding               string                        `json:"holding,omitempty"`
	LocalMatch            *ReviewedUngroupedMatch       `json:"local_match,omitempty"`
	NewRelease            *ReviewedUngroupedRelease     `json:"new_release,omitempty"`
	MusicBrainz           *ReviewedUngroupedMusicBrainz `json:"musicbrainz,omitempty"`
	Cover                 *UngroupedCoverSelection      `json:"cover,omitempty"`
	CUE                   *ReviewedUngroupedCUE         `json:"cue,omitempty"`
	CUERebindRequirements []CUERebindRequirement        `json:"cue_rebind_requirements,omitempty"`
}

type ArchiveCreationSource struct {
	UngroupedSource
	MemberID int64 `json:"archive_member_id"`
}

type ArchiveCreationReceipt struct {
	RequestKey            string                    `json:"request_key"`
	Archive               Group                     `json:"archive"`
	ConfirmedAt           string                    `json:"confirmed_at"`
	Sources               []ArchiveCreationSource   `json:"sources"`
	LocalMatch            *LocalMatchReceipt        `json:"local_match,omitempty"`
	NewRelease            *TagImportReceipt         `json:"new_release,omitempty"`
	NewArtists            []UngroupedArtistIdentity `json:"new_artists,omitempty"`
	MusicBrainz           *MusicBrainzImportReceipt `json:"musicbrainz,omitempty"`
	CUE                   *CUEConfirmationReceipt   `json:"cue,omitempty"`
	Cover                 *CoverView                `json:"cover,omitempty"`
	CUEReviewToken        string                    `json:"cue_review_token,omitempty"`
	CUERebindRequirements []CUERebindRequirement    `json:"cue_rebind_requirements,omitempty"`
}

// ConfirmUngroupedArchive 只接受用户明确确认的集合，不从目录或标签推断成员。
// 凭据与档案、成员在一个短事务提交；同键同内容重试返回原凭据，不恢复后来解除的关系。
func (s *Store) ConfirmUngroupedArchive(ctx context.Context, input ReviewedArchive) (ArchiveCreationReceipt, error) {
	return s.confirmUngroupedArchive(ctx, input, nil, nil)
}

// 仅 HTTP 可信缓存入口提供外部详情；历史回执可在无缓存时重放。
func (s *Store) ConfirmUngroupedArchiveWithMusicBrainz(ctx context.Context, input ReviewedArchive, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (ArchiveCreationReceipt, error) {
	if input.MusicBrainz == nil {
		return ArchiveCreationReceipt{}, ErrInvalidReleaseData
	}
	return s.confirmUngroupedArchive(ctx, input, snapshot, nil)
}

// CUE 的实际采样读取在缓存保护之外，只有短确认事务才使用当前可信详情。
type CachedReleaseUse func(context.Context, string, func(musicbrainz.SourceResult[musicbrainz.Release]) error) error

func (s *Store) ConfirmUngroupedArchiveWithCUEMusicBrainz(ctx context.Context, input ReviewedArchive, use CachedReleaseUse) (ArchiveCreationReceipt, error) {
	if input.CUE == nil || input.CUE.External == nil {
		return ArchiveCreationReceipt{}, ErrInvalidReleaseData
	}
	return s.confirmUngroupedArchive(ctx, input, nil, use)
}

func (s *Store) confirmUngroupedArchive(ctx context.Context, input ReviewedArchive, snapshot *musicbrainz.SourceResult[musicbrainz.Release], use CachedReleaseUse) (ArchiveCreationReceipt, error) {
	var out ArchiveCreationReceipt
	if len(input.RequestKey) < 16 || len(input.RequestKey) > 128 || strings.TrimSpace(input.RequestKey) != input.RequestKey ||
		strings.TrimSpace(input.Name) == "" || len(strings.TrimSpace(input.Name)) > 4096 || len(input.Sources) < 1 || len(input.Sources) > maxReviewedArchiveMembers {
		return out, ErrInvalidReleaseData
	}
	if input.Holding != "" && input.Holding != "unknown" && input.Holding != "held" {
		return out, ErrInvalidReleaseData
	}
	choices := 0
	for _, chosen := range []bool{input.LocalMatch != nil, input.NewRelease != nil, input.MusicBrainz != nil, input.CUE != nil} {
		if chosen {
			choices++
		}
	}
	if choices > 1 {
		return out, ErrInvalidReleaseData
	}
	seen := make(map[int64]bool)
	for _, source := range input.Sources {
		if source.LocationID <= 0 || source.OriginalFileID <= 0 || source.VersionID <= 0 || seen[source.OriginalFileID] {
			return out, ErrInvalidReleaseData
		}
		seen[source.OriginalFileID] = true
	}
	if err := validateCUERebindRequirements(input.Sources, input.CUERebindRequirements); err != nil {
		return out, err
	}
	if input.CUE != nil {
		for _, requirement := range input.CUERebindRequirements {
			if requirement.CUE == input.CUE.Plan.CUE && (!slices.Equal(requirement.Files, input.CUE.Plan.ExcludedAudio) || requirement.CUESHA256 != input.CUE.Plan.ExpectedCUESHA256) {
				return out, ErrReleaseConflict
			}
		}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	// 已提交历史先于现场 I/O；原件离线或后续维护不改变回执。
	if old, found, err := readArchiveCreationReceipt(ctx, s.db, input.RequestKey, digest); found || err != nil {
		return old, err
	}
	var cover *ungroupedCoverWork
	if input.Cover != nil {
		if choices != 1 || !validUngroupedCoverSelection(*input.Cover, true) {
			return out, ErrInvalidReleaseData
		}
		selected := false
		for _, source := range input.Sources {
			if source == input.Cover.Source {
				selected = true
				break
			}
		}
		if !selected {
			return out, ErrReleaseConflict
		}
		cover, err = s.prepareUngroupedCover(ctx, *input.Cover, true)
		if err != nil {
			return out, err
		}
		defer cover.observation.close()
	}
	if input.CUE == nil {
		return s.confirmUngroupedArchivePrepared(ctx, input, snapshot, digest, nil, cover)
	}
	if input.CUE.External != nil && use == nil {
		return out, ErrReleaseConflict
	}
	err = s.withUngroupedCUEWork(ctx, input.Sources, *input.CUE, func(work ungroupedCUEWork) error {
		if external := input.CUE.External; external != nil {
			return use(ctx, external.ReleaseMBID, func(detail musicbrainz.SourceResult[musicbrainz.Release]) error {
				var err error
				out, err = s.confirmUngroupedArchivePrepared(ctx, input, &detail, digest, &work, cover)
				return err
			})
		}
		var err error
		out, err = s.confirmUngroupedArchivePrepared(ctx, input, snapshot, digest, &work, cover)
		return err
	})
	if err != nil {
		return ArchiveCreationReceipt{}, err
	}
	return out, nil
}

func readArchiveCreationReceipt(ctx context.Context, db metadataReader, key, digest string) (ArchiveCreationReceipt, bool, error) {
	var out ArchiveCreationReceipt
	var existingHash, receipt string
	err := db.QueryRowContext(ctx, "SELECT request_hash,receipt_json FROM archive_creation WHERE request_key=?", key).Scan(&existingHash, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if existingHash != digest {
		return out, false, ErrReleaseConflict
	}
	if err = json.Unmarshal([]byte(receipt), &out); err != nil {
		return ArchiveCreationReceipt{}, false, err
	}
	return out, true, nil
}

func (s *Store) confirmUngroupedArchivePrepared(ctx context.Context, input ReviewedArchive, snapshot *musicbrainz.SourceResult[musicbrainz.Release], digest string, work *ungroupedCUEWork, cover *ungroupedCoverWork) (ArchiveCreationReceipt, error) {
	var out ArchiveCreationReceipt
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if old, found, err := readArchiveCreationReceipt(ctx, tx, input.RequestKey, digest); err != nil {
		return out, err
	} else if found {
		return old, tx.Commit()
	}
	if cover != nil {
		if err := cover.recheck(ctx, s, tx); err != nil {
			return out, err
		}
	}
	if input.CUE != nil {
		if work == nil {
			return out, ErrReleaseConflict
		}
		if err := work.recheck(ctx, tx); err != nil {
			return out, err
		}
	}
	// 必须仍是所选位置的当前未归组观察，存储扫描已完成且无冲突；
	// 仅登记事实核对，不打开原件、不宣称现场可读或全量字节验证。
	for _, source := range input.Sources {
		f, err := readUngroupedSource(ctx, tx, source)
		if err != nil {
			return out, err
		}
		for _, requirement := range input.CUERebindRequirements {
			if requirement.CUE == source && !strings.EqualFold(path.Ext(f.Path), ".cue") {
				return out, ErrInvalidReleaseData
			}
		}
		if f.ObservationState != "observed_unverified" {
			return out, ErrReleaseConflict
		}
		var allowed bool
		query := "SELECT EXISTS(SELECT 1 FROM storage_location s WHERE s.id=? AND s.scan_state='complete' AND NOT EXISTS(SELECT 1 FROM scan_run r WHERE r.storage_id=s.id AND r.state='running')) AND NOT " + versionConflicted("?")
		if err = tx.QueryRowContext(ctx, query, f.StorageID, f.VersionID).Scan(&allowed); err != nil {
			return out, err
		}
		if !allowed {
			return out, ErrReleaseConflict
		}
	}
	var adopted *ungroupedLocalInput
	if input.LocalMatch != nil {
		v, err := validateUngroupedMatch(ctx, tx, input.Sources, *input.LocalMatch)
		if err != nil {
			return out, err
		}
		adopted = &v
	}
	var newEdition *ungroupedLocalInput
	if input.NewRelease != nil {
		v, err := validateUngroupedNewRelease(ctx, tx, input.Sources, *input.NewRelease)
		if err != nil {
			return out, err
		}
		newEdition = &v
	}
	var external *ungroupedLocalInput
	if input.MusicBrainz != nil {
		v, err := validateUngroupedMusicBrainz(ctx, tx, input.Sources, *input.MusicBrainz, snapshot)
		if err != nil {
			return out, err
		}
		external = &v
	}
	group, err := createGroup(ctx, tx, input.Name)
	if err != nil {
		return out, err
	}
	out = ArchiveCreationReceipt{RequestKey: input.RequestKey, Archive: group, ConfirmedAt: associationStamp(), Sources: make([]ArchiveCreationSource, 0, len(input.Sources)), CUERebindRequirements: input.CUERebindRequirements}
	// A partial confirmation carries its actual excluded FILE scope even for a
	// client that does not send the additional resource-only review marker.
	if input.CUE != nil && len(input.CUE.Plan.ExcludedAudio) > 0 && !slices.ContainsFunc(out.CUERebindRequirements, func(r CUERebindRequirement) bool { return r.CUE == input.CUE.Plan.CUE }) {
		out.CUERebindRequirements = append(slices.Clone(out.CUERebindRequirements), CUERebindRequirement{CUE: input.CUE.Plan.CUE, CUESHA256: input.CUE.Plan.ExpectedCUESHA256, Files: slices.Clone(input.CUE.Plan.ExcludedAudio)})
	}
	for _, source := range input.Sources {
		res, err := tx.ExecContext(ctx, "INSERT INTO archive_member(archive_id,original_file_id,confirmed_at) VALUES(?,?,?)", group.ID, source.OriginalFileID, out.ConfirmedAt)
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		out.Sources = append(out.Sources, ArchiveCreationSource{UngroupedSource: source, MemberID: id})
	}
	if input.Holding == "held" {
		revision := int64(0)
		v, err := setArchiveCollectionTx(ctx, tx, group.ID, CollectionUpdate{SourceKind: group.SourceKind, CollectionState: "held", ExpectedRevision: &revision})
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		out.Archive.CollectionState = v.CollectionState
	}
	if adopted != nil {
		v, err := confirmUngroupedMatchTx(ctx, tx, out, *adopted, *input.LocalMatch)
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		out.LocalMatch = &v
	}
	if newEdition != nil {
		tag, local, err := confirmUngroupedNewReleaseTx(ctx, tx, &out, *newEdition, *input.NewRelease)
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		out.NewRelease, out.LocalMatch = &tag, &local
	}
	if external != nil {
		mb, local, err := confirmUngroupedMusicBrainzTx(ctx, tx, out, *external, *input.MusicBrainz, snapshot)
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		out.MusicBrainz, out.LocalMatch = &mb, &local
	}
	if work != nil {
		if input.CUE.External != nil {
			mb, v, err := s.adoptCUEMusicBrainzTx(ctx, tx, out, *input.CUE, *work, snapshot)
			if err != nil {
				return ArchiveCreationReceipt{}, err
			}
			out.MusicBrainz, out.CUE = &mb, &v
		} else {
			v, err := s.confirmUngroupedCUETx(ctx, tx, out, *input.CUE, *work)
			if err != nil {
				return ArchiveCreationReceipt{}, err
			}
			out.CUE = &v
		}
		out.CUEReviewToken = input.CUE.Token
	}
	if cover != nil {
		v, err := cover.adopt(ctx, tx, out)
		if err != nil {
			return ArchiveCreationReceipt{}, err
		}
		out.Cover = &v
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return ArchiveCreationReceipt{}, err
	}
	if len(raw) > maxLocalEvidenceBytes {
		return ArchiveCreationReceipt{}, ErrInvalidReleaseData
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO archive_creation(request_key,request_hash,archive_id,receipt_json,confirmed_at) VALUES(?,?,?,?,?)", input.RequestKey, digest, group.ID, string(raw), out.ConfirmedAt); err != nil {
		return ArchiveCreationReceipt{}, err
	}
	return out, tx.Commit()
}
