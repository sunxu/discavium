package archive

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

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

// 仅接受有效的年月日声明精度；不补写缺失月日，也不把不同已知日期连接。
func candidateDatePrecision(a, b string) bool {
	valid := func(v string) bool {
		layouts := map[int]string{4: "2006", 7: "2006-01", 10: "2006-01-02"}
		layout, ok := layouts[len(v)]
		if !ok {
			return false
		}
		d, err := time.Parse(layout, v)
		return err == nil && d.Year() > 0 && d.Format(layout) == v
	}
	return valid(a) && valid(b) && (strings.HasPrefix(a, b+"-") || strings.HasPrefix(b, a+"-"))
}

// ArchiveCandidates 只从登记观察生成待审核建议。不同物理目录不自动合并；
// 相同标签不证明身份。无明确标签及归属不明的附属资料保留独立审核候选。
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
	type key struct {
		directory, album, artist, date, label, catalog, kind string
	}
	out := make([]ArchiveCandidate, 0)
	index := make(map[key]int)
	tagged := make(map[string][]int)
	identityCount := make(map[int64]int)
	for _, f := range entries {
		identityCount[f.OriginalFileID]++
	}
	addReason := func(i int, reason string) {
		for _, old := range out[i].Reasons {
			if old == reason {
				return
			}
		}
		out[i].Reasons = append(out[i].Reasons, reason)
	}
	add := func(k key, f Entry, reason string) int {
		i, exists := index[k]
		if !exists {
			i = len(out)
			index[k] = i
			name := k.album
			if name == "" {
				name = path.Base(k.directory)
				if name == "." {
					name = "未命名档案"
				}
			}
			out = append(out, ArchiveCandidate{Name: name, Artist: k.artist, StorageID: storageID, Directory: k.directory, Members: []Entry{}, Reasons: []string{}})
			if k.kind == "tagged" {
				tagged[k.directory] = append(tagged[k.directory], i)
			}
		}
		out[i].Members = append(out[i].Members, f)
		addReason(i, reason)
		if identityCount[f.OriginalFileID] > 1 {
			addReason(i, "duplicate_identity")
		}
		if f.ObservationState != "observed_unverified" {
			addReason(i, "observation_requires_review")
		}
		return i
	}
	single := func(fields map[string]TagField, name string) string {
		f := fields[name]
		if f.State == "single" && len(f.Values) == 1 {
			return strings.TrimSpace(f.Values[0])
		}
		return ""
	}
	positions := make(map[int]map[[2]int64]bool)
	type pendingTrack struct {
		key                                                 key
		entry                                               Entry
		position                                            [2]int64
		positionKnown                                       bool
		discMissing, trackKnown, coreIncomplete, normalized bool
	}
	type coreKey struct{ directory, album, artist string }
	type compatibility struct {
		date, label, catalog string
		positions            map[[2]int64]bool
		discs                map[int64]bool
		ambiguous            bool
		incomplete           bool
	}
	core := func(k key) coreKey { return coreKey{k.directory, k.album, k.artist} }
	compatible := make(map[coreKey]*compatibility)
	var pending []pendingTrack
	var attachments []Entry
	for _, f := range entries {
		k := key{directory: path.Dir(f.Path), kind: "unresolved"}
		switch strings.ToLower(path.Ext(f.Path)) {
		case ".cue", ".log", ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
			attachments = append(attachments, f)
			continue
		}
		if f.Format == "flac" && f.ParseState == "metadata_parsed" {
			detail, err := readVersionDetail(ctx, tx, f.VersionID)
			if err != nil {
				return nil, err
			}
			if detail.Metadata != nil {
				fields, err := tagFields(detail.Metadata.Comments)
				if err != nil {
					add(k, f, "tag_budget_requires_review")
					continue
				}
				album, artist := single(fields, "ALBUM"), single(fields, "ALBUMARTIST")
				if (album != "" || artist != "") && fields["ALBUM"].State != "multiple" && fields["ALBUMARTIST"].State != "multiple" && fields["DATE"].State != "multiple" && fields["LABEL"].State != "multiple" && fields["CATALOGNUMBER"].State != "multiple" {
					k.album, k.artist, k.date, k.label, k.catalog, k.kind = norm.NFC.String(album), norm.NFC.String(artist), single(fields, "DATE"), single(fields, "LABEL"), single(fields, "CATALOGNUMBER"), "tagged"
					disc, track := suggestTagNumber(fields["DISCNUMBER"]), suggestTagNumber(fields["TRACKNUMBER"])
					p := pendingTrack{key: k, entry: f, coreIncomplete: album == "" || artist == "", normalized: album != k.album || artist != k.artist, discMissing: fields["DISCNUMBER"].State == "missing", trackKnown: track.Number != nil}
					if track.Number != nil {
						p.position[1] = *track.Number
					}
					if disc.Number != nil && track.Number != nil {
						p.position, p.positionKnown = [2]int64{*disc.Number, *track.Number}, true
					}
					pending = append(pending, p)
					continue
				}
			}
		}
		add(k, f, "unresolved_metadata")
	}
	// 先找完整核心资料的锚点。缺失署名只在同目录同专辑唯一锚点时提出归组；
	// 缺失专辑名还需要明确且相同的目录号。不能用缺失资料桥接两个身份。
	anchors := make(map[coreKey]map[string]bool)
	for _, p := range pending {
		if p.coreIncomplete {
			continue
		}
		k := core(p.key)
		if anchors[k] == nil {
			anchors[k] = make(map[string]bool)
		}
		if p.key.catalog != "" {
			anchors[k][p.key.catalog] = true
		}
	}
	for i := range pending {
		p := &pending[i]
		if !p.coreIncomplete {
			continue
		}
		var matches []coreKey
		for k, catalogs := range anchors {
			if k.directory != p.key.directory || (p.key.album != "" && p.key.album != k.album) || (p.key.artist != "" && p.key.artist != k.artist) {
				continue
			}
			if p.key.album == "" && (p.key.catalog == "" || !catalogs[p.key.catalog]) {
				continue
			}
			matches = append(matches, k)
		}
		if len(matches) == 1 {
			p.key.album, p.key.artist = matches[0].album, matches[0].artist
		} else {
			p.key.kind = "unresolved"
		}
	}
	for _, p := range pending {
		k := p.key
		if k.kind != "tagged" {
			continue
		}
		g := compatible[core(k)]
		if g == nil {
			g = &compatibility{positions: make(map[[2]int64]bool), discs: make(map[int64]bool)}
			compatible[core(k)] = g
		}
		// 日期精度相容时保留最长的已知声明作分组键，避免粗粒度日期连接不同月份。
		switch {
		case k.date == "":
			g.incomplete = true
		case g.date == "":
			g.date = k.date
		case g.date != k.date:
			if !candidateDatePrecision(g.date, k.date) {
				g.ambiguous = true
			} else {
				g.incomplete = true
				if len(k.date) > len(g.date) {
					g.date = k.date
				}
			}
		}
		// 缺失字段不是冲突；不同非空值不能通过缺失值间接连接。
		for _, pair := range []struct {
			value string
			known *string
		}{
			{k.label, &g.label}, {k.catalog, &g.catalog},
		} {
			if pair.value == "" {
				g.incomplete = true
			} else if *pair.known == "" {
				*pair.known = pair.value
			} else if *pair.known != pair.value {
				g.ambiguous = true
			}
		}
		if p.positionKnown {
			g.discs[p.position[0]] = true
		}
	}
	for _, p := range pending {
		if p.key.kind != "tagged" {
			continue
		}
		g := compatible[core(p.key)]
		position, known := p.position, p.positionKnown
		// 缺碟号但轨号明确、仅有一个已知碟时，只用于候选冲突检查；不写入或推定实际碟号。
		if !known && p.discMissing && p.trackKnown && len(g.discs) == 1 {
			for n := range g.discs {
				position[0] = n
			}
			known = true
		}
		if !known || g.positions[position] || identityCount[p.entry.OriginalFileID] > 1 || p.entry.ObservationState != "observed_unverified" {
			g.ambiguous = true
		}
		if known {
			g.positions[position] = true
		}
	}
	// 先观察整个核心标签集合，再决定是否收敛，避免扫描顺序决定归属。
	// 仅当所有非空可选字段相容、曲位唯一且观察无明显风险时补齐分组键。
	// 不修改原始标签；有冲突的集合仍按原精确键独立审核。
	for _, p := range pending {
		k := p.key
		g := compatible[core(k)]
		if g == nil || (p.coreIncomplete && g.ambiguous) {
			add(key{directory: k.directory, kind: "unresolved"}, p.entry, "grouping_requires_review")
			continue
		}
		if !g.ambiguous {
			k.date, k.label, k.catalog = g.date, g.label, g.catalog
		}
		i := add(k, p.entry, "directory_and_tags")
		if p.coreIncomplete || p.normalized || !p.positionKnown {
			addReason(i, "core_tags_require_review")
		}
		if g.ambiguous {
			addReason(i, "grouping_requires_review")
		} else if g.incomplete && (g.date != "" || g.label != "" || g.catalog != "") {
			addReason(i, "optional_tags_require_review")
		}
		if !p.positionKnown {
			addReason(i, "position_unknown")
		} else {
			if positions[i] == nil {
				positions[i] = make(map[[2]int64]bool)
			}
			if positions[i][p.position] {
				addReason(i, "duplicate_position")
			}
			positions[i][p.position] = true
		}
	}
	for _, f := range attachments {
		dir := path.Dir(f.Path)
		// 仅有一组明确标签且没有不明成员时，附属资料可建议一起审核。
		_, unresolved := index[key{directory: dir, kind: "unresolved"}]
		var i int
		if groups := tagged[dir]; len(groups) == 1 && !unresolved {
			i = groups[0]
			out[i].Members = append(out[i].Members, f)
			addReason(i, "attachment_review")
			if identityCount[f.OriginalFileID] > 1 {
				addReason(i, "duplicate_identity")
			}
			if f.ObservationState != "observed_unverified" {
				addReason(i, "observation_requires_review")
			}
		} else {
			i = add(key{directory: dir, kind: "attachments"}, f, "attachment_unresolved")
		}
		if strings.EqualFold(path.Ext(f.Path), ".cue") {
			addReason(i, "cue_review_required")
		}
	}
	for i := range out {
		if len(out[i].Members) > maxReviewedArchiveMembers {
			addReason(i, "member_budget_requires_review")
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
