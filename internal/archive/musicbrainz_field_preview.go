package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

type MusicBrainzFieldDifference struct {
	Field             string            `json:"field"`
	TrackID           int64             `json:"track_id,omitempty"`
	DiscNumber        *int64            `json:"disc_number,omitempty"`
	TrackNumber       *int64            `json:"track_number,omitempty"`
	ExternalTrack     string            `json:"external_track,omitempty"`
	MappingIdentityID int64             `json:"mapping_identity_id,omitempty"`
	Managed           *string           `json:"managed"`
	SourceValue       *string           `json:"source_value"`
	Mode              string            `json:"mode"`
	State             string            `json:"state"`
	Selectable        bool              `json:"selectable"`
	ValueHistoryID    *int64            `json:"value_history_id"`
	ModeHistoryID     *int64            `json:"mode_history_id"`
	CreditState       *BatchCreditState `json:"credit_state,omitempty"`
	SourceCredits     []ArtistCredit    `json:"source_credits,omitempty"`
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

// 发行级标量及已明确对应的曲目资料；导入和手工对应均使用精确身份。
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
	{
		// 只读同一导入或当前活动发行绑定下已明确确认的曲目身份。
		rows, err := tx.QueryContext(ctx, `SELECT i.external_id,t.id,t.title,d.number,t.number,
 CASE WHEN i.operation='map' THEN i.id ELSE 0 END,
 CASE WHEN i.operation='map' THEN (SELECT count(*) FROM release_track t2 JOIN disc d2 ON d2.id=t2.disc_id WHERE d2.release_id=d.release_id AND d2.number=d.number AND t2.number=t.number) ELSE 1 END
 FROM external_identity i
 JOIN external_confirmation c ON c.request_key=i.request_key
 JOIN release_track t ON t.id=i.track_id JOIN disc d ON d.id=t.disc_id
 WHERE i.namespace='musicbrainz' AND i.object_type='track' AND i.ended_at IS NULL
 AND c.namespace='musicbrainz' AND c.release_id=? AND c.external_release_id=? AND d.release_id=c.release_id
 AND ((?=0 AND i.operation='import' AND c.operation='import') OR
      (?>0 AND i.operation='map' AND c.operation='map' AND c.parent_binding_id=?))
 ORDER BY d.id,t.id LIMIT 501`, releaseID, source.ID, bindingID, bindingID, bindingID)
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		type mappedTrack struct {
			id            int64
			title         *string
			disc, number  *int64
			mappingID     int64
			positionCount int
		}
		mappedTracks := map[string]mappedTrack{}
		for rows.Next() {
			var mbid string
			var t mappedTrack
			if err = rows.Scan(&mbid, &t.id, &t.title, &t.disc, &t.number, &t.mappingID, &t.positionCount); err != nil {
				rows.Close()
				return MusicBrainzFieldPreview{}, err
			}
			mappedTracks[mbid] = t
			if len(mappedTracks) > 500 {
				rows.Close()
				return MusicBrainzFieldPreview{}, ErrInvalidReleaseData
			}
		}
		err = rows.Err()
		closeErr := rows.Close()
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		if closeErr != nil {
			return MusicBrainzFieldPreview{}, closeErr
		}
		complete := source.StructureState() == "returned_positions_complete"
		remoteIDs := map[string]int{}
		for _, medium := range source.Media {
			for _, track := range medium.Tracks {
				remoteIDs[track.ID]++
			}
		}
		for _, medium := range source.Media {
			for _, track := range medium.Tracks {
				local, ok := mappedTracks[track.ID]
				if !ok {
					continue
				}
				unavailable := ""
				if local.mappingID != 0 && (!complete || local.positionCount != 1 || remoteIDs[track.ID] != 1) {
					unavailable = "position_conflict"
				}
				if medium.Position == nil || track.Position == nil || local.disc == nil || local.number == nil || int64(*medium.Position) != *local.disc || int64(*track.Position) != *local.number {
					unavailable = "position_conflict"
				}
				row := musicBrainzDifference("track_title:"+strconv.FormatInt(local.id, 10), local.title, track.Title, unavailable)
				row.TrackID, row.DiscNumber, row.TrackNumber, row.ExternalTrack = local.id, local.disc, local.number, track.ID
				row.MappingIdentityID = local.mappingID
				out.Fields = append(out.Fields, row)
				if len(track.ArtistCredit) > 0 {
					credits, err := previewMusicBrainzCredits(ctx, tx, "track", local.id, track.ArtistCredit)
					if err != nil {
						return MusicBrainzFieldPreview{}, err
					}
					credits.DiscNumber, credits.TrackNumber, credits.ExternalTrack = local.disc, local.number, track.ID
					credits.MappingIdentityID = local.mappingID
					if unavailable != "" {
						credits.State, credits.Selectable = unavailable, false
					}
					out.Fields = append(out.Fields, credits)
				}
			}
		}
	}
	for i := range out.Fields {
		row := &out.Fields[i]
		if row.CreditState != nil {
			continue // 署名已绑定完整有序历史与模式代际。
		}
		key, id, field := "release_id", releaseID, row.Field
		if row.TrackID != 0 {
			key, id, field = "track_id", row.TrackID, "title"
		}
		row.Mode, err = readMetadataMode(ctx, tx, key, id, field)
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		row.ValueHistoryID, row.ModeHistoryID, err = latestBatchHistoryFor(ctx, tx, key, id, field)
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		// 明确清除即使与来源值相同，也只能由用户显式选择解除。
		if row.Mode == "cleared" && row.State == "equal" {
			row.Selectable = true
		}
	}
	if len(source.ArtistCredit) > 0 {
		row, err := previewMusicBrainzCredits(ctx, tx, "release", releaseID, source.ArtistCredit)
		if err != nil {
			return MusicBrainzFieldPreview{}, err
		}
		out.Fields = append(out.Fields, row)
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
