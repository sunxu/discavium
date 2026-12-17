package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

const maxMusicBrainzImportBytes = 8 << 20

type MusicBrainzImportPreview struct {
	EvidenceKey string              `json:"evidence_key"`
	FetchedAt   string              `json:"fetched_at"`
	Source      musicbrainz.Release `json:"source"`
	Release     Release             `json:"release"`
	Warnings    []string            `json:"warnings"`
}

type ReviewedMusicBrainzImport struct {
	RequestKey      string    `json:"request_key"`
	ReleaseMBID     string    `json:"release_mbid"`
	EvidenceKey     string    `json:"evidence_key"`
	EditionFields   *[]string `json:"edition_fields,omitempty"`
	ExpectedGroupID int64     `json:"expected_group_id,omitempty"`
}

type ImportedMusicBrainzIdentity struct {
	ObjectType string `json:"object_type"`
	ExternalID string `json:"external_id"`
	LocalID    int64  `json:"local_id"`
	Created    bool   `json:"created"`
}

type ImportedMusicBrainzDisc struct {
	Disc   Disc           `json:"disc"`
	Tracks []ReleaseTrack `json:"tracks"`
}

type MusicBrainzImportReceipt struct {
	RequestKey     string                        `json:"request_key"`
	Namespace      string                        `json:"namespace"`
	License        string                        `json:"license"`
	ConfirmedAt    string                        `json:"confirmed_at"`
	Preview        MusicBrainzImportPreview      `json:"preview"`
	Release        Release                       `json:"release"`
	Discs          []ImportedMusicBrainzDisc     `json:"discs"`
	Identities     []ImportedMusicBrainzIdentity `json:"identities"`
	EditionFields  *[]string                     `json:"edition_fields,omitempty"`
	EditionDetails *ReleaseEditionDetails        `json:"edition_details,omitempty"`
	EditionOptions []MusicBrainzEditionOption    `json:"edition_options,omitempty"`
}

func importText(v *string) *string {
	if !validOptionalReleaseText(v) {
		return nil
	}
	return v
}

func completeImportCredits(credits []musicbrainz.Credit) bool {
	for _, credit := range credits {
		if credit.Name == nil || !validReleaseText(*credit.Name) || credit.JoinPhrase == nil {
			return false
		}
	}
	return true
}

// BuildMusicBrainzImportPreview 只投影可表达的核心字段，不把多个目录号折叠为单值。
// 结构不完整时保留只读详情，首个导入增量拒绝生成猜测结构。
func BuildMusicBrainzImportPreview(snapshot musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzImportPreview, error) {
	r := snapshot.Value
	if !r.ValidCore() || r.StructureState() != "returned_positions_complete" {
		return MusicBrainzImportPreview{}, ErrInvalidReleaseData
	}
	if _, err := time.Parse(time.RFC3339Nano, snapshot.FetchedAt); err != nil {
		return MusicBrainzImportPreview{}, ErrInvalidReleaseData
	}
	out := MusicBrainzImportPreview{
		FetchedAt: snapshot.FetchedAt, Source: r, Release: Release{Title: r.Title},
		Warnings: []string{"地区、条码、发行状态、消歧文字、格式、时长及未支持字段仅保留来源证据；不等同本地持有或音频验证。"},
	}
	if validReleaseDate(r.Date) {
		out.Release.Date = r.Date
	} else {
		out.Warnings = append(out.Warnings, "日期精度或格式暂不可表达；保留原值，不采用。")
	}
	if len(r.LabelInfo) == 1 {
		info := r.LabelInfo[0]
		out.Release.CatalogNumber = importText(info.CatalogNumber)
		if info.Label != nil {
			out.Release.Label = &info.Label.Name
		}
	} else if len(r.LabelInfo) > 1 {
		out.Warnings = append(out.Warnings, "多个厂牌/目录号仅保留证据；不自动选取单值。")
	}
	if !completeImportCredits(r.ArtistCredit) {
		out.Warnings = append(out.Warnings, "发行署名缺少署名文字或连接语；不猜测。")
	}
	for _, m := range r.Media {
		for _, track := range m.Tracks {
			if !completeImportCredits(track.ArtistCredit) {
				out.Warnings = append(out.Warnings, "曲目 "+track.ID+" 署名不完整；不猜测。")
			}
		}
	}
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzImportPreview{}, ErrInvalidReleaseData
	}
	sum := sha256.Sum256(raw)
	out.EvidenceKey = hex.EncodeToString(sum[:])
	return out, nil
}

type musicBrainzImportTx struct {
	tx         *sql.Tx
	identities []ImportedMusicBrainzIdentity
	seen       map[[2]string]int64
}

func (b *musicBrainzImportTx) existing(ctx context.Context, kind, mbid string) (int64, error) {
	if id := b.seen[[2]string{kind, mbid}]; id != 0 {
		return id, nil
	}
	var id int64
	err := b.tx.QueryRowContext(ctx, "SELECT coalesce(artist_id,group_id,release_id,track_id,recording_id) FROM external_identity WHERE namespace='musicbrainz' AND object_type=? AND external_id=? AND ended_at IS NULL", kind, mbid).Scan(&id)
	return id, err
}

func (b *musicBrainzImportTx) remember(kind, mbid string, id int64, created bool) {
	key := [2]string{kind, mbid}
	if b.seen[key] == 0 {
		b.seen[key] = id
		b.identities = append(b.identities, ImportedMusicBrainzIdentity{ObjectType: kind, ExternalID: mbid, LocalID: id, Created: created})
	}
}

// 仅复用以前明确导入的相同类型、相同 MBID；同名不构成身份。
// 已有人工值不同则拒绝本次导入，留给后续差异审核，不写旧值。
func (b *musicBrainzImportTx) named(ctx context.Context, kind, mbid, name string) (int64, error) {
	id, err := b.existing(ctx, kind, mbid)
	if err == nil {
		var query string
		switch kind {
		case "artist":
			query = "SELECT name FROM artist WHERE id=?"
		case "release_group":
			query = "SELECT title FROM release_group WHERE id=?"
		case "recording":
			query = "SELECT title FROM recording WHERE id=?"
		default:
			return 0, ErrInvalidReleaseData
		}
		var current string
		if err := b.tx.QueryRowContext(ctx, query, id).Scan(&current); err != nil {
			return 0, err
		}
		if current != name {
			return 0, ErrReleaseConflict
		}
		b.remember(kind, mbid, id, false)
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	switch kind {
	case "artist":
		v, e := createArtist(ctx, b.tx, Artist{Name: name})
		id, err = v.ID, e
	case "release_group":
		v, e := createReleaseGroup(ctx, b.tx, ReleaseGroup{Title: name})
		id, err = v.ID, e
	case "recording":
		v, e := createRecording(ctx, b.tx, Recording{Title: name})
		id, err = v.ID, e
	default:
		return 0, ErrInvalidReleaseData
	}
	if err == nil {
		b.remember(kind, mbid, id, true)
	}
	return id, err
}

func (b *musicBrainzImportTx) credits(ctx context.Context, source []musicbrainz.Credit, id int64, track bool) error {
	if len(source) == 0 || !completeImportCredits(source) {
		return nil
	}
	credits := make([]ArtistCredit, 0, len(source))
	for _, credit := range source {
		artistID, err := b.named(ctx, "artist", credit.Artist.ID, credit.Artist.Name)
		if err != nil {
			return err
		}
		credits = append(credits, ArtistCredit{ArtistID: artistID, CreditedName: *credit.Name, JoinPhrase: *credit.JoinPhrase})
	}
	if track {
		return setCreditsTx(ctx, b.tx, id, credits, "release_track", "track_artist_credit", "track_id")
	}
	return setCreditsTx(ctx, b.tx, id, credits, "release", "release_artist_credit", "release_id")
}

func (b *musicBrainzImportTx) saveIdentities(ctx context.Context, key string) error {
	for _, v := range b.identities {
		if !v.Created {
			continue
		}
		var artist, group, release, track, recording any
		switch v.ObjectType {
		case "artist":
			artist = v.LocalID
		case "release_group":
			group = v.LocalID
		case "release":
			release = v.LocalID
		case "track":
			track = v.LocalID
		case "recording":
			recording = v.LocalID
		default:
			return ErrInvalidReleaseData
		}
		_, err := b.tx.ExecContext(ctx, "INSERT INTO external_identity(namespace,object_type,external_id,artist_id,group_id,release_id,track_id,recording_id,request_key,operation) VALUES('musicbrainz',?,?,?,?,?,?,?,?,'import')", v.ObjectType, v.ExternalID, artist, group, release, track, recording, key)
		if err != nil {
			return err
		}
	}
	return nil
}

// ConfirmMusicBrainzImport 接收内部可信客户端快照；不得将客户端自报原始资料
// 作为此参数。网络在事务外，重放先读取持久凭据，因此无缓存也可恢复。
// 仅创建新发行资料，不建立档案归属、收藏事实或固定音频关系。
func (s *Store) ConfirmMusicBrainzImport(ctx context.Context, input ReviewedMusicBrainzImport, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzImportReceipt, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MusicBrainzImportReceipt{}, err
	}
	defer tx.Rollback()
	out, err := confirmMusicBrainzImportTx(ctx, tx, input, snapshot)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// 由调用方控制提交，保持已有独立外部导入合同及持久凭据。
func confirmMusicBrainzImportTx(ctx context.Context, tx *sql.Tx, input ReviewedMusicBrainzImport, snapshot *musicbrainz.SourceResult[musicbrainz.Release]) (MusicBrainzImportReceipt, error) {
	var out MusicBrainzImportReceipt
	if len(input.RequestKey) < 16 || len(input.RequestKey) > 128 || strings.TrimSpace(input.RequestKey) != input.RequestKey ||
		len(input.ReleaseMBID) != 36 || len(input.EvidenceKey) != 64 || input.ExpectedGroupID < 0 {
		return out, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var storedHash, receipt string
	_, storedHash, receipt, err = readExternalConfirmation(ctx, tx, "musicbrainz", "import", input.RequestKey)
	if err == nil {
		if storedHash != hash {
			return out, ErrReleaseConflict
		}
		if err := json.Unmarshal([]byte(receipt), &out); err != nil {
			return MusicBrainzImportReceipt{}, err
		}
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if snapshot == nil {
		return out, ErrReleaseConflict
	}
	preview, err := BuildMusicBrainzImportPreview(*snapshot)
	if err != nil {
		return out, err
	}
	if preview.EvidenceKey != input.EvidenceKey || preview.Source.ID != input.ReleaseMBID {
		return out, ErrReleaseConflict
	}
	if input.ExpectedGroupID > 0 {
		if preview.Source.ReleaseGroup == nil {
			return out, ErrReleaseConflict
		}
		mbid, err := groupCatalogMBID(ctx, tx, input.ExpectedGroupID)
		if err != nil {
			return out, err
		}
		if mbid != preview.Source.ReleaseGroup.ID {
			return out, ErrReleaseConflict
		}
	}
	var bound bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM external_identity WHERE namespace='musicbrainz' AND object_type='release' AND external_id=? AND ended_at IS NULL)", input.ReleaseMBID).Scan(&bound); err != nil {
		return out, err
	}
	if bound {
		return out, ErrReleaseConflict
	}
	b := musicBrainzImportTx{tx: tx, identities: []ImportedMusicBrainzIdentity{}, seen: make(map[[2]string]int64)}
	if _, err := b.existing(ctx, "release", input.ReleaseMBID); !errors.Is(err, sql.ErrNoRows) {
		if err == nil {
			err = ErrReleaseConflict
		}
		return out, err
	}
	r := preview.Release
	var details *ReleaseEditionDetails
	if input.EditionFields != nil {
		var d ReleaseEditionDetails
		r, d, err = selectedMusicBrainzEdition(preview, *input.EditionFields)
		if err != nil {
			return out, err
		}
		details = &d
	}
	if group := preview.Source.ReleaseGroup; group != nil {
		id, err := b.named(ctx, "release_group", group.ID, group.Title)
		if err != nil {
			return out, err
		}
		r.GroupID = &id
	}
	r, err = createRelease(ctx, tx, r)
	if err != nil {
		return out, err
	}
	// 新对象的初始资料与身份凭据在同一事务内写入，不伪造事后修改历史。
	if details != nil {
		res, err := tx.ExecContext(ctx, "UPDATE release SET region=?,barcode=?,medium=? WHERE id=?", details.Region, details.Barcode, details.Medium, r.ID)
		if err != nil {
			return out, err
		}
		if err = releaseUpdateResult(res); err != nil {
			return out, err
		}
	}
	b.remember("release", preview.Source.ID, r.ID, true)
	if err := b.credits(ctx, preview.Source.ArtistCredit, r.ID, false); err != nil {
		return out, err
	}
	out = MusicBrainzImportReceipt{
		RequestKey: input.RequestKey, Namespace: "musicbrainz", License: "CC0-1.0", ConfirmedAt: associationStamp(), Preview: preview,
		Release: r, Discs: []ImportedMusicBrainzDisc{}, EditionFields: input.EditionFields, EditionDetails: details,
	}
	if details != nil {
		out.EditionOptions = musicBrainzEditionOptions(preview)
	}
	for _, medium := range preview.Source.Media {
		position := int64(*medium.Position)
		disc, err := createDisc(ctx, tx, Disc{ReleaseID: r.ID, Number: &position})
		if err != nil {
			return MusicBrainzImportReceipt{}, err
		}
		item := ImportedMusicBrainzDisc{Disc: disc, Tracks: []ReleaseTrack{}}
		for _, source := range medium.Tracks {
			if _, err := b.existing(ctx, "track", source.ID); !errors.Is(err, sql.ErrNoRows) {
				if err == nil {
					err = ErrReleaseConflict
				}
				return MusicBrainzImportReceipt{}, err
			}
			// Position 是来源明确位置，Number 原文单独保留（例如 A1）。
			position := int64(*source.Position)
			track, err := createReleaseTrack(ctx, tx, ReleaseTrack{DiscID: disc.ID, Number: &position, RawNumber: importText(source.Number), Title: importText(source.Title)})
			if err != nil {
				return MusicBrainzImportReceipt{}, err
			}
			b.remember("track", source.ID, track.ID, true)
			if err := b.credits(ctx, source.ArtistCredit, track.ID, true); err != nil {
				return MusicBrainzImportReceipt{}, err
			}
			recording, err := b.named(ctx, "recording", source.Recording.ID, source.Recording.Title)
			if err != nil {
				return MusicBrainzImportReceipt{}, err
			}
			if _, err := confirmTrackRecordingTx(ctx, tx, track.ID, recording, 1); err != nil {
				return MusicBrainzImportReceipt{}, err
			}
			item.Tracks = append(item.Tracks, track)
		}
		out.Discs = append(out.Discs, item)
	}
	out.Identities = b.identities
	raw, err = json.Marshal(out)
	if err != nil || len(raw) > maxMusicBrainzImportBytes {
		return MusicBrainzImportReceipt{}, ErrInvalidReleaseData
	}
	_, err = insertExternalConfirmation(ctx, tx, "musicbrainz", "import", input.RequestKey, hash, input.ReleaseMBID, r.ID, string(raw), out.ConfirmedAt)
	if err != nil {
		return MusicBrainzImportReceipt{}, err
	}
	if err := b.saveIdentities(ctx, input.RequestKey); err != nil {
		return MusicBrainzImportReceipt{}, err
	}
	return out, nil
}

func (s *Store) MusicBrainzImportReceipt(ctx context.Context, releaseID int64) (MusicBrainzImportReceipt, error) {
	var out MusicBrainzImportReceipt
	if releaseID <= 0 {
		return out, ErrInvalidReleaseData
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT receipt_json FROM external_confirmation WHERE namespace='musicbrainz' AND operation='import' AND release_id=?", releaseID).Scan(&raw); err != nil {
		return out, err
	}
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}
