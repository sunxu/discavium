package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const releaseID = "11111111-1111-4111-8111-111111111111"
const recordingID = "22222222-2222-4222-8222-222222222222"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testClient(t *testing.T, fn roundTripFunc) *Client {
	t.Helper()
	c, err := NewClient(true, "0.2.0", "https://example.org/contact")
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = fn
	// 协议测试不访问网络、不真实等待；限流在独立测试中实测。
	c.wait = func(context.Context) error { return nil }
	c.pause = func(context.Context, time.Duration) error { return nil }
	return c
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func requireKind(t *testing.T, err error, kind ErrorKind) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Kind != kind {
		t.Fatalf("错误分类：%v，预期 %s", err, kind)
	}
}

func TestSearchCoreFields(t *testing.T) {
	calls := 0
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "musicbrainz.org" || r.URL.Path != "/ws/2/release" ||
			r.Header.Get("User-Agent") != "Discavium/0.2.0 (https://example.org/contact)" ||
			q.Get("fmt") != "json" || q.Get("limit") != "20" || q.Get("offset") != "0" ||
			q.Get("query") != `release:"中文 \" OR \*\:\*" AND artist:"A\+B"` {
			t.Fatal(r.URL, r.Header)
		}
		return response(200, `{"count":1,"offset":0,"releases":[{"id":"`+releaseID+`","title":"中文","score":100,"date":"2020","tags":[{"name":"private-extra"}],"rating":{"value":5}}]}`), nil
	})
	out, err := c.Search(context.Background(), SearchQuery{Title: `中文 " OR *:*`, Artist: "A+B"})
	if err != nil || len(out.Releases) != 1 || out.Releases[0].Score == nil || *out.Releases[0].Score != 100 || calls != 1 {
		t.Fatal(out, err, calls)
	}
	raw, err := json.Marshal(out.Releases[0].Release)
	if err != nil || strings.Contains(string(raw), "private-extra") || strings.Contains(string(raw), "score") || strings.Contains(string(raw), "rating") {
		t.Fatal(string(raw), err)
	}
	for _, q := range []SearchQuery{{}, {Title: "x", Offset: 1001}, {Title: "a\nb"}, {Title: strings.Repeat("x", 257)}} {
		_, err := c.Search(context.Background(), q)
		requireKind(t, err, Invalid)
	}
	if calls != 1 {
		t.Fatal("无效查询仍请求", calls)
	}
}

const detail = `{
  "id":"` + releaseID + `","title":"Fixture","date":"2020-02","country":"JP",
  "artist-credit":[{"name":"A","joinphrase":" & ","artist":{"id":"33333333-3333-4333-8333-333333333333","name":"Artist A"}},{"name":"B","joinphrase":"","artist":{"id":"44444444-4444-4444-8444-444444444444","name":"Artist B"}}],
  "release-group":{"id":"55555555-5555-4555-8555-555555555555","title":"Group","primary-type":"Album"},
  "label-info":[{"catalog-number":"A-01","label":{"id":"66666666-6666-4666-8666-666666666666","name":"Label"}},{"catalog-number":"B-02","label":null}],
  "media":[{"position":1,"format":"CD","track-count":1,"tracks":[{"id":"77777777-7777-4777-8777-777777777777","position":1,"number":"A1","title":"Track","length":1000,"recording":{"id":"` + recordingID + `","title":"Recording","length":999}}]},
  {"position":2,"format":"CD","track-count":1,"tracks":[{"id":"88888888-8888-4888-8888-888888888888","position":1,"number":"01","title":"Track","recording":{"id":"` + recordingID + `","title":"Recording"}}]}],
  "annotation":"excluded","genres":[{"name":"excluded"}],"cover-art-archive":{"front":true}
}`

func TestLookupCoreFields(t *testing.T) {
	calls := 0
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if r.URL.Host != "musicbrainz.org" || r.URL.Path != "/ws/2/release/"+releaseID || q.Get("fmt") != "json" ||
			q.Get("inc") != "artist-credits+labels+recordings+release-groups+media" {
			t.Fatal(r.URL)
		}
		return response(200, detail), nil
	})
	r, err := c.Lookup(context.Background(), releaseID)
	if err != nil || len(r.Media) != 2 || len(r.LabelInfo) != 2 || r.ReleaseGroup == nil || r.ReleaseGroup.ID == r.ID ||
		r.Date == nil || *r.Date != "2020-02" || len(r.ArtistCredit) != 2 || *r.ArtistCredit[0].JoinPhrase != " & " {
		t.Fatal(r, err)
	}
	a, b := r.Media[0].Tracks[0], r.Media[1].Tracks[0]
	if a.ID == b.ID || a.Recording.ID != b.Recording.ID || *a.Number != "A1" || *a.Length != 1000 || *a.Recording.Length != 999 || b.Length != nil ||
		r.StructureState() != "returned_positions_complete" {
		t.Fatal(a, b, r.StructureState())
	}
	r.Media[0].Tracks = nil
	if r.StructureState() != "partial_or_unknown" {
		t.Fatal("缺失结构被视为完整")
	}
	raw, err := json.Marshal(r)
	if err != nil || strings.Contains(string(raw), "excluded") || strings.Contains(string(raw), "cover-art-archive") {
		t.Fatal(string(raw), err)
	}
	_, err = c.Lookup(context.Background(), "../private")
	requireKind(t, err, Invalid)
	if calls != 1 {
		t.Fatal("无效 MBID 仍请求")
	}
}

func TestFailureClassification(t *testing.T) {
	for _, tc := range []struct {
		name  string
		code  int
		body  string
		after string
		kind  ErrorKind
		calls int
	}{
		{"permission", 403, "private text", "", Permission, 1},
		{"not_found", 404, "", "", Review, 1},
		{"redirect", 301, "", "", Review, 1},
		{"limited", 429, "", "3", RateLimited, 3},
		{"long_wait", 429, "", "120", RateLimited, 1},
		{"unavailable", 503, "", "", Unavailable, 3},
		{"invalid_json", 200, "{", "", Malformed, 1},
		{"not_empty", 200, `{}`, "", Malformed, 1},
		{"oversize", 200, strings.Repeat("x", maxBody+1), "", Malformed, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := testClient(t, func(r *http.Request) (*http.Response, error) {
				calls++
				res := response(tc.code, tc.body)
				res.Header.Set("Retry-After", tc.after)
				res.Header.Set("Location", "https://example.org/private")
				return res, nil
			})
			_, err := c.Search(context.Background(), SearchQuery{Title: "Fixture"})
			requireKind(t, err, tc.kind)
			if calls != tc.calls || strings.Contains(err.Error(), "private") {
				t.Fatal(calls, err)
			}
		})
	}
}

func TestRetryEmptyAndCancellation(t *testing.T) {
	calls := 0
	var waits []time.Duration
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return nil, os.ErrDeadlineExceeded
		case 2:
			res := response(503, "")
			res.Header.Set("Retry-After", "5")
			return res, nil
		default:
			return response(200, `{"count":0,"offset":0,"releases":[]}`), nil
		}
	})
	c.pause = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	r, err := c.Search(context.Background(), SearchQuery{Title: "Fixture"})
	if err != nil || r.Count == nil || *r.Count != 0 || len(r.Releases) != 0 || calls != 3 || len(waits) != 2 || waits[0] != time.Second || waits[1] != 5*time.Second {
		t.Fatal(r, err, calls, waits)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.wait = (&limiter{}).wait
	_, err = c.Search(ctx, SearchQuery{Title: "Fixture"})
	requireKind(t, err, Canceled)
	if calls != 3 {
		t.Fatal("取消后仍发送请求")
	}
	_, err = NewClient(false, "0.2.0", "https://example.org")
	requireKind(t, err, Disabled)
	_, err = NewClient(true, "0.2.0", "http://example.org")
	requireKind(t, err, Invalid)
	t.Log("N03_OFFLINE_CLIENT_PASS empty_distinct=true retries_bounded=true retry_after=true canceled=true opt_in=true no_network=true")
}

func TestSharedLimiter(t *testing.T) {
	l := &limiter{}
	ctx := context.Background()
	if err := l.wait(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := l.wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("取消等待", err)
	}
	if err := l.wait(ctx); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 950*time.Millisecond {
		t.Fatal("请求间隔过短")
	}
}

func TestGroupVersionBrowseIdentity(t *testing.T) {
	const group = "55555555-5555-4555-8555-555555555555"
	calls := 0
	c := testClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if q.Get("release-group") != group || q.Get("query") != "" || q.Get("limit") != "20" || q.Get("offset") != "20" || q.Get("inc") != "artist-credits+labels+media+release-groups" {
			t.Fatal(r.URL)
		}
		body := `{"release-count":21,"release-offset":20,"releases":[{"id":"` + releaseID + `","title":"版本","release-group":{"id":"` + group + `","title":"发行组"}}]}`
		if calls == 2 {
			body = strings.ReplaceAll(body, group, recordingID)
		}
		return response(200, body), nil
	})
	r, err := c.Search(t.Context(), SearchQuery{GroupMBID: group, Offset: 20})
	if err != nil || r.Count == nil || *r.Count != 21 || len(r.Releases) != 1 {
		t.Fatal(r, err)
	}
	_, err = c.Search(t.Context(), SearchQuery{GroupMBID: group, Offset: 20})
	requireKind(t, err, Malformed)
	_, err = c.Search(t.Context(), SearchQuery{GroupMBID: group, Title: "不允许混合检索"})
	requireKind(t, err, Invalid)
	_, err = c.Search(t.Context(), SearchQuery{GroupMBID: "invalid"})
	requireKind(t, err, Invalid)
	if calls != 2 {
		t.Fatal(calls)
	}
}
