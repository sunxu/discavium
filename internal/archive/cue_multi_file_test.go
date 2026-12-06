package archive

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/flac"
)

func TestCUEMultiplePhysicalFiles(t *testing.T) {
	ctx := t.Context()
	root, data := t.TempDir(), t.TempDir()
	a, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	// 增加合法 padding，使第二原件字节不同但 PCM 与规格相同。
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	raw := []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")
	original := map[string][]byte{"A.flac": a, "B.flac": b, "album.cue": raw}
	for name, content := range original {
		check(t, os.WriteFile(filepath.Join(root, name), content, 0600))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "多 FILE")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, g.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	bind := map[string]CUEBinding{}
	for _, f := range files {
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				bind[f.Path] = CUEBinding{m.ID, f.ID, f.VersionID}
			}
		}
	}
	r, err := s.CreateRelease(ctx, Release{Title: "多 FILE"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	var mappings []CUETrackMapping
	for _, n := range []int64{1, 2} {
		tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
		check(t, err)
		mappings = append(mappings, CUETrackMapping{int(n), tr.ID})
	}
	req := CUEPreviewRequest{ArchiveID: g.ID, TargetDiscID: d.ID, CUE: bind["album.cue"], Audio: bind["A.flac"], AdditionalAudio: []CUEBinding{bind["B.flac"]}, Mode: cue.AppendGap}
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if len(p.Tracks) != 2 || p.Tracks[0].Confirmable || !p.Tracks[1].Confirmable || len(p.Tracks[0].Spans) != 2 || p.Tracks[0].Samples != 2352 || p.Tracks[1].Spans[0] != (cue.Span{Source: 1, Start: 588, End: 1764}) || len(p.AdditionalEvidence) != 1 || p.AdditionalEvidence[0].Path != "B.flac" {
		t.Fatal("复合区间证据不符", p)
	}
	input := ReviewedCUE{RequestKey: "multi-file-confirm-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings}
	if _, err = s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("复合区间不得冒充单源资产", err)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link").Scan(&count))
	if count != 0 {
		t.Fatal("复合区间拒绝后发生写入")
	}
	// 隔离事务构造与真实预览匹配的未来复合收据，验证组证据；最终回滚。
	// 公共确认仍保持关闭，原有单物理测试随后照常执行。
	func() {
		tx, err := s.db.BeginTx(ctx, nil)
		check(t, err)
		defer tx.Rollback()
		ar, err := confirmArchiveReleaseTx(ctx, tx, g.ID, r.ID, "partial")
		check(t, err)
		q := p
		q.Tracks = append([]CUETrackPreview(nil), p.Tracks...)
		q.Tracks[0].Confirmable = true
		q.Tracks[0].Reason = ""
		var links []int64
		for _, sp := range q.Tracks[0].Spans {
			b := req.audioBindings()[sp.Source]
			id, err := confirmTrackAssetRangeTx(ctx, tx, mappings[0].TrackID, ar, b.MemberID, b.VersionID, &assetSampleRange{sp.Start, sp.End})
			check(t, err)
			links = append(links, id)
		}
		receipt := CUEConfirmationReceipt{RequestKey: "composite-evidence-0001", ArchiveReleaseLinkID: ar, Preview: q, Coverage: "partial", ConfirmedAt: associationStamp(), Mappings: []CUEConfirmedTrack{{CUETrackMapping: mappings[0], LinkID: links[0]}}}
		raw, err := json.Marshal(receipt)
		check(t, err)
		row, err := tx.ExecContext(ctx, "INSERT INTO cue_confirmation(request_key,request_hash,archive_release_link_id,cue_version_id,audio_version_id,receipt_json,confirmed_at) VALUES(?,?,?,?,?,?,?)", receipt.RequestKey, q.Token, ar, req.CUE.VersionID, req.Audio.VersionID, string(raw), receipt.ConfirmedAt)
		check(t, err)
		cid, err := row.LastInsertId()
		check(t, err)
		for i, id := range links {
			_, err = tx.ExecContext(ctx, "INSERT INTO cue_confirmation_track(track_asset_link_id,confirmation_id,cue_track_number,physical_position) VALUES(?,?,1,?)", id, cid, i)
			check(t, err)
		}
		e, err := readVirtualCompositeEvidence(ctx, tx, mappings[0].TrackID, links[0])
		check(t, err)
		if len(e.Parts) != 2 || !reflect.DeepEqual(e.Spans, q.Tracks[0].Spans) || e.Parts[1].Ref.VersionID != req.AdditionalAudio[0].VersionID {
			t.Fatal("复合证据不符", e)
		}
		_, err = tx.ExecContext(ctx, "UPDATE cue_confirmation_track SET physical_position=2 WHERE track_asset_link_id=?", links[1])
		check(t, err)
		if _, err := readVirtualCompositeEvidence(ctx, tx, mappings[0].TrackID, links[0]); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("错误顺序未拒绝", err)
		}
		_, err = tx.ExecContext(ctx, "UPDATE cue_confirmation_track SET physical_position=1 WHERE track_asset_link_id=?", links[1])
		check(t, err)
		_, err = tx.ExecContext(ctx, "UPDATE track_asset_link SET ended_at='ended' WHERE id=?", links[1])
		check(t, err)
		if _, err := readVirtualCompositeEvidence(ctx, tx, mappings[0].TrackID, links[0]); !errors.Is(err, ErrVirtualSourceAmbiguous) {
			t.Fatal("半组未拒绝", err)
		}
		t.Log("CUE_COMPOSITE_EVIDENCE_PASS ordered=true fixed_versions=true partial_rejected=true wrong_position_rejected=true public_confirm_closed=true")
	}()
	bad := req
	bad.AdditionalAudio = nil
	if _, err = s.PreviewCUE(ctx, bad); err == nil {
		t.Fatal("缺少 FILE 未拒绝")
	}
	bad.AdditionalAudio = []CUEBinding{req.Audio}
	if _, err = s.PreviewCUE(ctx, bad); err == nil {
		t.Fatal("重复 FILE 绑定未拒绝")
	}
	bad.AdditionalAudio = []CUEBinding{req.AdditionalAudio[0]}
	bad.AdditionalAudio[0].VersionID += 100000
	if _, err = s.PreviewCUE(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧额外源未拒绝", err)
	}
	req.Mode = cue.PrependGap
	p, err = s.PreviewCUE(ctx, req)
	check(t, err)
	if !p.Tracks[0].Confirmable || !p.Tracks[1].Confirmable || p.Tracks[0].Spans[0] != (cue.Span{Source: 0, Start: 0, End: 1764}) || p.Tracks[1].Spans[0] != (cue.Span{Source: 1, Start: 0, End: 1764}) {
		t.Fatal("前置策略不符", p)
	}
	reversed := req
	reversed.Audio = req.AdditionalAudio[0]
	reversed.AdditionalAudio = []CUEBinding{req.Audio}
	q, err := s.PreviewCUE(ctx, reversed)
	check(t, err)
	if q.Token == p.Token || q.Tracks[0].Spans[0].Source != 1 || q.Tracks[1].Spans[0].Source != 0 {
		t.Fatal("FILE 顺序与绑定索引混淆", q)
	}
	input.Preview, input.Token = req, p.Token
	path := filepath.Join(root, "B.flac")
	st, err := os.Stat(path)
	check(t, err)
	changed := bytes.Clone(b)
	changed[len(changed)-1] ^= 1
	check(t, os.WriteFile(path, changed, 0600))
	check(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	if _, err = s.ConfirmCUE(ctx, input); err == nil {
		t.Fatal("额外源实际帧变化未拒绝")
	}
	check(t, os.WriteFile(path, b, 0600))
	check(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	// 重新扫描/预览由当前实际观察决定，不猜测旧令牌仍有效。
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	p, err = s.PreviewCUE(ctx, req)
	check(t, err)
	input.Token = p.Token
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	retry, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, retry) {
		t.Fatal("幂等收据不一致")
	}
	for i, m := range out.Mappings {
		var version, start, end int64
		check(t, s.db.QueryRowContext(ctx, "SELECT a.content_version_id,a.start_frame,a.end_frame FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id WHERE l.id=?", m.LinkID).Scan(&version, &start, &end))
		if version != req.audioBindings()[i].VersionID || start != 0 || end != 1764 {
			t.Fatal("物理资产版本/区间不符", version, start, end)
		}
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	defer s.Close()
	retry, err = s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, retry) {
		t.Fatal("重启幂等不符")
	}
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if snap.Stats().Ready != 2 || snap.ResourceStats().IndexCount != 2 {
		t.Fatal(snap.Stats(), snap.ResourceStats(), snap.Issues())
	}
	for _, f := range snap.Files() {
		v, err := snap.Open(ctx, f.Path)
		check(t, err)
		got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
		check(t, v.Close())
		check(t, err)
		idx, err := flac.BuildFrameIndex(ctx, bytes.NewReader(got), int64(len(got)), 1<<20)
		check(t, err)
		if idx.TotalSamples() != 1764 {
			t.Fatal("虚拟采样数不符")
		}
	}
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(want, got) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("CUE_MULTI_FILE_PHYSICAL_PASS files=2 tracks=2 composite_rejected=true binding_order=true stale_second_source=true idempotent=true restart=true snapshot=true source_unchanged=true")
}
