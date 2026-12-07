package archive

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
)

// 用真实表和独立真值覆盖分块、输入顺序、跨碟轨序、空发行及错误优先级。
// 十万真实边界测试继续使用同一函数，不能用缩小规模代替。
func TestBatchedVirtualSnapshotIDs(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	for _, q := range []string{
		"WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id+1 FROM n WHERE id<260) INSERT INTO release(id,title) SELECT id,'batch' FROM n",
		"INSERT INTO disc(id,release_id) SELECT id,id FROM release WHERE id<>2",
		"INSERT INTO disc(id,release_id) VALUES(1000,1)",
		"INSERT INTO release_track(id,disc_id) SELECT 1000+id,id FROM disc WHERE id<=260 AND id<>256",
		"INSERT INTO release_track(id,disc_id) VALUES(1,1000),(2000,1000)",
	} {
		_, err = tx.ExecContext(ctx, q)
		check(t, err)
	}
	check(t, tx.Commit())
	read, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	defer read.Rollback()
	selection := make([]int64, 260)
	expected := make([]int64, 0, 260)
	for i := range selection {
		id := int64(i + 1)
		selection[i] = id
		switch id {
		case 1:
			expected = append(expected, 1, 1001, 2000)
		case 2, 256:
		default:
			expected = append(expected, 1000+id)
		}
	}
	got, err := readVirtualSnapshotIDs(ctx, read, selection, len(expected))
	check(t, err)
	if !slices.Equal(got, expected) {
		t.Fatal("跨批次真实轨集合或顺序变化", len(got), len(expected))
	}
	got, err = readVirtualSnapshotIDs(ctx, read, []int64{260, 2, 1, 256, 3}, 5)
	check(t, err)
	if !slices.Equal(got, []int64{1260, 1, 1001, 2000, 1003}) {
		t.Fatal("输入发行顺序或跨碟轨顺序变化", got)
	}
	got, err = readVirtualSnapshotIDs(ctx, read, []int64{2, 256}, 1)
	check(t, err)
	if got == nil || len(got) != 0 {
		t.Fatal("空发行未返回合法空集合", got)
	}
	for _, c := range []struct {
		ids  []int64
		max  int
		want error
	}{
		{selection, len(expected) - 1, ErrInvalidReleaseData},
		{[]int64{1, 9999}, 2, ErrInvalidReleaseData},
		{[]int64{1, 9999}, 3, sql.ErrNoRows},
		{[]int64{9999, 1}, 2, sql.ErrNoRows},
		{append(slices.Clone(selection), 9999), len(expected), sql.ErrNoRows},
	} {
		got, err := readVirtualSnapshotIDs(ctx, read, c.ids, c.max)
		if got != nil || !errors.Is(err, c.want) {
			t.Fatal("缺失/超限未完整拒绝", len(got), err, c.want)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := readVirtualSnapshotIDs(cancelled, read, selection, len(expected)); got != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("取消未拒绝", len(got), err)
	}
	check(t, read.Commit())
	t.Log("V050_BATCHED_SNAPSHOT_IDS_PASS exact=true cross_batch=true empty=true order=true missing=true overflow=true precedence=true cancelled=true")
}
