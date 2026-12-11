package archive

import (
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

// 用旧完整核查作反证真值：保守代际拒绝允许，漏拒绝不允许。
// 所有变化仅作用于独立临时库。
func TestProjectionPublicationGuard(t *testing.T) {
	ctx := t.Context()
	s, req, _, _, _, _ := cueAuthorizedFixtureText(t, cue.EncodingUTF8, "FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\nTRACK 02 AUDIO\nINDEX 01 00:00:02\n")
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "发布核查"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "无关发行"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n := int64(1)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	req.TargetDiscID, req.Mode, req.ShowShortHTOA = d.ID, cue.AppendGap, true
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	receipt, err := s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "publication-guard-probe-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{Number: 1, TrackID: tr.ID}}})
	check(t, err)
	artist, err := s.CreateArtist(ctx, Artist{Name: "署名"})
	check(t, err)
	ids := []int64{r.ID}
	cases := []struct {
		name   string
		dirty  bool
		change func()
	}{
		{"unrelated_release", false, func() {
			check(t, s.SetMetadataFields(ctx, "release", other.ID, MetadataFields{Genres: []string{"Other"}}))
		}},
		{"rolled_back", false, func() {
			tx, err := s.db.BeginTx(ctx, nil)
			check(t, err)
			_, err = tx.ExecContext(ctx, "UPDATE release SET title='rollback' WHERE id=?", r.ID)
			check(t, err)
			check(t, tx.Rollback())
		}},
		{"release_title", true, func() {
			_, err := s.db.ExecContext(ctx, "UPDATE release SET title='changed' WHERE id=?", r.ID)
			check(t, err)
		}},
		{"release_metadata", true, func() {
			check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
		}},
		{"track_title", true, func() {
			_, err := s.db.ExecContext(ctx, "UPDATE release_track SET title='new title' WHERE id=?", tr.ID)
			check(t, err)
		}},
		{"disc_number", true, func() {
			_, err := s.db.ExecContext(ctx, "UPDATE disc SET number=2 WHERE id=?", d.ID)
			check(t, err)
		}},
		{"credits", true, func() {
			check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: artist.ID, CreditedName: "署名"}}))
		}},
		{"metadata_mode", true, func() {
			check(t, s.SetMetadataMode(ctx, "track", tr.ID, MetadataModeRequest{Field: "genres", Mode: "cleared"}))
		}},
		{"cover", true, func() {
			_, err := s.UploadCover(ctx, "release", r.ID, coverFixture(t, "jpeg"))
			check(t, err)
		}},
		{"cover_cleared", true, func() {
			_, err := s.SetCover(ctx, "track", tr.ID, CoverRequest{Mode: "cleared"})
			check(t, err)
		}},
		{"track_set", true, func() {
			n := int64(2)
			_, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
			check(t, err)
		}},
		{"cue_link_ended", true, func() {
			check(t, s.EndTrackAsset(ctx, receipt.Mappings[0].LinkID))
		}},
		{"source_revoked", true, func() {
			check(t, s.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
		}},
	}
	oldRejected, conservative := 0, 0
	for _, c := range cases {
		v, _, err := s.prepareProjectedSnapshot(ctx, ids)
		check(t, err)
		check(t, v.validateFull(ctx))
		check(t, v.Validate(ctx))
		c.change()
		oldErr := v.validateFull(ctx)
		newErr := v.Validate(ctx)
		if oldErr != nil {
			oldRejected++
			if newErr == nil {
				t.Fatal("漏拒绝", c.name, oldErr)
			}
		} else if newErr != nil {
			conservative++
		}
		if c.dirty && !errors.Is(newErr, ErrReleaseConflict) || !c.dirty && (oldErr != nil || newErr != nil) {
			t.Fatal("代际核查不符", c.name, oldErr, newErr)
		}
		t.Logf("PROJECTION_PUBLICATION_CASE name=%s old_rejected=%t generation_rejected=%t", c.name, oldErr != nil, newErr != nil)
	}
	t.Logf("PROJECTION_PUBLICATION_GUARD_PASS cases=%d old_rejected=%d conservative=%d false_accept=0", len(cases), oldRejected, conservative)
}
