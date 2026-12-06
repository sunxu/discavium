package archive

import (
	"context"
	"database/sql"
	_ "embed"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

//go:embed experiment_projection_epoch.sql
var experimentProjectionSQL string

type experimentEpoch struct{ global, release int64 }

type experimentEpochReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func experimentReadEpoch(t *testing.T, db experimentEpochReader, id int64) (out experimentEpoch) {
	t.Helper()
	check(t, db.QueryRowContext(t.Context(), "SELECT generation,coalesce((SELECT generation FROM experiment_projection_release WHERE release_id=?),0) FROM experiment_projection_epoch WHERE singleton=1", id).Scan(&out.global,&out.release))
	return
}

func TestExperimentProjectionEpoch(t *testing.T) {
	ctx := t.Context()
	s, req, _, _, _, _ := cueAuthorizedFixture(t, cue.EncodingUTF8)
	// REPLACE 的隐式删除必须触发旧行失效。生产配置尚未改变。
	_, err := s.db.ExecContext(ctx,"PRAGMA recursive_triggers=ON")
	check(t,err)
	var recursive int
	check(t,s.db.QueryRowContext(ctx,"PRAGMA recursive_triggers").Scan(&recursive))
	if recursive!=1 {t.Fatal("recursive triggers not enabled")}
	tables := map[string]string{}
	for _, name := range strings.Fields("storage_location original_file content_version file_location scan_run location_binding archive archive_member file_verification file_move storage_rebind artist release_group recording archive_release_link audio_asset track_asset_link track_recording_link tag_import tag_import_source cover_image metadata_batch metadata_batch_item metadata_batch_parent archive_collection_change archive_creation local_match_confirmation musicbrainz_import musicbrainz_created_identity musicbrainz_field_adoption musicbrainz_release_binding metadata_release_batch metadata_release_batch_member cue_confirmation cue_confirmation_track") { tables[name]="global" }
	for _, name := range strings.Fields("release disc release_track release_group_change release_artist_credit track_artist_credit metadata_change metadata_mode_change cover_change") { tables[name]="release" }
	for _, name := range strings.Fields("schema_migrations virtual_track_attribute virtual_mount_reservation") { tables[name]="excluded" }
	rows,err:=s.db.QueryContext(ctx,"SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")
	check(t,err)
	count:=0
	for rows.Next(){var name string;check(t,rows.Scan(&name));if tables[name]==""{t.Fatal("未分类表",name)};count++}
	check(t,rows.Err())
	check(t,rows.Close())
	if count!=len(tables){t.Fatal("分类与实际Schema不一致",count,len(tables))}
	_,err=s.db.ExecContext(ctx,experimentProjectionSQL)
	check(t,err)
	for name,kind:=range tables {
		var n int
		check(t,s.db.QueryRowContext(ctx,"SELECT count(*) FROM sqlite_master WHERE type='trigger' AND tbl_name=? AND name LIKE 'experiment_projection_%'",name).Scan(&n))
		if kind=="excluded" && n!=0 || kind!="excluded" && n!=3 {t.Fatal("触发器覆盖缺口",name,kind,n)}
	}
	exec:=func(q string,args ...any) int64 {t.Helper();r,e:=s.db.ExecContext(ctx,q,args...);check(t,e);id,e:=r.LastInsertId();check(t,e);return id}
	a:=exec("INSERT INTO release(title) VALUES('A')")
	b:=exec("INSERT INTO release(title) VALUES('B')")
	c:=exec("INSERT INTO release(title) VALUES('C')")
	da:=exec("INSERT INTO disc(release_id,number) VALUES(?,1)",a)
	db:=exec("INSERT INTO disc(release_id,number) VALUES(?,1)",b)
	ta:=exec("INSERT INTO release_track(disc_id,number,title) VALUES(?,1,'track')",da)
	ea,eb,ec:=experimentReadEpoch(t,s.db,a),experimentReadEpoch(t,s.db,b),experimentReadEpoch(t,s.db,c)
	exec("UPDATE release_track SET title='changed' WHERE id=?",ta)
	na:=experimentReadEpoch(t,s.db,a)
	if na.global!=ea.global||na.release<=ea.release||experimentReadEpoch(t,s.db,b)!=eb||experimentReadEpoch(t,s.db,c)!=ec{t.Fatal("单发行失效不正确")}
	ea=na
	tx,err:=s.db.BeginTx(ctx,nil)
	check(t,err)
	_,err=tx.ExecContext(ctx,"UPDATE release_track SET disc_id=? WHERE id=?",db,ta)
	check(t,err)
	if experimentReadEpoch(t,tx,a).release<=ea.release||experimentReadEpoch(t,tx,b).release<=eb.release{t.Fatal("跨发行归属未失效")}
	check(t,tx.Rollback())
	if experimentReadEpoch(t,s.db,a)!=ea||experimentReadEpoch(t,s.db,b)!=eb{t.Fatal("回滚泄漏失效")}
	exec("UPDATE release_track SET disc_id=? WHERE id=?",db,ta)
	if experimentReadEpoch(t,s.db,a).release<=ea.release||experimentReadEpoch(t,s.db,b).release<=eb.release||experimentReadEpoch(t,s.db,c)!=ec{t.Fatal("跨发行失效错误")}
	// 直接修改模式/封面选择、署名及历史均应归属于曲目实际发行。
	eb=experimentReadEpoch(t,s.db,b)
	exec("INSERT INTO metadata_mode_change(track_id,field,previous_mode,mode,changed_at) VALUES(?,'title','default','cleared','now')",ta)
	if experimentReadEpoch(t,s.db,b).release<=eb.release||experimentReadEpoch(t,s.db,c)!=ec{t.Fatal("模式失效错误")}
	eb=experimentReadEpoch(t,s.db,b)
	exec("INSERT INTO cover_change(track_id,mode,changed_at) VALUES(?,'cleared','now')",ta)
	if experimentReadEpoch(t,s.db,b).release<=eb.release||experimentReadEpoch(t,s.db,c)!=ec{t.Fatal("封面失效错误")}
	artist:=exec("INSERT INTO artist(name) VALUES('artist')")
	ec=experimentReadEpoch(t,s.db,c)
	eb=experimentReadEpoch(t,s.db,b)
	exec("INSERT INTO track_artist_credit(track_id,artist_id,position,credited_name,join_phrase,confirmed_at) VALUES(?,?,1,'artist','','now')",ta,artist)
	if experimentReadEpoch(t,s.db,b).release<=eb.release||experimentReadEpoch(t,s.db,c)!=ec{t.Fatal("署名失效错误")}
	// REPLACE 会隐式删除旧行。即使新旧作用域不同，也不能漏掉旧发行。
	ea,eb,ec=experimentReadEpoch(t,s.db,a),experimentReadEpoch(t,s.db,b),experimentReadEpoch(t,s.db,c)
	exec("INSERT OR REPLACE INTO release_track(id,disc_id,number,title) VALUES(1000000,?,2,'replacement')",da)
	ea,eb,ec=experimentReadEpoch(t,s.db,a),experimentReadEpoch(t,s.db,b),experimentReadEpoch(t,s.db,c)
	exec("INSERT OR REPLACE INTO release_track(id,disc_id,number,title) VALUES(1000000,?,2,'replacement moved')",db)
	if experimentReadEpoch(t,s.db,a).release<=ea.release||experimentReadEpoch(t,s.db,b).release<=eb.release||experimentReadEpoch(t,s.db,c)!=ec{t.Fatal("REPLACE失效错误")}
	ea,eb=experimentReadEpoch(t,s.db,a),experimentReadEpoch(t,s.db,b)
	exec("INSERT INTO virtual_mount_reservation(singleton,path,token,base_key,absent) VALUES(1,'test','token','key',1)")
	exec("DELETE FROM virtual_mount_reservation")
	exec("INSERT INTO virtual_track_attribute(track_id,content_version_id,dependency_hash,header_size,virtual_size,frame_offset,frame_bytes) VALUES(?,?,?,42,43,42,1)",ta,req.Audio.VersionID,strings.Repeat("a",64))
	exec("DELETE FROM virtual_track_attribute WHERE track_id=?",ta)
	if experimentReadEpoch(t,s.db,a)!=ea||experimentReadEpoch(t,s.db,b)!=eb{t.Fatal("派生写或挂载预留改变业务代际")}
	check(t,s.EndMember(ctx,req.ArchiveID,req.Audio.MemberID))
	if experimentReadEpoch(t,s.db,a).global<=ea.global||experimentReadEpoch(t,s.db,b).global<=eb.global{t.Fatal("撤销来源未全局失效")}
	// 派生写入必须对原读取代际做条件提交：模拟旧计算与新业务写竞争。
	stale:=experimentReadEpoch(t,s.db,a)
	exec("UPDATE release SET title='new title' WHERE id=?",a)
	_,err=s.db.ExecContext(ctx,"CREATE TABLE experiment_projection_payload(id INTEGER PRIMARY KEY, payload TEXT)")
	check(t,err)
	res,err:=s.db.ExecContext(ctx,"INSERT INTO experiment_projection_payload SELECT ?, 'stale' WHERE (SELECT generation FROM experiment_projection_epoch)=? AND coalesce((SELECT generation FROM experiment_projection_release WHERE release_id=?),0)=?",a,stale.global,a,stale.release)
	check(t,err)
	n,err:=res.RowsAffected();check(t,err)
	if n!=0{t.Fatal("陈旧计算提交成功")}
	current:=experimentReadEpoch(t,s.db,a)
	res,err=s.db.ExecContext(ctx,"INSERT INTO experiment_projection_payload SELECT ?, 'current' WHERE (SELECT generation FROM experiment_projection_epoch)=? AND coalesce((SELECT generation FROM experiment_projection_release WHERE release_id=?),0)=?",a,current.global,a,current.release)
	check(t,err);n,err=res.RowsAffected();check(t,err)
	if n!=1{t.Fatal("当前投影未提交")}
	t.Logf("PROJECTION_EPOCH_EXPERIMENT_PASS tables=%d scoped=%d global=%d excluded=%d rollback=true old_new_release=true replace=true revoked=true derived_write_neutral=true stale_commit_rejected=true",count,9,35,3)
}
