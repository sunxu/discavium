import test from "node:test";
import assert from "node:assert/strict";
import {sourceDurationMS,durationLabel,trackVisible,selectVisibleNewFixed} from "../src/ordinary-review-view.ts";
test("duration from known samples only; missing, zero and unsafe values remain unknown",()=>{
 assert.equal(sourceDurationMS({sample_rate:44100,total_samples:88200}),2000);
 assert.equal(durationLabel(2001),"0:02.001");
 for(const e of [undefined,{}, {sample_rate:0,total_samples:1},{sample_rate:44100,total_samples:0},{sample_rate:44100,total_samples:Number.MAX_SAFE_INTEGER}])assert.equal(sourceDurationMS(e),null);
 assert.equal(durationLabel(null),"未提供 / 未比对");
});
test("search and review filters are pure and distinguish pending and difference",()=>{
 const terms=["Édith",2,"曲目"];
 assert.equal(trackVisible("e\u0301dith 2","all",terms,false,false),true);
 assert.equal(trackVisible("曲目","pending",terms,false,true),false);
 assert.equal(trackVisible("曲目","difference",terms,false,true),true);
 assert.equal(trackVisible("absent","all",terms,true,true),false);
 assert.equal(trackVisible("Large track 03","all",[3,"Large track 23","23.flac"],true,false),false);
 assert.equal(trackVisible("Large track 03","all",[3,"Large track 03","03.flac"],true,false),true);
});
test("new batch only acts on visible included rows and never restores explicit exclusions",()=>{
 const rows=[{include:true,fixed:false},{include:true,fixed:false,fixedExcluded:true},{include:true,fixed:false},{include:false,fixed:false},{include:true,fixed:true}];
 const next=selectVisibleNewFixed(rows,new Set([0,1,3]));
 assert.deepEqual(next.map(v=>v.fixed),[true,false,false,false,true]);
 assert.deepEqual(rows.map(v=>v.fixed),[false,false,false,false,true]);
});
