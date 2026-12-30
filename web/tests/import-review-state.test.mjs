import {test} from "node:test";
import {cueCreditGroups,applyCUECreditBatch,cueCreditExclusions,restoreCUECreditExclusions,captureCUEExternalExclusions,restoreCUEExternalExclusions} from "../src/import-review-state.ts";
import {externalStrongMappings,externalStrongSelection,externalManualCandidates} from "../src/cue-external-suggestions.ts";
import {cueQueryDefaults,resolveCUEQuery} from "../src/cue-external-query.ts";
import assert from "node:assert/strict";
import {createReviewRows,memberDirectories,locationSummary,visibleRows,visibleFocus,selectRows,changeMembers,acceptEvidence,freezeSelection,freezeCurrentSelection,approveChoice,mergeRows,splitRow,addReviewedMember,confirmable,effectiveReviewStatus,reviewStatusText,reopenMusicBrainzReview,reopenCUEReview,reopenNewReview,toggleDeferred,batchTargetConflicts,hasReviewWork,reopenRejectedReview,mergeCUEBlocks,replaceCUEBlock,reviewedDisplay,acceptCUEInspection} from "../src/import-review-state.ts";
const file=(id)=>({location_id:id,original_file_id:id,version_id:id,relative_path:id+".flac",storage_id:1,size:10,format:"flac",parse_state:"metadata_parsed",observation_state:"observed_unverified"});
const evidence=(f)=>({file:f,fields:null,disc:{raw:{values:[],state:"missing"},number:null,total:null},track:{raw:{values:[],state:"missing"},number:null,total:null},duplicate_position:false,tag_state:"parsed"});
const rows=()=>createReviewRows([1,2,3].map(i=>({name:"Album "+i,storage_id:1,directory:"dir",members:[file(i)],reasons:[]})));
test("focus and filter never alter selection; no match clears focus",()=>{
  const original=rows().map(r=>({...r,evidence:[evidence(r.members[0])],status:"resource"}));
  const selected=selectRows(original,new Set([original[0].id,original[2].id]),true);
  const visible=visibleRows(selected,"Album 2","all");
  assert.equal(visibleFocus(visible,selected[0].id),selected[1].id);
  assert.equal(visibleFocus([] ,selected[0].id),undefined);
  assert.equal(selected.filter(r=>r.selected).length,2);
});
test("member change revokes readiness, rejects stale evidence",()=>{
  let r=rows()[0];r=acceptEvidence(r,r.revision,[evidence(r.members[0])]);
  r={...r,status:"resource",selected:true};
  const next=changeMembers(r,[file(9)]);
  assert.equal(next.status,"review");assert.equal(next.selected,false);
  assert.equal(acceptEvidence(next,r.revision,r.evidence),next);
  assert.throws(()=>acceptEvidence(next,next.revision,r.evidence));
});
test("only explicitly ready rows are selected; duplicate original cannot freeze",()=>{
  const original=rows();
  assert.equal(selectRows(original,new Set([original[0].id]),true)[0].selected,false);
  const r={...original[0],evidence:[evidence(original[0].members[0])],status:"resource",selected:true};
  const frozen=freezeSelection([r,...original.slice(1)]);
  assert.equal(frozen.length,1);assert.equal(frozen[0].payload.sources[0].original_file_id,1);
  assert.equal(frozen[0].payload.local_match,undefined);
  assert.throws(()=>freezeSelection([r,{...r,id:"another"}]));
  assert.throws(()=>approveChoice(r,{local_match:{},cue:{}}));
});

test("merge and split revoke only affected evidence and selections",()=>{
  const original=rows().map(r=>({...r,evidence:[evidence(r.members[0])],status:"resource",selected:true}));
  const merged=mergeRows(original,original[0].id,original[1].id);
  assert.equal(merged.length,2);assert.equal(merged[0].members.length,2);
  assert.equal(merged[0].selected,false);assert.equal(merged[0].evidence,undefined);
  assert.equal(merged[1],original[2]);
  const split=splitRow(merged,merged[0].id,new Set([2]),"new","New name");
  assert.equal(split.length,3);assert.equal(split[0].members[0].original_file_id,1);
  assert.equal(split[1].members[0].original_file_id,2);assert.equal(split[1].status,"review");
  assert.equal(split[2],original[2]);
  assert.throws(()=>splitRow(merged,merged[0].id,new Set([1,2]),"new","New"));
  assert.throws(()=>mergeRows(original,original[0].id,original[0].id));
});

test("100 candidates: filtered selection stays distinct from current focus",()=>{
  const all=createReviewRows(Array.from({length:100},(_,i)=>({name:"Album "+i,storage_id:1,directory:"dir",members:[file(i+1)],reasons:[]}))).map(r=>({...r,evidence:[evidence(r.members[0])],status:"resource"}));
  const selected=selectRows(all,new Set(all.map(r=>r.id)),true);
  assert.equal(freezeSelection(selected).length,100);
  const visible=visibleRows(selected,"Album 99","all");
  assert.equal(visible.length,1);assert.equal(visibleFocus(visible,selected[0].id),selected[99].id);
  assert.equal(selected.filter(r=>r.selected).length,100);
  assert.throws(()=>freezeSelection([...selected,{...selected[0],id:"extra",members:[file(101)],evidence:[evidence(file(101))]}]));
});
test("stale or mismatched member evidence and deferred approvals cannot freeze",()=>{
  const r=rows()[0];
  const stale={...r,evidence:[evidence(file(9))],status:"resource",selected:true};
  assert.throws(()=>freezeSelection([stale]));
  assert.throws(()=>freezeSelection([]));
  const deferred={...r,evidence:[evidence(r.members[0])],status:"deferred"};
  assert.equal(approveChoice(deferred,{cue:{}}),deferred);
  assert.throws(()=>changeMembers(r,r.members,[r.members[0]]));
});

test("explicit FILE member transfer invalidates affected rows only",()=>{
  const original=rows().map(r=>({...r,evidence:[evidence(r.members[0])],status:"resource",selected:true}));
  const result=addReviewedMember(original,original[0].id,0,file(2));
  assert.equal(result.length,2);assert.equal(result[0].members.length,2);
  assert.equal(result[0].selected,false);assert.equal(result[0].evidence,undefined);
  assert.equal(result[1],original[2]);
  assert.throws(()=>addReviewedMember(original,original[0].id,1,file(2)));
  assert.throws(()=>addReviewedMember(original,original[0].id,0,{...file(2),version_id:99}));
  assert.throws(()=>addReviewedMember([original[0],{...original[1],status:"done"}],original[0].id,0,file(2)));
  assert.throws(()=>addReviewedMember([original[0],{...original[1],members:[],excluded:[file(2)]}],original[0].id,0,file(2)));
});

test("duplicate original locations can be corrected without losing the other location",()=>{
  const a=file(1),b={...file(2),original_file_id:1},r={...rows()[0],members:[a,b]};
  const ready={...r,evidence:[evidence(a),evidence(b)],status:"resource",selected:true};
  assert.equal(confirmable(ready),false);
  assert.throws(()=>freezeSelection([ready]));
  const excluded=changeMembers(r,[a],[b]);
  assert.deepEqual(excluded.members,[a]);assert.deepEqual(excluded.excluded,[b]);
  const restored=changeMembers(excluded,[a,b],[]);
  assert.deepEqual(restored.members,[a,b]);
  const split=splitRow([restored],r.id,new Set([2]),"copy","Copy");
  assert.deepEqual(split[0].members,[a]);assert.deepEqual(split[1].members,[b]);
  assert.throws(()=>changeMembers(r,[a,a],[]));
});
test("member change re-evaluates automatic names but preserves manual names",()=>{
  const r={...rows()[0],name:"Old album",reasons:["directory_and_tags"]};
  const f=file(8);
  const next=changeMembers(r,[f]);
  assert.equal(next.name,"dir");
  const ev={...evidence(f),fields:{ALBUM:{state:"single",values:["New album"]},ALBUMARTIST:{state:"single",values:["Artist"]}}};
  assert.equal(acceptEvidence(next,next.revision,[ev]).name,"New album");
  const manual=changeMembers({...r,name:"User name",nameEdited:true},[f]);
  assert.equal(acceptEvidence(manual,manual.revision,[ev]).name,"User name");
});

test("known title does not require known artist and corrected conflicts disappear",()=>{
  const a=file(1),b={...file(2),original_file_id:1};
  const r={...rows()[0],name:"未命名档案",members:[a,b],reasons:["duplicate_identity","duplicate_position","grouping_requires_review"]};
  const first={...evidence(a),duplicate_position:true};
  const second={...evidence(b),duplicate_position:true};
  const blocked=approveChoice({...r,evidence:[first,second]},{local_match:{release_id:1,review_key:"test",coverage:"unknown",mappings:[]}});
  assert.equal(reviewStatusText(blocked),"需解决成员冲突");
  assert.equal(confirmable(blocked),false);
  const corrected=changeMembers(blocked,[a],[b]);
  const ev={...evidence(a),fields:{ALBUM:{state:"single",values:["Known title"]}}};
  const next=acceptEvidence(corrected,corrected.revision,[ev]);
  assert.equal(next.name,"Known title");
  assert.equal(next.reasons.includes("duplicate_position"),false);
  assert.equal(next.reasons.includes("duplicate_identity"),false);
  assert.equal(next.reasons.includes("grouping_requires_review"),false);
  assert.ok(next.reasons.includes("manual_members"));
  assert.ok(next.reasons.includes("core_tags_require_review"));
  const ready=approveChoice(next,{local_match:{release_id:1,review_key:"test",coverage:"unknown",mappings:[]}});
  assert.equal(confirmable(ready),true);
  assert.equal(reviewStatusText(ready),"可确认");
});

test("member correction recomputes CUE evidence from the current locations",()=>{
  const r=rows()[0];
  const cue={...file(8),format:"cue",relative_path:"disc/Album.CUE"};
  const nonCue={...file(9),format:"other",relative_path:"disc/AlbumXcue"};
  const next=changeMembers(r,[r.members[0],cue,nonCue]);
  const reviewed=acceptEvidence(next,next.revision,next.members.map(evidence));
  assert.ok(reviewed.reasons.includes("cue_review_required"));
  const removed=changeMembers(reviewed,[r.members[0],nonCue],[cue]);
  const again=acceptEvidence(removed,removed.revision,removed.members.map(evidence));
  assert.equal(again.reasons.includes("cue_review_required"),false);
});

test("review filters and counts share the effective submission eligibility",()=>{
  const a=file(1),b={...file(2),original_file_id:1};
  const initial={...rows()[0],members:[a,b],evidence:[evidence(a),evidence(b)]};
  const blocked=approveChoice(initial,{local_match:{release_id:1,review_key:"test",coverage:"unknown",mappings:[]}});
  const resource={...initial,id:"resource-blocked",status:"resource"};
  const good={...rows()[1],evidence:[evidence(file(2))],status:"resource"};
  const deferred={...rows()[2],status:"deferred"};
  const all=[blocked,resource,good,deferred];
  assert.equal(blocked.status,"ready");
  assert.equal(effectiveReviewStatus(blocked),"review");
  assert.equal(reviewStatusText(blocked),"需解决成员冲突");
  assert.equal(reviewStatusText(resource),"需解决成员冲突");
  assert.deepEqual(visibleRows(all,"","review"),[blocked,resource]);
  assert.deepEqual(visibleRows(all,"","ready"),[]);
  assert.deepEqual(visibleRows(all,"","resource"),[good]);
  assert.equal(all.filter(r=>effectiveReviewStatus(r)==="review"||r.status==="deferred").length,3);
  assert.equal(all.filter(confirmable).length,1);
  assert.equal(selectRows(all,new Set(all.map(r=>r.id)),true).filter(r=>r.selected).length,1);
});

test("external modification retains only a non-submittable exact review draft",()=>{
  const r=rows()[0],ev=acceptEvidence(r,r.revision,[evidence(r.members[0])]);
  const choice={release_mbid:"release",review_key:"review",evidence_key:"evidence",coverage:"partial",mappings:[]};
  const ready=approveChoice(ev,{musicbrainz:choice},"version");
  const reopened=reopenMusicBrainzReview(ready);
  assert.equal(reopened.choice,undefined);
  assert.equal(reopened.editMusicBrainz,choice);
  assert.equal(reopened.tab,"tracks");
  assert.equal(confirmable(reopened),false);
  assert.equal(reopened.selected,false);
  assert.equal(changeMembers(reopened,reopened.members).editMusicBrainz,undefined);
  assert.equal(approveChoice(reopened,{musicbrainz:choice}).editMusicBrainz,undefined);
});

test("CUE modification retains the exact plan but revokes confirmation",()=>{
  const r=rows()[0],ev=acceptEvidence(r,r.revision,[evidence(r.members[0])]);
  const cue={ack:true,plan:{cue:file(1),audio:file(2),encoding:"GB18030",mode:0,target_disc_id:2,show_short_htoa:false},token:"fixed",coverage:"partial",mappings:[{number:1,track_id:3}]};
  const ready=approveChoice(ev,{cue});
  const next=reopenCUEReview(ready);
  assert.equal(next.choice,undefined);assert.equal(next.editCUE,cue);
  assert.equal(next.tab,"tracks");assert.equal(confirmable(next),false);
  assert.equal(changeMembers(next,next.members).editCUE,undefined);
  assert.equal(approveChoice(next,{cue}).editCUE,undefined);
});

test("new edition modification preserves the draft and requires fresh member evidence",()=>{
  const r=rows()[0],ev=acceptEvidence(r,r.revision,[evidence(r.members[0])]);
  const choice={release:{title:"Manual title"},credits:[],discs:[],fixed_sources:[],coverage:"partial"};
  const ready=approveChoice(ev,{new_release:choice});
  const next=reopenNewReview(ready);
  assert.equal(next.choice,undefined);assert.equal(next.editNew,choice);
  assert.equal(next.evidence,undefined);assert.equal(confirmable(next),false);
  assert.equal(approveChoice(next,{new_release:choice}).choice,undefined);
  const fresh=acceptEvidence(next,next.revision,[evidence(next.members[0])]);
  assert.equal(approveChoice(fresh,{new_release:choice}).editNew,undefined);
  assert.equal(changeMembers(next,next.members).editNew,undefined);
});


test("defer preserves review draft without submission eligibility",()=>{const r=rows()[0],ev=acceptEvidence(r,r.revision,[evidence(r.members[0])]);const choice={release_id:3,review_key:"fixed",coverage:"partial",mappings:[]};const ready=approveChoice(ev,{local_match:choice});const paused=toggleDeferred({...ready,selected:true});assert.equal(paused.status,"deferred");assert.equal(paused.editLocal,choice);assert.equal(confirmable(paused),false);assert.equal(paused.selected,false);const resumed=toggleDeferred(paused);assert.equal(resumed.status,"review");assert.equal(resumed.editLocal,choice);assert.equal(resumed.tab,"tracks");assert.equal(confirmable(resumed),false);});


test("batch target conflicts span local and CUE, without changing either draft",()=>{const [a,b]=rows().slice(0,2).map(r=>({...r,evidence:r.members.map(evidence),status:"ready",selected:true}));a.choice={local_match:{release_id:1,review_key:"a",coverage:"unknown",mappings:[{...file(1),track_id:8}]}};b.choice={cue:{ack:true,plan:{target_disc_id:2},mappings:[{number:1,track_id:8}]}};assert.equal(batchTargetConflicts([a,b]).length,1);assert.throws(()=>freezeSelection([a,b]),/批次目标竞争/);assert.equal(freezeSelection([a,{...b,selected:false}]).length,1);assert.equal(hasReviewWork(a),true);assert.equal(hasReviewWork({...b,choice:undefined,editCUE:b.choice.cue}),true);assert.equal(batchTargetConflicts([a,{...b,choice:{local_match:{...a.choice.local_match,mappings:[]}}}]).length,0);});
test("FILE suggestion accepts another registered location but not duplicate original at freeze",()=>{const a=rows()[0],f={...file(2),original_file_id:1};const next=addReviewedMember([a],a.id,a.revision,f)[0];assert.equal(next.members.length,2);assert.equal(confirmable({...next,evidence:next.members.map(evidence),status:"resource"}),false);const corrected=changeMembers(next,[f],[a.members[0]]);assert.equal(confirmable({...corrected,evidence:corrected.members.map(evidence),status:"resource"}),true);});


test("definite rejection reopens frozen selection as an unapproved draft and retains history",()=>{const r=rows()[0],ev=acceptEvidence(r,r.revision,[evidence(r.members[0])]);const choice={release_id:3,review_key:"fixed",coverage:"partial",mappings:[]};const display={fields:[["发行名称","原目标"]],tracks:[]};const ready=approveChoice(ev,{local_match:choice},"原目标",display);const next=reopenRejectedReview({...ready,selected:true},{local_match:{...choice,coverage:"whole"}},"409 目标已变化","原目标");assert.equal(next.status,"review");assert.equal(next.selected,false);assert.equal(next.choice,undefined);assert.equal(next.evidence,undefined);assert.equal(next.editLocal.coverage,"whole");assert.equal(next.rejection.reason,"409 目标已变化");assert.deepEqual(next.rejection.display,display);assert.equal(confirmable(next),false);const checked=acceptEvidence(next,next.revision,[evidence(r.members[0])]);assert.equal(confirmable(checked),false);assert.equal(approveChoice(checked,{local_match:choice}).rejection,undefined);});

import {reconcileCUEChoices,selectCUETrack,reviewCUETrack,cueApprovedMappings} from "../src/cue-track-review-state.ts";
test("CUE manual choice requires fresh evidence and explicit row review",()=>{
  const row={number:1,eligible:[10,11],suggestion:10,fingerprint:id=>"source-a:"+id};
  let choices=reconcileCUEChoices({},[row]);
  assert.deepEqual(cueApprovedMappings(choices,[row],true),[{number:1,track_id:10}]);
  choices=selectCUETrack(choices,1,11);
  assert.deepEqual(cueApprovedMappings(choices,[row],false),[]);
  assert.equal(reviewCUETrack(choices,row),choices);
  choices=reconcileCUEChoices(choices,[row]);
  assert.equal(choices[1].status,"manual-pending");
  assert.deepEqual(cueApprovedMappings(choices,[row],true),[]);
  choices=reviewCUETrack(choices,row);
  assert.equal(choices[1].status,"manual");
  assert.deepEqual(cueApprovedMappings(choices,[row],true),[{number:1,track_id:11}]);
});
test("CUE evidence changes revoke only affected choices and never restore explicit exclusion",()=>{
  const row=(number,source)=>({number,eligible:[number+10],suggestion:number+10,fingerprint:id=>source+":"+id});
  const before=[row(1,"a"),row(2,"b"),row(3,"a+b")];
  let choices=reconcileCUEChoices({},before);
  choices=reviewCUETrack(choices,before[1]);
  choices=selectCUETrack(choices,1,0);
  const after=[row(1,"a2"),row(2,"b"),row(3,"a2+b")];
  choices=reconcileCUEChoices(choices,after);
  assert.equal(choices[1].target,0);
  assert.equal(choices[2].status,"reviewed");
  assert.equal(choices[3].status,"stale");
  assert.deepEqual(cueApprovedMappings(choices,after,true),[{number:2,track_id:12}]);
  const revoked=reconcileCUEChoices(choices,[{...after[1],eligible:[]}]);
  assert.equal(revoked[2].target,12);assert.equal(revoked[2].status,"stale");
  assert.deepEqual(cueApprovedMappings(revoked,[{...after[1],eligible:[]}],true),[]);
});

test("CUE revoked strong suggestion is not restored by an unchanged fingerprint",()=>{
  const row={number:1,eligible:[10],suggestion:10,fingerprint:id=>"same:"+id};
  const prior=reconcileCUEChoices({},[row]);
  const next=reconcileCUEChoices(prior,[{...row,suggestion:undefined}]);
  assert.equal(next[1].status,"stale");
  assert.deepEqual(cueApprovedMappings(next,[row],true),[]);
});

import {restoreCUEChoices} from "../src/cue-track-review-state.ts";
test("CUE reopening explicit partial coverage never restores an omitted suggestion",()=>{
  const row=(number)=>({number,eligible:[number+10],suggestion:number+10,fingerprint:id=>"current:"+id});
  const rows=[row(1),row(2)];
  const choices=restoreCUEChoices([{number:1,track_id:11}],rows);
  assert.equal(choices[2].status,"unmatched");
  assert.deepEqual(cueApprovedMappings(choices,rows,true),[{number:1,track_id:11}]);
});

import {unresolvedCUESelections} from "../src/cue-track-review-state.ts";
test("CUE selected but unreviewed targets block final acknowledgement rather than disappear",()=>{
  const row={number:1,eligible:[10],fingerprint:id=>"evidence:"+id};
  let choices=reconcileCUEChoices(selectCUETrack({},1,10),[row]);
  assert.deepEqual(unresolvedCUESelections(choices,cueApprovedMappings(choices,[row],true)),[1]);
  choices=reviewCUETrack(choices,row);
  assert.deepEqual(unresolvedCUESelections(choices,cueApprovedMappings(choices,[row],true)),[]);
  choices=selectCUETrack(choices,1,0);
  assert.deepEqual(unresolvedCUESelections(choices,[]),[]);
});


test("CUE removed source position remains blocked until explicit cancellation",()=>{
  const row={number:1,eligible:[10],suggestion:10,fingerprint:id=>"before:"+id};
  const prior=reconcileCUEChoices({},[row]);
  const missing=reconcileCUEChoices(prior,[]);
  assert.equal(missing[1].target,10);assert.equal(missing[1].status,"stale");
  assert.deepEqual(unresolvedCUESelections(missing,cueApprovedMappings(missing,[],true)),[1]);
  assert.deepEqual(unresolvedCUESelections(selectCUETrack(missing,1,0),[]),[]);
  const restored=restoreCUEChoices([{number:1,track_id:10}],[]);
  assert.equal(restored[1].status,"stale");assert.deepEqual(unresolvedCUESelections(restored,[]),[1]);
  const back=reconcileCUEChoices(missing,[row]);assert.equal(back[1].status,"stale");assert.deepEqual(cueApprovedMappings(back,[row],true),[]);
});

import {sourceDependencies,sourceFingerprint,externalFingerprint,localTargetLabel,externalTargetLabel,revokeExternalFileReviews,localCandidateReason} from "../src/cue-review-operation.ts";
const repairSource=(id)=>({location_id:id,original_file_id:id,version_id:id});
const repairPlan=()=>({request:{cue:repairSource(3),audio:repairSource(1),additional_audio:[repairSource(2)],mode:0},cue_sha256:"cue",decoded_encoding:"GB18030",rate:44100,bits:16,audio_evidence:[{frame_evidence_sha256:"a"},{frame_evidence_sha256:"b"}],samples:[{number:1,spans:[{Source:0,Start:0,End:588}],samples:588,confirmable:true},{number:2,spans:[{Source:0,Start:588,End:1176},{Source:1,Start:0,End:588}],samples:1176,confirmable:true},{number:3,spans:[{Source:1,Start:588,End:1176}],samples:588,confirmable:true}],document:{tracks:[{number:1,file:0},{number:2,file:0,indexes:[{file:1}]},{number:3,file:1}]}});
const repairRows=[1,2,3].map(n=>({cue_number:n,external_track_id:"track-"+n,raw_position:String(n),external_title:"同名曲目",position_state:"position_equal",title_state:"equal",duration_state:"unknown"}));
const repairExternal=()=>({import:{source:{id:"release-a",title:"同名发行",media:[{position:1,format:"CD","track-count":3,tracks:repairRows.map(r=>({id:r.external_track_id,title:r.external_title,number:r.raw_position}))}]},release:{title:"同名发行"},evidence_key:"global"},review_key:"review",plan_token:"token"});
test("P1-01 same-title local and external tracks have distinct final identities",()=>{
  const release={id:9,title:"同名发行"},disc={id:7,number:1};
  const one=localTargetLabel(release,disc,{id:21,number:2,title:"同名曲目"});
  const two=localTargetLabel(release,disc,{id:22,number:3,title:"同名曲目"});
  assert.notEqual(one,two);assert.match(one,/发行 #9.*碟 1.*轨 2.*曲目 #21/);assert.match(two,/轨 3.*曲目 #22/);
  const external=repairExternal();assert.notEqual(externalTargetLabel(external,1,repairRows[1]),externalTargetLabel(external,1,repairRows[2]));
  assert.match(externalTargetLabel(external,1,repairRows[1]),/Release MBID release-a.*碟 1.*轨 2.*Track MBID track-2/);
});
test("P1-02 occupied, mismatched, and unknown title reasons remain distinguishable",()=>{
  const track={id:21,number:2,title:"目标"};
  assert.match(localCandidateReason({existing:[{track,active_links:1}]},["来源"]),/已有音频关系.*曲目 #21.*1 条活动关系/);
  assert.match(localCandidateReason({existing:[{track,active_links:0}]},["来源"]),/标题不同/);
  assert.match(localCandidateReason({existing:[{track,active_links:0}]},[]),/未提供唯一值/);
  assert.equal(localCandidateReason({existing:[{track,active_links:0}]},["目标"]),undefined);
});
test("P1-03 FILE A change revokes only dependent tracks, even on same plan token",()=>{
  const plan=repairPlan(),external=repairExternal();
  const review=Object.fromEntries(repairRows.map(r=>[r.cue_number,externalFingerprint(plan,external,1,r.cue_number,r)]));
  assert.deepEqual([1,2,3].map(n=>sourceDependencies(plan,n)),[[0],[0,1],[1]]);
  assert.deepEqual(revokeExternalFileReviews(review,plan,0),{1:"stale",2:"stale",3:review[3]});
  const changed=structuredClone(plan);changed.request.audio=repairSource(4);changed.audio_evidence[0].frame_evidence_sha256="new-a";
  const next=structuredClone(external);next.review_key="new-global";next.import.evidence_key="new-evidence";next.plan_token="new-token";
  for(const n of [1,2])assert.notEqual(externalFingerprint(changed,next,1,n,repairRows[n-1]),review[n]);
  assert.equal(externalFingerprint(changed,next,1,3,repairRows[2]),review[3]);
  assert.notEqual(externalFingerprint(changed,next,2,3,repairRows[2]),review[3]);
  next.import.source.media[0].tracks[2].title="changed target";
  assert.notEqual(externalFingerprint(changed,next,1,3,repairRows[2]),review[3]);
  assert.deepEqual(revokeExternalFileReviews(review,plan),{1:"stale",2:"stale",3:"stale"});
  assert.notEqual(sourceFingerprint(plan,2),sourceFingerprint(changed,2));
});
test("P1-01/P1-02 freezing preserves readable operation snapshot outside server payload",()=>{
  const r=rows()[0];r.evidence=r.members.map(evidence);r.status="ready";r.selected=true;r.choice={cue:{ack:true,plan:{target_disc_id:7},mappings:[{number:1,track_id:21}],token:"current",coverage:"unknown"}};
  r.display={fields:[],tracks:[{source:"CUE 轨 1",target:"碟 1 / 轨 2 · 同名",selected:true,operation:"建立对应",evidence:"FILE A"},{source:"CUE 轨 2",target:"碟 1 / 轨 3 · 同名",selected:false,operation:"保持未关联",evidence:"已有音频关系，不覆盖"}]};
  const [frozen]=freezeSelection([r]);assert.deepEqual(frozen.display,r.display);assert.equal(frozen.payload.display,undefined);
  assert.deepEqual(frozen.payload.cue.mappings,[{number:1,track_id:21}]);r.display.tracks[1].evidence="changed";assert.match(frozen.display.tracks[1].evidence,/已有音频关系/);
});

test("current CUE confirmation freezes only current candidate without altering batch selection",()=>{
  const original=rows().map(r=>({...r,evidence:[evidence(r.members[0])],status:"resource",selected:true}));
  const current={...original[1],status:"ready",selected:false,choice:{cue:{ack:true,plan:{},token:"token",mappings:[]}}};
  const batch=[original[0],current,original[2]];
  const result=freezeCurrentSelection(batch,current.id);
  assert.equal(result.length,1);assert.equal(result[0].rowID,current.id);
  assert.equal(result[0].payload.cue.token,"token");
  assert.deepEqual(batch.map(r=>r.selected),[true,false,true]);
  assert.throws(()=>freezeCurrentSelection(batch,original[0].id));
  assert.throws(()=>freezeCurrentSelection(batch,"missing"));
  assert.throws(()=>freezeCurrentSelection([ {...current,evidence:undefined}],current.id));
});

test("CUE search defaults only use reliable fields and preserve intentional clearing",()=>{
  const fields=[{key:"TITLE",value:"  Café "},{key:"PERFORMER",value:"A"},{key:"PERFORMER",value:"B"},{key:"CATALOG",value:"0123"},{key:"REM BARCODE",value:"456"}];
  const defaults=cueQueryDefaults(fields);
  assert.deepEqual(defaults,{title:"Café",artist:"",catalog:"0123",barcode:"456",offset:0});
  const draft={scope:"cue-1",query:{...defaults,title:"",artist:"edited"}};
  assert.deepEqual(resolveCUEQuery("cue-1",fields,draft),draft.query);
  assert.deepEqual(resolveCUEQuery("cue-2",fields,draft),defaults);
  assert.equal(cueQueryDefaults([{key:"TITLE",value:"a"},{key:"TITLE",value:""}]).title,"");
});

const strongFixture=()=>{
  const samples=Array.from({length:8},(_,i)=>({number:i+1,samples:44100,confirmable:true,spans:[{Source:0,Start:i*44100,End:(i+1)*44100}]}));
  const tracks=samples.map(({number})=>({number,kind:"AUDIO",fields:[{key:"TITLE",value:number===1?" Cafe\u0301 ":"Track "+number}]}));
  const targets=tracks.map(({number,fields})=>({id:"target-"+number,position:number,title:fields[0].value.trim().normalize("NFC"),length:number===2?null:1000}));
  const plan={token:"plan",rate:44100,samples,document:{issues:[],tracks}};
  const rows=targets.map(t=>({cue_number:t.position,external_track_id:t.id,external_title:t.title,samples:44100,rate:44100,position_state:"position_equal",title_state:"equal",duration_state:t.length==null?"unknown":"equal_at_reported_precision",external_duration_ms:t.length}));
  const preview={review_key:"review",plan_token:"plan",import:{source:{media:[{position:1,"track-count":8,tracks:targets}]}},comparisons:[{medium_position:1,rows}]};
  return {plan,preview,targets,rows};
};
test("external CUE strong mapping evaluates all eight tracks independently; missing duration is unknown",()=>{
  const {plan,preview,targets,rows}=strongFixture();
  assert.equal(Object.keys(externalStrongMappings(plan,preview,1,true)).length,8);
  assert.equal(externalStrongMappings(plan,preview,1,true)[2],"target-2");
  targets[2].title="TRACK 3";rows[2].external_title=targets[2].title; // case-fold match is not exact
  targets[3].length=3000;rows[3].external_duration_ms=3000;rows[3].duration_state="different";
  plan.document.tracks[4].fields.push({key:"TITLE",value:"Another"});
  assert.deepEqual(Object.keys(externalStrongMappings(plan,preview,1,true)),["1","2","6","7","8"]);
});
test("external CUE strong mapping rejects stale context, occupied release and ambiguous local target only",()=>{
  const {plan,preview,targets,rows}=strongFixture();
  assert.deepEqual(externalStrongMappings(plan,preview,1,false),{});
  assert.deepEqual(externalStrongMappings(plan,{...preview,existing_release_id:1},1,true),{});
  assert.deepEqual(externalStrongMappings(plan,{...preview,plan_token:"old"},1,true),{});
  assert.deepEqual(externalStrongMappings(plan,preview,0,true),{});
  targets[1].position=1;rows[0].position_state="ambiguous";rows[1].position_state="ambiguous";
  assert.deepEqual(Object.keys(externalStrongMappings(plan,preview,1,true)),["3","4","5","6","7","8"]);
  plan.document.issues.push({code:"unsafe_file_reference"});
  assert.deepEqual(externalStrongMappings(plan,preview,1,true),{});
});

test("mixed strong batch preserves cleared mapping and excludes occupied or manual target",()=>{
  const suggestions={1:"a",2:"b",3:"c",4:"d",5:"e"};
  const mappings={1:"a",2:"",3:"d",6:"e"};
  assert.deepEqual(externalStrongSelection(suggestions,mappings,[1,2,3,4,5,7,1]),{available:[1],selected:[1],excluded:[2,3,4,5,7]});
  assert.deepEqual(mappings,{1:"a",2:"",3:"d",6:"e"});
  assert.deepEqual(externalStrongSelection(suggestions,{...mappings,2:"b"},[1,2]),{available:[1,2],selected:[1,2],excluded:[]});
});

// TF-A1: root paths remain real source evidence; only the user-facing summary changes.
test("registered root summary does not expose an isolated dot or rewrite paths",()=>{
  const row={...rows()[0],directory:".",members:[file(1),file(2)]};
  const before=JSON.stringify(row);
  assert.deepEqual(memberDirectories(row),["."]);
  assert.equal(locationSummary(row),"登记目录根");
  assert.equal(JSON.stringify(row),before);
});
test("directory summaries preserve mixed root and nested membership",()=>{
  const row={...rows()[0],directory:".",members:[file(1),{...file(2),relative_path:"CD 1/02.flac"},{...file(3),relative_path:"CD 1/03.flac"}]};
  assert.deepEqual(memberDirectories(row),[".","CD 1"]);
  assert.equal(locationSummary(row),"登记目录根；CD 1");
  assert.equal(locationSummary({...row,members:[]}),"登记目录根");
  assert.equal(locationSummary({...row,directory:"Other",members:[]}),"Other");
  assert.equal(locationSummary({...row,members:row.members.slice(1)}),"CD 1");
});

test("CUE explicit unmatched action persists for a row with no selected target",()=>{
  const row={number:1,eligible:[10],suggestion:10,fingerprint:id=>"fresh:"+id};
  const choice=selectCUETrack({},1,0);
  assert.deepEqual(choice,{1:{target:0,status:"unmatched"}});
  assert.deepEqual(reconcileCUEChoices(choice,[]),choice);
  assert.deepEqual(reconcileCUEChoices(reconcileCUEChoices(choice,[]),[row]),choice);
  assert.deepEqual(cueApprovedMappings(choice,[row],true),[]);
});

import {revokeCUEChoices} from "../src/cue-track-review-state.ts";
test("TF-A physical spans determine FILE dependency, not unrelated declaration indexes",()=>{
  const plan=repairPlan();
  plan.document.tracks[2].indexes=[{file:0}];
  assert.deepEqual(sourceDependencies(plan,3),[1]);
  plan.samples[2].spans.unshift({Source:-1,Start:0,End:588});
  plan.samples[2].samples+=588;
  assert.deepEqual(sourceDependencies(plan,3),[1]);
  const malformed=structuredClone(plan);malformed.samples[2].spans[1].Source=9;
  assert.deepEqual(sourceDependencies(malformed,3),[0,1]);
  const missing=structuredClone(plan);missing.samples=missing.samples.filter(x=>x.number!==3);
  assert.deepEqual(sourceDependencies(missing,3),[0,1]);
  const duplicate=structuredClone(plan);duplicate.samples.push(duplicate.samples[2]);
  assert.deepEqual(sourceDependencies(duplicate,3),[0,1]);
});
test("TF-A local FILE rebind revokes only dependent choices and cannot silently revive",()=>{
  const plan=repairPlan();
  const rows=[1,2,3].map(number=>({number,eligible:[number+10],suggestion:number+10,fingerprint:()=>sourceFingerprint(plan,number)}));
  let choices=reconcileCUEChoices({},rows);
  for(const row of rows)choices=reviewCUETrack(choices,row);
  choices=selectCUETrack(choices,2,0);
  const revoked=revokeCUEChoices(choices,n=>sourceDependencies(plan,n).includes(0));
  assert.equal(revoked[1].status,"stale");
  assert.equal(revoked[2].status,"unmatched");
  assert.equal(revoked[3].status,"reviewed");
  const fresh=reconcileCUEChoices(revoked,rows);
  assert.deepEqual(cueApprovedMappings(fresh,rows,true),[{number:3,track_id:13}]);
  assert.deepEqual(cueApprovedMappings(fresh,rows,false),[]);
  assert.deepEqual(cueApprovedMappings(reviewCUETrack(fresh,rows[0]),rows,true),[{number:1,track_id:11},{number:3,track_id:13}]);
});

import {reconcileCUEFileBinding} from "../src/cue-review-operation.ts";
test("TF-A reinspection never silently substitutes a lost FILE binding",()=>{
  const old=repairSource(1),other=repairSource(2),changed={...old,version_id:8};
  assert.equal(reconcileCUEFileBinding(undefined,undefined,"exact",[old]),"1");
  assert.equal(reconcileCUEFileBinding(undefined,undefined,"ambiguous",[old,other]),"");
  assert.equal(reconcileCUEFileBinding("1",old,"exact",[old]),"1");
  assert.equal(reconcileCUEFileBinding("1",old,"exact",[changed]),"");
  assert.equal(reconcileCUEFileBinding("1",old,"exact",[other]),"");
  assert.equal(reconcileCUEFileBinding("",old,"exact",[old]),"");
  assert.equal(reconcileCUEFileBinding("1",undefined,"exact",[old]),"");
});


test("CUE draft without explicit ACK cannot freeze a new submission",()=>{
  const r=rows()[0],ev=acceptEvidence(r,r.revision,r.members.map(evidence));
  const cue={plan:{target_disc_id:7},token:"current",coverage:"unknown",mappings:[]};
  assert.equal(approveChoice(ev,{cue}).status,"review");
  const old={...ev,status:"ready",choice:{cue},selected:true};
  assert.equal(confirmable(old),false);
  assert.equal(effectiveReviewStatus(old),"review");
  assert.equal(reviewStatusText(old),"需重新审核 CUE 确认");
  assert.throws(()=>freezeCurrentSelection([old],old.id));
  const reopened=reopenCUEReview(old);
  assert.deepEqual(reopened.editCUE,cue);
  const reviewed=approveChoice(reopened,{cue:{...cue,ack:true}});
  assert.equal(freezeCurrentSelection([reviewed],reviewed.id)[0].payload.cue.ack,true);
});

test("CUE FILE source block survives editor reset, resource-only and member changes",()=>{
  const row=rows()[0],cue={location_id:1,original_file_id:1,version_id:1},block={cue,cueSHA256:"a".repeat(64),bindings:[{index:0,source:{location_id:2,original_file_id:2,version_id:2}}]};
  const blocked={...row,cueSourceBlocks:[block]};
  const draft=approveChoice(blocked,undefined);
  assert.deepEqual(draft.cueSourceBlocks,[block]);
  assert.deepEqual(changeMembers(blocked,row.members).cueSourceBlocks,[block]);
  assert.deepEqual(toggleDeferred(toggleDeferred(blocked)).cueSourceBlocks,[block]);
});


test("merging candidates retains both CUE blocks; splitting and moving the CUE transfer its block",()=>{
  const [a,b]=rows();
  const block=(n,index)=>({cue:{location_id:n,original_file_id:n,version_id:n},cueSHA256:"a".repeat(64),bindings:[{index,source:{location_id:n+10,original_file_id:n+10,version_id:n+10}}]});
  const x=block(1,0),y=block(2,1);
  const input=[{...a,cueSourceBlocks:[x]},{...b,cueSourceBlocks:[y]}];
  const merged=mergeRows(input,a.id,b.id);
  assert.deepEqual(merged[0].cueSourceBlocks,[x,y]);
  const separated=splitRow(merged,a.id,new Set([2]),"new","Separate");
  assert.deepEqual(separated.map(r=>r.cueSourceBlocks),[[x],[y]]);
  const moved=addReviewedMember(input,a.id,a.revision,file(2));
  assert.equal(moved.length,1);assert.deepEqual(moved[0].cueSourceBlocks,[x,y]);
  assert.deepEqual(replaceCUEBlock([x,y],x.cue,undefined),[y]);
  assert.throws(()=>replaceCUEBlock([x,y],x.cue,y));
});

test("same CUE merge preserves both blocked FILE indexes and rejects conflicting evidence",()=>{
  const cue={location_id:1,original_file_id:1,version_id:1},source=n=>({location_id:n,original_file_id:n,version_id:n});
  const a={cue,cueSHA256:"a".repeat(64),bindings:[{index:0,source:source(2)}]},b={...a,bindings:[{index:1,source:source(3)}]};
  assert.deepEqual(mergeCUEBlocks([a],[b],[a]),[{...a,bindings:[...a.bindings,...b.bindings]}]);
  assert.throws(()=>mergeCUEBlocks([a],[{...a,cueSHA256:"b".repeat(64)}]));
  assert.throws(()=>mergeCUEBlocks([a],[{...a,bindings:[{index:0,source:source(4)}]}]));
});


test("ordinary confirmation freezes adopted and omitted fields and explicit track choices outside the request",()=>{
  const r=rows()[0];r.evidence=r.members.map(evidence);r.status="ready";r.selected=true;
  r.choice={musicbrainz:{release_mbid:"external",evidence_key:"source",review_key:"current",coverage:"unknown",edition_fields:["catalog_number"],acknowledged:true,mappings:[],unassociated:[file(1)]}};
  r.display={fields:[["目录号","001（采用 · MusicBrainz）"],["条码","未采用（候选：0001）"]],tracks:[{source:"1.flac",target:"未选择",selected:false}]};
  const [frozen]=freezeSelection([r]);assert.deepEqual(frozen.display,r.display);assert.equal(frozen.payload.display,undefined);
  assert.deepEqual(frozen.payload.musicbrainz.edition_fields,["catalog_number"]);
  r.display.fields[0][1]="changed";r.display.tracks[0].selected=true;
  assert.equal(frozen.display.fields[0][1],"001（采用 · MusicBrainz）");assert.equal(frozen.display.tracks[0].selected,false);
  const resource=freezeSelection([{...r,status:"resource",choice:undefined}])[0];assert.equal(resource.display,undefined);
});


test("new local release freezes the same reviewed fields and source-specific new track operations",()=>{
  const r=rows()[0];r.members=[file(1),file(2)];r.evidence=r.members.map(evidence);r.status="ready";r.selected=true;
  const credit={artist_id:10,credited_name:"明确署名",role:null,join_phrase:""};
  const tracks=r.members.map((f,i)=>({source:{location_id:f.location_id,original_file_id:f.original_file_id,version_id:f.version_id},track:{number:i+1,raw_number:String(i+1),title:"曲目 "+(i+1)},credits:i===0?[credit]:[]}));
  r.choice={new_release:{release:{title:"实际录入专辑",group_id:null,edition:null,release_date:"2024",label:null,catalog_number:"001"},credits:[credit],discs:[{disc:{number:1,raw_number:"1"},tracks}],coverage:"unknown",fixed_sources:[tracks[0].source]}};
  const [frozen]=freezeSelection([r]);
  assert.deepEqual(frozen.display,reviewedDisplay(r));
  assert.deepEqual(frozen.display.fields.find(([k])=>k==="目录号"),["目录号","001"]);
  assert.deepEqual(frozen.display.fields.find(([k])=>k==="发行署名"),["发行署名","明确署名（已有身份 #10）"]);
  assert.deepEqual(frozen.display.tracks.map(t=>[t.source,t.selected,t.operation]),[["1.flac",true,"明确新增并关联"],["2.flac",false,"新增曲目，保持未关联"]]);
  assert.equal(frozen.payload.display,undefined);
  r.choice.new_release.fixed_sources.push(tracks[1].source);r.choice.new_release.release.catalog_number="002";
  assert.equal(frozen.display.tracks[1].selected,false);assert.equal(frozen.display.fields.find(([k])=>k==="目录号")[1],"001");
  const only=freezeSelection([{...r,status:"resource",choice:undefined}])[0];assert.equal(only.display,undefined);
});

test("resource-only registration freezes pending FILE scopes without any release or audio mapping",()=>{
  const r=rows()[0];const cue={...file(1),relative_path:"album.cue",format:"cue"};
  r.members=[cue,file(2)];r.evidence=r.members.map(evidence);r.status="resource";r.selected=true;
  const scope={cue:{location_id:1,original_file_id:1,version_id:1},cueSHA256:"a".repeat(64),bindings:[{index:0}]};
  r.cueSourceBlocks=[scope];
  const [frozen]=freezeSelection([r]);
  assert.deepEqual(frozen.payload.cue_rebind_requirements,[{cue:scope.cue,cue_sha256:scope.cueSHA256,files:[0]}]);
  assert.equal(frozen.payload.cue,undefined);assert.equal(frozen.payload.local_match,undefined);assert.equal(frozen.payload.musicbrainz,undefined);
  const merged=mergeCUEBlocks([scope],[{...scope,bindings:[{index:0,source:{location_id:2,original_file_id:2,version_id:2}}]}]);
  assert.deepEqual(merged,[scope]);
});

test("current inspected single CUE title is a candidate suggestion, not an adopted identity",()=>{
 const cue={...file(2),format:"cue",relative_path:"album.cue"};
 const audio=file(1);
 let [r]=createReviewRows([{name:"Forum tag",directory:".",storage_id:1,members:[audio,cue],reasons:["directory_and_tags"]}]);
 r=acceptEvidence(r,r.revision,[{...evidence(audio),fields:{ALBUM:{state:"single",values:["Forum tag"]}}},evidence(cue)]);
 const summary={state:"parsed",source:{location_id:2,original_file_id:2,version_id:2},title:"CUE album",declared_tracks:8};
 const next=acceptCUEInspection(r,r.revision,summary);
 assert.equal(next.name,"CUE album");assert.equal(next.cueSummary.state,"title_conflict");
 assert.equal(next.choice,undefined);assert.equal(next.evidence[0].fields.ALBUM.values[0],"Forum tag");
 assert.equal(acceptCUEInspection({...r,nameEdited:true},r.revision,summary).name,"Forum tag");
 assert.equal(acceptCUEInspection(r,r.revision+1,summary),r);
 assert.equal(acceptCUEInspection(r,r.revision,{...summary,source:{...summary.source,version_id:99}}),r);
 const independent={...r,members:[audio,file(3),cue],evidence:[audio,file(3)].map((f,i)=>({...evidence(f),disc:{number:1},track:{number:i+1}}))};
 assert.equal(acceptCUEInspection(independent,r.revision,summary).name,"Forum tag");
});

test("CUE credit batch is explicit, exact-scope and never overwrites a prior choice or exclusion",()=>{
  const candidates=[{track_number:0,value:"李志"},...Array.from({length:8},(_,i)=>({track_number:i+1,value:"李志"})),{track_number:9,value:"其他"}];
  const draft={key:1,name:"李志"},other={key:2,name:"李志"};
  const credits={0:"",2:"",3:"71",4:""},drafts={0:draft,4:other};
  assert.deepEqual(cueCreditGroups(candidates,credits,drafts)[0].available,[1,5,6,7,8]);
  const result=applyCUECreditBatch(candidates,credits,drafts,"李志",[0,1,2,3,4,5,9,99],{id:"",draft});
  assert.deepEqual(result.applied,[1,5]);assert.equal(result.credits[2],"");assert.equal(result.credits[3],"71");assert.deepEqual(result.drafts[4],other);
  assert.equal(result.drafts[9],undefined);assert.equal(result.credits[99],undefined);
  const remaining=applyCUECreditBatch(candidates,result.credits,result.drafts,"李志",[6,7,8,9],{id:"81"});
  assert.deepEqual(remaining.applied,[6,7,8]);assert.equal(remaining.credits[8],"81");
  assert.deepEqual(applyCUECreditBatch(candidates,remaining.credits,remaining.drafts,"李志",[1,2,3,4,5,6,7,8],{id:"99"}).applied,[]);
  assert.deepEqual(applyCUECreditBatch(candidates,{},{},"李志",[1],{id:"0"}).applied,[]);
  assert.deepEqual(credits,{0:"",2:"",3:"71",4:""});
});
test("CUE credit exclusions are bound to plan identity and survive ready/reopen without payload mutation",()=>{
  const token="fixed",draft={key:1,name:"李志"};
  const candidates=[{track_number:1,value:"李志"},{track_number:2,value:"李志"},{track_number:3,value:"李志"}];
  const saved=cueCreditExclusions(token,{1:"",2:"",3:"42"},{1:draft});
  assert.deepEqual(saved,{token,numbers:[2]});
  assert.deepEqual(restoreCUECreditExclusions(candidates,{3:"42"},{1:draft},token,saved),{2:"",3:"42"});
  assert.deepEqual(restoreCUECreditExclusions(candidates,{2:"43"},{1:draft},token,saved),{2:"43"});
  assert.deepEqual(restoreCUECreditExclusions(candidates,{},{},"changed",saved),{});
  const row=rows()[0];
  const ready=approveChoice({...row,evidence:[evidence(row.members[0])],cueForm:{token,credits:{1:"",2:"",3:"42"},newArtists:{1:draft}}},{cue:{token,ack:true,plan:{cue:file(1),audio:file(2),mode:0,target_disc_id:2,show_short_htoa:false},coverage:"partial",mappings:[{number:1,track_id:3}]}});
  assert.equal(ready.status,"ready");assert.equal(ready.cueForm,undefined);assert.deepEqual(ready.cueCreditExclusions,saved);
  const reopened=reopenCUEReview(ready);assert.deepEqual(reopened.cueCreditExclusions,saved);assert.equal(reopened.editCUE.token,token);assert.equal(reopened.choice,undefined);
  assert.equal(changeMembers(reopened,reopened.members).cueCreditExclusions,undefined);
});

test("manual CUE scope allows title and duration differences without changing strong matching",()=>{
  const {plan,preview,targets,rows}=strongFixture();
  for(const [i,t] of targets.entries()){t.length=3000;rows[i].external_duration_ms=3000;rows[i].duration_state="different";}
  const strong=externalStrongMappings(plan,preview,1,true);assert.deepEqual(strong,{});
  const all=externalManualCandidates(plan,preview,1,{},strong,[1,2,3,4,5,6,7,8],()=>false);
  assert.equal(Object.keys(all.choices).length,8);
  assert.deepEqual(externalManualCandidates(plan,preview,1,{},strong,[2,4],()=>false).choices,{2:"target-2",4:"target-4"});
  assert.deepEqual(externalManualCandidates(plan,preview,1,{1:"",2:"target-3",5:"target-5"},strong,[1,2,3,4,5],n=>n===5).choices,{2:"target-3",4:"target-4"});
  assert.deepEqual(externalManualCandidates(plan,{...preview,plan_token:"old"},1,{},strong,[1],()=>false).choices,{});
  assert.deepEqual(externalManualCandidates(plan,{...preview,existing_release_id:99},1,{},strong,[1],()=>false).choices,{});
  assert.deepEqual(externalManualCandidates(plan,preview,0,{},strong,[1],()=>false).choices,{});
  plan.samples[0].confirmable=false;rows[1].position_state="ambiguous";targets[3].id=targets[2].id;
  assert.deepEqual(externalManualCandidates(plan,preview,1,{},strong,[1,2,3,4,5],()=>false).choices,{5:"target-5"});
});

test("external CUE exclusions survive ready reopen defer rejection and JSON recovery, not production payload",()=>{
  const r=rows()[0],ev=acceptEvidence(r,r.revision,[evidence(r.members[0])]);
  const cue={ack:true,token:"fixed-plan",coverage:"partial",plan:{},mappings:[],external:{release_mbid:"edition",evidence_key:"evidence",review_key:"preview",medium_position:1,mappings:[{number:1,track_mbid:"track-1"}]}};
  const saved=captureCUEExternalExclusions(cue,[2,2,1,0,-1,3.5]);
  assert.deepEqual(saved.numbers,[2]);
  const ready=approveChoice(ev,{cue},"target",undefined,[2]);
  assert.equal(ready.status,"ready");assert.deepEqual(ready.cueExternalExclusions,saved);assert.equal(ready.cueForm,undefined);
  assert.equal(ready.choice.cue.unassociated,undefined);
  const payload=freezeCurrentSelection([ready],ready.id)[0].payload;
  assert.equal(payload.cue.unassociated,undefined);assert.equal(payload.cueExternalExclusions,undefined);assert.equal(payload.cue.cueExternalExclusions,undefined);
  for(const r of [reopenCUEReview(JSON.parse(JSON.stringify(ready))),toggleDeferred(toggleDeferred(ready)),reopenRejectedReview(ready,{cue},"409")]){
    assert.equal(r.status,"review");assert.equal(r.choice,undefined);assert.deepEqual(r.cueExternalExclusions,saved);
    assert.deepEqual(restoreCUEExternalExclusions(r.editCUE,{1:"track-1"},[1,2,3],r.cueExternalExclusions),{1:"track-1",2:""});
  }
  assert.equal(changeMembers(ready,ready.members).cueExternalExclusions,undefined);
  assert.equal(approveChoice(reopenCUEReview(ready),{cue},"target",undefined,[]).cueExternalExclusions,undefined);
  for(const changed of [{...cue,token:"other"},{...cue,external:{...cue.external,release_mbid:"other"}},{...cue,external:{...cue.external,evidence_key:"other"}},{...cue,external:{...cue.external,review_key:"other"}},{...cue,external:{...cue.external,medium_position:2}}])assert.deepEqual(restoreCUEExternalExclusions(changed,{1:"track-1"},[1,2,3],saved),{1:"track-1"});
  assert.deepEqual(restoreCUEExternalExclusions(cue,{1:"track-1",2:"manual"},[1,2,3],saved),{1:"track-1",2:"manual"});
  assert.deepEqual(restoreCUEExternalExclusions(cue,{1:"track-1"},[1,3],saved),{1:"track-1"});
  assert.deepEqual(restoreCUEExternalExclusions(cue,{1:"track-1"},[1,2,2,3],saved),{1:"track-1"});
  const partial={...cue,plan:{excluded_audio:[0]},unassociated:[2,3]};
  assert.deepEqual(restoreCUEExternalExclusions(partial,{1:"track-1",2:"",3:""},[1,2,3],captureCUEExternalExclusions(partial,[2,3])),{1:"track-1",2:"",3:""});
});

test("WAV/APE structural evidence is distinct from tags and malformed audio",async()=>{
  const {parsedAudio,supportedAudio}=await import("../src/import-review-state.ts");
  for(const format of ["wav","ape"]){
    const f={...file(21),format,relative_path:"untagged."+format};
    assert.equal(supportedAudio(format),true);
    assert.equal(parsedAudio(f),true);
    assert.equal(parsedAudio({...f,parse_state:"parse_error"}),false);
    let r=createReviewRows([{name:"No tags",storage_id:1,directory:".",members:[f],reasons:[]}])[0];
    r=acceptEvidence(r,r.revision,[{...evidence(f),tag_state:"none",fields:{},sample_rate:44100,total_samples:4410}]);
    assert.equal(r.evidence[0].tag_state,"none");
    assert.equal(r.members[0].format,format);
  }
  assert.equal(parsedAudio({...file(1),format:"mp3"}),false);
});
