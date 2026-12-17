package archive

import (
	"errors"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestCatalogArtistIdentityIndependentReceipt(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	local, err := s.CreateArtist(ctx, Artist{Name: "同名"})
	check(t, err)
	profiles, err := s.CollectionScopeProfiles(ctx)
	check(t, err)
	next, err := s.CreateCollectionScopeProfile(ctx, "另一范围", []string{"ep"})
	check(t, err)
	snapshot := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{
		Value:     musicbrainz.CatalogArtist{ID: "55555555-5555-4555-8555-555555555555", Name: "同名", SortName: "A", Aliases: []musicbrainz.ArtistAlias{{Name: "別名"}}},
		FetchedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	preview, err := s.PreviewCatalogArtist(ctx, snapshot)
	check(t, err)
	if preview.ExistingArtistID != 0 {
		t.Fatal("同名不是明确外部身份", preview)
	}
	in := ConfirmCatalogArtistRequest{MBID: snapshot.Value.ID, EvidenceKey: preview.EvidenceKey, ProfileID: profiles.DefaultProfileID}
	tampered := in
	tampered.EvidenceKey = "altered"
	if _, err = s.ConfirmCatalogArtist(ctx, snapshot, tampered); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧或篡改预览未拒绝", err)
	}
	out, err := s.ConfirmCatalogArtist(ctx, snapshot, in)
	check(t, err)
	if out.Existing || out.Artist.ID == local.ID || out.Artist.MusicBrainzID != in.MBID || out.Artist.DirectoryState != "unknown" || out.Artist.DynamicEnabled {
		t.Fatal(out)
	}
	check(t, s.UpdateArtist(ctx, Artist{ID: out.Artist.ID, Name: "人工采用显示名"}))
	preview, err = s.PreviewCatalogArtist(ctx, snapshot)
	check(t, err)
	if preview.ExistingArtistID != out.Artist.ID {
		t.Fatal(preview)
	}
	in.ProfileID, in.DynamicEnabled = next.ID, true
	dup, err := s.ConfirmCatalogArtist(ctx, snapshot, in)
	check(t, err)
	if !dup.Existing || dup.Artist.ID != out.Artist.ID || dup.Artist.Name != "人工采用显示名" || dup.Artist.ProfileID != profiles.DefaultProfileID || dup.Artist.DynamicEnabled {
		t.Fatal("重复确认覆盖资料、范围或意愿", dup)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM catalog_identity_receipt c JOIN external_identity i ON i.catalog_receipt_id=c.id
 WHERE i.object_type='artist' AND i.request_key IS NULL AND c.artist_id=i.artist_id AND c.external_id=i.external_id AND c.license='CC0-1.0'`).Scan(&count))
	if count != 1 {
		t.Fatal("独立身份凭据缺失或重复", count)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE external_identity SET artist_id=? WHERE operation='catalog'`, local.ID)
	if err == nil {
		t.Fatal("凭据关联可直接覆写")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO external_identity(namespace,object_type,external_id,artist_id,catalog_receipt_id,operation)
 VALUES('musicbrainz','artist','66666666-6666-4666-8666-666666666666',?,1,'catalog')`, local.ID)
	if err == nil {
		t.Fatal("其他身份复用不相关凭据")
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredArtists != 2 || summary.RegisteredReleases != 0 || summary.RegisteredArchives != 0 || summary.HeldAssociatedReleases != 0 {
		t.Fatal(summary)
	}
	// 既有 MusicBrainz 导入选择器必须查询同一 typed identity，而不是独立的第二套身份表。
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	var importedID int64
	check(t, tx.QueryRowContext(ctx, `SELECT coalesce(artist_id,group_id,release_id,track_id,recording_id) FROM external_identity
 WHERE namespace='musicbrainz' AND object_type='artist' AND external_id=? AND ended_at IS NULL`, in.MBID).Scan(&importedID))
	if importedID != out.Artist.ID {
		t.Fatal(importedID, out.Artist.ID)
	}
}

func TestCatalogArtistBindExistingIdentityPreservesLocalFacts(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	p, err := s.CreateCollectionScopeProfile(ctx, "明确本地配置", []string{"ep"})
	check(t, err)
	local, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "本地显示名", ProfileID: p.ID})
	check(t, err)
	other, err := s.CreateLocalManagedArtist(ctx, LocalManagedArtistRequest{Name: "本地显示名", ProfileID: 1})
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "已登记专辑"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: local.ID, CreditedName: local.Name}}))
	before, err := s.CollectionSummary(ctx)
	check(t, err)
	src := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: "abababab-abab-4bab-8bab-abababababab", Name: "外部不同名", SortName: "source"}, FetchedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	preview, err := s.PreviewCatalogArtistBinding(ctx, src, local.ID)
	check(t, err)
	if preview.BindArtistID != local.ID || preview.ExistingArtistID != 0 {
		t.Fatal(preview)
	}
	in := ConfirmCatalogArtistRequest{MBID: src.Value.ID, EvidenceKey: preview.EvidenceKey, BindArtistID: local.ID}
	wrong := in
	wrong.BindArtistID = other.ID
	if _, err = s.ConfirmCatalogArtist(ctx, src, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("冻结本地身份被替换", err)
	}
	out, err := s.ConfirmCatalogArtist(ctx, src, in)
	check(t, err)
	if out.Existing || out.Artist.ID != local.ID || out.Artist.Name != local.Name || out.Artist.ProfileID != p.ID || out.Artist.MusicBrainzID != src.Value.ID || out.Artist.DynamicEnabled || out.Artist.DirectoryState != "unknown" {
		t.Fatal(out)
	}
	after, err := s.CollectionSummary(ctx)
	check(t, err)
	if before.RegisteredArtists != after.RegisteredArtists || before.RegisteredReleases != after.RegisteredReleases || before.HeldAssociatedReleases != after.HeldAssociatedReleases {
		t.Fatal(before, after)
	}
	credits, err := s.ReleaseCredits(ctx, r.ID)
	check(t, err)
	if len(credits) != 1 || credits[0].ArtistID != local.ID || credits[0].CreditedName != local.Name {
		t.Fatal(credits)
	}
	replay, err := s.ConfirmCatalogArtist(ctx, src, in)
	check(t, err)
	if !replay.Existing || replay.Artist.ID != local.ID {
		t.Fatal(replay)
	}
	conflict, err := s.PreviewCatalogArtistBinding(ctx, src, other.ID)
	check(t, err)
	if conflict.ExistingArtistID != local.ID {
		t.Fatal(conflict)
	}
	wrong.EvidenceKey = conflict.EvidenceKey
	if _, err = s.ConfirmCatalogArtist(ctx, src, wrong); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("重复外部身份覆盖", err)
	}
	src.Value.ID = "bcbcbcbc-bcbc-4cbc-8cbc-bcbcbcbcbcbc"
	if _, err = s.PreviewCatalogArtistBinding(ctx, src, local.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("已有绑定被替换", err)
	}
}
