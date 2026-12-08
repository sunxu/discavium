package archive

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"
)

// 轻量真实数据库边界：不重复完整独立 FLAC Store 基线，也不声称实挂。
func TestPublicVirtualCapacityBoundary(t *testing.T) {
	if MaxVirtualSnapshotReleases != 100000 || MaxVirtualSnapshotTracks != 100000 {
		t.Fatal("首版容量上限不一致")
	}
	ctx := context.Background()
	start := time.Now()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	openMS := time.Since(start).Milliseconds()
	start = time.Now()
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	// 仅建立发行版、碟片、曲目关系；真实表、索引与约束，未建立音频关联。
	for _, query := range []string{
		"WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id+1 FROM n WHERE id<100000) INSERT INTO release(id,title) SELECT id,'capacity boundary' FROM n",
		"INSERT INTO disc(id,release_id) SELECT id,id FROM release",
		"INSERT INTO release_track(id,disc_id) SELECT id,id FROM disc",
	} {
		_, err = tx.ExecContext(ctx, query)
		check(t, err)
	}
	check(t, tx.Commit())
	seedMS := time.Since(start).Milliseconds()
	// 复用本测试已有十万发行/碟轨关系，不产生新音频或第二份管理夹具。
	start = time.Now()
	var maxPageMS int64
	for _, after := range []int64{0, 49950, 99950, 99999, 100000} {
		pageStart := time.Now()
		page, err := s.QueryReleases(ctx, ReleaseQuery{UnassociatedTrack: true}, after, 50)
		check(t, err)
		if len(page) != int(min(int64(50), 100000-after)) {
			t.Fatal("十万待核查分页数量错误", after, len(page))
		}
		for i, row := range page {
			if row.ID != after+int64(i)+1 {
				t.Fatal("十万待核查分页顺序错误", row.ID)
			}
		}
		maxPageMS = max(maxPageMS, time.Since(pageStart).Milliseconds())
	}
	ev, err := s.DiscTrackEvidencePage(ctx, 100000, 0, 50)
	check(t, err)
	if len(ev) != 1 || ev[0].ID != 100000 || ev[0].SourceState != "unassociated" || ev[0].DurationState != "unknown" || ev[0].MusicBrainzDuration != nil {
		t.Fatal("大库当前碟片证据错误", ev)
	}
	t.Logf("V050_TRACK_QUERY_CAPACITY_PASS releases=100000 tracks=100000 pages=5 max_page_ms=%d total_ms=%d no_originals_generated=true store_only=true", maxPageMS, time.Since(start).Milliseconds())
	start = time.Now()
	ids, err := s.MountReleaseSelection(ctx, "capacity boundary")
	check(t, err)
	if len(ids) != MaxVirtualSnapshotReleases {
		t.Fatal("明确选择遗漏", len(ids))
	}
	for i, id := range ids {
		if id != int64(i+1) {
			t.Fatal("明确选择不完整或乱序", i, id)
		}
	}
	selectionMS := time.Since(start).Milliseconds()
	start = time.Now()
	normalized, err := normalizeVirtualReleases(ids, MaxVirtualSnapshotReleases)
	check(t, err)
	if !slices.Equal(normalized, ids) {
		t.Fatal("十万发行版正规化改变集合")
	}
	overflow := append(slices.Clone(ids), int64(MaxVirtualSnapshotReleases+1))
	if _, err := s.PrepareVirtualSnapshot(ctx, overflow); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("公开准备未拒绝超限发行版", err)
	}
	normalizeOverflowMS := time.Since(start).Milliseconds()
	start = time.Now()
	read, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer read.Rollback()
	tracks, err := readVirtualSnapshotIDs(ctx, read, ids, MaxVirtualSnapshotTracks)
	check(t, err)
	check(t, read.Commit())
	if !slices.Equal(tracks, ids) {
		t.Fatal("十万独立发行版曲目集合不完整", len(tracks))
	}
	trackIDsMS := time.Since(start).Milliseconds()
	start = time.Now()
	// 追加独立曲目而不增加选择发行版；触发真正的公开曲目上限。
	_, err = s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: ids[len(ids)-1]})
	check(t, err)
	if _, err := s.PrepareVirtualSnapshot(ctx, ids); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("公开准备未拒绝超限曲目", err)
	}
	trackOverflowMS := time.Since(start).Milliseconds()
	start = time.Now()
	_, err = s.CreateRelease(ctx, Release{Title: "capacity boundary"})
	check(t, err)
	if got, err := s.MountReleaseSelection(ctx, "capacity boundary"); !errors.Is(err, ErrInvalidReleaseData) || got != nil {
		t.Fatal("超限批量选择被截断或接受", len(got), err)
	}
	t.Logf("CI_TEST_COST test=TestPublicVirtualCapacityBoundary sqlite_open_ms=%d seed_300k_rows_ms=%d release_selection_ms=%d normalize_overflow_ms=%d track_ids_ms=%d track_overflow_ms=%d release_overflow_ms=%d", openMS, seedMS, selectionMS, normalizeOverflowMS, trackIDsMS, trackOverflowMS, time.Since(start).Milliseconds())
}
