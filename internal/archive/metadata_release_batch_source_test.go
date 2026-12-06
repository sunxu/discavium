package archive

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sunxu/discavium/internal/musicbrainz"
)

func TestReleaseBatchSourceRestoration(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	source := musicbrainz.SourceResult[musicbrainz.Release]{
		FetchedAt: "2026-01-01T00:00:00Z",
		Value: musicbrainz.Release{ID: "11111111-1111-4111-8111-111111111111", Title: "Imported", Date: mbTestPtr("2020"),
			Media: []musicbrainz.Medium{{Position: mbTestPtr(1), TrackCount: mbTestPtr(1), Tracks: []musicbrainz.Track{
				{ID: "22222222-2222-4222-8222-222222222222", Position: mbTestPtr(1), Recording: &musicbrainz.Recording{ID: "33333333-3333-4333-8333-333333333333", Title: "Recording"}},
			}}},
		},
	}
	ip, err := BuildMusicBrainzImportPreview(source)
	check(t, err)
	imported, err := s.ConfirmMusicBrainzImport(ctx, ReviewedMusicBrainzImport{RequestKey: "batch-import-fixture", ReleaseMBID: source.Value.ID, EvidenceKey: ip.EvidenceKey}, &source)
	check(t, err)
	id := imported.Release.ID
	other, err := s.CreateRelease(ctx, Release{Title: "Manual", Date: mbTestPtr("2019")})
	check(t, err)
	req := ReleaseBatchRequest{ReleaseIDs: []int64{id, other.ID}, Field: "release_date", Operation: "set", Value: json.RawMessage(`"2022"`)}
	assertPreview := func(origin string) ReleaseBatchPreview {
		t.Helper()
		p, err := s.PreviewReleaseBatch(ctx, req)
		check(t, err)
		if p.ObjectCount != 4 || p.ChangedCount != 4 {
			t.Fatal(p)
		}
		for _, item := range p.Items[0].Impact.Items {
			if len(item.Before) != 1 || len(item.After) != 1 || item.Before[0].Origin != origin || item.After[0].Origin != "manual" || item.After[0].MusicBrainzInitial != nil || item.After[0].MusicBrainzRequestKey != nil {
				t.Fatal("预览来源不正确", item)
			}
			if origin == "musicbrainz_import" && (item.Before[0].MusicBrainzInitial == nil || item.Before[0].MusicBrainzInitial.RequestKey != imported.RequestKey) {
				t.Fatal("缺初始导入引用", item)
			}
			if origin == "musicbrainz" && item.Before[0].MusicBrainzRequestKey == nil {
				t.Fatal("缺采用引用", item)
			}
		}
		return p
	}
	p := assertPreview("musicbrainz_import")
	first, err := s.ConfirmReleaseBatch(ctx, ReleaseBatchConfirm{RequestKey: "batch-initial-source", Token: p.Token, Request: req})
	check(t, err)
	_, err = s.RestoreReleaseBatch(ctx, first.ID)
	check(t, err)
	assertPreview("musicbrainz_import")
	// 外部字段采用后再次批量修改及恢复，不能降级为人工或初始来源。
	next := source
	next.FetchedAt = "2026-01-02T00:00:00Z"
	next.Value.Date = mbTestPtr("2020-04")
	fp, err := s.PreviewMusicBrainzFields(ctx, id, next)
	check(t, err)
	adoptKey := "batch-external-adopt"
	adopted, err := s.ConfirmMusicBrainzFields(ctx, id, ReviewedMusicBrainzFields{RequestKey: adoptKey, ReleaseMBID: source.Value.ID, Token: fp.Token, Fields: []string{"release_date"}}, &next)
	check(t, err)
	p = assertPreview("musicbrainz")
	second, err := s.ConfirmReleaseBatch(ctx, ReleaseBatchConfirm{RequestKey: "batch-adopted-source", Token: p.Token, Request: req})
	check(t, err)
	_, err = s.RestoreReleaseBatch(ctx, second.ID)
	check(t, err)
	p = assertPreview("musicbrainz")
	if *p.Items[0].Impact.Items[0].Before[0].MusicBrainzRequestKey != adopted.RequestKey {
		t.Fatal("批次恢复丢失外部采用凭据")
	}
	// 人工写回初始相同文字必须保持人工来源。
	current, err := s.Release(ctx, id)
	check(t, err)
	current.Date = mbTestPtr("2020")
	check(t, s.UpdateRelease(ctx, current))
	assertPreview("manual")
	// 模式清除、默认恢复不把人工来源冒充为初始导入。
	req.Operation, req.Value = "cleared", nil
	p, err = s.PreviewReleaseBatch(ctx, req)
	check(t, err)
	cleared, err := s.ConfirmReleaseBatch(ctx, ReleaseBatchConfirm{RequestKey: "batch-clear-source-mode", Token: p.Token, Request: req})
	check(t, err)
	_, err = s.RestoreReleaseBatch(ctx, cleared.ID)
	check(t, err)
	req.Operation, req.Value = "set", json.RawMessage(`"2022"`)
	assertPreview("manual")
	t.Log("N04_BATCH_SOURCE_PASS initial_preview=true initial_restore=true adopted_restore=true same_text_manual=true mode_restore=true")
}

func TestReleaseBatchAggregateBound(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	ids := make([]int64, 0, 5)
	var lastDisc int64
	for i := 0; i < 5; i++ {
		r, err := createRelease(ctx, tx, Release{Title: "Bounded release"})
		check(t, err)
		ids = append(ids, r.ID)
		d, err := createDisc(ctx, tx, Disc{ReleaseID: r.ID, Number: mbTestPtr(int64(1))})
		check(t, err)
		lastDisc = d.ID
		for j := int64(1); j <= 98; j++ {
			_, err := createReleaseTrack(ctx, tx, ReleaseTrack{DiscID: d.ID, Number: &j})
			check(t, err)
		}
	}
	check(t, tx.Commit())
	req := ReleaseBatchRequest{ReleaseIDs: ids, Field: "label", Operation: "set", Value: json.RawMessage(`"Shared"`)}
	p, err := s.PreviewReleaseBatch(ctx, req)
	check(t, err)
	if p.ObjectCount != MaxReleaseBatchObjects || p.ChangedCount != MaxReleaseBatchObjects {
		t.Fatal(p.ObjectCount, p.ChangedCount)
	}
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: lastDisc, Number: mbTestPtr(int64(99))})
	check(t, err)
	if _, err := s.PreviewReleaseBatch(ctx, req); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("501对象未拒绝", err)
	}
	if _, err := s.ConfirmReleaseBatch(ctx, ReleaseBatchConfirm{RequestKey: "batch-overflow-fixture", Token: p.Token, Request: req}); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("超限确认未拒绝", err)
	}
	for _, id := range ids {
		r, err := s.Release(ctx, id)
		check(t, err)
		if r.Label != nil {
			t.Fatal("超限仍部分写入", r)
		}
	}
	t.Log("N04_BATCH_BOUND_PASS exact_500=true overflow_501_rejected=true zero_partial_write=true")
}
