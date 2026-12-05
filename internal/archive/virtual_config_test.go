package archive

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestVirtualConfigAndPreparationGate(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	config := DefaultVirtualConfig()
	config.MaxHandles++
	if _, err := OpenConfigured(ctx, data, config); err == nil {
		t.Fatal("非法配置仍打开库")
	}
	entries, err := os.ReadDir(data)
	check(t, err)
	if len(entries) != 0 {
		t.Fatal("非法配置创建管理数据")
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "fixture"})
	check(t, err)
	s.prepareSlot <- struct{}{}
	if _, err = s.PrepareVirtualSnapshot(ctx, []int64{r.ID}); !errors.Is(err, ErrVirtualPreparationBusy) {
		t.Fatal("并行快照准备未被拒绝", err)
	}
	diag, err := s.DatabaseDiagnostics(ctx)
	check(t, err)
	if !diag.SnapshotPreparing || diag.SchemaVersion != len(schemaMigrations()) || diag.JournalMode != "wal" {
		t.Fatal("诊断状态错误", diag)
	}
	<-s.prepareSlot
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.PrepareVirtualSnapshot(canceled, []int64{r.ID}); !errors.Is(err, context.Canceled) {
		t.Fatal("取消请求仍准备快照", err)
	}
	if _, err = s.PrepareVirtualSnapshot(ctx, []int64{r.ID}); err != nil {
		t.Fatal("拒绝或取消后准备槽未释放", err)
	}
}
