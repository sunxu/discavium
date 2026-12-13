import {test} from 'node:test';
import assert from 'node:assert/strict';
import {ordinaryExternalSuggestions as suggest,selectOrdinarySuggestions as select,ordinarySourceMS,ordinaryReviewState as state,ordinaryReviewDraftChoices as restore,ordinaryManualCandidates as manual} from '../src/ordinary-external-suggestions.ts';
const src=(i,over={})=>({source:{location_id:i,original_file_id:i,version_id:i},disc:1,track:i,title:{state:'single',values:['Track '+i]},observation_state:'observed_unverified',sample_rate:44100,total_samples:44100,...over});
const track=(i,over={})=>({id:'target-'+i,position:i,number:String(i),title:'Track '+i,length:1000,...over});
const medium=(ts,over={})=>({position:1,'track-count':ts.length,'track-offset':0,tracks:ts,...over});
const preview=(ss=[src(1),src(2)],ms=[medium([track(1),track(2)])],over={})=>({review_key:'current',sources:ss,import:{source:{media:ms}},...over});
test('exact source sample duration and distinct positions produce suggestions',()=>assert.deepEqual(select(suggest(preview()),{}),{1:'target-1',2:'target-2'}));
test('external duration unknown remains explicit, not copied from source',()=>{const s=suggest(preview([src(1)],[medium([track(1,{length:null,recording:{length:123}})])]))[1];assert.equal(s.target,'target-1');assert.equal(s.targetMS,null);assert.match(s.reason,/未知/);});
test('known duration difference affects only that source',()=>assert.deepEqual(select(suggest(preview(undefined,[medium([track(1,{length:1001}),track(2)])])),{}),{2:'target-2'}));
test('unknown source duration never yields a reliable suggestion',()=>assert.equal(suggest(preview([src(1,{total_samples:0})]))[1].target,undefined));
test('unknown title, translations and suffixes are not equated',()=>{for(const title of ['','TRACK 1','Track 1 (Live)','曲目一'])assert.equal(suggest(preview([src(1)],[medium([track(1,{title})])]))[1].target,undefined);});
test('NFC equivalent title is allowed without case or suffix normalization',()=>assert.equal(suggest(preview([src(1,{title:{state:'single',values:['Cafe\u0301']}})],[medium([track(1,{title:'Café'})])]))[1].target,'target-1'));
test('duplicate source position does not affect unrelated source',()=>{const ss=[src(1),src(2,{track:1}),src(3)];assert.deepEqual(select(suggest(preview(ss,[medium([track(1),track(2),track(3)])])),{}),{3:'target-3'});});
test('duplicate target identity, position and medium are not reliable',()=>{for(const ms of [[medium([track(1),track(2,{id:'target-1'})])],[medium([track(1),track(2,{position:1})])],[medium([track(1)]),medium([track(1)])]])assert.equal(suggest(preview([src(1)],ms))[1].target,undefined);});
test('incomplete or offset target medium blocks suggestions',()=>{for(const m of [medium([track(1)],{'track-count':2}),medium([track(1)],{'track-offset':1})])assert.equal(suggest(preview([src(1)],[m]))[1].target,undefined);});
test('stale or bound preview and duplicate source identity block all suggestions',()=>{for(const p of [preview(undefined,undefined,{review_key:''}),preview(undefined,undefined,{existing_release_id:2}),preview([src(1,{observation_state:'offline'}),src(2)]),preview([src(1),src(2,{source:{location_id:2,original_file_id:1,version_id:2}})])])assert.deepEqual(select(suggest(p),{}),{});});
test('clear and manual choice are never replaced by batch suggestions',()=>assert.deepEqual(select(suggest(preview()),{1:'',2:'manual'}),{1:'',2:'manual'}));
test('occupied target cannot be added again',()=>assert.deepEqual(select(suggest(preview()),{3:'target-1'}),{2:'target-2',3:'target-1'}));
test('same number on another disc is independent',()=>{const p=preview([src(1),src(2,{disc:2,track:1})],[medium([track(1)]),medium([track(1,{id:'disc2-1',title:'Track 2'})],{position:2})]);assert.deepEqual(select(suggest(p),{}),{1:'target-1',2:'disc2-1'});});
test('invalid sampling values remain unknown',()=>{for(const s of [src(1,{sample_rate:0}),src(1,{total_samples:0}),src(1,{total_samples:Number.MAX_SAFE_INTEGER})])assert.equal(ordinarySourceMS(s),null);});

test('suggestions never enter payload and block final confirmation until explicitly reviewed',()=>{const p=preview();const v=state(p,{}, {},true);assert.equal(v.unreviewedSuggestions,2);assert.deepEqual(v.selected,[]);assert.equal(v.ready,false);assert.equal(v.batchable.length,2);const reviewed=state(p,{1:'target-1',2:'target-2'}, {},true);assert.equal(reviewed.ready,true);assert.equal(reviewed.selected.length,2);});
test('manual pending and absent ACK independently block final confirmation',()=>{const p=preview();const choices={1:'target-1',2:''};assert.equal(state(p,choices,{1:true},true).ready,false);assert.equal(state(p,choices,{},false).ready,false);assert.equal(state(p,choices,{},true).ready,true);});
test('explicit zero mapping allowed only after ACK without outstanding suggestion',()=>{const p=preview();assert.equal(state(p,{1:'',2:''},{},false).ready,false);assert.equal(state(p,{1:'',2:''},{},true).ready,true);});
test('invalid, duplicate, out-of-scope or stale target cannot be confirmed',()=>{const p=preview();for(const choices of [{1:'target-1',2:'target-1'},{1:'invalid',2:''},{1:'target-1',2:'',3:'target-2'}])assert.equal(state(p,choices,{},true).ready,false);assert.equal(state({...p,review_key:''},{1:'target-1',2:''},{},true).ready,false);});

test('restore keeps explicit exclusion while undecided sources still suggest',()=>{const p=preview();const choices=restore(p,{mappings:[],unassociated:[p.sources[0].source]});assert.deepEqual(choices,{1:''});assert.deepEqual(state(p,choices,{},false).displayed,{1:'',2:'target-2'});});
test('restore does not silently exclude unreviewed sources',()=>assert.deepEqual(restore(preview(),{mappings:[]}),{}));
test('restore rejects stale, overlapping or duplicate target decisions',()=>{const p=preview(),a=p.sources[0].source,b=p.sources[1].source;for(const draft of [{mappings:[],unassociated:[{...a,version_id:99}]},{mappings:[{...a,track_mbid:'target-1'}],unassociated:[a]},{mappings:[{...a,track_mbid:'target-1'},{...b,track_mbid:'target-1'}]}])assert.throws(()=>restore(p,draft));});
test('a source without a reliable suggestion still needs an explicit disposition',()=>{const p=preview([src(1,{total_samples:0}),src(2)]);assert.equal(state(p,{2:'target-2'},{},true).ready,false);assert.equal(state(p,{1:'',2:'target-2'},{},true).ready,true);});

test('manual ordinary batch is explicit and respects scope, exclusion, occupied target and strong suggestions',()=>{
  const p=preview([src(1),src(2),src(3),src(4)],[medium([track(1,{length:3000}),track(2,{title:'Different'}),track(3,{length:3000}),track(4)])]);
  assert.deepEqual(manual(p,{}, {},[1,2,3,4]),{1:'target-1',2:'target-2',3:'target-3'});
  assert.deepEqual(manual(p,{1:'',2:'target-3',4:'target-4'},{2:true},[1,2,3,4]),{2:'target-3'});
  assert.deepEqual(manual(p,{}, {},[3]),{3:'target-3'});
  assert.deepEqual(manual({...p,existing_release_id:1},{},{},[1]),{});
  assert.deepEqual(manual(preview([src(1),src(2,{track:1})],[medium([track(1,{length:3000})])]),{},{},[1,2]),{});
});
