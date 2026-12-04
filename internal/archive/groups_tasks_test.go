package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestManualGroupHistory(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "track.log")
	check(t, os.WriteFile(path, []byte("original"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	x, err := s.List(ctx, 0, 100)
	check(t, err)
	g, err := s.CreateGroup(ctx, "来源 A")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, x[0].OriginalFileID))
	check(t, s.AddMember(ctx, g.ID, x[0].OriginalFileID))
	m, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(m) != 1 || m[0].EndedAt != nil || g.SourceKind != "unknown" {
		t.Fatal(g, m)
	}
	check(t, s.RemoveMember(ctx, g.ID, x[0].OriginalFileID))
	check(t, s.AddMember(ctx, g.ID, x[0].OriginalFileID))
	if err = s.AddMember(ctx, g.ID, 999999); err == nil {
		t.Fatal("接受不存在的文件")
	}
	m, err = s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(m) != 2 || m[0].EndedAt == nil || m[1].EndedAt != nil {
		t.Fatal(m)
	}
	got, err := os.ReadFile(path)
	check(t, err)
	if string(got) != "original" {
		t.Fatal("原件被修改")
	}
	check(t, os.WriteFile(path, []byte("external replacement"), 0600))
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	y, err := s.List(ctx, 0, 100)
	check(t, err)
	m, err = s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if len(y) != 1 || y[0].OriginalFileID == x[0].OriginalFileID || m[1].OriginalFileID != x[0].OriginalFileID {
		t.Fatal("新身份错误继承档案", y, m)
	}
}

func TestAbandonedScanFence(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "a"), []byte("a"), 0600))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	a, err := s.Scan(ctx, root, false)
	check(t, err)
	// 注入上次进程未终止的持久任务记录，不启动后台工作。
	res, err := s.db.Exec("INSERT INTO scan_run(storage_id,started_at,state) VALUES(?,'fixture','running')", a.StorageID)
	check(t, err)
	oldID, err := res.LastInsertId()
	check(t, err)
	if _, err = s.ScanRegistered(ctx, a.StorageID, false); err == nil {
		t.Fatal("接受竞争扫描")
	}
	check(t, s.AbandonScan(ctx, oldID))
	if err = s.AbandonScan(ctx, oldID); err == nil {
		t.Fatal("重复终止成功")
	}
	x, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(x) != 1 || x[0].ObservationState != "observed_unverified" {
		t.Fatal("终止误改变文件状态", x)
	}
	// 旧任务的写入栅栏失效，观察提交及完成状态不得覆盖新任务。
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	if err = requireRunning(ctx, tx, oldID, a.StorageID); err == nil {
		tx.Rollback()
		t.Fatal("已终止任务仍可提交")
	}
	check(t, tx.Rollback())
	b, err := s.ScanRegistered(ctx, a.StorageID, false)
	check(t, err)
	if b.Unchanged != 1 || b.NewObservations != 0 {
		t.Fatal(b)
	}
	tasks, err := s.Tasks(ctx, 0, 100)
	check(t, err)
	if len(tasks) != 3 || tasks[1].State != "abandoned" || tasks[2].State != "complete" {
		t.Fatal(tasks)
	}
}
