package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/sunxu/discavium/internal/virtualname"
)

// VirtualNamingIdentity 不用标题推断发行、碟片或曲目身份。
type VirtualNamingIdentity struct {
	ReleaseID int64
	DiscID    int64
	TrackID   int64
}

type virtualNamingRelease struct {
	id     int64
	values virtualname.Values
	multi  *bool
}

// 命名仅消费明确的生效资料；缺失不回退原文件标签或输出曲目数。
func copyNamingField(values virtualname.Values, metadata EffectiveMetadata, field, key, kind string) error {
	for _, v := range metadata.Fields {
		if v.Field != field || v.State == "cleared" || string(v.Value) == "null" {
			continue
		}
		switch kind {
		case "text":
			var s string
			if err := json.Unmarshal(v.Value, &s); err != nil {
				return err
			}
			values[key] = s
		case "number":
			var n int64
			if err := json.Unmarshal(v.Value, &n); err != nil {
				return err
			}
			values[key] = n
		case "list":
			var list []string
			if err := json.Unmarshal(v.Value, &list); err != nil {
				return err
			}
			values[key] = strings.Join(list, "; ")
		case "credit":
			var list []ArtistCredit
			if err := json.Unmarshal(v.Value, &list); err != nil {
				return err
			}
			var parts []string
			var group strings.Builder
			for i, c := range list {
				group.WriteString(c.CreditedName)
				group.WriteString(c.JoinPhrase)
				if c.JoinPhrase == "" || i == len(list)-1 {
					parts = append(parts, group.String())
					group.Reset()
				}
			}
			values[key] = strings.Join(parts, "; ")
		default:
			return ErrInvalidReleaseData
		}
		return nil
	}
	return nil
}

func readVirtualNamingRelease(ctx context.Context, tx *sql.Tx, releaseID int64, parents *effectiveParents) (virtualNamingRelease, error) {
	out := virtualNamingRelease{id: releaseID, values: virtualname.Values{}}
	r, err := readRelease(ctx, tx, releaseID)
	if err != nil {
		return out, err
	}
	m, err := readEffectiveMetadataWithParents(ctx, tx, "release", releaseID, parents)
	if err != nil {
		return out, err
	}
	for _, rule := range [][3]string{
		{"album_title", "release.title", "text"},
		{"album_credits", "album_artist.name", "credit"},
		{"edition", "release.edition", "text"},
		{"release_date", "release.date", "text"},
		{"label", "release.label", "text"},
		{"catalog_number", "release.catalog_number", "text"},
		{"disc_total", "release.disc_total", "number"},
		{"genres", "release.genre", "list"},
		{"medium", "release.medium", "text"},
		{"barcode", "release.barcode", "text"},
	} {
		if err = copyNamingField(out.values, m, rule[0], rule[1], rule[2]); err != nil {
			return out, err
		}
	}
	if date, ok := out.values["release.date"].(string); ok && validReleaseDate(&date) {
		year, err := strconv.ParseInt(date[:4], 10, 64)
		if err != nil {
			return out, err
		}
		out.values["release.year"] = year
	}
	if r.GroupID == nil {
		out.values["album.title"] = out.values["release.title"]
	} else {
		var title string
		if err = tx.QueryRowContext(ctx, "SELECT title FROM release_group WHERE id=?", *r.GroupID).Scan(&title); err != nil {
			return out, err
		}
		out.values["album.title"] = title
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM disc WHERE release_id=? ORDER BY id", releaseID)
	if err != nil {
		return out, err
	}
	var discs []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		discs = append(discs, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	declared, known := out.values["release.disc_total"].(int64)
	if len(discs) > 1 || known && declared > 1 {
		multi := true
		out.multi = &multi
	} else if known && declared == 1 && len(discs) == 1 {
		multi := false
		out.multi = &multi
	}
	// 正式总曲数只有在全部已声明碟片及其声明曲数完整时可推导。
	if known && declared > 0 && int64(len(discs)) == declared {
		total := int64(0)
		for _, id := range discs {
			d, err := readEffectiveMetadataWithParents(ctx, tx, "disc", id, parents)
			if err != nil {
				return out, err
			}
			v := virtualname.Values{}
			if err := copyNamingField(v, d, "track_total", "total", "number"); err != nil {
				return out, err
			}
			n, ok := v["total"].(int64)
			if !ok || n <= 0 || total > math.MaxInt64-n {
				total = 0
				break
			}
			total += n
		}
		if total > 0 {
			out.values["release.track_total"] = total
		}
	}
	return out, nil
}

func readVirtualNamingTrack(ctx context.Context, tx *sql.Tx, trackID int64, release virtualNamingRelease, parents *effectiveParents) (VirtualNamingIdentity, virtualname.Values, error) {
	var id VirtualNamingIdentity
	t, err := readReleaseTrack(ctx, tx, trackID)
	if err != nil {
		return id, nil, err
	}
	d, err := parents.readDisc(ctx, tx, t.DiscID)
	if err != nil {
		return id, nil, err
	}
	if d.ReleaseID != release.id {
		return id, nil, ErrReleaseConflict
	}
	id = VirtualNamingIdentity{ReleaseID: release.id, DiscID: d.ID, TrackID: trackID}
	out := make(virtualname.Values, len(release.values)+12)
	for k, v := range release.values {
		out[k] = v
	}
	if release.multi != nil {
		out["disc.is_multi"] = *release.multi
	}
	out["track.is_hidden"] = false
	m, err := readEffectiveMetadataWithParents(ctx, tx, "track", trackID, parents)
	if err != nil {
		return id, nil, err
	}
	for _, rule := range [][3]string{
		{"disc_number", "disc.number", "number"},
		{"disc_raw_number", "disc.raw_number", "text"},
		{"track_total", "disc.track_total", "number"},
		{"track_number", "track.number", "number"},
		{"track_raw_number", "track.raw_number", "text"},
		{"track_title", "track.title", "text"},
		{"track_credits", "track.artist", "credit"},
		{"genres", "track.genre", "list"},
		{"composers", "track.composer", "list"},
	} {
		if err = copyNamingField(out, m, rule[0], rule[1], rule[2]); err != nil {
			return id, nil, err
		}
	}
	return id, out, nil
}
