package archive

import (
	"context"
	"database/sql"
	"errors"
)

// 单档案审核及原子建档共用有界成员预算，不将大档案拆为独立收藏。
const maxReviewedArchiveMembers = 200

type UngroupedSource struct {
	LocationID     int64 `json:"location_id"`
	OriginalFileID int64 `json:"original_file_id"`
	VersionID      int64 `json:"version_id"`
}

type UngroupedEvidence struct {
	File      Entry               `json:"file"`
	Fields    map[string]TagField `json:"fields"`
	Disc      TagNumber           `json:"disc"`
	Track     TagNumber           `json:"track"`
	Duplicate bool                `json:"duplicate_position"`
	TagState  string              `json:"tag_state"`
	// 采样资料仅用于后续固定版本的外部比较，不改变既有成员摘要及 JSON 合同。
	SampleRate   uint32 `json:"-"`
	TotalSamples uint64 `json:"-"`
}

// 只核对当前登记事实，不读现场文件。后续建档须在写事务中重新核对。
func readUngroupedSource(ctx context.Context, db metadataReader, source UngroupedSource) (Entry, error) {
	var f Entry
	err := db.QueryRowContext(ctx, `SELECT l.id,l.storage_id,l.relative_path,b.original_file_id,b.version_id,v.byte_length,v.format,v.parse_state,b.observation_state
FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL
JOIN content_version v ON v.id=b.version_id
WHERE l.retired_at IS NULL AND l.id=? AND b.original_file_id=? AND b.version_id=?
AND NOT EXISTS (SELECT 1 FROM archive_member m WHERE m.original_file_id=b.original_file_id AND m.ended_at IS NULL)`, source.LocationID, source.OriginalFileID, source.VersionID).Scan(&f.ID, &f.StorageID, &f.Path, &f.OriginalFileID, &f.VersionID, &f.Size, &f.Format, &f.ParseState, &f.ObservationState)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrReleaseConflict
	}
	return f, err
}

// UngroupedSuggestions 仅比较明确选择的登记位置、身份及版本，复用原标签规则。
// 一致标签、位置编号和目录均不能证明档案身份；不分配成员或发行版。
func (s *Store) UngroupedSuggestions(ctx context.Context, sources []UngroupedSource) ([]UngroupedEvidence, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := readUngroupedSuggestions(ctx, tx, sources)
	if err != nil {
		return nil, err
	}
	return rows, tx.Commit()
}

func readUngroupedSuggestions(ctx context.Context, tx *sql.Tx, sources []UngroupedSource) ([]UngroupedEvidence, error) {
	if len(sources) < 1 || len(sources) > maxReviewedArchiveMembers {
		return nil, ErrInvalidReleaseData
	}
	seen := make(map[int64]bool)
	for _, source := range sources {
		if source.LocationID <= 0 || source.OriginalFileID <= 0 || source.VersionID <= 0 || seen[source.OriginalFileID] {
			return nil, ErrInvalidReleaseData
		}
		seen[source.OriginalFileID] = true
	}
	out := make([]UngroupedEvidence, 0, len(sources))
	positions := make(map[[2]int64]int)
	for _, source := range sources {
		f, err := readUngroupedSource(ctx, tx, source)
		if err != nil {
			return nil, err
		}
		row := UngroupedEvidence{File: f, TagState: "not_available"}
		if supportedAudioFormat(f.Format) && f.ParseState == "metadata_parsed" {
			detail, err := readVersionDetail(ctx, tx, f.VersionID)
			if err != nil {
				return nil, err
			}
			if rate, _, _, samples, comments, ok := detail.audioFacts(); ok {
				row.Fields, err = tagFields(comments)
				if err != nil {
					return nil, err
				}
				row.TagState = "parsed"
				row.SampleRate, row.TotalSamples = rate, samples
				if detail.Audio != nil {
					row.TagState = detail.Audio.TagState
				}
				row.Disc = suggestTagNumber(row.Fields["DISCNUMBER"])
				row.Track = suggestTagNumber(row.Fields["TRACKNUMBER"])
				if row.Disc.Number != nil && row.Track.Number != nil {
					key := [2]int64{*row.Disc.Number, *row.Track.Number}
					if i, ok := positions[key]; ok {
						out[i].Duplicate = true
						row.Duplicate = true
					} else {
						positions[key] = len(out)
					}
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}
