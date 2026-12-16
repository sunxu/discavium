package archive

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 归一化仅覆盖已确认的六类。未知主/附加类型、冲突类型不推断为正式录音室专辑。
func catalogScopeType(g musicbrainz.CatalogReleaseGroup) string {
	if g.PrimaryType == nil || g.SecondaryTypes == nil {
		return ""
	}
	primary := *g.PrimaryType
	if primary != "Album" && primary != "EP" && primary != "Single" && primary != "Broadcast" && primary != "Other" {
		return ""
	}
	live, comp, other := false, false, false
	for _, v := range g.SecondaryTypes {
		switch v {
		case "Live":
			live = true
		case "Compilation":
			comp = true
		case "Audio drama", "Audiobook", "Demo", "DJ-mix", "Field recording", "Interview", "Mixtape/Street", "Remix", "Soundtrack", "Spokenword":
			other = true
		default:
			return ""
		}
	}
	if live && comp {
		return ""
	}
	if live {
		return "live"
	}
	if comp {
		return "compilation"
	}
	if other {
		return "other"
	}
	switch primary {
	case "Album":
		return "studio"
	case "EP":
		return "ep"
	case "Single":
		return "single"
	default:
		return "other"
	}
}

func datePosition(raw string, today time.Time) string {
	var layout string
	switch len(raw) {
	case 4:
		layout = "2006"
	case 7:
		layout = "2006-01"
	case 10:
		layout = "2006-01-02"
	default:
		return "unknown"
	}
	start, err := time.ParseInLocation(layout, raw, today.Location())
	if err != nil || start.Year() < 1 {
		return "unknown"
	}
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	if start.After(day) {
		return "future"
	}
	var last time.Time
	switch len(raw) {
	case 4:
		last = start.AddDate(1, 0, -1)
	case 7:
		last = start.AddDate(0, 1, -1)
	default:
		last = start
	}
	if last.After(day) {
		return "unknown"
	}
	return "released"
}

func typeInScope(mask int, typ string) bool {
	for i, v := range collectionScopeTypes {
		if v == typ {
			return mask&(1<<i) != 0
		}
	}
	return false
}

type CollectionScopeChange struct {
	Mode      string    `json:"mode"` // edit_profile / switch_profile / set_dynamic / set_paused / set_exception
	ProfileID int64     `json:"profile_id,omitempty"`
	Name      string    `json:"name,omitempty"`
	Types     *[]string `json:"types,omitempty"`
	ArtistIDs []int64   `json:"artist_ids,omitempty"`
	Enabled   *bool     `json:"enabled,omitempty"`
	GroupID   int64     `json:"group_id,omitempty"`
}

type ScopeArtistImpact struct {
	ArtistID       int64    `json:"artist_id"`
	Name           string   `json:"name"`
	MusicBrainzID  string   `json:"musicbrainz_id,omitempty"`
	BeforeProfile  string   `json:"before_profile"`
	AfterProfile   string   `json:"after_profile"`
	BeforeTypes    []string `json:"before_types"`
	AfterTypes     []string `json:"after_types"`
	BeforeReleased *int     `json:"before_released"`
	AfterReleased  *int     `json:"after_released"`
	BeforeUnknown  int      `json:"before_unknown"`
	AfterUnknown   int      `json:"after_unknown"`
	BeforeDynamic  bool     `json:"before_dynamic"`
	AfterDynamic   bool     `json:"after_dynamic"`
	BeforePaused   bool     `json:"before_paused"`
	AfterPaused    bool     `json:"after_paused"`
	AddedSources   int      `json:"added_sources"`
	RemovedSources int      `json:"removed_sources"`
}

type ScopeSourceChange struct {
	ArtistID int64  `json:"artist_id"`
	GroupID  int64  `json:"group_id"`
	Title    string `json:"title"`
	Active   bool   `json:"active"`
}
type CollectionScopePreview struct {
	Change             CollectionScopeChange `json:"change"`
	Artists            []ScopeArtistImpact   `json:"artists"`
	AddedSources       int                   `json:"added_sources"`
	RemovedSources     int                   `json:"removed_sources"`
	AddedTargets       int                   `json:"added_targets"`
	RemovedTargets     int                   `json:"removed_targets"`
	UnknownDirectories int                   `json:"unknown_directories"`
	SourceChanges      []ScopeSourceChange   `json:"source_changes"`
	EvidenceKey        string                `json:"evidence_key"`
}

type scopeArtist struct {
	ID, ProfileID, Snapshot int64
	Name, ProfileName, MBID string
	Mask                    int
	Dynamic, Paused         bool
}
type scopeGroup struct {
	ArtistID, GroupID, Snapshot int64
	Title, Raw, OfficialAt      string
	Suspected, Excepted         bool
	Mask                        int
	Dynamic, Paused             bool
}

func (r scopeGroup) classification() (typ, date string) {
	var g musicbrainz.CatalogReleaseGroup
	if json.Unmarshal([]byte(r.Raw), &g) != nil {
		return "", ""
	}
	date = ""
	if g.FirstReleaseDate != nil {
		date = *g.FirstReleaseDate
	}
	return catalogScopeType(g), date
}
func (r scopeGroup) included(mask int) bool {
	typ, _ := r.classification()
	return r.OfficialAt != "" && typeInScope(mask, typ)
}
func (r scopeGroup) active(mask int, dynamic, paused, excepted bool) bool {
	return dynamic && !paused && !excepted && r.included(mask)
}

func scopeIDJSON(ids []int64) string { raw, _ := json.Marshal(ids); return string(raw) }
func normalizeScopeChange(in CollectionScopeChange) (CollectionScopeChange, error) {
	in.Name = strings.TrimSpace(in.Name)
	if len(in.ArtistIDs) > 10000 {
		return in, ErrInvalidReleaseData
	}
	in.ArtistIDs = slices.Clone(in.ArtistIDs)
	slices.Sort(in.ArtistIDs)
	for i, id := range in.ArtistIDs {
		if id <= 0 || i > 0 && id == in.ArtistIDs[i-1] {
			return in, ErrInvalidReleaseData
		}
	}
	switch in.Mode {
	case "edit_profile":
		if in.ProfileID <= 0 || !validReleaseText(in.Name) || in.Types == nil || len(in.ArtistIDs) != 0 || in.Enabled != nil || in.GroupID != 0 {
			return in, ErrInvalidReleaseData
		}
		mask, err := collectionScopeMask(*in.Types)
		if err != nil {
			return in, err
		}
		types := collectionScopeNames(mask)
		in.Types = &types
	case "switch_profile":
		if in.ProfileID <= 0 || len(in.ArtistIDs) == 0 || in.Name != "" || in.Types != nil || in.Enabled != nil || in.GroupID != 0 {
			return in, ErrInvalidReleaseData
		}
	case "set_dynamic", "set_paused":
		if in.ProfileID != 0 || len(in.ArtistIDs) == 0 || in.Name != "" || in.Types != nil || in.Enabled == nil || in.GroupID != 0 {
			return in, ErrInvalidReleaseData
		}
	case "set_exception":
		if in.ProfileID != 0 || len(in.ArtistIDs) != 1 || in.Name != "" || in.Types != nil || in.Enabled == nil || in.GroupID <= 0 {
			return in, ErrInvalidReleaseData
		}
	default:
		return in, ErrInvalidReleaseData
	}
	return in, nil
}

func readScopeArtists(ctx context.Context, tx *sql.Tx, in CollectionScopeChange) ([]scopeArtist, error) {
	query := `SELECT a.id,a.name,m.profile_id,p.name,p.type_mask,m.dynamic_enabled,m.paused,
 coalesce((SELECT max(id) FROM artist_directory_snapshot WHERE artist_id=a.id),0),
 coalesce((SELECT CASE WHEN count(*)=1 THEN min(external_id) ELSE '' END FROM external_identity WHERE artist_id=a.id AND namespace='musicbrainz' AND object_type='artist' AND ended_at IS NULL),'')
 FROM artist a JOIN artist_management m ON m.artist_id=a.id JOIN collection_scope_profile p ON p.id=m.profile_id WHERE `
	var arg any = scopeIDJSON(in.ArtistIDs)
	if in.Mode == "edit_profile" {
		query += "m.profile_id=?"
		arg = in.ProfileID
	} else {
		query += "a.id IN(SELECT value FROM json_each(?))"
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY a.id", arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []scopeArtist{}
	for rows.Next() {
		var a scopeArtist
		if err = rows.Scan(&a.ID, &a.Name, &a.ProfileID, &a.ProfileName, &a.Mask, &a.Dynamic, &a.Paused, &a.Snapshot, &a.MBID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if in.Mode != "edit_profile" && len(out) != len(in.ArtistIDs) {
		return nil, sql.ErrNoRows
	}
	return out, nil
}

const scopeGroupSelect = `SELECT ac.artist_id,ac.group_id,ac.observed_snapshot_id,g.title,ac.source_json,coalesce(ac.official_evidence_at,''),ac.suspected_missing,
 EXISTS(SELECT 1 FROM artist_scope_exception e WHERE e.artist_id=ac.artist_id AND e.group_id=ac.group_id),p.type_mask,m.dynamic_enabled,m.paused
 FROM artist_catalog_group ac JOIN release_group g ON g.id=ac.group_id JOIN artist_management m ON m.artist_id=ac.artist_id JOIN collection_scope_profile p ON p.id=m.profile_id`

func readScopeGroups(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]scopeGroup, error) {
	rows, err := tx.QueryContext(ctx, scopeGroupSelect+" WHERE "+where+" ORDER BY ac.artist_id,ac.group_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []scopeGroup{}
	for rows.Next() {
		var r scopeGroup
		if err = rows.Scan(&r.ArtistID, &r.GroupID, &r.Snapshot, &r.Title, &r.Raw, &r.OfficialAt, &r.Suspected, &r.Excepted, &r.Mask, &r.Dynamic, &r.Paused); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func collectionScopePreviewTx(ctx context.Context, tx *sql.Tx, input CollectionScopeChange, today time.Time) (CollectionScopePreview, error) {
	in, err := normalizeScopeChange(input)
	out := CollectionScopePreview{Change: in, Artists: []ScopeArtistImpact{}, SourceChanges: []ScopeSourceChange{}}
	if err != nil {
		return out, err
	}
	var profileName string
	var profileMask int
	if in.ProfileID != 0 {
		if err = tx.QueryRowContext(ctx, "SELECT name,type_mask FROM collection_scope_profile WHERE id=?", in.ProfileID).Scan(&profileName, &profileMask); err != nil {
			return out, err
		}
		if in.Mode == "edit_profile" {
			var duplicate bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM collection_scope_profile WHERE id<>? AND discavium_release_text(name)=discavium_release_text(?))", in.ProfileID, in.Name).Scan(&duplicate); err != nil {
				return out, err
			}
			if duplicate {
				return out, ErrInvalidReleaseData
			}
		}
	}
	artists, err := readScopeArtists(ctx, tx, in)
	if err != nil {
		return out, err
	}
	ids := make([]int64, len(artists))
	for i, a := range artists {
		ids[i] = a.ID
	}
	groups, err := readScopeGroups(ctx, tx, "ac.artist_id IN(SELECT value FROM json_each(?))", scopeIDJSON(ids))
	if err != nil {
		return out, err
	}
	byArtist := map[int64][]scopeGroup{}
	for _, r := range groups {
		byArtist[r.ArtistID] = append(byArtist[r.ArtistID], r)
	}
	beforeGroups, afterGroups, changedGroups := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	exceptionFound := false
	for _, a := range artists {
		newMask, newName, newDynamic, newPaused := a.Mask, a.ProfileName, a.Dynamic, a.Paused
		switch in.Mode {
		case "edit_profile":
			newMask, _ = collectionScopeMask(*in.Types)
			newName = in.Name
		case "switch_profile":
			newMask = profileMask
			newName = profileName
		case "set_dynamic":
			newDynamic = *in.Enabled
		case "set_paused":
			newPaused = *in.Enabled
		}
		impact := ScopeArtistImpact{ArtistID: a.ID, Name: a.Name, MusicBrainzID: a.MBID, BeforeProfile: a.ProfileName, AfterProfile: newName, BeforeTypes: collectionScopeNames(a.Mask), AfterTypes: collectionScopeNames(newMask), BeforeDynamic: a.Dynamic, AfterDynamic: newDynamic, BeforePaused: a.Paused, AfterPaused: newPaused}
		if a.Snapshot == 0 {
			out.UnknownDirectories++
		} else {
			impact.BeforeReleased = new(int)
			impact.AfterReleased = new(int)
		}
		for _, r := range byArtist[a.ID] {
			typ, date := r.classification()
			position := datePosition(date, today)
			unknownBefore := a.Mask != 0 && (typ == "" || typeInScope(a.Mask, typ) && (r.OfficialAt == "" || position == "unknown"))
			unknownAfter := newMask != 0 && (typ == "" || typeInScope(newMask, typ) && (r.OfficialAt == "" || position == "unknown"))
			if unknownBefore {
				impact.BeforeUnknown++
			}
			if unknownAfter {
				impact.AfterUnknown++
			}
			if impact.BeforeReleased != nil && r.included(a.Mask) && position == "released" {
				*impact.BeforeReleased++
			}
			if impact.AfterReleased != nil && r.included(newMask) && position == "released" {
				*impact.AfterReleased++
			}
			excepted := r.Excepted
			if in.Mode == "set_exception" && r.GroupID == in.GroupID {
				excepted = *in.Enabled
				exceptionFound = true
			}
			oldActive, newActive := r.active(a.Mask, a.Dynamic, a.Paused, r.Excepted), r.active(newMask, newDynamic, newPaused, excepted)
			if oldActive {
				beforeGroups[r.GroupID] = true
			}
			if newActive {
				afterGroups[r.GroupID] = true
			}
			if newActive != oldActive {
				changedGroups[r.GroupID] = true
				out.SourceChanges = append(out.SourceChanges, ScopeSourceChange{a.ID, r.GroupID, r.Title, newActive})
				if newActive {
					impact.AddedSources++
					out.AddedSources++
				} else {
					impact.RemovedSources++
					out.RemovedSources++
				}
			}
		}
		out.Artists = append(out.Artists, impact)
	}
	if in.Mode == "set_exception" && !exceptionFound {
		return out, ErrInvalidReleaseData
	}
	changeIDs := []int64{}
	for id := range changedGroups {
		changeIDs = append(changeIDs, id)
	}
	slices.Sort(changeIDs)
	// 未受操作影响的共同署名及手动来源也属于去重依赖。
	others, err := readScopeGroups(ctx, tx, "ac.group_id IN(SELECT value FROM json_each(?)) AND ac.artist_id NOT IN(SELECT value FROM json_each(?))", scopeIDJSON(changeIDs), scopeIDJSON(ids))
	if err != nil {
		return out, err
	}
	for _, r := range others {
		if r.active(r.Mask, r.Dynamic, r.Paused, r.Excepted) {
			beforeGroups[r.GroupID] = true
			afterGroups[r.GroupID] = true
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT group_id FROM collection_manual_target WHERE active=1 AND group_id IN(SELECT value FROM json_each(?)) ORDER BY group_id", scopeIDJSON(changeIDs))
	if err != nil {
		return out, err
	}
	manual := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		manual = append(manual, id)
		beforeGroups[id] = true
		afterGroups[id] = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	for _, id := range changeIDs {
		if beforeGroups[id] && !afterGroups[id] {
			out.RemovedTargets++
		}
		if !beforeGroups[id] && afterGroups[id] {
			out.AddedTargets++
		}
	}
	// 原始依赖、对象集合、日历边界及结果均进入冻结摘要，而不仅是数量。
	key, err := intentDigest(struct {
		Preview        CollectionScopePreview
		Artists        []scopeArtist
		Groups, Others []scopeGroup
		Manual         []int64
		ProfileName    string
		ProfileMask    int
		Date           string
	}{out, artists, groups, others, manual, profileName, profileMask, today.Format("2006-01-02")})
	out.EvidenceKey = key
	return out, err
}

func intentDigest(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

func (s *Store) PreviewCollectionScopeChange(ctx context.Context, in CollectionScopeChange) (CollectionScopePreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CollectionScopePreview{}, err
	}
	defer tx.Rollback()
	out, err := collectionScopePreviewTx(ctx, tx, in, time.Now())
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) ConfirmCollectionScopeChange(ctx context.Context, in CollectionScopeChange, token, requestKey string) (CollectionScopePreview, error) {
	normalized, err := normalizeScopeChange(in)
	if err != nil || !validBatchKey(requestKey) || len(token) != 64 {
		return CollectionScopePreview{}, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return CollectionScopePreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CollectionScopePreview{}, err
	}
	defer tx.Rollback()
	var priorOperation, priorToken, priorRequest, priorResult string
	err = tx.QueryRowContext(ctx, "SELECT operation,evidence_key,request_json,result_json FROM collection_intent_receipt WHERE request_key=?", requestKey).Scan(&priorOperation, &priorToken, &priorRequest, &priorResult)
	if err == nil {
		var out CollectionScopePreview
		if priorOperation != "scope" || priorToken != token || priorRequest != string(raw) {
			return out, ErrReleaseConflict
		}
		if err = json.Unmarshal([]byte(priorResult), &out); err != nil {
			return out, err
		}
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CollectionScopePreview{}, err
	}
	out, err := collectionScopePreviewTx(ctx, tx, normalized, time.Now())
	if err != nil {
		return out, err
	}
	if out.EvidenceKey != token {
		return out, ErrReleaseConflict
	}
	switch normalized.Mode {
	case "edit_profile":
		mask, _ := collectionScopeMask(*normalized.Types)
		_, err = tx.ExecContext(ctx, "UPDATE collection_scope_profile SET name=?,type_mask=? WHERE id=?", normalized.Name, mask, normalized.ProfileID)
	case "switch_profile":
		_, err = tx.ExecContext(ctx, "UPDATE artist_management SET profile_id=? WHERE artist_id IN(SELECT value FROM json_each(?))", normalized.ProfileID, scopeIDJSON(normalized.ArtistIDs))
	case "set_dynamic", "set_paused":
		column := "dynamic_enabled"
		if normalized.Mode == "set_paused" {
			column = "paused"
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf("UPDATE artist_management SET %s=? WHERE artist_id IN(SELECT value FROM json_each(?))", column), *normalized.Enabled, scopeIDJSON(normalized.ArtistIDs))
	case "set_exception":
		if *normalized.Enabled {
			_, err = tx.ExecContext(ctx, "INSERT INTO artist_scope_exception(artist_id,group_id) VALUES(?,?) ON CONFLICT DO NOTHING", normalized.ArtistIDs[0], normalized.GroupID)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM artist_scope_exception WHERE artist_id=? AND group_id=?", normalized.ArtistIDs[0], normalized.GroupID)
		}
	}
	if err != nil {
		return out, err
	}
	result, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collection_intent_receipt(request_key,evidence_key,operation,request_json,result_json,confirmed_at) VALUES(?,?,'scope',?,?,?)", requestKey, token, string(raw), string(result), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
