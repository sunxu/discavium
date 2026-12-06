package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

func TestCUEConfirmRanges(t *testing.T){
	ctx:=t.Context()
	s,req,root,data,audio,cueData:=cueAuthorizedFixture(t,cue.EncodingUTF16LE)
	r,err:=s.CreateRelease(ctx,Release{Title:"CUE release"});check(t,err)
	d,err:=s.CreateDisc(ctx,Disc{ReleaseID:r.ID});check(t,err)
	req.TargetDiscID=d.ID
	var tracks []ReleaseTrack
	for _,n:=range []int64{1,2}{
		title:="既有人工标题"
		tr,e:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&n,Title:&title});check(t,e)
		tracks=append(tracks,tr)
	}
	p,err:=s.PreviewCUE(ctx,req);check(t,err)
	if p.Target==nil||len(p.Target.Tracks)!=2{t.Fatal("目标结构缺失")}
	input:=ReviewedCUE{RequestKey:"cue-confirm-test-0001",Preview:req,Token:p.Token,Coverage:"partial",Mappings:[]CUETrackMapping{{1,tracks[0].ID},{2,tracks[1].ID}}}
	changed:=tracks[1]
	title:="后来修改"
	changed.Title=&title
	check(t,s.UpdateReleaseTrack(ctx,changed))
	if _,e:=s.ConfirmCUE(ctx,input);!errors.Is(e,ErrReleaseConflict){t.Fatal("陈旧目标未拒绝",e)}
	check(t,s.UpdateReleaseTrack(ctx,tracks[1]))
	// 第二项错误必须回滚已经写入的第一项及新归属。
	bad:=input
	bad.Mappings=[]CUETrackMapping{{1,tracks[0].ID},{2,tracks[1].ID+1000}}
	if _,e:=s.ConfirmCUE(ctx,bad);!errors.Is(e,ErrReleaseConflict){t.Fatal("错误映射未拒绝",e)}
	for _,table:=range []string{"audio_asset","track_asset_link","archive_release_link","cue_confirmation","cue_confirmation_track"}{
		var n int
		check(t,s.db.QueryRowContext(ctx,"SELECT count(*) FROM "+table).Scan(&n))
		if n!=0{t.Fatal("失败事务泄漏",table,n)}
	}
	out,err:=s.ConfirmCUE(ctx,input);check(t,err)
	if len(out.Mappings)!=2||out.Preview.DecodedEncoding!=cue.EncodingUTF16LE{t.Fatal("确认凭据不符",out)}
	for j,m:=range out.Mappings{
		var start,end,version int64
		check(t,s.db.QueryRowContext(ctx,`SELECT a.start_frame,a.end_frame,a.content_version_id FROM track_asset_link l JOIN audio_asset a ON a.id=l.asset_id WHERE l.id=?`,m.LinkID).Scan(&start,&end,&version))
		want:=p.Tracks[j].Spans[0]
		if start!=want.Start||end!=want.End||version!=req.Audio.VersionID{t.Fatal("资产区间不符",start,end,version)}
		tr,e:=s.ReleaseTrack(ctx,m.TrackID);check(t,e)
		if !reflect.DeepEqual(tr,tracks[j]){t.Fatal("人工字段变化",tr)}
	}
	retry,err:=s.ConfirmCUE(ctx,input);check(t,err)
	if !reflect.DeepEqual(out,retry){t.Fatal("重试凭据不符")}
	bad=input;bad.Coverage="unknown"
	if _,e:=s.ConfirmCUE(ctx,bad);!errors.Is(e,ErrReleaseConflict){t.Fatal("同键不同请求未拒绝",e)}
	check(t,s.EndTrackAsset(ctx,out.Mappings[0].LinkID))
	retry,err=s.ConfirmCUE(ctx,input);check(t,err)
	if !reflect.DeepEqual(out,retry){t.Fatal("历史重试不符")}
	var active int
	check(t,s.db.QueryRowContext(ctx,"SELECT count(*) FROM track_asset_link WHERE ended_at IS NULL").Scan(&active))
	if active!=1{t.Fatal("重试重新激活历史")}
	check(t,s.Close())
	reopened,e:=Open(ctx,data);check(t,e);defer reopened.Close()
	retry,e=reopened.ConfirmCUE(ctx,input);check(t,e)
	if !reflect.DeepEqual(out,retry){t.Fatal("重启凭据不符")}
	for _,f:=range []struct{name string;b []byte}{{"A.flac",audio},{"A.cue",cueData}}{
		b,e:=os.ReadFile(filepath.Join(root,f.name));check(t,e)
		if !bytes.Equal(b,f.b){t.Fatal("原件变化",f.name)}
	}
	t.Log("CUE_CONFIRM_RANGES_PASS tracks=2 exact_ranges=true stale_target=true rollback=true idempotent=true history=true restart=true metadata_unchanged=true source_unchanged=true")
}
