package archive

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEDeclaredSilence(t *testing.T) {
	ctx := t.Context()
	s, req, root, data, audio, cueData := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nPREGAP 00:00:01\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 00:00:01\n")
	r, err := s.CreateRelease(ctx, Release{Title: "声明静音"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	req.TargetDiscID = d.ID
	n := int64(1)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	appendPlan, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if len(appendPlan.Hidden) != 1 || appendPlan.Hidden[0] != (cue.Span{Source: -1, Start: 0, End: 588}) || appendPlan.Tracks[0].Samples != 588 {
		t.Fatal("声明静音不得冒充物理 HTOA", appendPlan)
	}
	req.Mode = cue.PrependGap
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	want := []cue.Span{{Source: -1, Start: 0, End: 588}, {Source: 0, Start: 0, End: 588}}
	if !p.Tracks[0].Confirmable || p.Tracks[0].Samples != 1176 || !reflect.DeepEqual(p.Tracks[0].Spans, want) || p.Token == appendPlan.Token {
		t.Fatal("声明静音规划错误", p)
	}
	input := ReviewedCUE{RequestKey: "cue-silence-confirm-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}}
	receipt, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	// 数据库只记录真实物理区间，静音仅保留在固定 CUE 收据。
	var start, end, version, assets int64
	check(t, s.db.QueryRowContext(ctx, "SELECT a.content_version_id,a.start_frame,a.end_frame FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id WHERE l.id=?", receipt.Mappings[0].LinkID).Scan(&version, &start, &end))
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM audio_asset").Scan(&assets))
	if version != req.Audio.VersionID || start != 0 || end != 588 || assets != 1 {
		t.Fatal("声明静音伪造物理资产", version, start, end, assets)
	}
	evidence, err := s.DiscTrackEvidencePage(ctx, d.ID, 0, 1)
	check(t, err)
	if len(evidence) != 1 || evidence[0].DurationState != "fixed" || evidence[0].Samples == nil || *evidence[0].Samples != 1176 || evidence[0].Rate == nil || *evidence[0].Rate != int64(p.Rate) {
		t.Fatal("声明静音未计入固定时长", evidence)
	}
	t.Log("V050_TRACK_SILENCE_DURATION_PASS physical_samples=588 silent_samples=588 logical_samples=1176")
	first, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if first.Stats().Ready != 1 || first.Stats().Recomputed != 1 {
		t.Fatal(first.Stats(), first.Issues())
	}
	check(t, s.Close())
	reopened, err := Open(ctx, data)
	check(t, err)
	defer reopened.Close()
	retry, err := reopened.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, retry) {
		t.Fatal("重启收据不一致")
	}
	snap, err := reopened.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if snap.Stats().Ready != 1 || snap.Stats().Reused != 1 || snap.ID() != first.ID() {
		t.Fatal("暖快照不一致", snap.Stats(), snap.Issues())
	}
	v, err := snap.Open(ctx, snap.Files()[0].Path)
	check(t, err)
	got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, v.Close())
	check(t, err)
	if int64(len(got)) != snap.Files()[0].Size || snap.ResourceStats().ActiveHandles != 0 {
		t.Fatal("派生属性或资源不一致")
	}
	path := filepath.Join(t.TempDir(), "virtual.flac")
	check(t, os.WriteFile(path, got, 0600))
	t.Run("independent_pcm", func(t *testing.T) {
		decoder, err := exec.LookPath("flac")
		if err != nil {
			if os.Getenv("DISCAVIUM_REQUIRE_FLAC") == "1" || (runtime.GOOS == "linux" && os.Getenv("CI") != "") {
				t.Fatal(err)
			}
			t.Skip("独立 FLAC 解码由已安装工具的平台或 Common 强制执行")
		}
		decode := func(path string) []byte {
			t.Helper()
			pcm, err := exec.CommandContext(ctx, decoder, "--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", path).Output()
			check(t, err)
			return pcm
		}
		originalPCM := decode(filepath.Join(root, "A.flac"))
		// 16-bit 双声道，每采样帧4字节。先588静音，再588真实PCM。
		if len(originalPCM) != 1764*4 {
			t.Fatal("原始PCM长度错误")
		}
		expected := append(make([]byte, 588*4), originalPCM[:588*4]...)
		if pcm := decode(path); !bytes.Equal(pcm, expected) {
			t.Fatal("声明静音或物理PCM不一致", len(pcm))
		}
		t.Log("CUE_DECLARED_SILENCE_PCM_PASS physical_samples=588 silent_samples=588 output_samples=1176 independent_decode=true")
	})
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": cueData} {
		current, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(current, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("CUE_DECLARED_SILENCE_PASS physical_samples=588 silent_samples=588 output_samples=1176 assets=1 warm_reuse=true restart=true source_unchanged=true")
}
