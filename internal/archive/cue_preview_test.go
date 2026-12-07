package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEPreviewAuthorizedSource(t *testing.T) {
	for _, enc := range []cue.Encoding{cue.EncodingUTF8, cue.EncodingUTF16LE, cue.EncodingGB18030} {
		t.Run(string(enc), func(t *testing.T) { testCUEPreviewAuthorizedSource(t, enc) })
	}
}

func cueAuthorizedFixture(t *testing.T, enc cue.Encoding) (*Store, CUEPreviewRequest, string, string, []byte, []byte) {
	t.Helper()
	return cueAuthorizedFixtureWithOpen(t, enc, false)
}

// 仅已审核的纯夹具用例可明确选择模板；默认仍真实初始化。
func cueAuthorizedFixtureWithOpen(t *testing.T, enc cue.Encoding, useTemplate bool) (*Store, CUEPreviewRequest, string, string, []byte, []byte) {
	t.Helper()
	return cueAuthorizedFixtureTextWithOpen(t, enc, "REM 中文音樂\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 00:00:01\n", useTemplate)
}

func cueAuthorizedFixtureText(t *testing.T, enc cue.Encoding, sourceText string) (*Store, CUEPreviewRequest, string, string, []byte, []byte) {
	t.Helper()
	return cueAuthorizedFixtureTextWithOpen(t, enc, sourceText, false)
}

func cueAuthorizedFixtureTextWithOpen(t *testing.T, enc cue.Encoding, sourceText string, useTemplate bool) (*Store, CUEPreviewRequest, string, string, []byte, []byte) {
	t.Helper()
	ctx := t.Context()
	start := time.Now()
	root, data := t.TempDir(), t.TempDir()
	audio, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	cueData := []byte(sourceText)
	if enc == cue.EncodingUTF16LE {
		data := []byte{0xff, 0xfe}
		for _, r := range utf16.Encode([]rune(string(cueData))) {
			data = binary.LittleEndian.AppendUint16(data, r)
		}
		cueData = data
	}
	if enc == cue.EncodingGB18030 {
		// 固定原始 GBK 字节（中文），不依赖同一转换库生成真值。
		cueData = bytes.Replace(cueData, []byte("中文音樂"), []byte{0xd6, 0xd0, 0xce, 0xc4}, 1)
	}
	check(t, os.WriteFile(filepath.Join(root, "A.flac"), audio, 0600))
	check(t, os.WriteFile(filepath.Join(root, "A.cue"), cueData, 0600))
	fileMS := time.Since(start).Milliseconds()
	start = time.Now()
	var s *Store
	if useTemplate {
		s, err = openEmptyTestDatabase(t, data)
	} else {
		s, err = Open(ctx, data)
	}
	check(t, err)
	t.Cleanup(func() { s.Close() })
	openMS := time.Since(start).Milliseconds()
	start = time.Now()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 2 {
		t.Fatal("扫描源数不符")
	}
	scanMS := time.Since(start).Milliseconds()
	start = time.Now()
	g, err := s.CreateGroup(ctx, "CUE fixture")
	check(t, err)
	// 该公共夹具不测试逐条成员提交；AddMember 本身委托同一批量入口。
	ids := make([]int64, 0, len(files))
	for _, f := range files {
		ids = append(ids, f.OriginalFileID)
	}
	check(t, s.AddMembers(ctx, g.ID, ids))
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	memberMS := time.Since(start).Milliseconds()
	start = time.Now()
	req := CUEPreviewRequest{ArchiveID: g.ID, Mode: cue.AppendGap}
	if enc == cue.EncodingGB18030 {
		req.Encoding = enc
	}
	for _, f := range files {
		obs, e := readVerifySource(s.db.QueryRowContext(ctx, verifyQuery, f.ID))
		check(t, e)
		var member int64
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				member = m.ID
			}
		}
		b := CUEBinding{MemberID: member, LocationID: f.ID, VersionID: f.VersionID}
		if obs.path == "A.cue" {
			req.CUE = b
		} else if obs.path == "A.flac" {
			req.Audio = b
		}
	}
	t.Logf("CI_TEST_COST fixture=cueAuthorizedFixtureText encoding=%s fixture_files_ms=%d sqlite_open_ms=%d scan_list_ms=%d archive_members_ms=%d binding_ms=%d member_commits=1 isolated_db=true template=%t", enc, fileMS, openMS, scanMS, memberMS, time.Since(start).Milliseconds(), useTemplate)
	return s, req, root, data, audio, cueData
}

func testCUEPreviewAuthorizedSource(t *testing.T, enc cue.Encoding) {
	ctx := t.Context()
	// 仅三个编码/预览用例试用空库副本；其余 CUE、备份、恢复和初始化仍走原路径。
	s, req, root, _, audio, cueData := cueAuthorizedFixtureWithOpen(t, enc, true)
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if len(p.Token) != 64 || len(p.CUESHA256) != 64 || len(p.FrameEvidenceSHA256) != 64 || p.DecodedEncoding != enc || p.Rate != 44100 || len(p.Tracks) != 2 || !p.Tracks[0].Confirmable || !p.Tracks[1].Confirmable || p.Tracks[0].Samples != 588 || p.Tracks[1].Samples != 1176 || p.Tracks[1].Spans[0].Start != 588 || p.Tracks[1].Spans[0].End != 1764 {
		t.Fatal("预览不符", p)
	}
	again, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if !reflect.DeepEqual(p, again) {
		t.Fatal("固定预览非确定")
	}
	bad := req
	if enc == cue.EncodingUTF16LE {
		bad.Encoding = cue.EncodingUTF8
		if _, err = s.PreviewCUE(ctx, bad); !errors.Is(err, cue.ErrEncoding) {
			t.Fatal("BOM 冲突未拒绝", err)
		}
		bad = req
	}
	bad.Audio.VersionID++
	if _, err = s.PreviewCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧版本未拒绝", err)
	}
	bad = req
	bad.Audio.MemberID = req.CUE.MemberID
	if _, err = s.PreviewCUE(ctx, bad); err == nil {
		t.Fatal("错误成员未拒绝")
	}
	other, err := s.CreateGroup(ctx, "other")
	check(t, err)
	bad = req
	bad.ArchiveID = other.ID
	if _, err = s.PreviewCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("跨档案未拒绝", err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.PreviewCUE(cancelCtx, req); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未拒绝", err)
	}
	s.prepareSlot <- struct{}{}
	if _, err = s.PreviewCUE(ctx, req); !errors.Is(err, ErrVirtualPreparationBusy) {
		t.Fatal("并行预览未拒绝", err)
	}
	<-s.prepareSlot
	var assets, links int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM audio_asset").Scan(&assets))
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link").Scan(&links))
	if assets != 0 || links != 0 {
		t.Fatal("只读预览写入了业务关系", assets, links)
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{"A.cue", cueData}, {"A.flac", audio}} {
		got, e := os.ReadFile(filepath.Join(root, f.name))
		check(t, e)
		if !bytes.Equal(got, f.data) {
			t.Fatal("原件变化", f.name)
		}
	}
	t.Log("CUE_AUTHORIZED_PREVIEW_PASS tracks=2 exact_ranges=true deterministic=true fixed_version=true cross_archive_rejected=true cancel=true busy=true assets=0 links=0 source_unchanged=true")
}
