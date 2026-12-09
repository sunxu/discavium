import { useState, useRef } from "react";
import { api } from "./api";
import type { Disc, FileEntry, Release, TagField, Track } from "./api";
import type { ArchiveSource, ReviewedUngroupedMatch } from "./archive-batch";
import { Button, Input } from "./ui";
import { Field, Status, Table } from "./common";

type Evidence = { file: FileEntry; fields: Record<string,TagField> | null; tag_state: string };
type FieldEvidence = { field:string; source:TagField; target:string[]; state:string };
type TrackEvidence = {source:ArchiveSource; disc:number|null; track:number|null; track_id:number|null; title_state:string; source_title:TagField; target_title:string|null; state:string; observation_state:string};
type Candidate = {release:Release; fields:FieldEvidence[]; tracks:TrackEvidence[]; known_tracks:number; matched_tracks:number; structure_state:string; active_track_ids:number[];review_key?:string;target_discs?:{disc:Disc;tracks:Track[]}[]};
type Result = {candidates:Candidate[]; compared_sources:number; ignored_members:number};
const labels:Record<string,string> = {ALBUM:"发行名称",ALBUMARTIST:"艺术家",DATE:"日期",LABEL:"厂牌",CATALOGNUMBER:"目录号",equal:"相同",different:"不同",ambiguous:"多值或冲突",unknown:"未知",position_equal:"位置相同",position_absent:"未见此位置",positions_equal:"已知位置一致",partial_or_unknown:"部分或未知",over_limit:"结构超限，未比较"};
const label=(s:string)=>labels[s]??s;
const value=(v:TagField)=>v.values.join("；") || "未知";
const tone=(s:string)=>s==="equal"||s==="position_equal"?"text-emerald-700":s==="different"||s==="ambiguous"||s==="position_absent"?"text-amber-800":"text-muted-foreground";

export function UngroupedLocalComparison({evidence,disabled,section,onShowTracks,onShowEdition,onAdopt}:{evidence:Evidence[];disabled:boolean;section:"edition"|"tracks";onShowTracks:()=>void;onShowEdition:()=>void;onAdopt:(match:ReviewedUngroupedMatch|undefined)=>void}) {
  const titles=new Set(evidence.flatMap(v=>v.fields?.ALBUM?.state==="single"?v.fields.ALBUM.values:[]));
  const multi=evidence.some(v=>v.fields?.ALBUM?.state==="multiple");
  const [query,setQuery]=useState(!multi&&titles.size===1?[...titles][0]:"");
  const [result,setResult]=useState<Result>();
  const [selected,setSelected]=useState<number[]>([]);
  const [differences,setDifferences]=useState(true);
  const [targetID,setTargetID]=useState<number>();
  const [mappings,setMappings]=useState<Record<number,number>>({});
  const [approved,setApproved]=useState(false);
  function invalidate(){setApproved(false);onAdopt(undefined);}
  function clearTarget(){setTargetID(undefined);setMappings({});invalidate();}
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const running=useRef(false);
  const cue=evidence.some(v=>/\.cue$/i.test(v.file.relative_path));
  const eligible=evidence.filter(v=>v.tag_state==="parsed").length;
  async function search() {
    if(running.current||disabled||!query.trim()||cue||eligible===0||eligible>50)return;
    running.current=true;setBusy(true);setError("");setResult(undefined);setSelected([]);clearTarget();
    try {
      setResult(await api<Result>("/archives/ungrouped-local-candidates","POST",{conditions:{text:query.trim()},sources:evidence.map(v=>({location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id}))}));
    }catch(e){setError(String(e));}
    finally{running.current=false;setBusy(false);}
  }
  if(cue)return <p className="text-sm text-muted-foreground">该候选包含 CUE。整轨标签不能作为分轨对应证据，请在档案成员中核查 CUE 原始资料。</p>;
  if(!eligible||eligible>50)return <p className="text-sm text-muted-foreground">当前普通分轨标签证据不足或超出一次比较范围，不能推定发行身份。</p>;
  const compared=result?.candidates.filter(c=>selected.includes(c.release.id))??[];
  const files=new Map(evidence.map(v=>[v.file.location_id,v.file.relative_path]));
  const fields=compared[0]?.fields??[];
  const trackRows=compared.find(c=>c.tracks.length>0)?.tracks??[];
  const column=(c:Candidate)=>"#"+c.release.id+" · "+(c.release.catalog_number??c.release.edition??c.release.title);
  const target=result?.candidates.find(c=>c.release.id===targetID);
  if(section==="tracks"){
    if(!target)return <section className="space-y-2"><p className="text-sm text-muted-foreground">先在发行识别中比较并明确选择目标版本。</p><Button variant="outline" onClick={onShowEdition}>返回发行识别</Button></section>;
    const available=(id:number)=>!target.active_track_ids.includes(id);
    const options=(target.target_discs??[]).flatMap(({disc,tracks})=>tracks.map(track=>({disc,track})));
    const clear=target.tracks.filter(v=>v.state==="position_equal"&&v.title_state==="equal"&&v.track_id!==null&&v.observation_state==="observed_unverified"&&available(v.track_id));
    const unique=clear.filter(v=>clear.filter(x=>x.track_id===v.track_id).length===1);
    const current=!!target.review_key&&target.tracks.length>0&&target.tracks.every(v=>v.observation_state==="observed_unverified");
    const chosen=target.tracks.filter(v=>mappings[v.source.location_id]).map(v=>({...v.source,track_id:mappings[v.source.location_id]}));
    return <section aria-label="未登记曲目对应" className="space-y-3 border-t border-border pt-3">
      <h3 className="font-medium">曲目对应 · {target.release.title}</h3>
      <p className="text-sm text-muted-foreground">目标 {column(target)}。默认不选音源；已有活动来源的曲目不可再次关联。可以只确认发行归属，保留附加来源待处理。</p>
      <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={disabled} onClick={onShowEdition}>返回版本比较</Button><Button variant="outline" disabled={disabled||!current||!unique.length||chosen.length>0} onClick={()=>{setMappings(Object.fromEntries(unique.map(v=>[v.source.location_id,v.track_id!])));invalidate();}}>批量选择明确对应</Button><Button variant="outline" disabled={disabled||!chosen.length} onClick={()=>{setMappings({});invalidate();}}>清空对应</Button></div>
      <Table scrollClassName="max-h-[55vh] overflow-auto" headers={["原始音频","碟 / 轨","对应目标"]} rows={target.tracks.map(v=>[<div>{value(v.source_title)}<div className="text-xs text-muted-foreground">{files.get(v.source.location_id)??"未知"}</div></div>,String(v.disc??"未知")+" / "+String(v.track??"未知"),<select aria-label={"选择目标曲目，来源 #"+v.source.location_id} className="max-w-full rounded-md border border-border p-2" disabled={disabled||!current} value={mappings[v.source.location_id]||""} onChange={e=>{setMappings(old=>({...old,[v.source.location_id]:Number(e.target.value)}));invalidate();}}><option value="">不关联</option>{options.map(({disc,track})=><option key={track.id} value={track.id} disabled={!available(track.id)||Object.entries(mappings).some(([id,n])=>Number(id)!==v.source.location_id&&n===track.id)}>碟{disc.number??"未知"} / 轨{track.number??track.raw_number??"未知"} · {track.title??"未知"}{!available(track.id)?"（已有活动音源）":""}</option>)}</select>])}/>
      <p role="status">明确选择 {chosen.length} / {target.tracks.length} 首来源；未选择的音频不会启用。计数不证明完整发行。</p>
      {!current&&<p role="alert">来源或结构证据不足，暂不可采用该版本。</p>}
      <Button disabled={disabled||!current||approved} onClick={()=>{onAdopt({release_id:target.release.id,review_key:target.review_key!,coverage:"unknown",mappings:chosen});setApproved(true);}}>确认版本与曲目对应</Button>
      {approved&&<p role="status">发行及所选对应已审核，尚未提交。</p>}
    </section>;
  }
  return <section aria-label="未登记普通分轨发行比较" className="space-y-3 border-t border-border pt-3">
    <h3 className="font-medium">本地已有发行版候选</h3>
    <p className="text-sm text-muted-foreground">先比较真实登记资料。查询及版本选择均不建档、不确认归属、不固定音源；匹配位置和标题不能证明同一录音。选择版本后可审核曲目对应，最后在集中确认页面提交。</p>
    <form className="flex flex-wrap items-end gap-2" onSubmit={e=>{e.preventDefault();void search();}}>
      <Field label="本地候选搜索"><Input value={query} disabled={busy||disabled} onChange={e=>{setQuery(e.target.value);setResult(undefined);setSelected([]);setError("");clearTarget();}}/></Field><Button type="submit" disabled={busy||disabled||!query.trim()}>比较本地发行</Button>
    </form>
    <Status error={error} loading={busy}/>
    {result&&<><p role="status">比较 {result.compared_sources} 首；{result.ignored_members} 个成员未参与标签比较。找到 {result.candidates.length} 个明确发行身份。</p>
      {result.candidates.length>0&&<><p className="text-sm">选择最多三个版本并列查看。选择只改变展示。</p><Table scrollClassName="max-h-64 overflow-auto" headers={["比较","发行名称","日期","版本","目录号","明确位置"]} rows={result.candidates.map(c=>[<input type="checkbox" aria-label={"比较发行版 #"+c.release.id} checked={selected.includes(c.release.id)} disabled={disabled||(!selected.includes(c.release.id)&&selected.length>=3)} onChange={e=>setSelected(old=>e.target.checked?[...old,c.release.id]:old.filter(id=>id!==c.release.id))}/>,c.release.title,c.release.release_date??"未知",c.release.edition??"未知",c.release.catalog_number??"未知",label(c.structure_state)])}/></>}
      {compared.length>0&&<section aria-label="候选版本并列比较" className="space-y-2">
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={differences} onChange={e=>setDifferences(e.target.checked)}/>仅显示差异及未知</label>
        <Table scrollClassName="max-h-[50vh] overflow-auto" headers={["比较项目","本地资料",...compared.map(column)]} rows={fields.filter(f=>!differences||compared.some(c=>c.fields.find(v=>v.field===f.field)?.state!=="equal")).map(f=>[label(f.field),value(f.source),...compared.map(c=>{const v=c.fields.find(x=>x.field===f.field);return v?<div className={tone(v.state)}>{v.target.join("；")||"未知"}<div className="text-xs">{label(v.state)}</div></div>:"未知";})])}/>
        <h4 className="font-medium">逐轨位置与标题证据</h4>
        <Table scrollClassName="max-h-[50vh] overflow-auto" headers={["来源路径","原始碟 / 轨","原始标题",...compared.map(column)]} rows={trackRows.filter(t=>!differences||compared.some(c=>{const v=c.tracks.find(x=>x.source.location_id===t.source.location_id);return !v||v.state!=="position_equal"||v.title_state!=="equal"||c.active_track_ids.includes(v.track_id??-1);})).map(t=>[files.get(t.source.location_id)??"未知",String(t.disc??"未知")+" / "+String(t.track??"未知"),value(t.source_title),...compared.map(c=>{const v=c.tracks.find(x=>x.source.location_id===t.source.location_id);return v?<div className={tone(v.title_state)}>{v.target_title??"未知"}<div className="text-xs">{label(v.state)} · {label(v.title_state)}{c.active_track_ids.includes(v.track_id??-1)?" · 已有活动音源":""}</div></div>:label(c.structure_state);})])}/>
        <div className="flex flex-wrap gap-2">{compared.map(c=><Button key={c.release.id} variant="outline" disabled={disabled||!c.review_key||c.tracks.some(t=>t.observation_state!=="observed_unverified")} onClick={()=>{setTargetID(c.release.id);setMappings({});invalidate();onShowTracks();}}>使用发行版 #{c.release.id}</Button>)}</div>
      </section>}
    </>}
  </section>;
}
