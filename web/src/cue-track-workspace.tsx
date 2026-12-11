import type { ReactNode } from "react";
import { Button, Input } from "./ui";

export type CUEWorkspaceRow={number:number;title:string;interval:string;target:string;category:"suggested"|"pending"|"conflict"|"unmatched";status:string;reason?:string};
export function CUETrackWorkspace({rows,filter,query,onFilter,onQuery,selected,onSelect,detail,onDetail,disabled,actions}:{rows:CUEWorkspaceRow[];filter:string;query:string;onFilter:(v:string)=>void;onQuery:(v:string)=>void;selected:number[];onSelect:(v:number[])=>void;detail?:number;onDetail:(number:number,button:HTMLButtonElement)=>void;disabled:boolean;actions?:ReactNode}){
  const count=(category:string)=>rows.filter(r=>r.category===category).length;
  const visible=rows.filter(r=>(filter==="all"||filter==="conflict"&&["conflict","unmatched"].includes(r.category)||r.category===filter)&&(!query.trim()||(String(r.number)+" "+r.title).normalize("NFC").toLowerCase().includes(query.trim().normalize("NFC").toLowerCase())));
  const visibleIDs=new Set(visible.map(r=>r.number));
  const toggle=(number:number,checked:boolean)=>onSelect(checked?[...new Set([...selected,number])]:selected.filter(n=>n!==number));
  return <section className="cue-mapping-section" aria-label="曲目对应概况">
    <header><h3>曲目对应概况</h3><p>全局结构先行判断；每首曲目独立评估。建议不等于正式关系。</p></header>
    <div className="cue-mapping-metrics">{[["来源曲目",rows.length],["建议 / 已审核",count("suggested")],["待逐项审核",count("pending")],["明确冲突",count("conflict")],["未匹配",count("unmatched")]].map(([label,n])=><div key={label}><strong>{n}</strong><span>{label}</span></div>)}</div>
    <div className="cue-mapping-toolbar"><div role="group" aria-label="曲目筛选">{[["all","全部",rows.length],["suggested","建议",count("suggested")],["pending","待审核",count("pending")],["conflict","冲突 / 未匹配",count("conflict")+count("unmatched")]].map(([key,label,n])=><Button key={key} variant={filter===key?"default":"outline"} aria-pressed={filter===key} onClick={()=>onFilter(String(key))}>{label} {n}</Button>)}</div><Input aria-label="搜索曲目" type="search" placeholder="搜索曲号或曲目标题" value={query} onChange={e=>onQuery(e.target.value)}/></div>
    <div className="cue-visible-selection"><label><input type="checkbox" aria-label="选择当前筛选的全部曲目" checked={visible.length>0&&visible.every(r=>selected.includes(r.number))} disabled={disabled||!visible.length} onChange={e=>onSelect(e.target.checked?[...new Set([...selected,...visibleIDs])]:selected.filter(n=>!visibleIDs.has(n)))}/> 选择当前筛选的全部曲目</label><span>{visible.length} 首</span></div>
    <div className="cue-track-list" aria-label="CUE 曲目对应列表"><table role="table"><thead role="rowgroup"><tr role="row"><th scope="col" role="columnheader">曲号 / 来源曲目</th><th scope="col" role="columnheader">物理区间</th><th scope="col" role="columnheader">目标曲目</th><th scope="col" role="columnheader">审核状态</th><th scope="col" role="columnheader">详情</th></tr></thead>
      <tbody role="rowgroup">{visible.map(r=><tr role="row" key={r.number} data-current={detail===r.number} data-selected={selected.includes(r.number)}>
        <th role="rowheader" scope="row"><label className="flex items-start gap-2"><input type="checkbox" aria-label={"选择批量审核 CUE 曲目 "+r.number} disabled={disabled} checked={selected.includes(r.number)} onChange={e=>toggle(r.number,e.target.checked)}/><span>{r.number} · {r.title}</span></label></th>
        <td role="cell" data-label="物理区间">{r.interval}</td><td role="cell" data-label="目标曲目">{r.target}</td><td role="cell" data-label="审核状态"><strong className="cue-track-state" data-category={r.category}>{r.status}</strong>{r.reason&&<p>{r.reason}</p>}</td>
        <td role="cell"><Button variant="outline" aria-label={"查看 CUE 曲目 "+r.number+" 证据"} aria-expanded={detail===r.number} onClick={e=>onDetail(r.number,e.currentTarget)}>查看证据</Button></td>
      </tr>)}</tbody></table>{!visible.length&&<p className="product-review-empty">没有符合条件的曲目。</p>}</div>
    <div className="cue-mapping-toolbar"><span>已选 {selected.length} 首（含筛选外选择）</span>{actions}<Button variant="outline" disabled={disabled||!selected.length} onClick={()=>onSelect([])}>取消批量选择</Button></div>
  </section>;
}
