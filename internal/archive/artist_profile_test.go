package archive

import (
	"errors"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestArtistProfileFrozenAdoption(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	snapshot := musicbrainz.SourceResult[musicbrainz.CatalogArtist]{Value: musicbrainz.CatalogArtist{ID: "55555555-5555-4555-8555-555555555555", Name: "初始名", Country: "JP", Aliases: []musicbrainz.ArtistAlias{{Name: "初始别名"}}}, FetchedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	ap, err := s.PreviewCatalogArtist(ctx, snapshot)
	check(t, err)
	a, err := s.ConfirmCatalogArtist(ctx, snapshot, ConfirmCatalogArtistRequest{MBID: snapshot.Value.ID, EvidenceKey: ap.EvidenceKey, ProfileID: 1})
	check(t, err)
	id := a.Artist.ID
	p, err := s.ArtistProfile(ctx, id)
	check(t, err)
	if p.Fields["name"].Origin != "initial" || p.Fields["country"].Origin != "unknown" || p.InitialSource["country"] != "JP" {
		t.Fatal(p)
	}
	snapshot.Value.Name = "外部新名"
	snapshot.Value.Country = "CN"
	snapshot.Value.Type = "Group"
	source, err := s.ArtistProfileSource(ctx, id, snapshot)
	check(t, err)
	change := ArtistProfileChange{ArtistID: id, Adopt: []string{"type"}, SourceKey: source.EvidenceKey, SourceMBID: source.MBID}
	frozen, err := s.PreviewArtistProfile(ctx, change, &snapshot)
	check(t, err)
	if frozen.After["type"].Value != "Group" || frozen.After["country"].Value != "" || frozen.After["name"].Value != "初始名" {
		t.Fatal(frozen)
	}
	p, err = s.ArtistProfile(ctx, id)
	check(t, err)
	if p.Revision != 0 || p.Fields["type"].Value != "" {
		t.Fatal("预览写入", p)
	}
	manual := ArtistProfileChange{ArtistID: id, Manual: map[string]string{"country": "手动地区", "aliases": "我的别名\n另一个别名"}}
	mp, err := s.PreviewArtistProfile(ctx, manual, nil)
	check(t, err)
	_, err = s.ConfirmArtistProfile(ctx, manual, mp.EvidenceKey, "11111111-1111-4111-8111-111111111111", nil)
	check(t, err)
	if _, err = s.ConfirmArtistProfile(ctx, change, frozen.EvidenceKey, "22222222-2222-4222-8222-222222222222", &snapshot); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧预览未拒绝", err)
	}
	change.Adopt = []string{"type", "name"}
	frozen, err = s.PreviewArtistProfile(ctx, change, &snapshot)
	check(t, err)
	snapshot.Cached = true
	key := "33333333-3333-4333-8333-333333333333"
	receipt, err := s.ConfirmArtistProfile(ctx, change, frozen.EvidenceKey, key, &snapshot)
	check(t, err)
	p, err = s.ArtistProfile(ctx, id)
	check(t, err)
	if receipt.EvidenceKey != frozen.EvidenceKey || p.Fields["name"].Value != "外部新名" || p.Fields["name"].Origin != "musicbrainz" || p.Fields["country"].Value != "手动地区" || p.Fields["country"].Origin != "manual" || p.Fields["type"].Value != "Group" || p.Fields["sort_name"].Origin != "unknown" {
		t.Fatal(p)
	}
	next := ArtistProfileChange{ArtistID: id, Manual: map[string]string{"name": "新手动名"}}
	np, err := s.PreviewArtistProfile(ctx, next, nil)
	check(t, err)
	_, err = s.ConfirmArtistProfile(ctx, next, np.EvidenceKey, "44444444-4444-4444-8444-444444444444", nil)
	check(t, err)
	replay, err := s.ConfirmArtistProfile(ctx, change, frozen.EvidenceKey, key, nil)
	check(t, err)
	p, err = s.ArtistProfile(ctx, id)
	check(t, err)
	if replay.After["name"].Value != "外部新名" || p.Fields["name"].Value != "新手动名" {
		t.Fatal("重放覆盖", p, replay)
	}
	change.Adopt = []string{"end"}
	if _, err = s.PreviewArtistProfile(ctx, change, &snapshot); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未提供字段可采用", err)
	}
	rows, err := s.CollectionArtists(ctx, "我的别名", "name", 0, 30)
	check(t, err)
	if len(rows) != 1 || rows[0].ID != id || rows[0].ProfileCountry != "手动地区" || rows[0].SourceCountry != "JP" {
		t.Fatal(rows)
	}
	var count int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM artist_profile_receipt WHERE artist_id=?", id).Scan(&count))
	if count != 3 {
		t.Fatal(count)
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredReleases != 0 || summary.RegisteredArchives != 0 {
		t.Fatal(summary)
	}
	t.Log("ARTIST_PROFILE_FROZEN_PASS manual=true selective_adoption=true source_retained=true stale=true idempotent=true no_holding_write=true")
}
