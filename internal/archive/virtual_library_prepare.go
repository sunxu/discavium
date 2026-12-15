package archive

import (
	"context"
	"database/sql"
	"reflect"

	"github.com/sunxu/discavium/internal/virtualname"
)

// VirtualLibraryIssue 除曲目问题外可表达实际发行及发行组问题；不以标题猜测身份。
type VirtualLibraryIssue struct {
	GroupID      int64   `json:"group_id,omitempty"`
	ReleaseID    int64   `json:"release_id,omitempty"`
	TrackID      int64   `json:"track_id,omitempty"`
	PreferenceID int64   `json:"preference_id,omitempty"`
	CandidateIDs []int64 `json:"candidate_ids,omitempty"`
	Reason       string  `json:"reason"`
}

type VirtualLibraryPreparation struct {
	Snapshot *VirtualSnapshot
	Issues   []VirtualLibraryIssue
	// 实际音频准备工作量按计算过的候选统计；与最终输出数量分开。
	AudioStats      VirtualSnapshotStats
	AudioWork       VirtualPreparationWork
	ReusedReleases  int
	RebuiltReleases int
}

// libraryPublication 保存当前准备/发布需要的轻量证据，不持久化历史树。
type libraryPublication struct {
	configID    int64
	previewOnly bool
	settings    VirtualLibrarySettings
	scope       VirtualLibraryScope
	preparedIDs []int64
	assignments []virtualname.Reservation
}

func (v *VirtualSnapshot) validateLibraryPublication(ctx context.Context) error {
	pub := v.library
	if pub.previewOnly {
		return ErrReleaseConflict
	}
	if v.projection == nil || v.projection.naming != v.store.virtualConfig.Naming || v.projection.rule != VirtualOutputVersion {
		return ErrReleaseConflict
	}
	tx, err := v.store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := validateLibraryScopeTx(ctx, tx, pub); err != nil {
		return err
	}
	if err := validatePreparedProjectionGenerationsTx(ctx, tx, pub.preparedIDs, v.projection.stamps); err != nil {
		return err
	}
	return tx.Commit()
}

func validateLibraryScopeTx(ctx context.Context, tx *sql.Tx, pub *libraryPublication) error {
	cfg, err := readVirtualLibraryConfig(ctx, tx, pub.configID)
	if err != nil {
		return err
	}
	// 配置管理名称及单纯修订号不决定输出；首选、范围、模板真实变化才拒绝。
	if cfg.Settings != pub.settings {
		return ErrReleaseConflict
	}
	scope, err := readVirtualLibraryScope(ctx, tx, cfg.Settings)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(scope, pub.scope) {
		return ErrReleaseConflict
	}
	return nil
}

// 完整性以真实声明及登记结构为依据，并由调用者另外核对每个正式轨位具备有效输出。
// 只有明确碟数、每碟明确曲数、全部轨位唯一且落在声明范围才算完整。
func readLibraryStructureComplete(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	var complete bool
	err := tx.QueryRowContext(ctx, `SELECT coalesce(
 r.disc_total>0 AND (SELECT count(*) FROM disc d WHERE d.release_id=r.id)=r.disc_total
 AND (SELECT count(DISTINCT d.number) FROM disc d WHERE d.release_id=r.id)=r.disc_total
 AND NOT EXISTS(SELECT 1 FROM disc d WHERE d.release_id=r.id AND
 (d.number IS NULL OR d.number<1 OR d.number>r.disc_total OR d.track_total IS NULL OR d.track_total<1
 OR (SELECT count(*) FROM release_track t WHERE t.disc_id=d.id)<>d.track_total
 OR (SELECT count(DISTINCT t.number) FROM release_track t WHERE t.disc_id=d.id)<>d.track_total
 OR EXISTS(SELECT 1 FROM release_track t WHERE t.disc_id=d.id AND (t.number IS NULL OR t.number<1 OR t.number>d.track_total)))),0)
 FROM release r WHERE r.id=?`, id).Scan(&complete)
	return complete, err
}

func trackReleaseMap(v *VirtualSnapshot) (map[int64]int64, error) {
	out := make(map[int64]int64, len(v.states))
	offset := 0
	for _, id := range v.releaseIDs {
		stamp, ok := v.projection.stamps[id]
		if !ok || stamp.count < 0 || stamp.count > len(v.states)-offset {
			return nil, ErrReleaseConflict
		}
		for _, st := range v.states[offset : offset+stamp.count] {
			if st.TrackID <= 0 || out[st.TrackID] != 0 {
				return nil, ErrReleaseConflict
			}
			out[st.TrackID] = id
		}
		offset += stamp.count
	}
	if offset != len(v.states) {
		return nil, ErrReleaseConflict
	}
	return out, nil
}

func outputIdentity(f VirtualFile) [2]int64 {
	if f.HTOAConfirmationID > 0 {
		return [2]int64{0, f.HTOAConfirmationID}
	}
	return [2]int64{f.TrackID, 0}
}

func (s *Store) PrepareVirtualLibrarySnapshot(ctx context.Context, configID, revision int64, previous *VirtualSnapshot) (VirtualLibraryPreparation, error) {
	return s.prepareVirtualLibrary(ctx, configID, revision, previous, nil)
}

// PreviewVirtualLibrarySnapshot 不保存草稿或稀疏分配，不发布挂载。
// 仍复用共享派生音频准备缓存；无论是否有输出都静态校验全部模板。
func (s *Store) PreviewVirtualLibrarySnapshot(ctx context.Context, draft VirtualLibraryConfig, previous *VirtualSnapshot) (VirtualLibraryPreparation, error) {
	return s.prepareVirtualLibrary(ctx, draft.ID, draft.Revision, previous, &draft)
}

func (s *Store) prepareVirtualLibrary(ctx context.Context, configID, revision int64, previous *VirtualSnapshot, draft *VirtualLibraryConfig) (VirtualLibraryPreparation, error) {
	var result VirtualLibraryPreparation
	if configID <= 0 || revision <= 0 {
		return result, ErrInvalidReleaseData
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	select {
	case s.prepareSlot <- struct{}{}:
		defer func() { <-s.prepareSlot }()
	default:
		return result, ErrVirtualPreparationBusy
	}
	initial, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer initial.Rollback()
	cfg, err := readVirtualLibraryConfig(ctx, initial, configID)
	if err != nil {
		return result, err
	}
	if cfg.Revision != revision {
		return result, ErrReleaseConflict
	}
	stored := cfg
	if draft != nil {
		if err := validateLibraryDraftTx(ctx, initial, *draft); err != nil {
			return result, err
		}
		cfg = *draft
	}
	scope, err := readVirtualLibraryScope(ctx, initial, cfg.Settings)
	if err != nil {
		return result, err
	}
	if err = initial.Commit(); err != nil {
		return result, err
	}
	// 在范围内已明确首选时无需准备其他发行。无首选策略的唯一可用判断必须使用真实准备结果。
	prelim, err := SelectVirtualReleaseScope(scope.Candidates, scope.Preferences, cfg.Settings.Strategy, "all")
	if err != nil {
		return result, err
	}
	var stage *VirtualSnapshot
	var work projectionPreparationStats
	if len(prelim.ReleaseIDs) == 0 {
		stage = &VirtualSnapshot{store: s, maxTracks: MaxVirtualSnapshotTracks, entries: map[string]frozenVirtualTrack{},
			resources: newVirtualResources(s.virtualConfig), projection: &projectionPublication{naming: s.virtualConfig.Naming, rule: VirtualOutputVersion, stamps: map[int64]projectionStamp{}}}
	} else {
		stage, work, err = s.prepareProjectedSnapshotLocked(ctx, prelim.ReleaseIDs)
		if err != nil {
			return result, err
		}
	}
	result.AudioStats, result.ReusedReleases, result.RebuiltReleases = stage.Stats(), work.ReusedReleases, work.RebuiltReleases
	result.AudioWork = work.Work
	pub := &libraryPublication{configID: configID, previewOnly: draft != nil, settings: cfg.Settings, scope: scope, preparedIDs: prelim.ReleaseIDs}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: draft != nil})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if draft == nil {
		if err = validateLibraryScopeTx(ctx, tx, pub); err != nil {
			return result, err
		}
	} else {
		current, err := readVirtualLibraryConfig(ctx, tx, configID)
		if err != nil {
			return result, err
		}
		if current != stored {
			return result, ErrReleaseConflict
		}
		if err := validateLibraryDraftTx(ctx, tx, cfg); err != nil {
			return result, err
		}
		now, err := readVirtualLibraryScope(ctx, tx, cfg.Settings)
		if err != nil {
			return result, err
		}
		if !reflect.DeepEqual(now, scope) {
			return result, ErrReleaseConflict
		}
	}
	if err = validatePreparedProjectionGenerationsTx(ctx, tx, pub.preparedIDs, stage.projection.stamps); err != nil {
		return result, err
	}
	owners, err := trackReleaseMap(stage)
	if err != nil {
		return result, err
	}
	ready := map[int64]int{}
	for _, f := range stage.files {
		id := owners[f.TrackID]
		if id <= 0 {
			return result, ErrReleaseConflict
		}
		if f.HTOAConfirmationID == 0 {
			ready[id]++
		}
	}
	candidates := append([]VirtualReleaseCandidate(nil), scope.Candidates...)
	for i := range candidates {
		if _, prepared := stage.projection.stamps[candidates[i].ReleaseID]; prepared {
			candidates[i].AvailabilityKnown = true
			candidates[i].Available = ready[candidates[i].ReleaseID] > 0
		}
	}
	selected, err := SelectVirtualReleaseScope(candidates, scope.Preferences, cfg.Settings.Strategy, cfg.Settings.Unset)
	if err != nil {
		return result, err
	}
	for _, issue := range selected.Issues {
		if issue.ExcludedPreferenceID != 0 {
			result.Issues = append(result.Issues, VirtualLibraryIssue{GroupID: issue.GroupID, PreferenceID: issue.ExcludedPreferenceID, CandidateIDs: issue.CandidateIDs, Reason: "preference_outside_scope"})
		}
		if issue.NeedsChoice {
			result.Issues = append(result.Issues, VirtualLibraryIssue{GroupID: issue.GroupID, CandidateIDs: issue.CandidateIDs, Reason: "preference_required"})
		}
	}
	included := map[int64]bool{}
	releases := make([]int64, 0, len(selected.ReleaseIDs))
	for _, id := range selected.ReleaseIDs {
		stamp, ok := stage.projection.stamps[id]
		if !ok {
			return result, ErrReleaseConflict
		}
		if cfg.Settings.Availability == "complete" {
			complete, err := readLibraryStructureComplete(ctx, tx, id)
			if err != nil {
				return result, err
			}
			if !complete || stamp.count == 0 || ready[id] != stamp.count {
				result.Issues = append(result.Issues, VirtualLibraryIssue{ReleaseID: id, Reason: "release_incomplete"})
				continue
			}
		}
		if stamp.count == 0 {
			result.Issues = append(result.Issues, VirtualLibraryIssue{ReleaseID: id, Reason: "release_no_tracks"})
		}
		included[id] = true
		releases = append(releases, id)
	}
	files := []VirtualFile{}
	for _, f := range stage.files {
		if included[owners[f.TrackID]] {
			files = append(files, f)
		}
	}
	var published []virtualname.Reservation
	if previous != nil && previous.library != nil && previous.library.configID == configID && previous.library.settings.Naming == cfg.Settings.Naming {
		published = previous.library.assignments
	}
	names, err := planLibraryNamesWithNamespaceTx(ctx, tx, cfg, files, published, stored.Settings.Naming == cfg.Settings.Naming)
	if err != nil {
		return result, err
	}
	pub.assignments = names.Assignments
	paths := make(map[[2]int64]string, len(names.Files))
	for _, claim := range names.Files {
		paths[[2]int64{claim.TrackID, claim.HiddenID}] = claim.Path
	}
	if len(paths) != len(files) {
		return result, ErrReleaseConflict
	}
	v := &VirtualSnapshot{store: s, releaseIDs: releases, maxTracks: MaxVirtualSnapshotTracks,
		entries: make(map[string]frozenVirtualTrack, len(files)), resources: stage.resources,
		projection: stage.projection, library: pub, files: []VirtualFile{}, issues: []VirtualIssue{}}
	for _, st := range stage.states {
		if included[owners[st.TrackID]] {
			v.states = append(v.states, st)
		}
	}
	v.stats.Tracks = len(v.states)
	for _, issue := range stage.issues {
		if included[owners[issue.TrackID]] {
			v.issues = append(v.issues, issue)
			result.Issues = append(result.Issues, VirtualLibraryIssue{ReleaseID: owners[issue.TrackID], TrackID: issue.TrackID, Reason: issue.Reason})
		}
	}
	// 仅改变最终目录索引；冻结的字节布局、来源、标签、尺寸及音频依赖保持不变。
	for _, f := range files {
		next, ok := paths[outputIdentity(f)]
		entry, found := stage.entries[f.Path]
		if !ok || !found || entry.file != f {
			return result, ErrReleaseConflict
		}
		entry.file.Path = next
		if _, exists := v.entries[next]; exists {
			return result, ErrReleaseConflict
		}
		v.entries[next] = entry
		v.files = append(v.files, entry.file)
		if f.HTOAConfirmationID > 0 {
			v.stats.Tracks++
		}
	}
	// 实际计算量由 AudioStats 单独报告，不将被排除候选的计算冒充已输出数量。
	if len(files) == len(stage.files) {
		v.stats.Reused, v.stats.Recomputed = stage.stats.Reused, stage.stats.Recomputed
	}
	if draft == nil && len(v.files) > 0 {
		if err = assignLibraryTimesTx(ctx, tx, cfg.ID, v); err != nil {
			return result, err
		}
	}
	if err = v.finalize(); err != nil {
		return result, err
	}
	if draft == nil && len(v.files) > 0 {
		if err = saveLibraryNameReservationsTx(ctx, tx, cfg, names.Reservations); err != nil {
			return result, err
		}
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	result.Snapshot = v
	return result, nil
}

func validateLibraryDraftTx(ctx context.Context, tx *sql.Tx, cfg VirtualLibraryConfig) error {
	_, key, err := libraryName(cfg.Name)
	if err != nil {
		return err
	}
	if err := cfg.Settings.validate(); err != nil {
		return err
	}
	if err := validateLibraryFilterIdentities(ctx, tx, cfg.Settings); err != nil {
		return err
	}
	var conflict bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM virtual_library_config WHERE id<>? AND name_key=?)", cfg.ID, key).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return ErrReleaseConflict
	}
	return nil
}
