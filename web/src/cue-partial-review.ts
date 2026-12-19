// Partial source review is distinct from a successful complete FILE check.
// Server evidence never silently restores a previously excluded FILE or mapping.
import type { UngroupedCUEPlanRequest } from "./archive-batch";
import type { Binding, PreviewTrack } from "./cue-review";

export type PartialPlanEvidence = {request:UngroupedCUEPlanRequest;token:string;cue_sha256:string;decoded_encoding:string;rate:number;bits:number;samples:PreviewTrack[];audio_evidence:{path:string;frame_evidence_sha256:string}[]};
export type CUEAvailability = {global_blocked:boolean;files:{index:number;path:string;state:string}[];tracks:{number:number;dependencies:number[];blocked:boolean}[]};
const digest=(s:unknown)=>typeof s==="string"&&/^[0-9a-f]{64}$/.test(s);
const same=(a:unknown,b:unknown)=>JSON.stringify(a)===JSON.stringify(b);
function deps(t:PreviewTrack){return [...new Set(t.spans.filter(s=>s.Source>=0).map(s=>s.Source))].sort((a,b)=>a-b);}
export function checkedPartialFiles(plan:PartialPlanEvidence,report:CUEAvailability):number[]{
  if(plan.request.excluded_audio?.length||!Array.isArray(report.files)||!Array.isArray(report.tracks)||report.files.length!==plan.audio_evidence.length||report.tracks.length!==plan.samples.length)throw Error("FILE 核查证据范围不一致");
  const excluded:number[]=[];
  report.files.forEach((f,i)=>{if(f.index!==i||f.path!==plan.audio_evidence[i].path||!["verified","requires_recheck"].includes(f.state))throw Error("FILE 核查身份不一致");if(f.state==="requires_recheck")excluded.push(i);});
  for(const t of plan.samples){const rows=report.tracks.filter(r=>r.number===t.number);if(rows.length!==1||!Array.isArray(rows[0].dependencies)||!same(rows[0].dependencies,deps(t))||rows[0].blocked!==(!t.confirmable||t.number<=0||deps(t).some(i=>excluded.includes(i))))throw Error("FILE 物理依赖核查不一致");}
  if(report.global_blocked!==!report.tracks.some(t=>t.number>0&&!t.blocked))throw Error("FILE 核查结果不一致");
  return excluded;
}
export function verifyPartialPlan(prior:PartialPlanEvidence,next:PartialPlanEvidence,excluded:number[]):void{
  if(!excluded.length||excluded.length>=prior.audio_evidence.length||excluded.some((n,i)=>!Number.isInteger(n)||n<0||n>=prior.audio_evidence.length||(i>0&&n<=excluded[i-1])))throw Error("局部 FILE 排除范围无效");
  const normal=(q:UngroupedCUEPlanRequest)=>[q.cue,q.audio,q.additional_audio??[],q.target_disc_id??0,q.mode,q.encoding??"",q.show_short_htoa];
  if(!same(normal(prior.request),normal(next.request))||!same(next.request.excluded_audio,excluded)||next.request.expected_cue_sha256!==prior.cue_sha256||next.cue_sha256!==prior.cue_sha256||next.decoded_encoding!==prior.decoded_encoding||next.rate!==prior.rate||next.bits!==prior.bits||!digest(next.token)||next.token===prior.token||next.audio_evidence.length!==prior.audio_evidence.length||next.samples.length!==prior.samples.length)throw Error("局部计划的固定身份已变化");
  for(const [i,v] of next.audio_evidence.entries())if(v.path!==prior.audio_evidence[i].path||(excluded.includes(i)?v.frame_evidence_sha256!=="":!digest(v.frame_evidence_sha256)||v.frame_evidence_sha256!==prior.audio_evidence[i].frame_evidence_sha256))throw Error("未排除 FILE 的实际音频证据已变化");
  for(const t of prior.samples){const rows=next.samples.filter(v=>v.number===t.number);if(rows.length!==1||rows[0].samples!==t.samples||!same(rows[0].spans,t.spans)||rows[0].confirmable!==(t.confirmable&&!deps(t).some(i=>excluded.includes(i))))throw Error("局部计划的采样区间或资格已变化");}
  if(!next.samples.some(t=>t.number>0&&t.confirmable))throw Error("没有可独立确认的曲目");
}
// Only an explicit partition can be frozen; no unselected row is silently omitted.
export function partialDisposition(samples:PreviewTrack[],mapped:number[],explicitOmitted:number[]):number[]|undefined{
  const rows=samples.filter(t=>t.number>0), known=new Set(rows.map(t=>t.number));
  if(!mapped.length||known.size!==rows.length||new Set(mapped).size!==mapped.length||new Set(explicitOmitted).size!==explicitOmitted.length||mapped.some(n=>!rows.some(t=>t.number===n&&t.confirmable))||explicitOmitted.some(n=>!known.has(n)||mapped.includes(n))||mapped.length+explicitOmitted.length!==rows.length)return undefined;
  return [...explicitOmitted].sort((a,b)=>a-b);
}

// The source block is independent of the selected edition, target disc and preview token.
// Store only the bound source identities and CUE digest; never store a usable preview.
export type CUEBlockedFiles={cue:UngroupedCUEPlanRequest["cue"];cueSHA256:string;bindings:{index:number;source?:UngroupedCUEPlanRequest["audio"]}[]};
const sourceEqual=(a:UngroupedCUEPlanRequest["audio"],b:UngroupedCUEPlanRequest["audio"])=>a.location_id===b.location_id&&a.original_file_id===b.original_file_id&&a.version_id===b.version_id;
export function blockedFiles(plan:PartialPlanEvidence,excluded:number[]):CUEBlockedFiles|undefined{
  if(!excluded.length)return undefined;
  const audio=[plan.request.audio,...(plan.request.additional_audio??[])];
  if(!digest(plan.cue_sha256)||excluded.some((i,n)=>!Number.isInteger(i)||i<0||i>=audio.length||(n>0&&i<=excluded[n-1])))throw Error("FILE 核查身份无效");
  return {cue:plan.request.cue,cueSHA256:plan.cue_sha256,bindings:excluded.map(index=>({index,source:audio[index]}))};
}
export function retainBlockedFiles(lock:CUEBlockedFiles|undefined,request:UngroupedCUEPlanRequest,cueSHA256:string):UngroupedCUEPlanRequest{
  if(!lock||lock.cue.original_file_id!==request.cue.original_file_id)return request;
  if(!sourceEqual(lock.cue,request.cue))throw Error("CUE 固定身份已变化，请重新核查 FILE");
  const audio=[request.audio,...(request.additional_audio??[])];
  if(lock.cueSHA256!==cueSHA256||lock.bindings.some(b=>!b.source||!audio[b.index]||!sourceEqual(audio[b.index],b.source)))throw Error("原 FILE 核查身份已变化，请明确重新绑定");
  if(lock.bindings.length>=audio.length)throw Error("全部 FILE 需要重新核查，不能部分提交");
  return {...request,excluded_audio:lock.bindings.map(b=>b.index),expected_cue_sha256:lock.cueSHA256};
}
export function explicitlyRebindFile(lock:CUEBlockedFiles|undefined,index:number,selected:UngroupedCUEPlanRequest["audio"]|undefined):CUEBlockedFiles|undefined{
  if(!lock||!selected)return lock;
  const bindings=lock.bindings.filter(b=>b.index!==index);
  return bindings.length?{...lock,bindings}:undefined;
}

// An unresolved FILE has no fixed audio identity. It cannot be used even in a
// partial plan until an explicit binding is made. Preserve it across inspections.
export function inspectedCUEBlock(prior:CUEBlockedFiles|undefined,cue:UngroupedCUEPlanRequest["cue"],cueSHA256:string,bindings:string[]):CUEBlockedFiles|undefined{
  const previous=prior&&prior.cue.original_file_id===cue.original_file_id?prior:undefined;
  const changed=!!previous&&(!sourceEqual(previous.cue,cue)||previous.cueSHA256!==cueSHA256);
  const current=bindings.flatMap((v,index)=>{
    const old=previous?.bindings.find(b=>b.index===index);
    return changed||!v?[{index}]:old?[old]:[];
  });
  return current.length?{cue,cueSHA256,bindings:current}:undefined;
}

// Removing or replacing a registered member revokes that member's explicit
// FILE rebind marker; merely selecting it again as a generic audio member is
// not a new FILE-specific choice. Independent markers stay intact.
export function revokeRegisteredRebind(rebound:Record<number,Binding>,memberID:number):Record<number,Binding>{
  return Object.fromEntries(Object.entries(rebound).filter(([,binding])=>binding.member_id!==memberID));
}
