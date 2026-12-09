import { useState, useRef } from "react";
import { api } from "./api";
import type { FileEntry, Release, TagField } from "./api";
import type { ArchiveSource } from "./archive-batch";
import { Button, Input } from "./ui";
import { Field, Status, Table } from "./common";

type Evidence = { file: FileEntry; fields: Record<string,TagField> | null; tag_state: string };
type FieldEvidence = { field:string; source:TagField; target:string[]; state:string };
type TrackEvidence = {source:ArchiveSource; disc:number|null; track:number|null; track_id:number|null; title_state:string; source_title:TagField; target_title:string|null; state:string; observation_state:string};
type Candidate = {release:Release; fields:FieldEvidence[]; tracks:TrackEvidence[]; known_tracks:number; matched_tracks:number; structure_state:string; active_track_ids:number[]};
type Result = {candidates:Candidate[]; compared_sources:number; ignored_members:number};
const labels:Record<string,string> = {ALBUM:"发行名称",ALBUMARTIST:"艺术家",DATE:"日期",LABEL:"厂牌",CATALOGNUMBER:"目录号",equal:"相同",different:"不同",ambiguous:"多值或冲突",unknown:"未知",position_equal:"位置相同",position_absent:"未见此位置",positions_equal:"已知位置一致",partial_or_unknown:"部分或未知",over_limit:"结构超限，未比较"};
const label=(s:string)=>labels[s]??s;
const value=(v:TagField)=>v.values.join("；") || "未知";
const tone=(s:string)=>s==="equal"||s==="position_equal"?"text-emerald-700":s==="different"||s==="ambiguous"||s==="position_absent"?"text-amber-800":"text-muted-foreground";

export function UngroupedLocalComparison({evidence,disabled}:{evidence:Evidence[];disabled:boolean}) {
  const titles=new Set(evidence.flatMap(v=>v.fields?.ALBUM?.state==="single"?v.fields.ALBUM.values:[]));
  const multi=evidence.some(v=>v.fields?.ALBUM?.state==="multiple");
  const [query,setQuery]=useState(!multi&&titles.size===1?[...titles][0]:"");
  const [result,setResult]=useState<Result>();
  const [selected,setSelected]=useState<number[]>([]);
  const [differences,setDifferences]=useState(true);
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const running=useRef(false);
  const cue=evidence.some(v=>/\.cue$/i.test(v.file.relative_path));
  const eligible=evidence.filter(v=>v.tag_state==="parsed").length;
  async function search() {
    if(running.current||disabled||!query.trim()||cue||eligible===0||eligible>50)return;
    running.current=true;setBusy(true);setError("");setResult(undefined);setSelected([]);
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
  return <section aria-label="未登记普通分轨发行比较" className="space-y-3 border-t border-border pt-3">
    <h3 className="font-medium">本地已有发行版候选</h3>
    <p className="text-sm text-muted-foreground">先比较真实登记资料。查询及版本选择均不建档、不确认归属、不固定音源；匹配位置和标题不能证明同一录音。正式确认衔接尚未开放。</p>
    <form className="flex flex-wrap items-end gap-2" onSubmit={e=>{e.preventDefault();void search();}}>
      <Field label="本地候选搜索"><Input value={query} disabled={busy||disabled} onChange={e=>{setQuery(e.target.value);setResult(undefined);setSelected([]);setError("");}}/></Field><Button type="submit" disabled={busy||disabled||!query.trim()}>比较本地发行</Button>
    </form>
    <Status error={error} loading={busy}/>
    {result&&<><p role="status">比较 {result.compared_sources} 首；{result.ignored_members} 个成员未参与标签比较。找到 {result.candidates.length} 个明确发行身份。</p>
      {result.candidates.length>0&&<><p className="text-sm">选择最多三个版本并列查看。选择只改变展示。</p><Table scrollClassName="max-h-64 overflow-auto" headers={["比较","发行名称","日期","版本","目录号","明确位置"]} rows={result.candidates.map(c=>[<input type="checkbox" aria-label={"比较发行版 #"+c.release.id} checked={selected.includes(c.release.id)} disabled={disabled||(!selected.includes(c.release.id)&&selected.length>=3)} onChange={e=>setSelected(old=>e.target.checked?[...old,c.release.id]:old.filter(id=>id!==c.release.id))}/>,c.release.title,c.release.release_date??"未知",c.release.edition??"未知",c.release.catalog_number??"未知",label(c.structure_state)])}/></>}
      {compared.length>0&&<section aria-label="候选版本并列比较" className="space-y-2">
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={differences} onChange={e=>setDifferences(e.target.checked)}/>仅显示差异及未知</label>
        <Table scrollClassName="max-h-[50vh] overflow-auto" headers={["比较项目","本地资料",...compared.map(column)]} rows={fields.filter(f=>!differences||compared.some(c=>c.fields.find(v=>v.field===f.field)?.state!=="equal")).map(f=>[label(f.field),value(f.source),...compared.map(c=>{const v=c.fields.find(x=>x.field===f.field);return v?<div className={tone(v.state)}>{v.target.join("；")||"未知"}<div className="text-xs">{label(v.state)}</div></div>:"未知";})])}/>
        <h4 className="font-medium">逐轨位置与标题证据</h4>
        <Table scrollClassName="max-h-[50vh] overflow-auto" headers={["来源路径","原始碟 / 轨","原始标题",...compared.map(column)]} rows={trackRows.filter(t=>!differences||compared.some(c=>{const v=c.tracks.find(x=>x.source.location_id===t.source.location_id);return !v||v.state!=="position_equal"||v.title_state!=="equal"||c.active_track_ids.includes(v.track_id??-1);})).map(t=>[files.get(t.source.location_id)??"未知",String(t.disc??"未知")+" / "+String(t.track??"未知"),value(t.source_title),...compared.map(c=>{const v=c.tracks.find(x=>x.source.location_id===t.source.location_id);return v?<div className={tone(v.title_state)}>{v.target_title??"未知"}<div className="text-xs">{label(v.state)} · {label(v.title_state)}{c.active_track_ids.includes(v.track_id??-1)?" · 已有活动音源":""}</div></div>:label(c.structure_state);})])}/>
      </section>}
    </>}
  </section>;
}
