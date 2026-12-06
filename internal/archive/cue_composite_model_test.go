package archive

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

// 只验证持久分组、旧入口保护及恢复；复合确认和输出尚未开放。
func TestCUECompositeRelationModel(t *testing.T) {
	ctx := t.Context()
	s, req, root, data, a, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	r, err := s.CreateRelease(ctx, Release{Title: "复合关系模型"})
	check(t, err)
	d, err := s.CreateDisc(ctx, Disc{ReleaseID: r.ID})
	check(t, err)
	req.TargetDiscID = d.ID
	n := int64(1)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	p, err := s.PreviewCUE(ctx, req)
	check(t, err)
	input := ReviewedCUE{RequestKey: "cue-group-model-0001", Preview: req, Token: p.Token, Coverage: "partial", Mappings: []CUETrackMapping{{1, track.ID}}}
	receipt, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	first := receipt.Mappings[0].LinkID
	// 构造含真实既有确认的精确 Schema32 表形状，验证正常升级重放。
	// 先移除34/35号迁移的触发器及派生投影表，保证旧Schema32夹具真实。
	// 仅修改此隔离测试库，不改任何历史迁移文件。
	rows, err := s.db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='trigger' AND name GLOB 'virtual_projection_*'")
	check(t, err)
	var triggers []string
	for rows.Next() {
		var name string
		check(t, rows.Scan(&name))
		triggers = append(triggers, name)
	}
	check(t, rows.Err())
	check(t, rows.Close())
	for _, name := range triggers {
		_, err = s.db.ExecContext(ctx, "DROP TRIGGER \""+strings.ReplaceAll(name, "\"", "\"\"")+"\"")
		check(t, err)
	}
	_, err = s.db.ExecContext(ctx, "DROP TABLE virtual_projection_record; DROP TABLE virtual_projection_manifest; DROP TABLE virtual_projection_release; DROP TABLE virtual_projection_epoch;")
	check(t, err)
	_, err = s.db.ExecContext(ctx, `CREATE TABLE cue_confirmation_track_v32 (
 track_asset_link_id INTEGER PRIMARY KEY REFERENCES track_asset_link(id),
 confirmation_id INTEGER NOT NULL REFERENCES cue_confirmation(id),
 cue_track_number INTEGER NOT NULL CHECK(cue_track_number>0 AND cue_track_number<=99),
 UNIQUE(confirmation_id,cue_track_number));
 INSERT INTO cue_confirmation_track_v32 SELECT track_asset_link_id,confirmation_id,cue_track_number FROM cue_confirmation_track;
 DROP TABLE cue_confirmation_track;
 ALTER TABLE cue_confirmation_track_v32 RENAME TO cue_confirmation_track;
 DELETE FROM schema_migrations WHERE version>=33;`)
	check(t, err)
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	defer s.Close()
	old, err := s.ConfirmCUE(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(old, receipt) {
		t.Fatal("升级改变历史收据")
	}
	var confirmation int64
	var pos int
	check(t, s.db.QueryRowContext(ctx, "SELECT confirmation_id,physical_position FROM cue_confirmation_track WHERE track_asset_link_id=?", first).Scan(&confirmation, &pos))
	if pos != 0 {
		t.Fatal("旧单区间位置变化")
	}
	// 另一个真实物理文件（不同内容版本），仅在测试事务构造第二组员。
	b := append(bytes.Clone(a[:42]), []byte{0x81, 0, 0, 1, 0}...)
	b[4] = 0
	b = append(b, a[42:]...)
	check(t, os.WriteFile(filepath.Join(root, "B.flac"), b, 0600))
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	var binding CUEBinding
	for _, f := range files {
		if f.Path == "B.flac" {
			check(t, s.AddMember(ctx, req.ArchiveID, f.OriginalFileID))
			members, err := s.Members(ctx, req.ArchiveID, 0, 100)
			check(t, err)
			for _, m := range members {
				if m.OriginalFileID == f.OriginalFileID {
					binding = CUEBinding{m.ID, f.ID, f.VersionID}
				}
			}
		}
	}
	if binding.MemberID == 0 || binding.VersionID == req.Audio.VersionID {
		t.Fatal("第二物理源不符")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	check(t, err)
	second, err := confirmTrackAssetRangeTx(ctx, tx, track.ID, receipt.ArchiveReleaseLinkID, binding.MemberID, binding.VersionID, &assetSampleRange{0, 588})
	check(t, err)
	if _, err := tx.ExecContext(ctx, "INSERT INTO cue_confirmation_track(track_asset_link_id,confirmation_id,cue_track_number,physical_position) VALUES(?,?,1,0)", second, confirmation); err == nil {
		t.Fatal("重复组内位置被接受")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO cue_confirmation_track(track_asset_link_id,confirmation_id,cue_track_number,physical_position) VALUES(?,?,1,1)", second, confirmation)
	check(t, err)
	check(t, tx.Commit())
	for _, id := range []int64{first, second} {
		if err := s.EndTrackAsset(ctx, id); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("旧入口可拆散复合组", id, err)
		}
	}
	var active int
	check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM track_asset_link WHERE track_id=? AND ended_at IS NULL", track.ID).Scan(&active))
	if active != 2 {
		t.Fatal("发生半组解除", active)
	}
	n = 3
	other, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: d.ID, Number: &n})
	check(t, err)
	if _, err := s.ConfirmTrackAsset(ctx, other.ID, receipt.ArchiveReleaseLinkID, binding.MemberID, binding.VersionID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧全轨入口未保护第二组员", err)
	}
	// 未实现复合读取之前，仍必须拒绝歧义，不能挑任一物理源播放。
	if _, err := s.OpenVirtualTrack(ctx, track.ID); !errors.Is(err, ErrVirtualSourceAmbiguous) {
		t.Fatal("未开放复合读取却返回音频", err)
	}
	// 解除某个档案成员可使有效候选只剩一个，但不得静默播放半首。
	check(t, s.EndMember(ctx, req.ArchiveID, binding.MemberID))
	if _, err := s.OpenVirtualTrack(ctx, track.ID); !errors.Is(err, ErrVirtualSourceAmbiguous) {
		t.Fatal("来源失效后错误降级为单源", err)
	}
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	if manifest.SchemaVersion != len(schemaMigrations()) {
		t.Fatal("备份 schema", manifest.SchemaVersion)
	}
	verified, err := VerifyBackup(ctx, dir)
	check(t, err)
	if verified != manifest {
		t.Fatal("备份清单变化")
	}
	restored, err := RestoreBackup(ctx, dir, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, restored)
	check(t, err)
	defer rs.Close()
	check(t, rs.db.QueryRowContext(ctx, "SELECT count(*) FROM cue_confirmation_track WHERE confirmation_id=? AND cue_track_number=1", confirmation).Scan(&active))
	if active != 2 {
		t.Fatal("恢复组员丢失")
	}
	check(t, rs.db.QueryRowContext(ctx, "SELECT physical_position FROM cue_confirmation_track WHERE track_asset_link_id=?", second).Scan(&pos))
	if pos != 1 {
		t.Fatal("恢复物理区间次序变化")
	}
	if err := rs.EndTrackAsset(ctx, second); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("恢复后解除保护丢失", err)
	}
	if err := rs.EndTrackAsset(ctx, -1); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal(err)
	}
	if err := rs.EndTrackAsset(ctx, 999999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{"A.flac": a, "B.flac": b} {
		got, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatal("原件变化", name)
		}
	}
	t.Log("CUE_COMPOSITE_MODEL_PASS schema32_upgrade=true old_receipt=true group_order=true duplicate_position_rejected=true partial_end_rejected=true legacy_full_rejected=true read_closed=true partial_source_rejected=true backup_restore=true source_unchanged=true")
}
