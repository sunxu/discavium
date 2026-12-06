package musicbrainz

import (
	"context"
	"testing"
	"time"
)

type fixtureSource struct {
	search func(context.Context, SearchQuery) (SearchResult, error)
	lookup func(context.Context, string) (Release, error)
}

func (f fixtureSource) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	return f.search(ctx, q)
}

func (f fixtureSource) Lookup(ctx context.Context, id string) (Release, error) {
	return f.lookup(ctx, id)
}

// W08 隔离分类对照：仅改变注释，实际测试和业务保持完全一致。
func TestSessionCache(t *testing.T) {
	ctx := context.Background()
	s := NewService()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	q := SearchQuery{Title: "Fixture"}
	_, err := s.Search(ctx, q)
	requireKind(t, err, Disabled)
	calls, lookups := 0, 0
	s.enable(fixtureSource{
		search: func(_ context.Context, q SearchQuery) (SearchResult, error) {
			calls++
			n, offset := 1, q.Offset
			if q.Title == "failure" {
				return SearchResult{}, &Error{Kind: Unavailable}
			}
			if q.Title == "empty" {
				n = 0
				return SearchResult{Count: &n, Offset: &offset, Releases: []SearchRelease{}}, nil
			}
			return SearchResult{Count: &n, Offset: &offset, Releases: []SearchRelease{{Release: Release{ID: releaseID, Title: "Fixture"}}}}, nil
		},
		lookup: func(_ context.Context, id string) (Release, error) {
			lookups++
			return Release{ID: id, Title: "Fixture"}, nil
		},
	})
	first, err := s.Search(ctx, q)
	if err != nil || first.Cached || calls != 1 {
		t.Fatal(first, err, calls)
	}
	first.Value.Releases[0].Title = "mutation"
	again, err := s.Search(ctx, q)
	if err != nil || !again.Cached || again.Value.Releases[0].Title != "Fixture" || again.FetchedAt != first.FetchedAt || calls != 1 {
		t.Fatal(again, err, calls)
	}
	detail, err := s.Lookup(ctx, releaseID)
	if err != nil || detail.Cached || lookups != 1 {
		t.Fatal(detail, err)
	}
	detail, err = s.Lookup(ctx, releaseID)
	if err != nil || !detail.Cached || lookups != 1 {
		t.Fatal(detail, err)
	}
	for i := 0; i < 2; i++ {
		_, err = s.Search(ctx, SearchQuery{Title: "failure"})
		requireKind(t, err, Unavailable)
	}
	if calls != 3 {
		t.Fatal("故障被缓存", calls)
	}
	for i := 0; i < 2; i++ {
		empty, err := s.Search(ctx, SearchQuery{Title: "empty"})
		if err != nil || len(empty.Value.Releases) != 0 || empty.Cached != (i == 1) {
			t.Fatal(empty, err)
		}
	}
	now = now.Add(emptyTTL)
	empty, err := s.Search(ctx, SearchQuery{Title: "empty"})
	if err != nil || empty.Cached || calls != 5 {
		t.Fatal(empty, err, calls)
	}
	for i := 0; i < cacheEntries+1; i++ {
		if _, err = s.Search(ctx, SearchQuery{Title: "bounded", Offset: i}); err != nil {
			t.Fatal(err)
		}
	}
	if v := s.Status(); v.CacheEntries > cacheEntries || v.CacheBytes > cacheBytes {
		t.Fatal(v)
	}
	s.Disable()
	if v := s.Status(); v.Enabled || v.CacheEntries != 0 || v.CacheBytes != 0 {
		t.Fatal(v)
	}
	_, err = s.Lookup(ctx, releaseID)
	requireKind(t, err, Disabled)
	t.Log("N03_SESSION_CACHE_PASS disabled_default=true independent=true ttl=true empty_distinct=true errors_not_cached=true bounded=true cleared=true")
}

func TestDisableCancelsActiveQuery(t *testing.T) {
	s := NewService()
	started, done := make(chan struct{}), make(chan error, 1)
	s.enable(fixtureSource{search: func(ctx context.Context, q SearchQuery) (SearchResult, error) {
		close(started)
		<-ctx.Done()
		return SearchResult{}, &Error{Kind: Canceled}
	}})
	go func() {
		_, err := s.Search(context.Background(), SearchQuery{Title: "Fixture"})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("查询未启动")
	}
	_, err := s.Search(context.Background(), SearchQuery{Title: "other"})
	requireKind(t, err, Busy)
	s.Disable()
	select {
	case err = <-done:
		requireKind(t, err, Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("禁用未取消外部查询")
	}
	if v := s.Status(); v.Enabled || v.Busy || v.CacheEntries != 0 {
		t.Fatal(v)
	}
}

func TestReviewedDetailCacheOnly(t *testing.T) {
	s := NewService()
	now := time.Now()
	s.now = func() time.Time { return now }
	calls := 0
	s.enable(fixtureSource{lookup: func(_ context.Context, id string) (Release, error) {
		calls++
		return Release{ID: id, Title: "Fixture"}, nil
	}})
	ctx := context.Background()
	use := func(v SourceResult[Release]) error {
		if v.Value.ID != releaseID || v.Value.Title != "Fixture" || !v.Cached {
			t.Fatal(v)
		}
		return nil
	}
	requireKind(t, s.WithCachedDetail(ctx, releaseID, use), Review)
	if _, err := s.Lookup(ctx, releaseID); err != nil {
		t.Fatal(err)
	}
	if err := s.WithCachedDetail(ctx, releaseID, use); err != nil {
		t.Fatal(err)
	}
	now = now.Add(detailTTL)
	requireKind(t, s.WithCachedDetail(ctx, releaseID, use), Review)
	s.Disable()
	requireKind(t, s.WithCachedDetail(ctx, releaseID, use), Disabled)
	if calls != 1 {
		t.Fatal("审核触发网络", calls)
	}
}
