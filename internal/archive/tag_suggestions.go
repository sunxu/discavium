package archive

import (
	"context"
	"strconv"
	"strings"
)

type TagField struct {
	Values []string `json:"values"`
	State  string   `json:"state"`
}

type TagNumber struct {
	Raw    TagField `json:"raw"`
	Number *int64   `json:"number"`
	Total  *int64   `json:"total"`
}

type TagSource struct {
	MemberID  int64 `json:"archive_member_id"`
	VersionID int64 `json:"content_version_id"`
}

type TrackTagSuggestion struct {
	Source      TagSource           `json:"source"`
	Observation string              `json:"observation_state"`
	Fields      map[string]TagField `json:"fields"`
	Disc        TagNumber           `json:"disc"`
	Track       TagNumber           `json:"track"`
	Duplicate   bool                `json:"duplicate_position"`
}

type ArchiveTagPreview struct {
	ArchiveID int64                `json:"archive_id"`
	Fields    map[string]TagField  `json:"fields"`
	Tracks    []TrackTagSuggestion `json:"tracks"`
}

var albumTagKeys = []string{"ALBUM", "ALBUMARTIST", "DATE", "LABEL", "CATALOGNUMBER"}
var trackTagKeys = []string{"TITLE", "ARTIST", "DISCNUMBER", "TRACKNUMBER"}

func addTagValue(f TagField, value string) (TagField, error) {
	for _, v := range f.Values {
		if v == value {
			return f, nil
		}
	}
	// 超出有限预览预算时拒绝，不静默截断原始值。
	if len(value) > 4096 || len(f.Values) >= 32 {
		return f, ErrInvalidReleaseData
	}
	f.Values = append(f.Values, value)
	return f, nil
}

func finishTagField(f TagField) TagField {
	if f.Values == nil {
		f.Values = []string{}
	}
	switch {
	case len(f.Values) == 0:
		f.State = "missing"
	case len(f.Values) == 1 && strings.TrimSpace(f.Values[0]) == "":
		f.State = "blank"
	case len(f.Values) == 1:
		f.State = "single"
	default:
		f.State = "multiple"
	}
	return f
}

func tagFields(comments []string) (map[string]TagField, error) {
	out := make(map[string]TagField)
	for _, key := range albumTagKeys {
		out[key] = TagField{}
	}
	for _, key := range trackTagKeys {
		out[key] = TagField{}
	}
	for _, comment := range comments {
		key, value, ok := strings.Cut(comment, "=")
		if !ok {
			continue
		}
		key = strings.ToUpper(key)
		if key == "ORGANIZATION" {
			key = "LABEL"
		}
		f, ok := out[key]
		if !ok {
			continue
		}
		next, err := addTagValue(f, value)
		if err != nil {
			return nil, err
		}
		out[key] = next
	}
	for key, f := range out {
		out[key] = finishTagField(f)
	}
	return out, nil
}

func positiveTagInt(v string) (int64, bool) {
	if v == "" {
		return 0, false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n > 0
}

func suggestTagNumber(f TagField) TagNumber {
	out := TagNumber{Raw: f}
	if f.State != "single" {
		return out
	}
	first, second, hasTotal := strings.Cut(strings.TrimSpace(f.Values[0]), "/")
	n, ok := positiveTagInt(first)
	if !ok {
		return out
	}
	if hasTotal {
		total, valid := positiveTagInt(second)
		if !valid || total < n {
			return out
		}
		out.Total = &total
	}
	out.Number = &n
	return out
}

// ArchiveTagSuggestions 读取明确选中的登记成员和版本，不写入实体或关联。
func (s *Store) ArchiveTagSuggestions(ctx context.Context, archiveID int64, sources []TagSource) (ArchiveTagPreview, error) {
	return readArchiveTagSuggestions(ctx, s.db, archiveID, sources)
}

func readArchiveTagSuggestions(ctx context.Context, db metadataReader, archiveID int64, sources []TagSource) (ArchiveTagPreview, error) {
	return readArchiveTagSuggestionsBounded(ctx, db, archiveID, sources, 50)
}

func readArchiveTagSuggestionsBounded(ctx context.Context, db metadataReader, archiveID int64, sources []TagSource, limit int) (ArchiveTagPreview, error) {
	out := ArchiveTagPreview{ArchiveID: archiveID, Fields: make(map[string]TagField), Tracks: []TrackTagSuggestion{}}
	if archiveID <= 0 || len(sources) < 1 || len(sources) > limit {
		return out, ErrInvalidReleaseData
	}
	seen := make(map[int64]bool)
	positions := make(map[[2]int64]int)
	for _, source := range sources {
		if source.MemberID <= 0 || source.VersionID <= 0 || seen[source.MemberID] {
			return ArchiveTagPreview{}, ErrInvalidReleaseData
		}
		seen[source.MemberID] = true
		var allowed bool
		var observation string
		query := "SELECT EXISTS(SELECT 1 FROM archive_member m JOIN content_version v ON v.original_file_id=m.original_file_id WHERE m.id=? AND m.archive_id=? AND m.ended_at IS NULL AND v.id=?), CASE WHEN " + versionConflicted("?") + " THEN 'content_conflict' WHEN " + versionObserved("?") + " THEN 'observed_unverified' ELSE 'not_currently_observed' END"
		if err := db.QueryRowContext(ctx, query, source.MemberID, archiveID, source.VersionID, source.VersionID, source.VersionID).Scan(&allowed, &observation); err != nil {
			return ArchiveTagPreview{}, err
		}
		if !allowed {
			return ArchiveTagPreview{}, ErrReleaseConflict
		}
		v, err := readVersionDetail(ctx, db, source.VersionID)
		if err != nil {
			return ArchiveTagPreview{}, err
		}
		if v.Format != "flac" || v.ParseState != "metadata_parsed" || v.Metadata == nil {
			return ArchiveTagPreview{}, ErrInvalidReleaseData
		}
		fields, err := tagFields(v.Metadata.Comments)
		if err != nil {
			return ArchiveTagPreview{}, err
		}
		for _, key := range albumTagKeys {
			for _, value := range fields[key].Values {
				f, err := addTagValue(out.Fields[key], value)
				if err != nil {
					return ArchiveTagPreview{}, err
				}
				out.Fields[key] = f
			}
		}
		track := TrackTagSuggestion{Source: source, Observation: observation, Fields: fields, Disc: suggestTagNumber(fields["DISCNUMBER"]), Track: suggestTagNumber(fields["TRACKNUMBER"])}
		if track.Disc.Number != nil && track.Track.Number != nil {
			key := [2]int64{*track.Disc.Number, *track.Track.Number}
			if i, ok := positions[key]; ok {
				out.Tracks[i].Duplicate = true
				track.Duplicate = true
			} else {
				positions[key] = len(out.Tracks)
			}
		}
		out.Tracks = append(out.Tracks, track)
	}
	for _, key := range albumTagKeys {
		out.Fields[key] = finishTagField(out.Fields[key])
	}
	return out, nil
}
