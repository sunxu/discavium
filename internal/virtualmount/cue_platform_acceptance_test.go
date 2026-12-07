package virtualmount

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
)

// 复用 D03 的实际驱动入口；另用非帧对齐的已确认 CUE 验证分轨，不代替全轨 D03。
func TestRealCUEMountAcceptance(t *testing.T) {
	t.Run("single_file", func(t *testing.T) { testRealCUEMount(t, false, false, false) })
	t.Run("declared_silence", func(t *testing.T) { testRealCUEMount(t, true, false, false) })
	t.Run("composite", func(t *testing.T) { testRealCUEMount(t, false, true, false) })
	t.Run("htoa", func(t *testing.T) { testRealCUEMount(t, false, false, true) })
}

func testRealCUEMount(t *testing.T, silence, composite, htoa bool) {
	if os.Getenv("DISCAVIUM_TEST_MOUNT") != "1" {
		t.Skip("真实 CUE 挂载需显式 DISCAVIUM_TEST_MOUNT=1 与平台驱动")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	temp, err := os.MkdirTemp("", "discavium-cue-mount-")
	must(err)
	temp, err = filepath.EvalSymlinks(temp)
	must(err)
	root, data, point := filepath.Join(temp, "source"), filepath.Join(temp, "data"), filepath.Join(temp, "mount")
	var store *archive.Store
	var manager *Manager
	waitUnmount := func() error {
		until := time.Now().Add(5 * time.Second)
		for {
			c, stop := context.WithTimeout(context.Background(), 5*time.Second)
			err := manager.Unmount(c)
			stop()
			if !errors.Is(err, ErrBusy) || time.Now().After(until) {
				return err
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	defer func() {
		if manager != nil && manager.Status().State != "idle" {
			if err := waitUnmount(); err != nil || manager.Status().State != "idle" {
				t.Errorf("CUE 正常卸载未确认，保留隔离目录 %s: %v", temp, err)
				return
			}
		}
		if store != nil {
			if err := store.Close(); err != nil {
				t.Error(err)
				return
			}
		}
		if err := os.RemoveAll(temp); err != nil {
			t.Error(err)
		}
	}()
	must(os.Mkdir(root, 0700))
	must(os.Mkdir(data, 0700))
	if runtime.GOOS != "windows" {
		must(os.Mkdir(point, 0700))
	}
	samples, split := 13230, 7*588
	const hidden = 6*44100 + 588
	playerScript := os.Getenv("DISCAVIUM_TEST_MPD_SCRIPT")
	python := "python3"
	if runtime.GOOS == "windows" {
		playerScript = os.Getenv("DISCAVIUM_TEST_WINDOWS_PLAYER_SCRIPT")
		python = "python"
	}
	player := htoa && playerScript != ""
	if htoa {
		samples += hidden
		split += hidden
	}
	if player {
		samples += 6 * 44100
		split += 3 * 44100
	}
	pcm := make([]byte, samples*4)
	for j := 0; j < samples; j++ {
		binary.LittleEndian.PutUint16(pcm[j*4:], uint16(j*17+j/13))
		binary.LittleEndian.PutUint16(pcm[j*4+2:], uint16(j*31+j/19))
	}
	rawPath, source, cuePath := filepath.Join(temp, "source.raw"), filepath.Join(root, "album.flac"), filepath.Join(root, "album.cue")
	must(os.WriteFile(rawPath, pcm, 0600))
	decoder, err := exec.LookPath("flac")
	must(err)
	cmd := exec.CommandContext(ctx, decoder, "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-b4096", "-o", source, rawPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("独立编码失败：%v %s", err, out)
	}
	original, err := os.ReadFile(source)
	must(err)
	var secondPCM, secondOriginal []byte
	secondSource := filepath.Join(root, "second.flac")
	if composite {
		// 与第一来源 PCM 不同，独立编码第二个整轨；非对齐拼接必须保持真实顺序。
		secondPCM = bytes.Clone(pcm)
		for i := range secondPCM {
			secondPCM[i] ^= 0x5a
		}
		must(os.WriteFile(rawPath, secondPCM, 0600))
		cmd := exec.CommandContext(ctx, decoder, "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-b4096", "-o", secondSource, rawPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("第二来源独立编码失败：%v %s", err, out)
		}
		secondOriginal, err = os.ReadFile(secondSource)
		must(err)
	}
	cueData := []byte{0xff, 0xfe}
	cueText := "REM 中文专辑\r\nFILE \"album.flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 01 00:00:00\r\nTRACK 02 AUDIO\r\nINDEX 01 00:00:07\r\n"
	const gap = 588
	if silence {
		cueText = "REM 中文专辑\r\nFILE \"album.flac\" WAVE\r\nTRACK 01 AUDIO\r\nPREGAP 00:00:01\r\nINDEX 01 00:00:00\r\nTRACK 02 AUDIO\r\nINDEX 01 00:00:07\r\n"
	}
	if composite {
		cueText = "REM 中文专辑\r\nFILE \"album.flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 01 00:00:00\r\nFILE \"second.flac\" WAVE\r\nTRACK 02 AUDIO\r\nINDEX 00 00:00:00\r\nINDEX 01 00:00:07\r\n"
	}
	if htoa {
		cueText = "REM 中文专辑\r\nFILE \"album.flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 00 00:00:00\r\nINDEX 01 00:06:01\r\nTRACK 02 AUDIO\r\nINDEX 01 00:06:08\r\n"
	}
	if player {
		cueText = "REM 中文专辑\r\nFILE \"album.flac\" WAVE\r\nTRACK 01 AUDIO\r\nINDEX 00 00:00:00\r\nINDEX 01 00:06:01\r\nTRACK 02 AUDIO\r\nINDEX 01 00:09:08\r\n"
	}
	for _, r := range utf16.Encode([]rune(cueText)) {
		cueData = binary.LittleEndian.AppendUint16(cueData, r)
	}
	must(os.WriteFile(cuePath, cueData, 0600))
	store, err = archive.Open(ctx, data)
	must(err)
	_, err = store.Scan(ctx, root, false)
	must(err)
	files, err := store.List(ctx, 0, 100)
	must(err)
	wantFiles := 2
	if composite {
		wantFiles++
	}
	if len(files) != wantFiles {
		t.Fatal("扫描源数量不符", files)
	}
	group, err := store.CreateGroup(ctx, "CUE 实挂夹具")
	must(err)
	for _, f := range files {
		must(store.AddMember(ctx, group.ID, f.OriginalFileID))
	}
	members, err := store.Members(ctx, group.ID, 0, 100)
	must(err)
	req := archive.CUEPreviewRequest{ArchiveID: group.ID, Mode: cue.AppendGap}
	if silence {
		req.Mode = cue.PrependGap
	}
	for _, f := range files {
		var member int64
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				member = m.ID
			}
		}
		b := archive.CUEBinding{MemberID: member, LocationID: f.ID, VersionID: f.VersionID}
		switch f.Path {
		case "album.flac":
			req.Audio = b
		case "second.flac":
			req.AdditionalAudio = []archive.CUEBinding{b}
		case "album.cue":
			req.CUE = b
		default:
			t.Fatal("意外源路径", f.Path)
		}
	}
	release, err := store.CreateRelease(ctx, archive.Release{Title: "CUE 实挂"})
	must(err)
	disc, err := store.CreateDisc(ctx, archive.Disc{ReleaseID: release.ID})
	must(err)
	req.TargetDiscID = disc.ID
	coverPath := filepath.Join(temp, "cover.png")
	if player {
		img := image.NewRGBA(image.Rect(0, 0, 16, 16))
		img.Set(3, 4, color.RGBA{R: 123, G: 45, B: 67, A: 255})
		var buf bytes.Buffer
		must(png.Encode(&buf, img))
		must(os.WriteFile(coverPath, buf.Bytes(), 0600))
		_, err := store.UploadCover(ctx, "release", release.ID, buf.Bytes())
		must(err)
	}
	var mappings []archive.CUETrackMapping
	wantPCM := make(map[int64][]byte)
	for _, n := range []int64{1, 2} {
		title := "管理曲目"
		tr, err := store.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: disc.ID, Number: &n, Title: &title})
		must(err)
		mappings = append(mappings, archive.CUETrackMapping{Number: int(n), TrackID: tr.ID})
		if n == 1 {
			wantPCM[tr.ID] = pcm[:split*4]
			if silence {
				wantPCM[tr.ID] = append(make([]byte, gap*4), pcm[:split*4]...)
			}
		} else {
			wantPCM[tr.ID] = pcm[split*4:]
		}
		if htoa && n == 1 {
			wantPCM[tr.ID] = pcm[hidden*4 : split*4]
		}
		if composite {
			if n == 1 {
				wantPCM[tr.ID] = append(bytes.Clone(pcm), secondPCM[:split*4]...)
			} else {
				wantPCM[tr.ID] = secondPCM[split*4:]
			}
		}
	}
	p, err := store.PreviewCUE(ctx, req)
	must(err)
	firstSamples := int64(split)
	tracks := p.Tracks
	wantReady := 2
	if htoa {
		if len(tracks) != 3 || tracks[0].Number != 0 || tracks[0].Samples != hidden || tracks[0].Confirmable || req.ShowShortHTOA {
			t.Fatal("默认长 HTOA 预览不符", p)
		}
		tracks = tracks[1:]
		firstSamples -= hidden
		wantReady++
	}
	if silence {
		firstSamples += gap
	}
	if composite {
		firstSamples = int64(samples + split)
	}
	if p.DecodedEncoding != cue.EncodingUTF16LE || len(tracks) != 2 || tracks[0].Samples != firstSamples || tracks[1].Samples != int64(samples-split) {
		t.Fatal("CUE 区间不符", p)
	}
	if silence && (len(p.Tracks[0].Spans) != 2 || p.Tracks[0].Spans[0] != (cue.Span{Source: -1, Start: 0, End: gap}) || p.Tracks[0].Spans[1] != (cue.Span{Source: 0, Start: 0, End: int64(split)})) {
		t.Fatal("声明静音与物理区间不符", p.Tracks[0])
	}
	if composite && (len(p.Tracks[0].Spans) != 2 || p.Tracks[0].Spans[0] != (cue.Span{Source: 0, Start: 0, End: int64(samples)}) || p.Tracks[0].Spans[1] != (cue.Span{Source: 1, Start: 0, End: int64(split)})) {
		t.Fatal("复合轨顺序与范围不符", p.Tracks[0])
	}
	receipt, err := store.ConfirmCUE(ctx, archive.ReviewedCUE{RequestKey: "real-cue-mount-test-001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings})
	must(err)
	if composite && (len(receipt.Mappings) != 2 || len(receipt.Mappings[0].AdditionalLinkIDs) != 1 || len(receipt.Mappings[1].AdditionalLinkIDs) != 0) {
		t.Fatal("复合确认收据不符", receipt.Mappings)
	}
	ids := []int64{release.ID}
	snap, err := store.PrepareVirtualSnapshot(ctx, ids)
	must(err)
	if snap.Stats().Ready != wantReady || snap.Stats().Unavailable != 0 {
		t.Fatal(snap.Stats(), snap.Issues())
	}
	manager = NewManager(store)
	must(manager.Mount(ctx, point, ids))
	if manager.Status().Published != snap.ID() {
		t.Fatal(manager.Status())
	}
	var hiddenFiles int
	for _, f := range snap.Files() {
		path := filepath.Join(point, filepath.FromSlash(f.Path))
		info, err := os.Stat(path)
		must(err)
		if info.Size() != f.Size {
			t.Fatal("实际文件大小不符", info.Size(), f.Size)
		}
		v, err := snap.Open(ctx, f.Path)
		must(err)
		expected, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
		must(v.Close())
		must(err)
		actual, err := os.ReadFile(path)
		must(err)
		if !bytes.Equal(actual, expected) {
			t.Fatal("实挂字节与快照不符")
		}
		got, err := exec.CommandContext(ctx, decoder, "--silent", "--decode", "--stdout", "--force-raw-format", "--endian=little", "--sign=signed", path).Output()
		must(err)
		want := wantPCM[f.TrackID]
		if f.HTOAConfirmationID != 0 {
			hiddenFiles++
			if !htoa || f.Source.AssetID != 0 || f.CursorID <= f.TrackID {
				t.Fatal("00派生身份不符", f)
			}
			want = pcm[:hidden*4]
		}
		if !bytes.Equal(got, want) {
			t.Fatal("非对齐分轨独立 PCM 不符", f.TrackID, len(got))
		}
		func() {
			h, err := os.Open(path)
			must(err)
			defer h.Close()
			for _, offset := range []int64{0, f.HeaderSize - 5, f.HeaderSize + 7, f.Size - 3} {
				buf := make([]byte, 32)
				n, err := h.ReadAt(buf, offset)
				want := min(int64(len(buf)), f.Size-offset)
				if int64(n) != want || !bytes.Equal(buf[:n], expected[offset:offset+want]) || (want < int64(len(buf)) && !errors.Is(err, io.EOF)) || (want == int64(len(buf)) && err != nil) {
					t.Fatal("实挂随机读取不符", offset, n, err)
				}
			}
		}()
		if h, err := os.OpenFile(path, os.O_RDWR, 0600); err == nil {
			h.Close()
			t.Fatal("实挂分轨可写")
		}
	}
	if player {
		runPlayer := func(mode, title string) {
			cmd := exec.CommandContext(ctx, python, playerScript, point, temp, coverPath, mode, title)
			out, err := cmd.CombinedOutput()
			t.Log(string(out))
			must(err)
		}
		runPlayer("initial", release.Title)
		release.Title = "CUE 实挂更新"
		must(store.UpdateRelease(ctx, release))
		manager.MarkDirty()
		must(manager.Refresh(ctx))
		runPlayer("refresh", release.Title)
	}
	if htoa && hiddenFiles != 1 || !htoa && hiddenFiles != 0 {
		t.Fatal("00轨数量不符", hiddenFiles)
	}
	must(waitUnmount())
	if manager.Status().State != "idle" {
		t.Fatal(manager.Status())
	}
	after, err := os.ReadFile(source)
	must(err)
	if !bytes.Equal(after, original) {
		t.Fatal("源音频被修改")
	}
	if composite {
		after, err = os.ReadFile(secondSource)
		must(err)
		if !bytes.Equal(after, secondOriginal) {
			t.Fatal("第二源音频被修改")
		}
	}
	after, err = os.ReadFile(cuePath)
	must(err)
	if !bytes.Equal(after, cueData) {
		t.Fatal("源 CUE 被修改")
	}
	if htoa {
		t.Logf("CUE_HTOA_REAL_MOUNT_PASS os=%s tracks=2 files=3 hidden_samples=%d default_long=true independent_decode=true exact_size=true random_read=true read_only=true source_unchanged=true normal_unmount=true", runtime.GOOS, hidden)
		return
	}
	if composite {
		t.Logf("CUE_COMPOSITE_REAL_MOUNT_PASS os=%s tracks=2 sources=2 samples=%d first_samples=%d second_samples=%d independent_decode=true exact_size=true random_read=true read_only=true source_unchanged=true normal_unmount=true", runtime.GOOS, 2*samples, samples+split, samples-split)
		return
	}
	if silence {
		t.Logf("CUE_SILENCE_REAL_MOUNT_PASS os=%s tracks=2 physical_samples=%d silent_samples=%d independent_decode=true exact_size=true random_read=true read_only=true source_unchanged=true normal_unmount=true", runtime.GOOS, samples, gap)
		return
	}
	t.Logf("CUE_REAL_MOUNT_ACCEPTANCE_PASS os=%s tracks=2 samples=%d nonaligned_split=%d encoding=UTF-16LE independent_decode=true exact_size=true random_read=true read_only=true source_unchanged=true normal_unmount=true", runtime.GOOS, samples, split)
}
