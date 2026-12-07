package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type MusicBrainzFieldDifference struct {
	Field          string  `json:"field"`
	Managed        *string `json:"managed"`
	SourceValue    *string `json:"source_value"`
	Mode           string  `json:"mode"`
	State          string  `json:"state"`
	Selectable     bool    `json:"selectable"`
	ValueHistoryID *int64  `json:"value_history_id"`
	ModeHistoryID  *int64  `json:"mode_history_id"`
}

type MusicBrainzFieldPreview struct {
	ReleaseID int64                        `json:"release_id"`
	FetchedAt string                       `json:"fetched_at"`
	Source    musicbrainz.Release          `json:"source"`
	Fields    []MusicBrainzFieldDifference `json:"fields"`
	Token     string                       `json:"token"`
	BindingID int64                        `json:"binding_id,omitempty"`
}

// 不把不同精度或多值折叠为冲突。源缺失不清除本地值；已清除状态
// 由独立 mode 保留，必须明确选中才能改变（本增量只读）。
func musicBrainzDifference(field string, local, source *string, unavailable string) MusicBrainzFieldDifference {
	row := MusicBrainzFieldDifference{Field: field, Managed: local, SourceValue: source}
	switch {
	case unavailable != "":
		row.State = unavailable
	case source == nil || strings.TrimSpace(*source) == "":
		row.State = "source_unknown"
		row.SourceValue = nil
	case field == "release_date" && !validReleaseDate(source):
		row.State = "unsupported"
	case !validReleaseText(*source):
		row.State = "unsupported"
	case local == nil:
		row.State, row.Selectable = "local_unknown", true
	case *local == *source:
		row.State = "equal"
	case field == "release_date" && validReleaseDate(local) && strings.HasPrefix(*source, *local+"-"):
		row.State, row.Selectable = "source_more_precise", true
	case field == "release_date" && validReleaseDate(local) && strings.HasPrefix(*local, *source+"-"):
		row.State = "source_less_precise"
	case strings.TrimSpace(*local) == strings.TrimSpace(*source):
		row.State = "equivalent_expression"
	default:
		row.State, row.Selectable = "different", true
	}
	return row
}

// 仅覆盖已导入或明确审核的活动精确发行身份及四个标量字段。
// 绑定ID参与令牌，解除或重新绑定不能复用旧审核。
func readMusicBrainzFieldPreview(ctx context.Context, tx *sql.Tx, releaseID int64, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzFieldPreview, error) {
	var out MusicBrainzFieldPreview
	if releaseID <= 0 || !snapshot.Value.ValidCore() {
		return out, ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, snapshot.FetchedAt); err != nil {
		return out, ErrInvalidReleaseData
	}
	var mapped bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM external_identity WHERE namespace='musicbrainz' AND object_type='release' AND operation='import' AND external_id=? AND release_id=? AND ended_at IS NULL)", snapshot.Value.ID, releaseID).Scan(&mapped); err != nil {
		return out, err
	}
	var bindingID int64
	if !mapped {
		err := tx.QueryRowContext(ctx, "SELECT c.id FROM external_confirmation c JOIN external_identity i ON i.request_key=c.request_key WHERE c.namespace='musicbrainz' AND c.operation='bind' AND c.release_id=? AND c.external_release_id=? AND i.ended_at IS NULL", releaseID, snapshot.Value.ID).Scan(&bindingID)
		if err == sql.ErrNoRows {
			return out, ErrReleaseConflict
		}
		if err != nil {
			return out, err
		}
	}
	r, err := readRelease(ctx, tx, releaseID)
	if err != nil {
		return out, err
	}
	source := snapshot.Value
	var label, catalog *string
	unavailable := ""
	if len(source.LabelInfo) == 1 {
		info := source.LabelInfo[0]
		catalog = info.CatalogNumber
		if info.Label != nil {
			label = &info.Label.Name
		}
	} else if len(source.LabelInfo) > 1 {
		unavailable = "ambiguous"
	}
	out = MusicBrainzFieldPreview{
		ReleaseID: releaseID, FetchedAt: snapshot.FetchedAt, Source: source, BindingID: bindingID,
		Fields: []MusicBrainzFieldDifference{
			musicBrainzDifference("title", &r.Title, &source.Title, ""),
			musicBrainzDifference("release_date", r.Date, source.Date, ""),
			musicBrainzDifference("label", r.Label, label, unavailable),
			musicBrainzDifference("catalog_number", r.CatalogNumber, catalog, unavailable),
		},
	}
	for i := range out.Fields {
		row := &out.Fields[i]
		row.Mode, err = readMetadataMode(ctx, tx, "release_id", releaseID, row.Field)
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		row.ValueHistoryID, row.ModeHistoryID, err = latestBatchHistoryFor(ctx, tx, "release_id", releaseID, row.Field)
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		// 明确清除即使与来源值相同，也只能由用户显式选择解除。
		if row.Mode == "cleared" && row.State == "equal" {
			row.Selectable = true
		}
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzFieldPreview{}, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	out.Token = hex.EncodeToString(sum[:])
	return out, nil
}

func (s *Store) PreviewMusicBrainzFields(ctx context.Context, releaseID int64, snapshot musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzFieldPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return MusicBrainzFieldPreview{}, err
	}
	defer tx.Rollback()
	out, err := readMusicBrainzFieldPreview(ctx, tx, releaseID, snapshot)
	if err != nil {
		return MusicBrainzFieldPreview{}, err
	}
	return out, tx.Commit()
}
