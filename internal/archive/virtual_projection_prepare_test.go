package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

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
	_, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "projection-site-recovery-01", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{1, tr.ID}}})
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
	// 从真正空投影开始，验证冷路径为一次批量准备。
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
