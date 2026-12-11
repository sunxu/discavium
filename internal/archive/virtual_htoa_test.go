package archive

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

func TestVirtualHTOAProjection(t *testing.T) {
	for _, spec := range []struct {
		name  string
		mode  cue.GapMode
		short bool
		ready int
	}{{"default_short", cue.AppendGap, false, 1}, {"explicit_short", cue.AppendGap, true, 2}, {"prepend", cue.PrependGap, true, 1}, {"omit", cue.OmitGap, true, 1}} {
		t.Run(spec.name, func(t *testing.T) {
			ctx := t.Context()
			s, req, root, _, audio, cueData := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\nTRACK 02 AUDIO\nINDEX 01 00:00:02\n")
			r, err := s.CreateRelease(ctx, Release{Title: "HTOA"})
			check(t, err)
			d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
			check(t, err)
			n := int64(1)
			title := "正式曲目01"
			tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
			check(t, err)
			req.TargetDiscID, req.Mode, req.ShowShortHTOA = d.ID, spec.mode, spec.short
			p, err := s.PreviewCUE(ctx, req)
			check(t, err)
			input := ReviewedCUE{RequestKey: "htoa-projection-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}}
			receipt, err := s.ConfirmCUE(ctx, input)
			check(t, err)
			before, err := s.VirtualTrackAttributes(ctx, tr.ID)
			check(t, err)
			first, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
			check(t, err)
			generation, err := readProjectionGeneration(ctx, s.db, r.ID)
			check(t, err)
			warm, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
			check(t, err)
			checkFrozenProjectionRoundtrip(t, s, warm)
			checkReleaseProjectionStorage(t, s, warm, generation)
			if first.Stats().Ready != spec.ready || first.ID() != warm.ID() || warm.Stats().Reused != 1 {
				t.Fatal("快照及普通属性不符", first.Stats(), warm.Stats())
			}
			after, err := s.VirtualTrackAttributes(ctx, tr.ID)
			check(t, err)
			if before.Dependency != after.Dependency || before.Layout != after.Layout || !after.Reused {
				t.Fatal("00轨覆盖普通派生属性")
			}
			for _, table := range []string{"release_track", "audio_asset", "track_asset_link", "virtual_track_attribute"} {
				var count int
				check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
				if count != 1 {
					t.Fatal("派生轨创建收藏事实", table, count)
				}
			}
			page := warm.FilesPage(0, 1)
			if len(page) != 1 || page[0].TrackID != tr.ID || page[0].CursorID != 0 {
				t.Fatal("普通游标改变", page)
			}
			second := warm.FilesPage(tr.ID, 1)
			if spec.ready == 2 {
				if len(second) != 1 || second[0].HTOAConfirmationID <= 0 || second[0].TrackID != tr.ID || second[0].CursorID <= tr.ID || second[0].Source.AssetID != 0 || !strings.Contains(second[0].Path, "/00 - HTOA") || len(warm.FilesPage(second[0].CursorID, 1)) != 0 {
					t.Fatal("独立00分页或身份不符", second)
				}
				f := second[0]
				v, err := warm.Open(ctx, f.Path)
				check(t, err)
				got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
				check(t, v.Close())
				check(t, err)
				meta, err := flac.Parse(bytes.NewReader(got), int64(len(got)))
				check(t, err)
				if meta.TotalSamples != 588 || int64(len(got)) != f.Size || meta.FrameOffset != f.HeaderSize {
					t.Fatal("00采样或大小不符")
				}
				_, err = flac.BuildFrameIndex(ctx, bytes.NewReader(got), int64(len(got)), 1<<20)
				check(t, err)
				if warm.ResourceStats().ActiveHandles != 0 || warm.ResourceStats().HeaderBytes != 0 {
					t.Fatal("00资源未释放")
				}
				if _, err := s.prepareVirtualSnapshot(ctx, []int64{r.ID}, 1, 1); !errors.Is(err, ErrInvalidReleaseData) {
					t.Fatal("00未计入快照容量", err)
				}
				check(t, s.EndTrackAsset(ctx, receipt.Mappings[0].LinkID))
				if err := warm.Validate(ctx); !errors.Is(err, ErrReleaseConflict) {
					t.Fatal("旧快照未发现确认解除", err)
				}
				next, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
				check(t, err)
				if next.Stats().Ready != 0 {
					t.Fatal("解除后仍生成00")
				}
				t.Log("CUE_HTOA_PROJECTION_PASS exact_samples=588 no_collection_write=true ordinary_attribute=true distinct_cursor=true capacity=true history=true released=true")
			} else if len(second) != 0 {
				t.Fatal("策略不应输出00", second)
			}
			for name, want := range map[string][]byte{"A.flac": audio, "A.cue": cueData} {
				got, err := os.ReadFile(filepath.Join(root, name))
				check(t, err)
				if !bytes.Equal(got, want) {
					t.Fatal("原件变化", name)
				}
			}
		})
	}
}
