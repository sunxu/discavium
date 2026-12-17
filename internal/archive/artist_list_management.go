package archive

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode/utf8"
)

type ManagedArtistRow struct {
	CollectionArtist
	Denominator *int           `json:"denominator"`
	Counts      map[string]int `json:"counts"`
	HasGoal     bool           `json:"has_goal"`
}

// The list and workspace share their actual row projection. Filtering and
// sorting occur before cursor pagination, not on the current client page.
func (s *Store) ManagedArtistList(ctx context.Context, query, filter, sort string, after int64, limit int) ([]ManagedArtistRow, error) {
	if !validReleasePage(after, limit) || len(query) > 4096 || !utf8.ValidString(query) || strings.ContainsRune(query, 0) ||
		!slices.Contains([]string{"", "all", "held", "metadata", "goal", "pending", "not_updated"}, filter) ||
		!slices.Contains([]string{"", "name", "name_desc", "pending", "count"}, sort) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	baseSort := "name"
	if sort == "count" {
		baseSort = "count"
	}
	artists, err := readCollectionArtists(ctx, tx, query, baseSort, 0, -1)
	if err != nil {
		return nil, err
	}
	targets, err := readCollectionTargets(ctx, tx, "all", "", "", 0, 0, int(^uint(0)>>1))
	if err != nil {
		return nil, err
	}
	pending, goals := map[int64]int{}, map[int64]bool{}
	for _, t := range targets.Items {
		if t.Status == "cancelled" {
			continue
		}
		for _, id := range t.ArtistIDs {
			goals[id] = true
			if t.Status == "wanted" || t.Status == "review" {
				pending[id]++
			}
		}
	}
	out := []ManagedArtistRow{}
	for _, a := range artists {
		goal := goals[a.ID] || a.DynamicEnabled
		if filter == "goal" && !goal || filter == "pending" && pending[a.ID] == 0 || filter == "not_updated" && a.DirectoryFetchedAt != nil {
			continue
		}
		row := ManagedArtistRow{CollectionArtist: a, Counts: map[string]int{"pending": pending[a.ID]}, HasGoal: goal}
		if filter == "held" || filter == "metadata" {
			work, err := readArtistWorkspace(ctx, tx, a.ID, "all", "", 0, 0, false)
			if err != nil {
				return nil, err
			}
			if filter == "held" && work.Counts["local_held"] == 0 || filter == "metadata" && (work.Counts["local_held"] != 0 || work.Counts["needs_review"] != 0) {
				continue
			}
			row.Denominator, row.Counts = work.Denominator, work.Counts
			row.Counts["pending"] = pending[a.ID]
		}
		out = append(out, row)
	}
	// Base name order uses the explicitly adopted sort name. Stable ties preserve ID.
	if sort == "name_desc" {
		slices.Reverse(out)
	}
	if sort == "pending" {
		slices.SortStableFunc(out, func(a, b ManagedArtistRow) int { return b.Counts["pending"] - a.Counts["pending"] })
	}
	start := 0
	if after != 0 {
		i := slices.IndexFunc(out, func(a ManagedArtistRow) bool { return a.ID == after })
		if i < 0 {
			return []ManagedArtistRow{}, nil
		}
		start = i + 1
	}
	out = out[start:min(len(out), start+limit)]
	for i := range out {
		if filter == "held" || filter == "metadata" {
			continue
		}
		work, err := readArtistWorkspace(ctx, tx, out[i].ID, "all", "", 0, 0, false)
		if err != nil {
			return nil, err
		}
		out[i].Denominator, out[i].Counts = work.Denominator, work.Counts
		out[i].Counts["pending"] = pending[out[i].ID]
	}
	return out, tx.Commit()
}
