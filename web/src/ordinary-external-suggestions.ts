import type { UngroupedMBPreview } from "./musicbrainz-query";

// 普通分轨只使用本次服务端预览内真实来源和外部 Track 证据。不得使用 Recording 时长。
type Source=UngroupedMBPreview["sources"][number];
type Medium=NonNullable<UngroupedMBPreview["import"]["source"]["media"]>[number];
type Target=NonNullable<Medium["tracks"]>[number];
export type OrdinarySuggestion={target?:string;reason:string;sourceMS:number|null;targetMS:number|null};
const positive=(n:unknown):n is number=>typeof n==="number"&&Number.isSafeInteger(n)&&n>0;
const norm=(s:string|null|undefined)=>(s??"").trim().normalize("NFC");
export function ordinarySourceMS(s:Source):number|null{
  if(!positive(s.total_samples)||!positive(s.sample_rate)||!Number.isSafeInteger(s.total_samples*1000))return null;
  return Math.round(s.total_samples*1000/s.sample_rate);
}
export function ordinaryTargetMS(t:Target|undefined):number|null{return positive(t?.length)?t.length:null;}
export function ordinaryPreviewCurrent(p:UngroupedMBPreview|undefined):p is UngroupedMBPreview{
  return !!p?.review_key&&!p.existing_release_id&&p.sources.length>0&&p.sources.every(s=>s.observation_state==="observed_unverified"&&positive(s.source.location_id)&&positive(s.source.original_file_id)&&positive(s.source.version_id))&&new Set(p.sources.map(s=>s.source.location_id)).size===p.sources.length&&new Set(p.sources.map(s=>s.source.original_file_id)).size===p.sources.length;
}
export function ordinaryExternalSuggestions(p:UngroupedMBPreview):Record<number,OrdinarySuggestion>{
  const media=p.import.source.media??[], targets=media.flatMap(m=>m.tracks??[]);
  const current=ordinaryPreviewCurrent(p);
  return Object.fromEntries(p.sources.map(s=>{
    const sourceMS=ordinarySourceMS(s);
    const discs=media.filter(m=>m.position===s.disc);
    const disc=discs.length===1?discs[0]:undefined;
    const matches=disc?.tracks?.filter(t=>t.position===s.track)??[];
    const target=matches.length===1?matches[0]:undefined;
    const targetMS=ordinaryTargetMS(target);
    const result=(reason:string,eligible=false):[number,OrdinarySuggestion]=>[s.source.location_id,{reason,sourceMS,targetMS,...(eligible&&target?{target:target.id}:{})}];
    if(!current)return result("来源或预览证据需重新核查");
    if(!positive(s.disc)||!positive(s.track)||p.sources.filter(v=>v.disc===s.disc&&v.track===s.track).length!==1)return result("来源碟轨位置不唯一或未知");
    if(!disc||!positive(disc["track-count"])||disc["track-count"]!==disc.tracks?.length||(disc["track-offset"]??0)!==0||!disc.tracks.every(t=>positive(t.position)&&t.position<=disc["track-count"]!))return result("目标碟结构不完整或不唯一");
    if(!target||!target.id||targets.filter(t=>t.id===target.id).length!==1)return result("目标轨位或身份不唯一");
    const title=s.title.state==="single"&&s.title.values.length===1?norm(s.title.values[0]):"";
    if(!title||title!==norm(target.title))return result("标题不同或未知");
    if(sourceMS===null)return result("来源时长未知，需人工核查");
    // 仅接受毫秒报告值相等；不添加秒级容差。目标时长缺失与冲突区分。
    if(target.length!=null&&targetMS===null)return result("目标时长无有效证据");
    if(targetMS!==null&&sourceMS!==targetMS)return result("已知时长不同");
    return result(targetMS===null?"碟轨和标题一致；目标时长未知":"碟轨、标题及毫秒时长一致",true);
  }));
}
// 仅补充尚未明确操作的来源，保留手动选择、明确排除与目标占用。
export function selectOrdinarySuggestions(suggestions:Record<number,OrdinarySuggestion>,choices:Record<number,string>):Record<number,string>{
  const next={...choices};
  const used=new Set(Object.values(choices).filter(Boolean));
  for(const [id,s] of Object.entries(suggestions)){
    const key=Number(id);
    if(Object.hasOwn(choices,key)||!s.target||used.has(s.target))continue;
    next[key]=s.target;used.add(s.target);
  }
  return next;
}

// 当前审核资格的前端门槛。实际提交仍须由服务端重算当前 review_key 并验证身份和占用。
export function ordinaryReviewState(p:UngroupedMBPreview|undefined,choices:Record<number,string>,pending:Record<number,boolean>,ack:boolean){
  const current=ordinaryPreviewCurrent(p);
  const suggestions=p?ordinaryExternalSuggestions(p):{};
  const displayed=selectOrdinarySuggestions(suggestions,choices);
  const batchable=Object.entries(displayed).filter(([id,target])=>target&&suggestions[Number(id)]?.target===target&&(!Object.hasOwn(choices,Number(id))||pending[Number(id)]));
  const unreviewedSuggestions=Object.entries(displayed).filter(([id,target])=>target&&!Object.hasOwn(choices,Number(id))).length;
  const pendingCount=Object.values(pending).filter(Boolean).length;
  const selected=p?.sources.filter(v=>choices[v.source.location_id]).map(v=>({...v.source,track_mbid:choices[v.source.location_id]}))??[];
  const targets=p?.import.source.media?.flatMap(m=>m.tracks??[])??[];
  const undecided=p?.sources.filter(s=>!Object.hasOwn(choices,s.source.location_id)).length??0;
  const unresolved=selected.length!==Object.values(choices).filter(Boolean).length||new Set(selected.map(s=>s.track_mbid)).size!==selected.length||selected.some(s=>targets.filter(t=>t.id===s.track_mbid).length!==1);
  return {current,suggestions,displayed,batchable,unreviewedSuggestions,pendingCount,selected,unresolved,undecided,ready:current&&!undecided&&!unreviewedSuggestions&&!pendingCount&&!unresolved&&ack};
}

// 恢复时只恢复明确的排除与选择；未操作的行不能默认为已排除。
export function ordinaryReviewDraftChoices(p:UngroupedMBPreview,draft:{mappings:(Source["source"]&{track_mbid:string})[];unassociated?:Source["source"][]}):Record<number,string>{
  const key=(s:Source["source"])=>`${s.location_id}:${s.original_file_id}:${s.version_id}`;
  const valid=new Set(p.sources.map(s=>key(s.source)));
  const targets=p.import.source.media?.flatMap(m=>m.tracks??[])??[];
  const usedSources=new Set<string>(), usedTargets=new Set<string>();
  const choices:Record<number,string>={};
  for(const source of draft.unassociated??[]){
    const k=key(source);
    if(!valid.has(k)||usedSources.has(k))throw Error("原排除证据已变化，请重新审核");
    usedSources.add(k);choices[source.location_id]="";
  }
  for(const source of draft.mappings){
    const k=key(source);
    if(!valid.has(k)||usedSources.has(k)||usedTargets.has(source.track_mbid)||targets.filter(t=>t.id===source.track_mbid).length!==1)throw Error("原对应证据已变化，请重新审核");
    usedSources.add(k);usedTargets.add(source.track_mbid);choices[source.location_id]=source.track_mbid;
  }
  return choices;
}

// 人工批量审核的候选不进入普通可靠建议；当前唯一碟轨位置仅供用户明确采用。
export function ordinaryManualCandidates(p:UngroupedMBPreview|undefined,choices:Record<number,string>,pending:Record<number,boolean>,scope:number[]){
  const result:Record<number,string>={};
  if(!ordinaryPreviewCurrent(p))return result;
  const media=p.import.source.media??[],options=media.flatMap(m=>(m.tracks??[]).map(t=>({medium:m,track:t})));
  const suggestions=ordinaryExternalSuggestions(p),displayed=selectOrdinarySuggestions(suggestions,choices);
  const complete=(m:Medium)=>positive(m.position)&&media.filter(v=>v.position===m.position).length===1&&positive(m["track-count"])&&m["track-count"]===m.tracks?.length&&(m["track-offset"]??0)===0;
  for(const id of new Set(scope)){
    const source=p.sources.find(v=>v.source.location_id===id);
    if(!source||choices[id]===""||choices[id]&&!pending[id])continue;
    const target=choices[id];
    if(!target&&(!positive(source.disc)||!positive(source.track)||p.sources.filter(v=>v.disc===source.disc&&v.track===source.track).length!==1))continue;
    const candidates=options.filter(o=>complete(o.medium)&&(target?o.track.id===target:o.medium.position===source.disc&&o.track.position===source.track));
    if(candidates.length!==1)continue;
    const t=candidates[0].track.id;
    if(!t||options.filter(o=>o.track.id===t).length!==1||suggestions[id]?.target===t||Object.entries(displayed).some(([n,v])=>Number(n)!==id&&v===t))continue;
    result[id]=t;
  }
  const duplicates=Object.values(result).filter((id,i,all)=>all.indexOf(id)!==i);
  return Object.fromEntries(Object.entries(result).filter(([,id])=>!duplicates.includes(id)));
}
