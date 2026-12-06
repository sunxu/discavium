package archive

import (
	"context"
	"database/sql"
	_ "embed"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

//go:embed experiment_projection_revisions.sql
var experimentProjectionRevisionSQL string

type experimentProjectionToken struct {
	global, release int64
}

func experimentProjectionRevision(ctx context.Context, q metadataReader, id int64) (experimentProjectionToken, error) {
	var v experimentProjectionToken
	err := q.QueryRowContext(ctx, `SELECT
 (SELECT revision FROM experiment_projection_revision WHERE release_id=0),
 coalesce((SELECT revision FROM experiment_projection_revision WHERE release_id=?),0)`, id).Scan(&v.global, &v.release)
	return v, err
}

func TestExperimentProjectionRevision(t *testing.T) {
	ctx := t.Context()
	s, req, _, _, _, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	_, err := s.db.ExecContext(ctx, experimentProjectionRevisionSQL)
	check(t, err)

	// 每张现有业务表必须有完整的三类触发器，否则拒绝将此方案用于快路径。
	// 已知可重建属性、持久挂载安全栅栏及迁移账本本身不是业务变更。
	rows, err := s.db.QueryContext(ctx, `SELECT m.name,
 (SELECT count(*) FROM sqlite_master t WHERE t.type='trigger' AND t.tbl_name=m.name AND t.name LIKE 'experiment_projection_%')
 FROM sqlite_master m WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%'
 AND m.name NOT IN ('schema_migrations','virtual_track_attribute','virtual_mount_reservation','experiment_projection_revision')`)
	check(t, err)
	tables := 0
	for rows.Next() {
		var name string
		var count int
		check(t, rows.Scan(&name, &count))
		if count != 3 {
			t.Fatal("未覆盖的现有业务表", name, count)
		}
		tables++
	}
	check(t, rows.Err())
	check(t, rows.Close())

	r1, err := s.CreateRelease(ctx, Release{Title: "first"})
	check(t, err)
	r2, err := s.CreateRelease(ctx, Release{Title: "second"})
	check(t, err)
	d1, err := s.CreateDisc(ctx, Disc{ReleaseID: r1.ID})
	check(t, err)
	d2, err := s.CreateDisc(ctx, Disc{ReleaseID: r2.ID})
	check(t, err)
	n := int64(1)
	title := "one"
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d1.ID, Number: &n, Title: &title})
	check(t, err)
	token := func(id int64) experimentProjectionToken {
		v, err := experimentProjectionRevision(ctx, s.db, id)
		check(t, err)
		return v
	}
	a, b := token(r1.ID), token(r2.ID)
	r1.Title = "changed"
	check(t, s.UpdateRelease(ctx, r1))
	c := token(r1.ID)
	if c.global != a.global || c.release <= a.release || token(r2.ID) != b {
		t.Fatal("发行版修改没有正确局部失效", a, c, b, token(r2.ID))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	_, err = tx.ExecContext(ctx, "UPDATE release_track SET title='rollback' WHERE id=?", track.ID)
	check(t, err)
	inside, err := experimentProjectionRevision(ctx, tx, r1.ID)
	check(t, err)
	if inside.release <= c.release {
		t.Fatal("业务与失效未在同一事务内")
	}
	check(t, tx.Rollback())
	if token(r1.ID) != c || token(r2.ID) != b {
		t.Fatal("回滚泄漏了失效")
	}
	// 模拟跨发行归属写入：原归属、新归属都必须失效。
	_, err = s.db.ExecContext(ctx, "UPDATE release_track SET disc_id=? WHERE id=?", d2.ID, track.ID)
	check(t, err)
	if token(r1.ID).release <= c.release || token(r2.ID).release <= b.release {
		t.Fatal("跨归属未双向失效")
	}
	// 确认CUE后派生属性写入不能使自身失效。
	req.TargetDiscID = d2.ID
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	receipt, err := s.ConfirmCUE(ctx, ReviewedCUE{RequestKey: "projection-revision-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{1, track.ID}}})
	check(t, err)
	confirmed := token(r2.ID)
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{r2.ID})
	check(t, err)
	if snap.Stats().Ready != 1 || token(r2.ID) != confirmed {
		t.Fatal("派生属性写入造成自身失效或投影未就绪", snap.Stats())
	}
	check(t, s.EndTrackAsset(ctx, receipt.Mappings[0].LinkID))
	if token(r2.ID).release <= confirmed.release {
		t.Fatal("解除关联未失效")
	}
	a, b = token(r1.ID), token(r2.ID)
	check(t, s.EndMember(ctx, req.ArchiveID, req.Audio.MemberID))
	if token(r1.ID).global <= a.global || token(r2.ID).global <= b.global {
		t.Fatal("未知来源影响未保守全局失效")
	}
	// 不误判其他事务中的变化；数据库读取不是外部原件仍然存在的证据。
	read, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	check(t, err)
	_, err = experimentProjectionRevision(ctx, read, r1.ID)
	check(t, err)
	check(t, read.Commit())
	t.Logf("PROJECTION_REVISION_EXPERIMENT_PASS tables=%d local_release=true rollback=true old_new_owner=true derived_no_invalidation=true end_relation=true source_global_fallback=true", tables)
}
