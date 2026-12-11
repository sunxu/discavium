import { useEffect, useState } from "react";
import type { Archive, FileEntry, MemberEvidence } from "./api";
import { Button } from "./ui";
import { Paged, Status, coverageLabel, useLoad } from "./common";
import { holdingLabel, sourceLabel } from "./collection";
import { memberEvidenceHeaders, memberEvidenceCells } from "./member-evidence";

type Summary=Archive&{member_count:number;release_count:number;release_id:number|null;release_title:string|null;release_edition:string|null;release_coverage:string|null;additional_source:boolean};
type RelatedRelease={id:number;title:string;edition:string|null;coverage:string};

function observationLabel(value:string){
  switch(value){
    case "observed_unverified": return "已观察，未校验";
    case "unseen_unverified": return "本次未观察到，尚未核实";
    default: return "未知登记观察";
  }
}
function Observation({value}:{value:string}){return <span title={value}>{observationLabel(value)}</span>;}

function MemberLocations({member}:{member:MemberEvidence}){
  const [open,setOpen]=useState(false);
  return <details onToggle={e=>setOpen(e.currentTarget.open)}><summary>查看全部登记位置（{member.location_count}）</summary>{open&&<Paged<FileEntry> path={"/files?original_file_id="+member.original_file_id} id={v=>v.location_id} headers={["存储 / 相对路径","登记观察","位置 / 版本"]} layout={{label:"登记位置（可横向滚动）",minWidth:320,columns:[52,30,18]}} cells={v=>[<span className="[overflow-wrap:anywhere]">存储 #{v.storage_id} · {v.relative_path}</span>,<Observation value={v.observation_state}/>,`#${v.location_id} / #${v.version_id}`]}/>}</details>;
}

function Facts({v}:{v:Summary}){
  return <><p className="text-sm text-muted-foreground">{sourceLabel(v.source_kind)} · {v.member_count} 个活动成员 · {holdingLabel(v.collection_state)}</p>
    <p className="text-sm">{v.release_count===0?"尚未识别发行":v.release_count===1?v.release_title:"已关联 "+v.release_count+" 个发行版"}</p>
    {v.release_count===1&&v.release_id!==null&&<p className="text-sm break-words">发行版 #{v.release_id} · {v.release_edition??"版本未知"} · {coverageLabel(v.release_coverage??"unknown")}</p>}
    {v.additional_source&&<p className="text-sm text-amber-700">附加音源待确认 · 保留原固定来源</p>}</>;
}

export function ResourceBrowse({revision,disabled,openArchive,openRelease}:{revision:number;disabled:boolean;openArchive:(id:number,review?:boolean)=>void;openRelease:(id:number)=>void}){
  const [history,setHistory]=useState([0]);
  const result=useLoad<Summary[]>("/archives/browse?limit=50&after="+history[history.length-1]);
  useEffect(()=>{if(revision)result.reload();},[revision]);
  const rows=result.data;
  return <><Status error={result.error} loading={!rows}/>
    {rows&&<><ul aria-label="原始资源列表" className="divide-y divide-border">{rows.map(v=><li key={v.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
      <div className="min-w-0 flex-1"><button type="button" disabled={disabled} className="text-left font-semibold text-primary hover:underline break-words" onClick={()=>openArchive(v.id)}>{v.name}</button><Facts v={v}/></div>
      <Button variant="outline" disabled={disabled} onClick={()=>v.release_count===1&&v.release_id!==null?openRelease(v.release_id):openArchive(v.id,v.release_count===0)}>{v.release_count===0?"识别发行资料":v.release_count===1?"查看发行资料":"查看各发行版"}</Button>
    </li>)}</ul>{!rows.length&&<p className="py-4 text-sm text-muted-foreground">{history.length===1?"尚未登记原始资源。从导入音乐选择已登记目录，审核候选后登记。":"暂无更多原始资源。"}</p>}</>}
    <div className="mt-3 flex gap-2"><Button variant="outline" disabled={disabled||history.length===1||!rows} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页</Button><Button variant="outline" disabled={disabled||!rows||rows.length<50} onClick={()=>{const last=rows?.at(-1);if(last)setHistory(v=>[...v,last.id]);}}>下一页</Button><Button variant="outline" disabled={disabled} onClick={result.reload}>刷新</Button></div>
  </>;
}

export function ResourceSummary({archiveID,revision,openRelease}:{archiveID:number;revision:number;openRelease:(id:number)=>void}){
  const result=useLoad<Summary>("/archives/"+archiveID+"/browse");
  useEffect(()=>{if(revision)result.reload();},[revision]);
  const v=result.data;
  return <div className="mt-3 space-y-2"><Status error={result.error} loading={!v}/>
    {v&&<><h3 className="text-xl font-semibold break-words">{v.name}</h3><Facts v={v}/>
      {v.release_count===1&&v.release_id!==null&&<Button onClick={()=>openRelease(v.release_id!)}>查看发行资料</Button>}
      {v.release_count>1&&<Paged<RelatedRelease> key={v.id} refreshKey={revision} path={"/archives/"+v.id+"/related-releases"} id={r=>r.id} headers={["发行资料","版本","人工归属范围"]} layout={{label:"关联发行版（可横向滚动）",minWidth:520,columns:[50,25,25]}} cells={r=>[<div><Button variant="outline" className="w-full min-w-0 justify-start whitespace-normal text-left [overflow-wrap:anywhere]" onClick={()=>openRelease(r.id)}>{r.title}</Button><p className="text-xs text-muted-foreground">发行版 #{r.id}</p></div>,r.edition??"未知",coverageLabel(r.coverage)]}/>}
      <section aria-label="已登记成员及来源" className="space-y-2">
        <h4 className="font-medium">已登记成员及来源</h4>
        <p className="text-sm text-muted-foreground">只读登记证据，不代表现场可用性；已解除成员仅为历史。多位置不自动选择固定来源。</p>
        <Paged<MemberEvidence> key={v.id} refreshKey={revision} path={"/archives/"+v.id+"/member-evidence"} id={m=>m.id} headers={memberEvidenceHeaders} layout={{label:"成员证据（可横向滚动）",minWidth:920,columns:[40,9,11,20,20]}} cells={m=>{const cells=memberEvidenceCells(m);return [<div className="break-words">{m.location_count>0&&<p className="text-xs text-muted-foreground">存储 #{m.storage_id} · 相对路径</p>}{cells[0]}{m.location_count>1&&<MemberLocations member={m}/>}</div>,cells[1],cells[2],<div>{m.ended_at?"已解除":"已确认"}<div>{m.location_count===1?<Observation value={m.observation_state}/>:"未知 / 待选择"}</div></div>,cells[4]];}} emptyMessage="暂无已登记成员。"/>
      </section>
    </>}
    <Button variant="outline" onClick={result.reload}>刷新档案摘要</Button>
  </div>;
}
