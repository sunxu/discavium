import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Button } from "./ui";
import { Status, coverageLabel, useLoad } from "./common";
import { holdingLabel, sourceLabel } from "./collection";
import { availabilityStates, availabilityReasons, type Availability } from "./verification-panel";

type Source = {archive_id:number;archive_name:string;archive_release_link_id:number;source_kind:string;collection_state:string;declared_coverage:string;associated_tracks:number;covered_tracks:number;additional_source:boolean;needs_observation:boolean};
type Location = {location_id:number;version_id:number;storage_id:number;relative_path:string;observation_state:string;storage_state:string};

type CheckedLocation={source:Source;location:Location;result:Availability};
type Checks=Record<string,CheckedLocation>;
const checkKey=(source:Source,location:Location)=>source.archive_release_link_id+":"+location.location_id+":"+location.version_id;
function LocationRow({value,result,onResult}:{value:Location;result?:Availability;onResult:(v:Availability)=>void}) {
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const request=useRef<AbortController|null>(null);
  useEffect(()=>()=>request.current?.abort(),[]);
  async function check(){
    if(request.current)return;
    const controller=new AbortController();request.current=controller;
    setBusy(true);setError("");
    try {
      const v=await api<Availability>("/files/"+value.location_id+"/availability","GET",undefined,controller.signal);
      if(controller.signal.aborted)return;
      if(v.location_id!==value.location_id||v.version_id!==value.version_id)throw Error("登记位置或固定内容版本已变化，请刷新后重新核查。");
      onResult(v);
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
function FixedLocations({source,checks,onChecked}:{source:Source;checks:Checks;onChecked:(v:CheckedLocation)=>void}) {
  const linkID=source.archive_release_link_id;
  const [history,setHistory]=useState([0]);
  const page=useLoad<Location[]>("/archive-release-links/"+linkID+"/detail-locations?limit=20&after="+history.at(-1));
  return <div className="space-y-2">
    <Status error={page.error} loading={!page.data}/>
    {page.data&&<>{page.data.length?<ul aria-label="固定来源登记位置">{page.data.map(v=><LocationRow key={v.location_id+":"+v.version_id} value={v} result={checks[checkKey(source,v)]?.result} onResult={result=>onChecked({source,location:v,result})}/>)}</ul>:<p className="rd-muted">无当前固定来源登记位置；不能据此确认文件丢失。</p>}
      <div className="rd-pagination"><Button type="button" variant="outline" disabled={history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页位置</Button><Button type="button" variant="outline" disabled={page.data.length<20} onClick={()=>{const last=page.data?.at(-1);if(last)setHistory(v=>[...v,last.location_id]);}}>下一页位置</Button><Button type="button" variant="outline" onClick={page.reload}>刷新位置</Button></div>
    </>}
  </div>;
}
function SourceRow({value,releaseID,openArchive,reviewSource,checks,onChecked,open,setOpen}:{value:Source;releaseID:number;openArchive:()=>void;reviewSource:(archiveID:number)=>void;checks:Checks;onChecked:(v:CheckedLocation)=>void;open:boolean;setOpen:(v:boolean)=>void}) {
  return <li className="rd-source-row min-w-0 border-t border-border" data-archive-id={value.archive_id}>
    <div className="rd-source-facts"><span className="font-medium text-sm min-w-0 [overflow-wrap:anywhere]">{value.archive_name} <span className="rd-muted">#{value.archive_id}</span></span>
      <span className="text-sm">{sourceLabel(value.source_kind)} · {holdingLabel(value.collection_state)} · {coverageLabel(value.declared_coverage)}</span>
      <span className="rd-muted">本档案已关联 {value.associated_tracks} 首 · 有完整逻辑来源登记 {value.covered_tracks} 首</span></div>
    <div className="rd-source-actions"><button type="button" className="rd-link text-sm" data-return-key={"source:"+releaseID+":"+value.archive_release_link_id} onClick={openArchive}>查看原始资源</button><button type="button" className="rd-link text-sm" onClick={()=>reviewSource(value.archive_id)}>继续整理档案 #{value.archive_id}</button></div>
    {value.additional_source&&<p className="rd-attention">附加音源待确认；保留已有固定来源。</p>}
    {value.needs_observation&&<p className="rd-attention">存在待核查的固定关系或登记位置；不等于离线、文件丢失或不再持有。</p>}
    {value.associated_tracks>0&&<details open={open} onToggle={e=>setOpen(e.currentTarget.open)}><summary className="rd-link cursor-pointer text-sm">查看固定来源位置及异常</summary>{open&&<FixedLocations source={value} checks={checks} onChecked={onChecked}/>}</details>}
  </li>;
}
export function ReleaseDetailSources({releaseID,revision,openArchive,reviewSource}:{releaseID:number;revision:number;openArchive:(id:number,releaseID:number)=>void;reviewSource:(archiveID:number)=>void}) {
  const [history,setHistory]=useState([0]);
  const result=useLoad<Source[]>("/releases/"+releaseID+"/detail-archives?limit=10&after="+history.at(-1));
  // 现场观察属于当前发行详情，不能随来源折叠或分页卸载而丢失。
  const [checks,setChecks]=useState<Checks>({});
  const [expanded,setExpanded]=useState<Record<number,boolean>>({});
  const section=useRef<HTMLElement>(null);
  const returnFrom=useRef<{link:number;revision:number;data:Source[];top:number}|undefined>(undefined);
  function visit(v:Source){
    if(!result.data)return;
    returnFrom.current={link:v.archive_release_link_id,revision,data:result.data,top:window.scrollY};
    openArchive(v.archive_id,releaseID);
  }
  // 重新取得当前实际归属后，才恢复原触发器；消失的关联不猜测替代档案。
  useEffect(()=>{
    const target=returnFrom.current;
    if(!target||revision<=target.revision||!result.data||result.data===target.data)return;
    returnFrom.current=undefined;
    const f=requestAnimationFrame(()=>{
      const key="source:"+releaseID+":"+target.link;
      const button=[...section.current?.querySelectorAll<HTMLButtonElement>("[data-return-key]")??[]].find(el=>el.dataset.returnKey===key&&el.getClientRects().length>0);
      const active=document.activeElement;
      if(active!==document.body&&active!==button&&active instanceof HTMLElement&&active.getClientRects().length)return;
      if(button){
        button.focus({preventScroll:true});window.scrollTo({top:target.top,behavior:"instant"});
        if(button.getBoundingClientRect().top<0||button.getBoundingClientRect().bottom>window.innerHeight)button.scrollIntoView({block:"center"});
      }else section.current?.querySelector<HTMLElement>("h3[data-source-heading]")?.focus();
    });
    return()=>cancelAnimationFrame(f);
  },[revision,result.data,releaseID]);

  function onChecked(v:CheckedLocation){setChecks(old=>({...old,[checkKey(v.source,v.location)]:v}));}
  const risks=Object.values(checks).filter(v=>v.result.current_check!=="openable_unverified");
  useEffect(()=>{if(revision)result.reload();},[revision]);
  return <section ref={section} aria-label="本版关联原始资源" className="space-y-2 min-w-0">
    {!!risks.length&&<section aria-label="上次现场核查异常" className="rd-attention space-y-2" role="status">
      <h3 className="font-semibold">上次现场核查异常 · {risks.length} 个位置</h3>
      <p>以下为实际核查时的观察，不是持续监控；固定关系和持有事实不因此改变。</p>
      <ul className="space-y-2">{risks.map(v=><li key={checkKey(v.source,v.location)} className="[overflow-wrap:anywhere]">
        <strong>{v.source.archive_name} · 存储 #{v.location.storage_id} / {v.location.relative_path}</strong>
        <p>{availabilityStates[v.result.current_check]??"未知状态"}：{availabilityReasons[v.result.check_reason]??"未知检查原因"}</p>
        <p>核查时间：{v.result.checked_at} · 位置 #{v.location.location_id} · 固定版本 #{v.location.version_id}</p>
      </li>)}</ul>
      <p>展开对应来源并再次现场核查可更新结果；不自动扫描，不推断设备离线或文件丢失。</p>
    </section>}
    <h3 data-source-heading tabIndex={-1} className="font-medium text-sm">关联原始资源（含非当前持有）</h3>
    <Status error={result.error} loading={!result.data}/>
    {result.data&&<><ul aria-label="关联档案">{result.data.map(v=><SourceRow key={v.archive_release_link_id} value={v} releaseID={releaseID} openArchive={()=>visit(v)} reviewSource={reviewSource} checks={checks} onChecked={onChecked} open={!!expanded[v.archive_release_link_id]} setOpen={open=>setExpanded(old=>old[v.archive_release_link_id]===open?old:{...old,[v.archive_release_link_id]:open})}/>)}</ul>
      {!result.data.length&&<p className="rd-muted">本页没有活动归属档案。</p>}
      {(history.length>1||result.data.length===10)&&<div className="rd-pagination"><Button type="button" variant="outline" disabled={history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页档案</Button><Button type="button" variant="outline" disabled={result.data.length<10} onClick={()=>{const last=result.data?.at(-1);if(last)setHistory(v=>[...v,last.archive_id]);}}>下一页档案</Button></div>}
    </>}
  </section>;
}
