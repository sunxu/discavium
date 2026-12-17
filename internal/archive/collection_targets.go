package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A group wish and a specific edition wish are different keys. Neither is a collection fact.
type CollectionTarget struct {
	Key             string          `json:"key"`
	Kind            string          `json:"kind"`
	ID              int64           `json:"id"`
	Title           string          `json:"title"`
	ArtistIDs       []int64         `json:"artist_ids"`
	Artists         []string        `json:"artists"`
	Date            string          `json:"date"`
	Edition         *string         `json:"edition,omitempty"`
	Label           *string         `json:"label,omitempty"`
	CatalogNumber   *string         `json:"catalog_number,omitempty"`
	Region          json.RawMessage `json:"region,omitempty"`
	Medium          json.RawMessage `json:"medium,omitempty"`
	Manual          bool            `json:"manual"`
	DynamicSources  []TargetSource  `json:"dynamic_sources"`
	CollectionState string          `json:"collection_state"`
	ReviewEvidence  int64           `json:"review_evidence"`
	Status          string          `json:"status"`
}
type TargetSource struct {
	ArtistID    int64  `json:"artist_id"`
	Name        string `json:"name"`
	ProfileID   int64  `json:"profile_id"`
	ProfileName string `json:"profile_name"`
}
type ManualTargetChange struct {
	Keys   []string `json:"keys"`
	Enable *bool    `json:"enable"`
}
type ManualTargetItem struct {
	Target      CollectionTarget `json:"target"`
	Disposition string           `json:"disposition"`
}
type ManualTargetPreview struct {
	Change      ManualTargetChange `json:"change"`
	Items       []ManualTargetItem `json:"items"`
	EvidenceKey string             `json:"evidence_key"`
}
type CollectionTargetList struct {
	Items              []CollectionTarget `json:"items"`
	Total              int                `json:"total"`
	Counts             map[string]int     `json:"counts"`
	UnknownDirectories int                `json:"unknown_directories"`
}
type CollectionTargetHistory struct {
	At       string `json:"at"`
	Source   string `json:"source"`
	ArtistID int64  `json:"artist_id,omitempty"`
	Active   bool   `json:"active"`
}

func targetKey(key string) (string, int64, error) {
	kind, raw, ok := strings.Cut(key, ":")
	id, err := strconv.ParseInt(raw, 10, 64)
	if !ok || err != nil || id <= 0 || (kind != "g" && kind != "r") || strconv.FormatInt(id, 10) != raw {
		return "", 0, ErrInvalidReleaseData
	}
	return kind, id, nil
}
func collectionStateRank(v string) int {
	switch v {
	case "complete":
		return 5
	case "held_unknown":
		return 4
	case "partial":
		return 3
	case "needs_review":
		return 2
	default:
		return 1
	}
}
func groupCollectionState(ctx context.Context, tx *sql.Tx, id int64) (string, int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM release WHERE group_id=? ORDER BY id", id)
	if err != nil {
		return "", 0, err
	}
	ids := []int64{}
	for rows.Next() {
		var n int64
		if err = rows.Scan(&n); err != nil {
			rows.Close()
			return "", 0, err
		}
		ids = append(ids, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "", 0, err
	}
	state := "not_held"
	var pending int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM collection_group_candidate_current WHERE group_id=? AND state='pending'", id).Scan(&pending); err != nil {
		return "", 0, err
	}
	if pending > 0 {
		state = "needs_review"
	}
	for _, n := range ids {
		v, e := readReleaseCollectionState(ctx, tx, n)
		if e != nil {
			return "", 0, e
		}
		pending += v.ReviewEvidence
		if collectionStateRank(v.State) > collectionStateRank(state) {
			state = v.State
		}
	}
	return state, pending, nil
}
func targetStatus(v CollectionTarget, today time.Time) string {
	if !v.Manual && len(v.DynamicSources) == 0 {
		return "cancelled"
	}
	if v.CollectionState == "complete" {
		return "achieved"
	}
	if v.ReviewEvidence > 0 || v.CollectionState == "needs_review" || v.CollectionState == "held_unknown" {
		return "review"
	}
	switch datePosition(v.Date, today) {
	case "future":
		return "waiting"
	case "unknown":
		return "review"
	default:
		return "wanted"
	}
}
func readCollectionTarget(ctx context.Context, tx *sql.Tx, key string, today time.Time) (CollectionTarget, error) {
	kind, id, err := targetKey(key)
	v := CollectionTarget{Key: key, Kind: kind, ID: id, ArtistIDs: []int64{}, Artists: []string{}, DynamicSources: []TargetSource{}}
	if err != nil {
		return v, err
	}
	if kind == "g" {
		if err = tx.QueryRowContext(ctx, "SELECT title FROM release_group WHERE id=?", id).Scan(&v.Title); err != nil {
			return v, err
		}
		groups, e := readScopeGroups(ctx, tx, "ac.group_id=?", id)
		if e != nil {
			return v, e
		}
		var date string
		conflict := false
		for _, g := range groups {
			_, d := g.classification()
			if d != "" {
				if date != "" && date != d {
					conflict = true
				}
				date = d
			}
			if !g.active(g.Mask, g.Dynamic, g.Paused, g.Excepted) {
				continue
			}
			var src TargetSource
			src.ArtistID = g.ArtistID
			if err = tx.QueryRowContext(ctx, "SELECT a.name,p.id,p.name FROM artist a JOIN artist_management m ON m.artist_id=a.id JOIN collection_scope_profile p ON p.id=m.profile_id WHERE a.id=?", g.ArtistID).Scan(&src.Name, &src.ProfileID, &src.ProfileName); err != nil {
				return v, err
			}
			v.DynamicSources = append(v.DynamicSources, src)
		}
		if !conflict {
			v.Date = date
		}
		v.CollectionState, v.ReviewEvidence, err = groupCollectionState(ctx, tx, id)
		if err != nil {
			return v, err
		}
	} else {
		r, e := readRelease(ctx, tx, id)
		if e != nil {
			return v, e
		}
		v.Title, v.Edition, v.Label, v.CatalogNumber = r.Title, r.Edition, r.Label, r.CatalogNumber
		if r.Date != nil {
			v.Date = *r.Date
		}
		state, e := readReleaseCollectionState(ctx, tx, id)
		if e != nil {
			return v, e
		}
		v.CollectionState, v.ReviewEvidence = state.State, state.ReviewEvidence
		m, e := readEffectiveMetadata(ctx, tx, "release", id)
		if e != nil {
			return v, e
		}
		for _, f := range m.Fields {
			switch f.Field {
			case "region":
				v.Region = f.Value
			case "medium":
				v.Medium = f.Value
			}
		}
	}
	var credits string
	if kind == "g" {
		credits = `SELECT DISTINCT a.id,a.name FROM artist a WHERE a.id IN(SELECT artist_id FROM artist_catalog_group WHERE group_id=? UNION SELECT c.artist_id FROM release_artist_credit c JOIN release r ON r.id=c.release_id WHERE r.group_id=? AND c.ended_at IS NULL) ORDER BY a.id`
	} else {
		credits = `SELECT a.id,c.credited_name FROM release_artist_credit c JOIN artist a ON a.id=c.artist_id WHERE c.release_id=? AND c.ended_at IS NULL ORDER BY c.position`
	}
	args := []any{id}
	if kind == "g" {
		args = append(args, id)
	}
	rows, e := tx.QueryContext(ctx, credits, args...)
	if e != nil {
		return v, e
	}
	for rows.Next() {
		var n int64
		var name string
		if err = rows.Scan(&n, &name); err != nil {
			rows.Close()
			return v, err
		}
		v.ArtistIDs = append(v.ArtistIDs, n)
		v.Artists = append(v.Artists, name)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return v, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM collection_manual_target WHERE target_key=? AND active=1)", key).Scan(&v.Manual); err != nil {
		return v, err
	}
	v.Status = targetStatus(v, today)
	return v, nil
}
func (s *Store) CollectionTarget(ctx context.Context, key string) (CollectionTarget, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CollectionTarget{}, err
	}
	defer tx.Rollback()
	v, err := readCollectionTarget(ctx, tx, key, time.Now())
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}
func normalizeManualTarget(in ManualTargetChange) (ManualTargetChange, error) {
	if in.Enable == nil || len(in.Keys) == 0 || len(in.Keys) > 1000 {
		return in, ErrInvalidReleaseData
	}
	in.Keys = slices.Clone(in.Keys)
	slices.Sort(in.Keys)
	for i, key := range in.Keys {
		kind, _, err := targetKey(key)
		if err != nil || i > 0 && key == in.Keys[i-1] || *in.Enable && kind == "r" && len(in.Keys) != 1 {
			return in, ErrInvalidReleaseData
		}
	}
	return in, nil
}
func previewManualTarget(ctx context.Context, tx *sql.Tx, in ManualTargetChange) (ManualTargetPreview, error) {
	in, err := normalizeManualTarget(in)
	out := ManualTargetPreview{Change: in, Items: []ManualTargetItem{}}
	if err != nil {
		return out, err
	}
	for _, key := range in.Keys {
		v, e := readCollectionTarget(ctx, tx, key, time.Now())
		action := "unchanged"
		if errors.Is(e, sql.ErrNoRows) {
			action = "not_applicable"
		} else if e != nil {
			return out, e
		} else if v.Manual != *in.Enable {
			if *in.Enable {
				action = "add"
			} else {
				action = "remove"
			}
		}
		out.Items = append(out.Items, ManualTargetItem{v, action})
	}
	out.EvidenceKey, err = intentDigest(out)
	return out, err
}
func (s *Store) PreviewManualTargets(ctx context.Context, in ManualTargetChange) (ManualTargetPreview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ManualTargetPreview{}, err
	}
	defer tx.Rollback()
	v, err := previewManualTarget(ctx, tx, in)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}
func (s *Store) ConfirmManualTargets(ctx context.Context, in ManualTargetChange, token, requestKey string) (ManualTargetPreview, error) {
	in, err := normalizeManualTarget(in)
	if err != nil || !validBatchKey(requestKey) || len(token) != 64 {
		return ManualTargetPreview{}, ErrInvalidReleaseData
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return ManualTargetPreview{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ManualTargetPreview{}, err
	}
	defer tx.Rollback()
	var op, priorToken, priorRequest, priorResult string
	err = tx.QueryRowContext(ctx, "SELECT operation,evidence_key,request_json,result_json FROM collection_intent_receipt WHERE request_key=?", requestKey).Scan(&op, &priorToken, &priorRequest, &priorResult)
	if err == nil {
		var v ManualTargetPreview
		if op != "manual" || token != priorToken || string(raw) != priorRequest {
			return v, ErrReleaseConflict
		}
		err = json.Unmarshal([]byte(priorResult), &v)
		return v, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ManualTargetPreview{}, err
	}
	v, err := previewManualTarget(ctx, tx, in)
	if err != nil {
		return v, err
	}
	if v.EvidenceKey != token {
		return v, ErrReleaseConflict
	}
	for _, item := range v.Items {
		if item.Disposition != "add" && item.Disposition != "remove" {
			continue
		}
		var g, r any
		if item.Target.Kind == "g" {
			g = item.Target.ID
		} else {
			r = item.Target.ID
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO collection_manual_target(target_key,group_id,release_id,active) VALUES(?,?,?,?) ON CONFLICT(target_key) DO UPDATE SET active=excluded.active`, item.Target.Key, g, r, *in.Enable); err != nil {
			return v, err
		}
	}
	result, err := json.Marshal(v)
	if err != nil {
		return v, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO collection_intent_receipt(request_key,evidence_key,operation,request_json,result_json,confirmed_at) VALUES(?,?,'manual',?,?,?)", requestKey, token, string(raw), string(result), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return v, err
	}
	return v, tx.Commit()
}
func (s *Store) CollectionTargets(ctx context.Context, filter, query string, artistID int64, offset, limit int) (CollectionTargetList, error) {
	out := CollectionTargetList{Items: []CollectionTarget{}, Counts: map[string]int{"wanted": 0, "review": 0, "waiting": 0, "achieved": 0, "cancelled": 0}}
	if offset < 0 || limit < 1 || limit > 200 || artistID < 0 || filter != "" && !slices.Contains([]string{"pending", "wanted", "review", "waiting", "achieved", "cancelled", "all"}, filter) {
		return out, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readCollectionTargets(ctx, tx, filter, query, "", artistID, offset, limit)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) FilteredCollectionTargets(ctx context.Context, filter, query, source string, artistID int64, offset, limit int) (CollectionTargetList, error) {
	if source != "" && source != "manual" && source != "dynamic" {
		return CollectionTargetList{}, ErrInvalidReleaseData
	}
	if offset < 0 || limit < 1 || limit > 200 || artistID < 0 || filter != "" && !slices.Contains([]string{"pending", "wanted", "review", "waiting", "achieved", "cancelled", "all"}, filter) {
		return CollectionTargetList{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CollectionTargetList{}, err
	}
	defer tx.Rollback()
	out, err := readCollectionTargets(ctx, tx, filter, query, source, artistID, offset, limit)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readCollectionTargets(ctx context.Context, tx *sql.Tx, filter, query, source string, artistID int64, offset, limit int) (CollectionTargetList, error) {
	out := CollectionTargetList{Items: []CollectionTarget{}, Counts: map[string]int{"wanted": 0, "review": 0, "waiting": 0, "achieved": 0, "cancelled": 0}}
	keys := map[string]bool{}
	statement := `WITH keys AS (SELECT target_key FROM collection_manual_target UNION SELECT 'g:'||json_extract(j.value,'$.group_id') FROM collection_intent_receipt r,json_each(r.result_json,'$.source_changes') j WHERE r.operation='scope' UNION SELECT 'g:'||group_id FROM collection_directory_source_event) SELECT target_key FROM keys`
	args := []any{}
	if artistID > 0 {
		statement += ` WHERE target_key IN (SELECT 'g:'||group_id FROM artist_catalog_group WHERE artist_id=?
		 UNION SELECT 'g:'||r.group_id FROM release_artist_credit c JOIN release r ON r.id=c.release_id WHERE c.artist_id=? AND c.ended_at IS NULL AND r.group_id IS NOT NULL
		 UNION SELECT 'r:'||release_id FROM release_artist_credit WHERE artist_id=? AND ended_at IS NULL)`
		args = append(args, artistID, artistID, artistID)
	}
	rows, err := tx.QueryContext(ctx, statement, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return out, err
		}
		keys[key] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	where := "m.dynamic_enabled=1 AND m.paused=0"
	args = nil
	if artistID > 0 {
		where += ` AND ac.group_id IN (SELECT group_id FROM artist_catalog_group WHERE artist_id=? UNION SELECT r.group_id FROM release_artist_credit c JOIN release r ON r.id=c.release_id WHERE c.artist_id=? AND c.ended_at IS NULL AND r.group_id IS NOT NULL)`
		args = append(args, artistID, artistID)
	}
	groups, err := readScopeGroups(ctx, tx, where, args...)
	if err != nil {
		return out, err
	}
	for _, g := range groups {
		if g.active(g.Mask, g.Dynamic, g.Paused, g.Excepted) {
			keys[fmt.Sprintf("g:%d", g.GroupID)] = true
		}
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM artist_management m WHERE m.dynamic_enabled=1 AND m.paused=0 AND (?=0 OR m.artist_id=?) AND NOT EXISTS(SELECT 1 FROM artist_directory_snapshot d WHERE d.artist_id=m.artist_id)`, artistID, artistID).Scan(&out.UnknownDirectories); err != nil {
		return out, err
	}
	all := []CollectionTarget{}
	q := releaseComparisonText(strings.TrimSpace(query))
	today := time.Now()
	for key := range keys {
		v, e := readCollectionTarget(ctx, tx, key, today)
		if errors.Is(e, sql.ErrNoRows) {
			continue
		}
		if e != nil {
			return out, e
		}
		if artistID > 0 && !slices.Contains(v.ArtistIDs, artistID) {
			continue
		}
		if q != "" && !strings.Contains(releaseComparisonText(v.Title+" "+strings.Join(v.Artists, " ")), q) {
			continue
		}
		if source == "manual" && !v.Manual {
			continue
		}
		if source == "dynamic" && len(v.DynamicSources) == 0 {
			var historical bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM collection_intent_receipt r,json_each(r.result_json,'$.source_changes') j WHERE r.operation='scope' AND json_extract(j.value,'$.group_id')=? AND ?='g' UNION SELECT 1 FROM collection_directory_source_event WHERE group_id=? AND ?='g')`, v.ID, v.Kind, v.ID, v.Kind).Scan(&historical); err != nil {
				return out, err
			}
			if !historical {
				continue
			}
		}
		out.Counts[v.Status]++
		if filter == "all" || filter == v.Status || (filter == "" || filter == "pending") && (v.Status == "wanted" || v.Status == "review") {
			all = append(all, v)
		}
	}
	slices.SortFunc(all, func(a, b CollectionTarget) int {
		if c := strings.Compare(releaseComparisonText(a.Title), releaseComparisonText(b.Title)); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	out.Total = len(all)
	if offset < len(all) {
		out.Items = all[offset:min(len(all), offset+limit)]
	}
	return out, nil
}
func (s *Store) CollectionTargetHistory(ctx context.Context, key string) ([]CollectionTargetHistory, error) {
	kind, id, err := targetKey(key)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.confirmed_at,'manual',0,json_extract(r.request_json,'$.enable') FROM collection_intent_receipt r,json_each(r.result_json,'$.items') j WHERE r.operation='manual' AND json_extract(j.value,'$.target.key')=? AND json_extract(j.value,'$.disposition') IN('add','remove')
 UNION ALL SELECT r.confirmed_at,'dynamic',json_extract(j.value,'$.artist_id'),json_extract(j.value,'$.active') FROM collection_intent_receipt r,json_each(r.result_json,'$.source_changes') j WHERE r.operation='scope' AND ?='g' AND json_extract(j.value,'$.group_id')=? UNION ALL SELECT d.confirmed_at,'dynamic',e.artist_id,e.active FROM collection_directory_source_event e JOIN artist_directory_snapshot d ON d.id=e.snapshot_id WHERE ?='g' AND e.group_id=? ORDER BY 1 DESC`, key, kind, id, kind, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CollectionTargetHistory{}
	for rows.Next() {
		var v CollectionTargetHistory
		if err = rows.Scan(&v.At, &v.Source, &v.ArtistID, &v.Active); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
