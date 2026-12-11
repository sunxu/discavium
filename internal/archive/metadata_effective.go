package archive

import (
	"context"
	"database/sql"
	"encoding/json"
)

// 固定业务字段的生效预览，不是 FLAC 标签合成。Owner 表示当前值的实际业务归属。
type EffectiveField struct {
	Field              string                    `json:"field"`
	OwnerKind          string                    `json:"owner_kind"`
	OwnerID            int64                     `json:"owner_id"`
	OwnerField         string                    `json:"owner_field"`
	State              string                    `json:"state"`
	Mode               string                    `json:"mode"`
	OwnerMode          string                    `json:"owner_mode"`
	Managed            json.RawMessage           `json:"managed"`
	Value              json.RawMessage           `json:"value"`
	Inherited          bool                      `json:"inherited"`
	Origin             string                    `json:"origin"`
	ChangeID           int64                     `json:"change_id,omitempty"`
	Source             *MetadataAdoptionSource   `json:"source,omitempty"`
	CreditEvidence     []CreditHistory           `json:"credit_evidence,omitempty"`
	ExternalRequestKey *string                   `json:"external_request_key,omitempty"`
	MusicBrainzInitial *MusicBrainzInitialSource `json:"musicbrainz_initial,omitempty"`
	CUEInitial         *CUEInitialSource         `json:"cue_initial,omitempty"`
}

type EffectiveMetadata struct {
	Kind   string           `json:"kind"`
	ID     int64            `json:"id"`
	Fields []EffectiveField `json:"fields"`
}

type effectiveOwner struct {
	kind    string
	id      int64
	changes map[string]MetadataChange
	modes   map[string]string
}

func readEffectiveOwner(ctx context.Context, tx *sql.Tx, kind string, id int64) (effectiveOwner, MetadataFields, error) {
	owner := effectiveOwner{kind: kind, id: id, changes: make(map[string]MetadataChange)}
	scope, err := metadataTarget(kind)
	if err != nil {
		return owner, MetadataFields{}, err
	}
	fields, err := readMetadataFields(ctx, tx, scope, id)
	if err != nil {
		return owner, fields, err
	}
	changes, err := readCurrentMetadataChanges(ctx, tx, scope, id)
	if err != nil {
		return owner, fields, err
	}
	for _, change := range changes {
		owner.changes[change.Field] = change
	}
	owner.modes, err = readMetadataModes(ctx, tx, scope, id)
	return owner, fields, err
}

func (owner effectiveOwner) mode(field string) string {
	if mode := owner.modes[field]; mode != "" {
		return mode
	}
	return "default"
}

func (owner effectiveOwner) field(name, local string, value any, inherited bool) (EffectiveField, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return EffectiveField{}, err
	}
	v := EffectiveField{Field: name, OwnerKind: owner.kind, OwnerID: owner.id, OwnerField: local, State: "value", Managed: body, Value: body, Inherited: inherited, Origin: "registered"}
	if change, ok := owner.changes[local]; ok {
		v.ChangeID, v.Source, v.ExternalRequestKey = change.ID, change.Source, change.ExternalRequestKey
		v.Origin = "manual"
		if v.Source != nil {
			v.Origin = "raw_tag"
		} else if v.ExternalRequestKey != nil {
			v.Origin = "musicbrainz"
		}
	}
	if string(body) == "null" {
		v.State, v.Origin = "unset", "unknown"
	}
	if inherited {
		v.State, v.Managed = "unset", json.RawMessage("null")
	}
	v.Mode, v.OwnerMode = owner.mode(local), owner.mode(local)
	if v.OwnerMode == "cleared" {
		v.State, v.Origin, v.Value = "cleared", "suppressed", json.RawMessage("null")
		v.Source, v.ExternalRequestKey = nil, nil
	}
	if inherited {
		v.Mode = "default"
	}
	return v, nil
}

type projectedValue struct {
	name  string
	local string
	value any
}

func appendEffective(out *EffectiveMetadata, owner effectiveOwner, inherited bool, values ...projectedValue) error {
	for _, v := range values {
		field, err := owner.field(v.name, v.local, v.value, inherited)
		if err != nil {
			return err
		}
		out.Fields = append(out.Fields, field)
	}
	return nil
}

func appendEffectiveCredits(ctx context.Context, tx *sql.Tx, out *EffectiveMetadata, owner effectiveOwner, name string, inherited bool) error {
	_, table, key, err := creditTarget(owner.kind)
	if err != nil {
		return err
	}
	rows, err := queryCreditHistory(ctx, tx, table, key, " AND ended_at IS NULL ORDER BY position", owner.id)
	if err != nil {
		return err
	}
	field, err := effectiveCreditField(owner, name, rows, inherited)
	if err != nil {
		return err
	}
	out.Fields = append(out.Fields, field)
	return nil
}

func creditValues(rows []CreditHistory) []ArtistCredit {
	var credits []ArtistCredit
	for _, row := range rows {
		credits = append(credits, row.ArtistCredit)
	}
	return credits
}

func effectiveCreditField(owner effectiveOwner, name string, rows []CreditHistory, inherited bool) (EffectiveField, error) {
	credits := creditValues(rows)
	field, err := owner.field(name, "credits", credits, inherited)
	if err != nil {
		return field, err
	}
	if len(credits) > 0 && field.OwnerMode != "cleared" {
		field.Origin = "credit_history"
		for _, row := range rows {
			if row.ID == 0 {
				field.Origin = "manual"
			} else {
				field.CreditEvidence = append(field.CreditEvidence, row)
			}
		}
	}
	return field, nil
}

func projectTrackCredits(track, parent effectiveOwner, local, inherited []CreditHistory) (EffectiveField, error) {
	v, err := effectiveCreditField(track, "track_credits", local, false)
	if err != nil || track.mode("credits") != "inherit" {
		return v, err
	}
	p, err := effectiveCreditField(parent, "track_credits", inherited, true)
	p.Managed, p.Mode = v.Managed, v.Mode
	return p, err
}

// 一次短只读事务按明确的 Release→Disc→Track 关系读取管理值及当前来源。
// 不读取音频、不推断发行身份、不根据关联或 Recording 自动回退。
func (s *Store) EffectiveMetadata(ctx context.Context, kind string, id int64) (EffectiveMetadata, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return EffectiveMetadata{}, err
	}
	defer tx.Rollback()
	out, err := readEffectiveMetadata(ctx, tx, kind, id)
	if err != nil {
		return EffectiveMetadata{}, err
	}
	if err := annotateMusicBrainzInitialEffective(ctx, tx, &out); err != nil {
		return EffectiveMetadata{}, err
	}
	if err := annotateCUEInitialEffective(ctx, tx, &out); err != nil {
		return EffectiveMetadata{}, err
	}
	return out, tx.Commit()
}

func readEffectiveMetadata(ctx context.Context, tx *sql.Tx, kind string, id int64) (EffectiveMetadata, error) {
	return readEffectiveMetadataWithParents(ctx, tx, kind, id, nil)
}

// 仅在一个明确的只读事务内使用，一次保留一个发行版和碟片。
// 不跨事务缓存，不缓存曲目本地字段，也不保留在虚拟快照中。
type effectiveParents struct {
	releaseID      int64
	release        Release
	releaseOwner   effectiveOwner
	releaseFields  MetadataFields
	releaseCredits []CreditHistory
	discID         int64
	disc           Disc
	discOwner      effectiveOwner
	discFields     MetadataFields
}

func (p *effectiveParents) readDisc(ctx context.Context, tx *sql.Tx, id int64) (Disc, error) {
	if p != nil && p.discID == id {
		return p.disc, nil
	}
	return readDisc(ctx, tx, id)
}

func (p *effectiveParents) readRelease(ctx context.Context, tx *sql.Tx, id int64) (Release, effectiveOwner, MetadataFields, []CreditHistory, error) {
	if p != nil && p.releaseID == id {
		return p.release, p.releaseOwner, p.releaseFields, p.releaseCredits, nil
	}
	r, err := readRelease(ctx, tx, id)
	if err != nil {
		return r, effectiveOwner{}, MetadataFields{}, nil, err
	}
	owner, fields, err := readEffectiveOwner(ctx, tx, "release", id)
	if err != nil {
		return r, owner, fields, nil, err
	}
	credits, err := queryCreditHistory(ctx, tx, "release_artist_credit", "release_id", " AND ended_at IS NULL ORDER BY position", id)
	if err == nil && p != nil {
		p.releaseID, p.release, p.releaseOwner, p.releaseFields, p.releaseCredits = id, r, owner, fields, credits
	}
	return r, owner, fields, credits, err
}

func (p *effectiveParents) readDiscOwner(ctx context.Context, tx *sql.Tx, disc Disc) (effectiveOwner, MetadataFields, error) {
	if p != nil && p.discID == disc.ID {
		return p.discOwner, p.discFields, nil
	}
	owner, fields, err := readEffectiveOwner(ctx, tx, "disc", disc.ID)
	if err == nil && p != nil {
		p.discID, p.disc, p.discOwner, p.discFields = disc.ID, disc, owner, fields
	}
	return owner, fields, err
}

func readEffectiveMetadataWithParents(ctx context.Context, tx *sql.Tx, kind string, id int64, parents *effectiveParents) (EffectiveMetadata, error) {
	out := EffectiveMetadata{Kind: kind, ID: id, Fields: make([]EffectiveField, 0)}
	if id <= 0 {
		return out, ErrInvalidReleaseData
	}
	var track ReleaseTrack
	var disc Disc
	var err error
	releaseID := id
	switch kind {
	case "track":
		track, err = readReleaseTrack(ctx, tx, id)
		if err != nil {
			return out, err
		}
		disc, err = parents.readDisc(ctx, tx, track.DiscID)
		if err != nil {
			return out, err
		}
		releaseID = disc.ReleaseID
	case "disc":
		disc, err = parents.readDisc(ctx, tx, id)
		if err != nil {
			return out, err
		}
		releaseID = disc.ReleaseID
	case "release":
	default:
		return out, ErrInvalidReleaseData
	}
	release, ro, rf, releaseCredits, err := parents.readRelease(ctx, tx, releaseID)
	if err != nil {
		return out, err
	}
	if err = appendEffective(&out, ro, kind != "release",
		projectedValue{"album_title", "title", release.Title},
		projectedValue{"edition", "edition", release.Edition},
		projectedValue{"release_date", "release_date", release.Date},
		projectedValue{"label", "label", release.Label},
		projectedValue{"catalog_number", "catalog_number", release.CatalogNumber},
		projectedValue{"disc_total", "declared_total", rf.DeclaredTotal},
	); err != nil {
		return out, err
	}
	albumCredits, err := effectiveCreditField(ro, "album_credits", releaseCredits, kind != "release")
	if err != nil {
		return out, err
	}
	out.Fields = append(out.Fields, albumCredits)
	if kind == "release" {
		details, err := readReleaseEditionDetails(ctx, tx, id)
		if err != nil {
			return out, err
		}
		err = appendEffective(&out, ro, false,
			projectedValue{"region", "region", details.Region},
			projectedValue{"barcode", "barcode", details.Barcode},
			projectedValue{"medium", "medium", details.Medium},
			projectedValue{"genres", "genres", rf.Genres},
			projectedValue{"composers", "composers", rf.Composers},
			projectedValue{"comment", "comment", rf.Comment},
		)
		return out, err
	}
	do, df, err := parents.readDiscOwner(ctx, tx, disc)
	if err != nil {
		return out, err
	}
	if err = appendEffective(&out, do, kind == "track",
		projectedValue{"disc_number", "number", disc.Number},
		projectedValue{"disc_raw_number", "raw_number", disc.RawNumber},
		projectedValue{"track_total", "declared_total", df.DeclaredTotal},
	); err != nil {
		return out, err
	}
	if kind == "disc" {
		return out, nil
	}
	to, tf, err := readEffectiveOwner(ctx, tx, "track", track.ID)
	if err != nil {
		return out, err
	}
	if err = appendEffective(&out, to, false,
		projectedValue{"track_title", "title", track.Title},
		projectedValue{"track_number", "number", track.Number},
		projectedValue{"track_raw_number", "raw_number", track.RawNumber},
		projectedValue{"comment", "comment", tf.Comment},
	); err != nil {
		return out, err
	}
	for _, v := range []struct {
		name   string
		local  []string
		parent []string
	}{{"genres", tf.Genres, rf.Genres}, {"composers", tf.Composers, rf.Composers}} {
		field, err := projectTrackList(to, ro, v.name, v.local, v.parent)
		if err != nil {
			return out, err
		}
		out.Fields = append(out.Fields, field)
	}
	localCredits, err := queryCreditHistory(ctx, tx, "track_artist_credit", "track_id", " AND ended_at IS NULL ORDER BY position", track.ID)
	if err != nil {
		return out, err
	}
	var parentCredits []CreditHistory
	if to.mode("credits") == "inherit" {
		parentCredits = releaseCredits
	}
	creditField, err := projectTrackCredits(to, ro, localCredits, parentCredits)
	if err != nil {
		return out, err
	}
	out.Fields = append(out.Fields, creditField)
	return out, nil
}

// 生效读取及批量预览共享同一固定继承规则。
func projectTrackList(track, release effectiveOwner, field string, local, parent []string) (EffectiveField, error) {
	v, err := track.field(field, field, local, false)
	if err != nil {
		return v, err
	}
	inherit := track.mode(field) == "inherit" || field == "genres" && track.mode(field) == "default" && local == nil
	if !inherit {
		return v, nil
	}
	p, err := release.field(field, field, parent, true)
	if err != nil {
		return p, err
	}
	p.Managed, p.Mode = v.Managed, v.Mode
	return p, nil
}
