// 单曲审核资格独立于页面控件与服务端提交；只有当前证据和明确选择才可生成映射。
export type CUETrackChoice={target:number;status:"suggested"|"manual-pending"|"manual"|"reviewed"|"stale"|"unmatched";evidence?:string};
export type CUETrackChoices=Record<number,CUETrackChoice>;
export type CUETrackEvidence={number:number;eligible:number[];fingerprint:(target:number)=>string;suggestion?:number};

export function reconcileCUEChoices(prior:CUETrackChoices,rows:CUETrackEvidence[]):CUETrackChoices{
  const result:CUETrackChoices={};
  for(const row of rows){
    const old=prior[row.number];
    if(!old){
      const target=row.suggestion??0;
      if(target&&row.eligible.includes(target))result[row.number]={target,status:"suggested",evidence:row.fingerprint(target)};
      continue;
    }
    if(!old.target){result[row.number]={target:0,status:"unmatched"};continue;}
    if(!row.eligible.includes(old.target)){result[row.number]={target:old.target,status:"stale"};continue;}
    const evidence=row.fingerprint(old.target);
    result[row.number]={target:old.target,evidence,status:old.status==="manual-pending"?"manual-pending":old.evidence===evidence&&(old.status!=="suggested"||row.suggestion===old.target)?old.status:"stale"};
  }
  // 原曲位消失不能使已选目标静默变成未关联；保留失效选择，等待明确放弃。
  for(const [number,choice] of Object.entries(prior))if(!rows.some(row=>row.number===Number(number)))result[Number(number)]=choice.target>0?{target:choice.target,status:"stale"}:{target:0,status:"unmatched"};
  return result;
}
export function selectCUETrack(choices:CUETrackChoices,number:number,target:number):CUETrackChoices{
  if(choices[number]?.target===target&&(target!==0||choices[number]?.status==="unmatched"))return choices;
  return {...choices,[number]:{target,status:target?"manual-pending":"unmatched"}};
}
export function reviewCUETrack(choices:CUETrackChoices,row:CUETrackEvidence):CUETrackChoices{
  const current=choices[row.number];
  if(!current?.target||!row.eligible.includes(current.target)||current.evidence!==row.fingerprint(current.target))return choices;
  if(current.status!=="manual-pending"&&current.status!=="stale"&&current.status!=="suggested")return choices;
  return {...choices,[row.number]:{...current,status:current.status==="manual-pending"?"manual":"reviewed"}};
}
export function cueChoiceEligible(choice:CUETrackChoice|undefined,row:CUETrackEvidence):boolean{
  return !!choice?.target&&["suggested","manual","reviewed"].includes(choice.status)&&row.eligible.includes(choice.target)&&choice.evidence===row.fingerprint(choice.target);
}
export function cueApprovedMappings(choices:CUETrackChoices,rows:CUETrackEvidence[],previewCurrent:boolean){
  if(!previewCurrent)return [];
  const selected=rows.filter(r=>cueChoiceEligible(choices[r.number],r)).map(r=>({number:r.number,track_id:choices[r.number].target}));
  return selected.filter(m=>selected.filter(v=>v.track_id===m.track_id).length===1&&selected.filter(v=>v.number===m.number).length===1);
}

// 已审核草稿只恢复明确记录的集合，不能把未提交的强匹配建议重新选回。
export function restoreCUEChoices(mappings:{number:number;track_id:number}[],rows:CUETrackEvidence[]):CUETrackChoices{
  const prior:CUETrackChoices=Object.fromEntries(rows.map(row=>{
    const target=mappings.find(m=>m.number===row.number)?.track_id??0;
    return [row.number,target?{target,status:"reviewed" as const,evidence:row.fingerprint(target)}:{target:0,status:"unmatched" as const}];
  }));
  for(const mapping of mappings)if(!rows.some(row=>row.number===mapping.number))prior[mapping.number]={target:mapping.track_id,status:"stale"};
  return reconcileCUEChoices(prior,rows);
}

// 明确选中的目标不能在最终确认时静默降为未关联。
export function unresolvedCUESelections(choices:CUETrackChoices,approved:{number:number;track_id:number}[]):number[]{
  return Object.entries(choices).filter(([number,choice])=>choice.target>0&&!approved.some(v=>v.number===Number(number)&&v.track_id===choice.target)).map(([number])=>Number(number));
}

// 明确变更来源时立即撤销受影响选择；重新取得相同证据也不能自动恢复审核。
export function revokeCUEChoices(choices:CUETrackChoices,affected:(number:number)=>boolean):CUETrackChoices{
  return Object.fromEntries(Object.entries(choices).map(([number,choice])=>[number,choice.target>0&&affected(Number(number))?{target:choice.target,status:"stale" as const}:choice]));
}
