package musicbrainz

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestArtistDirectoryCompletePaging(t *testing.T) {
	calls := 0
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/ws/2/release-group" || r.URL.Query().Get("artist") != releaseID || r.URL.Query().Get("inc") != "artist-credits" || r.URL.Query().Get("limit") != "100" {
			t.Fatal(r.URL)
		}
		group := fmt.Sprintf(`{"id":"%s","title":"目录","primary-type":"Album","secondary-types":[],"first-release-date":"2020","artist-credit":[{"artist":{"id":"%s","name":"A"}}]}`, recordingID, releaseID)
		switch r.URL.Query().Get("offset") {
		case "0":
			return response(200, `{"release-group-count":2,"release-group-offset":0,"release-groups":[`+group+`]}`), nil
		case "1":
			return response(200, `{"release-group-count":2,"release-group-offset":1,"release-groups":[`+strings.Replace(group, recordingID, "33333333-3333-4333-8333-333333333333", 1)+`]}`), nil
		default:
			t.Fatal(r.URL)
			return nil, nil
		}
	})
	s := NewService()
	s.enable(c)
	out, err := s.FetchArtistDirectory(t.Context(), releaseID)
	if err != nil || len(out.Snapshot.Value.Groups) != 2 || calls != 2 {
		t.Fatal(out, err, calls)
	}
	if err = s.WithCachedArtistDirectory(t.Context(), out.Token, func(v SourceResult[ArtistDirectory]) error {
		if v.Value.ArtistID != releaseID || len(v.Value.Groups) != 2 {
			t.Fatal(v)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	second, err := s.FetchArtistDirectory(t.Context(), releaseID)
	if err != nil || second.Token == out.Token || calls != 4 {
		t.Fatal(second, err, calls)
	}
}
func TestArtistDirectoryPartialFailureNoSnapshot(t *testing.T) {
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("offset") == "0" {
			return response(200, `{"release-group-count":2,"release-group-offset":0,"release-groups":[{"id":"`+recordingID+`","title":"A","artist-credit":[{"artist":{"id":"`+releaseID+`","name":"A"}}]}]}`), nil
		}
		return response(503, "failed"), nil
	})
	s := NewService()
	s.enable(c)
	out, err := s.FetchArtistDirectory(t.Context(), releaseID)
	requireKind(t, err, Unavailable)
	if out.Token != "" || out.Snapshot.Value.Groups != nil || s.Status().CacheEntries != 0 {
		t.Fatal(out, s.Status())
	}
}
