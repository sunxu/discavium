import type { Inspection, PreviewTrack } from "./cue-review";
import type { UngroupedCUEMBPreview } from "./musicbrainz-query";

// 冻结 DESIGN §9：全局来源与目标唯一，逐轨独立判断。结果只是草稿建议。
export function externalStrongMappings(plan:{token:string;rate:number;samples:PreviewTrack[];document:Inspection["document"]},preview:UngroupedCUEMBPreview,medium:number,sourcesUnique:boolean):Record<number,string>{
  if(!sourcesUnique||!medium||!preview.review_key||preview.existing_release_id||preview.plan_token!==plan.token||plan.rate<=0||plan.document.issues.some(v=>v.code!=="invalid_rem"))return {};
  const discs=preview.import.source.media?.filter(v=>v.position===medium)??[];
  const comparisons=preview.comparisons.filter(v=>v.medium_position===medium);
  if(discs.length!==1||comparisons.length!==1)return {};
  const disc=discs[0],rows=comparisons[0].rows,targets=disc.tracks??[];
  // 返回列表不完整时不能证明目标唯一；CUE 自身与完整目标列表轨数不同不构成全局阻断。
  if(!targets.length||disc["track-count"]!==targets.length||(disc["track-offset"]??0)!==0)return {};
  const out:Record<number,string>={};
  for(const sample of plan.samples){
    const n=sample.number;
    if(n<=0||!sample.confirmable||sample.samples<=0||plan.samples.filter(v=>v.number===n).length!==1)continue;
    const raw=plan.document.tracks.filter(v=>v.number===n),target=targets.filter(v=>v.position===n),match=rows.filter(v=>v.cue_number===n);
    if(raw.length!==1||raw[0].kind.toUpperCase()!=="AUDIO"||target.length!==1||match.length!==1)continue;
    const row=match[0],t=target[0],titles=raw[0].fields.filter(v=>v.key==="TITLE");
    const title=titles.length===1?titles[0].value.trim().normalize("NFC"):"";
    if(!title||title!==(t.title??"").trim().normalize("NFC")||title!==(row.external_title??"").trim().normalize("NFC"))continue;
    if(!t.id||row.external_track_id!==t.id||row.position_state!=="position_equal"||targets.filter(v=>v.id===t.id).length!==1||rows.filter(v=>v.external_track_id===t.id).length!==1)continue;
    if(row.samples!==sample.samples||row.rate!==plan.rate||row.duration_state==="different")continue;
    if(t.length!=null&&(row.external_duration_ms!==t.length||!["equal_at_reported_precision","within_source_precision"].includes(row.duration_state)))continue;
    if(t.length==null&&row.external_duration_ms!=null)continue;
    out[n]=t.id;
  }
  return out;
}

// 批选只表示动作范围，不占用目标；明确选择时才补入尚未被占用的强匹配。
export function externalStrongSelection(suggestions:Record<number,string>,mappings:Record<number,string>,scope:number[]){
  const numbers=[...new Set(scope)];
  const available=numbers.filter(n=>!!suggestions[n]&&(!Object.hasOwn(mappings,n)||mappings[n]===suggestions[n])&&!Object.entries(mappings).some(([other,id])=>Number(other)!==n&&id===suggestions[n]));
  const selected=available.filter(n=>mappings[n]===suggestions[n]);
  return {available,selected,excluded:numbers.filter(n=>!selected.includes(n))};
}

// 人工批量候选不是强匹配建议：只提出当前唯一的同位置目标，或保留已明确改选的目标。
// 只有明确的范围确认才使用这些 ID；排除、已占用及模糊目标永远不自动补齐。
export function externalManualCandidates(plan:{token:string;samples:PreviewTrack[]},preview:UngroupedCUEMBPreview,medium:number,mappings:Record<number,string>,strong:Record<number,string>,scope:number[],reviewed:(n:number,id:string)=>boolean){
  const media=preview.import.source.media??[];
  const discs=media.filter(m=>m.position===medium),comparisons=preview.comparisons.filter(c=>c.medium_position===medium);
  const disc=discs[0],rows=comparisons[0]?.rows??[],targets=disc?.tracks??[],all=media.flatMap(m=>m.tracks??[]);
  const valid=!!medium&&!!preview.review_key&&!preview.existing_release_id&&preview.plan_token===plan.token&&discs.length===1&&comparisons.length===1&&targets.length>0&&disc["track-count"]===targets.length&&(disc["track-offset"]??0)===0;
  const choices:Record<number,string>={},blocked:Record<number,string>={};
  for(const n of new Set(scope)){
    const samples=plan.samples.filter(s=>s.number===n&&n>0&&s.confirmable&&s.samples>0);
    if(!valid||samples.length!==1||plan.samples.filter(s=>s.number===n).length!==1){blocked[n]="来源或当前目标证据不可确认";continue;}
    if(mappings[n]===""){blocked[n]="已明确保持未关联";continue;}
    const id=mappings[n];
    const possible=rows.filter(r=>r.external_track_id&&r.position_state!=="ambiguous"&&(id?r.external_track_id===id:r.cue_number===n&&r.position_state==="position_equal"));
    if(possible.length!==1){blocked[n]="没有唯一目标，请逐项消歧";continue;}
    const row=possible[0],target=row.external_track_id!;
    if(rows.filter(r=>r.external_track_id===target).length!==1||targets.filter(t=>t.id===target).length!==1||all.filter(t=>t.id===target).length!==1||(!id&&(targets.filter(t=>t.position===n).length!==1||targets.find(t=>t.id===target)?.position!==n))){blocked[n]="目标曲位或身份不唯一";continue;}
    if(Object.entries(mappings).some(([other,v])=>Number(other)!==n&&v===target)){blocked[n]="目标已被其他曲目选择";continue;}
    if(reviewed(n,target)){blocked[n]="已明确审核";continue;}
    if(strong[n]===target){blocked[n]="可靠建议，请使用强匹配审核";continue;}
    choices[n]=target;
  }
  for(const [n,id] of Object.entries(choices))if(Object.values(choices).filter(v=>v===id).length!==1)blocked[Number(n)]="批量范围内目标重复";
  for(const n of Object.keys(blocked))delete choices[Number(n)];
  return {choices,blocked};
}
