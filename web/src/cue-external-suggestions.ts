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
  const available=numbers.filter(n=>!!suggestions[n]&&(!mappings[n]||mappings[n]===suggestions[n])&&!Object.entries(mappings).some(([other,id])=>Number(other)!==n&&id===suggestions[n]));
  const selected=available.filter(n=>mappings[n]===suggestions[n]);
  return {available,selected,excluded:numbers.filter(n=>!selected.includes(n))};
}
