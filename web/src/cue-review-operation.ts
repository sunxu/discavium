// 同一逐曲操作事实供预览和冻结确认使用；身份与显示名称不可互相替代。
import type { Disc, Release, Track } from "./api";
import type { UngroupedCUEMBPreview, UngroupedCUEMBRow } from "./musicbrainz-query";
import type { PreviewTrack, Inspection } from "./cue-review";
import type { UngroupedCUEPlanRequest } from "./archive-batch";

export type CUEOperation={source:string;target:string;selected:boolean;operation:string;evidence:string;targetSummary?:string;reasonSummary?:string};
type SourcePlan={request:UngroupedCUEPlanRequest;cue_sha256:string;decoded_encoding:string;rate:number;bits:number;samples:PreviewTrack[];document:Inspection["document"];audio_evidence:{frame_evidence_sha256:string}[]};
export function sourceDependencies(plan:SourcePlan,number:number):number[]{
  const sample=plan.samples.find(x=>x.number===number),raw=plan.document.tracks.filter(x=>x.number===number);
  return [...new Set([...(sample?.spans??[]).map(x=>x.Source),...raw.flatMap(x=>[x.file,...(x.indexes??[]).map(i=>i.file)])].filter((x):x is number=>typeof x==="number"&&x>=0))].sort((a,b)=>a-b);
}
export function sourceFingerprint(plan:SourcePlan,number:number):string{
  const sources=[plan.request.audio,...(plan.request.additional_audio??[])];
  return JSON.stringify([plan.request.cue,plan.cue_sha256,plan.decoded_encoding,plan.request.mode,plan.rate,plan.bits,plan.samples.find(x=>x.number===number),plan.document.tracks.filter(x=>x.number===number),sourceDependencies(plan,number).map(i=>[i,sources[i],plan.audio_evidence[i]?.frame_evidence_sha256])]);
}
export function externalFingerprint(plan:SourcePlan,preview:UngroupedCUEMBPreview,medium:number,number:number,row:UngroupedCUEMBRow):string{
  const {media,...release}=preview.import.source;
  const disc=media?.find(m=>m.position===medium);
  const target=disc?.tracks?.find(t=>t.id===row.external_track_id);
  // Cross-position mappings must not inherit another source track's title/duration comparison.
  const comparison=row.cue_number===number?[row.cue_number,row.title_state,row.duration_state]:null;
  return JSON.stringify([sourceFingerprint(plan,number),release,preview.import.release,medium,disc?.format,disc?.["track-count"],row.external_track_id,row.raw_position,row.external_title,row.external_duration_ms,row.position_state,comparison,target]);
}
export function localTargetLabel(release:Release,disc:Disc,track:Track,added=false):string{
  return `${release.title} · ${release.id?"发行 #"+release.id:"待新建发行"} · ${release.edition??"版本未提供"} · 碟 ${disc.number??disc.raw_number??"未知"}${disc.id?" (#"+disc.id+")":""} / 轨 ${track.number??track.raw_number??"未知"} · ${track.title??"标题未提供"}${added?"（拟新增）":" · 曲目 #"+track.id}`;
}
export function externalTargetLabel(preview:UngroupedCUEMBPreview,medium:number,row:UngroupedCUEMBRow):string{
  const release=preview.import.source;
  return `${release.title} · Release MBID ${release.id} · 碟 ${medium} / 轨 ${row.raw_position??"未知"} · ${row.external_title??"标题未提供"} · Track MBID ${row.external_track_id??"未知"}`;
}
export function revokeExternalFileReviews(reviews:Record<number,string>,plan:SourcePlan|undefined,file?:number):Record<number,string>{
  return Object.fromEntries(Object.entries(reviews).map(([n,v])=>[n,file===undefined||!plan||sourceDependencies(plan,Number(n)).includes(file)?"stale":v]));
}

// 占用是明确的业务限制；标题不同或未知只是待人工核查的证据。
export function localCandidateReason(t:{existing:{track:Track;active_links:number}[]},titles:string[]):string|undefined{
  const occupied=t.existing.filter(v=>v.active_links>0);
  if(occupied.length)return "已有音频关系，不覆盖（"+occupied.map(v=>"曲目 #"+v.track.id+"："+v.active_links+" 条活动关系").join("；")+"）";
  if(t.existing.length!==1)return undefined;
  const title=titles.length===1?titles[0].trim().normalize("NFC"):"",target=(t.existing[0].track.title??"").trim().normalize("NFC");
  if(!title||!target)return "来源或目标标题未提供唯一值，须人工审核";
  if(title!==target)return "来源与目标标题不同，须人工审核";
  return undefined;
}
