package archive

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"testing"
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
