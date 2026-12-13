import {test} from "node:test";
import assert from "node:assert/strict";
import {checkedPartialFiles,verifyPartialPlan,partialDisposition} from "../src/cue-partial-review.ts";
const id=n=>({location_id:n,original_file_id:n,version_id:n}),sha=s=>s.repeat(64);
const full={request:{cue:id(1),audio:id(2),additional_audio:[id(3)],target_disc_id:4,mode:0,encoding:"",show_short_htoa:false},token:sha("a"),cue_sha256:sha("b"),decoded_encoding:"UTF-8",rate:44100,bits:16,audio_evidence:[{path:"A.flac",frame_evidence_sha256:sha("c")},{path:"B.flac",frame_evidence_sha256:sha("d")}],samples:[{number:1,samples:2352,confirmable:true,spans:[{Source:0,Start:0,End:1764},{Source:1,Start:0,End:588}]},{number:2,samples:1176,confirmable:true,spans:[{Source:1,Start:588,End:1764}]}]};
const availability={global_blocked:false,files:[{index:0,path:"A.flac",state:"requires_recheck"},{index:1,path:"B.flac",state:"verified"}],tracks:[{number:1,dependencies:[0,1],blocked:true},{number:2,dependencies:[1],blocked:false}]};
const partial=()=>({...structuredClone(full),request:{...structuredClone(full.request),excluded_audio:[0],expected_cue_sha256:full.cue_sha256},token:sha("e"),audio_evidence:[{path:"A.flac",frame_evidence_sha256:""},structuredClone(full.audio_evidence[1])],samples:[{...structuredClone(full.samples[0]),confirmable:false},structuredClone(full.samples[1])]});
test("availability verifies physical dependencies and retained track; rejects invented report",()=>{assert.deepEqual(checkedPartialFiles(full,availability),[0]);for(const f of [r=>r.tracks[0].dependencies=[0],r=>r.tracks[0].blocked=false,r=>r.files[0].path="B.flac",r=>r.global_blocked=true]){const r=structuredClone(availability);f(r);assert.throws(()=>checkedPartialFiles(full,r));}});
test("partial preview preserves identity and exact independent physical spans",()=>{verifyPartialPlan(full,partial(),[0]);for(const f of [p=>p.request.audio=id(10),p=>p.request.target_disc_id=10,p=>p.cue_sha256=sha("f"),p=>p.token=full.token,p=>p.audio_evidence[0].frame_evidence_sha256=sha("c"),p=>p.audio_evidence[1].frame_evidence_sha256=sha("f"),p=>p.samples[0].confirmable=true,p=>p.samples[1].spans[0].Start++]){const p=partial();f(p);assert.throws(()=>verifyPartialPlan(full,p,[0]));}});
test("partial confirmation requires explicit full partition, no blocked mapping or zero association",()=>{const s=partial().samples;assert.deepEqual(partialDisposition(s,[2],[1]),[1]);for(const [mapped,omitted] of [[[],[1,2]],[[1],[2]],[[2],[]],[[2],[1,1]],[[2],[1,2]],[[2],[3]],[[2,2],[1]]])assert.equal(partialDisposition(s,mapped,omitted),undefined);});

import {blockedFiles,retainBlockedFiles,explicitlyRebindFile} from "../src/cue-partial-review.ts";
test("FILE block survives target changes and empty binding; only explicit selection removes its scope",()=>{
  const lock=blockedFiles(full,[0]);
  assert.deepEqual(retainBlockedFiles(lock,{...full.request,target_disc_id:99},full.cue_sha256).excluded_audio,[0]);
  assert.deepEqual(explicitlyRebindFile(lock,0,undefined),lock);
  assert.deepEqual(explicitlyRebindFile(lock,1,id(3)),lock);
  assert.equal(explicitlyRebindFile(lock,0,id(2)),undefined);
  assert.throws(()=>retainBlockedFiles(lock,{...full.request,audio:id(99)},full.cue_sha256));
  assert.throws(()=>retainBlockedFiles(lock,full.request,sha("f")));
  assert.throws(()=>retainBlockedFiles(blockedFiles(full,[0,1]),full.request,full.cue_sha256));
});

import {inspectedCUEBlock} from "../src/cue-partial-review.ts";
test("unresolved FILE before a valid preview is a durable block, not a physical exclusion",()=>{
  const lock=inspectedCUEBlock(undefined,full.request.cue,full.cue_sha256,["", "3"]);
  assert.deepEqual(lock.bindings,[{index:0}]);
  assert.throws(()=>retainBlockedFiles(lock,full.request,full.cue_sha256));
  assert.deepEqual(inspectedCUEBlock(lock,full.request.cue,full.cue_sha256,["2","3"]),lock);
  assert.deepEqual(inspectedCUEBlock(lock,full.request.cue,sha("f"),["2","3"]).bindings,[{index:0},{index:1}]);
  assert.equal(explicitlyRebindFile(lock,0,id(2)),undefined);
});

test("a changed fixed CUE version cannot silently release the same original's pending FILE scope",()=>{
  const lock=blockedFiles(full,[0]);
  const changed={...full.request.cue,version_id:99};
  assert.throws(()=>retainBlockedFiles(lock,{...full.request,cue:changed},full.cue_sha256));
  assert.deepEqual(inspectedCUEBlock(lock,changed,full.cue_sha256,["2","3"]).bindings,[{index:0},{index:1}]);
});

import {revokeRegisteredRebind} from "../src/cue-partial-review.ts";
test("removing or generically reselecting a registered member revokes only its FILE rebind marker",()=>{
  const a={member_id:21,location_id:2,version_id:4},b={member_id:31,location_id:3,version_id:5};
  const prior={0:a,1:b};
  const removed=revokeRegisteredRebind(prior,a.member_id);
  assert.deepEqual(removed,{1:b});
  assert.deepEqual(revokeRegisteredRebind(removed,a.member_id),{1:b});
  assert.deepEqual(revokeRegisteredRebind(prior,999),prior);
  assert.deepEqual(prior,{0:a,1:b});
});
