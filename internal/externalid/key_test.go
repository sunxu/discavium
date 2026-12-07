package externalid

import "testing"

func TestKeyValidity(t *testing.T) {
	uuid := "12345678-1234-1234-1234-123456789abc"
	for _, kind := range []ObjectType{Artist, ReleaseGroup, Release, Track, Recording} {
		if !(Key{MusicBrainz, kind, uuid}).Valid() {
			t.Fatal("合法 MusicBrainz 身份被拒绝", kind)
		}
	}
	for _, kind := range []ObjectType{Artist, Master, Release} {
		if !(Key{Discogs, kind, "123"}).Valid() || !(Key{Discogs, kind, "9223372036854775807"}).Valid() {
			t.Fatal("合法 Discogs 身份被拒绝", kind)
		}
	}
	for _, k := range []Key{
		{}, {"unknown", Release, uuid}, {MusicBrainz, Master, uuid},
		{MusicBrainz, Release, "123"}, {MusicBrainz, Release, "00000000-0000-0000-0000-000000000000"},
		{MusicBrainz, Artist, "12345678-1234-1234-1234-123456789ABC"},
		{Discogs, ReleaseGroup, "123"}, {Discogs, Track, "123"}, {Discogs, Recording, "123"},
		{Discogs, Release, uuid}, {Discogs, Release, "0"}, {Discogs, Release, "0123"},
		{Discogs, Release, "+123"}, {Discogs, Release, "-123"}, {Discogs, Release, " 123"},
		{Discogs, Release, "9223372036854775808"}, {Discogs, Release, "1-01"},
		{Discogs, Release, "１２３"}, {Discogs, Release, "123\u00a0"},
		{MusicBrainz, Release, "12345678-1234-1234-1234-123456789abé"},
	} {
		if k.Valid() {
			t.Fatal("无效身份被接受", k)
		}
	}
	t.Log("V050_EXTERNAL_KEY_PASS typed=true canonical=true uuid_and_decimal=true unsupported_track_identity_rejected=true")
}

func TestKeyDistinctIdentity(t *testing.T) {
	keys := []Key{
		{Discogs, Release, "42"}, {Discogs, Master, "42"}, {Discogs, Artist, "42"},
		{MusicBrainz, Artist, "12345678-1234-1234-1234-123456789abc"},
		{MusicBrainz, Release, "12345678-1234-1234-1234-123456789abc"},
	}
	seen := map[Key]bool{}
	for _, k := range keys {
		if !k.Valid() || seen[k] {
			t.Fatal("不同类型身份被折叠", k)
		}
		seen[k] = true
	}
	t.Log("V050_EXTERNAL_KEY_DISTINCT_PASS release_master_artist=true object_type=true")
}
