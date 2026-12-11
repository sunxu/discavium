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
		mappings = append(mappings, CUETrackMapping{Number: int(n), TrackID: tr.ID})
	}
	req := CUEPreviewRequest{ArchiveID: g.ID, TargetDiscID: d.ID, CUE: bind["album.cue"], Audio: bind["A.flac"], AdditionalAudio: []CUEBinding{bind["B.flac"]}, Mode: cue.AppendGap}
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if len(p.Tracks) != 2 || !p.Tracks[0].Confirmable || !p.Tracks[1].Confirmable || len(p.Tracks[0].Spans) != 2 || p.Tracks[0].Samples != 2352 || p.Tracks[1].Spans[0] != (cue.Span{Source: 1, Start: 588, End: 1764}) || len(p.AdditionalEvidence) != 1 || p.AdditionalEvidence[0].Path != "B.flac" {
		t.Fatal("复合区间证据不符", p)
	}
	input := ReviewedCUE{RequestKey: "multi-file-confirm-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: mappings}
	badInput := input
	badInput.Mappings = []CUETrackMapping{mappings[0], {Number: 2, TrackID: mappings[1].TrackID + 100000}}
	if _, err = s.ConfirmCUE(ctx, badInput); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("错误复合映射未拒绝", err)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link").Scan(&count))
	if count != 0 {
		t.Fatal("复合区间拒绝后发生写入")
	}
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
	testCompositeSnapshot(t, s, req, root)
	for name, want := range original {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(want, got) {
			t.Fatal("原件被修改", name)
		}
	}
	t.Log("CUE_MULTI_FILE_PHYSICAL_PASS files=2 tracks=2 invalid_mapping_rejected=true binding_order=true stale_second_source=true idempotent=true restart=true snapshot=true source_unchanged=true")
}

func testCompositeSnapshot(t *testing.T, s *Store, req CUEPreviewRequest, root string) {
	t.Helper()
	ctx := t.Context()
	r, err := s.CreateRelease(ctx, Release{Title: "复合输出验收"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n := int64(1)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	req.TargetDiscID, req.Mode = d.ID, cue.AppendGap
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	// 第二物理区间与既有全轨冲突：须回滚先插入的第一物理区间。
	otherNumber := int64(3)
	other, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &otherNumber})
	check(t, err)
	ar, err := s.ConfirmArchiveRelease(ctx, req.ArchiveID, r.ID, "partial")
	check(t, err)
	existing, err := s.ConfirmTrackAsset(ctx, other.ID, ar, req.AdditionalAudio[0].MemberID, req.AdditionalAudio[0].VersionID)
	check(t, err)
	p, err = s.PreviewCUE(ctx, req)
	check(t, err)
	input := ReviewedCUE{RequestKey: "composite-confirm-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: track.ID}}}
	if _, err := s.ConfirmCUE(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("第二物理区间冲突未拒绝", err)
	}
	links, err := s.TrackAssetLinks(ctx, track.ID, 0, 100)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("复合事务留下第一物理区间", links)
	}
	old, err := s.TrackAssetLinks(ctx, other.ID, 0, 100)
	check(t, err)
	if len(old) != 1 || old[0].ID != existing || old[0].EndedAt != nil {
		t.Fatal("冲突改变既有关系")
	}
	check(t, s.EndTrackAsset(ctx, existing))
	p, err = s.PreviewCUE(ctx, req)
	check(t, err)
	input.Token = p.Token
	receipt, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if len(receipt.Mappings) != 1 || len(receipt.Mappings[0].AdditionalLinkIDs) != 1 {
		t.Fatal("复合收据未记录全部物理关联", receipt)
	}
	anchor, secondID := receipt.Mappings[0].LinkID, receipt.Mappings[0].AdditionalLinkIDs[0]
	retry, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, retry) {
		t.Fatal("复合重试凭据不符")
	}
	links, err = s.TrackAssetLinks(ctx, track.ID, 0, 100)
	check(t, err)
	if len(links) != 2 || links[0].ID != anchor || links[1].ID != secondID || links[0].CUEGroupAnchorID == nil || *links[0].CUEGroupAnchorID != anchor || links[1].CUEGroupAnchorID == nil || *links[1].CUEGroupAnchorID != anchor ||
		links[0].ContentVersionID != req.Audio.VersionID || links[1].ContentVersionID != req.AdditionalAudio[0].VersionID || links[0].StartFrame != 0 || links[0].EndFrame != 1764 || links[1].StartFrame != 0 || links[1].EndFrame != 588 {
		t.Fatal("复合物理关系不符", links)
	}
	func() {
		tx, err := s.db.BeginTx(ctx, nil)
		check(t, err)
		defer tx.Rollback()
		e, err := readVirtualCompositeEvidence(ctx, tx, track.ID, anchor)
		check(t, err)
		if len(e.Parts) != 2 || !reflect.DeepEqual(e.Spans, p.Tracks[0].Spans) {
			t.Fatal("复合证据不符", e)
		}
		_, err = tx.ExecContext(ctx, "UPDATE cue_confirmation_track SET physical_position=2 WHERE track_asset_link_id=?", secondID)
		check(t, err)
		if _, err := readVirtualCompositeEvidence(ctx, tx, track.ID, anchor); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("错误顺序未拒绝", err)
		}
		_, err = tx.ExecContext(ctx, "UPDATE cue_confirmation_track SET physical_position=1 WHERE track_asset_link_id=?", secondID)
		check(t, err)
		_, err = tx.ExecContext(ctx, "UPDATE track_asset_link SET ended_at='ended' WHERE id=?", secondID)
		check(t, err)
		if _, err := readVirtualCompositeEvidence(ctx, tx, track.ID, anchor); !errors.Is(err, ErrVirtualSourceAmbiguous) {
			t.Fatal("半组未拒绝", err)
		}
	}()
	t.Log("CUE_COMPOSITE_EVIDENCE_PASS ordered=true fixed_versions=true partial_rejected=true wrong_position_rejected=true public_confirm=true")
	first, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if first.Stats().Ready != 1 || first.Stats().Recomputed != 1 || first.ResourceStats().IndexCount != 2 {
		t.Fatal(first.Stats(), first.ResourceStats(), first.Issues())
	}
	warm, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if warm.Stats().Reused != 1 || warm.ID() != first.ID() {
		t.Fatal("复合属性未复用", warm.Stats())
	}
	f := warm.Files()[0]
	v, err := warm.Open(ctx, f.Path)
	check(t, err)
	got, err := io.ReadAll(io.NewSectionReader(v, 0, v.Size()))
	check(t, err)
	check(t, v.Close())
	if int64(len(got)) != f.Size || warm.ResourceStats().ActiveHandles != 0 || warm.ResourceStats().HeaderBytes != 0 || warm.resources.activeSources != 0 {
		t.Fatal("输出大小或配额不符")
	}
	m, err := flac.Parse(bytes.NewReader(got), int64(len(got)))
	check(t, err)
	if m.TotalSamples != 2352 || m.FrameOffset != f.HeaderSize {
		t.Fatal("复合采样或头部不符")
	}
	direct, err := s.OpenVirtualTrack(ctx, track.ID)
	check(t, err)
	directBytes, err := io.ReadAll(io.NewSectionReader(direct, 0, direct.Size()))
	check(t, direct.Close())
	check(t, err)
	if !bytes.Equal(got, directBytes) {
		t.Fatal("直接与快照输出不符")
	}
	path := filepath.Join(t.TempDir(), "composite.flac")
	check(t, os.WriteFile(path, got, 0600))
	t.Run("composite_independent_pcm", func(t *testing.T) {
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
		a, b := decode(filepath.Join(root, "A.flac")), decode(filepath.Join(root, "B.flac"))
		if len(a) != 1764*4 || len(b) != 1764*4 || !bytes.Equal(decode(path), append(a, b[:588*4]...)) {
			t.Fatal("复合独立 PCM 不符")
		}
		t.Log("CUE_COMPOSITE_SNAPSHOT_PCM_PASS sources=2 samples=2352 independent_decode=true")
	})
	// 现场来源变化时旧快照不得自动切换。
	second := filepath.Join(root, "B.flac")
	st, err := os.Stat(second)
	check(t, err)
	check(t, os.Chtimes(second, st.ModTime().Add(1000000000), st.ModTime().Add(1000000000)))
	if _, err := warm.Open(ctx, f.Path); err == nil {
		t.Fatal("第二来源变化未拒绝")
	}
	check(t, os.Chtimes(second, st.ModTime(), st.ModTime()))
	if warm.resources.activeSources != 0 || warm.ResourceStats().ActiveHandles != 0 || warm.ResourceStats().HeaderBytes != 0 {
		t.Fatal("失败打开泄漏资源")
	}
	t.Log("CUE_COMPOSITE_SNAPSHOT_PASS sources=2 samples=2352 warm_reuse=true exact_size=true direct_equal=true second_conflict=true rollback=true")
	for _, id := range []int64{anchor, secondID} {
		if err := s.EndTrackAsset(ctx, id); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("旧入口拆散复合组", err)
		}
	}
	if err := s.EndCUECompositeTrack(ctx, secondID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("非组首解除未拒绝", err)
	}
	check(t, s.EndCUECompositeTrack(ctx, anchor))
	check(t, s.EndCUECompositeTrack(ctx, anchor))
	retry, err = s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(retry, receipt) {
		t.Fatal("历史收据变化")
	}
	links, err = s.TrackAssetLinks(ctx, track.ID, 0, 100)
	check(t, err)
	if len(links) != 2 || links[0].EndedAt == nil || links[1].EndedAt == nil || *links[0].EndedAt != *links[1].EndedAt {
		t.Fatal("未原子结束整组", links)
	}
	after, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	if after.Stats().Ready != 0 {
		t.Fatal("历史重放重新激活复合轨")
	}
	t.Log("CUE_COMPOSITE_CONFIRM_PASS exact_relations=true conflict_rollback=true idempotent=true atomic_end=true history=true")
}
