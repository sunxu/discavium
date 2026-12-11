import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Button } from "./ui";
import { Status, coverageLabel, useLoad } from "./common";
import { holdingLabel, sourceLabel } from "./collection";
import { availabilityStates, availabilityReasons, type Availability } from "./verification-panel";

type Source = {archive_id:number;archive_name:string;archive_release_link_id:number;source_kind:string;collection_state:string;declared_coverage:string;associated_tracks:number;covered_tracks:number;additional_source:boolean;needs_observation:boolean};
type Location = {location_id:number;version_id:number;storage_id:number;relative_path:string;observation_state:string;storage_state:string};

function LocationRow({value}:{value:Location}) {
  const [result,setResult]=useState<Availability>();
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const request=useRef<AbortController|null>(null);
  useEffect(()=>()=>request.current?.abort(),[]);
  async function check(){
    if(request.current)return;
    const controller=new AbortController();request.current=controller;
    setBusy(true);setError("");setResult(undefined);
    try {
      const v=await api<Availability>("/files/"+value.location_id+"/availability","GET",undefined,controller.signal);
      if(controller.signal.aborted)return;
      if(v.location_id!==value.location_id||v.version_id!==value.version_id)throw Error("登记位置或固定内容版本已变化，请刷新后重新核查。");
      setResult(v);
    }catch(e){if(!controller.signal.aborted)setError(String(e));}
    finally{if(request.current===controller){request.current=null;if(!controller.signal.aborted)setBusy(false);}}
  }
  return <li className="space-y-1 py-2 border-b border-border min-w-0">
    <p className="break-words text-sm [overflow-wrap:anywhere]">存储 #{value.storage_id} · {value.relative_path}</p>
    <p className="rd-muted">位置 #{value.location_id} · 固定版本 #{value.version_id} · {value.observation_state==="observed_unverified"?"已观察，未校验":value.observation_state==="unseen_unverified"?"本次未观察到，待核查":value.observation_state==="content_conflict"?"内容冲突":"登记观察未知"} · {value.storage_state==="unavailable"?"最近存储扫描不可用":value.storage_state==="complete"?"最近扫描完成":"存储扫描待核查"}</p>
    <Button type="button" variant="outline" disabled={busy} onClick={()=>void check()}>现场核查位置 #{value.location_id}</Button>
    <Status error={error} loading={busy}/>
    {result&&<div role="status" className="text-sm [overflow-wrap:anywhere]"><p>{availabilityStates[result.current_check]??"未知状态"}</p><p>{availabilityReasons[result.check_reason]??"未知检查原因"}</p><p className="rd-muted">观察时间：{result.checked_at}。保留原固定关系；不证明全文件健康或可播放。</p></div>}
  </li>;
}
function FixedLocations({linkID}:{linkID:number}) {
  const [history,setHistory]=useState([0]);
  const page=useLoad<Location[]>("/archive-release-links/"+linkID+"/detail-locations?limit=20&after="+history.at(-1));
  return <div className="space-y-2">
    <Status error={page.error} loading={!page.data}/>
    {page.data&&<>{page.data.length?<ul aria-label="固定来源登记位置">{page.data.map(v=><LocationRow key={v.location_id+":"+v.version_id} value={v}/>)}</ul>:<p className="rd-muted">无当前固定来源登记位置；不能据此确认文件丢失。</p>}
      <div className="rd-pagination"><Button type="button" variant="outline" disabled={history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页位置</Button><Button type="button" variant="outline" disabled={page.data.length<20} onClick={()=>{const last=page.data?.at(-1);if(last)setHistory(v=>[...v,last.location_id]);}}>下一页位置</Button><Button type="button" variant="outline" onClick={page.reload}>刷新位置</Button></div>
    </>}
  </div>;
}
function SourceRow({value,releaseID,openArchive,reviewSource}:{value:Source;releaseID:number;openArchive:(id:number,releaseID:number)=>void;reviewSource:(archiveID:number)=>void}) {
  const [open,setOpen]=useState(false);
  return <li className="space-y-2 py-3 min-w-0 border-t border-border" data-archive-id={value.archive_id}>
    <div className="flex items-start flex-wrap justify-between gap-2"><span className="font-medium text-sm min-w-0 [overflow-wrap:anywhere]">{value.archive_name} <span className="rd-muted">#{value.archive_id}</span></span><button type="button" className="rd-link text-sm" onClick={()=>openArchive(value.archive_id,releaseID)}>查看原始资源</button></div>
    <p className="text-sm">{sourceLabel(value.source_kind)} · {holdingLabel(value.collection_state)} · {coverageLabel(value.declared_coverage)}</p>
    <p className="rd-muted">本档案已关联 {value.associated_tracks} 首 · 有完整逻辑来源登记 {value.covered_tracks} 首</p>
    {value.additional_source&&<p className="rd-attention">附加音源待确认；保留已有固定来源。</p>}
    {value.needs_observation&&<p className="rd-attention">存在待核查的固定关系或登记位置；不等于离线、文件丢失或不再持有。</p>}
    <button type="button" className="rd-link text-sm" onClick={()=>reviewSource(value.archive_id)}>继续整理档案 #{value.archive_id}</button>
    {value.associated_tracks>0&&<details onToggle={e=>setOpen(e.currentTarget.open)}><summary className="rd-link cursor-pointer text-sm">查看固定来源位置及异常</summary>{open&&<FixedLocations linkID={value.archive_release_link_id}/>}</details>}
  </li>;
}
export function ReleaseDetailSources({releaseID,revision,openArchive,reviewSource}:{releaseID:number;revision:number;openArchive:(id:number,releaseID:number)=>void;reviewSource:(archiveID:number)=>void}) {
  const [history,setHistory]=useState([0]);
  const result=useLoad<Source[]>("/releases/"+releaseID+"/detail-archives?limit=10&after="+history.at(-1));
  useEffect(()=>{if(revision)result.reload();},[revision]);
  return <section aria-label="本版关联原始资源" className="space-y-2 min-w-0">
    <h3 className="font-medium text-sm">关联原始资源（含非当前持有）</h3>
    <Status error={result.error} loading={!result.data}/>
    {result.data&&<><ul aria-label="关联档案">{result.data.map(v=><SourceRow key={v.archive_release_link_id} value={v} releaseID={releaseID} openArchive={openArchive} reviewSource={reviewSource}/>)}</ul>
      {!result.data.length&&<p className="rd-muted">本页没有活动归属档案。</p>}
      {(history.length>1||result.data.length===10)&&<div className="rd-pagination"><Button type="button" variant="outline" disabled={history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页档案</Button><Button type="button" variant="outline" disabled={result.data.length<10} onClick={()=>{const last=result.data?.at(-1);if(last)setHistory(v=>[...v,last.archive_id]);}}>下一页档案</Button></div>}
    </>}
  </section>;
}
