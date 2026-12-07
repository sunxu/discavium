package discogs

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseCoreRelease(t *testing.T) {
	r, err := ParseRelease([]byte(`{
		"id":42,"master_id":42,"title":"Synthetic Album","released":"2021-00-00","year":2021,
		"artists":[{"id":10,"name":"Same","anv":"Alias","join":" & "},{"id":11,"name":"Same"}],
		"labels":[{"name":"A","catno":"0001"},{"name":"B","catno":"0002"}],
		"tracklist":[{"type_":"heading","title":"Side A"},
		{"type_":"track","position":"A1","title":"One","duration":"3:45","artists":[{"id":11,"name":"Same"}]},
		{"type_":"index","position":"B2","title":"Suite","sub_tracks":[
		{"type_":"track","position":"B2a","title":"Part","duration":""},
		{"type_":"track","position":"B2b","title":"Part","duration":"1:02:03"}]},
		{"type_":"track","position":"1-01","title":"Other","duration":"?","extraartists":[{"id":12,"name":"Guest","role":"Vocals"}]}],
		"images":[{"uri":"https://invalid.test/image"}],"community":{"have":12},"lowest_price":10
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != 42 || r.MasterID != 42 || r.Released != "2021-00-00" ||
		len(r.Artists) != 2 || r.Artists[0].ID == r.Artists[1].ID || r.Artists[0].ANV != "Alias" ||
		r.Artists[0].Join != " & " || len(r.Labels) != 2 || r.Labels[1].CatalogNo != "0002" ||
		len(r.Tracklist) != 4 || r.Tracklist[0].Type != "heading" ||
		r.Tracklist[1].Position != "A1" || r.Tracklist[2].Type != "index" ||
		len(r.Tracklist[2].SubTracks) != 2 || r.Tracklist[3].Position != "1-01" ||
		r.Tracklist[3].Extra[0].Role != "Vocals" {
		t.Fatal("核心来源结构丢失", r)
	}
	if n, ok := r.Tracklist[1].DurationSeconds(); !ok || n != 225 {
		t.Fatal(n, ok)
	}
	if _, ok := r.Tracklist[2].SubTracks[0].DurationSeconds(); ok {
		t.Fatal("未知时长被认定为零")
	}
	if n, ok := r.Tracklist[2].SubTracks[1].DurationSeconds(); !ok || n != 3723 {
		t.Fatal(n, ok)
	}
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"images", "community", "lowest_price", "invalid.test"} {
		if strings.Contains(string(out), forbidden) {
			t.Fatal("非核心资料进入结果", forbidden)
		}
	}
	t.Log("V050_DISCOGS_CORE_PARSE_PASS hierarchy=true raw_position=true distinct_artist=true multiple_labels=true unknown_duration=true excluded_data=true")
}

func TestRejectInvalidCoreRelease(t *testing.T) {
	for _, raw := range []string{
		"", "null", "{}",
		`{"id":0,"title":"A"}`, `{"id":1,"title":""}`,
		`{"id":1,"title":"A","master_id":-1}`,
		`{"id":1,"title":"A","artists":[{"id":0,"name":"X"}]}`,
		`{"id":1,"title":"A","tracklist":[{"type_":"other","title":"X"}]}`,
		`{"id":1,"title":"A","tracklist":[{"type_":"track","title":"\n"}]}`,
		`{"id":1,"title":"A"}{}`, strings.Repeat(" ", MaxResponseBytes+1),
	} {
		if _, err := ParseRelease([]byte(raw)); err == nil {
			t.Fatal("无效响应被接受", len(raw))
		}
	}
	r := Release{ID: 1, Title: "A"}
	for i := 0; i <= maxRows; i++ {
		r.Tracklist = append(r.Tracklist, Track{Type: "track"})
	}
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ParseRelease(out); err == nil {
		t.Fatal("超限曲目被接受")
	}
	r.Tracklist = nil
	nested := Track{Type: "track"}
	for i := 0; i < maxDepth; i++ {
		nested = Track{Type: "index", SubTracks: []Track{nested}}
	}
	r.Tracklist = []Track{nested}
	out, err = json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ParseRelease(out); err == nil {
		t.Fatal("超深层级被接受")
	}
	for _, raw := range []string{"", "?", "1:60", "1:2", "+1:00", "1:00.1", "1:60:00"} {
		if _, ok := (Track{Duration: raw}).DurationSeconds(); ok {
			t.Fatal("不明确时长被接受", raw)
		}
	}
	t.Log("V050_DISCOGS_CORE_REJECT_PASS bounds=true invalid=true duration_unknown=true")
}
