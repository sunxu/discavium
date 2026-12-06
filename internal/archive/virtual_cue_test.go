package archive

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

func TestCUEVirtualSnapshot(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, audio, cueData := cueAuthorizedFixture(t, cue.EncodingUTF16LE)
	r, e := s.CreateRelease(ctx, Release{Title: "CUE virtual"})
	check(t, e)
	d, e := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, e)
	req.TargetDiscID = d.ID
	var mappings []CUETrackMapping
	for _, n := range []int64{1, 2} {
		title := "虚拟音轨"
		tr, e := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
		check(t, e)
		mappings = append(mappings, CUETrackMapping{int(n), tr.ID})
	}
	p, e := s.PreviewCUE(ctx, req)
	check(t, e)
	_, e = s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "cue-virtual-test-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings})
	check(t, e)
	first, e := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, e)
	if first.Stats().Ready != 2 || first.Stats().Recomputed != 2 || first.ResourceStats().IndexCount != 1 {
		t.Fatal(first.Stats(), first.ResourceStats(), first.Issues())
	}
	next, e := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, e)
	if next.Stats().Reused != 2 || next.ID() != first.ID() {
		t.Fatal("属性未复用", next.Stats())
	}
	var opened []*VirtualTrack
	for _, f := range next.Files() {
		v, e := next.Open(ctx, f.Path)
		check(t, e)
		opened = append(opened, v)
		defer v.Close()
		b, e := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
		check(t, e)
		m, e := flac.Parse(bytes.NewReader(b), int64(len(b)))
		check(t, e)
		want := uint64(588)
		if f.TrackID == mappings[1].TrackID {
			want = 1176
		}
		if m.TotalSamples != want || v.Size() != f.Size || v.HeaderSize() != f.HeaderSize || m.FrameOffset != f.HeaderSize {
			t.Fatal("分轨大小或采样不符", m, f)
		}
		_, e = flac.BuildFrameIndex(ctx, bytes.NewReader(b), int64(len(b)), 1<<20)
		check(t, e)
		direct, e := s.OpenVirtualTrack(ctx, f.TrackID)
		check(t, e)
		got, e := io.ReadAll(io.NewSectionReader(direct, 0, direct.Size()))
		check(t, e)
		check(t, direct.Close())
		if !bytes.Equal(got, b) {
			t.Fatal("直接和快照输出不一致")
		}
	}
	stats := next.ResourceStats()
	if stats.ActiveHandles != 2 || stats.IndexCount != 1 || stats.HeaderBytes <= 0 || stats.IndexReservedBytes != 0 {
		t.Fatal(stats)
	}
	for _, v := range opened {
		check(t, v.Close())
	}
	if stats := next.ResourceStats(); stats.ActiveHandles != 0 || stats.HeaderBytes != 0 || stats.IndexReservedBytes != 0 {
		t.Fatal("资源未释放", stats)
	}
	after, e := os.ReadFile(filepath.Join(root, "A.flac"))
	check(t, e)
	if !bytes.Equal(after, audio) {
		t.Fatal("原始音频变化")
	}
	path := filepath.Join(root, "A.cue")
	after, e = os.ReadFile(path)
	check(t, e)
	if !bytes.Equal(after, cueData) {
		t.Fatal("原始CUE变化")
	}
	st, e := os.Stat(path)
	check(t, e)
	changed := bytes.Clone(cueData)
	changed[len(changed)-4] ^= 1
	check(t, os.WriteFile(path, changed, 0600))
	check(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	if v, e := next.Open(ctx, next.Files()[0].Path); !errors.Is(e, ErrReleaseConflict) {
		if v != nil {
			v.Close()
		}
		t.Fatal("变化CUE未拒绝", e)
	}
	stale, e := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, e)
	if stale.Stats().Ready != 0 || stale.Stats().Unavailable != 2 {
		t.Fatal("变化证据仍发布", stale.Stats())
	}
	t.Log("CUE_VIRTUAL_SNAPSHOT_PASS tracks=2 attributes_reused=true shared_index=true exact_size=true direct_equal=true source_unchanged=true stale_cue_rejected=true resources_released=true")
}
