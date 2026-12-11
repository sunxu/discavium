package archive

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

// 用实际可独立解码的小型 FLAC，复用生产建档、识别、固定来源和虚拟准备入口。
func TestAdditionalArchiveSourceCombinations(t *testing.T) {
	for _, primary := range []string{"ordinary", "cue"} {
		for _, additional := range []string{"ordinary", "cue"} {
			t.Run(primary+"_"+additional, func(t *testing.T) {
				testAdditionalArchiveSourceCombination(t, primary, additional)
			})
		}
	}
}

func testAdditionalArchiveSourceCombination(t *testing.T, primary, additional string) {
	t.Helper()
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	raw, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	original := map[string][]byte{}
	write := func(name string, content []byte) {
		original[name] = content
		check(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), content, 0600))
	}
	padded := func(n int) []byte {
		out := bytes.Clone(raw[:42])
		out[4] = 0
		out = append(out, 0x81, 0, 0, byte(n))
		out = append(out, make([]byte, n)...)
		return append(out, raw[42:]...)
	}
	for i, kind := range []string{primary, additional} {
		dir := []string{"first", "second"}[i]
		check(t, os.Mkdir(filepath.Join(root, dir), 0700))
		write(dir+"/A.flac", padded(2*i+1))
		if kind == "cue" {
			write(dir+"/B.flac", padded(2*i+2))
			write(dir+"/album.cue", []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n"))
		}
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	type sourceSet struct {
		archive int64
		bind    map[string]CUEBinding
	}
	register := func(dir string) sourceSet {
		var selected []UngroupedSource
		names := map[int64]string{}
		for _, f := range files {
			name := filepath.ToSlash(f.Path)
			if filepath.ToSlash(filepath.Dir(name)) != dir {
				continue
			}
			selected = append(selected, UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID})
			names[f.ID] = filepath.Base(name)
		}
		if len(selected) == 0 {
			t.Fatal("缺少明确扫描来源", dir, files)
		}
		receipt, err := s.ConfirmUngroupedArchive(ctx, ReviewedArchive{RequestKey: "v070-combination-" + dir + "-archive", Name: dir, Sources: selected})
		check(t, err)
		result := sourceSet{archive: receipt.Archive.ID, bind: map[string]CUEBinding{}}
		for _, v := range receipt.Sources {
			result.bind[names[v.LocationID]] = CUEBinding{MemberID: v.MemberID, LocationID: v.LocationID, VersionID: v.VersionID}
		}
		return result
	}
	first, second := register("first"), register("second")
	r, err := s.CreateRelease(ctx, Release{Title: "Source combination"})
	check(t, err)
	one := int64(1)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
	check(t, err)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	local := func(src sourceSet, key string, mapped bool) ReviewedLocalMatch {
		tag := TagSource{MemberID: src.bind["A.flac"].MemberID, VersionID: src.bind["A.flac"].VersionID}
		p, err := s.LocalReleaseCandidates(ctx, src.archive, []TagSource{tag}, r.Title)
		check(t, err)
		if len(p.Candidates) != 1 || len(p.Candidates[0].EvidenceKey) != 64 {
			t.Fatal("本地候选证据缺失", p)
		}
		in := ReviewedLocalMatch{RequestKey: key, ReleaseID: r.ID, EvidenceKey: p.Candidates[0].EvidenceKey, Coverage: "partial", Sources: []TagSource{tag}}
		if mapped {
			in.Mappings = []ReviewedLocalTrack{{TagSource: tag, TrackID: tr.ID}}
		}
		return in
	}
	cueInput := func(src sourceSet, key string) ReviewedCUE {
		req := CUEPreviewRequest{ArchiveID: src.archive, TargetDiscID: d.ID, CUE: src.bind["album.cue"], Audio: src.bind["A.flac"], AdditionalAudio: []CUEBinding{src.bind["B.flac"]}, Mode: cue.AppendGap}
		p, err := s.PreviewCUE(ctx, req)
		check(t, err)
		if len(p.Tracks) != 2 || len(p.Tracks[0].Spans) != 2 {
			t.Fatal("复合 CUE 证据缺失", p)
		}
		return ReviewedCUE{RequestKey: key, Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}}
	}
	const firstKey = "v070-first-source-0001"
	var replay func()
	if primary == "cue" {
		in := cueInput(first, firstKey)
		receipt, err := s.ConfirmCUE(ctx, in)
		check(t, err)
		if len(receipt.Mappings) != 1 || len(receipt.Mappings[0].AdditionalLinkIDs) != 1 {
			t.Fatal("复合来源不完整", receipt)
		}
		replay = func() {
			got, err := s.ConfirmCUE(ctx, in)
			check(t, err)
			if !reflect.DeepEqual(got, receipt) {
				t.Fatal("重启 CUE 回执变化")
			}
		}
	} else {
		in := local(first, firstKey, true)
		receipt, err := s.ConfirmLocalMatch(ctx, first.archive, in)
		check(t, err)
		replay = func() {
			got, err := s.ConfirmLocalMatch(ctx, first.archive, in)
			check(t, err)
			if !reflect.DeepEqual(got, receipt) {
				t.Fatal("重启普通分轨回执变化")
			}
		}
	}
	capture := func() (VirtualFile, []byte) {
		snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
		check(t, err)
		if len(snap.Files()) != 1 || len(snap.Issues()) != 0 {
			t.Fatal("固定输出不可用", snap.Files(), snap.Issues())
		}
		file := snap.Files()[0]
		v, err := snap.Open(ctx, file.Path)
		check(t, err)
		got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
		check(t, v.Close())
		check(t, err)
		return file, got
	}
	before, body := capture()
	links, err := s.TrackAssetLinks(ctx, tr.ID, 0, 100)
	check(t, err)
	epoch := readProjectionTestEpoch(t, s.db, r.ID)
	const secondKey = "v070-second-source-0001"
	if additional == "cue" {
		in := cueInput(second, secondKey)
		if _, err = s.ConfirmCUE(ctx, in); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("已有目标接受附加 CUE 固定音源", err)
		}
	} else {
		in := local(second, secondKey, true)
		if _, err = s.ConfirmLocalMatch(ctx, second.archive, in); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("已有目标接受附加普通固定音源", err)
		}
	}
	associated, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 100)
	check(t, err)
	if len(associated) != 1 || epoch != readProjectionTestEpoch(t, s.db, r.ID) {
		t.Fatal("失败事务改变归属或投影", associated)
	}
	// 复用既有明确归属入口，无需创建第二套连续任务或恢复机制。
	if additional == "cue" {
		_, err = s.ConfirmArchiveRelease(ctx, second.archive, r.ID, "partial")
		check(t, err)
	} else {
		_, err = s.ConfirmLocalMatch(ctx, second.archive, local(second, secondKey, false))
		check(t, err)
	}
	associated, err = s.ArchiveReleaseLinks(ctx, r.ID, 0, 100)
	check(t, err)
	if len(associated) != 2 {
		t.Fatal("独立附加档案归属缺失", associated)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	replay()
	after, afterBody := capture()
	afterLinks, err := s.TrackAssetLinks(ctx, tr.ID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(links, afterLinks) || before.Path != after.Path || before.Size != after.Size || !bytes.Equal(body, afterBody) {
		t.Fatal("附加档案或重启改变固定来源及输出", afterLinks)
	}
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
		want := decode(filepath.Join(root, "first", "A.flac"))
		if primary == "cue" {
			want = append(want, decode(filepath.Join(root, "first", "B.flac"))[:588*4]...)
		}
		oldPath, newPath := filepath.Join(t.TempDir(), "before.flac"), filepath.Join(t.TempDir(), "after.flac")
		check(t, os.WriteFile(oldPath, body, 0600))
		check(t, os.WriteFile(newPath, afterBody, 0600))
		if !bytes.Equal(decode(oldPath), want) || !bytes.Equal(decode(newPath), want) {
			t.Fatal("独立 PCM 与固定来源不符")
		}
		t.Logf("V070_SOURCE_COMBINATION_PCM_PASS primary=%s additional=%s independent_decode=true samples=%d", primary, additional, len(want)/4)
	})
	if primary == "ordinary" && additional == "cue" {
		// 两种真实确认入口在同一尚未占用的轨位竞争；只有一个事务可以成功。
		r, err = s.CreateRelease(ctx, Release{Title: "Source race"})
		check(t, err)
		d, err = s.CreateDisc(ctx, Disc{ReleaseID: r.ID, Number: &one})
		check(t, err)
		tr, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
		check(t, err)
		ordinary := local(first, "v070-concurrent-local-0001", true)
		sheet := cueInput(second, "v070-concurrent-cue-0001")
		start := make(chan struct{})
		results := make(chan error, 2)
		go func() {
			<-start
			_, e := s.ConfirmLocalMatch(ctx, first.archive, ordinary)
			results <- e
		}()
		go func() {
			<-start
			_, e := s.ConfirmCUE(ctx, sheet)
			results <- e
		}()
		close(start)
		success := 0
		for range 2 {
			e := <-results
			if e == nil {
				success++
			} else if !errors.Is(e, ErrReleaseConflict) {
				t.Fatal("竞争失败原因错误", e)
			}
		}
		related, err := s.ArchiveReleaseLinks(ctx, r.ID, 0, 100)
		check(t, err)
		if success != 1 || len(related) != 1 {
			t.Fatal("竞争未保持唯一胜者与原子归属", success, related)
		}
		capture()
		t.Log("V070_SOURCE_CONCURRENT_PASS ordinary_cue=true exactly_one=true no_partial_attribution=true output_ready=true")
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		check(t, err)
		if !bytes.Equal(want, got) {
			t.Fatal("原件变化", name)
		}
	}
	t.Logf("V070_SOURCE_COMBINATION_PASS primary=%s additional=%s rejected=true attach_only=true rollback=true restart=true receipt=true path_size_bytes_unchanged=true source_unchanged=true", primary, additional)
}
