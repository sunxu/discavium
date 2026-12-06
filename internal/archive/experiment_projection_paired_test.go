package archive

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func splitProjectionProbe(t *testing.T, ids []int64, batch map[int64]*releaseProjectionBatch, v *VirtualSnapshot) map[int64][]projectionRecord {
	t.Helper()
	rr, err := projectionRecordsForSnapshot(v)
	check(t, err)
	out := make(map[int64][]projectionRecord, len(ids))
	offset := 0
	for _, id := range ids {
		n := batch[id].count
		if n > len(rr)-offset {
			t.Fatal("投影拆分错误")
		}
		out[id] = rr[offset:offset+n]
		offset += n
	}
	if offset != len(rr) {
		t.Fatal("投影集合未覆盖")
	}
	return out
}

func compareProjectionCommitsAndChunks(t *testing.T, s *Store, ids []int64, oracle *VirtualSnapshot) {
	t.Helper()
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, "DELETE FROM virtual_projection_manifest")
	check(t, err)
	batch, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	records := splitProjectionProbe(t, ids, batch, oracle)
	// 同一数据库、同一记录、同一Runner，ABBA 降低先后顺序偏差。
	for round, batched := range []bool{false, true, true, false} {
		_, err := s.db.ExecContext(ctx, "DELETE FROM virtual_projection_manifest")
		check(t, err)
		start := time.Now()
		if batched {
			for i := 0; i < len(ids); i += 128 {
				check(t, s.replaceProjectionBatchProbe(ctx, ids[i:min(i+128,len(ids))], batch, records))
			}
		} else {
			for _, id := range ids {
				check(t, s.replaceReleaseProjection(ctx, id, batch[id].generation, records[id]))
			}
		}
		elapsed := time.Since(start)
		got, err := s.loadReleaseProjections(ctx, ids)
		check(t, err)
		for _, id := range ids {
			if !got[id].hit || !got[id].reusable || !reflect.DeepEqual(got[id].records, records[id]) {
				t.Fatal("同源写入结果不同", id)
			}
		}
		t.Logf("PROJECTION_PAIRED_COMMIT_PASS round=%d batched=%t releases=%d tracks=%d ms=%.3f exact_records=true", round+1, batched, len(ids), oracle.Stats().Tracks, float64(elapsed.Microseconds())/1000)
	}
	// 验证真正冷准备（清空可重建属性和投影），不先生产整个库。
	// 在第二个有界批次提交故障，第一批真实曲目保持可复用。
	_, err = s.db.ExecContext(ctx, "DELETE FROM virtual_projection_manifest; DELETE FROM virtual_track_attribute")
	check(t, err)
	batch, err = s.loadReleaseProjections(ctx, ids)
	check(t, err)
	const chunkSize = 128
	if len(ids) <= chunkSize*2 {
		t.Fatal("夹具不足")
	}
	_, err = s.db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER projection_test_abort
 BEFORE INSERT ON virtual_projection_manifest WHEN NEW.release_id=%d
 BEGIN SELECT RAISE(ABORT,'injected second chunk failure'); END`, ids[chunkSize+1]))
	check(t, err)
	s.prepareSlot <- struct{}{}
	for i:=0; i<2; i++ {
		chunk := ids[i*chunkSize:(i+1)*chunkSize]
		v, err := s.prepareVirtualSnapshotLocked(ctx, chunk, MaxVirtualSnapshotReleases, MaxVirtualSnapshotTracks)
		check(t, err)
		part := splitProjectionProbe(t, chunk, batch, v)
		err = s.replaceProjectionBatchProbe(ctx, chunk, batch, part)
		if (i==0 && err!=nil)||(i==1 && err==nil) {
			t.Fatal("冷批次故障行为不符", i, err)
		}
	}
	<-s.prepareSlot
	got, err := s.loadReleaseProjections(ctx, ids)
	check(t, err)
	for i,id := range ids {
		if got[id].hit != (i<chunkSize) {
			t.Fatal("冷准备部分提交错误", id)
		}
	}
	_, err = s.db.ExecContext(ctx, "DROP TRIGGER projection_test_abort")
	check(t, err)
	start:=time.Now()
	v,stats,err:=s.prepareProjectedSnapshot(ctx,ids)
	check(t,err)
	if stats.ReusedReleases!=chunkSize||stats.RebuiltReleases!=len(ids)-chunkSize||v.ID()!=oracle.ID()||!reflect.DeepEqual(v.files,oracle.files)||!reflect.DeepEqual(v.entries,oracle.entries) {
		t.Fatal("真实曲目恢复结果不一致",stats)
	}
	check(t,v.validateFull(ctx))
	check(t,v.Validate(ctx))
	t.Logf("PROJECTION_COLD_CHUNK_RESUME_PASS releases=%d tracks=%d reused=%d rebuilt=%d retry_ms=%.3f previous_chunk_retained=true failed_chunk_hidden=true exact_id=true exact_entries=true old_validate=true",len(ids),v.Stats().Tracks,stats.ReusedReleases,stats.RebuiltReleases,float64(time.Since(start).Microseconds())/1000)
}
