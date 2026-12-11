package archive

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/sunxu/discavium/internal/cue"
)

// 摘要只表达当前登记版本的 CUE 文本事实，不能用于确认采样或发行关系。
type ArchiveCandidateCUE struct {
	State          string          `json:"state"`
	Source         UngroupedSource `json:"source"`
	Title          string          `json:"title,omitempty"`
	Artist         string          `json:"artist,omitempty"`
	DeclaredTracks *int            `json:"declared_tracks,omitempty"`
	Encoding       cue.Encoding    `json:"encoding,omitempty"`
	References     []string        `json:"reference_states,omitempty"`
}

// 一次主动分析最多额外检查 100 个单 CUE 候选；超出预算保留明确的待检查状态。
const maxCandidateCUESummaries = 100

func (s *Store) summarizeArchiveCandidateCUEs(ctx context.Context, rows []ArchiveCandidate) {
	read := 0
	for i := range rows {
		if ctx.Err() != nil {
			return
		}
		row := &rows[i]
		var files []Entry
		for _, f := range row.Members {
			if strings.EqualFold(path.Ext(f.Path), ".cue") {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			continue
		}
		summary := &ArchiveCandidateCUE{State: "multiple_cue"}
		row.CUE = summary
		if len(files) != 1 {
			continue
		}
		f := files[0]
		summary.Source = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		if read >= maxCandidateCUESummaries {
			summary.State = "not_inspected"
			continue
		}
		read++
		p, err := s.InspectUngroupedCUE(ctx, UngroupedCUERequest{CUE: summary.Source})
		if err != nil {
			switch {
			case errors.Is(err, cue.ErrEncodingAmbiguous):
				summary.State = "encoding_ambiguous"
			case errors.Is(err, cue.ErrEncoding):
				summary.State = "encoding_unknown"
			default:
				summary.State = "unavailable"
			}
			continue
		}
		summary.State, summary.Encoding = "parsed", p.DecodedEncoding
		if title := uniqueCUEField(p.Document.Fields, "TITLE"); title != nil {
			summary.Title = *title
		}
		if artist := uniqueCUEField(p.Document.Fields, "PERFORMER"); artist != nil {
			summary.Artist = *artist
		}
		if len(p.Document.Tracks) > 0 {
			n := len(p.Document.Tracks)
			summary.DeclaredTracks = &n
		}
		for _, ref := range p.Files {
			summary.References = append(summary.References, ref.State)
		}
		if len(p.Document.Issues) > 0 {
			summary.State = "document_requires_review"
		}
		// 未标记的档案名称可采用文本建议；已知标签与 CUE 不同则保留两份证据。
		tagged := false
		for _, reason := range row.Reasons {
			tagged = tagged || reason == "directory_and_tags"
		}
		if summary.Title != "" {
			if !tagged {
				row.Name = summary.Title
			} else if row.Name != summary.Title {
				summary.State = "title_conflict"
			}
		}
	}
}
