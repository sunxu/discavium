package archive

import (
	"errors"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestArtistDirectoryFreezeAndPreserve(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	artistSource := musicbrainz.CatalogArtist{ID: "11111111-1111-4111-8111-111111111111", Name: "A"}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	artistSnapshot := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: artistSource, FetchedAt: stamp}
	p, err := s.PreviewCatalogArtist(ctx, artistSnapshot)
	check(t, err)
	profiles, err := s.CollectionScopeProfiles(ctx)
	check(t, err)
	confirmed, err := s.ConfirmCatalogArtist(ctx, artistSnapshot, ConfirmCatalogArtistRequest{MBID: artistSource.ID, EvidenceKey: p.EvidenceKey, ProfileID: profiles.DefaultProfileID})
	check(t, err)
	id := confirmed.Artist.ID
	base, err := s.ArtistDirectory(ctx, id, 0, 50)
	check(t, err)
	if base.State != "unknown" || base.FetchedAt != "" {
		t.Fatal(base)
	}
	group := func(mbid, title string) musicbrainz.CatalogReleaseGroup {
		return musicbrainz.CatalogReleaseGroup{ReleaseGroup: musicbrainz.ReleaseGroup{ID: mbid, Title: title}, ArtistCredit: []musicbrainz.Credit{{Artist: musicbrainz.Artist{ID: artistSource.ID, Name: artistSource.Name}}}}
	}
	g1 := group("22222222-2222-4222-8222-222222222222", "第一张")
	g2 := group("33333333-3333-4333-8333-333333333333", "第二张")
	snapshot := musicbrainz.SourceResult[musicbrainz.ArtistDirectory]{Value: musicbrainz.ArtistDirectory{ArtistID: artistSource.ID, Groups: []musicbrainz.CatalogReleaseGroup{g1, g2}}, FetchedAt: stamp}
	var epochBefore, epochAfter int64
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch WHERE singleton=1").Scan(&epochBefore))
	preview, err := s.PreviewArtistDirectory(ctx, id, snapshot)
	check(t, err)
	if len(preview.Changes) != 2 || preview.Changes[0].State != "new" {
		t.Fatal(preview)
	}
	unchanged, err := s.ArtistDirectory(ctx, id, 0, 50)
	check(t, err)
	if unchanged.State != "unknown" {
		t.Fatal("预览写入目录", unchanged)
	}
	if err = s.ConfirmArtistDirectory(ctx, id, snapshot, "stale"); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧预览", err)
	}
	check(t, s.ConfirmArtistDirectory(ctx, id, snapshot, preview.EvidenceKey))
	check(t, s.db.QueryRowContext(ctx, "SELECT generation FROM virtual_projection_epoch WHERE singleton=1").Scan(&epochAfter))
	if epochBefore != epochAfter {
		t.Fatal("纯目录资料不应触发已有音频投影失效", epochBefore, epochAfter)
	}
	page, err := s.ArtistDirectory(ctx, id, 0, 1)
	check(t, err)
	if page.State != "known" || page.KnownGroups != 2 || len(page.Items) != 1 || page.FetchedAt != stamp || !page.HasMore {
		t.Fatal(page)
	}
	state, err := s.ArtistManagement(ctx, id)
	check(t, err)
	if state.DirectoryState != "known" {
		t.Fatal(state)
	}
	first := page.Items[0]
	last, err := s.ArtistDirectory(ctx, id, first.GroupID, 1)
	check(t, err)
	if last.HasMore || len(last.Items) != 1 {
		t.Fatal("最后一页不应提示还有数据", last)
	}
	check(t, s.UpdateReleaseGroup(ctx, ReleaseGroup{ID: first.GroupID, Title: "人工标题"}))
	g1.Title = "来源变化"
	newSnapshot := snapshot
	newSnapshot.Value.Groups = []musicbrainz.CatalogReleaseGroup{g1}
	newSnapshot.FetchedAt = time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
	update, err := s.PreviewArtistDirectory(ctx, id, newSnapshot)
	check(t, err)
	if len(update.Changes) != 2 || update.Changes[0].State != "keep_local_title" || update.Changes[1].State != "suspected_missing" {
		t.Fatal(update)
	}
	// 陈旧预览不得默默纳入最新人工修改。
	check(t, s.UpdateReleaseGroup(ctx, ReleaseGroup{ID: first.GroupID, Title: "更新人工标题"}))
	if err = s.ConfirmArtistDirectory(ctx, id, newSnapshot, update.EvidenceKey); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("人工资料变化后未重新预览", err)
	}
	updated, err := s.PreviewArtistDirectory(ctx, id, newSnapshot)
	check(t, err)
	check(t, s.ConfirmArtistDirectory(ctx, id, newSnapshot, updated.EvidenceKey))
	// 重放第一次确认不得覆盖更新后的成功目录。
	check(t, s.ConfirmArtistDirectory(ctx, id, snapshot, preview.EvidenceKey))
	out, err := s.ArtistDirectory(ctx, id, 0, 50)
	check(t, err)
	if len(out.Items) != 2 || out.Items[0].Title != "更新人工标题" || out.Items[0].SuspectedMissing || !out.Items[1].SuspectedMissing || out.FetchedAt != newSnapshot.FetchedAt {
		t.Fatal(out)
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredAlbums != 2 || summary.RegisteredReleases != 0 || summary.RegisteredArchives != 0 || summary.HeldAssociatedReleases != 0 {
		t.Fatal("仅目录不得生成发行版/收藏事实", summary)
	}
}
