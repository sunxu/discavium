package archive

import (
	"context"
	"encoding/binary"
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
	// 从另一个 Store 模拟仍持有旧任务 ID 的进程，验证实际观察提交路径。
	other, err := Open(ctx, data)
	check(t, err)
	defer other.Close()
	handle, err := os.OpenRoot(root)
	check(t, err)
	defer handle.Close()
	dir, err := handle.Open(".")
	check(t, err)
	dirInfo, err := dir.Stat()
	check(t, err)
	key, err := observedKey(dir, dirInfo)
	check(t, err)
	check(t, dir.Close())
	info, err := handle.Stat("a")
	check(t, err)
	if _, _, err = other.observe(ctx, handle, "a", info, a.StorageID, oldID, false, deviceKey(key)); err == nil {
		t.Fatal("旧任务仍能更新快速观察")
	}
	check(t, os.WriteFile(filepath.Join(root, "b"), []byte("b"), 0600))
	info, err = handle.Stat("b")
	check(t, err)
	if _, _, err = other.observe(ctx, handle, "b", info, a.StorageID, oldID, false, deviceKey(key)); err == nil {
		t.Fatal("旧任务仍能登记新文件")
	}
	x, err = s.List(ctx, 0, 100)
	check(t, err)
	if len(x) != 1 {
		t.Fatal("旧任务污染了登记", x)
	}
	check(t, os.Remove(filepath.Join(root, "b")))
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

func TestPendingGroups(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	var stream [34]byte
	binary.BigEndian.PutUint64(stream[10:18], uint64(44100)<<44|1<<41|15<<36|44100)
	original := append([]byte("fLaC"), 0x80, 0, 0, 34)
	original = append(original, stream[:]...)
	original = append(original, 0xff, 0xf8, 0)
	for _, name := range []string{"a.flac", "b.flac", "c.flac"} {
		check(t, os.WriteFile(filepath.Join(root, name), original, 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 50)
	check(t, err)
	if len(files) != 3 {
		t.Fatal(files)
	}
	groups := make([]Group, 0, 3)
	for i, name := range []string{"active", "additional", "unidentified"} {
		g, err := s.CreateGroup(ctx, name)
		check(t, err)
		check(t, s.AddMember(ctx, g.ID, files[i].OriginalFileID))
		groups = append(groups, g)
	}
	read := func(kind string, after int64, limit int, ids ...int64) {
		t.Helper()
		rows, err := s.PendingGroups(ctx, kind, after, limit)
		check(t, err)
		if len(rows) != len(ids) {
			t.Fatalf("%s: %v != %v", kind, rows, ids)
		}
		for i, id := range ids {
			if rows[i].ID != id {
				t.Fatalf("%s: %v != %v", kind, rows, ids)
			}
		}
	}
	read("unidentified", 0, 1, groups[0].ID)
	read("unidentified", groups[0].ID, 50, groups[1].ID, groups[2].ID)
	read("additional_source", 0, 50)
	release, err := s.CreateRelease(ctx, Release{Title: "Album"})
	check(t, err)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID})
	check(t, err)
	active, err := s.ConfirmArchiveRelease(ctx, groups[0].ID, release.ID, "partial")
	check(t, err)
	additional, err := s.ConfirmArchiveRelease(ctx, groups[1].ID, release.ID, "partial")
	check(t, err)
	read("unidentified", 0, 50, groups[2].ID)
	read("additional_source", 0, 50)
	members, err := s.Members(ctx, groups[0].ID, 0, 50)
	check(t, err)
	link, err := s.ConfirmTrackAsset(ctx, track.ID, active, members[0].ID, files[0].VersionID)
	check(t, err)
	read("additional_source", 0, 50, groups[1].ID)
	browse, err := s.GroupBrowsePage(ctx, groups[0].ID, 1)
	check(t, err)
	if len(browse) != 1 || browse[0].ID != groups[1].ID || browse[0].MemberCount != 1 ||
		browse[0].ReleaseCount != 1 || browse[0].ReleaseID == nil || *browse[0].ReleaseID != release.ID ||
		browse[0].ReleaseTitle == nil || *browse[0].ReleaseTitle != "Album" || browse[0].ReleaseCoverage == nil || *browse[0].ReleaseCoverage != "partial" || !browse[0].AdditionalSource {
		t.Fatal(browse)
	}
	second, err := s.CreateRelease(ctx, Release{Title: "Other edition"})
	check(t, err)
	secondLink, err := s.ConfirmArchiveRelease(ctx, groups[1].ID, second.ID, "unknown")
	check(t, err)
	detail, err := s.GroupBrowseDetail(ctx, groups[1].ID)
	check(t, err)
	if detail.ReleaseCount != 2 || detail.ReleaseID != nil || detail.ReleaseTitle != nil || detail.ReleaseEdition != nil || detail.ReleaseCoverage != nil {
		t.Fatal("多归属不得任意选择", detail)
	}
	related, err := s.GroupRelatedReleases(ctx, groups[1].ID, release.ID, 1)
	check(t, err)
	if len(related) != 1 || related[0].ID != second.ID || related[0].Coverage != "unknown" {
		t.Fatal(related)
	}
	check(t, s.EndArchiveRelease(ctx, secondLink))
	detail, err = s.GroupBrowseDetail(ctx, groups[1].ID)
	check(t, err)
	if detail.ReleaseCount != 1 || detail.ReleaseID == nil || *detail.ReleaseID != release.ID {
		t.Fatal(detail)
	}
	read("additional_source", groups[1].ID, 50)
	check(t, s.EndArchiveRelease(ctx, additional))
	read("unidentified", 0, 50, groups[1].ID, groups[2].ID)
	read("additional_source", 0, 50)
	_, err = s.ConfirmArchiveRelease(ctx, groups[1].ID, release.ID, "partial")
	check(t, err)
	read("additional_source", 0, 50, groups[1].ID)
	check(t, s.EndTrackAsset(ctx, link))
	read("additional_source", 0, 50)
	if _, err := s.PendingGroups(ctx, "invalid", 0, 50); err == nil {
		t.Fatal("接受未知分类")
	}
	for _, name := range []string{"a.flac", "b.flac", "c.flac"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if string(got) != string(original) {
			t.Fatal("原件变化")
		}
	}
}
