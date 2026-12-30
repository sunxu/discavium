package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"testing"
)

func TestRawWAVProductionPath(t *testing.T) {
	runRawProductionPath(t, "wav", func(i int) []byte {
		if i == 0 {
			return testPCMLabel(t, "实际 WAV 标签")
		}
		return testPCMLabel(t, "")
	})
}
func TestRealRawAPEProductionPath(t *testing.T) {
	encoder := os.Getenv("APE_TEST_ENCODER")
	if encoder == "" {
		t.Skip("需真实 SDK 13.61 编码器")
	}
	work := t.TempDir()
	wav, ap := filepath.Join(work, "source.wav"), filepath.Join(work, "source.ape")
	check(t, os.WriteFile(wav, testPCMLabel(t, ""), 0600))
	if b, err := exec.CommandContext(t.Context(), encoder, wav, ap, "2000").CombinedOutput(); err != nil {
		t.Fatalf("SDK: %v %s", err, b)
	}
	original, err := os.ReadFile(ap)
	check(t, err)
	runRawProductionPath(t, "ape", func(i int) []byte {
		if i != 0 {
			return original
		}
		title := []byte("实际 APE 标签")
		field := make([]byte, 8)
		binary.LittleEndian.PutUint32(field, uint32(len(title)))
		field = append(field, []byte("Title\x00")...)
		field = append(field, title...)
		footer := make([]byte, 32)
		copy(footer, "APETAGEX")
		binary.LittleEndian.PutUint32(footer[8:], 2000)
		binary.LittleEndian.PutUint32(footer[12:], uint32(len(field)+32))
		binary.LittleEndian.PutUint32(footer[16:], 1)
		binary.LittleEndian.PutUint32(footer[20:], 1<<30)
		return append(append(bytes.Clone(original), field...), footer...)
	})
}
func runRawProductionPath(t *testing.T, format string, makeAudio func(int) []byte) {
	ctx := t.Context()
	root, dbdir := t.TempDir(), t.TempDir()
	originals := map[string][]byte{}
	for i := 0; i < 10; i++ {
		ext := format
		if i == 0 {
			ext = "flac"
		} // 按实际内容选择输出，不采用错误后缀。
		name := fmt.Sprintf("%02d.%s", i+1, ext)
		originals[name] = makeAudio(i)
		check(t, os.WriteFile(filepath.Join(root, name), originals[name], 0600))
	}
	s, err := Open(ctx, dbdir)
	check(t, err)
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	rows, err := s.ListUngrouped(ctx, 0, "", 0, 20)
	check(t, err)
	if len(rows) != 10 {
		t.Fatal(rows)
	}
	var sources []UngroupedSource
	var tracks []ReviewedUngroupedNewTrack
	byVersion := map[int64]string{}
	for i, f := range rows {
		if f.Format != format || f.ParseState != "metadata_parsed" {
			t.Fatal(f)
		}
		a := UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		sources = append(sources, a)
		byVersion[f.VersionID] = f.Path
		n := int64(i + 1)
		title := fmt.Sprintf("人工审核曲目 %02d", n)
		tracks = append(tracks, ReviewedUngroupedNewTrack{Track: ReleaseTrack{Number: &n, Title: &title}, Source: a})
	}
	evidence, err := s.UngroupedSuggestions(ctx, sources)
	check(t, err)
	for i, e := range evidence {
		state := "none"
		if i == 0 {
			state = "parsed"
		}
		if e.TagState != state || e.TotalSamples != 4410 || e.SampleRate != 44100 || e.Fields == nil || (i != 0 && len(e.Fields["TITLE"].Values) != 0) {
			t.Fatal(i, e)
		}
	}
	one := int64(1)
	req := ReviewedArchive{RequestKey: "raw-path-" + format + "-001", Name: "原始档案", Sources: sources, Holding: "held", NewRelease: &ReviewedUngroupedRelease{
		Release: Release{Title: "人工补录发行"}, Discs: []ReviewedUngroupedNewDisc{{Disc: Disc{Number: &one}, Tracks: tracks}}, Coverage: "whole", FixedSources: sources,
		Credits: []ArtistCredit{{CreditedName: "实际人工采用署名"}}, NewArtistCredits: []UngroupedArtistCredit{{Position: 1, Key: 1, Name: "实际人工采用署名"}},
	}}
	receipt, err := s.ConfirmUngroupedArchive(ctx, req)
	check(t, err)
	if receipt.Archive.CollectionState != "held" || receipt.LocalMatch == nil || len(receipt.LocalMatch.Mappings) != 10 {
		t.Fatal(receipt)
	}
	check(t, s.SetMetadataFields(ctx, "release", receipt.NewRelease.ReleaseID, MetadataFields{DeclaredTotal: &one}))
	// 正式配置准备、读取、关闭重开；不是测试专用虚拟文件系统。
	configs, err := s.VirtualLibraryConfigs(ctx, 0, 10)
	check(t, err)
	cfg := configs[0]
	first, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, nil)
	check(t, err)
	if first.Snapshot == nil || len(first.Snapshot.Files()) != 10 || len(first.Issues) != 0 {
		t.Fatal(first)
	}
	verify := func(v *VirtualSnapshot) {
		for _, f := range v.Files() {
			original := originals[byVersion[f.Source.VersionID]]
			if f.Format != format || path.Ext(f.Path) != "."+format || f.Size != int64(len(original)) || f.HeaderSize != 0 {
				t.Fatal(f)
			}
			h, err := v.Open(ctx, f.Path)
			check(t, err)
			body, err := io.ReadAll(io.NewSectionReader(h, 0, h.Size()))
			check(t, err)
			if sha256.Sum256(body) != sha256.Sum256(original) {
				t.Fatal("原样输出摘要不一致", f)
			}
			rng := rand.New(rand.NewSource(f.TrackID))
			for k := 0; k < 32; k++ {
				off := rng.Intn(len(body) - 32)
				buf := make([]byte, 32)
				n, err := h.ReadAt(buf, int64(off))
				if err != nil || n != len(buf) || !bytes.Equal(buf, original[off:off+32]) {
					t.Fatal("随机读取不一致", off, n, err)
				}
			}
			check(t, h.Close())
			t.Logf("RAW_OUTPUT format=%s track=%d size=%d sha256=%x path=%s", format, f.TrackID, f.Size, sha256.Sum256(body), f.Path)
		}
		if res := v.ResourceStats(); res.ActiveHandles != 0 || res.HeaderBytes != 0 {
			t.Fatal(res)
		}
	}
	verify(first.Snapshot)
	check(t, s.Close())
	s = nil
	s, err = Open(ctx, dbdir)
	check(t, err)
	replay, err := s.ConfirmUngroupedArchive(ctx, req)
	check(t, err)
	a, _ := json.Marshal(receipt)
	b, _ := json.Marshal(replay)
	if !bytes.Equal(a, b) {
		t.Fatal("冻结请求重开重放变化")
	}
	second, err := s.PrepareVirtualLibrarySnapshot(ctx, cfg.ID, cfg.Revision, nil)
	check(t, err)
	if second.ReusedReleases != 1 || second.Snapshot == nil || len(second.Snapshot.Files()) != 10 {
		t.Fatal("冻结投影未复用", second)
	}
	verify(second.Snapshot)
	for name, want := range originals {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	f := second.Snapshot.Files()[0]
	held, err := second.Snapshot.Open(ctx, f.Path)
	check(t, err)
	defer held.Close()
	source := filepath.Join(root, byVersion[f.Source.VersionID])
	moved := source + ".moved"
	check(t, os.Rename(source, moved))
	// 替换为同长度完整容器也不能影响旧冻结句柄。
	check(t, os.WriteFile(source, originals[byVersion[f.Source.VersionID]], 0600))
	if n, err := held.ReadAt(make([]byte, 16), 0); n != 0 || !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧句柄未拒绝替换", n, err)
	}
	if h, err := second.Snapshot.Open(ctx, f.Path); err == nil {
		h.Close()
		t.Fatal("旧快照重新打开了替换文件")
	}
	t.Logf("RAW_PRODUCTION_PATH_PASS format=%s originals=10 tagged=1 untagged=9 outputs=10 random=640 warm_projection=true receipt_replay=true held=true replacement_rejected=true", format)
}
