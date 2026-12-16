package archive

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Scope denominator and each clickable filter depend on the same computed row set.
type ArtistWorkspaceItem struct {
	Key              string `json:"key"`
	Kind             string `json:"kind"`
	ID               int64  `json:"id"`
	Title            string `json:"title"`
	Date             string `json:"date"`
	DateState        string `json:"date_state"`
	ScopeType        string `json:"scope_type"`
	ScopeState       string `json:"scope_state"`
	State            string `json:"state"`
	ReviewEvidence   int64  `json:"review_evidence"`
	LocalHeld        bool   `json:"local_held"`
	Catalog          bool   `json:"catalog"`
	SuspectedMissing bool   `json:"suspected_missing"`
	Excepted         bool   `json:"excepted"`
	Dynamic          bool   `json:"dynamic"`
	OfficialAt       string `json:"official_at,omitempty"`
}
type ArtistWorkspaceResult struct {
	Known       bool                  `json:"known"`
	Denominator *int                  `json:"denominator"`
	Counts      map[string]int        `json:"counts"`
	Items       []ArtistWorkspaceItem `json:"items"`
	Total       int                   `json:"total"`
}

func (s *Store) ArtistWorkspace(ctx context.Context, artistID int64, filter, query string, offset, limit int) (ArtistWorkspaceResult, error) {
	if artistID <= 0 || offset < 0 || limit < 1 || limit > 200 || filter != "" && filter != "all" && !slices.Contains([]string{"complete", "partial", "held_unknown", "needs_review", "not_held", "unknown_date", "future", "outside", "local_held"}, filter) {
		return ArtistWorkspaceResult{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ArtistWorkspaceResult{}, err
	}
	defer tx.Rollback()
	out, err := readArtistWorkspace(ctx, tx, artistID, filter, query, offset, limit, true)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func readArtistWorkspace(ctx context.Context, tx *sql.Tx, artistID int64, filter, query string, offset, limit int, includeTargets bool) (ArtistWorkspaceResult, error) {
	out := ArtistWorkspaceResult{Counts: map[string]int{"complete": 0, "partial": 0, "held_unknown": 0, "needs_review": 0, "not_held": 0, "unknown_date": 0, "future": 0, "outside": 0, "local_held": 0, "pending": 0}, Items: []ArtistWorkspaceItem{}}
	var err error
	var exists int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM artist WHERE id=?", artistID).Scan(&exists); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM artist_directory_snapshot WHERE artist_id=?)", artistID).Scan(&out.Known); err != nil {
		return out, err
	}
	scopeRows, err := readScopeGroups(ctx, tx, "ac.artist_id=?", artistID)
	if err != nil {
		return out, err
	}
	today := time.Now()
	objects := map[string]ArtistWorkspaceItem{}
	for _, g := range scopeRows {
		key := fmt.Sprintf("g:%d", g.GroupID)
		typ, date := g.classification()
		row := ArtistWorkspaceItem{Key: key, Kind: "g", ID: g.GroupID, Title: g.Title, Date: date, DateState: datePosition(date, today), ScopeType: typ, ScopeState: "outside", Catalog: true, SuspectedMissing: g.Suspected, Excepted: g.Excepted, Dynamic: g.active(g.Mask, g.Dynamic, g.Paused, g.Excepted), OfficialAt: g.OfficialAt}
		if g.included(g.Mask) {
			row.ScopeState = "inside"
		} else if typ == "" || g.OfficialAt == "" {
			row.ScopeState = "unknown"
		}
		objects[key] = row
	}
	// Explicit local credit is an independent fact; local-only rows do not enter the known official denominator.
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT CASE WHEN r.group_id IS NULL THEN 'r' ELSE 'g' END,coalesce(r.group_id,r.id),coalesce(g.title,r.title),CASE WHEN r.group_id IS NULL THEN coalesce(r.release_date,'') ELSE '' END FROM release r LEFT JOIN release_group g ON g.id=r.group_id JOIN release_artist_credit c ON c.release_id=r.id WHERE c.artist_id=? AND c.ended_at IS NULL`, artistID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var row ArtistWorkspaceItem
		if err = rows.Scan(&row.Kind, &row.ID, &row.Title, &row.Date); err != nil {
			rows.Close()
			return out, err
		}
		row.Key = fmt.Sprintf("%s:%d", row.Kind, row.ID)
		if _, ok := objects[row.Key]; !ok {
			row.ScopeState = "unknown"
			row.DateState = datePosition(row.Date, today)
			objects[row.Key] = row
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	n := 0
	all := []ArtistWorkspaceItem{}
	for _, row := range objects {
		if row.Kind == "g" {
			row.State, row.ReviewEvidence, err = groupCollectionState(ctx, tx, row.ID)
			if err != nil {
				return out, err
			}
		} else {
			v, e := readReleaseCollectionState(ctx, tx, row.ID)
			if e != nil {
				return out, e
			}
			row.State, row.ReviewEvidence = v.State, v.ReviewEvidence
		}
		row.LocalHeld = collectionStateRank(row.State) >= 3
		categories := []string{}
		if row.LocalHeld {
			categories = append(categories, "local_held")
		}
		if row.ScopeState == "inside" {
			switch row.DateState {
			case "released":
				n++
				categories = append(categories, row.State)
			case "future":
				categories = append(categories, "future")
			default:
				categories = append(categories, "unknown_date")
			}
		} else {
			categories = append(categories, "outside")
		}
		for _, c := range categories {
			out.Counts[c]++
		}
		if (filter == "" || filter == "all" || slices.Contains(categories, filter)) && (query == "" || strings.Contains(releaseComparisonText(row.Title), releaseComparisonText(query))) {
			all = append(all, row)
		}
	}
	if out.Known {
		out.Denominator = &n
	}
	// Target counts use the same authoritative target projection and artist filter as the wishlist.
	if includeTargets {
		targets, err := readCollectionTargets(ctx, tx, "pending", "", "", artistID, 0, 1)
		if err != nil {
			return out, err
		}
		out.Counts["pending"] = targets.Total
	}
	slices.SortFunc(all, func(a, b ArtistWorkspaceItem) int {
		if v := strings.Compare(releaseComparisonText(a.Title), releaseComparisonText(b.Title)); v != 0 {
			return v
		}
		return strings.Compare(a.Key, b.Key)
	})
	out.Total = len(all)
	if offset < len(all) {
		out.Items = all[offset:min(len(all), offset+limit)]
	}
	return out, nil
}
