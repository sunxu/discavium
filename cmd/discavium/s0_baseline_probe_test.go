package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
)

// 仅记录 v0.4.0 固定基线的实际行为，不是 v0.5.0 功能实现或验收。
func TestS0CUEBaselineEightTrack(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	raw := filepath.Join(t.TempDir(), "eight.raw")
	pcm := make([]byte, 8*44100*4)
	for i := range pcm {
		pcm[i] = byte(i % 251)
	}
	must(os.WriteFile(raw, pcm, 0600))
	encoder, err := exec.LookPath("flac")
	must(err)
	audioPath := filepath.Join(root, "A.flac")
	cmd := exec.CommandContext(ctx, encoder, "--silent", "--force-raw-format", "--endian=little", "--sign=signed", "--channels=2", "--bps=16", "--sample-rate=44100", "-o", audioPath, raw)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("合成 FLAC 失败：%v %s", err, out)
	}
	audio, err := os.ReadFile(audioPath)
	must(err)
	var sheet strings.Builder
	sheet.WriteString("TITLE \"\xd6\xd0\xce\xc4\"\nPERFORMER \"Album Artist\"\nREM DATE 2021\nREM GENRE Rock\nREM GENRE Jazz\nREM COMMENT Original comment\nCATALOG 1234567890123\nFILE \"A.flac\" WAVE\n")
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&sheet, "  TRACK %02d AUDIO\n    TITLE \"Track %d\"\n    PERFORMER \"Track Artist\"\n    ISRC USABC210000%d\n    INDEX 01 00:%02d:00\n", i, i, i, i-1)
	}
	cueData := []byte(sheet.String())
	must(os.WriteFile(filepath.Join(root, "A.cue"), cueData, 0600))
	s, err := archive.Open(ctx, t.TempDir())
	must(err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	must(err)
	files, err := s.List(ctx, 0, 100)
	must(err)
	g, err := s.CreateGroup(ctx, "S0 synthetic")
	must(err)
	for _, f := range files {
		must(s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	must(err)
	req := archive.CUEPreviewRequest{ArchiveID: g.ID, Mode: cue.AppendGap, Encoding: cue.EncodingGB18030}
	for _, f := range files {
		for _, m := range members {
			if m.OriginalFileID != f.OriginalFileID {
				continue
			}
			b := archive.CUEBinding{MemberID: m.ID, LocationID: f.ID, VersionID: f.VersionID}
			switch f.Path {
			case "A.flac":
				req.Audio = b
			case "A.cue":
				req.CUE = b
			}
		}
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	post := func(path string, input, output any) {
		t.Helper()
		data, err := json.Marshal(input)
		must(err)
		r := httptest.NewRequest("POST", path, bytes.NewReader(data))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		must(json.Unmarshal(w.Body.Bytes(), output))
	}
	prefix := fmt.Sprintf("/api/archives/%d", g.ID)
	var plan archive.CUERegistrationProposal
	post(prefix+"/cue-registration-preview", req, &plan)
	if plan.DraftRelease == nil || plan.DraftDisc == nil || plan.DraftRelease.Title != "中文" || plan.Preview.DecodedEncoding != cue.EncodingGB18030 || len(plan.Tracks) != 8 || len(plan.Document.Tracks) != 8 {
		t.Fatal("八轨草案或编码不符", plan)
	}
	if plan.DraftRelease.Date != nil || plan.DraftRelease.CatalogNumber != nil {
		t.Fatal("基线草案行为与静态观察不符", plan.DraftRelease)
	}
	fields := map[string][]string{}
	for _, f := range plan.Document.Fields {
		fields[f.Key] = append(fields[f.Key], f.Value)
	}
	if !reflect.DeepEqual(fields["REM GENRE"], []string{"Rock", "Jazz"}) || !reflect.DeepEqual(fields["PERFORMER"], []string{"Album Artist"}) || !reflect.DeepEqual(fields["REM DATE"], []string{"2021"}) || !reflect.DeepEqual(fields["REM COMMENT"], []string{"Original comment"}) || !reflect.DeepEqual(fields["CATALOG"], []string{"1234567890123"}) {
		t.Fatal("原始声明丢失", fields)
	}
	var additions []archive.ReleaseTrack
	for i, tr := range plan.Tracks {
		if tr.Draft == nil || tr.Draft.Title == nil || *tr.Draft.Title != fmt.Sprintf("Track %d", i+1) || tr.State != "new" || plan.Preview.Tracks[i].Samples != 44100 {
			t.Fatal("轨草案或采样不符", i, tr)
		}
		additions = append(additions, *tr.Draft)
	}
	input := archive.ReviewedCUE{RequestKey: "s0-baseline-eight-track-0001", Preview: req, Token: plan.Preview.Token, Coverage: "partial", Registration: &archive.CUERegistrationInput{NewRelease: plan.DraftRelease, NewDisc: plan.DraftDisc, Additions: additions}}
	var receipt, retry archive.CUEConfirmationReceipt
	post(prefix+"/cue-confirm", input, &receipt)
	post(prefix+"/cue-confirm", input, &retry)
	if receipt.Registration == nil || len(receipt.Mappings) != 8 || !reflect.DeepEqual(receipt, retry) || !reflect.DeepEqual(receipt.Registration.Document, plan.Document) {
		t.Fatal("原子确认或原始凭据不符", receipt)
	}
	id := receipt.Registration.Target.Release.ID
	release, err := s.Release(ctx, id)
	must(err)
	meta, err := s.MetadataFields(ctx, "release", id)
	must(err)
	credits, err := s.CreditHistory(ctx, "release", id, 0, 100)
	must(err)
	history, err := s.MetadataChanges(ctx, "release", id, 0, 100)
	must(err)
	if release.Date != nil || release.CatalogNumber != nil || len(meta.Genres) != 0 || meta.Comment != nil || len(credits) != 0 {
		t.Fatal("基线采用行为变化", release, meta, credits)
	}
	for _, mapping := range receipt.Mappings {
		trackCredits, err := s.CreditHistory(ctx, "track", mapping.TrackID, 0, 100)
		must(err)
		if len(trackCredits) != 0 {
			t.Fatal("基线曲目署名行为变化", trackCredits)
		}
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": cueData} {
		got, err := os.ReadFile(filepath.Join(root, name))
		must(err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Logf("S0_CUE_BASELINE_OBSERVED tracks=8 encoding=GB18030 raw_preserved=true date_adopted=false genres_adopted=false comment_adopted=false release_credit=false track_credit=false release_history_rows=%d replay=true source_unchanged=true", len(history))
}

// 字节等价不意味着两个路径是独立物理副本，更不能证明独立故障域。
func TestS0DuplicateLocationBaseline(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	data := []byte("synthetic identical content")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := filepath.Join(root, "a.log")
	b := filepath.Join(root, "b.log")
	c := filepath.Join(root, "c.log")
	must(os.WriteFile(a, data, 0600))
	must(os.Link(a, b))
	must(os.WriteFile(c, data, 0600))
	ai, err := os.Stat(a)
	must(err)
	bi, err := os.Stat(b)
	must(err)
	ci, err := os.Stat(c)
	must(err)
	if !os.SameFile(ai, bi) || os.SameFile(ai, ci) {
		t.Fatal("合成文件身份真值错误")
	}
	s, err := archive.Open(ctx, t.TempDir())
	must(err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	must(err)
	files, err := s.List(ctx, 0, 100)
	must(err)
	if len(files) != 3 {
		t.Fatal("登记路径数不符", files)
	}
	var digest string
	for _, f := range files {
		v, err := s.VerifyFile(ctx, f.ID)
		must(err)
		if v.Outcome != "baseline" || digest != "" && digest != v.Digest {
			t.Fatal("基准摘要不符", v)
		}
		digest = v.Digest
		got, err := os.ReadFile(filepath.Join(root, f.Path))
		must(err)
		if !bytes.Equal(got, data) {
			t.Fatal("原件变化", f.Path)
		}
	}
	t.Log("S0_DUPLICATE_BASELINE_OBSERVED paths=3 sha256_equal=true hardlink_same_file=true copy_distinct_file=true independent_failure_domain=NOT_VERIFIED source_unchanged=true")
}
