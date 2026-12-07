package archive

import (
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCUEExternalTrackEvidence(t *testing.T) {
	ctx := t.Context()
	s, req, _, _, _, _ := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"One\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Two\"\nINDEX 01 00:00:01\n")
	p, err := s.PreviewCUERegistration(ctx, req)
	check(t, err)
	epoch := readProjectionTestEpoch(t, s.db, 0)
	n1, n2, count := 1, 2, 2
	one, other, rawNumber := "One", "Other", "02"
	ms1, ms2 := int64(13), int64(9000)
	r := musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "Album", Media: []musicbrainz.Medium{
		{Position: &n1, TrackCount: &count, Tracks: []musicbrainz.Track{
			{ID: "22222222-2222-4222-8222-222222222222", Position: &n2, Number: &rawNumber, Title: &other, Length: &ms2},
			{ID: "33333333-3333-4333-8333-333333333333", Position: &n1, Title: &one, Length: &ms1},
		}},
	}}
	out, err := compareCUEMusicBrainz(p, r, 1)
	check(t, err)
	if out.StructureState != "positions_equal" || len(out.Rows) != 2 || out.Rows[0].ExternalRow != 2 || out.Rows[0].TitleState != "equal" || out.Rows[0].Samples != 588 || out.Rows[0].Rate != 44100 || out.Rows[0].DurationState != "equal_at_reported_precision" || out.Rows[1].RawPosition != "02" || out.Rows[1].TitleState != "different" || out.Rows[1].DurationState != "different" {
		t.Fatal("碟轨顺序、时长或标题证据不符", out)
	}
	r.Media[0].Tracks[0].Position = &n1
	out, err = compareCUEMusicBrainz(p, r, 1)
	check(t, err)
	if out.StructureState != "partial_or_unknown" || out.Rows[0].PositionState != "ambiguous" || out.Rows[1].PositionState != "unknown" {
		t.Fatal("重复位置不应被匹配", out)
	}
	r.Media[0].Tracks = r.Media[0].Tracks[1:]
	r.Media[0].Tracks[0].Length = nil
	out, err = compareCUEMusicBrainz(p, r, 1)
	check(t, err)
	if out.Rows[0].DurationMS != nil || out.Rows[0].DurationState != "unknown" || out.Rows[1].PositionState != "unknown" {
		t.Fatal("部分响应或缺失时长被猜测", out)
	}
	if _, err := compareCUEMusicBrainz(p, r, 2); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("未明确存在的碟被选择", err)
	}
	r.Media = append(r.Media, musicbrainz.Medium{Position: &n1})
	if _, err := compareCUEMusicBrainz(p, r, 1); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复碟号未拒绝", err)
	}
	out, err = compareCUEDiscogs(p, []byte(`{"id":42,"title":"Album","tracklist":[{"type_":"track","position":"1","title":"One","duration":"0:00"},{"type_":"track","position":"2","title":"Two","duration":""}]}`))
	check(t, err)
	if out.StructureState != "positions_equal" || out.MediumPosition != nil || out.Rows[0].ExternalID != "" || out.Rows[0].DurationState != "within_source_precision" || out.Rows[1].DurationMS != nil {
		t.Fatal("Discogs 数字位置、精度或身份不符", out)
	}
	out, err = compareCUEDiscogs(p, []byte(`{"id":42,"title":"Album","tracklist":[{"type_":"heading","title":"Side A"},{"type_":"track","position":"A1","title":"One"},{"type_":"index","position":"2","title":"Suite","sub_tracks":[{"type_":"track","position":"2a","title":"Two"}]}]}`))
	check(t, err)
	if out.StructureState != "partial_or_unknown" || len(out.Rows) != 5 || out.Rows[0].PositionState != "unknown" || out.Rows[1].PositionState != "unknown" || out.Rows[2].PositionState != "ambiguous" || out.Rows[3].RawPosition != "A1" || out.Rows[4].PositionState != "ambiguous" || out.Rows[4].ChildRows != 1 || out.Rows[4].ExternalKind != "index" {
		t.Fatal("层级或非数字位置被猜测/展开", out)
	}
	out, err = compareCUEDiscogs(p, []byte(`{"id":43,"title":"Album","tracklist":[{"type_":"track","position":"1","title":"One"}]}`))
	check(t, err)
	if out.StructureState != "partial_or_unknown" || out.Rows[1].PositionState != "position_absent" || out.ComparisonScope != "explicit_discogs_returned_list" {
		t.Fatal("返回位置缺失被误认为一致", out)
	}
	out, err = compareCUEDiscogs(p, []byte(`{"id":44,"title":"Album","tracklist":[{"type_":"track","position":"1","title":"One"},{"type_":"track","position":"2","title":"Two"},{"type_":"track","position":"3","title":"Extra"}]}`))
	check(t, err)
	if len(out.Rows) != 3 || out.Rows[2].PositionState != "cue_position_absent" || out.StructureState != "partial_or_unknown" {
		t.Fatal("额外位置被丢弃", out)
	}
	if readProjectionTestEpoch(t, s.db, 0) != epoch {
		t.Fatal("只读比较改变投影")
	}
	t.Log("V050_CUE_EXTERNAL_TRACK_EVIDENCE_PASS real_cue=true explicit_medium=true unknown=true duplicate=true raw_position=true precision=true hierarchy_unflattened=true no_write=true synthetic_discogs=true")
}
