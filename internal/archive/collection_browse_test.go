package archive

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestCollectionAlbumRegistrationQuery(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	empty, err := s.CollectionSummary(ctx)
	check(t, err)
	if empty.RegisteredArtists != 0 || empty.RegisteredAlbums != 0 || empty.RegisteredReleases != 0 || empty.RegisteredArchives != 0 {
		t.Fatal("空库登记统计错误", empty)
	}
	emptyAlbums, err := s.CollectionAlbums(ctx, "", "", 0, 10)
	check(t, err)
	if emptyAlbums == nil || len(emptyAlbums) != 0 {
		t.Fatal("空库专辑结果错误", emptyAlbums)
	}
	a, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	if a.ID == b.ID {
		t.Fatal("同名艺术家被合并")
	}
	group, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Café"})
	check(t, err)
	other, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Café"})
	check(t, err)
	for _, title := range []string{"Café", "Different edition"} {
		_, err = s.CreateRelease(ctx, Release{Title: title, GroupID: &group.ID})
		check(t, err)
	}
	r1, err := s.CreateRelease(ctx, Release{Title: "Café"})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "Café"})
	check(t, err)
	for range 2 {
		_, err = s.CreateGroup(ctx, "Same archive")
		check(t, err)
	}
	want := []CollectionAlbum{{Kind: "group", ID: group.ID, Title: "Café", RegisteredReleases: 2}, {Kind: "group", ID: other.ID, Title: "Café"}, {Kind: "release", ID: r1.ID, Title: "Café", RegisteredReleases: 1}, {Kind: "release", ID: r2.ID, Title: "Café", RegisteredReleases: 1}}
	var all []CollectionAlbum
	kind := ""
	var after int64
	for {
		page, err := s.CollectionAlbums(ctx, "ＣＡＦＥ\u0301", kind, after, 1)
		check(t, err)
		if len(page) == 0 {
			break
		}
		all = append(all, page...)
		kind, after = page[0].Kind, page[0].ID
		if len(all) > len(want) {
			t.Fatal("分页重复", all)
		}
	}
	if !reflect.DeepEqual(all, want) {
		t.Fatal("身份、分页或 Unicode 查询错误", all)
	}
	found, err := s.CollectionAlbums(ctx, "Different edition", "", 0, 10)
	check(t, err)
	if len(found) != 1 || found[0] != want[0] {
		t.Fatal("明确组成员查询错误", found)
	}
	for _, bad := range []struct {
		kind  string
		after int64
	}{{"", 1}, {"group", 0}, {"unknown", 1}} {
		if _, err := s.CollectionAlbums(ctx, "", bad.kind, bad.after, 10); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("无效游标未拒绝", bad, err)
		}
	}
	summary, err := s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredArtists != 2 || summary.RegisteredAlbums != 4 || summary.RegisteredReleases != 4 || summary.RegisteredArchives != 2 || summary.HeldAssociatedReleases != 0 {
		t.Fatal("登记与持有、组身份统计错误", summary)
	}
	for _, expected := range want {
		detail, err := s.CollectionAlbumDetail(ctx, expected.Kind, expected.ID)
		check(t, err)
		if detail != expected {
			t.Fatal("详情与列表投影不一致", detail, expected)
		}
	}
	for _, kind := range []string{"group", "release"} {
		if _, err = s.CollectionAlbumDetail(ctx, kind, 99999); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("不存在身份未返回未找到", kind, err)
		}
	}
	if _, err = s.CollectionAlbumDetail(ctx, "unknown", r1.ID); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("无效专辑身份未拒绝", err)
	}
	check(t, s.ChangeReleaseGroup(ctx, r2.ID, nil, &group.ID))
	if _, err = s.CollectionAlbumDetail(ctx, "release", r2.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("已归组发行仍被作为独立专辑", err)
	}
	detail, err := s.CollectionAlbumDetail(ctx, "group", group.ID)
	check(t, err)
	if detail.RegisteredReleases != 3 {
		t.Fatal("归组后的详情未更新", detail)
	}
	summary, err = s.CollectionSummary(ctx)
	check(t, err)
	if summary.RegisteredAlbums != 3 || summary.RegisteredReleases != 4 || summary.HeldAssociatedReleases != 0 {
		t.Fatal("明确归组未更新独立专辑统计", summary)
	}
	t.Log("V070_COLLECTION_ALBUM_QUERY_PASS identity=true unicode=true pagination=true explicit_group=true global_stats=true held_separate=true")
}

func TestCollectionArtistTrackQuery(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	a, err := s.CreateArtist(ctx, Artist{Name: "Café"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "Café"})
	check(t, err)
	r1, err := s.CreateRelease(ctx, Release{Title: "Same"})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "Same"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r1.ID, []ArtistCredit{{ArtistID: a.ID, CreditedName: "Alias"}}))
	check(t, s.SetReleaseCredits(ctx, r2.ID, []ArtistCredit{{ArtistID: b.ID, CreditedName: "Other"}}))
	got, err := s.CollectionArtists(ctx, "ＣＡＦＥ\u0301", "", 0, 1)
	check(t, err)
	if len(got) != 1 || got[0].ID != a.ID || got[0].RegisteredReleases != 1 {
		t.Fatal("首个明确艺术家身份错误", got)
	}
	next, err := s.CollectionArtists(ctx, "ＣＡＦＥ\u0301", "", a.ID, 1)
	check(t, err)
	if len(next) != 1 || next[0].ID != b.ID || next[0].RegisteredReleases != 1 {
		t.Fatal("同名身份或分页错误", next)
	}
	alias, err := s.CollectionArtists(ctx, "Alias", "", 0, 10)
	check(t, err)
	if len(alias) != 1 || alias[0].ID != a.ID {
		t.Fatal("实际署名查询错误", alias)
	}
	title := "曲目"
	raw := "A1"
	d1, err := s.CreateDisc(ctx, Disc{ReleaseID: r1.ID})
	check(t, err)
	d2, err := s.CreateDisc(ctx, Disc{ReleaseID: r2.ID})
	check(t, err)
	t1, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d1.ID, Title: &title, RawNumber: &raw})
	check(t, err)
	t2, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d2.ID, Title: &title})
	check(t, err)
	first, err := s.CollectionTracks(ctx, title, 0, 1)
	check(t, err)
	second, err := s.CollectionTracks(ctx, title, t1.ID, 1)
	check(t, err)
	if len(first) != 1 || first[0].ID != t1.ID || first[0].ReleaseID != r1.ID || first[0].RawNumber == nil || *first[0].RawNumber != raw || len(second) != 1 || second[0].ID != t2.ID || second[0].ReleaseID != r2.ID {
		t.Fatal("独立曲目身份或分页错误", first, second)
	}
	fromAlias, err := s.CollectionTracks(ctx, "Alias", 0, 10)
	check(t, err)
	if len(fromAlias) != 1 || fromAlias[0].ID != t1.ID {
		t.Fatal("实际发行署名查询错误", fromAlias)
	}
	check(t, s.SetReleaseCredits(ctx, r1.ID, []ArtistCredit{}))
	ended, err := s.CollectionTracks(ctx, "Alias", 0, 10)
	check(t, err)
	if len(ended) != 0 {
		t.Fatal("历史署名误作当前事实", ended)
	}
	if _, err = s.CollectionTracks(ctx, "\x00", 0, 10); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("无效查询未拒绝", err)
	}
	t.Log("V070_COLLECTION_ARTIST_TRACK_QUERY_PASS same_name_identity=true unicode=true pagination=true active_credit=true raw_position=true")
}

func TestCollectionArtistSort(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	z, err := s.CreateArtist(ctx, Artist{Name: "Zulu"})
	check(t, err)
	a, err := s.CreateArtist(ctx, Artist{Name: "Alpha"})
	check(t, err)
	another, err := s.CreateArtist(ctx, Artist{Name: "Alpha"})
	check(t, err)
	r, err := s.CreateRelease(ctx, Release{Title: "Registered"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: z.ID, CreditedName: z.Name}}))
	for _, v := range []struct {
		sort string
		want []int64
	}{{"name", []int64{a.ID, another.ID, z.ID}}, {"count", []int64{z.ID, a.ID, another.ID}}} {
		var got []int64
		var after int64
		for range 3 {
			p, err := s.CollectionArtists(ctx, "", v.sort, after, 1)
			check(t, err)
			if len(p) != 1 {
				t.Fatal("排序分页缺项", p)
			}
			after = p[0].ID
			got = append(got, after)
		}
		p, err := s.CollectionArtists(ctx, "", v.sort, after, 1)
		check(t, err)
		if len(p) != 0 || !reflect.DeepEqual(got, v.want) {
			t.Fatal("排序跨页错误", v.sort, got)
		}
	}
	if _, err = s.CollectionArtists(ctx, "", "invalid", 0, 1); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("非法排序未拒绝", err)
	}
	t.Log("V070_ARTIST_SORT_PASS name=true count=true pagination=true same_name=true")
}

func TestCollectionArtistHoldingSummary(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	a, err := s.CreateArtist(ctx, Artist{Name: "Artist"})
	check(t, err)
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Two editions"})
	check(t, err)
	first, err := s.CreateRelease(ctx, Release{Title: "CD", GroupID: &g.ID})
	check(t, err)
	second, err := s.CreateRelease(ctx, Release{Title: "Digital", GroupID: &g.ID})
	check(t, err)
	third, err := s.CreateRelease(ctx, Release{Title: "Standalone"})
	check(t, err)
	for _, r := range []Release{first, second, third} {
		check(t, s.SetReleaseCredits(ctx, r.ID, []ArtistCredit{{ArtistID: a.ID, CreditedName: a.Name}}))
	}
	held, err := s.CreateGroup(ctx, "Held archive")
	check(t, err)
	zero := int64(0)
	_, err = s.SetArchiveCollection(ctx, held.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
	check(t, err)
	for _, r := range []Release{first, second} {
		_, err = s.ConfirmArchiveRelease(ctx, held.ID, r.ID, "partial")
		check(t, err)
	}
	unknown, err := s.CreateGroup(ctx, "Unknown archive")
	check(t, err)
	_, err = s.ConfirmArchiveRelease(ctx, unknown.ID, third.ID, "partial")
	check(t, err)
	summary, err := s.CollectionArtistSummary(ctx, a.ID)
	check(t, err)
	if summary.RegisteredAlbums != 2 || summary.HeldAlbums != 1 || summary.RegisteredReleases != 3 || summary.RelatedArchives != 2 {
		t.Fatal("按明确发行组、资源与持有去重错误", summary)
	}
	yes, err := s.QueryReleases(ctx, ReleaseQuery{ArtistID: a.ID, Holding: "held"}, 0, 10)
	check(t, err)
	no, err := s.QueryReleases(ctx, ReleaseQuery{ArtistID: a.ID, Holding: "not_held"}, 0, 10)
	check(t, err)
	if len(yes) != 2 || len(no) != 1 || no[0].ID != third.ID {
		t.Fatal("持有筛选错误", yes, no)
	}
	t.Log("V070_ARTIST_HOLDING_PASS held_album_distinct=true archive_distinct=true unknown_not_held=true")
}

func TestCollectionAlbumSummary(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Album"})
	check(t, err)
	r1, err := s.CreateRelease(ctx, Release{Title: "CD", GroupID: &g.ID})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "Digital", GroupID: &g.ID})
	check(t, err)
	r3, err := s.CreateRelease(ctx, Release{Title: "Independent"})
	check(t, err)
	a, err := s.CreateArtist(ctx, Artist{Name: "Artist"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r2.ID, []ArtistCredit{{ArtistID: a.ID, CreditedName: "Actual credit"}}))
	check(t, s.SetReleaseCredits(ctx, r3.ID, []ArtistCredit{{ArtistID: a.ID, CreditedName: "Actual credit"}}))
	c1, err := s.UploadCover(ctx, "release", r1.ID, coverFixture(t, "png"))
	check(t, err)
	c2, err := s.UploadCover(ctx, "release", r2.ID, coverFixture(t, "jpeg"))
	check(t, err)
	c3, err := s.UploadCover(ctx, "release", r3.ID, coverFixture(t, "png"))
	check(t, err)
	held, err := s.CreateGroup(ctx, "Held")
	check(t, err)
	zero := int64(0)
	_, err = s.SetArchiveCollection(ctx, held.ID, CollectionUpdate{SourceKind: "rip", CollectionState: "held", ExpectedRevision: &zero})
	check(t, err)
	for _, r := range []Release{r1, r2} {
		_, err = s.ConfirmArchiveRelease(ctx, held.ID, r.ID, "partial")
		check(t, err)
	}
	unknown, err := s.CreateGroup(ctx, "Unknown")
	check(t, err)
	_, err = s.ConfirmArchiveRelease(ctx, unknown.ID, r2.ID, "partial")
	check(t, err)
	_, err = s.ConfirmArchiveRelease(ctx, unknown.ID, r3.ID, "partial")
	check(t, err)
	p, err := s.CollectionAlbums(ctx, "Actual credit", "", 0, 10)
	check(t, err)
	if len(p) != 2 || p[0].Kind != "group" || p[0].RegisteredReleases != 2 || p[0].HeldReleases != 2 || p[0].RelatedArchives != 2 ||
		p[0].CoverReleaseID == nil || *p[0].CoverReleaseID != r1.ID || p[0].CoverImageID == nil || *p[0].CoverImageID != c1.Current.Image.ID {
		t.Fatal("明确组摘要错误", p)
	}
	if p[1].Kind != "release" || p[1].ID != r3.ID || p[1].HeldReleases != 0 || p[1].RelatedArchives != 1 || p[1].CoverImageID == nil || *p[1].CoverImageID != c3.Current.Image.ID {
		t.Fatal("独立发行摘要错误", p[1])
	}
	_, err = s.SetCover(ctx, "release", r1.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	p, err = s.CollectionAlbums(ctx, "Album", "", 0, 10)
	check(t, err)
	if len(p) != 1 || p[0].CoverReleaseID == nil || *p[0].CoverReleaseID != r2.ID || p[0].CoverImageID == nil || *p[0].CoverImageID != c2.Current.Image.ID {
		t.Fatal("清除后仍使用历史封面", p)
	}
	_, err = s.SetCover(ctx, "release", r2.ID, CoverRequest{Mode: "cleared"})
	check(t, err)
	p, err = s.CollectionAlbums(ctx, "Album", "", 0, 10)
	check(t, err)
	if len(p) != 1 || p[0].CoverReleaseID != nil || p[0].CoverImageID != nil {
		t.Fatal("无生效封面被错误继承", p)
	}
	// 持有筛选在分页之前执行，不能把未知、历史关联或空组当作持有。
	yes, err := s.CollectionAlbumsFiltered(ctx, "Actual credit", "held", "", 0, 1)
	check(t, err)
	if len(yes) != 1 || yes[0].Kind != "group" || yes[0].ID != g.ID || yes[0].HeldReleases != 2 {
		t.Fatal("持有组筛选错误", yes)
	}
	no, err := s.CollectionAlbumsFiltered(ctx, "Actual credit", "not_held", "", 0, 1)
	check(t, err)
	if len(no) != 1 || no[0].Kind != "release" || no[0].ID != r3.ID {
		t.Fatal("尚无持有声明筛选错误", no)
	}
	if _, err := s.CollectionAlbumsFiltered(ctx, "", "invalid", "", 0, 10); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("无效持有筛选未拒绝", err)
	}
	t.Log("V070_COLLECTION_ALBUM_SUMMARY_PASS explicit_group=true distinct_archives=true held_versions=true current_cover_only=true representative_labeled=true artist_query=true")
}

func TestCollectionReleaseSummary(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	a, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "Same"})
	check(t, err)
	first, err := s.CreateRelease(ctx, Release{Title: "Café"})
	check(t, err)
	second, err := s.CreateRelease(ctx, Release{Title: "Café"})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, first.ID, []ArtistCredit{{ArtistID: a.ID, CreditedName: "Old"}}))
	check(t, s.SetReleaseCredits(ctx, first.ID, []ArtistCredit{{ArtistID: b.ID, CreditedName: "B", JoinPhrase: " & "}, {ArtistID: a.ID, CreditedName: "A"}}))
	page, err := s.CollectionReleases(ctx, ReleaseQuery{Title: "ＣＡＦＥ\u0301"}, 0, 1)
	check(t, err)
	if len(page) != 1 || page[0].ID != first.ID || page[0].CreditText != "B & A" || page[0].HeldArchives != 0 || page[0].RelatedArchives != 0 || page[0].HasActiveAudio || page[0].CoverImageID != nil {
		t.Fatal("发行摘要署名顺序、历史排除或未知事实错误", page)
	}
	page, err = s.CollectionReleases(ctx, ReleaseQuery{}, first.ID, 1)
	check(t, err)
	if len(page) != 1 || page[0].ID != second.ID || page[0].CreditText != "" {
		t.Fatal("独立发行身份或缺失署名错误", page)
	}
	page, err = s.CollectionReleases(ctx, ReleaseQuery{ArtistID: a.ID}, 0, 10)
	check(t, err)
	if len(page) != 1 || page[0].ID != first.ID {
		t.Fatal("明确署名身份筛选错误", page)
	}
}

// 同名艺术家身份不可折叠；未知与清除不能冒充已知值。曲目默认不继承发行署名。
func TestCollectionMusicSummary(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	a, err := s.CreateArtist(ctx, Artist{Name: "Same artist"})
	check(t, err)
	b, err := s.CreateArtist(ctx, Artist{Name: "Same artist"})
	check(t, err)
	g, err := s.CreateReleaseGroup(ctx, ReleaseGroup{Title: "Album facts"})
	check(t, err)
	first, last := "2021", "2023-05-01"
	r1, err := s.CreateRelease(ctx, Release{Title: "A", GroupID: &g.ID, Date: &first})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "B", GroupID: &g.ID, Date: &last})
	check(t, err)
	_, err = s.CreateRelease(ctx, Release{Title: "Unknown", GroupID: &g.ID})
	check(t, err)
	check(t, s.SetReleaseCredits(ctx, r1.ID, []ArtistCredit{{ArtistID: a.ID, CreditedName: "Same"}}))
	check(t, s.SetReleaseCredits(ctx, r2.ID, []ArtistCredit{{ArtistID: b.ID, CreditedName: "Same"}}))
	summary := func() CollectionAlbum {
		p, err := s.CollectionAlbums(ctx, "Album facts", "", 0, 1)
		check(t, err)
		if len(p) != 1 || p[0].ID != g.ID {
			t.Fatal(p)
		}
		return p[0]
	}
	v := summary()
	if v.CreditVariants != 2 || v.CreditText != "" || v.CreditedReleases != 2 || v.FirstYear != "2021" || v.LastYear != "2023" || v.DatedReleases != 2 {
		t.Fatal(v)
	}
	check(t, s.SetMetadataMode(ctx, "release", r2.ID, MetadataModeRequest{Field: "credits", Mode: "cleared"}))
	check(t, s.SetMetadataMode(ctx, "release", r2.ID, MetadataModeRequest{Field: "release_date", Mode: "cleared"}))
	v = summary()
	if v.CreditVariants != 1 || v.CreditText != "Same" || v.CreditedReleases != 1 || v.FirstYear != "2021" || v.LastYear != "2021" || v.DatedReleases != 1 {
		t.Fatal(v)
	}
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r1.ID})
	check(t, err)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID})
	check(t, err)
	read := func() CollectionTrack {
		p, err := s.CollectionTracks(ctx, "", tr.ID-1, 1)
		check(t, err)
		if len(p) != 1 || p[0].ID != tr.ID {
			t.Fatal(p)
		}
		return p[0]
	}
	row := read()
	if row.TrackCreditMode != "default" || row.TrackCreditText != "" || row.ReleaseCreditText != "Same" {
		t.Fatal(row)
	}
	check(t, s.SetTrackCredits(ctx, tr.ID, []ArtistCredit{{ArtistID: b.ID, CreditedName: "Guest"}}))
	row = read()
	if row.TrackCreditText != "Guest" || row.ReleaseCreditText != "Same" {
		t.Fatal(row)
	}
	check(t, s.SetMetadataMode(ctx, "track", tr.ID, MetadataModeRequest{Field: "credits", Mode: "inherit"}))
	if row = read(); row.TrackCreditMode != "inherit" || row.ReleaseCreditText != "Same" {
		t.Fatal(row)
	}
	check(t, s.SetMetadataMode(ctx, "track", tr.ID, MetadataModeRequest{Field: "credits", Mode: "cleared"}))
	if row = read(); row.TrackCreditMode != "cleared" {
		t.Fatal(row)
	}
}
