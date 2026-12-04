package archive

import (
	"context"
	"errors"
	"testing"
)

func TestMetadataBatchList(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "album"})
	check(t, err)
	other, err := s.CreateRelease(ctx, Release{Title: "other"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	req := MetadataBatchRequest{TrackIDs: []int64{track.ID}, Field: "comment", Operation: "cleared"}
	p, err := s.PreviewMetadataBatch(ctx, r.ID, req)
	check(t, err)
	first, err := s.ConfirmMetadataBatch(ctx, r.ID, MetadataBatchConfirm{RequestKey: "batch-list-track-001", Token: p.Token, Request: p.Request})
	check(t, err)
	parent := ParentImpactRequest{Kind: "release", ParentID: r.ID, Field: "title", Operation: "cleared"}
	pp, err := s.PreviewParentImpact(ctx, r.ID, parent)
	check(t, err)
	second, err := s.ConfirmParentImpact(ctx, r.ID, ParentImpactConfirm{RequestKey: "batch-list-parent-001", Token: pp.Token, Request: pp.Request})
	check(t, err)
	_, err = s.RestoreMetadataBatch(ctx, r.ID, first.ID)
	check(t, err)
	list, err := s.MetadataBatches(ctx, r.ID, 0, 1)
	check(t, err)
	if len(list) != 1 || list[0].ID != first.ID || list[0].Kind != "track" || list[0].Field != "comment" || list[0].Operation != "cleared" || list[0].RestoredAt == nil {
		t.Fatal("第一页摘要", list)
	}
	list, err = s.MetadataBatches(ctx, r.ID, first.ID, 1)
	check(t, err)
	if len(list) != 1 || list[0].ID != second.ID || list[0].Kind != "parent" || list[0].Field != "title" || list[0].RestoredAt != nil {
		t.Fatal("第二页摘要", list)
	}
	list, err = s.MetadataBatches(ctx, other.ID, 0, 100)
	check(t, err)
	if list == nil || len(list) != 0 {
		t.Fatal("跨发行版泄漏", list)
	}
	if _, err = s.MetadataBatches(ctx, r.ID, -1, 100); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("非法游标", err)
	}
}
