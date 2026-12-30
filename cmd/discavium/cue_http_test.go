package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/ape"
	"github.com/sunxu/discavium/internal/archive"
	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCUEHTTP(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	audio, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	must(err)
	cueData := append([]byte("TITLE \""), 0xe9)
	cueData = append(cueData, []byte("\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 00:00:01\n")...)
	must(os.WriteFile(filepath.Join(root, "A.flac"), audio, 0600))
	must(os.WriteFile(filepath.Join(root, "A.cue"), cueData, 0600))
	s, err := archive.Open(ctx, t.TempDir())
	must(err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	must(err)
	files, err := s.List(ctx, 0, 100)
	must(err)
	g, err := s.CreateGroup(ctx, "CUE HTTP")
	must(err)
	for _, f := range files {
		must(s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	must(err)
	r, err := s.CreateRelease(ctx, archive.Release{Title: "CUE HTTP"})
	must(err)
	d, err := s.CreateDisc(ctx, archive.Disc{ReleaseID: r.ID})
	must(err)
	req := archive.CUEPreviewRequest{ArchiveID: g.ID, TargetDiscID: d.ID, Mode: cue.AppendGap}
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
	var mappings []archive.CUETrackMapping
	for _, n := range []int64{1, 2} {
		tr, err := s.CreateReleaseTrack(ctx, archive.ReleaseTrack{DiscID: d.ID, Number: &n})
		must(err)
		mappings = append(mappings, archive.CUETrackMapping{Number: int(n), TrackID: tr.ID})
	}
	mux := http.NewServeMux()
	registerReleaseRoutes(mux, s)
	one, two := 1, 2
	ms := int64(13)
	cached := &cachedDetailFixture{enabled: true, value: musicbrainz.SourceResult[musicbrainz.Release]{FetchedAt: "2026-01-01T00:00:00Z", Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "External", Media: []musicbrainz.Medium{{Position: &one, TrackCount: &two, Tracks: []musicbrainz.Track{{ID: "22222222-2222-4222-8222-222222222222", Position: &one, Length: &ms}, {ID: "33333333-3333-4333-8333-333333333333", Position: &two}}}}}}}
	registerMusicBrainzImportRoutes(mux, cached, s)
	h := localAPIHandler(mux, "127.0.0.1:18590", "localhost:18590")
	request := func(path, body, header, origin string, want int) []byte {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Host = "127.0.0.1:18590"
		r.Header.Set("X-Discavium-Write", header)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d want %d: %s", path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	encode := func(v any) string {
		b, err := json.Marshal(v)
		must(err)
		return string(b)
	}
	prefix := fmt.Sprintf("/api/archives/%d", g.ID)
	preview, confirm := prefix+"/cue-preview", prefix+"/cue-confirm"
	inspect := prefix + "/cue-inspect"
	inspection := archive.CUEInspectionRequest{ArchiveID: g.ID, CUE: req.CUE}
	request(inspect, encode(inspection), "", "", 403)
	request(inspect, encode(inspection), "1", "http://evil.test", 403)
	request(inspect, "null", "1", "", 400)
	request(inspect, `{"path":"/etc/passwd"}`, "1", "", 400)
	request(inspect, encode(inspection), "1", "", 409)
	inspection.Encoding = cue.EncodingUTF8
	request(inspect, encode(inspection), "1", "", 422)
	inspection.Encoding = cue.EncodingWindows1252
	var doc archive.CUEInspection
	must(json.Unmarshal(request(inspect, encode(inspection), "1", "", 200), &doc))
	if len(doc.Document.Tracks) != 2 || len(doc.Files) != 1 || doc.Files[0].State != "exact" || len(doc.Files[0].Candidates) != 1 || doc.Files[0].Candidates[0].Binding != req.Audio || len(doc.CUESHA256) != 64 {
		t.Fatal("独立资料检查无效", doc)
	}
	request(fmt.Sprintf("/api/archives/%d/cue-inspect", g.ID+1), encode(inspection), "1", "", 400)
	t.Log("V040_CUE_INSPECT_HTTP_PASS independent=true explicit_encoding=true ambiguity=true fixed_binding=true same_origin=true")
	registration := prefix + "/cue-registration-preview"
	regReq := req
	regReq.TargetDiscID = 0
	regReq.Encoding = cue.EncodingWindows1252
	request(registration, encode(regReq), "", "", 403)
	request(registration, "null", "1", "", 400)
	var plan archive.CUERegistrationProposal
	must(json.Unmarshal(request(registration, encode(regReq), "1", "", 200), &plan))
	if plan.DraftRelease == nil || plan.DraftRelease.Title != "é" || plan.Preview.Target != nil || len(plan.Tracks) != 2 || plan.Tracks[0].State != "new" {
		t.Fatal("独立建档草案无效", plan)
	}
	t.Log("V040_CUE_REGISTRATION_HTTP_PASS targetless=true original_fields=true no_auto_mapping=true same_origin=true")
	comparison := "/api/musicbrainz/cue-track-comparison"
	cmp := archive.CUEMusicBrainzComparisonRequest{Preview: regReq, Token: plan.Preview.Token, ReleaseMBID: cached.value.Value.ID, MediumPosition: 1}
	request(comparison, encode(cmp), "", "", 403)
	request(comparison, strings.TrimSuffix(encode(cmp), "}")+`,"source":{"title":"forged"}}`, "1", "", 400)
	var compared archive.CUEExternalComparison
	must(json.Unmarshal(request(comparison, encode(cmp), "1", "", 200), &compared))
	if compared.StructureState != "positions_equal" || len(compared.Rows) != 2 || compared.Rows[0].Samples != 588 || compared.Rows[1].DurationState != "unknown" || compared.PreviewToken != cmp.Token {
		t.Fatal("真实 CUE 与缓存来源比较无效", compared)
	}
	cmp.Token = strings.Repeat("0", 64)
	request(comparison, encode(cmp), "1", "", 409)
	cmp.Token = plan.Preview.Token
	cmp.MediumPosition = 9
	request(comparison, encode(cmp), "1", "", 409)
	cmp.MediumPosition = 1
	cached.enabled = false
	request(comparison, encode(cmp), "1", "", 403)
	cached.enabled = true
	t.Log("V050_CUE_EXTERNAL_COMPARISON_HTTP_PASS cached=true fixed_preview=true stale_rejected=true forged_rejected=true disabled_rejected=true no_network=true")

	request(preview, encode(req), "", "", 403)
	request(preview, encode(req), "1", "http://evil.test", 403)
	request(preview, "null", "1", "", 400)
	request(preview, encode(req)+" {}", "1", "", 400)
	request(preview, `{"path":"/etc/passwd"}`, "1", "", 400)
	request(preview, encode(req)+strings.Repeat(" ", 1<<20), "1", "", 413)
	request(fmt.Sprintf("/api/archives/%d/cue-preview", g.ID+1), encode(req), "1", "", 400)
	request(preview, encode(req), "1", "", 409)
	req.Encoding = cue.EncodingUTF8
	request(preview, encode(req), "1", "", 422)
	req.Encoding = cue.EncodingWindows1252
	var p archive.CUEPreview
	must(json.Unmarshal(request(preview, encode(req), "1", "", 200), &p))
	if p.DecodedEncoding != req.Encoding || len(p.Tracks) != 2 || len(p.Token) != 64 {
		t.Fatal("预览无效", p)
	}
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	must(err)
	if snap.Stats().Ready != 0 {
		t.Fatal("预览产生了关联")
	}
	input := archive.ReviewedCUE{RequestKey: "cue-http-test-0001", Preview: req, Token: p.Token, Coverage: "whole", Mappings: mappings}
	request(confirm, encode(input), "", "", 403)
	request(confirm, "null", "1", "", 400)
	bad := input
	bad.Token = strings.Repeat("0", 64)
	request(confirm, encode(bad), "1", "", 409)
	bad = input
	bad.Preview.ArchiveID++
	request(confirm, encode(bad), "1", "", 400)
	var receipt, retry archive.CUEConfirmationReceipt
	must(json.Unmarshal(request(confirm, encode(input), "1", "", 200), &receipt))
	must(json.Unmarshal(request(confirm, encode(input), "1", "", 200), &retry))
	if receipt.Coverage != "whole" || len(receipt.Mappings) != 2 || !reflect.DeepEqual(receipt, retry) {
		t.Fatal("确认凭据不符")
	}
	snap, err = s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	must(err)
	if snap.Stats().Ready != 2 {
		t.Fatal(snap.Stats(), snap.Issues())
	}
	for _, f := range []struct {
		name string
		want []byte
	}{{"A.flac", audio}, {"A.cue", cueData}} {
		b, err := os.ReadFile(filepath.Join(root, f.name))
		must(err)
		if !bytes.Equal(b, f.want) {
			t.Fatal("原件变化", f.name)
		}
	}
	t.Log("CUE_HTTP_ACCEPTANCE_PASS preview=true explicit_encoding=true ambiguity=true same_origin=true bounded_json=true stale_token=true idempotent=true snapshot_ready=2 source_unchanged=true")
}

func TestUngroupedCUEHTTP(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	audio, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	must(err)
	raw := []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n")
	must(os.WriteFile(filepath.Join(root, "A.flac"), audio, 0600))
	must(os.WriteFile(filepath.Join(root, "A.cue"), raw, 0600))
	s, err := archive.Open(ctx, t.TempDir())
	must(err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	must(err)
	files, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	must(err)
	var input archive.UngroupedCUERequest
	for _, f := range files {
		if f.Path == "A.cue" {
			input.CUE = archive.UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
		}
	}
	mux := http.NewServeMux()
	registerCUERoutes(mux, s)
	h := localAPIHandler(mux, "localhost:18590", "localhost:18590")
	post := func(value any, intent string, want int) []byte {
		t.Helper()
		body, err := json.Marshal(value)
		must(err)
		r := httptest.NewRequest("POST", "/api/archives/ungrouped-cue-inspect", bytes.NewReader(body))
		r.Host = "localhost:18590"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Discavium-Write", intent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	post(input, "", 403)
	post(nil, "1", 400)
	var p archive.UngroupedCUEEvidence
	must(json.Unmarshal(post(input, "1", 200), &p))
	if len(p.Files) != 1 || p.Files[0].State != "exact" || len(p.Files[0].Candidates) != 1 {
		t.Fatal(p)
	}
	input.CUE.VersionID++
	post(input, "1", 409)
	groups, err := s.Groups(ctx, 0, 100)
	must(err)
	if len(groups) != 0 {
		t.Fatal("检查创建了档案", groups)
	}
	t.Log("V070_UNGROUPED_CUE_HTTP_PASS explicit=true exact=true stale_rejected=true read_only=true")
}

func TestCUEDecoderUnavailableHTTP(t *testing.T) {
	w := httptest.NewRecorder()
	cueHTTPError(w, fmt.Errorf("实际固定来源: %w", ape.ErrDecoder))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "APE 解码组件或音频读取不可用") || !strings.Contains(w.Body.String(), "保留原审核请求") {
		t.Fatal(w.Code, w.Body.String())
	}
}
