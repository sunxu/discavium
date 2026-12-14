package archive

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/virtualname"
)

func TestConfiguredPreparationRenamesFrozenAudio(t *testing.T) {
	ctx := t.Context()
	s, req, _, _, _, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	date := "2021"
	r, err := s.CreateRelease(ctx, Release{Title: "Album", Date: &date})
	check(t, err)
	one, two := int64(1), int64(2)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	var mappings []CUETrackMapping
	for _, n := range []int64{one, two} {
		title := "Song"
		tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
		check(t, err)
		mappings = append(mappings, CUETrackMapping{Number: int(n), TrackID: tr.ID})
	}
	req.TargetDiscID = d.ID
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{DeclaredTotal: &one}))
	check(t, s.SetMetadataFields(ctx, "disc", d.ID, MetadataFields{DeclaredTotal: &two}))
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	_, err = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "configured-naming-confirm-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings})
	check(t, err)
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	check(t, err)
	cfg := configs[0]
	cfg.Settings.Availability = "complete"
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	first, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, nil)
	check(t, err)
	if first.Snapshot == nil || len(first.Snapshot.Files()) != 2 || len(first.Issues) != 0 {
		t.Fatal("首次准备不符", first)
	}
	oldFile := first.Snapshot.Files()[0]
	old, err := first.Snapshot.Open(ctx, oldFile.Path)
	check(t, err)
	defer old.Close()
	oldBytes, err := io.ReadAll(io.NewSectionReader(old, 0, old.Size()))
	check(t, err)
	cfg.Settings.Naming, err = virtualname.Preset("year")
	check(t, err)
	preview, err := s.PreviewVirtualLibrarySnapshot(ctx, cfg, first.Snapshot)
	check(t, err)
	if len(preview.Snapshot.Files()) != 2 || preview.Snapshot.ID() == first.Snapshot.ID() {
		t.Fatal("未保存草稿未产生独立拟输出")
	}
	saved, err := s.VirtualLibraryConfig(ctx, cfg.ID)
	check(t, err)
	if saved.Revision != cfg.Revision || saved.Settings.Naming == cfg.Settings.Naming {
		t.Fatal("预览写入了草稿")
	}
	if err := preview.Snapshot.Validate(ctx); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未保存预览可直接发布", err)
	}
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	if err = first.Snapshot.Validate(ctx); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧候选仍可重新发布", err)
	}
	next, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, first.Snapshot)
	check(t, err)
	if next.RebuiltReleases != 0 || next.ReusedReleases != 1 || next.AudioStats.Recomputed != 0 || next.AudioStats.Reused != 2 {
		t.Fatal("命名修改未复用冻结音频", next.AudioStats, next.ReusedReleases, next.RebuiltReleases)
	}
	previous := map[int64]VirtualFile{}
	for _, f := range first.Snapshot.Files() {
		previous[f.TrackID] = f
	}
	for _, f := range next.Snapshot.Files() {
		before, ok := previous[f.TrackID]
		if !ok || before.Path == f.Path || before.Dependency != f.Dependency || before.Size != f.Size || before.HeaderSize != f.HeaderSize || before.Source != f.Source {
			t.Fatal("命名改变音频依赖", before, f)
		}
		if f.TrackID == oldFile.TrackID {
			handle, err := next.Snapshot.Open(ctx, f.Path)
			check(t, err)
			body, err := io.ReadAll(io.NewSectionReader(handle, 0, handle.Size()))
			check(t, err)
			check(t, handle.Close())
			if !bytes.Equal(oldBytes, body) {
				t.Fatal("新路径的实际输出字节变化")
			}
		}
	}
	againBytes, err := io.ReadAll(io.NewSectionReader(old, 0, old.Size()))
	check(t, err)
	if !bytes.Equal(oldBytes, againBytes) {
		t.Fatal("旧已打开句柄发生变化")
	}
	cfg.Name = "Only rename config"
	cfg, err = s.SaveVirtualLibraryConfig(ctx, cfg)
	check(t, err)
	check(t, next.Snapshot.Validate(ctx))
	again, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, next.Snapshot)
	check(t, err)
	if again.Snapshot.ID() != next.Snapshot.ID() {
		t.Fatal("仅配置名称改变导致输出刷新")
	}
	if next.AudioWork.FrozenSiteChecks != 2 || next.AudioWork.SampleViewBuilds != 0 || next.AudioWork.OrdinaryLayoutBuilds != 0 || next.AudioWork.FrameScanAttempts != 0 || next.AudioWork.FrameIndexBuilds != 0 {
		t.Fatal("实际工作量统计不符", next.AudioWork)
	}
	t.Logf("V805_CONFIGURED_NAMING_WORK frame_scans=%d index_builds=%d sample_view_builds=%d ordinary_layout_builds=%d site_checks=%d", next.AudioWork.FrameScanAttempts, next.AudioWork.FrameIndexBuilds, next.AudioWork.SampleViewBuilds, next.AudioWork.OrdinaryLayoutBuilds, next.AudioWork.FrozenSiteChecks)
	t.Log("V805_CONFIGURED_NAMING_REUSE_PASS tracks=2 rebuilt_releases=0 audio_layout_recomputed=0 dependency_unchanged=true bytes_equal=true old_handle=true config_name_neutral=true")
}
