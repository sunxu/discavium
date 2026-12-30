package archive

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// 明确选择的扫描范围必须有界。超限拒绝而不静默丢失后续成员。
const maxDiscoveryLocations = 5000

type ArchiveCandidate struct {
	Name      string               `json:"name"`
	Artist    string               `json:"artist,omitempty"`
	StorageID int64                `json:"storage_id"`
	Directory string               `json:"directory"`
	Members   []Entry              `json:"members"`
	Reasons   []string             `json:"reasons"`
	CUE       *ArchiveCandidateCUE `json:"cue,omitempty"`
}

// ArchiveCandidates 只从登记观察生成待审核建议。不同物理目录不自动合并；
// 相同标签不证明身份；单目录默认完整保留，只有充分冲突证据才提出拆分。
func (s *Store) ArchiveCandidates(ctx context.Context, storageID int64, dir string) ([]ArchiveCandidate, error) {
	if storageID <= 0 || !fs.ValidPath(dir) {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var entries []Entry
	var after int64
	for {
		page, err := listUngrouped(ctx, tx, storageID, dir, after, 500)
		if err != nil {
			return nil, err
		}
		entries = append(entries, page...)
		if len(entries) > maxDiscoveryLocations {
			return nil, fmt.Errorf("%w: 登记位置超过%d项，请缩小分析范围", ErrInvalidReleaseData, maxDiscoveryLocations)
		}
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].ID
	}
	// 先保留物理收藏边界。发行字段只用于说明差异，不再充当强制分组键。
	type member struct {
		entry       Entry
		album       string
		artist      string
		catalog     string
		fields      map[string]TagField
		position    [2]int64
		known       bool
		normalized  bool
		needsReview bool
	}
	type identity struct{ album, artist, catalog string }
	dirs := make(map[string][]member)
	var order []string
	identityCount := make(map[int64]int)
	single := func(fields map[string]TagField, key string) string {
		f := fields[key]
		if f.State == "single" && len(f.Values) == 1 {
			return strings.TrimSpace(f.Values[0])
		}
		return ""
	}
	for _, f := range entries {
		identityCount[f.OriginalFileID]++
		dir := path.Dir(f.Path)
		if _, ok := dirs[dir]; !ok {
			order = append(order, dir)
		}
		m := member{entry: f}
		if supportedAudioFormat(f.Format) && f.ParseState == "metadata_parsed" {
			detail, err := readVersionDetail(ctx, tx, f.VersionID)
			if err != nil {
				return nil, err
			}
			if _, _, _, _, comments, ok := detail.audioFacts(); ok {
				fields, err := tagFields(comments)
				if err == nil {
					m.fields = fields
					album, artist := single(fields, "ALBUM"), single(fields, "ALBUMARTIST")
					m.album, m.artist, m.catalog = norm.NFC.String(album), norm.NFC.String(artist), single(fields, "CATALOGNUMBER")
					m.normalized = album != m.album || artist != m.artist
					disc, track := suggestTagNumber(fields["DISCNUMBER"]), suggestTagNumber(fields["TRACKNUMBER"])
					if disc.Number != nil && track.Number != nil {
						m.position, m.known = [2]int64{*disc.Number, *track.Number}, true
					}
				} else {
					m.needsReview = true
				}
			}
		}
		dirs[dir] = append(dirs[dir], m)
	}
	out := make([]ArchiveCandidate, 0, len(order))
	summarize := func(dir string, members []member, split bool) {
		name := path.Base(dir)
		if name == "." {
			name = "未命名档案"
		}
		row := ArchiveCandidate{Name: name, StorageID: storageID, Directory: dir, Members: []Entry{}, Reasons: []string{}}
		reasons := make(map[string]bool)
		add := func(reason string) {
			if !reasons[reason] {
				reasons[reason] = true
				row.Reasons = append(row.Reasons, reason)
			}
		}
		add("physical_directory")
		if split {
			add("grouping_requires_review")
		}
		albums, artists := make(map[string]bool), make(map[string]bool)
		positions := make(map[[2]int64]bool)
		incomplete, ambiguousTitle := false, false
		for _, m := range members {
			f := m.entry
			row.Members = append(row.Members, f)
			if identityCount[f.OriginalFileID] > 1 {
				add("duplicate_identity")
			}
			if f.ObservationState != "observed_unverified" {
				add("observation_requires_review")
			}
			if strings.EqualFold(path.Ext(f.Path), ".cue") {
				add("cue_review_required")
			}
			if !supportedAudioFormat(f.Format) {
				continue
			}
			if m.fields == nil {
				add("unresolved_metadata")
				if m.needsReview {
					add("tag_budget_requires_review")
				}
				incomplete = true
				continue
			}
			if m.album != "" {
				albums[m.album] = true
			}
			if m.artist != "" {
				artists[m.artist] = true
			}
			ambiguousTitle = ambiguousTitle || m.fields["ALBUM"].State == "multiple"
			incomplete = incomplete || m.album == "" || m.artist == "" || m.normalized
			if !m.known {
				add("position_unknown")
				incomplete = true
			} else if positions[m.position] {
				add("duplicate_position")
				add("grouping_requires_review")
			} else {
				positions[m.position] = true
			}
		}
		if !ambiguousTitle && len(albums) == 1 {
			for album := range albums {
				row.Name = album
			}
			add("directory_and_tags")
		}
		if len(artists) > 0 {
			names := make([]string, 0, len(artists))
			for artist := range artists {
				names = append(names, artist)
			}
			sort.Strings(names)
			row.Artist = strings.Join(names, "；")
		}
		if incomplete || ambiguousTitle || len(albums) > 1 || len(artists) > 1 {
			add("core_tags_require_review")
		}
		if len(albums) > 1 || len(artists) > 1 {
			add("grouping_requires_review")
		}
		for _, field := range []string{"DATE", "LABEL", "CATALOGNUMBER"} {
			known := ""
			missing, different := false, false
			for _, m := range members {
				if m.fields == nil {
					continue
				}
				if m.fields[field].State == "multiple" {
					different = true
					continue
				}
				v := single(m.fields, field)
				if v == "" {
					missing = true
				} else if known == "" {
					known = v
				} else if known != v {
					different = true
				}
			}
			if different || (known != "" && missing) {
				add("optional_tags_require_review")
			}
		}
		if len(row.Members) > maxReviewedArchiveMembers {
			add("member_budget_requires_review")
		}
		out = append(out, row)
	}
	for _, dir := range order {
		members := dirs[dir]
		// 只有明确不同的核心身份、或相同核心下不同明确目录号，且存在重叠曲位，
		// 才提出拆分。缺失资料、不同日期/厂牌、单独标签差异均留在同一档案内。
		// 先发现冲突，再选择唯一分组维度；未参与的成员不得被猜测分配。
		byPosition := make(map[[2]int64][]identity)
		coreSplit, catalogSplit := false, false
		for _, m := range members {
			if !m.known || m.album == "" || m.artist == "" || identityCount[m.entry.OriginalFileID] > 1 || m.entry.ObservationState != "observed_unverified" {
				continue
			}
			id := identity{m.album, m.artist, m.catalog}
			for _, other := range byPosition[m.position] {
				if id.album != other.album || id.artist != other.artist {
					coreSplit = true
				} else if id.catalog != "" && other.catalog != "" && id.catalog != other.catalog {
					catalogSplit = true
				}
			}
			byPosition[m.position] = append(byPosition[m.position], id)
		}
		if !coreSplit && !catalogSplit {
			summarize(dir, members, false)
			continue
		}
		// 只采用有重叠证据的身份；无明确归属的成员单列，保留手工合并入口。
		supported := make(map[identity]bool)
		for _, ids := range byPosition {
			for i, a := range ids {
				for _, b := range ids[i+1:] {
					if coreSplit && (a.album != b.album || a.artist != b.artist) {
						supported[identity{album: a.album, artist: a.artist}] = true
						supported[identity{album: b.album, artist: b.artist}] = true
					} else if !coreSplit && a.album == b.album && a.artist == b.artist && a.catalog != "" && b.catalog != "" && a.catalog != b.catalog {
						supported[a], supported[b] = true, true
					}
				}
			}
		}
		groups := make(map[identity][]member)
		var keys []identity
		for _, m := range members {
			id := identity{m.album, m.artist, m.catalog}
			if coreSplit {
				id.catalog = ""
			}
			if !supported[id] {
				id = identity{}
			}
			if _, ok := groups[id]; !ok {
				keys = append(keys, id)
			}
			groups[id] = append(groups[id], m)
		}
		for _, id := range keys {
			summarize(dir, groups[id], true)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// 完成登记快照后才读取有界 CUE 文本；复用现有固定观察校验。
	// 摘要仅用于呈现建议，不作为后续确认凭据。
	s.summarizeArchiveCandidateCUEs(ctx, out)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
