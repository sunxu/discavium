package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/wave"
)

// GAP-A：PCM（WAV）容器证据的复用边界。计划构建走完整容器摘要，
// 外部预览仅在可靠变化观察一致时一次性复用；正式确认必须不碰缓存，
// 始终独立完整重验。pcmCUEContainerDigest 是纯 SHA-256 容器读取，
// 不依赖解码器或编码器，因此本测试无需任何外部工具环境。
func TestWAVCUEEvidenceReuse(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	original := map[string][]byte{}
	for name, samples := range map[string]int{"A.wav": 2 * 44100, "B.wav": 44100} {
		body := make([]byte, samples*4)
		for i := 0; i < samples; i++ {
			binary.LittleEndian.PutUint16(body[4*i:], uint16(i*97+i/17))
			binary.LittleEndian.PutUint16(body[4*i+2:], uint16(i*31+i/19))
		}
		view, err := wave.NewView(wave.Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}, []wave.Segment{{Reader: bytes.NewReader(body), Samples: int64(samples)}})
		check(t, err)
		raw, err := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
		check(t, err)
		original[name] = raw
		check(t, os.WriteFile(filepath.Join(root, name), raw, 0600))
	}
	// A 为 2 秒：01 自 0 秒起，02 自 1 秒起；B 为 1 秒：03。仅 INDEX 01，与模板一致。
	sheet := fmt.Sprintf("TITLE \"Album\"\nFILE \"A.wav\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Two\"\nINDEX 01 00:00:01\nFILE \"B.wav\" WAVE\nTRACK 03 AUDIO\nTITLE \"Three\"\nINDEX 01 00:00:00\n")
	original["Album.cue"] = []byte(sheet)
	check(t, os.WriteFile(filepath.Join(root, "Album.cue"), []byte(sheet), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	by := map[string]UngroupedSource{}
	for _, f := range files {
		by[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	req := UngroupedCUEPlanRequest{CUE: by["Album.cue"], Audio: by["A.wav"], AdditionalAudio: []UngroupedSource{by["B.wav"]}, Mode: cue.AppendGap}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	p, err := s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	if len(p.Tracks) != 3 || len(p.AudioEvidence) != 2 || !strings.Contains(logs.String(), " builds=2 reused=0 ") {
		t.Fatal(p, logs.String())
	}
	// PCM 证据即完整容器字节的 SHA-256；顺序为 主音频、附加音频。
	for i, ev := range p.AudioEvidence {
		name := "A.wav"
		if i == 1 {
			name = "B.wav"
		}
		if ev.FrameEvidenceSHA256 != fmt.Sprintf("%x", sha256.Sum256(original[name])) {
			t.Fatal("容器证据不是完整容器摘要", ev)
		}
	}
	// PCM 路径不发出 built_untrusted_change_observation 标记，直接观察判定可否复用。
	af, err := os.Open(filepath.Join(root, "A.wav"))
	check(t, err)
	reliable := frameChangeToken(af) != ""
	af.Close()
	logs.Reset()
	got, err := s.PreviewUngroupedCUEForExternal(ctx, req, p.Token)
	check(t, err)
	if !reflect.DeepEqual(p, got) {
		t.Fatal("两次采样计划不一致")
	}
	externalReused := strings.Contains(logs.String(), "reused_verified_container_change_token")
	if reliable {
		if !externalReused || !strings.Contains(logs.String(), " builds=0 reused=2 scan_bytes=0 ") {
			t.Fatal("可靠文件系统未复用容器证据", logs.String())
		}
	} else if externalReused || !strings.Contains(logs.String(), " builds=2 reused=0 ") {
		t.Fatal("不可信文件系统未完整重验", logs.String())
	}
	// 留一个尚未消费的计划证据，正式确认必须不碰缓存。
	p, err = s.PreviewUngroupedCUEPlan(ctx, req)
	check(t, err)
	draft := CUERegistrationInput{NewRelease: p.DraftRelease, NewDisc: p.DraftDisc}
	for _, tr := range p.Tracks {
		if tr.Draft == nil {
			t.Fatal(tr)
		}
		draft.Additions = append(draft.Additions, *tr.Draft)
	}
	input := ReviewedArchive{RequestKey: "wav-review-evidence-reuse-001", Name: "WAV album", Holding: "held", Sources: []UngroupedSource{req.CUE, req.Audio, req.AdditionalAudio[0]}, CUE: &ReviewedUngroupedCUE{Ack: true, Plan: req, Token: p.Token, Coverage: "whole", Registration: &draft}}
	logs.Reset()
	receipt, err := s.ConfirmUngroupedArchive(ctx, input)
	check(t, err)
	if receipt.CUE == nil || receipt.Archive.CollectionState != "held" || len(receipt.CUE.Mappings) != 3 {
		t.Fatal(receipt)
	}
	if !strings.Contains(logs.String(), "stage=confirm") || !strings.Contains(logs.String(), " builds=2 reused=0 ") {
		t.Fatal("确认跳过独立重验", logs.String())
	}
	for path, expected := range map[string][]byte{"A.wav": original["A.wav"], "B.wav": original["B.wav"], "Album.cue": original["Album.cue"]} {
		gotRaw, err := os.ReadFile(filepath.Join(root, path))
		check(t, err)
		if !bytes.Equal(gotRaw, expected) {
			t.Fatal("原件变化")
		}
	}
	t.Logf("GAPA_WAV_EVIDENCE_REUSE_PASS reliable_change=%t external_reused=%t confirm_full=true held=true unchanged=true", reliable, externalReused)
}

// G5：双计划共享附加音频的部分失效。Album 计划（A+B）与 Second 计划（仅 B）
// 各自持有独立的一次性证据副本。修改 A 的内容后：旧 Album 计划的外部预览
// 必须因内容摘要不一致触发冲突（A 重建、B 仍复用），只引用 B 的 Second
// 计划必须照常成功并复用；新的 Album 计划完整重建并封存变化后的新证据。
// 冲突由内容摘要触发而非 ctime：修改保持长度并还原 mtime，仅改变载荷。
func TestWAVCUEDualPlanPartialInvalidation(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	original := map[string][]byte{}
	for name, samples := range map[string]int{"A.wav": 2 * 44100, "B.wav": 44100} {
		body := make([]byte, samples*4)
		for i := 0; i < samples; i++ {
			binary.LittleEndian.PutUint16(body[4*i:], uint16(i*97+i/17))
			binary.LittleEndian.PutUint16(body[4*i+2:], uint16(i*31+i/19))
		}
		view, err := wave.NewView(wave.Format{Rate: 44100, Channels: 2, Bits: 16, ValidBits: 16}, []wave.Segment{{Reader: bytes.NewReader(body), Samples: int64(samples)}})
		check(t, err)
		raw, err := io.ReadAll(io.NewSectionReader(view, 0, view.Size()))
		check(t, err)
		original[name] = raw
		check(t, os.WriteFile(filepath.Join(root, name), raw, 0600))
	}
	sheet := fmt.Sprintf("TITLE \"Album\"\nFILE \"A.wav\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Two\"\nINDEX 01 00:00:01\nFILE \"B.wav\" WAVE\nTRACK 03 AUDIO\nTITLE \"Three\"\nINDEX 01 00:00:00\n")
	original["Album.cue"] = []byte(sheet)
	check(t, os.WriteFile(filepath.Join(root, "Album.cue"), []byte(sheet), 0600))
	secondSheet := fmt.Sprintf("TITLE \"Second\"\nFILE \"B.wav\" WAVE\nTRACK 01 AUDIO\nTITLE \"Three\"\nINDEX 01 00:00:00\n")
	original["Second.cue"] = []byte(secondSheet)
	check(t, os.WriteFile(filepath.Join(root, "Second.cue"), []byte(secondSheet), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	check(t, err)
	by := map[string]UngroupedSource{}
	for _, f := range files {
		by[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	albumReq := UngroupedCUEPlanRequest{CUE: by["Album.cue"], Audio: by["A.wav"], AdditionalAudio: []UngroupedSource{by["B.wav"]}, Mode: cue.AppendGap}
	secondReq := UngroupedCUEPlanRequest{CUE: by["Second.cue"], Audio: by["B.wav"], Mode: cue.AppendGap}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	// 步骤 1：修改前分别构建两个独立计划，各自封存自己的证据副本。
	album, err := s.PreviewUngroupedCUEPlan(ctx, albumReq)
	check(t, err)
	if !strings.Contains(logs.String(), " builds=2 reused=0 ") {
		t.Fatal("Album 计划未完整重建", logs.String())
	}
	logs.Reset()
	second, err := s.PreviewUngroupedCUEPlan(ctx, secondReq)
	check(t, err)
	if !strings.Contains(logs.String(), " builds=1 reused=0 ") {
		t.Fatal("Second 计划未完整重建", logs.String())
	}
	// 步骤 2：仅改变 A 的最后 8 字节载荷：长度不变、mtime 还原、inode 不变。
	pathA := filepath.Join(root, "A.wav")
	info, err := os.Stat(pathA)
	check(t, err)
	sizeA := info.Size()
	modifiedA := bytes.Clone(original["A.wav"])
	for i := len(modifiedA) - 8; i < len(modifiedA); i++ {
		modifiedA[i] ^= 0xFF
	}
	af, err := os.OpenFile(pathA, os.O_RDWR, 0)
	check(t, err)
	tokenBefore := frameChangeToken(af)
	_, err = af.WriteAt(modifiedA[sizeA-8:], sizeA-8)
	check(t, err)
	tokenAfter := frameChangeToken(af)
	check(t, af.Close())
	check(t, os.Chtimes(pathA, info.ModTime(), info.ModTime()))
	reliable := tokenBefore != "" && tokenAfter != ""
	if tokenBefore != "" && (tokenAfter == "" || tokenBefore == tokenAfter) {
		t.Fatal("内容变化未产生可靠的独立变化令牌", tokenBefore, tokenAfter)
	}
	// 步骤 3：A 已变化，旧 Album 计划的外部预览必须触发冲突，且只失效受影响的部分。
	logs.Reset()
	got, err := s.PreviewUngroupedCUEForExternal(ctx, albumReq, album.Token)
	if !errors.Is(err, ErrReleaseConflict) || !reflect.DeepEqual(got, UngroupedCUEPlan{}) {
		t.Fatal("A 变化后 Album 计划未触发冲突", err, got)
	}
	if reliable {
		// A 重建（新容器摘要），B 命中自己的证据副本并复用。
		if !strings.Contains(logs.String(), " attempts=1 builds=1 reused=1 ") ||
			!strings.Contains(logs.String(), fmt.Sprintf("result=container_verified scan_bytes=%d", sizeA)) ||
			!strings.Contains(logs.String(), "result=reused_verified_container_change_token scan_bytes=0") {
			t.Fatal("Album 外部预览的部分失效不符合预期", logs.String())
		}
	} else if !strings.Contains(logs.String(), " attempts=2 builds=2 reused=0 ") {
		t.Fatal("不可信文件系统上 Album 外部预览应完整重验", logs.String())
	}
	// 步骤 4：Second 只引用未变化的 B，其证据必须照常可用。
	logs.Reset()
	got2, err := s.PreviewUngroupedCUEForExternal(ctx, secondReq, second.Token)
	check(t, err)
	if !reflect.DeepEqual(second, got2) {
		t.Fatal("B 未变化时 Second 计划不一致", got2)
	}
	secondReused := strings.Contains(logs.String(), "reused_verified_container_change_token")
	if reliable {
		if !secondReused || !strings.Contains(logs.String(), " attempts=0 builds=0 reused=1 ") {
			t.Fatal("Second 计划未复用 B 的证据", logs.String())
		}
	} else if secondReused || !strings.Contains(logs.String(), " attempts=1 builds=1 reused=0 ") {
		t.Fatal("不可信文件系统上 Second 计划应完整重验", logs.String())
	}
	// 步骤 5：新的 Album 计划完整重建，并封存变化后的新证据与新令牌。
	logs.Reset()
	fresh, err := s.PreviewUngroupedCUEPlan(ctx, albumReq)
	check(t, err)
	if !strings.Contains(logs.String(), " attempts=2 builds=2 reused=0 ") {
		t.Fatal("新 Album 计划未完整重建", logs.String())
	}
	if fresh.Token == album.Token {
		t.Fatal("新 Album 计划令牌未随内容变化")
	}
	if fresh.AudioEvidence[0].FrameEvidenceSHA256 != fmt.Sprintf("%x", sha256.Sum256(modifiedA)) {
		t.Fatal("新 Album 计划证据未反映 A 的变化内容")
	}
	if fresh.AudioEvidence[1].FrameEvidenceSHA256 != fmt.Sprintf("%x", sha256.Sum256(original["B.wav"])) {
		t.Fatal("新 Album 计划的 B 证据不是原容器摘要")
	}
	// 步骤 6：落盘核查——A 为修改后内容，其余原件保持不变。
	gotA, err := os.ReadFile(pathA)
	check(t, err)
	if !bytes.Equal(gotA, modifiedA) {
		t.Fatal("A.wav 与修改后内容不一致")
	}
	for path, expected := range map[string][]byte{"B.wav": original["B.wav"], "Album.cue": original["Album.cue"], "Second.cue": original["Second.cue"]} {
		gotRaw, err := os.ReadFile(filepath.Join(root, path))
		check(t, err)
		if !bytes.Equal(gotRaw, expected) {
			t.Fatal("原件变化", path)
		}
	}
	t.Logf("G5_WAV_DUAL_PLAN_PARTIAL_INVALIDATION_PASS reliable_change=%t conflict=true second_reused=%t resealed=true", reliable, secondReused)
}
