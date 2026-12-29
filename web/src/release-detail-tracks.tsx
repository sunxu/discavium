import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import type { Disc, Track, ArtistCredit, AssetLink } from "./api";
import { api } from "./api";
import { Button } from "./ui";
import { Paged, Status, useLoad } from "./common";
import { TrackEditor } from "./release-operations";
import type { DetailSummary } from "./release-detail-overview";

type DiscPage = Disc & { track_count: number; matched_tracks: number };
type TrackEvidence = Track & { credits: ArtistCredit[]; source_state: "registered_covered" | "needs_review" | "unassociated"; duration_state: "fixed" | "unknown" | "ambiguous"; samples: number | null; rate: number | null; musicbrainz_duration: { milliseconds: number | null; fetched_at: string } | null };
const status: Record<string, string> = { registered_covered: "完整逻辑来源登记", needs_review: "来源待核查", unassociated: "未关联" };
const duration = (v: TrackEvidence) => {
  if (v.duration_state === "ambiguous") return "多个来源，待核查";
  if (v.duration_state !== "fixed" || !v.samples || !v.rate) return "未知";
  const sec = Math.floor(v.samples / v.rate);
  return Math.floor(sec / 60) + ":" + String(sec % 60).padStart(2, "0");
};
const credits = (v: TrackEvidence) => v.credits.length ? v.credits.map(c => c.credited_name + c.join_phrase).join("") : "署名未知";
const discLabel = (d: Disc) => "碟 " + (d.number ?? d.raw_number ?? "未知");
const trackLabel = (v: Track) => v.number ?? v.raw_number ?? "未知";
const params = (query: string, unassociated: boolean) => new URLSearchParams({q:query,unassociated:String(unassociated)}).toString();

// 同一查询刷新保留组件及分页；新路径绝不展示旧页。刷新期间禁止旧证据操作。
function useDetailPage<T>(path:string,revision:number){
  const [state,setState]=useState<{path:string;revision:number;retry:number;data?:T;error:string}>({path:"",revision:-1,retry:-1,error:""});
  const [retry,setRetry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    api<T>(path,"GET",undefined,controller.signal).then(data=>{
      if(!controller.signal.aborted)setState({path,revision,retry,data,error:""});
    }).catch(e=>{
      if(!controller.signal.aborted)setState({path,revision,retry,error:String(e)});
    });
    return ()=>controller.abort();
  },[path,revision,retry]);
  const same=state.path===path;
  const ready=same&&state.revision===revision&&state.retry===retry;
  return {data:same?state.data:undefined,error:ready?state.error:"",ready,reload:()=>setRetry(v=>v+1)};
}
type Loaded=(discID:number,trackIDs:number[])=>void;
function DiscTracks({ disc, query, unassociated, revision, select, loaded }: { disc: DiscPage; query: string; unassociated: boolean; revision: number; select: (v: TrackEvidence) => void; loaded:Loaded }) {
  const [history, setHistory] = useState([0]);
  const after = history.at(-1)!;
  const rows = useDetailPage<TrackEvidence[]>("/discs/" + disc.id + "/detail-tracks?" + params(query, unassociated) + "&limit=50&after=" + after,revision);
  useEffect(()=>{if(rows.ready&&rows.data)loaded(disc.id,rows.data.map(v=>v.id));},[rows.ready,rows.data,disc.id]);
  useEffect(()=>{if(rows.ready&&rows.data?.length===0&&history.length>1)setHistory(v=>v.slice(0,-1));},[rows.ready,rows.data,history.length]);
  return <div className="min-w-0 space-y-2">
    <Status error={rows.error} loading={!rows.ready}/>
    {rows.error&&<Button type="button" variant="outline" onClick={rows.reload}>重新读取曲目</Button>}
    {rows.data && <>{rows.data.length>0&&<div aria-hidden="true" className="rd-track-columns"><span>轨号</span><span>曲目</span><span>采样时长</span><span>音源状态</span></div>}<ul aria-label={discLabel(disc) + " 曲目"} className="rd-tracks">
      {rows.data.map(v => <li key={v.id} className="rd-track-row">
        <span className="rd-track-number">{trackLabel(v)}</span>
        <div className="rd-track-name"><button type="button" disabled={!rows.ready} className="rd-track-title" aria-label={"查看曲目 #" + v.id} id={"rd-track-" + v.id} onClick={() => select(v)}>{v.title ?? "未登记标题"}</button>
        <span className="rd-track-credit">{credits(v)}</span></div><span className="rd-track-duration">{duration(v)}</span>
        <span className={"rd-track-state " + (v.source_state !== "registered_covered" ? "rd-track-warning" : "")}>{status[v.source_state] ?? "未知"}</span>
      </li>)}
    </ul>{rows.data.length === 0 && <p className="rd-muted">没有符合条件的曲目。</p>}
    {(history.length>1||disc.matched_tracks>50)&&<div className="rd-pagination"><Button variant="outline" type="button" disabled={!rows.ready||history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页曲目</Button><span>第 {history.length} 页</span><Button variant="outline" type="button" disabled={!rows.ready || !rows.data || rows.data.length<50 || history.length*50>=disc.matched_tracks} onClick={()=>{const last=rows.data?.at(-1);if(last)setHistory(v=>[...v,last.id]);}}>下一页曲目</Button></div>}</>}
  </div>;
}
function DiscGroup({ disc, query, unassociated, revision, select, loaded }: { disc: DiscPage; query: string; unassociated: boolean; revision: number; select: (v: TrackEvidence)=>void; loaded:Loaded }) {
  const [open,setOpen]=useState(true);
  return <details open={open} onToggle={e=>setOpen(e.currentTarget.open)} id={"rd-disc-"+disc.id} className="rd-disc">
    <summary>{discLabel(disc)} <span className="rd-muted">{disc.matched_tracks} / {disc.track_count} 首 · 碟 #{disc.id}</span></summary>
    <DiscTracks disc={disc} query={query} unassociated={unassociated} revision={revision} select={select} loaded={loaded}/>
  </details>;
}
function DiscPageList({releaseID, query, unassociated, revision, select, loaded, discsLoaded}:{releaseID:number;query:string;unassociated:boolean;revision:number;select:(v:TrackEvidence)=>void;loaded:Loaded;discsLoaded:(ids:number[])=>void}) {
  const [history,setHistory]=useState([0]);
  const pageSize=4;
  // 多取一条仅用于判断是否有下一页；定位、展示、读回焦点及游标只使用实际呈现的四条。
  const result=useDetailPage<DiscPage[]>("/releases/"+releaseID+"/detail-discs?"+params(query,unassociated)+"&limit="+(pageSize+1)+"&after="+history.at(-1),revision);
  const visible=result.data?.slice(0,pageSize)??[];
  const hasNext=(result.data?.length??0)>pageSize;
  useEffect(()=>{if(result.ready&&result.data)discsLoaded(result.data.slice(0,pageSize).map(v=>v.id));},[result.ready,result.data]);
  useEffect(()=>{if(result.ready&&result.data?.length===0&&history.length>1)setHistory(v=>v.slice(0,-1));},[result.ready,result.data,history.length]);
  return <div className="min-w-0 space-y-3">
    <Status error={result.error} loading={!result.ready}/>
    {result.error&&<div className="flex flex-wrap gap-2"><Button type="button" variant="outline" onClick={result.reload}>重新读取碟片</Button>{history.length>1&&<Button type="button" variant="outline" onClick={()=>setHistory(v=>v.slice(0,-1))}>返回上一页碟片</Button>}</div>}
    {result.data && <>
      <label className="flex flex-wrap gap-2 text-sm items-center"><span>定位本页碟片</span><select className="max-w-full" value="" disabled={!result.ready} onChange={e=>{const id=e.target.value;if(id)e.currentTarget.closest("section")?.querySelector<HTMLElement>('#rd-disc-'+id)?.scrollIntoView({block:"start"});}}><option value="">选择碟片</option>{visible.map(d=><option key={d.id} value={d.id}>{discLabel(d)} · #{d.id}</option>)}</select></label>
      {visible.map(d=><DiscGroup key={d.id} disc={d} query={query} unassociated={unassociated} revision={revision} select={select} loaded={loaded}/>)}
      {!result.data.length && <p role="status" className="rd-muted">没有符合条件的碟片或曲目。</p>}
      {visible.length>0&&(history.length>1||hasNext)&&<div className="rd-pagination"><Button type="button" variant="outline" disabled={!result.ready||history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页碟片</Button><span>第 {history.length} 页</span><Button type="button" variant="outline" disabled={!result.ready||!hasNext} onClick={()=>{const last=visible.at(-1);if(result.ready&&hasNext&&last)setHistory(v=>[...v,last.id]);}}>下一页碟片</Button></div>}
    </>}
  </div>;
}
function Inspector({ value, close, saved }: { value: TrackEvidence; close:()=>void; saved:()=>void }) {
  const [editing,setEditing]=useState(false);
  const heading=useRef<HTMLHeadingElement>(null);
  const track=useLoad<Track>("/release-tracks/"+value.id);
  useEffect(()=>{
    // 档案返回发行时初始曲目定位可能晚于焦点恢复到达：此时焦点已恢复到来源行的 data-return-key 元素，
    // 检查器不得抢占焦点，避免覆盖 restorePosition 的返回状态。
    if(document.activeElement instanceof HTMLElement&&document.activeElement.hasAttribute("data-return-key"))return;
    heading.current?.focus();heading.current?.scrollIntoView({block:"nearest"});
  },[]);
  const current=track.data?.id===value.id&&track.data.disc_id===value.disc_id?track.data:undefined;
  return <section aria-label="曲目详情检查器" className="rd-inspector">
    <div className="flex items-start justify-between gap-2"><h3 ref={heading} tabIndex={-1} className="min-w-0 break-words font-semibold">{current?.title ?? value.title ?? "未登记标题"}</h3><Button type="button" variant="outline" onClick={close}>关闭曲目详情</Button></div>
    <Status error={track.error} loading={!current}/>
    {current && (editing ? <><TrackEditor discID={current.disc_id} track={current} done={saved}/><Button type="button" variant="outline" onClick={()=>setEditing(false)}>取消编辑曲目</Button></> : <>
      <dl className="rd-facts"><dt>曲目位置</dt><dd>{trackLabel(current)}</dd><dt>署名</dt><dd>{credits(value)}</dd><dt>固定采样时长</dt><dd>{duration(value)}</dd><dt>音频关联</dt><dd>{status[value.source_state] ?? "未知"}</dd><dt>曲目身份</dt><dd>#{current.id}</dd></dl>
      <Button type="button" variant="outline" onClick={()=>setEditing(true)}>编辑曲目</Button>
      <details><summary>固定音频证据</summary><Paged<AssetLink> path={"/release-tracks/"+value.id+"/asset-links"} id={v=>v.id} headers={["成员 / 版本","关系状态","登记观察"]} cells={v=>[v.archive_member_id+" / "+v.content_version_id,v.ended_at?"历史":"活动",v.observation_state]}/></details>
    </>)}
  </section>;
}
export function ReleaseDetailTracks({releaseID,initialTrackID,summary,revision,unassociated,setUnassociated,onChange}:{releaseID:number;initialTrackID?:number;summary?:DetailSummary;revision:number;unassociated:boolean;setUnassociated:(v:boolean)=>void;onChange:()=>void}) {
  const section=useRef<HTMLElement>(null);
  const [input,setInput]=useState("");
  const [query,setQuery]=useState("");
  const [selected,setSelected]=useState<TrackEvidence>();
  const [feedback,setFeedback]=useState("");
  const restore=useRef<{id:number;discID:number}|null>(null);
  const search=useRef<HTMLInputElement>(null);
  const initialLookup=useRef<AbortController|null>(null);
  const [lookupRetry,setLookupRetry]=useState(0);
  const [lookupFailed,setLookupFailed]=useState(false);
  function cancelLookup(){initialLookup.current?.abort();initialLookup.current=null;setLookupFailed(false);}
  function close(){const id=selected?.id;setSelected(undefined);const row=id?section.current?.querySelector<HTMLElement>("#rd-track-"+id):null;if(row&&row.getClientRects().length)row.focus();else search.current?.focus();}
  function submit(e:FormEvent){e.preventDefault();cancelLookup();restore.current=null;setSelected(undefined);setQuery(input.trim());setFeedback("");}
  function saved(){
    if(selected)restore.current={id:selected.id,discID:selected.disc_id};
    setSelected(undefined);setFeedback("曲目已保存，正在刷新当前列表。");onChange();search.current?.focus();
  }
  function noLongerVisible(){
    restore.current=null;setFeedback("曲目已保存；当前页或筛选已不包含该曲目。已将焦点返回搜索，可重新定位。");search.current?.focus();
  }
  function loaded(discID:number,ids:number[]){
    const target=restore.current;if(!target||target.discID!==discID)return;
    if(!ids.includes(target.id)){noLongerVisible();return;}
    restore.current=null;setFeedback("曲目已保存，保留当前分页与筛选。");
    const row=section.current?.querySelector<HTMLElement>("#rd-track-"+target.id);
    if(row&&row.getClientRects().length)row.focus();else search.current?.focus();
  }
  function discsLoaded(ids:number[]){if(restore.current&&!ids.includes(restore.current.discID))noLongerVisible();}
  useEffect(()=>{restore.current=null;setSelected(undefined);},[unassociated,query]);
  useEffect(()=>{
    if(!initialTrackID)return;
    const ctrl=new AbortController();
    initialLookup.current=ctrl;setLookupFailed(false);
    void api<TrackEvidence>("/releases/"+releaseID+"/detail-tracks/"+initialTrackID,"GET",undefined,ctrl.signal).then(value=>{
      if(ctrl.signal.aborted)return;
      if(value.id!==initialTrackID||value.disc_id<=0)throw Error("当前曲目证据无法核实");
      setSelected(value);setFeedback("");
    }).catch(e=>{if(!ctrl.signal.aborted){setFeedback("无法定位目标曲目："+String(e));setLookupFailed(true);}});
    return ()=>{ctrl.abort();if(initialLookup.current===ctrl)initialLookup.current=null;};
  },[releaseID,initialTrackID,lookupRetry]);
  return <section ref={section} id={"release-detail-tracks-"+releaseID} aria-label="分碟曲目" className="rd-tracks-panel">
    <h2 className="text-lg font-semibold">分碟曲目{summary?" · "+summary.track_count+" 首":""}</h2>
    <form className="rd-search" onSubmit={submit}><label className="rd-search-input"><span className="sr-only">搜索曲目标题或编号</span><input ref={search} className="w-full rounded-md border border-border bg-card px-3 py-2 text-sm" placeholder="搜索曲目标题或编号" value={input} onChange={e=>setInput(e.target.value)}/></label><Button type="submit">搜索曲目</Button><Button variant="outline" type="button" onClick={()=>{cancelLookup();setInput("");setQuery("");setSelected(undefined);setFeedback("");}}>清除曲目搜索</Button></form>
    <div className="flex flex-wrap gap-2"><Button variant={!unassociated?"default":"outline"} type="button" aria-pressed={!unassociated} onClick={()=>{cancelLookup();setUnassociated(false);}}>全部曲目</Button><Button variant={unassociated?"default":"outline"} type="button" aria-pressed={unassociated} onClick={()=>{cancelLookup();setUnassociated(true);}}>未关联{summary?" "+summary.unassociated_tracks+" 首":""}</Button></div>
    {feedback&&<p role={lookupFailed?"alert":"status"} className="text-sm">{feedback}</p>}{lookupFailed&&<Button type="button" variant="outline" onClick={()=>setLookupRetry(v=>v+1)}>重新定位目标曲目</Button>}
    <DiscPageList key={query+":"+unassociated} releaseID={releaseID} query={query} unassociated={unassociated} revision={revision} loaded={loaded} discsLoaded={discsLoaded} select={v=>{cancelLookup();restore.current=null;setFeedback("");setSelected(v);}}/>
    {selected && <Inspector key={selected.id} value={selected} close={close} saved={saved}/>}
  </section>;
}
