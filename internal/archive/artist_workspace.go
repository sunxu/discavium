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
	Key                 string   `json:"key"`
	Kind                string   `json:"kind"`
	ID                  int64    `json:"id"`
	Title               string   `json:"title"`
	Date                string   `json:"date"`
	DateState           string   `json:"date_state"`
	ScopeType           string   `json:"scope_type"`
	ScopeState          string   `json:"scope_state"`
	State               string   `json:"state"`
	ReviewEvidence      int64    `json:"review_evidence"`
	LocalHeld           bool     `json:"local_held"`
	Catalog             bool     `json:"catalog"`
	SuspectedMissing    bool     `json:"suspected_missing"`
	Excepted            bool     `json:"excepted"`
	Dynamic             bool     `json:"dynamic"`
	OfficialAt          string   `json:"official_at,omitempty"`
	RegisteredVersions  int64    `json:"registered_versions"`
	HeldVersions        int64    `json:"held_versions"`
	SourceLocations     int64    `json:"source_locations"`
	LastScanUnavailable int64    `json:"last_scan_unavailable"`
	LastScanObserved    int64    `json:"last_scan_observed"`
	Artists             []string `json:"artists"`
	TargetManual        bool     `json:"target_manual"`
	TargetStatus        string   `json:"target_status,omitempty"`
}
type ArtistWorkspaceResult struct {
	Known          bool                  `json:"known"`
	Denominator    *int                  `json:"denominator"`
	Counts         map[string]int        `json:"counts"`
	Items          []ArtistWorkspaceItem `json:"items"`
	Total          int                   `json:"total"`
	hasNonMetadata bool
}

type ArtistWorkspaceFilter struct{ State, Query, Scope, Type, Sort string }

func (s *Store) ArtistWorkspace(ctx context.Context, artistID int64, filter, query string, offset, limit int) (ArtistWorkspaceResult, error) {
	return s.FilteredArtistWorkspace(ctx, artistID, ArtistWorkspaceFilter{State: filter, Query: query}, offset, limit)
}
func (s *Store) FilteredArtistWorkspace(ctx context.Context, artistID int64, options ArtistWorkspaceFilter, offset, limit int) (ArtistWorkspaceResult, error) {
	filter, query := options.State, options.Query
	if !slices.Contains([]string{"", "all", "inside", "outside", "unknown"}, options.Scope) || !slices.Contains([]string{"", "all", "studio", "ep", "single", "live", "compilation", "other", "unknown"}, options.Type) || !slices.Contains([]string{"", "name", "date_asc", "date_desc"}, options.Sort) {
		return ArtistWorkspaceResult{}, ErrInvalidReleaseData
	}
	if artistID <= 0 || offset < 0 || limit < 1 || limit > 200 || filter != "" && filter != "all" && !slices.Contains([]string{"complete", "partial", "held_unknown", "needs_review", "not_held", "unknown_date", "future", "outside", "local_held"}, filter) {
		return ArtistWorkspaceResult{}, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ArtistWorkspaceResult{}, err
	}
	defer tx.Rollback()
	out, err := readArtistWorkspaceFiltered(ctx, tx, artistID, filter, query, offset, limit, true, options)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func readArtistWorkspace(ctx context.Context, tx *sql.Tx, artistID int64, filter, query string, offset, limit int, includeTargets bool) (ArtistWorkspaceResult, error) {
	return readArtistWorkspaceFiltered(ctx, tx, artistID, filter, query, offset, limit, includeTargets, ArtistWorkspaceFilter{})
}
func readArtistWorkspaceFiltered(ctx context.Context, tx *sql.Tx, artistID int64, filter, query string, offset, limit int, includeTargets bool, options ArtistWorkspaceFilter) (ArtistWorkspaceResult, error) {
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
		if row.State != "not_held" {
			out.hasNonMetadata = true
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
		typ := row.ScopeType
		if typ == "" {
			typ = "unknown"
		}
		if (filter == "" || filter == "all" || slices.Contains(categories, filter)) && (query == "" || strings.Contains(releaseComparisonText(row.Title), releaseComparisonText(query))) && (options.Scope == "" || options.Scope == "all" || options.Scope == row.ScopeState) && (options.Type == "" || options.Type == "all" || options.Type == typ) {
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
		if options.Sort == "date_asc" || options.Sort == "date_desc" {
			if a.Date == "" && b.Date != "" {
				return 1
			}
			if b.Date == "" && a.Date != "" {
				return -1
			}
			if v := strings.Compare(a.Date, b.Date); v != 0 {
				if options.Sort == "date_desc" {
					return -v
				}
				return v
			}
		}
		if v := strings.Compare(releaseComparisonText(a.Title), releaseComparisonText(b.Title)); v != 0 {
			return v
		}
		return strings.Compare(a.Key, b.Key)
	})
	out.Total = len(all)
	if offset < len(all) {
		out.Items = all[offset:min(len(all), offset+limit)]
		if includeTargets {
			// Enrich only the visible page; totals remain computed on the full
			// authoritative scope, and no per-row network query is needed.
			for i := range out.Items {
				row := &out.Items[i]
				t, e := readCollectionTarget(ctx, tx, row.Key, today)
				if e != nil {
					return out, e
				}
				row.TargetManual, row.TargetStatus, row.Artists = t.Manual, t.Status, t.Artists
				where := "r.id=?"
				if row.Kind == "g" {
					where = "r.group_id=?"
				}
				if e = tx.QueryRowContext(ctx, `SELECT count(*),count(CASE WHEN EXISTS(
					SELECT 1 FROM archive_release_link ar JOIN archive a ON a.id=ar.archive_id
					WHERE ar.release_id=r.id AND ar.ended_at IS NULL AND a.collection_state='held') THEN 1 END)
					FROM release r WHERE `+where, row.ID).Scan(&row.RegisteredVersions, &row.HeldVersions); e != nil {
					return out, e
				}
				if row.LocalHeld {
					// 只报告已持有版的固定音源最近扫描观察。绝不把扫描观察当成现场可播放性。
					if e = tx.QueryRowContext(ctx, `SELECT count(DISTINCT f.id),
                        count(DISTINCT CASE WHEN st.scan_state='unavailable' THEN f.id END),
                        count(DISTINCT CASE WHEN st.scan_state='complete' AND b.observation_state='observed_unverified' THEN f.id END)
                        FROM release r JOIN archive_release_link ar ON ar.release_id=r.id AND ar.ended_at IS NULL
                        JOIN archive a ON a.id=ar.archive_id AND a.collection_state='held'
                        JOIN track_asset_link l ON l.archive_release_link_id=ar.id AND l.ended_at IS NULL
                        JOIN audio_asset asset ON asset.id=l.asset_id
                        JOIN archive_member m ON m.id=l.archive_member_id AND m.archive_id=ar.archive_id AND m.ended_at IS NULL
                        JOIN content_version v ON v.id=asset.content_version_id AND v.original_file_id=m.original_file_id
                        JOIN location_binding b ON b.version_id=v.id AND b.ended_at IS NULL
                        JOIN file_location f ON f.id=b.location_id AND f.retired_at IS NULL
                        JOIN storage_location st ON st.id=f.storage_id WHERE `+where, row.ID).Scan(&row.SourceLocations, &row.LastScanUnavailable, &row.LastScanObserved); e != nil {
						return out, e
					}
				}
			}
		}
	}
	return out, nil
}
