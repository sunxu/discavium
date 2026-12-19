import { parsedAudio } from "./import-review-state";
import type { ReviewDisplay, LocalReviewDraft } from "./import-review-state";
import { remainingLocalSuggestions } from "./local-review-selection";
import { useState, useRef, useEffect } from "react";
import { api } from "./api";
import type { Disc, FileEntry, Release, TagField, Track } from "./api";
import type { ArchiveSource, ReviewedUngroupedMatch } from "./archive-batch";
import { Button, Input } from "./ui";
import { Field, Status, Table } from "./common";
import { LocalEditionGrid } from "./local-edition-grid";
import "./product-local-review.css";
import { TrackReviewWorkspace } from "./track-review-workspace";
import { sourceDurationMS, durationLabel, trackVisible, type OrdinaryFilter, type OrdinaryDurationEvidence } from "./ordinary-review-view";

type Evidence = OrdinaryDurationEvidence & { file: FileEntry; fields: Record<string,TagField> | null; tag_state: string };
type FieldEvidence = { field:string; source:TagField; target:string[]; state:string };
type TrackEvidence = {source:ArchiveSource; disc:number|null; track:number|null; track_id:number|null; title_state:string; source_title:TagField; target_title:string|null; state:string; observation_state:string};
type Candidate = {release:Release; fields:FieldEvidence[]; tracks:TrackEvidence[]; known_tracks:number; matched_tracks:number; structure_state:string; active_track_ids:number[];review_key?:string;target_discs?:{disc:Disc;tracks:Track[]}[]};
type Result = {candidates:Candidate[]; compared_sources:number; ignored_members:number};
const labels:Record<string,string> = {ALBUM:"发行名称",ALBUMARTIST:"艺术家",DATE:"日期",LABEL:"厂牌",CATALOGNUMBER:"目录号",equal:"相同",different:"不同",ambiguous:"多值或冲突",unknown:"未知",compatible_precision:"精度相容",position_equal:"位置相同",position_absent:"未见此位置",positions_equal:"已知位置一致",partial_or_unknown:"部分或未知",over_limit:"结构超限，未比较"};
const label=(s:string)=>labels[s]??s;
const value=(v:TagField)=>v.values.join("；") || "未知";
// 仅比较年月日声明精度；未知、不合法和不同精度不伪装为已知冲突。
function compatibleDate(a:string,b:string){
  const valid=(v:string)=>/^\d{4}(-\d{2}){0,2}$/.test(v)&&v.slice(0,4)!=="0000"&&(!v.includes("-")||(()=>{const [y,m,d]=v.split("-").map(Number);if(m<1||m>12)return false;if(d===undefined)return true;const max=[31,(y%4===0&&(y%100!==0||y%400===0))?29:28,31,30,31,30,31,31,30,31,30,31][m-1];return d>=1&&d<=max;})());
  return valid(a)&&valid(b)&&(a.startsWith(b+"-")||b.startsWith(a+"-"));
}
const tone=(s:string)=>s==="equal"||s==="position_equal"?"text-emerald-700":s==="different"||s==="ambiguous"||s==="position_absent"?"text-amber-800":"text-muted-foreground";

export function UngroupedLocalComparison({evidence,disabled,allowCUEAttachment=false,active=false,resume,onEdit,section,onShowTracks,onShowEdition,onAdopt}:{evidence:Evidence[];allowCUEAttachment?:boolean;active?:boolean;resume?:LocalReviewDraft;onEdit:(v:LocalReviewDraft|undefined)=>void;disabled:boolean;section:"basic"|"edition"|"tracks";onShowTracks:()=>void;onShowEdition:()=>void;onAdopt:(match:ReviewedUngroupedMatch|undefined,label?:string,display?:ReviewDisplay)=>void}) {
  const titles=new Set(evidence.flatMap(v=>v.fields?.ALBUM?.state==="single"?v.fields.ALBUM.values.map(s=>s.trim().normalize("NFC")).filter(Boolean):[]));
  const multi=evidence.some(v=>v.fields?.ALBUM?.state==="multiple");
  const [query,setQuery]=useState(!multi&&titles.size===1?[...titles][0]:"");
  const catalogValues=[...new Set(evidence.flatMap(v=>v.fields?.CATALOGNUMBER?.values??[]).map(v=>v.trim()).filter(Boolean))];
  const catalog=catalogValues.length===1?catalogValues[0]:"";
  const [queryBasis,setQueryBasis]=useState("");

  const [result,setResult]=useState<Result>();
  const [selected,setSelected]=useState<number[]>([]);
  const [differences,setDifferences]=useState(true);
  const [compareTask,setCompareTask]=useState(false);
  const [targetID,setTargetID]=useState<number>();
  const [mappings,setMappings]=useState<Record<number,number>>({});
  const [trackQuery,setTrackQuery]=useState("");
  const [trackFilter,setTrackFilter]=useState<OrdinaryFilter>("all");
  const [approved,setApproved]=useState(false);
  const [coverage,setCoverage]=useState(resume?.coverage??"unknown");
  const [resumeNotice,setResumeNotice]=useState("");
  function invalidate(){setApproved(false);onAdopt(undefined);}
  function clearTarget(){onEdit(undefined);setTargetID(undefined);setMappings({});setCoverage("unknown");invalidate();}
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const running=useRef(false);
  const cue=!allowCUEAttachment&&evidence.some(v=>/\.cue$/i.test(v.file.relative_path));
  const eligible=evidence.filter(v=>parsedAudio(v.file)).length;
  async function search(automatic=false) {
    if(running.current||disabled||(!query.trim()&&!(automatic&&catalog))||cue||eligible===0||eligible>100)return;
    running.current=true;setBusy(true);setError("");setResult(undefined);setSelected([]);setCompareTask(false);clearTarget();
    try {
      const sources=evidence.map(v=>({location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id}));
      let found=query.trim()?await api<Result>("/archives/ungrouped-local-candidates","POST",{conditions:{text:query.trim()},sources}):undefined;
      setQueryBasis("名称查询");
      // 名称和唯一明确目录号分别提供发现证据；合并精确发行 ID，不自动采用。
      if(automatic&&catalog){
        const byCatalog=await api<Result>("/archives/ungrouped-local-candidates","POST",{conditions:{catalog_number:catalog},sources});
        const hadName=!!found?.candidates.length;
        found={...byCatalog,candidates:[...new Map([...(found?.candidates??[]),...byCatalog.candidates].map(v=>[v.release.id,v])).values()]};
        setQueryBasis((hadName?"名称与原始目录号联合查询：":"名称无匹配，按原始目录号补充查询：")+catalog);
      }
      setResult(found);
    }catch(e){setError(String(e));}
    finally{running.current=false;setBusy(false);}
  }
  const suggested=useRef(false);
  useEffect(()=>{
    if(!active||disabled||cue||eligible===0||eligible>100||suggested.current||(!resume&&!query.trim()&&!catalog))return;
    suggested.current=true;
    if(resume){
      running.current=true;setBusy(true);setError("");
      const sources=evidence.map(v=>({location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id}));
      void api<Result>("/archives/ungrouped-local-candidates","POST",{conditions:{id:resume.release_id},sources}).then(out=>{
        setResult(out);
        const target=out.candidates.find(v=>v.release.id===resume.release_id);
        if(!target?.review_key){setResumeNotice("旧目标无法重新核查，请明确选择版本。");onShowEdition();return;}
        setSelected([target.release.id]);setCompareTask(true);setTargetID(target.release.id);
        if(target.review_key!==resume.review_key){setCoverage("unknown");setResumeNotice("原审核证据已变化，旧对应未恢复；请重新核查当前版本及对应。");return;}
        const allowed=new Set((target.target_discs??[]).flatMap(d=>d.tracks.map(t=>t.id)).filter(id=>!target.active_track_ids.includes(id)));
        const retained=resume.mappings.filter(v=>allowed.has(v.track_id)&&target.tracks.some(t=>t.source.location_id===v.location_id&&t.source.original_file_id===v.original_file_id&&t.source.version_id===v.version_id));
        const omitted=(resume.unassociated??[]).filter(v=>target.tracks.some(t=>t.source.location_id===v.location_id&&t.source.original_file_id===v.original_file_id&&t.source.version_id===v.version_id));
        setMappings({...Object.fromEntries(omitted.map(v=>[v.location_id,0])),...Object.fromEntries(retained.map(v=>[v.location_id,v.track_id]))});
        setResumeNotice(retained.length===resume.mappings.length?"已恢复原目标及逐项选择；修改完成后须重新确认。":"原目标部分曲目已占用或不可用；保留其余可核验选择，不能自动替换，须重新确认。");
      }).catch(e=>{setError(String(e));onShowEdition();}).finally(()=>{running.current=false;setBusy(false);});
      return;
    }
    // 仅查询已登记的本地发行资料，不联网、不采用发行、不预选确认。
    void search(true);
  },[active,disabled,cue,eligible]);
  if(cue)return <p className="text-sm text-muted-foreground">该候选包含 CUE。整轨标签不能作为分轨对应证据，请在档案成员中核查 CUE 原始资料。</p>;
  if(!eligible||eligible>100)return <p className="text-sm text-muted-foreground">当前普通分轨标签证据不足或超过 100 首本地比较上限，不能推定发行身份。</p>;
  const compared=result?.candidates.filter(c=>selected.includes(c.release.id))??[];
  const comparing=compareTask&&compared.length>0;
  const files=new Map(evidence.map(v=>[v.file.location_id,v.file.relative_path]));
  const fields=compared[0]?.fields??[];
  const trackRows=compared.find(c=>c.tracks.length>0)?.tracks??[];
  const column=(c:Candidate)=>[c.release.title,c.release.edition,c.release.release_date,c.release.catalog_number].filter(Boolean).join(" · ");
  const target=result?.candidates.find(c=>c.release.id===targetID);
  if(section==="basic")return <section aria-label="已有发行资料工作区" className="space-y-2">
    {target?<><h3 className="font-medium">{column(target)}</h3><p>采用已登记发行身份；现有发行资料保持不变。封面选择与音源关联仍需明确确认。</p></>:<p>请先在发行识别中选择并核查目标版本。</p>}
    <Button variant="outline" onClick={onShowEdition}>返回版本比较</Button>
  </section>;
  if(section==="tracks"){
    if(!target)return <section className="space-y-2"><Status error={error} loading={busy}/>{resumeNotice&&<p role="status">{resumeNotice}</p>}<p className="text-sm text-muted-foreground">先在发行识别中比较并明确选择目标版本。</p><Button variant="outline" onClick={onShowEdition}>返回发行识别</Button></section>;
    const available=(id:number)=>!target.active_track_ids.includes(id);
    const options=(target.target_discs??[]).flatMap(({disc,tracks})=>tracks.map(track=>({disc,track})));
    const clear=target.tracks.filter(v=>v.state==="position_equal"&&v.title_state==="equal"&&v.track_id!==null&&v.observation_state==="observed_unverified"&&available(v.track_id));
    const reliable=clear.map(v=>({sourceID:v.source.location_id,targetID:v.track_id!}));
    const remaining=remainingLocalSuggestions(reliable,mappings);
    const durationBySource=new Map(evidence.map(e=>[e.file.location_id,sourceDurationMS(e)]));
    const current=!!target.review_key&&target.tracks.length>0&&target.tracks.every(v=>v.observation_state==="observed_unverified");
    const chosen=target.tracks.filter(v=>mappings[v.source.location_id]).map(v=>({...v.source,track_id:mappings[v.source.location_id]}));
    const classified=target.tracks.map(v=>{
      const selectedID=mappings[v.source.location_id],opt=options.find(o=>o.track.id===selectedID);
      const pending=selectedID===undefined;
      const difference=v.state!=="position_equal"||v.title_state!=="equal"||v.observation_state!=="observed_unverified"||!v.track_id||!available(v.track_id)||selectedID===0||!!selectedID&&selectedID!==v.track_id||durationBySource.get(v.source.location_id)==null;
      // A missing target duration is a separate evidence status, not a known difference.
      return {v,pending,difference,visible:trackVisible(trackQuery,trackFilter,[v.disc,v.track,value(v.source_title),v.target_title,opt?.track.title,files.get(v.source.location_id)],pending,difference)};
    });
    const visible=classified.filter(v=>v.visible);
    const visibleIDs=new Set(visible.map(({v})=>v.source.location_id));
    const eligibleBatch=remaining.filter(v=>visibleIDs.has(v.sourceID));
    function edit(next:Record<number,number>){
      setMappings(next);invalidate();
      if(current)onEdit({release_id:target!.release.id,review_key:target!.review_key!,coverage,mappings:target!.tracks.filter(v=>next[v.source.location_id]).map(v=>({...v.source,track_id:next[v.source.location_id]})),unassociated:target!.tracks.filter(v=>next[v.source.location_id]===0).map(v=>v.source)});
    }
    return <section aria-label="未登记曲目对应" className="space-y-3 border-t border-border pt-3">
      <h3 className="font-medium">曲目对应 · {target.release.title}</h3>{resumeNotice&&<p role="status">{resumeNotice}</p>}
      <p className="text-sm text-muted-foreground">目标 {column(target)}。默认不选音源；已有活动来源的曲目不可再次关联。可以只确认发行归属，保留附加来源待处理。</p>
      <TrackReviewWorkspace label="普通分轨曲目审核" summary={<><strong>{remaining.length} 明确建议 · {chosen.length} 已选择 · {target.tracks.length-chosen.length} 未选 · 当前显示 {visible.length} 首</strong><p>明确选择仅为草稿，确认前核对来源与目标。</p></>}
        actions={<><Button variant="outline" disabled={disabled} onClick={onShowEdition}>返回版本比较</Button><Button disabled={disabled||!current||!eligibleBatch.length} onClick={()=>edit({...mappings,...Object.fromEntries(eligibleBatch.map(v=>[v.sourceID,v.targetID]))})}>批量选择明确对应</Button><Button variant="outline" disabled={disabled||!visible.some(({v})=>!!mappings[v.source.location_id])} onClick={()=>edit({...mappings,...Object.fromEntries(visible.map(({v})=>[v.source.location_id,0]))})}>清空对应</Button></>}
        tools={<><div role="group" aria-label="曲目筛选" className="flex flex-wrap gap-1">{([["all","全部"],["pending","待处理"],["difference","仅看差异"]] as const).map(([key,label])=><Button key={key} variant={trackFilter===key?"default":"outline"} aria-pressed={trackFilter===key} onClick={()=>setTrackFilter(key)}>{label}</Button>)}</div><Input aria-label="搜索曲目" type="search" placeholder="搜索曲号或曲目标题" value={trackQuery} onChange={e=>setTrackQuery(e.target.value)}/><span className="text-xs text-muted-foreground">批量操作仅作用于当前显示曲目；目标时长未提供，不作时长匹配判断。</span></>}
        rows={visible.map(({v})=>{
          const selectedID=mappings[v.source.location_id],opt=options.find(o=>o.track.id===selectedID),suggestion=remaining.find(t=>t.sourceID===v.source.location_id);
          return {id:v.source.location_id,position:<strong>{v.disc??"未知"} / {v.track??"未知"}</strong>,source:<><strong>{value(v.source_title)}</strong><p className="text-xs text-muted-foreground">来源时长 {durationLabel(durationBySource.get(v.source.location_id)??null)}</p><details><summary>来源与目标证据</summary><p>{files.get(v.source.location_id)??"未知"}</p><p>{label(v.state)} / {label(v.title_state)}</p><p>时长来源：固定文件版本的 FLAC STREAMINFO；未重新读取现场文件。</p></details></>,
          target:<><strong>{opt?(opt.disc.number??"未知")+" / "+(opt.track.number??opt.track.raw_number??"未知")+" · "+(opt.track.title??"未知"):suggestion?"建议："+(v.target_title??"标题未知"):"未选择目标"}</strong><p className="text-xs text-muted-foreground">目标时长 未提供 / 未比对</p><details><summary>改选目标</summary><select aria-label={"选择目标曲目，来源 #"+v.source.location_id} className="max-w-full rounded-md border border-border p-2" disabled={disabled||!current} value={mappings[v.source.location_id]||""} onChange={e=>{edit({...mappings,[v.source.location_id]:Number(e.target.value)});}}><option value="">不关联</option>{options.map(({disc,track})=><option key={track.id} value={track.id} disabled={!available(track.id)||Object.entries(mappings).some(([id,n])=>Number(id)!==v.source.location_id&&n===track.id)}>碟{disc.number??"未知"} / 轨{track.number??track.raw_number??"未知"} · {track.title??"未知"}{!available(track.id)?"（已有活动音源）":""}</option>)}</select></details></>,
          state:<><strong>{selectedID?"已明确选择":selectedID===0?"保持未关联":suggestion?"可靠建议":"需审核 / 未选"}</strong><p className="text-xs text-muted-foreground">{selectedID&&selectedID!==v.track_id?"人工改选；须核对当前证据":label(v.state)+" / "+label(v.title_state)}</p></>};
        })}/>
      <p role="status">明确选择 {chosen.length} / {target.tracks.length} 首来源；未选择的音频不会启用。计数不证明完整发行。</p>
      {!current&&<p role="alert">来源或结构证据不足，暂不可采用该版本。</p>}
      <Button disabled={disabled||!current||approved} onClick={()=>{onAdopt({release_id:target.release.id,review_key:target.review_key!,coverage,mappings:chosen},column(target),{fields:[["发行名称",target.release.title],["日期",target.release.release_date??"未知"],["版本",target.release.edition??"未知"],["厂牌",target.release.label??"未知"],["目录号",target.release.catalog_number??"未知"],...target.fields.map(v=>[label(v.field)+" · 原始 / 目标",value(v.source)+" / "+(v.target.join("；")||"未知")] as [string,string])],tracks:target.tracks.map(v=>{const opt=options.find(o=>o.track.id===mappings[v.source.location_id]);return {source:files.get(v.source.location_id)??"未知",target:opt?"碟 "+(opt.disc.number??"未知")+" / 轨 "+(opt.track.number??opt.track.raw_number??"未知")+" · "+(opt.track.title??"未知"):"未选择",selected:!!opt,evidence:!opt?"未选择音源，不构成对应证据":opt.track.id===v.track_id?label(v.state)+" / "+label(v.title_state):"人工改选目标；原位置及标题比较不适用于此对应"};})});setApproved(true);}}>确认版本与曲目对应</Button>
      {approved&&<p role="status">发行及所选对应已审核，尚未提交。</p>}
    </section>;
  }
  const candidateName=(v:Candidate)=>[v.release.edition,v.release.release_date,v.release.catalog_number].filter(Boolean).join(" · ")||v.release.title;
  const availableTarget=(v:Candidate)=>!!v.review_key&&v.tracks.length>0&&v.tracks.every(t=>t.observation_state==="observed_unverified");
  const choose=(v:Candidate)=>{if(targetID!==v.release.id){setTargetID(v.release.id);setMappings({});setCoverage("unknown");setResumeNotice("");invalidate();onEdit({release_id:v.release.id,review_key:v.review_key!,coverage:"unknown",mappings:[]});}onShowTracks();};
  const knownText=(v:string|null|undefined)=>v?.trim()||"未知";
  const allFields=fields.map(f=>({key:f.field,label:label(f.field),local:value(f.source),values:compared.map(c=>{
    const actual=c.fields.find(x=>x.field===f.field);
    const text=actual?.target.join("；")||"未知";
    return {text,state:f.field==="DATE"&&f.source.state==="single"&&actual?.target.length===1&&compatibleDate(value(f.source),text)?"compatible_precision":actual?.state??"unknown"};
  })}));
  // 现有本地比较契约未提供的字段保持未知，不从源文件反推发行资料。
  const extraFields=[
    {key:"region",label:"发行地区",local:"未知",values:compared.map(()=>({text:"未知",state:"unknown"}))},
    {key:"medium",label:"介质",local:"未知",values:compared.map(()=>({text:"未知",state:"unknown"}))},
    {key:"barcode",label:"条码",local:"未知",values:compared.map(()=>({text:"未知",state:"unknown"}))},
    {key:"discs",label:"登记碟数",local:"未知",values:compared.map(c=>({text:c.target_discs?String(c.target_discs.length):"未知",state:"unknown"}))},
    {key:"disc_structure",label:"登记碟片结构",local:"见下方原始碟轨",values:compared.map(c=>({text:c.target_discs?.map(d=>"碟 "+(d.disc.number??d.disc.raw_number??"未知")+" · "+d.tracks.length+" 个登记曲位").join("；")||"未知",state:"unknown"}))},
    {key:"tracks",label:"登记轨位数量",local:"已比较来源 "+(result?.compared_sources??0),values:compared.map(c=>({text:c.target_discs?String(c.target_discs.reduce((n,d)=>n+d.tracks.length,0)):"未知",state:c.target_discs?(c.target_discs.reduce((n,d)=>n+d.tracks.length,0)===(result?.compared_sources??0)?"equal":"different"):"unknown"}))},
    {key:"duration",label:"总时长",local:"未知",values:compared.map(()=>({text:"未知",state:"unknown"}))},
    {key:"note",label:"版本说明",local:"未知",values:compared.map(c=>({text:knownText(c.release.edition),state:"unknown"}))}
  ];
  const rows=[...allFields,...extraFields].filter(f=>!differences||new Set(f.values.map(v=>v.text)).size>1||f.values.some(v=>v.state==="compatible_precision"||v.state==="different"||v.state==="ambiguous"||v.state==="unknown"&&v.text!=="未知")||f.local!=="未知"&&f.values.some(v=>v.text==="未知"));
  const trackDiffs=trackRows.filter(t=>!differences||compared.some(c=>{const v=c.tracks.find(x=>x.source.location_id===t.source.location_id);return !v||v.state!=="position_equal"||v.title_state!=="equal"||c.active_track_ids.includes(v.track_id??-1);}));
  // 本地来源与所有登记目标轨位的并集。未覆盖的登记曲目不是新增音源建议。
  const targetOnly=new Map<string,{position:string;cells:Map<number,{disc:Disc;track:Track}[]>}>();
  for(const v of compared){
    for(const {disc,tracks} of v.target_discs??[]){
      for(const track of tracks){
        if(v.tracks.some(t=>t.track_id===track.id))continue;
        const known=disc.number!=null&&track.number!=null;
        const key=known?disc.number+":"+track.number:"unknown:"+v.release.id+":"+track.id;
        let row=targetOnly.get(key);
        if(!row){row={position:(disc.number??disc.raw_number??"未知")+" / "+(track.number??track.raw_number??"未知"),cells:new Map()};targetOnly.set(key,row);}
        const values=row.cells.get(v.release.id)??[];values.push({disc,track});row.cells.set(v.release.id,values);
      }
    }
  }

  return <section aria-label="未登记普通分轨发行比较" className="product-local-review">
    {comparing?<div className="product-local-toolbar"><div><h3>本地发行版本比较</h3><p className="product-local-note">已选 {compared.length} 个版本 · 保留当前比较证据</p></div><Button variant="outline" disabled={disabled||busy} onClick={()=>setCompareTask(false)}>返回查询与选择版本</Button></div>:<>
    <div className="product-local-intro">
      <h3>本地发行建议</h3>
      <p>根据已知专辑名称查询已登记资料；可调整条件。查询和比较不会建立关联。</p>
    </div>
    <form className="product-local-query" onSubmit={e=>{e.preventDefault();void search();}}>
      <Field label="本地候选搜索"><Input value={query} disabled={busy||disabled} onChange={e=>{setQuery(e.target.value);setResult(undefined);setSelected([]);setCompareTask(false);setError("");clearTarget();}}/></Field>
      <Button type="submit" disabled={busy||disabled||!query.trim()}>比较本地发行</Button>{catalog&&<Button type="button" variant="outline" disabled={busy||disabled} onClick={()=>void search(true)}>补充原始目录号 {catalog}</Button>}
    </form>
    <Status error={error} loading={busy}/>{resumeNotice&&<p role="status">{resumeNotice}</p>}
    </>}
    {result&&<>
      {!comparing&&<>{queryBasis&&<p className="product-local-note">{queryBasis}</p>}
      <p role="status" className="product-local-note">比较 {result.compared_sources} 首；{result.ignored_members} 个成员未参与标签比较。找到 {result.candidates.length} 个明确发行身份。</p>
      {!result.candidates.length?<p className="product-local-empty">没有本地发行候选。可以使用本地资料新建发行、主动查询外部资料或仅登记资源。</p>:<>
        <div className="product-local-results">
          <div className="product-local-toolbar"><h3>选择重点版本</h3><span>已选 {selected.length}/3 · 选择只改变对照范围</span></div>
          <div className="product-local-scroll product-local-short">
            <table><thead><tr>{["比较","发行名称 / 署名","日期","版本","目录号","登记结构 / 曲位证据"].map(v=><th key={v} scope="col">{v}</th>)}</tr></thead>
            <tbody>{result.candidates.map(v=><tr key={v.release.id}><td><input type="checkbox" aria-label={"比较发行版 #"+v.release.id} checked={selected.includes(v.release.id)} disabled={disabled||(!selected.includes(v.release.id)&&selected.length>=3)} onChange={e=>setSelected(old=>e.target.checked?[...old,v.release.id]:old.filter(id=>id!==v.release.id))}/></td><td>{v.release.title}<span className="product-local-note">{v.fields.find(f=>f.field==="ALBUMARTIST")?.target.join("；")||"署名未知"}</span></td><td>{knownText(v.release.release_date)}</td><td>{knownText(v.release.edition)}</td><td>{knownText(v.release.catalog_number)}</td><td>{v.target_discs?v.target_discs.length+" 碟 · "+v.known_tracks+" 个登记曲位":"登记结构未知"}<span className="product-local-note">{label(v.structure_state)}</span></td></tr>)}</tbody></table>
          </div>
          <div className="product-local-toolbar"><span>选择 1–3 个版本，进入独立比较工作区。</span><Button disabled={disabled||busy||!compared.length} onClick={()=>setCompareTask(true)}>比较所选版本（{compared.length}）</Button></div>
        </div>
      </>}
      </>}
      {comparing&&<section aria-label="候选版本并列比较" className="product-local-comparison">
          <div className="product-local-toolbar"><h3>发行版本比较</h3><label><input type="checkbox" checked={differences} onChange={e=>setDifferences(e.target.checked)}/> 仅显示差异及未知</label></div>
          <p className="product-local-note">已知一致、已知冲突与未知分别呈现；轨位计数相等不代表音频覆盖。未提供的资料不能证明冲突。选择目标版本后审核曲目对应。</p>
          <LocalEditionGrid columns={compared.map(v=>({key:v.release.id,header:<><span className="product-local-column-name">{candidateName(v)}</span><span className="product-local-note">{v.release.title}</span><Button className="mt-2" aria-pressed={targetID===v.release.id} variant={targetID===v.release.id?"default":"outline"} aria-label={"使用发行版 #"+v.release.id} disabled={disabled||!availableTarget(v)} onClick={()=>choose(v)}>{targetID===v.release.id?"当前目标 · 查看对应":"使用此版本"}</Button>{!availableTarget(v)&&<span className="product-local-note">证据不足，暂不可采用</span>}</>}))} rows={rows.map(f=>({key:f.key,label:f.label,local:f.local,values:f.values.map(v=><span className={tone(v.state)}>{v.text}<span className="product-local-note">{label(v.state)}</span></span>)}))}/>
          <div className="product-local-toolbar"><h3>曲序与曲名比较</h3><span>未知时长不补造</span></div>
          <div className="product-local-scroll product-local-tracks"><table className="product-local-compare"><thead><tr><th scope="col">碟 / 轨</th><th scope="col">本地曲目</th>{compared.map(v=><th scope="col" key={v.release.id}>{candidateName(v)}</th>)}</tr></thead><tbody>{trackDiffs.length||targetOnly.size?<>{trackDiffs.map(t=><tr key={t.source.location_id}><th scope="row">{t.disc??"未知"} / {t.track??"未知"}</th><td>{value(t.source_title)}<details><summary>来源</summary>{files.get(t.source.location_id)??"未知"}</details></td>{compared.map(v=>{const match=v.tracks.find(x=>x.source.location_id===t.source.location_id);return <td key={v.release.id} className={match?tone(match.title_state):"text-muted-foreground"}>{match?.target_title??"未知"}<span className="product-local-note">{match?label(match.state)+" · "+label(match.title_state):label(v.structure_state)}{match&&v.active_track_ids.includes(match.track_id??-1)?" · 已有活动音源":""}</span></td>;})}</tr>)}{[...targetOnly.entries()].map(([key,row])=><tr key={"extra:"+key}><th scope="row">{row.position}</th><td className="text-amber-800">未见明确本地位置对应</td>{compared.map(v=><td key={v.release.id}>{row.cells.get(v.release.id)?.map(({track})=><div key={track.id}>{track.title??"未知标题"}<span className="product-local-note">登记曲目 · 本次未见对应{v.active_track_ids.includes(track.id)?" · 已有其他活动音源":""}</span></div>)??(v.target_discs?"—":"目标结构未返回")}</td>)}</tr>)}</>:<tr><td colSpan={2+compared.length}>没有已展示的曲目差异。</td></tr>}</tbody></table></div>
        </section>}
    </>}
  </section>;
}
