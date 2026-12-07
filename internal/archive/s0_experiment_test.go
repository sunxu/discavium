package archive

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

// 仅观测固定基线；发现缺口时记录真实结果，不修改生产代码。
func TestS0ExperimentQuery(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	var sqlite string
	check(t, s.db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&sqlite))
	for _, v := range []struct{ original, query string }{
		{"福禄寿", "福"}, {"福禄寿", "禄寿"}, {"Édith", "édith"},
		{"Café", "Cafe\u0301"}, {"ＡＢＣ", "abc"},
	} {
		var hit int
		check(t, s.db.QueryRowContext(ctx, "SELECT instr(lower(?),lower(?))>0", v.original, v.query).Scan(&hit))
		t.Logf("S0_UNICODE sqlite=%s original=%q query=%q hit=%d", sqlite, v.original, v.query, hit)
	}
	root := t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "a.flac"), tagFixture(t, []string{"ALBUM=Shared", "ALBUMARTIST=Target", "DISCNUMBER=1", "TRACKNUMBER=1"}), 0600))
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 10)
	check(t, err)
	if len(files) != 1 { t.Fatal(files) }
	g, err := s.CreateGroup(ctx, "S0")
	check(t, err)
	check(t, s.AddMember(ctx, g.ID, files[0].OriginalFileID))
	members, err := s.Members(ctx, g.ID, 0, 10)
	check(t, err)
	sources := []TagSource{{MemberID: members[0].ID, VersionID: files[0].VersionID}}
	artist, err := s.CreateArtist(ctx, Artist{Name:"Target"})
	check(t, err)
	var target int64
	for i:=0; i<51; i++ {
		r, e := s.CreateRelease(ctx, Release{Title:"Shared"})
		check(t,e)
		target=r.ID
	}
	check(t,s.SetReleaseCredits(ctx,target,[]ArtistCredit{{ArtistID:artist.ID,CreditedName:"Target"}}))
	before:=readProjectionTestEpoch(t,s.db,target)
	_, broadErr:=s.LocalReleaseCandidates(ctx,g.ID,sources,"Shared")
	narrow,err:=s.LocalReleaseCandidates(ctx,g.ID,sources,"Target")
	check(t,err)
	var actual int64
	check(t,s.db.QueryRowContext(ctx,`SELECT r.id FROM release r WHERE r.title=? AND EXISTS(SELECT 1 FROM release_artist_credit c WHERE c.release_id=r.id AND c.artist_id=?)`,"Shared",artist.ID).Scan(&actual))
	if actual!=target { t.Fatal(actual,target) }
	if before!=readProjectionTestEpoch(t,s.db,target) { t.Fatal("只读查询改变代际") }
	t.Logf("S0_CANDIDATE broad_rejected=%t artist_only_hits=%d combination_target=%d expected=%d read_neutral=true",errors.Is(broadErr,ErrInvalidReleaseData),len(narrow.Candidates),actual,target)
}

func TestS0ExperimentOrdinary(t *testing.T) {
	ctx:=t.Context()
	root:=t.TempDir()
	raw:=tagFixture(t,[]string{"ALBUM=Album","TITLE=First","DISCNUMBER=1","TRACKNUMBER=1"})
	path:=filepath.Join(root,"one.flac")
	check(t,os.WriteFile(path,raw,0600))
	s,err:=Open(ctx,t.TempDir())
	check(t,err)
	defer s.Close()
	_,err=s.Scan(ctx,root,false)
	check(t,err)
	files,err:=s.List(ctx,0,10)
	check(t,err)
	g,err:=s.CreateGroup(ctx,"S0")
	check(t,err)
	check(t,s.AddMember(ctx,g.ID,files[0].OriginalFileID))
	m,err:=s.Members(ctx,g.ID,0,10)
	check(t,err)
	src:=TagSource{MemberID:m[0].ID,VersionID:files[0].VersionID}
	r,err:=s.CreateRelease(ctx,Release{Title:"Album"})
	check(t,err)
	one,two:=int64(1),int64(2)
	d,err:=s.CreateDisc(ctx,Disc{ReleaseID:r.ID,Number:&one})
	check(t,err)
	a,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&one})
	check(t,err)
	b,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&two})
	check(t,err)
	preview:=func() string {
		p,e:=s.LocalReleaseCandidates(ctx,g.ID,[]TagSource{src},"Album")
		check(t,e)
		if len(p.Candidates)!=1 || len(p.Candidates[0].EvidenceKey)!=64 { t.Fatal(p) }
		return p.Candidates[0].EvidenceKey
	}
	input:=ReviewedLocalMatch{RequestKey:"s0-ordinary-first-0001",ReleaseID:r.ID,EvidenceKey:preview(),Coverage:"partial",Sources:[]TagSource{src},Mappings:[]ReviewedLocalTrack{{TagSource:src,TrackID:a.ID}}}
	first,err:=s.ConfirmLocalMatch(ctx,g.ID,input)
	check(t,err)
	before:=readProjectionTestEpoch(t,s.db,r.ID)
	second:=input
	second.RequestKey="s0-ordinary-second-0001"
	second.EvidenceKey=preview()
	second.Mappings=[]ReviewedLocalTrack{{TagSource:src,TrackID:b.ID}}
	_,secondErr:=s.ConfirmLocalMatch(ctx,g.ID,second)
	var count int
	check(t,s.db.QueryRowContext(ctx,`SELECT count(*) FROM track_asset_link WHERE archive_release_link_id=? AND ended_at IS NULL`,first.LinkID).Scan(&count))
	after:=readProjectionTestEpoch(t,s.db,r.ID)
	t.Logf("S0_REPEAT accepted=%t err=%v active_links=%d generation_changed=%t",secondErr==nil,secondErr,count,after!=before)
	if secondErr!=nil && (count!=1 || after!=before) { t.Fatal("拒绝后留下写入") }
	check(t,s.EndTrackAsset(ctx,first.Mappings[0].LinkID))
	epoch:=readProjectionTestEpoch(t,s.db,r.ID)
	again,err:=s.ConfirmLocalMatch(ctx,g.ID,input)
	check(t,err)
	if again.Mappings[0].LinkID!=first.Mappings[0].LinkID || epoch!=readProjectionTestEpoch(t,s.db,r.ID) {t.Fatal("旧回执重放改变关系或代际")}
	got,err:=os.ReadFile(path)
	check(t,err)
	if !bytes.Equal(raw,got) {t.Fatal("原件改变")}
	t.Log("S0_REPLAY historical=true generation_neutral=true source_unchanged=true")
}

func TestS0ExperimentCUEOverlap(t *testing.T) {
	ctx:=t.Context()
	s,req,root,_,audio,cueData:=cueAuthorizedFixture(t,cue.EncodingUTF8)
	r,err:=s.CreateRelease(ctx,Release{Title:"S0 CUE"})
	check(t,err)
	one,two,three:=int64(1),int64(2),int64(3)
	d,err:=s.CreateDisc(ctx,Disc{ReleaseID:r.ID,Number:&one})
	check(t,err)
	req.TargetDiscID=d.ID
	a,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&one})
	check(t,err)
	b,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&two})
	check(t,err)
	c,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&three})
	check(t,err)
	p,err:=s.PreviewCUE(ctx,req)
	check(t,err)
	receipt,err:=s.ConfirmCUE(ctx,ReviewedCUE{RequestKey:"s0-cue-confirm-0001",Preview:req,Token:p.Token,Coverage:"partial",Mappings:[]CUETrackMapping{{1,a.ID}}})
	check(t,err)
	before:=readProjectionTestEpoch(t,s.db,r.ID)
	src:=TagSource{MemberID:req.Audio.MemberID,VersionID:req.Audio.VersionID}
	preview,err:=s.LocalReleaseCandidates(ctx,req.ArchiveID,[]TagSource{src},"S0 CUE")
	check(t,err)
	if len(preview.Candidates)!=1 { t.Fatal(preview) }
	_,localErr:=s.ConfirmLocalMatch(ctx,req.ArchiveID,ReviewedLocalMatch{RequestKey:"s0-cue-local-overlap-0001",ReleaseID:r.ID,EvidenceKey:preview.Candidates[0].EvidenceKey,Coverage:"partial",Sources:[]TagSource{src},Mappings:[]ReviewedLocalTrack{{TagSource:src,TrackID:b.ID}}})
	afterLocal:=readProjectionTestEpoch(t,s.db,r.ID)
	_,directErr:=s.ConfirmTrackAsset(ctx,c.ID,receipt.ArchiveReleaseLinkID,src.MemberID,src.VersionID)
	afterDirect:=readProjectionTestEpoch(t,s.db,r.ID)
	var count int
	check(t,s.db.QueryRowContext(ctx,"SELECT count(*) FROM track_asset_link WHERE archive_release_link_id=? AND ended_at IS NULL",receipt.ArchiveReleaseLinkID).Scan(&count))
	t.Logf("S0_CUE_OVERLAP local_accepted=%t local_error=%v local_generation_changed=%t direct_accepted=%t direct_error=%v direct_generation_changed=%t active_links=%d",localErr==nil,localErr,afterLocal!=before,directErr==nil,directErr,afterDirect!=afterLocal,count)
	for name,want:=range map[string][]byte{"A.flac":audio,"A.cue":cueData} {
		got,e:=os.ReadFile(filepath.Join(root,name)); check(t,e)
		if !bytes.Equal(want,got) {t.Fatal("原件改变",name)}
	}
}

func TestS0ExperimentCompositeCoverage(t *testing.T) {
	t.Run("member_revoked", func(t *testing.T) { testS0CompositeCoverage(t, true) })
	t.Run("verified_content_conflict", func(t *testing.T) { testS0CompositeCoverage(t, false) })
}

func testS0CompositeCoverage(t *testing.T, revoke bool) {
	t.Helper()
	ctx:=t.Context()
	root:=t.TempDir()
	a,err:=hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t,err)
	b:=append(bytes.Clone(a[:42]),[]byte{0x81,0,0,1,0}...)
	b[4]=0
	b=append(b,a[42:]...)
	raw:=[]byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")
	original:=map[string][]byte{"A.flac":a,"B.flac":b,"album.cue":raw}
	for name,content:=range original {check(t,os.WriteFile(filepath.Join(root,name),content,0600))}
	s,err:=Open(ctx,t.TempDir())
	check(t,err)
	defer s.Close()
	_,err=s.Scan(ctx,root,false)
	check(t,err)
	files,err:=s.List(ctx,0,100)
	check(t,err)
	g,err:=s.CreateGroup(ctx,"S0 composite")
	check(t,err)
	for _,f:=range files {check(t,s.AddMember(ctx,g.ID,f.OriginalFileID))}
	members,err:=s.Members(ctx,g.ID,0,100)
	check(t,err)
	bind:=map[string]CUEBinding{}
	for _,f:=range files {for _,m:=range members {if m.OriginalFileID==f.OriginalFileID {bind[f.Path]=CUEBinding{m.ID,f.ID,f.VersionID}}}}
	r,err:=s.CreateRelease(ctx,Release{Title:"S0 composite"})
	check(t,err)
	d,err:=s.CreateDisc(ctx,Disc{ReleaseID:r.ID})
	check(t,err)
	n:=int64(1)
	track,err:=s.CreateReleaseTrack(ctx,ReleaseTrack{DiscID:d.ID,Number:&n})
	check(t,err)
	req:=CUEPreviewRequest{ArchiveID:g.ID,TargetDiscID:d.ID,CUE:bind["album.cue"],Audio:bind["A.flac"],AdditionalAudio:[]CUEBinding{bind["B.flac"]},Mode:cue.AppendGap}
	p,err:=s.PreviewCUE(ctx,req)
	check(t,err)
	receipt,err:=s.ConfirmCUE(ctx,ReviewedCUE{RequestKey:"s0-composite-confirm-0001",Preview:req,Token:p.Token,Coverage:"partial",Mappings:[]CUETrackMapping{{1,track.ID}}})
	check(t,err)
	if len(receipt.Mappings)!=1 || len(receipt.Mappings[0].AdditionalLinkIDs)!=1 { t.Fatal(receipt) }
	zero:=int64(0)
	_,err=s.SetArchiveCollection(ctx,g.ID,CollectionUpdate{SourceKind:"rip",CollectionState:"held",ExpectedRevision:&zero})
	check(t,err)
	before,err:=s.ReleaseCollection(ctx,r.ID)
	check(t,err)
	if before.CoveredKnownTracks!=1 || before.HeldArchives!=1 { t.Fatal(before) }
	epoch:=readProjectionTestEpoch(t,s.db,r.ID)
	singleErr:=s.EndTrackAsset(ctx,receipt.Mappings[0].AdditionalLinkIDs[0])
	if !errors.Is(singleErr,ErrReleaseConflict) || epoch!=readProjectionTestEpoch(t,s.db,r.ID) {t.Fatal("单个复合成员解除保护",singleErr)}
	reason:="member_revoked"
	if revoke {
		// 合法业务操作撤销档案成员，而非手工伪造数据库状态。
		check(t,s.EndMember(ctx,g.ID,bind["B.flac"].MemberID))
	} else {
		reason="verified_content_conflict"
		binding:=bind["B.flac"]
		baseline,e:=s.VerifyFile(ctx,binding.LocationID)
		check(t,e)
		if baseline.Outcome!="baseline" {t.Fatal(baseline)}
		epoch=readProjectionTestEpoch(t,s.db,r.ID)
		path:=filepath.Join(root,"B.flac")
		st,e:=os.Stat(path)
		check(t,e)
		changed:=bytes.Clone(b)
		changed[len(changed)-1]^=1
		// 隔离合成样本模拟外部程序改写；保持相同大小和 mtime，验证真实内容冲突。
		check(t,os.WriteFile(path,changed,0600))
		check(t,os.Chtimes(path,st.ModTime(),st.ModTime()))
		conflict,e:=s.VerifyFile(ctx,binding.LocationID)
		if !errors.Is(e,ErrContentConflict) || conflict.Outcome!="conflict" {t.Fatal("未得到真实冲突",conflict,e)}
		var observedConflict bool
		check(t,s.db.QueryRowContext(ctx,"SELECT "+versionConflicted("?"),binding.VersionID).Scan(&observedConflict))
		if !observedConflict {t.Fatal("冲突未记录")}
		// 恢复测试夹具字节；不伪造业务证据，也不自动撤销冲突。
		check(t,os.WriteFile(path,b,0600))
		check(t,os.Chtimes(path,st.ModTime(),st.ModTime()))
		t.Logf("S0_VERIFIED_CONFLICT actual=true version=%d same_size=true restored_mtime=true",binding.VersionID)
	}
	after,err:=s.ReleaseCollection(ctx,r.ID)
	check(t,err)
	next:=readProjectionTestEpoch(t,s.db,r.ID)
	t.Logf("S0_COMPOSITE reason=%s before=%d after=%d held_before=%d held_after=%d single_end_rejected=true generation_changed=%t",reason,before.CoveredKnownTracks,after.CoveredKnownTracks,before.HeldArchives,after.HeldArchives,next!=epoch)
	if after.HeldArchives!=1 || next==epoch {t.Fatal("收藏事实或代际错误",after)}
	for name,want:=range original {got,e:=os.ReadFile(filepath.Join(root,name));check(t,e);if !bytes.Equal(want,got){t.Fatal("原件改变",name)}}
	t.Log("S0_COMPOSITE_SOURCE unchanged=true")
}
