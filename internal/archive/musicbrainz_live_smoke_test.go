package archive

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

// 只在独立一次性公开样本验收中启用；不保存原始响应或使用私人查询。
func TestMusicBrainzPublicSmoke(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_MB_PUBLIC") != "1" {
		t.Skip("真实公开API独立验收")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	source := musicbrainz.NewService()
	check(t, source.Enable("0.2.0-smoke", "https://github.com/sunxu/discavium/issues"))
	defer source.Disable()
	// 官方 Examples 的公开数字发行；不是私人收藏。
	const id = "987f3e2d-22a6-4a4f-b840-c80c26b8b91a"
	query := musicbrainz.SearchQuery{Title: "Become Desert", Artist: "John Luther Adams"}
	results, err := source.Search(ctx, query)
	check(t, err)
	if len(results.Value.Releases) == 0 || results.Cached {
		t.Fatal("公开搜索未取得新结果")
	}
	t.Logf("N03_LIVE_SEARCH_PASS returned=%d count=%d", len(results.Value.Releases), *results.Value.Count)
	detail, err := source.Lookup(ctx, id)
	check(t, err)
	if detail.Cached || detail.Value.ID != id || detail.Value.StructureState() != "returned_positions_complete" {
		t.Fatal("公开详情结构未确认")
	}
	t.Logf("N03_LIVE_DETAIL_PASS mbid=%s media=%d", id, len(detail.Value.Media))
	cached, err := source.Lookup(ctx, id)
	check(t, err)
	if !cached.Cached || !reflect.DeepEqual(cached.Value, detail.Value) {
		t.Fatal("缓存重复查询不一致")
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	p, err := BuildMusicBrainzImportPreview(detail)
	check(t, err)
	input := ReviewedMusicBrainzImport{RequestKey: "mb-public-smoke-fixture", ReleaseMBID: id, EvidenceKey: p.EvidenceKey}
	var receipt MusicBrainzImportReceipt
	check(t, source.WithCachedDetail(ctx, id, func(v musicbrainz.SourceResult[musicbrainz.Release]) error {
		var e error
		receipt, e = s.ConfirmMusicBrainzImport(ctx, input, &v)
		return e
	}))
	source.Disable()
	if state := source.Status(); state.Enabled || state.CacheEntries != 0 {
		t.Fatal("禁用未清缓存", state)
	}
	replayed, err := s.ConfirmMusicBrainzImport(ctx, input, nil)
	check(t, err)
	if !reflect.DeepEqual(receipt, replayed) {
		t.Fatal("禁用后重放不一致")
	}
	current, err := s.Release(ctx, receipt.Release.ID)
	check(t, err)
	current.Title = "Local smoke edit"
	check(t, s.UpdateRelease(ctx, current))
	saved, err := s.MusicBrainzImportReceipt(ctx, current.ID)
	check(t, err)
	if !reflect.DeepEqual(saved, receipt) {
		t.Fatal("离线修改破坏来源")
	}
	t.Log("N03_LIVE_SMOKE_PASS public_only=true logical_requests=2 max_http_attempts=6 cached=true imported=true disabled=true offline_edit=true historical_evidence=true")
}
