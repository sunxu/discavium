package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEConfirmRanges(t *testing.T) {
	ctx := t.Context()
	s, req, root, data, audio, cueData := cueAuthorizedFixture(t, cue.EncodingUTF16LE)
	r, err := s.CreateRelease(ctx, Release{Title: "CUE release"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	req.TargetDiscID = d.ID
	var tracks []ReleaseTrack
	for _, n := range []int64{1, 2} {
		title := "既有人工标题"
		tr, e := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n, Title: &title})
		check(t, e)
		tracks = append(tracks, tr)
	}
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	if p.Target == nil || len(p.Target.Tracks) != 2 {
		t.Fatal("目标结构缺失")
	}
	input := ReviewedCUE{RequestKey: "cue-confirm-test-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tracks[0].ID}, {Number: 2, TrackID: tracks[1].ID}}}
	changed := tracks[1]
	title := "后来修改"
	changed.Title = &title
	check(t, s.UpdateReleaseTrack(ctx, changed))
	if _, e := s.ConfirmCUE(ctx, input); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("陈旧目标未拒绝", e)
	}
	check(t, s.UpdateReleaseTrack(ctx, tracks[1]))
	// 第二项错误必须回滚已经写入的第一项及新归属。
	bad := input
	bad.Mappings = []CUETrackMapping{{Number: 1, TrackID: tracks[0].ID}, {Number: 2, TrackID: tracks[1].ID + 1000}}
	if _, e := s.ConfirmCUE(ctx, bad); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("错误映射未拒绝", e)
	}
	for _, table := range []string{"audio_asset", "track_asset_link", "archive_release_link", "cue_confirmation", "cue_confirmation_track"} {
		var n int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Fatal("失败事务泄漏", table, n)
		}
	}
	out, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if len(out.Mappings) != 2 || out.Preview.DecodedEncoding != cue.EncodingUTF16LE {
		t.Fatal("确认凭据不符", out)
	}
	for j, m := range out.Mappings {
		var start, end, version int64
		check(t, s.db.QueryRowContext(ctx, `SELECT a.start_frame,a.end_frame,a.content_version_id FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id WHERE l.id=?`, m.LinkID).Scan(&start, &end, &version))
		want := p.Tracks[j].Spans[0]
		if start != want.Start || end != want.End || version != req.Audio.VersionID {
			t.Fatal("资产区间不符", start, end, version)
		}
		tr, e := s.ReleaseTrack(ctx, m.TrackID)
		check(t, e)
		if !reflect.DeepEqual(tr, tracks[j]) {
			t.Fatal("人工字段变化", tr)
		}
	}
	if _, e := s.ConfirmTrackAsset(ctx, tracks[0].ID, out.ArchiveReleaseLinkID, req.Audio.MemberID, req.Audio.VersionID); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("旧全轨入口覆盖 CUE 关联", e)
	}
	third := int64(3)
	other, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &third})
	check(t, err)
	if _, e := s.ConfirmTrackAsset(ctx, other.ID, out.ArchiveReleaseLinkID, req.Audio.MemberID, req.Audio.VersionID); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("旧全轨入口接受同归属重叠来源", e)
	}
	retry, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, retry) {
		t.Fatal("重试凭据不符")
	}
	bad = input
	bad.Coverage = "unknown"
	if _, e := s.ConfirmCUE(ctx, bad); !errors.Is(e, ErrReleaseConflict) {
		t.Fatal("同键不同请求未拒绝", e)
	}
	check(t, s.EndTrackAsset(ctx, out.Mappings[0].LinkID))
	retry, err = s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(out, retry) {
		t.Fatal("历史重试不符")
	}
	var active int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE ended_at IS NULL").Scan(&active))
	if active != 1 {
		t.Fatal("重试重新激活历史")
	}
	check(t, s.Close())
	reopened, e := Open(ctx, data)
	check(t, e)
	defer reopened.Close()
	retry, e = reopened.ConfirmCUE(ctx, input)
	check(t, e)
	if !reflect.DeepEqual(out, retry) {
		t.Fatal("重启凭据不符")
	}
	for _, f := range []struct {
		name string
		b    []byte
	}{{"A.flac", audio}, {"A.cue", cueData}} {
		b, e := os.ReadFile(filepath.Join(root, f.name))
		check(t, e)
		if !bytes.Equal(b, f.b) {
			t.Fatal("原件变化", f.name)
		}
	}
	t.Log("CUE_CONFIRM_RANGES_PASS tracks=2 exact_ranges=true stale_target=true rollback=true idempotent=true history=true legacy_full_rejected=true overlapping_full_rejected=true restart=true metadata_unchanged=true source_unchanged=true")
}

func TestCUEConfirmStaleBytes(t *testing.T) {
	ctx := t.Context()
	s, req, root, _, _, cueData := cueAuthorizedFixture(t, cue.EncodingUTF8)
	r, e := s.CreateRelease(ctx, Release{Title: "stale cue"})
	check(t, e)
	d, e := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, e)
	req.TargetDiscID = d.ID
	n := int64(1)
	tr, e := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, e)
	p, e := s.PreviewCUE(ctx, req)
	check(t, e)
	file := filepath.Join(root, "A.cue")
	stat, e := os.Stat(file)
	check(t, e)
	changed := bytes.Replace(cueData, []byte("中文"), []byte("日文"), 1)
	if len(changed) != len(cueData) || bytes.Equal(changed, cueData) {
		t.Fatal("反证输入错误")
	}
	check(t, os.WriteFile(file, changed, 0600))
	check(t, os.Chtimes(file, stat.ModTime(), stat.ModTime()))
	input := ReviewedCUE{RequestKey: "cue-stale-bytes-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}}
	if _, e := s.ConfirmCUE(ctx, input); e == nil {
		t.Fatal("陈旧原始 CUE 字节未拒绝")
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM audio_asset").Scan(&count))
	if count != 0 {
		t.Fatal("陈旧确认产生资产")
	}
	after, e := os.ReadFile(file)
	check(t, e)
	if !bytes.Equal(after, changed) {
		t.Fatal("确认改写了用户文件")
	}
	t.Log("CUE_CONFIRM_STALE_BYTES_PASS changed_cue=true same_size=true restored_mtime=true no_write=true")
}

// 全部归属仅为显式人工声明，不等于登记覆盖或已验证完整原抓。
func TestCUEExplicitCoverage(t *testing.T) {
	for _, coverage := range []string{"unknown", "partial", "whole"} {
		t.Run(coverage, func(t *testing.T) {
			ctx := t.Context()
			s, req, root, _, audio, cueData := cueAuthorizedFixture(t, cue.EncodingUTF16LE)
			r, err := s.CreateRelease(ctx, Release{Title: "CUE coverage"})
			check(t, err)
			d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
			check(t, err)
			req.TargetDiscID = d.ID
			var mappings []CUETrackMapping
			for _, n := range []int64{1, 2} {
				tr, e := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
				check(t, e)
				mappings = append(mappings, CUETrackMapping{Number: int(n), TrackID: tr.ID})
			}
			zero := int64(0)
			_, err = s.SetArchiveCollection(ctx, req.ArchiveID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
			check(t, err)
			p, err := s.PreviewCUE(ctx, req)
			check(t, err)
			input := ReviewedCUE{RequestKey: "v060-cue-coverage-0001", Preview: req, Token: p.Token, Coverage: coverage, Mappings: mappings}
			for _, invalid := range []string{"", "automatic"} {
				bad := input
				bad.Coverage = invalid
				if _, e := s.ConfirmCUE(ctx, bad); !errors.Is(e, ErrInvalidReleaseData) {
					t.Fatal("无明确合法归属未拒绝", e)
				}
			}
			var count int
			check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM archive_release_link").Scan(&count))
			if count != 0 {
				t.Fatal("无效声明产生关系", count)
			}
			out, err := s.ConfirmCUE(ctx, input)
			check(t, err)
			if out.Coverage != coverage || len(out.Mappings) != 2 {
				t.Fatal("归属凭据不符", out)
			}
			var stored string
			check(t, s.db.QueryRowContext(ctx, "SELECT coverage FROM archive_release_link WHERE id=?", out.ArchiveReleaseLinkID).Scan(&stored))
			if stored != coverage {
				t.Fatal("归属被自动改写", stored)
			}
			col, err := s.ReleaseCollection(ctx, r.ID)
			check(t, err)
			wantWhole := int64(0)
			if coverage == "whole" {
				wantWhole = 1
			}
			if col.DeclaredWholeRips != wantWhole || col.CoveredKnownTracks != 2 || col.VerifiedCompleteRips != nil {
				t.Fatal("人工声明、登记覆盖和完整原抓混淆", col)
			}
			retry, err := s.ConfirmCUE(ctx, input)
			check(t, err)
			if !reflect.DeepEqual(out, retry) {
				t.Fatal("同请求回执变化")
			}
			bad := input
			bad.Coverage = "whole"
			if coverage == "whole" {
				bad.Coverage = "partial"
			}
			if _, e := s.ConfirmCUE(ctx, bad); !errors.Is(e, ErrReleaseConflict) {
				t.Fatal("同键不同声明未拒绝", e)
			}
			for name, want := range map[string][]byte{"A.flac": audio, "A.cue": cueData} {
				got, e := os.ReadFile(filepath.Join(root, name))
				check(t, e)
				if !bytes.Equal(got, want) {
					t.Fatal("原件变化", name)
				}
			}
		})
	}
	t.Log("V060_CUE_EXPLICIT_COVERAGE_PASS three_values=true invalid_rejected=true no_auto_whole=true verified_complete_unknown=true replay=true source_unchanged=true")
}

func TestReleaseDetailStrictCUEConfirmation(t *testing.T) {
	ctx := t.Context()
	s, req, root, data, audio, cueData := cueAuthorizedFixture(t, cue.EncodingUTF16LE)
	defer func() { s.Close() }()
	r, err := s.CreateRelease(ctx, Release{Title: "CUE detail"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "CUE detail"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	req.TargetDiscID = d.ID
	one := int64(1)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &one})
	check(t, err)
	preview, err := s.PreviewCUE(ctx, req)
	check(t, err)
	zero := int64(0)
	input := ReviewedCUE{RequestKey: "detail-cue-attribution", Preview: req, Token: preview.Token, Coverage: "partial", Mappings: []CUETrackMapping{}, ExpectedArchiveLinkID: &zero, ExpectedReleaseID: r.ID}
	wrong := input
	wrong.ExpectedReleaseID = other.ID
	if _, err = s.ConfirmCUE(ctx, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受错误发行身份", err)
	}
	legacy := input
	legacy.ExpectedArchiveLinkID = nil
	legacy.ExpectedReleaseID = 0
	if _, err = s.ConfirmCUE(ctx, legacy); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("旧请求接受空映射", err)
	}
	receipt, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if receipt.ArchiveReleaseLinkID <= 0 || len(receipt.Mappings) != 0 {
		t.Fatal(receipt)
	}
	again, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, again) {
		t.Fatal("仅归属重放变化")
	}
	preview, err = s.PreviewCUE(ctx, req)
	check(t, err)
	stale := input
	stale.RequestKey = "detail-cue-stale-link"
	stale.Token = preview.Token
	stale.Mappings = []CUETrackMapping{{Number: 1, TrackID: track.ID}}
	if _, err = s.ConfirmCUE(ctx, stale); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受已变化的归属", err)
	}
	noop := input
	noop.RequestKey = "detail-cue-noop-0001"
	noop.ExpectedArchiveLinkID = &receipt.ArchiveReleaseLinkID
	if _, err = s.ConfirmCUE(ctx, noop); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("接受已有归属的空操作", err)
	}
	stale.RequestKey = "detail-cue-fixed-0001"
	stale.ExpectedArchiveLinkID = &receipt.ArchiveReleaseLinkID
	fixed, err := s.ConfirmCUE(ctx, stale)
	check(t, err)
	if len(fixed.Mappings) != 1 || fixed.ArchiveReleaseLinkID != receipt.ArchiveReleaseLinkID {
		t.Fatal(fixed)
	}
	preview, err = s.PreviewCUE(ctx, req)
	check(t, err)
	repeat := stale
	repeat.RequestKey = "detail-cue-repeat-0001"
	repeat.Token = preview.Token
	if _, err = s.ConfirmCUE(ctx, repeat); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("接受已占用目标", err)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM cue_confirmation").Scan(&count))
	if count != 2 {
		t.Fatal("拒绝后产生凭据", count)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	again, err = s.ConfirmCUE(ctx, stale)
	check(t, err)
	if !reflect.DeepEqual(fixed, again) {
		t.Fatal("重启后回执变化")
	}
	for name, want := range map[string][]byte{"A.flac": audio, "A.cue": cueData} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(want, got) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("P301_STRICT_CUE_CONFIRM_PASS exact_release=true attribution_only=true stale_link_rejected=true noop_rejected=true fixed_rejected=true restart_replay=true originals_unchanged=true")
}
