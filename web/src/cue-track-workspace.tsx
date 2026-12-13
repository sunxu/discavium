import type { ReactNode } from "react";
import { Button, Input } from "./ui";
import { TrackReviewWorkspace } from "./track-review-workspace";

export type CUEWorkspaceRow={number:number;title:string;interval:string;target:string;category:"suggested"|"reviewed"|"selected"|"pending"|"conflict"|"unmatched";status:string;reason?:string;sourceDuration?:string;targetDuration?:string;targetIdentity?:string};
export const visibleCUEWorkspaceRows=(rows:CUEWorkspaceRow[],filter:string,query:string)=>rows.filter(r=>(filter==="all"||filter==="conflict"&&["conflict","unmatched"].includes(r.category)||filter==="reviewed"&&r.category==="selected"||r.category===filter)&&(!query.trim()||(String(r.number)+" "+r.title).normalize("NFC").toLowerCase().includes(query.trim().normalize("NFC").toLowerCase())));
export function CUETrackWorkspace({rows,filter,query,onFilter,onQuery,selected,onSelect,detail,onDetail,disabled,actions}:{rows:CUEWorkspaceRow[];filter:string;query:string;onFilter:(v:string)=>void;onQuery:(v:string)=>void;selected:number[];onSelect:(v:number[])=>void;detail?:number;onDetail:(number:number,button:HTMLButtonElement)=>void;disabled:boolean;actions?:ReactNode}){
  const count=(category:string)=>rows.filter(r=>r.category===category).length;
  const visible=visibleCUEWorkspaceRows(rows,filter,query);
  const visibleIDs=new Set(visible.map(r=>r.number));
  const toggle=(number:number,checked:boolean)=>onSelect(checked?[...new Set([...selected,number])]:selected.filter(n=>n!==number));
  return <TrackReviewWorkspace label="曲目对应概况" summary={<><strong>{rows.length} 首 · {count("suggested")} 可靠建议 · {count("reviewed")} 已审核{count("selected")>0?" · "+count("selected")+" 明确新增":""} · {count("pending")} 待审核 · {count("conflict")+count("unmatched")} 冲突 / 未匹配</strong><p>建议不等于正式关系。</p></>}
    actions={<>{actions}{selected.length>0&&<Button variant="outline" disabled={disabled} onClick={()=>onSelect([])}>取消批量选择</Button>}</>}
    tools={<><div role="group" aria-label="曲目筛选" className="flex flex-wrap gap-1">{[["all","全部",rows.length],["suggested","建议",count("suggested")],["reviewed",count("selected")?"已审核 / 新增":"已审核",count("reviewed")+count("selected")],["pending","待审核",count("pending")],["conflict","冲突 / 未匹配",count("conflict")+count("unmatched")]].map(([key,label,n])=><Button key={key} variant={filter===key?"default":"outline"} aria-pressed={filter===key} onClick={()=>onFilter(String(key))}>{label} {n}</Button>)}</div><Input aria-label="搜索曲目" type="search" placeholder="搜索曲号或曲目标题" value={query} onChange={e=>onQuery(e.target.value)}/><label className="text-sm"><input type="checkbox" aria-label="选择当前筛选的全部曲目" checked={visible.length>0&&visible.every(r=>selected.includes(r.number))} disabled={disabled||!visible.length} onChange={e=>onSelect(e.target.checked?[...new Set([...selected,...visibleIDs])]:selected.filter(n=>!visibleIDs.has(n)))}/> 选择当前筛选的全部曲目</label><span className="text-xs text-muted-foreground">已选 {selected.length} 首（含筛选外选择） · 当前 {visible.length} 首</span></>}
    rows={visible.map(r=>({id:r.number,current:detail===r.number,selected:selected.includes(r.number),
      position:<label className="flex items-start gap-1"><input type="checkbox" aria-label={"选择批量审核 CUE 曲目 "+r.number} disabled={disabled} checked={selected.includes(r.number)} onChange={e=>toggle(r.number,e.target.checked)}/><strong>{r.number}</strong></label>,
      source:<><strong>{r.title}</strong><p className="text-xs text-muted-foreground">{r.sourceDuration??"来源时长见证据"}</p><details><summary>物理区间</summary><p>{r.interval}</p></details></>,
      target:<><strong>{r.target}</strong><p className="text-xs text-muted-foreground">{r.targetDuration??"目标时长见证据"}</p>{r.targetIdentity&&<p className="break-all text-xs">{r.targetIdentity}</p>}</>,
      state:<><strong className="cue-track-state" data-category={r.category}>{r.status}</strong>{r.reason&&<p className="text-xs">{r.reason}</p>}<Button variant="outline" aria-label={"查看 CUE 曲目 "+r.number+" 证据"} aria-expanded={detail===r.number} onClick={e=>onDetail(r.number,e.currentTarget)}>查看证据</Button></>
    }))}/>;
}
