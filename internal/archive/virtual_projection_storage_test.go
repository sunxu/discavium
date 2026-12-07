package archive

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"testing"
	"time"
)

func checkReleaseProjectionStorage(t *testing.T, s *Store, v *VirtualSnapshot, g projectionGeneration) {
	t.Helper()
	ctx := t.Context()
	releaseID := v.releaseIDs[0]
	records, err := snapshotProjectionRecords(v)
	check(t, err)
	check(t, s.replaceReleaseProjection(ctx, releaseID, g, records))
	current, err := readProjectionGeneration(ctx, s.db, releaseID)
	check(t, err)
	if current != g {
		t.Fatal("派生写入触发业务代际")
	}
	reopened, err := OpenConfigured(ctx, s.dataDir, s.virtualConfig)
	check(t, err)
	defer reopened.Close()
	got, hit, err := reopened.loadReleaseProjection(ctx, releaseID)
	check(t, err)
	if !hit || len(got) != len(records) {
		t.Fatal("重启后记录不完整")
	}
	entries := make(map[string]frozenVirtualTrack)
	for i, record := range got {
		expected := records[i]
		if expected.hidden != nil {
			expected.hidden.file.CursorID = 0
		}
		if !reflect.DeepEqual(record, expected) {
			t.Fatal("投影状态或冻结字段往返不一致", i)
		}
		for _, f := range []*frozenVirtualTrack{record.normal, record.hidden} {
			if f != nil {
				entries[f.file.Path] = *f
			}
		}
	}
	if len(entries) != len(v.entries) {
		t.Fatal("文件集合不完整")
	}
	restored := *v
	restored.entries, restored.store, restored.resources = entries, reopened, newVirtualResources(s.virtualConfig)
	for p := range entries {
		read := func(snap *VirtualSnapshot) []byte {
			f, err := snap.Open(ctx, p)
			check(t, err)
			raw, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
			check(t, f.Close())
			check(t, err)
			return raw
		}
		if !bytes.Equal(read(v), read(&restored)) {
			t.Fatal("持久投影音频变化", p)
		}
	}
	// 恢复副本不得复用备份现场观察，重新准备须与冻结结果一致。
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	if manifest.SchemaVersion != len(schemaMigrations()) {
		t.Fatal("备份版本不符", manifest.SchemaVersion)
	}
	verified, err := VerifyBackup(ctx, dir)
	check(t, err)
	if verified != manifest {
		t.Fatal("备份清单不符")
	}
	target, err := RestoreBackup(ctx, dir, t.TempDir())
	check(t, err)
	recovered, err := OpenConfigured(ctx, target, s.virtualConfig)
	check(t, err)
	defer recovered.Close()
	if _, hit, err := recovered.loadReleaseProjection(ctx, releaseID); err != nil || hit {
		t.Fatal("恢复副本不应复用旧现场投影", hit, err)
	}
	rebuild, err := recovered.PrepareVirtualSnapshot(ctx, []int64{releaseID})
	check(t, err)
	if rebuild.ID() != v.ID() || !reflect.DeepEqual(rebuild.Files(), v.Files()) || !reflect.DeepEqual(rebuild.Issues(), v.Issues()) {
		t.Fatal("恢复重建结果不一致")
	}
	if _, hit, err := s.loadReleaseProjection(ctx, releaseID); err != nil || !hit {
		t.Fatal("恢复修改原库投影", hit, err)
	}
	verified, err = VerifyBackup(ctx, dir)
	check(t, err)
	if verified != manifest {
		t.Fatal("恢复修改原备份")
	}
	t.Log("PROJECTION_STORAGE_RESTORE_PASS cold_rebuild=true original_projection=true backup_unchanged=true")
	t.Logf("PROJECTION_STORAGE_ROUNDTRIP_PASS tracks=%d files=%d restart=true exact_bytes=true generation_neutral=true", len(got), len(entries))
}

func TestReleaseProjectionStorage(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	r, err := s.CreateRelease(ctx, Release{Title: "缺失音频"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	n := int64(1)
	tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	g, err := readProjectionGeneration(ctx, s.db, r.ID)
	check(t, err)
	v, err := s.PrepareVirtualSnapshot(ctx, []int64{r.ID})
	check(t, err)
	records, err := snapshotProjectionRecords(v)
	check(t, err)
	if len(records) != 1 || records[0].issue == "" || records[0].normal != nil {
		t.Fatal("缺失源没有保留原因")
	}
	check(t, s.replaceReleaseProjection(ctx, r.ID, g, records))
	bad := append([]projectionRecord(nil), records...)
	bad[0].issue = "invalid"
	if err := s.replaceReleaseProjection(ctx, r.ID, g, bad); err == nil {
		t.Fatal("损坏替换成功")
	}
	got, hit, err := s.loadReleaseProjection(ctx, r.ID)
	check(t, err)
	if !hit || !reflect.DeepEqual(got, records) {
		t.Fatal("失败替换破坏旧完整投影")
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM virtual_projection_record WHERE release_id=? AND track_id=?", r.ID, tr.ID)
	check(t, err)
	if _, hit, err := s.loadReleaseProjection(ctx, r.ID); err == nil || hit {
		t.Fatal("不完整记录被接受")
	}
	check(t, s.replaceReleaseProjection(ctx, r.ID, g, records))
	_, err = s.db.ExecContext(ctx, "UPDATE virtual_projection_record SET digest=zeroblob(32) WHERE release_id=?", r.ID)
	check(t, err)
	if _, hit, err := s.loadReleaseProjection(ctx, r.ID); err == nil || hit {
		t.Fatal("损坏摘要被接受")
	}
	check(t, s.replaceReleaseProjection(ctx, r.ID, g, records))
	check(t, s.SetMetadataFields(ctx, "release", r.ID, MetadataFields{Genres: []string{"Folk"}}))
	if _, hit, err := s.loadReleaseProjection(ctx, r.ID); err != nil || hit {
		t.Fatal("过期投影未失效", hit, err)
	}
	if err := s.replaceReleaseProjection(ctx, r.ID, g, records); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧代际写入未拒绝", err)
	}
	empty, err := s.CreateRelease(ctx, Release{Title: "空发行"})
	check(t, err)
	eg, err := readProjectionGeneration(ctx, s.db, empty.ID)
	check(t, err)
	check(t, s.replaceReleaseProjection(ctx, empty.ID, eg, nil))
	loaded, hit, err := s.loadReleaseProjection(ctx, empty.ID)
	if err != nil || !hit || len(loaded) != 0 {
		t.Fatal("合法空发行未保存", hit, err)
	}
	t.Log("PROJECTION_STORAGE_ATOMIC_PASS missing_source_preserved=true corrupt_rejected=true incomplete_rejected=true rollback=true stale_commit_rejected=true empty_release=true")
}

// 复用已确认的容量夹具，测量完整混合投影的实际 SQLite 页成本。
// 不用本测试的单发行逐次读写预测未来批量发布性能。
func measureProjectionStorage(t *testing.T, s *Store, releaseIDs []int64, expected *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	pageBytes := func() int64 {
		var size, count, free int64
		check(t, s.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size))
		check(t, s.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&count))
		check(t, s.db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&free))
		return size * (count - free)
	}
	before := pageBytes()
	var writeTime, loadTime time.Duration
	files := make(map[string]VirtualFile)
	var issues []VirtualIssue
	expectedRecords := make(map[int64][]projectionRecord, len(releaseIDs))
	for _, id := range releaseIDs {
		g, err := readProjectionGeneration(ctx, s.db, id)
		check(t, err)
		v, err := s.PrepareVirtualSnapshot(ctx, []int64{id})
		check(t, err)
		records, err := snapshotProjectionRecords(v)
		check(t, err)
		start := time.Now()
		check(t, s.replaceReleaseProjection(ctx, id, g, records))
		writeTime += time.Since(start)
		start = time.Now()
		got, hit, err := s.loadReleaseProjection(ctx, id)
		check(t, err)
		loadTime += time.Since(start)
		if !hit || !reflect.DeepEqual(got, records) {
			t.Fatal("混合投影往返不一致", id)
		}
		expectedRecords[id] = records
		issues = append(issues, v.Issues()...)
		for _, f := range v.Files() {
			if _, exists := files[f.Path]; exists {
				t.Fatal("重复虚拟路径")
			}
			files[f.Path] = f
		}
	}
	if len(files) != len(expected.files) || len(issues) != len(expected.issues) {
		t.Fatal("投影集合不完整")
	}
	for _, f := range expected.files {
		if files[f.Path] != f {
			t.Fatal("与全量快照不一致", f.Path)
		}
	}
	batch, err := s.loadReleaseProjections(ctx, releaseIDs)
	check(t, err)
	for id, want := range expectedRecords {
		if item := batch[id]; item == nil || !item.hit || !item.reusable || !reflect.DeepEqual(want, item.records) {
			t.Fatal("批量读取与全量准备不一致", id)
		}
	}
	var rows, payload int64
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(length(payload)),0) FROM virtual_projection_record").Scan(&rows, &payload))
	if rows != int64(len(expected.states)) {
		t.Fatal("记录数量不符", rows)
	}
	t.Logf("PROJECTION_STORAGE_COST_PASS releases=%d tracks=%d payload_bytes=%d net_used_page_bytes=%d write_ms=%d load_ms=%d exact_files=true batch_equal=true", len(releaseIDs), rows, payload, pageBytes()-before, writeTime.Milliseconds(), loadTime.Milliseconds())
}
