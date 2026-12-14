package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

// 外部文件变化不更新SQLite代际；验证冻结投影仍须现场检查，
// 缺失/冲突不得成为永久命中，恢复原件后重新准备。
func TestProjectionSiteRecovery(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, audio, cueData := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\nTRACK 02 AUDIO\nINDEX 01 00:00:02\n")
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "现场恢复"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n := int64(1)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	req.TargetDiscID, req.Mode, req.ShowShortHTOA = d.ID, cue.AppendGap, true
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	_, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "projection-site-recovery-01", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}})
	check(t, err)
	ids := []int64{r.ID}
	initial, rebuilt, err := s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if rebuilt.RebuiltReleases != 1 || initial.Stats().Ready != 2 {
		t.Fatal("首次准备", rebuilt, initial.Stats())
	}
	originalGen, err := readProjectionGeneration(ctx, s.db, r.ID)
	check(t, err)
	path := filepath.Join(root, "A.flac")
	// 真实暖投影 + HTOA：不扫描音频；观察值缺失时仍必须执行原完整帧核验。
	warm, work, err := s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if warm.ID() != initial.ID() || work.Work.FrameScanAttempts != 0 || work.Work.FrameIndexBuilds != 0 || work.Work.FrozenSiteChecks != 2 {
		t.Fatal("暖证据未实现零帧扫描", work)
	}
	for _, e := range warm.entries {
		if len(e.frameChanges) == 0 {
			t.Fatal("正式测试文件系统无可靠变化观察值")
		}
		e.frameChanges = nil
		resources := newVirtualResources(s.virtualConfig)
		check(t, s.verifyProjectionSite(ctx, resources, e))
		if resources.preparationWork().FrameScanAttempts == 0 {
			t.Fatal("无观察值仍跳过完整核验")
		}
	}
	// 原件被原地改写，大小、mtime、inode 均保持原值。旧快照与新准备都必须拒绝。
	audioInfo, err := os.Stat(path)
	check(t, err)
	corrupt := bytes.Clone(audio)
	corrupt[len(corrupt)-1] ^= 1
	time.Sleep(20 * time.Millisecond)
	check(t, os.WriteFile(path, corrupt, 0600))
	check(t, os.Chtimes(path, audioInfo.ModTime(), audioInfo.ModTime()))
	changedInfo, err := os.Stat(path)
	check(t, err)
	if !os.SameFile(audioInfo, changedInfo) || audioInfo.Size() != changedInfo.Size() || !audioInfo.ModTime().Equal(changedInfo.ModTime()) {
		t.Fatal("同身份同大小同 mtime 反例未成立")
	}
	bad, _, err := s.prepareProjectedSnapshot(ctx, ids)
	if err == nil && bad.Stats().Ready != 0 {
		t.Fatal("被改写的音频仍发布")
	}
	for _, f := range warm.Files() {
		h, err := warm.Open(ctx, f.Path)
		if err == nil {
			h.Close()
			t.Fatal("旧快照打开被改写的音频")
		}
	}
	check(t, os.WriteFile(path, audio, 0600))
	check(t, os.Chtimes(path, audioInfo.ModTime(), audioInfo.ModTime()))
	restored, _, err := s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if restored.ID() != initial.ID() {
		t.Fatal("恢复原件后输出不一致")
	}
	t.Log("V805_FRAME_WITNESS_PASS warm_zero=true htoa=true missing_witness_full_check=true same_size_same_mtime_mutation_rejected=true old_open_rejected=true restored=true")
	check(t, os.Rename(path, path+".probe"))
	missing, rebuilt, err := s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if rebuilt.RebuiltReleases != 1 || missing.Stats().Ready != 0 || missing.Stats().Unavailable != 1 {
		t.Fatal("缺失源复用", rebuilt, missing.Stats())
	}
	gen, err := readProjectionGeneration(ctx, s.db, r.ID)
	check(t, err)
	if gen != originalGen {
		t.Fatal("外部改动不应依赖业务代际")
	}
	check(t, os.Rename(path+".probe", path))
	recovered, rebuilt, err := s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if rebuilt.RebuiltReleases != 1 || recovered.ID() != initial.ID() || !reflect.DeepEqual(recovered.Files(), initial.Files()) {
		t.Fatal("原件恢复未重新准备", rebuilt)
	}
	check(t, recovered.validateFull(ctx))
	// 同大小、mtime恢复的CUE正文变化必须被完整摘要拒绝。
	cuePath := filepath.Join(root, "A.cue")
	st, err := os.Stat(cuePath)
	check(t, err)
	changed := bytes.Replace(cueData, []byte("00:00:02"), []byte("00:00:03"), 1)
	if bytes.Equal(changed, cueData) || len(changed) != len(cueData) {
		t.Fatal("夹具无效")
	}
	check(t, os.WriteFile(cuePath, changed, 0600))
	check(t, os.Chtimes(cuePath, st.ModTime(), st.ModTime()))
	conflict, rebuilt, err := s.prepareProjectedSnapshot(ctx, ids)
	if err == nil && (rebuilt.RebuiltReleases != 1 || conflict.Stats().Ready != 0) {
		t.Fatal("修改后的CUE仍被发布", rebuilt, conflict.Stats())
	}
	check(t, os.WriteFile(cuePath, cueData, 0600))
	check(t, os.Chtimes(cuePath, st.ModTime(), st.ModTime()))
	recovered, _, err = s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if recovered.ID() != initial.ID() {
		t.Fatal("CUE恢复后结果变化")
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": cueData} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(raw, want) {
			t.Fatal("原件未恢复", name)
		}
	}
	t.Log("PROJECTION_SITE_RECOVERY_PASS same_generation=true missing_rejected=true cue_change_rejected=true recovered=true exact_id=true originals=true")
}

func checkProjectedSnapshot(t *testing.T, s *Store, releases []int64, old *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	// 从真正空投影开始，验证冷路径的批量准备。
	_, err := s.db.ExecContext(ctx, "DELETE FROM virtual_projection_manifest")
	check(t, err)
	cold, stats, err := s.prepareProjectedSnapshot(ctx, releases)
	check(t, err)
	if stats.RebuiltReleases != len(releases) || stats.ReusedReleases != 0 || cold.ID() != old.ID() {
		t.Fatal("首次准备不等价", stats)
	}
	check(t, cold.validateFull(ctx))
	warm, stats, err := s.prepareProjectedSnapshot(ctx, releases)
	check(t, err)
	if stats.ReusedReleases != len(releases) || stats.RebuiltReleases != 0 || warm.ID() != cold.ID() || !reflect.DeepEqual(warm.files, cold.files) || !reflect.DeepEqual(warm.entries, cold.entries) {
		t.Fatal("暖准备不等价", stats)
	}
	check(t, warm.validateFull(ctx))
	expected, err := s.loadReleaseProjections(ctx, releases)
	check(t, err)
	check(t, s.SetMetadataFields(ctx, "release", releases[0], MetadataFields{Genres: []string{"Incremental"}}))
	if err := s.validatePreparedProjectionGenerations(ctx, releases, projectionStamps(expected)); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧准备未拒绝", err)
	}
	next, stats, err := s.prepareProjectedSnapshot(ctx, releases)
	check(t, err)
	if stats.RebuiltReleases != 1 || stats.ReusedReleases != len(releases)-1 {
		t.Fatal("局部重建不符", stats)
	}
	oracle, err := s.PrepareVirtualSnapshot(ctx, releases)
	check(t, err)
	if next.ID() != oracle.ID() || !reflect.DeepEqual(next.files, oracle.files) || !reflect.DeepEqual(next.issues, oracle.issues) {
		t.Fatal("增量与全量不等价")
	}
	check(t, next.validateFull(ctx))
	s.prepareSlot <- struct{}{}
	_, _, err = s.prepareProjectedSnapshot(ctx, releases)
	<-s.prepareSlot
	if !errors.Is(err, ErrVirtualPreparationBusy) {
		t.Fatal("准备槽绕过", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := s.prepareProjectedSnapshot(cancelled, releases); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未拒绝", err)
	}
	t.Logf("PROJECTION_PREPARE_PASS releases=%d tracks=%d cold_all=true warm_zero=true local_one=true old_validate=true exact_id=true stale_rejected=true busy=true cancelled=true", len(releases), next.Stats().Tracks)
}

// 真实确认曲目夹具（复合与独立来源）验证第二批写入失败不发布，
// 完整首批可复用。清除的仅是可重建属性和投影。
func checkProjectedChunkRecovery(t *testing.T, s *Store, ids []int64, oracle *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, "DELETE FROM virtual_projection_manifest; DELETE FROM virtual_track_attribute")
	check(t, err)
	n := projectionColdBatchReleases
	if len(ids) <= n+1 {
		t.Fatal("夹具不足")
	}
	_, err = s.db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER projection_test_abort
 BEFORE INSERT ON virtual_projection_manifest WHEN NEW.release_id=%d
 BEGIN SELECT RAISE(ABORT,'injected second chunk failure'); END`, ids[n+1]))
	check(t, err)
	v, stats, err := s.prepareProjectedSnapshot(ctx, ids)
	if err == nil || v != nil || stats.RebuiltReleases != n {
		t.Fatal("故障批次错误发布或提交数量不符", stats, err)
	}
	got, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	for i, id := range ids {
		if got[id].hit != (i < n) {
			t.Fatal("批次提交错误", id)
		}
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER projection_test_abort")
	check(t, err)
	v, stats, err = s.prepareProjectedSnapshot(ctx, ids)
	check(t, err)
	if stats.ReusedReleases != n || stats.RebuiltReleases != len(ids)-n ||
		v.ID() != oracle.ID() || !reflect.DeepEqual(v.files, oracle.files) || !reflect.DeepEqual(v.entries, oracle.entries) {
		t.Fatal("批次恢复与完整准备不一致", stats)
	}
	check(t, v.validateFull(ctx))
	check(t, v.Validate(ctx))
	t.Logf("PROJECTION_COLD_BATCH_RECOVERY_PASS releases=%d tracks=%d reused=%d rebuilt=%d failed_batch_hidden=true no_partial_publication=true exact_id=true exact_entries=true old_validate=true", len(ids), v.Stats().Tracks, stats.ReusedReleases, stats.RebuiltReleases)
}

func TestProjectionColdBatchBounds(t *testing.T) {
	ids := make([]int64, 130)
	batch := make(map[int64]*releaseProjectionBatch)
	for i := range ids {
		ids[i] = int64(i + 1)
		batch[ids[i]] = &releaseProjectionBatch{count: 8}
	}
	if got := projectionColdBatchEnd(ids, 0, batch); got != 128 {
		t.Fatal("发行与曲目上限", got)
	}
	batch[ids[0]].count = 100000
	if got := projectionColdBatchEnd(ids, 0, batch); got != 1 {
		t.Fatal("不得拆分大发行版", got)
	}
	batch[ids[0]].count = 1020
	if got := projectionColdBatchEnd(ids, 0, batch); got != 1 {
		t.Fatal("曲目上限", got)
	}
	for _, item := range batch {
		item.count = 0
	}
	if got := projectionColdBatchEnd(ids, 0, batch); got != 128 {
		t.Fatal("空发行版仍受数量约束", got)
	}
	t.Log("PROJECTION_COLD_BATCH_BOUNDS_PASS releases=true tracks=true large_release_atomic=true empty_bounded=true")
}
