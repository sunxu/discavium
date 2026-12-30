package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"reflect"
	"strings"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/virtualname"
)

// 仅在一次准备事务内复用真实管理资料；不保留全量路径表或跨事务字段缓存。
type libraryNamingReader struct {
	ctx      context.Context
	tx       *sql.Tx
	parents  effectiveParents
	releases map[int64]virtualNamingRelease
}

func newLibraryNamingReader(ctx context.Context, tx *sql.Tx) *libraryNamingReader {
	return &libraryNamingReader{ctx: ctx, tx: tx, releases: map[int64]virtualNamingRelease{}}
}

func (r *libraryNamingReader) release(id int64) (virtualNamingRelease, error) {
	if v, ok := r.releases[id]; ok {
		return v, nil
	}
	v, err := readVirtualNamingRelease(r.ctx, r.tx, id, &r.parents)
	if err == nil {
		r.releases[id] = v
	}
	return v, err
}

func (r *libraryNamingReader) disc(id, releaseID int64) (virtualname.Values, error) {
	d, err := readDisc(r.ctx, r.tx, id)
	if err != nil {
		return nil, err
	}
	if d.ReleaseID != releaseID {
		return nil, ErrReleaseConflict
	}
	parent, err := r.release(releaseID)
	if err != nil {
		return nil, err
	}
	values := virtualname.Values{}
	for k, v := range parent.values {
		values[k] = v
	}
	if parent.multi != nil {
		values["disc.is_multi"] = *parent.multi
	}
	metadata, err := readEffectiveMetadataWithParents(r.ctx, r.tx, "disc", id, &r.parents)
	if err != nil {
		return nil, err
	}
	for _, rule := range [][3]string{
		{"disc_number", "disc.number", "number"},
		{"disc_raw_number", "disc.raw_number", "text"},
		{"track_total", "disc.track_total", "number"},
	} {
		if err := copyNamingField(values, metadata, rule[0], rule[1], rule[2]); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (r *libraryNamingReader) track(id int64, hiddenID int64) (virtualname.Entry, error) {
	var out virtualname.Entry
	t, err := readReleaseTrack(r.ctx, r.tx, id)
	if err != nil {
		return out, err
	}
	d, err := readDisc(r.ctx, r.tx, t.DiscID)
	if err != nil {
		return out, err
	}
	parent, err := r.release(d.ReleaseID)
	if err != nil {
		return out, err
	}
	actual, values, err := readVirtualNamingTrack(r.ctx, r.tx, id, parent, &r.parents)
	if err != nil {
		return out, err
	}
	out = virtualname.Entry{ReleaseID: actual.ReleaseID, DiscID: actual.DiscID, TrackID: id, Values: values}
	if hiddenID > 0 {
		out.TrackID, out.HiddenID = 0, hiddenID
		values["track.is_hidden"] = true
	}
	return out, nil
}

// 仅核对管理层 HTOA 的实际独立身份与收据；离线并不解除有效占位。
// 不读取音频或根据同名文件推断隐藏轨。
func (r *libraryNamingReader) hiddenTrack(confirmation int64) (int64, error) {
	var trackID int64
	var raw string
	err := r.tx.QueryRowContext(r.ctx, `SELECT l.track_id,c.receipt_json FROM cue_confirmation c
 JOIN cue_confirmation_track ct ON ct.confirmation_id=c.id
 JOIN track_asset_link l ON l.id=ct.track_asset_link_id
 WHERE c.id=? AND ct.cue_track_number=1 AND ct.physical_position=0 AND l.ended_at IS NULL`, confirmation).Scan(&trackID, &raw)
	if err != nil {
		return 0, err
	}
	var receipt CUEConfirmationReceipt
	if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &receipt) != nil || !validPartialCUEReceipt(receipt.Preview) {
		return 0, ErrReleaseConflict
	}
	q := receipt.Preview
	if q.Request.Mode != cue.AppendGap {
		return 0, sql.ErrNoRows
	}
	for _, t := range q.Tracks {
		if t.Number == 0 && t.Samples > 0 && reflect.DeepEqual(t.Spans, q.Hidden) {
			return trackID, nil
		}
	}
	return 0, sql.ErrNoRows
}

func readLibraryNameReservations(ctx context.Context, tx *sql.Tx, cfg VirtualLibraryConfig) ([]virtualname.Reservation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT kind,release_id,disc_id,track_id,hidden_id,base_path,assigned_path,namespace
 FROM virtual_library_name_reservation WHERE config_id=? ORDER BY kind,release_id,disc_id,track_id,hidden_id`, cfg.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	namespace := namingNamespace(cfg.Settings.Naming)
	out := []virtualname.Reservation{}
	for rows.Next() {
		var b virtualname.Claim
		var assigned, actualNamespace string
		if err = rows.Scan(&b.Kind, &b.ReleaseID, &b.DiscID, &b.TrackID, &b.HiddenID, &b.Path, &assigned, &actualNamespace); err != nil {
			return nil, err
		}
		if actualNamespace != namespace {
			return nil, ErrReleaseConflict
		}
		a := b
		a.Path = assigned
		out = append(out, virtualname.Reservation{Base: b, Assigned: a})
	}
	return out, rows.Err()
}

// 重验范围外记录的当前管理身份及基础路径；筛除和离线不等于永久删除。
// 父目录变更时下级必须随实际基础依赖重新分配。
func revalidateLibraryNameReservations(r *libraryNamingReader, compiled *virtualname.CompiledRules, records []virtualname.Reservation) ([]virtualname.Reservation, error) {
	releases, discs := map[int64]string{}, map[int64]string{}
	out := make([]virtualname.Reservation, 0, len(records))
	for _, reservation := range records {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		b := reservation.Base
		rel, err := r.release(b.ReleaseID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		root, err := compiled.ReleasePath(rel.values)
		if err != nil {
			// 不在输出范围的旧基础已无法表达；不保护其无效占位。
			continue
		}
		if b.Kind == virtualname.ReleaseDirectory {
			if b.Path == root {
				out = append(out, reservation)
				releases[b.ReleaseID] = reservation.Assigned.Path
			}
			continue
		}
		if assigned, ok := releases[b.ReleaseID]; ok {
			root = assigned
		}
		values, err := r.disc(b.DiscID, b.ReleaseID)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrReleaseConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		component, err := compiled.DiscComponent(values)
		if err != nil {
			continue
		}
		parent := root
		if component != "" {
			parent = root + "/" + component
		}
		if b.Kind == virtualname.DiscDirectory {
			if component != "" && b.Path == parent {
				out = append(out, reservation)
				discs[b.DiscID] = reservation.Assigned.Path
			}
			continue
		}
		if assigned, ok := discs[b.DiscID]; ok {
			parent = assigned
		}
		trackID := b.TrackID
		if b.HiddenID > 0 {
			trackID, err = r.hiddenTrack(b.HiddenID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		entry, err := r.track(trackID, b.HiddenID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if entry.ReleaseID != b.ReleaseID || entry.DiscID != b.DiscID {
			continue
		}
		// 范围外保留历史占位；当前有效来源格式变化才使旧扩展名失效。
		format := strings.TrimPrefix(path.Ext(b.Path), ".")
		if b.HiddenID == 0 {
			var selected string
			err = r.tx.QueryRowContext(r.ctx, `SELECT CASE WHEN count(DISTINCT v.format)=1 THEN coalesce(min(v.format),'') ELSE '' END FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id JOIN content_version v ON v.id=a.content_version_id WHERE l.track_id=? AND l.ended_at IS NULL`, trackID).Scan(&selected)
			if err != nil {
				return nil, err
			}
			if supportedAudioFormat(selected) {
				format = selected
			}
		}
		file, err := compiled.TrackComponentForFormat(entry.Values, format)
		if err == nil && b.Path == parent+"/"+file {
			out = append(out, reservation)
		}
	}
	return out, nil
}

func planLibraryNamesTx(ctx context.Context, tx *sql.Tx, cfg VirtualLibraryConfig, files []VirtualFile, published []virtualname.Reservation) (virtualname.PathPlan, error) {
	return planLibraryNamesWithNamespaceTx(ctx, tx, cfg, files, published, true)
}

func planLibraryNamesWithNamespaceTx(ctx context.Context, tx *sql.Tx, cfg VirtualLibraryConfig, files []VirtualFile, published []virtualname.Reservation, useStored bool) (virtualname.PathPlan, error) {
	if len(files) > MaxVirtualSnapshotTracks {
		return virtualname.PathPlan{}, ErrInvalidReleaseData
	}
	compiled, err := virtualname.CompileRules(cfg.Settings.Naming)
	if err != nil {
		return virtualname.PathPlan{}, err
	}
	reader := newLibraryNamingReader(ctx, tx)
	var valid []virtualname.Reservation
	if useStored {
		records, err := readLibraryNameReservations(ctx, tx, cfg)
		if err != nil {
			return virtualname.PathPlan{}, err
		}
		valid, err = revalidateLibraryNameReservations(reader, compiled, records)
		if err != nil {
			return virtualname.PathPlan{}, err
		}
	}
	entries := make([]virtualname.Entry, 0, len(files))
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return virtualname.PathPlan{}, err
		}
		entry, err := reader.track(f.TrackID, f.HTOAConfirmationID)
		if err != nil {
			return virtualname.PathPlan{}, err
		}
		if f.HTOAConfirmationID > 0 {
			trackID, err := reader.hiddenTrack(f.HTOAConfirmationID)
			if err != nil || trackID != f.TrackID {
				return virtualname.PathPlan{}, ErrReleaseConflict
			}
		}
		entry.Format = f.Format
		entries = append(entries, entry)
	}
	return virtualname.PlanPaths(cfg.Settings.Naming, entries, valid, published)
}

// 仅供成功准备的同一写事务调用；普通对象不会进入 records。
// 最后重验当前配置及全局稀疏占位；调用者负责音频/范围代际门槛。
func saveLibraryNameReservationsTx(ctx context.Context, tx *sql.Tx, cfg VirtualLibraryConfig, records []virtualname.Reservation) error {
	current, err := readVirtualLibraryConfig(ctx, tx, cfg.ID)
	if err != nil {
		return err
	}
	if current.Settings != cfg.Settings {
		return ErrReleaseConflict
	}
	claims := make([]virtualname.Claim, 0, len(records))
	for _, r := range records {
		b, a := r.Base, r.Assigned
		if b.Kind != a.Kind || b.ReleaseID != a.ReleaseID || b.DiscID != a.DiscID ||
			b.TrackID != a.TrackID || b.HiddenID != a.HiddenID || path.Dir(b.Path) != path.Dir(a.Path) ||
			strings.TrimSpace(b.Path) == "" {
			return ErrReleaseConflict
		}
		claims = append(claims, a)
	}
	if err := virtualname.ValidateClaims(claims); err != nil {
		return err
	}
	old, err := readLibraryNameReservations(ctx, tx, current)
	if err != nil {
		return err
	}
	if len(old) == len(records) && (len(old) == 0 || reflect.DeepEqual(old, records)) {
		return nil
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_library_name_reservation WHERE config_id=?", cfg.ID); err != nil {
		return err
	}
	namespace := namingNamespace(cfg.Settings.Naming)
	for _, r := range records {
		b := r.Base
		_, err = tx.ExecContext(ctx, `INSERT INTO virtual_library_name_reservation
 (config_id,namespace,kind,release_id,disc_id,track_id,hidden_id,base_path,assigned_path) VALUES(?,?,?,?,?,?,?,?,?)`,
			cfg.ID, namespace, b.Kind, b.ReleaseID, b.DiscID, b.TrackID, b.HiddenID, b.Path, r.Assigned.Path)
		if err != nil {
			return err
		}
	}
	return nil
}
