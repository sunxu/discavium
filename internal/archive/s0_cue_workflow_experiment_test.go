package archive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunxu/discavium/internal/cue"
)

// 复用原有授权 CUE 夹具；没有任何发行版、碟片或正式曲目。
func TestS0ExperimentCUENoTarget(t *testing.T) {
	ctx := t.Context()
	const sheet = "TITLE \"Album S0\"\nPERFORMER \"Artist S0\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n"
	s, req, root, _, audio, cueData := cueAuthorizedFixtureText(t, cue.EncodingUTF8, sheet)
	type counts struct { releases, discs, tracks, archiveLinks, assetLinks, receipts int }
	readCounts := func() (out counts) {
		t.Helper()
		check(t,s.db.QueryRowContext(ctx,`SELECT (SELECT count(*) FROM release),
(SELECT count(*) FROM disc),(SELECT count(*) FROM release_track),
(SELECT count(*) FROM archive_release_link),(SELECT count(*) FROM track_asset_link),
(SELECT count(*) FROM cue_confirmation)`).Scan(&out.releases,&out.discs,&out.tracks,&out.archiveLinks,&out.assetLinks,&out.receipts))
		return
	}
	if before:=readCounts(); before!=(counts{}) { t.Fatal("夹具已有业务目标",before) }
	epoch:=readProjectionTestEpoch(t,s.db,0)
	decoded, enc, err := cue.DecodeText(cueData, cue.EncodingUTF8)
	check(t,err)
	if decoded!=sheet || !strings.Contains(decoded,"TITLE \"First\"") { t.Fatal("独立文本解码错误") }
	withoutAudio:=req
	withoutAudio.Audio=CUEBinding{}
	_,unboundErr:=s.PreviewCUE(ctx,withoutAudio)
	p,err:=s.PreviewCUE(ctx,req)
	check(t,err)
	if p.Target!=nil || len(p.Tracks)!=2 || p.Tracks[0].Samples!=588 || p.Tracks[1].Samples!=1176 || len(p.Token)!=64 {t.Fatal("无正式目标的真实采样预览错误",p)}
	// 旧确认接口仍必须绑定明确的目标；无目标令牌不授权创建实体。
	_,confirmErr:=s.ConfirmCUE(ctx,ReviewedCUE{RequestKey:"s0-cue-no-target-confirm-0001",Preview:req,Token:p.Token,Coverage:"partial",Mappings:[]CUETrackMapping{{1,1}}})
	if !errors.Is(confirmErr,ErrInvalidReleaseData) {t.Fatal("无目标正式确认未拒绝",confirmErr)}
	if readCounts()!=(counts{}) || readProjectionTestEpoch(t,s.db,0)!=epoch {t.Fatal("预览或无目标拒绝产生写入")}
	for name,want:=range map[string][]byte{"A.flac":audio,"A.cue":cueData}{
		got,e:=os.ReadFile(filepath.Join(root,name))
		check(t,e)
		if !bytes.Equal(want,got){t.Fatal("原件变化",name)}
	}
	t.Logf("S0_CUE_WORKFLOW decode_without_audio=true encoding=%s preview_without_target=true preview_without_audio_rejected=%t error=%v tracks=%d no_target_confirm_rejected=true business_counts_zero=true generation_neutral=true source_unchanged=true",enc,unboundErr!=nil,unboundErr,len(p.Tracks))
}
