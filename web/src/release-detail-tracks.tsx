import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import type { Disc, Track, ArtistCredit, AssetLink } from "./api";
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

function DiscTracks({ disc, query, unassociated, revision, select }: { disc: DiscPage; query: string; unassociated: boolean; revision: number; select: (v: TrackEvidence) => void }) {
  const [history, setHistory] = useState([0]);
  const after = history.at(-1)!;
  const rows = useLoad<TrackEvidence[]>("/discs/" + disc.id + "/detail-tracks?" + params(query, unassociated) + "&limit=50&after=" + after);
  useEffect(() => { if (revision) rows.reload(); }, [revision]);
  return <div className="min-w-0 space-y-2">
    <Status error={rows.error} loading={!rows.data}/>
    {rows.data && <><ul aria-label={discLabel(disc) + " 曲目"} className="rd-tracks">
      {rows.data.map(v => <li key={v.id} className="rd-track-row">
        <span className="rd-track-number">{trackLabel(v)}</span>
        <button type="button" className="rd-track-title" aria-label={"查看曲目 #" + v.id} id={"rd-track-" + v.id} onClick={() => select(v)}>{v.title ?? "未登记标题"}</button>
        <span className="rd-track-credit">{credits(v)}</span><span className="rd-track-duration">{duration(v)}</span>
        <span className={"rd-track-state " + (v.source_state !== "registered_covered" ? "rd-track-warning" : "")}>{status[v.source_state] ?? "未知"}</span>
      </li>)}
    </ul>{rows.data.length === 0 && <p className="rd-muted">没有符合条件的曲目。</p>}
    <div className="rd-pagination"><Button variant="outline" type="button" disabled={history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页曲目</Button><span>第 {history.length} 页</span><Button variant="outline" type="button" disabled={!rows.data || rows.data.length<50 || history.length*50>=disc.matched_tracks} onClick={()=>{const last=rows.data?.at(-1);if(last)setHistory(v=>[...v,last.id]);}}>下一页曲目</Button></div></>}
  </div>;
}
function DiscGroup({ disc, query, unassociated, revision, select }: { disc: DiscPage; query: string; unassociated: boolean; revision: number; select: (v: TrackEvidence)=>void }) {
  const [open,setOpen]=useState(true);
  return <details open={open} onToggle={e=>setOpen(e.currentTarget.open)} id={"rd-disc-"+disc.id} className="rd-disc">
    <summary>{discLabel(disc)} <span className="rd-muted">{disc.matched_tracks} / {disc.track_count} 首 · 碟 #{disc.id}</span></summary>
    <DiscTracks disc={disc} query={query} unassociated={unassociated} revision={revision} select={select}/>
  </details>;
}
function DiscPageList({releaseID, query, unassociated, revision, select}:{releaseID:number;query:string;unassociated:boolean;revision:number;select:(v:TrackEvidence)=>void}) {
  const [history,setHistory]=useState([0]);
  const result=useLoad<DiscPage[]>("/releases/"+releaseID+"/detail-discs?"+params(query,unassociated)+"&limit=4&after="+history.at(-1));
  useEffect(()=>{if(revision)result.reload();},[revision]);
  return <div className="min-w-0 space-y-3">
    <Status error={result.error} loading={!result.data}/>
    {result.data && <>
      <label className="flex flex-wrap gap-2 text-sm items-center"><span>定位本页碟片</span><select className="max-w-full" value="" onChange={e=>{const id=e.target.value;if(id)document.getElementById("rd-disc-"+id)?.scrollIntoView({block:"start"});}}><option value="">选择碟片</option>{result.data.map(d=><option key={d.id} value={d.id}>{discLabel(d)} · #{d.id}</option>)}</select></label>
      {result.data.map(d=><DiscGroup key={d.id} disc={d} query={query} unassociated={unassociated} revision={revision} select={select}/>)}
      {!result.data.length && <p role="status" className="rd-muted">没有符合条件的碟片或曲目。</p>}
      <div className="rd-pagination"><Button type="button" variant="outline" disabled={history.length===1} onClick={()=>setHistory(v=>v.slice(0,-1))}>上一页碟片</Button><span>第 {history.length} 页</span><Button type="button" variant="outline" disabled={result.data.length<4} onClick={()=>{const last=result.data?.at(-1);if(last)setHistory(v=>[...v,last.id]);}}>下一页碟片</Button></div>
    </>}
  </div>;
}
function Inspector({ value, close, saved }: { value: TrackEvidence; close:()=>void; saved:()=>void }) {
  const [editing,setEditing]=useState(false);
  const heading=useRef<HTMLHeadingElement>(null);
  const track=useLoad<Track>("/release-tracks/"+value.id);
  useEffect(()=>{heading.current?.focus();heading.current?.scrollIntoView({block:"nearest"});},[]);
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
export function ReleaseDetailTracks({releaseID,summary,revision,unassociated,setUnassociated,onChange}:{releaseID:number;summary?:DetailSummary;revision:number;unassociated:boolean;setUnassociated:(v:boolean)=>void;onChange:()=>void}) {
  const [input,setInput]=useState("");
  const [query,setQuery]=useState("");
  const [selected,setSelected]=useState<TrackEvidence>();
  const [feedback,setFeedback]=useState("");
  const [pageRevision,setPageRevision]=useState(0);
  const search=useRef<HTMLInputElement>(null);
  function close(){const id=selected?.id;setSelected(undefined);if(id)document.getElementById("rd-track-"+id)?.focus();}
  function submit(e:FormEvent){e.preventDefault();setSelected(undefined);setQuery(input.trim());setFeedback("");}
  function saved(){setSelected(undefined);setFeedback("曲目已保存，列表已刷新；改名后可能不再符合当前筛选。");setPageRevision(v=>v+1);onChange();search.current?.focus();}
  useEffect(()=>{setSelected(undefined);},[unassociated,query]);
  return <section id="release-detail-tracks" aria-label="分碟曲目" className="rd-tracks-panel">
    <h2 className="text-lg font-semibold">分碟曲目{summary?" · "+summary.track_count+" 首":""}</h2>
    <form className="rd-search" onSubmit={submit}><label className="rd-search-input"><span className="sr-only">搜索曲目标题或编号</span><input ref={search} className="w-full rounded-md border border-border bg-card px-3 py-2 text-sm" placeholder="搜索曲目标题或编号" value={input} onChange={e=>setInput(e.target.value)}/></label><Button type="submit">搜索曲目</Button><Button variant="outline" type="button" onClick={()=>{setInput("");setQuery("");setSelected(undefined);setFeedback("");}}>清除曲目搜索</Button></form>
    <div className="flex flex-wrap gap-2"><Button variant={!unassociated?"default":"outline"} type="button" aria-pressed={!unassociated} onClick={()=>setUnassociated(false)}>全部曲目</Button><Button variant={unassociated?"default":"outline"} type="button" aria-pressed={unassociated} onClick={()=>setUnassociated(true)}>未关联{summary?" "+summary.unassociated_tracks+" 首":""}</Button></div>
    {feedback&&<p role="status" className="text-sm">{feedback}</p>}
    <DiscPageList key={query+":"+unassociated+":"+pageRevision} releaseID={releaseID} query={query} unassociated={unassociated} revision={revision} select={v=>{setFeedback("");setSelected(v);}}/>
    {selected && <Inspector key={selected.id} value={selected} close={close} saved={saved}/>}
  </section>;
}
