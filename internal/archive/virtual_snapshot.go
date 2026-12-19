package archive

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sunxu/discavium/internal/flac"
)

// 首版单挂载点硬上限；完整 OS 实挂与性能 SLA 仍需 C3 验收。
const (
	MaxVirtualSnapshotReleases = 100_000
	MaxVirtualSnapshotTracks   = 100_000
)

type VirtualFile struct {
	Format             string             `json:"format,omitempty"`
	Path               string             `json:"path"`
	TrackID            int64              `json:"track_id"`
	Size               int64              `json:"size"`
	HeaderSize         int64              `json:"header_size"`
	Source             VirtualTrackSource `json:"source"`
	Dependency         string             `json:"dependency"`
	HTOAConfirmationID int64              `json:"htoa_confirmation_id,omitempty"`
	CursorID           int64              `json:"cursor_id,omitempty"`
	MtimeNS            int64              `json:"mtime_ns,string,omitempty"`
}

type VirtualIssue struct {
	TrackID int64  `json:"track_id"`
	Reason  string `json:"reason"`
}

type VirtualSnapshotStats struct {
	Tracks      int `json:"tracks"`
	Ready       int `json:"ready"`
	Unavailable int `json:"unavailable"`
	Reused      int `json:"reused"`
	Recomputed  int `json:"recomputed"`
}

type virtualSnapshotState struct {
	TrackID        int64
	Reason         string
	Dependency     string
	Path           string
	HTOADependency string
}

// 不保存全量原始标签或历史证据；只冻结输出所需依赖及登记结构摘要。
type frozenVirtualTrack struct {
	file         VirtualFile
	observation  verifySource
	metadataHash [32]byte
	comments     []string
	cover        *CoverImage
	cue          *virtualCUEEvidence
	composite    *frozenCompositeEvidence
	frameChanges []string
	rawChange    string
}

type VirtualSnapshot struct {
	id             string
	store          *Store
	releaseIDs     []int64
	maxTracks      int
	states         []virtualSnapshotState
	files          []VirtualFile
	issues         []VirtualIssue
	filePageOrder  []int
	issuePageOrder []int
	entries        map[string]frozenVirtualTrack
	stats          VirtualSnapshotStats
	resources      *virtualResources
	projection     *projectionPublication
	library        *libraryPublication
	directoryTimes map[string]int64
}

func (v *VirtualSnapshot) ID() string { return v.id }

func (v *VirtualSnapshot) Files() []VirtualFile { return slices.Clone(v.files) }

func (v *VirtualSnapshot) Issues() []VirtualIssue { return slices.Clone(v.issues) }

// 普通曲目保持原 ID 游标；派生 00 轨使用快照内独立正游标，绝不冒充正式曲目。
func virtualFileCursor(f VirtualFile) int64 {
	if f.CursorID != 0 {
		return f.CursorID
	}
	return f.TrackID
}

func (v *VirtualSnapshot) FilesPage(after int64, limit int) []VirtualFile {
	return virtualSnapshotPage(v.files, v.filePageOrder, after, limit, virtualFileCursor)
}

func (v *VirtualSnapshot) IssuesPage(after int64, limit int) []VirtualIssue {
	return virtualSnapshotPage(v.issues, v.issuePageOrder, after, limit, func(v VirtualIssue) int64 { return v.TrackID })
}

func virtualSnapshotPage[T any](items []T, order []int, after int64, limit int, id func(T) int64) []T {
	if limit <= 0 {
		return []T{}
	}
	lo, hi := 0, len(order)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if id(items[order[mid]]) <= after {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	end := lo + min(limit, len(order)-lo)
	out := make([]T, end-lo)
	for i, index := range order[lo:end] {
		out[i] = items[index]
	}
	return out
}

func (v *VirtualSnapshot) buildPageIndexes() {
	v.filePageOrder = make([]int, len(v.files))
	for i := range v.filePageOrder {
		v.filePageOrder[i] = i
	}
	slices.SortFunc(v.filePageOrder, func(a, b int) int {
		return cmp.Compare(virtualFileCursor(v.files[a]), virtualFileCursor(v.files[b]))
	})
	v.issuePageOrder = make([]int, len(v.issues))
	for i := range v.issuePageOrder {
		v.issuePageOrder[i] = i
	}
	slices.SortFunc(v.issuePageOrder, func(a, b int) int {
		return cmp.Compare(v.issues[a].TrackID, v.issues[b].TrackID)
	})
}

func (v *VirtualSnapshot) ReleaseIDs() []int64 { return slices.Clone(v.releaseIDs) }

func (v *VirtualSnapshot) Stats() VirtualSnapshotStats { return v.stats }

func (v *VirtualSnapshot) Lookup(path string) (VirtualFile, bool) {
	entry, ok := v.entries[path]
	return entry.file, ok
}

func virtualReason(err error) string {
	switch {
	case errors.Is(err, errVirtualMissingLink):
		return "missing_asset_link"
	case errors.Is(err, errVirtualMissingLocation):
		return "source_location_unavailable"
	case errors.Is(err, errVirtualInvalidRange):
		return "unsupported_source_range"
	case errors.Is(err, errVirtualSiteUnavailable):
		return "source_site_unavailable"
	case errors.Is(err, ErrVirtualSourceUnavailable):
		return "source_unavailable"
	case errors.Is(err, ErrVirtualSourceAmbiguous):
		return "source_ambiguous"
	case errors.Is(err, ErrContentConflict), errors.Is(err, ErrReleaseConflict):
		return "source_conflict"
	case errors.Is(err, errPCMLayout):
		return "unsupported_pcm_layout"
	case errors.Is(err, errPCMDecoder):
		return "ape_decoder_unavailable"
	case errors.Is(err, ErrVirtualLayout):
		return "unsupported_flac_layout"
	default:
		return ""
	}
}

func normalizeVirtualReleases(ids []int64, maxReleases int) ([]int64, error) {
	if len(ids) == 0 || len(ids) > maxReleases {
		return nil, ErrInvalidReleaseData
	}
	out := slices.Clone(ids)
	slices.Sort(out)
	for i, id := range out {
		if id <= 0 || i > 0 && id == out[i-1] {
			return nil, ErrInvalidReleaseData
		}
	}
	return out, nil
}

// 与投影批量加载同样使用有界 json_each 选择；同一读事务保留完整集合。
const virtualSnapshotIDBatchSize = 256

func readVirtualSnapshotIDs(ctx context.Context, tx *sql.Tx, releases []int64, maxTracks int) ([]int64, error) {
	ids := make([]int64, 0)
	for start := 0; start < len(releases); start += virtualSnapshotIDBatchSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch := releases[start:min(start+virtualSnapshotIDBatchSize, len(releases))]
		raw, err := json.Marshal(batch)
		if err != nil {
			return nil, err
		}
		// 空发行合法；缺失发行不是空发行。只读取首个缺失位置，
		// 先检查此前的曲目上限，保持原逐发行实现的拒绝顺序。
		valid := len(batch)
		var missing int
		err = tx.QueryRowContext(ctx, `SELECT x.key FROM json_each(?) x LEFT JOIN release r ON r.id=x.value
 WHERE r.id IS NULL ORDER BY x.key LIMIT 1`, string(raw)).Scan(&missing)
		switch {
		case err == nil:
			valid = missing
		case errors.Is(err, sql.ErrNoRows):
		default:
			return nil, err
		}
		if valid == 0 {
			return nil, sql.ErrNoRows
		}
		// key 保留入参顺序；每版按轨 ID 排序，不把不同碟片的轨任意重排。
		// 整批最多向 Go 交付剩余容量加一个反例，不截断成成功集合。
		rows, err := tx.QueryContext(ctx, `SELECT t.id FROM json_each(?) x
 JOIN disc d ON d.release_id=x.value JOIN release_track t ON t.disc_id=d.id
 WHERE x.key<? ORDER BY x.key,t.id LIMIT ?`, string(raw), valid, maxTracks-len(ids)+1)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
			if len(ids) > maxTracks {
				rows.Close()
				return nil, ErrInvalidReleaseData
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if valid != len(batch) {
			return nil, sql.ErrNoRows
		}
	}
	return ids, nil
}

// 固定、有限的跨平台路径模板。永远保留稳定对象 ID 后缀，以避免同名、
// 大小写、Unicode 归一化冲突；控制字符及 Windows 非法字符不能进入路径。
func virtualName(s, fallback string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, " .")
	var b strings.Builder
	for _, r := range s {
		if b.Len()+utf8.RuneLen(r) > 120 {
			break
		}
		b.WriteRune(r)
	}
	s = strings.Trim(b.String(), " .")
	if s == "" {
		return fallback
	}
	return s
}

// 检查带稳定 ID 的最终组件，而非标签本身。Windows 保留设备名后接
// 扩展名仍不安全（如 NUL.demo [r1]）；仅转义命中的虚拟组件。
func portableVirtualComponent(name string) string {
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return "_" + name
	}
	if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
		switch base[3:] {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
			return "_" + name
		}
	}
	return name
}

func virtualPath(p virtualTrackPlan, naming string) (string, error) {
	var album, title string
	var releaseID, discID, disc, track int64
	for _, f := range p.metadata.Fields {
		var err error
		switch f.Field {
		case "album_title":
			releaseID = f.OwnerID
			err = json.Unmarshal(f.Value, &album)
		case "disc_number":
			discID = f.OwnerID
			err = json.Unmarshal(f.Value, &disc)
		case "track_title":
			err = json.Unmarshal(f.Value, &title)
		case "track_number":
			err = json.Unmarshal(f.Value, &track)
		}
		if err != nil {
			return "", err
		}
	}
	if releaseID <= 0 || discID <= 0 {
		return "", ErrInvalidReleaseData
	}
	album = fmt.Sprintf("%s [r%d]", virtualName(album, "Release"), releaseID)
	title = virtualName(title, "Track")
	if track > 0 && naming == "number-title" {
		title = fmt.Sprintf("%02d - %s", track, title)
	}
	discName := "Disc"
	if disc > 0 {
		discName = fmt.Sprintf("Disc %02d", disc)
	}
	file := fmt.Sprintf("%s [t%d].%s", title, p.ref.TrackID, outputExtension(p.outputFormat()))
	return fmt.Sprintf("%s/%s [d%d]/%s", portableVirtualComponent(album), discName, discID, portableVirtualComponent(file)), nil
}

func snapshotStateFor(id int64, p virtualTrackPlan, err error, naming string) (virtualSnapshotState, []string, error) {
	state := virtualSnapshotState{TrackID: id}
	if err != nil {
		state.Reason = virtualReason(err)
		if state.Reason == "" {
			return state, nil, err
		}
		return state, nil, nil
	}
	comments, err := virtualComments(p.metadata)
	if err != nil {
		return state, nil, err
	}
	state.Dependency, err = virtualAttributeDependency(p, comments)
	if err != nil {
		return state, nil, err
	}
	state.Path, err = virtualPath(p, naming)
	return state, comments, err
}

func metadataHash(m flac.Metadata) ([32]byte, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(raw), nil
}

// 一次仅在短只读事务内准备少量完整计划。事务结束后才检查现场、
// 逐轨复核并提交派生属性；不把公共父级数据缓存到下一个事务。
const virtualPlanBatchSize = 16

type virtualPlanResult struct {
	plan virtualTrackPlan
	err  error
	htoa *frozenVirtualTrack
}

func (s *Store) virtualPlanBatch(ctx context.Context, ids []int64) ([]virtualPlanResult, error) {
	if len(ids) == 0 || len(ids) > virtualPlanBatchSize {
		return nil, ErrInvalidReleaseData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	results := make([]virtualPlanResult, 0, len(ids))
	var parents effectiveParents
	var cueSources virtualCUESourceCache
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		plan, err := readVirtualTrackPlanWithParents(ctx, tx, id, &parents, &cueSources)
		if err != nil && virtualReason(err) == "" {
			return nil, err
		}
		result := virtualPlanResult{plan: plan, err: err}
		if err == nil {
			result.htoa, err = readVirtualHTOA(ctx, tx, plan, s.virtualConfig.Naming, &cueSources)
			if err != nil {
				return nil, err
			}
		}
		results = append(results, result)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}

// PrepareVirtualSnapshot 冻结一个明确的发行版集合；不可用轨目有明确清单，
// 不生成空文件或错误音频。逐轨短读/准备，最后一次有界一致性核对，
// 不持有跨挂载生命周期的数据库事务。
func (s *Store) PrepareVirtualSnapshot(ctx context.Context, releaseIDs []int64) (*VirtualSnapshot, error) {
	return s.prepareVirtualSnapshot(ctx, releaseIDs, MaxVirtualSnapshotReleases, MaxVirtualSnapshotTracks)
}

// 内部有界实现供正式入口及边界测试复用；上限不是运行时配置。
func (s *Store) prepareVirtualSnapshot(ctx context.Context, releaseIDs []int64, maxReleases, maxTracks int) (*VirtualSnapshot, error) {
	if maxReleases <= 0 || maxTracks <= 0 {
		return nil, ErrInvalidReleaseData
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return nil, ErrVirtualPreparationBusy
	}
	return s.prepareVirtualSnapshotLocked(ctx, releaseIDs, maxReleases, maxTracks)
}

// 调用者持有唯一 prepareSlot；增量准备复用同一冷路径及安全门槛。
func (s *Store) prepareVirtualSnapshotLocked(ctx context.Context, releaseIDs []int64, maxReleases, maxTracks int) (*VirtualSnapshot, error) {
	releases, err := normalizeVirtualReleases(releaseIDs, maxReleases)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	ids, err := readVirtualSnapshotIDs(ctx, tx, releases, maxTracks)
	tx.Rollback()
	if err != nil {
		return nil, err
	}
	v := &VirtualSnapshot{
		store: s, releaseIDs: releases, maxTracks: maxTracks, states: make([]virtualSnapshotState, 0, len(ids)),
		files: make([]VirtualFile, 0), issues: make([]VirtualIssue, 0),
		entries: make(map[string]frozenVirtualTrack), resources: newVirtualResources(s.virtualConfig),
	}
	v.stats.Tracks = len(ids)
	var cursor int64
	for _, id := range ids {
		cursor = max(cursor, id)
	}
	for start := 0; start < len(ids); start += virtualPlanBatchSize {
		batch, err := s.virtualPlanBatch(ctx, ids[start:min(start+virtualPlanBatchSize, len(ids))])
		if err != nil {
			return nil, err
		}
		for i, result := range batch {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			id := ids[start+i]
			p, planErr := result.plan, result.err
			state, comments, err := snapshotStateFor(id, p, planErr, s.virtualConfig.Naming)
			if err != nil {
				return nil, err
			}
			if result.htoa != nil {
				state.HTOADependency = result.htoa.file.Dependency
			}
			v.states = append(v.states, state)
			reason := state.Reason
			if reason == "" {
				attr, err := s.prepareVirtualAttributeWithResources(ctx, p, v.resources)
				if err != nil {
					reason = virtualReason(err)
					if reason == "" {
						return nil, err
					}
				} else {
					if attr.Dependency != state.Dependency {
						return nil, ErrReleaseConflict
					}
					hash, err := planMetadataHash(p)
					if err != nil {
						return nil, err
					}
					file := VirtualFile{Format: p.outputFormat(), Path: state.Path, TrackID: id, Size: attr.Layout.Size, HeaderSize: attr.Layout.HeaderSize, Source: p.ref, Dependency: state.Dependency}
					if _, exists := v.entries[file.Path]; exists {
						return nil, ErrReleaseConflict
					}
					composite, err := freezeComposite(p.composite)
					if err != nil {
						return nil, err
					}
					entry := frozenVirtualTrack{file: file, observation: p.observed, metadataHash: hash, comments: comments, cover: p.cover.Effective.Image, cue: p.cue, composite: composite}
					if p.isRaw() || p.isPCM() {
						entry.comments, entry.cover, entry.rawChange = nil, nil, attr.rawChange
					}
					entry.captureFrameChanges(v.resources)
					v.entries[file.Path] = entry
					v.files = append(v.files, file)
					if attr.Reused {
						v.stats.Reused++
					} else {
						v.stats.Recomputed++
					}
				}
			}
			if reason != "" {
				v.issues = append(v.issues, VirtualIssue{TrackID: id, Reason: reason})
			}
			if result.htoa != nil && reason == "" {
				// 派生输出同样计入单挂载点容量，不增加正式收藏曲目。
				if v.stats.Tracks >= maxTracks || cursor >= 1<<53-1 {
					return nil, ErrInvalidReleaseData
				}
				cursor++
				entry := *result.htoa
				entry.file.CursorID = cursor
				if _, exists := v.entries[entry.file.Path]; exists {
					return nil, ErrReleaseConflict
				}
				if err := v.prepareHTOA(ctx, &entry); err != nil {
					return nil, err
				}
				entry.captureFrameChanges(v.resources)
				v.entries[entry.file.Path] = entry
				v.files = append(v.files, entry.file)
				v.stats.Tracks++
				v.stats.Recomputed++
			}
		}
	}
	if err := v.finalize(); err != nil {
		return nil, err
	}
	if err := v.Validate(ctx); err != nil {
		return nil, err
	}
	return v, nil
}

// 两种准备路径共享排序、分页和身份算法；这里只组装，不进行现场核查。
func (v *VirtualSnapshot) finalize() error {
	v.stats.Ready, v.stats.Unavailable = len(v.files), len(v.issues)
	slices.SortFunc(v.files, func(a, b VirtualFile) int { return strings.Compare(a.Path, b.Path) })
	v.buildPageIndexes()
	raw, err := json.Marshal(struct {
		Releases       []int64
		Files          []VirtualFile
		Issues         []VirtualIssue
		DirectoryTimes map[string]int64 `json:"directory_times,omitempty"`
	}{v.releaseIDs, v.files, v.issues, v.directoryTimes})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	v.id = hex.EncodeToString(sum[:])
	return nil
}

// Validate 核对准备时的完整集合及实际输出依赖；供正式发布前复用。
// 后续管理编辑不修改旧快照。实际源现场由每次 Open/ReadAt 独立核查。
func (v *VirtualSnapshot) Validate(ctx context.Context) error {
	if v.library != nil {
		return v.validateLibraryPublication(ctx)
	}
	if v.projection != nil {
		if v.projection.naming != v.store.virtualConfig.Naming || v.projection.rule != VirtualOutputVersion {
			return ErrReleaseConflict
		}
		return v.store.validatePreparedProjectionGenerations(ctx, v.releaseIDs, v.projection.stamps)
	}
	return v.validateFull(ctx)
}

// 既有完整核查保留为非投影快照的门槛及等价反证真值。
func (v *VirtualSnapshot) validateFull(ctx context.Context) error {
	tx, err := v.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ids, err := readVirtualSnapshotIDs(ctx, tx, v.releaseIDs, v.maxTracks)
	if err != nil {
		return err
	}
	if len(ids) != len(v.states) {
		return ErrReleaseConflict
	}
	var parents effectiveParents
	var cueSources virtualCUESourceCache
	for i, id := range ids {
		if id != v.states[i].TrackID {
			return ErrReleaseConflict
		}
		p, planErr := readVirtualTrackPlanWithParents(ctx, tx, id, &parents, &cueSources)
		state, _, err := snapshotStateFor(id, p, planErr, v.store.virtualConfig.Naming)
		if err != nil {
			return err
		}
		if planErr == nil {
			hidden, err := readVirtualHTOA(ctx, tx, p, v.store.virtualConfig.Naming, &cueSources)
			if err != nil {
				return err
			}
			if hidden != nil {
				state.HTOADependency = hidden.file.Dependency
			}
		}
		if state != v.states[i] {
			return ErrReleaseConflict
		}
	}
	return tx.Commit()
}

// Open 只接收快照中的准确虚拟路径，不查询当前可变元数据或选源。
// 图片内容按不可变 ID 与摘要读取（缓存命中不查询）；ReadAt 不查询数据库。
func (v *VirtualSnapshot) Open(ctx context.Context, path string) (*VirtualTrack, error) {
	entry, ok := v.entries[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	select {
	case v.resources.builders <- struct{}{}:
		defer func() { <-v.resources.builders }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if entry.file.isPCM() {
		return v.openPCM(ctx, entry)
	}
	if entry.composite != nil {
		return v.openComposite(ctx, entry)
	}
	cover, release, err := v.resources.reserve(ctx, v.store, entry)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			release()
		}
	}()
	source, err := v.store.openFixedObservation(entry.observation)
	if err != nil {
		return nil, ErrVirtualSourceUnavailable
	}
	defer func() {
		if !keep {
			source.close()
		}
	}()
	if entry.file.isRaw() {
		if err := verifyRawSite(source, entry); err != nil {
			return nil, err
		}
		view := rawAudioView{io.NewSectionReader(source.file, 0, entry.file.Size)}
		keep = true
		return &VirtualTrack{ref: entry.file.Source, observation: source, view: view, size: view.Size(), headerSize: 0, rawChange: entry.rawChange, release: release}, nil
	}
	if entry.cue != nil {
		if err := v.store.checkVirtualCUE(entry.cue); err != nil {
			return nil, err
		}
		m, err := flac.Parse(source.file, entry.observation.size)
		if err != nil {
			return nil, err
		}
		hash, err := metadataHash(m)
		if err != nil || hash != entry.metadataHash {
			return nil, ErrReleaseConflict
		}
		idx, dropIndex, err := v.resources.acquireFrameIndex(ctx, source)
		if err != nil {
			return nil, err
		}
		defer func() {
			if !keep {
				dropIndex()
			}
		}()
		if !entry.cue.matchesIndex(idx) {
			return nil, ErrReleaseConflict
		}
		view, dropView, err := v.resources.buildCUESampleView(ctx, source, idx, entry.cue, entry.comments, cover)
		if err != nil {
			return nil, err
		}
		defer func() {
			if !keep {
				dropView()
			}
		}()
		if view.Size() != entry.file.Size || view.HeaderSize() != entry.file.HeaderSize || !virtualObservationStable(source) {
			return nil, ErrReleaseConflict
		}
		keep = true
		return &VirtualTrack{ref: entry.file.Source, observation: source, view: view, size: view.Size(), headerSize: view.HeaderSize(), release: func() { dropView(); dropIndex(); release() }}, nil
	}
	view, m, err := flac.NewViewPrepared(source.file, entry.observation.size, entry.comments, cover)
	if err != nil {
		return nil, err
	}
	hash, err := metadataHash(m)
	if err != nil {
		return nil, err
	}
	if hash != entry.metadataHash || view.Size() != entry.file.Size || view.HeaderSize() != entry.file.HeaderSize || !virtualObservationStable(source) {
		return nil, ErrReleaseConflict
	}
	keep = true
	return &VirtualTrack{ref: entry.file.Source, observation: source, view: view, size: view.Size(), headerSize: view.HeaderSize(), release: release}, nil
}

func (v *VirtualSnapshot) ResourceStats() VirtualResourceStats { return v.resources.stats() }

func (v *VirtualSnapshot) DirectoryMtime(path string) (int64, bool) {
	stamp, ok := v.directoryTimes[path]
	return stamp, ok
}
