package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

// 隔离组装契约，不替代生产现场及发布前核查。
func assembleProjectionProbe(s *Store, releases []int64, records map[int64][]projectionRecord, maxTracks int) (*VirtualSnapshot, error) {
	ids, err := normalizeVirtualReleases(releases, MaxVirtualSnapshotReleases)
	if err != nil { return nil, err }
	if maxTracks <= 0 || maxTracks > MaxVirtualSnapshotTracks || len(ids) != len(records) { return nil, ErrInvalidReleaseData }
	v := &VirtualSnapshot{store:s, releaseIDs:ids,maxTracks:maxTracks,states:make([]virtualSnapshotState,0),files:make([]VirtualFile,0),issues:make([]VirtualIssue,0),entries:make(map[string]frozenVirtualTrack),resources:newVirtualResources(s.virtualConfig)}
	seen:=make(map[int64]bool)
	var cursor int64
	for _,id:=range ids {
		rows,ok:=records[id];if !ok {return nil,ErrReleaseConflict}
		for i,r:=range rows {
			if err:=validateProjectionRecord(r);err!=nil||seen[r.state.TrackID]||(i>0&&rows[i-1].state.TrackID>=r.state.TrackID){return nil,ErrReleaseConflict}
			seen[r.state.TrackID]=true
			cursor=max(cursor,r.state.TrackID)
			v.stats.Tracks++
			if v.stats.Tracks>maxTracks{return nil,ErrInvalidReleaseData}
		}
	}
	for _,id:=range ids {
		for _,r:=range records[id]{
			v.states=append(v.states,r.state)
			if r.issue!="" {v.issues=append(v.issues,VirtualIssue{TrackID:r.state.TrackID,Reason:r.issue});continue}
			for _,f:=range []*frozenVirtualTrack{r.normal,r.hidden}{
				if f==nil{continue}
				entry:=*f
				entry.file.CursorID=0
				if f==r.hidden{
					if v.stats.Tracks>=maxTracks||cursor>=1<<53-1{return nil,ErrInvalidReleaseData}
					cursor++;v.stats.Tracks++;entry.file.CursorID=cursor
				}
				if _,exists:=v.entries[entry.file.Path];exists{return nil,ErrReleaseConflict}
				v.entries[entry.file.Path]=entry;v.files=append(v.files,entry.file);v.stats.Reused++
			}
		}
	}
	v.stats.Ready,v.stats.Unavailable=len(v.files),len(v.issues)
	slices.SortFunc(v.files,func(a,b VirtualFile)int{return strings.Compare(a.Path,b.Path)})
	v.buildPageIndexes()
	raw,err:=json.Marshal(struct{Releases []int64;Files []VirtualFile;Issues []VirtualIssue}{ids,v.files,v.issues})
	if err!=nil{return nil,err}
	sum:=sha256.Sum256(raw);v.id=hex.EncodeToString(sum[:]);return v,nil
}

func TestProjectionAssemblyProbe(t *testing.T){
	ctx:=t.Context()
	s,req,root,_,_,_:=cueAuthorizedFixtureText(t,cue.EncodingUTF8,"FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\nTRACK 02 AUDIO\nINDEX 01 00:00:02\n")
	defer s.Close()
	sourceHash:=func()map[string][32]byte{
		out:=map[string][32]byte{}
		entries,err:=os.ReadDir(root);check(t,err)
		for _,e:=range entries{if !e.IsDir(){raw,err:=os.ReadFile(filepath.Join(root,e.Name()));check(t,err);out[e.Name()]=sha256.Sum256(raw)}}
		return out
	}
	before:=sourceHash()
	r1,err:=s.CreateRelease(ctx,Release{Title:"隐藏轨"});check(t,err)
	r2,err:=s.CreateRelease(ctx,Release{Title:"缺失来源"});check(t,err)
	r3,err:=s.CreateRelease(ctx,Release{Title:"空发行"});check(t,err)
	d1,err:=s.CreateDisc(ctx,Disc{ReleaseID:r1.ID});check(t,err)
	d2,err:=s.CreateDisc(ctx,Disc{ReleaseID:r2.ID});check(t,err)
	n:=int64(1)
	tr,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d1.ID,Number:&n});check(t,err)
	_,err=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d2.ID,Number:&n});check(t,err)
	n2:=int64(2)
	_,err=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d1.ID,Number:&n2});check(t,err)
	req.TargetDiscID,req.Mode,req.ShowShortHTOA=d1.ID,cue.AppendGap,true
	p,err:=s.PreviewCUE(ctx,req);check(t,err)
	_,err=s.ConfirmCUE(ctx,ReviewedCUE{RequestKey:"projection-assembly-probe-0001",Preview:req,Token:p.Token,Coverage:"partial",Mappings:[]CUETrackMapping{{1,tr.ID}}});check(t,err)
	ids:=[]int64{r1.ID,r2.ID,r3.ID}
	full,err:=s.PrepareVirtualSnapshot(ctx,ids);check(t,err)
	if full.Stats().Tracks!=4||full.Stats().Ready!=2||full.Stats().Unavailable!=2{t.Fatal("夹具状态",full.Stats())}
	records:=make(map[int64][]projectionRecord)
	for _,id:=range ids{
		g,err:=readProjectionGeneration(ctx,s.db,id);check(t,err)
		v,err:=s.PrepareVirtualSnapshot(ctx,[]int64{id});check(t,err)
		rr,err:=snapshotProjectionRecords(v);check(t,err)
		check(t,s.replaceReleaseProjection(ctx,id,g,rr))
		got,hit,err:=s.loadReleaseProjection(ctx,id);check(t,err);if !hit{t.Fatal("持久记录未命中",id)};records[id]=got
	}
	assembled,err:=assembleProjectionProbe(s,[]int64{r3.ID,r1.ID,r2.ID},records,MaxVirtualSnapshotTracks);check(t,err)
	if assembled.ID()!=full.ID()||!reflect.DeepEqual(assembled.states,full.states)||!reflect.DeepEqual(assembled.files,full.files)||!reflect.DeepEqual(assembled.issues,full.issues)||!reflect.DeepEqual(assembled.entries,full.entries)||!reflect.DeepEqual(assembled.FilesPage(0,20),full.FilesPage(0,20))||!reflect.DeepEqual(assembled.IssuesPage(0,20),full.IssuesPage(0,20)){t.Fatal("组装不等价")}
	check(t,assembled.Validate(ctx))
	for _,f:=range full.files{
		read:=func(v *VirtualSnapshot)[]byte{handle,err:=v.Open(ctx,f.Path);check(t,err);b,err:=io.ReadAll(io.NewSectionReader(handle,0,handle.Size()));check(t,handle.Close());check(t,err);return b}
		if !bytes.Equal(read(full),read(assembled)){t.Fatal("音频字节变化")}
	}
	if _,err:=assembleProjectionProbe(s,ids,records,3);err==nil{t.Fatal("HTOA未计入全局容量")}
	delete(records,r3.ID)
	if _,err:=assembleProjectionProbe(s,ids,records,MaxVirtualSnapshotTracks);err==nil{t.Fatal("空发行缺失未拒绝")}
	if !reflect.DeepEqual(before,sourceHash()){t.Fatal("原件变化")}
	t.Log("PROJECTION_ASSEMBLY_PROBE_PASS releases=3 tracks=4 files=2 issues=2 exact_id=true exact_bytes=true cursor_global=true empty=true capacity=true old_validate=true originals=true")
}
