package archive

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// 明确选择的扫描范围必须有界。超限拒绝而不静默丢失后续成员。
const maxDiscoveryLocations = 5000

type ArchiveCandidate struct {
	Name      string   `json:"name"`
	StorageID int64    `json:"storage_id"`
	Directory string   `json:"directory"`
	Members   []Entry  `json:"members"`
	Reasons   []string `json:"reasons"`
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
			out = append(out, ArchiveCandidate{Name: name, StorageID: storageID, Directory: k.directory, Members: []Entry{}, Reasons: []string{}})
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
				if album != "" && artist != "" && fields["DATE"].State != "multiple" && fields["LABEL"].State != "multiple" && fields["CATALOGNUMBER"].State != "multiple" {
					k.album, k.artist, k.date, k.label, k.catalog, k.kind = album, artist, single(fields, "DATE"), single(fields, "LABEL"), single(fields, "CATALOGNUMBER"), "tagged"
					i := add(k, f, "directory_and_tags")
					disc, track := suggestTagNumber(fields["DISCNUMBER"]), suggestTagNumber(fields["TRACKNUMBER"])
					if disc.Number == nil || track.Number == nil {
						addReason(i, "position_unknown")
					} else {
						pos := [2]int64{*disc.Number, *track.Number}
						if positions[i] == nil {
							positions[i] = make(map[[2]int64]bool)
						}
						if positions[i][pos] {
							addReason(i, "duplicate_position")
						}
						positions[i][pos] = true
					}
					continue
				}
			}
		}
		add(k, f, "unresolved_metadata")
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
	return out, tx.Commit()
}
