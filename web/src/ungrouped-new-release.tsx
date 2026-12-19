import { parsedAudio } from "./import-review-state";
import { useLayoutEffect, useState } from "react";
import type { FileEntry, TagField, TagNumber } from "./api";
import type { ArchiveSource, ReviewedNewRelease } from "./archive-batch";
import { Field, Status, Table, optionalNumber, optionalText } from "./common";
import { Button, Input } from "./ui";
import { CreditFields, importCreditPayload, restoreImportCredits } from "./release-operations";
import type { CreditDraft } from "./release-operations";
import { TrackReviewWorkspace } from "./track-review-workspace";
import { sourceDurationMS, durationLabel, trackVisible, selectVisibleNewFixed, type OrdinaryFilter, type OrdinaryDurationEvidence } from "./ordinary-review-view";

type Evidence=OrdinaryDurationEvidence & {file:FileEntry;fields:Record<string,TagField>|null;tag_state:string;disc:TagNumber;track:TagNumber;duplicate_position:boolean};
type Row={source:ArchiveSource;path:string;fields:Record<string,TagField>;discKey:number;number:string;raw:string;title:string;include:boolean;fixed:boolean;fixedExcluded?:boolean;credits:CreditDraft[];duplicate:boolean};
type DiscDraft={key:number;number:string;raw:string};
// 未确认表单允许保留不完整或临时冲突的字段；不将其冒充已审核请求。
export type NewEditionForm={title:string;date:string;label:string;catalog:string;edition:string;credits:CreditDraft[];discs:DiscDraft[];rows:Pick<Row,"source"|"discKey"|"number"|"raw"|"title"|"include"|"fixed"|"fixedExcluded"|"credits">[];coverage:string};
const single=(v?:TagField)=>v?.state==="single"?v.values[0]:"";
const known=(n:number|null)=>n!==null&&Number.isSafeInteger(n)&&n>0?String(n):"";

function prepare(evidence:Evidence[]){
  const discs:DiscDraft[]=[], rows:Row[]=[];
  for(const v of evidence){
    if(!parsedAudio(v.file)||!v.fields||v.file.observation_state!=="observed_unverified")continue;
    const number=known(v.disc.number),raw=single(v.disc.raw);
    let disc=number?discs.find(d=>d.number===number):undefined;
    if(!disc){disc={key:discs.length+1,number,raw};discs.push(disc);}
    else if(disc.raw!==raw)disc.raw="";
    rows.push({source:{location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id},path:v.file.relative_path,fields:v.fields,discKey:disc.key,number:known(v.track.number),raw:single(v.track.raw),title:single(v.fields.TITLE),include:true,fixed:false,credits:[],duplicate:v.duplicate_position});
  }
  return {discs,rows};
}

const sourceKey=(v:ArchiveSource)=>[v.location_id,v.original_file_id,v.version_id].join(":");
function restoreNew(initial:ReturnType<typeof prepare>,resume?:ReviewedNewRelease){
  if(!resume)return undefined;
  const discs=resume.discs.map((d,i)=>({key:i+1,number:known(d.disc.number),raw:d.disc.raw_number??""}));
  const included=resume.discs.flatMap((d,i)=>d.tracks.map(t=>({...t,discKey:i+1})));
  const sources=new Set(initial.rows.map(r=>sourceKey(r.source)));
  const bySource=new Map(included.map(t=>[sourceKey(t.source),t]));
  const fixed=new Set(resume.fixed_sources.map(sourceKey));
  if(!discs.length||!included.length||bySource.size!==included.length||included.some(t=>!sources.has(sourceKey(t.source)))||[...fixed].some(k=>!bySource.has(k)))return undefined;
  return {discs,rows:initial.rows.map(r=>{
    const k=sourceKey(r.source),t=bySource.get(k);
    return t?{...r,discKey:t.discKey,number:known(t.track.number),raw:t.track.raw_number??"",title:t.track.title??"",include:true,fixed:fixed.has(k),fixedExcluded:!fixed.has(k),credits:restoreImportCredits(t.credits,t.new_artist_credits)}:{...r,discKey:discs.find(d=>d.number===initial.discs.find(x=>x.key===r.discKey)?.number)?.key??discs[0].key,include:false,fixed:false,fixedExcluded:true};
  })};
}
export function UngroupedNewRelease({evidence,disabled,allowCUEAttachment=false,resume,form,onEdit,section,onShowTracks,onShowEdition,onDraft}:{evidence:Evidence[];resume?:ReviewedNewRelease;form?:NewEditionForm;onEdit:(value:NewEditionForm)=>void;allowCUEAttachment?:boolean;disabled:boolean;section:"basic"|"edition"|"tracks";onShowTracks:()=>void;onShowEdition:()=>void;onDraft:(draft:ReviewedNewRelease|undefined)=>void}){
  const [initial]=useState(()=>prepare(evidence));
  const [restored]=useState(()=>restoreNew(initial,resume));
  const prior=restored&&!form?resume:undefined;
  const [latest]=useState(()=>form&&form.rows.length===initial.rows.length&&form.rows.every((r,i)=>sourceKey(r.source)===sourceKey(initial.rows[i].source))&&form.discs.length>0&&form.rows.every(r=>form.discs.some(d=>d.key===r.discKey))?form:undefined);
  // 只在挂载时判定是否从旧草稿恢复。当前编辑回传的 form 不是新的恢复请求。
  const [recoveryNotice]=useState(()=>latest?"最新新发行编辑草稿已恢复，仍需明确重新确认。":restored&&!form?"原新发行资料及选择已恢复，仍需明确重新确认。":resume||form?"原录入来源证据已变化，旧选择未恢复，请重新审核。":undefined);
  const albumValues=(key:string)=>[...new Set(initial.rows.flatMap(v=>v.fields[key]?.values??[]))];
  const album=(key:string)=>{const v=albumValues(key);return v.length===1?v[0]:"";};
  const [title,setTitle]=useState(()=>latest?latest.title:prior?prior.release.title:album("ALBUM"));
  const [date,setDate]=useState(()=>latest?latest.date:prior?prior.release.release_date??"":album("DATE"));
  const [label,setLabel]=useState(()=>latest?latest.label:prior?prior.release.label??"":album("LABEL"));
  const [catalog,setCatalog]=useState(()=>latest?latest.catalog:prior?prior.release.catalog_number??"":album("CATALOGNUMBER"));
  const [edition,setEdition]=useState(latest?.edition??prior?.release.edition??"");
  const [coverage]=useState(latest?.coverage??prior?.coverage??"unknown");
  const [credits,setCredits]=useState<CreditDraft[]>(()=>latest?.credits??restoreImportCredits(prior?.credits??[],prior?.new_artist_credits));
  const [discs,setDiscs]=useState(latest?.discs??(form?undefined:restored?.discs)??initial.discs);
  const [rows,setRows]=useState(latest?initial.rows.map((r,i)=>({...r,...latest.rows[i]})):(form?undefined:restored?.rows)??initial.rows);
  const allCreditDrafts=[...credits,...rows.filter(r=>r.include).flatMap(r=>r.credits)];
  const drafts=[...new Map(allCreditDrafts.flatMap(c=>c.newArtist?[[c.newArtist.key,c.newArtist] as const]:[])).values()];
  const importArtists={drafts,nextKey:()=>Math.max(0,...credits.concat(rows.flatMap(r=>r.credits)).map(c=>c.newArtist?.key??0))+1};
  const [approved,setApproved]=useState(false);
  const [trackQuery,setTrackQuery]=useState("");
  const [trackFilter,setTrackFilter]=useState<OrdinaryFilter>("all");
  const [ack,setAck]=useState(false);
  const [error,setError]=useState("");
  const [dirty,setDirty]=useState(false);
  useLayoutEffect(()=>{
    if(!dirty||approved||disabled)return;
    onEdit({title,date,label,catalog,edition,credits,discs,rows:rows.map(({source,discKey,number,raw,title,include,fixed,fixedExcluded,credits})=>({source,discKey,number,raw,title,include,fixed,fixedExcluded,credits})),coverage});
  },[dirty,approved,disabled,title,date,label,catalog,edition,credits,discs,rows,coverage]);
  function changed(){setDirty(true);setApproved(false);setAck(false);setError("");onDraft(undefined);}
  function row(i:number,change:Partial<Row>){setRows(old=>old.map((v,j)=>j===i?{...v,...change}:v));changed();}
  function disc(key:number,change:Partial<DiscDraft>){setDiscs(old=>old.map(v=>v.key===key?{...v,...change}:v));changed();}
  const included=rows.filter(v=>v.include),fixed=included.filter(v=>v.fixed);
  const durationBySource=new Map(evidence.map(e=>[sourceKey({location_id:e.file.location_id,original_file_id:e.file.original_file_id,version_id:e.file.version_id}),sourceDurationMS(e)]));
  const classified=rows.map((v,i)=>{
    const d=discs.find(d=>d.key===v.discKey);
    const duration=durationBySource.get(sourceKey(v.source))??null;
    const knownPositive=(s:string|undefined)=>!!s&&/^\d+$/.test(s.trim())&&Number.isSafeInteger(Number(s))&&Number(s)>0;
    const conflict=v.duplicate||!knownPositive(v.number)||!knownPositive(d?.number)||!v.title.trim()||duration===null||v.include&&rows.some((other,j)=>i!==j&&other.include&&other.discKey===v.discKey&&!!v.number&&Number(other.number)===Number(v.number))||!!d?.number&&discs.some(other=>other.key!==d.key&&Number(other.number)===Number(d.number));
    const pending=v.include&&!v.fixed&&!v.fixedExcluded;
    return {v,i,duration,conflict,pending,visible:trackVisible(trackQuery,trackFilter,[d?.number,v.number,v.raw,v.title,single(v.fields.TITLE),v.path],pending,conflict)};
  });
  const visible=classified.filter(v=>v.visible),visibleIDs=new Set(visible.map(v=>v.i));
  const batchable=visible.filter(({v})=>v.include&&!v.fixed&&!v.fixedExcluded);
  function review(){
    if(disabled||!ack||approved)return;
    try{
      if(!title.trim()||!included.length)throw Error("请明确发行标题及至少一首录入曲目");
      const numbers=new Set<number>();
      const payload=discs.filter(d=>included.some(v=>v.discKey===d.key)).map(d=>{
        const n=optionalNumber(d.number);
        if(n!==null&&numbers.has(n))throw Error("规范碟号重复，请核查分组");
        if(n!==null)numbers.add(n);
        const tracks=new Set<number>();
        return {disc:{number:n,raw_number:optionalText(d.raw)},tracks:included.filter(v=>v.discKey===d.key).map(v=>{
          const n=optionalNumber(v.number);
          if(n!==null&&tracks.has(n))throw Error("同碟规范轨号重复，请修正或保留未知");
          if(n!==null)tracks.add(n);
          return {track:{number:n,raw_number:optionalText(v.raw),title:optionalText(v.title)},source:v.source,...importCreditPayload(v.credits)};
        })};
      });
      onDraft({release:{title:title.trim(),group_id:null,edition:optionalText(edition),release_date:optionalText(date),label:optionalText(label),catalog_number:optionalText(catalog)},...importCreditPayload(credits),discs:payload,coverage,fixed_sources:fixed.map(v=>v.source)});
      setApproved(true);setError("");
    }catch(e){setError(String(e));}
  }
  if(!rows.length||rows.length>100||(!allowCUEAttachment&&evidence.some(v=>/\.cue$/i.test(v.file.relative_path))))return <p className="text-sm text-muted-foreground">当前普通分轨证据不足、超出单次审核范围或含 CUE，不能直接录入新发行。</p>;
  return <section aria-label="未登记新发行审核" className="space-y-3 border-t border-border pt-3">
    {recoveryNotice&&<p role="status">{recoveryNotice}</p>}
    {section==="basic"?<section aria-label="新发行资料工作区" className="space-y-2">
      <h3 className="font-medium">{title||"尚未填写发行标题"}</h3>
      <p>{[date,label,catalog,edition].filter(Boolean).join(" · ")||"可选发行资料未填写"}</p>
      <p>{credits.map(c=>c.name+(c.newArtist?"（待新建："+c.newArtist.name+"）":c.artist?"（已有身份 #"+c.artist+"）":"（待选择身份）")).join("；")||"未明确署名"}</p>
      <Button variant="outline" onClick={onShowEdition}>修改发行资料</Button>
    </section>:section==="edition"?<>
      <h3 className="font-medium">审核新发行资料</h3>
      <p className="text-sm text-muted-foreground">这是独立新发行草案，不会自动合并同名资料。多值及缺失字段需人工审核，未明确署名不创建艺术家。</p>
      <Table headers={["原始资料","值"]} rows={["ALBUM","ALBUMARTIST","DATE","LABEL","CATALOGNUMBER"].map(k=>[k,albumValues(k).join("；")||"未知"])}/>
      <fieldset disabled={disabled} className="grid gap-2 sm:grid-cols-2" onChange={changed}>
        <Field label="发行版标题"><Input required value={title} onChange={e=>setTitle(e.target.value)}/></Field>
        <Field label="发行日期"><Input value={date} onChange={e=>setDate(e.target.value)} placeholder="YYYY / YYYY-MM / YYYY-MM-DD"/></Field>
        <Field label="厂牌"><Input value={label} onChange={e=>setLabel(e.target.value)}/></Field>
        <Field label="目录号"><Input value={catalog} onChange={e=>setCatalog(e.target.value)}/></Field>
        <Field label="版本说明"><Input value={edition} onChange={e=>setEdition(e.target.value)}/></Field>
      </fieldset>
      <CreditFields rows={credits} setRows={v=>{setCredits(v);changed();}} busy={disabled} initialNames={albumValues("ALBUMARTIST")} label="发行版署名（选择独立艺术家）" importArtists={importArtists}/>
      <Button disabled={disabled||!title.trim()} onClick={()=>{onEdit({title,date,label,catalog,edition,credits,discs,rows:rows.map(({source,discKey,number,raw,title,include,fixed,fixedExcluded,credits})=>({source,discKey,number,raw,title,include,fixed,fixedExcluded,credits})),coverage});onShowTracks();}}>审核新发行碟轨与对应</Button>
    </>:<>
      <h3 className="font-medium">新发行碟轨与对应 · {title||"未填写标题"}</h3>
      <p className="text-sm text-muted-foreground">未知碟轨号不补造；每条录入曲目源自明确音频，录入资料与固定音源分开选择。默认不固定音源。</p>
      <Button variant="outline" disabled={disabled} onClick={onShowEdition}>返回发行资料</Button>
      <fieldset disabled={disabled} className="space-y-2">
        <h4 className="font-medium">碟片分组</h4>
        <Table headers={["分组","规范碟号","原始编号"]} rows={discs.map(d=>[d.key,<Input value={d.number} onChange={e=>disc(d.key,{number:e.target.value})}/>,<Input value={d.raw} onChange={e=>disc(d.key,{raw:e.target.value})}/>])}/>
        <Button variant="outline" disabled={discs.length>=50} onClick={()=>{setDiscs(old=>[...old,{key:old.length+1,number:"",raw:""}]);changed();}}>新增审核分组</Button>
        <TrackReviewWorkspace label="普通分轨曲目审核" summary={<><strong>录入 {included.length} 首 · 固定 {fixed.length} 首 · {rows.length-fixed.length} 首未固定 · 当前显示 {visible.length} 首</strong><p>录入目标与建立音源对应是独立操作。</p></>}
          actions={<><Button disabled={!batchable.length} onClick={()=>{setRows(old=>selectVisibleNewFixed(old,visibleIDs));changed();}}>{trackFilter==="all"&&!trackQuery.trim()?"选择固定全部已录入音源":"选择固定当前显示的已录入音源"}</Button><Button variant="outline" disabled={!visible.some(({v})=>v.fixed)} onClick={()=>{setRows(old=>old.map((v,i)=>visibleIDs.has(i)&&v.include?{...v,fixed:false,fixedExcluded:true}:v));changed();}}>清空固定选择</Button></>}
          tools={<><div role="group" aria-label="曲目筛选" className="flex flex-wrap gap-1">{([["all","全部"],["pending","待处理"],["difference","异常"]] as const).map(([key,label])=><Button key={key} variant={trackFilter===key?"default":"outline"} aria-pressed={trackFilter===key} onClick={()=>setTrackFilter(key)}>{label}</Button>)}</div><Input aria-label="搜索曲目" type="search" placeholder="搜索曲号或曲目标题" value={trackQuery} onChange={e=>setTrackQuery(e.target.value)}/><span className="text-xs text-muted-foreground">批量操作仅作用于当前显示的已录入音源，明确排除不会自动恢复。</span></>}
          rows={visible.map(({v,i,duration,conflict})=>({id:v.source.location_id,position:<strong>{discs.find(d=>d.key===v.discKey)?.number||"未知"} / {v.number||"未知"}</strong>,
            source:<><strong>{single(v.fields.TITLE)||"标题未知"}</strong><p className="text-xs text-muted-foreground">来源时长 {durationLabel(duration)}</p>{v.duplicate&&<p className="text-xs text-amber-800">原始位置重复，需审核</p>}<details><summary>来源与目标证据</summary><p>{v.path}</p><p className="text-xs">{Object.entries(v.fields).map(([k,f])=>k+": "+(f.values.join("；")||"未知")).join(" · ")}</p></details></>,
            target:<><strong>{v.include?(v.title||"标题未知"):"不录入曲目"}</strong><p className="text-xs text-muted-foreground">目标时长 尚无独立目标证据 / 未比对</p><details><summary>编辑目标碟轨及署名</summary><div className="space-y-1"><select aria-label={"碟片分组 "+v.path} value={v.discKey} disabled={!v.include} onChange={e=>row(i,{discKey:Number(e.target.value)})}>{discs.map(d=><option key={d.key} value={d.key}>{d.key} · {d.number||"未知"}</option>)}</select><Input aria-label={"规范轨号 "+v.path} value={v.number} disabled={!v.include} onChange={e=>row(i,{number:e.target.value})}/><Input aria-label={"原始轨号 "+v.path} value={v.raw} disabled={!v.include} onChange={e=>row(i,{raw:e.target.value})}/><Input aria-label={"曲目标题 "+v.path} value={v.title} disabled={!v.include} onChange={e=>row(i,{title:e.target.value})}/><CreditFields rows={v.credits} setRows={x=>row(i,{credits:x})} busy={disabled||!v.include} initialNames={v.fields.ARTIST?.values} label="曲目署名" importArtists={importArtists}/></div></details></>,
            state:<><strong>{v.include?(v.fixed?"拟新增并关联":v.fixedExcluded?"明确保持未关联":"新增曲目，未固定"):"不录入"}</strong>{conflict&&<p className="text-xs text-amber-800">存在缺失或冲突证据，需核查</p>}<div className="flex flex-col gap-1 text-sm"><label><input type="checkbox" aria-label={"录入曲目 "+v.path} checked={v.include} onChange={e=>row(i,{include:e.target.checked,fixed:false,fixedExcluded:!e.target.checked||v.fixedExcluded})}/> 录入曲目</label><label><input type="checkbox" aria-label={"固定音源 "+v.path} checked={v.fixed&&v.include} disabled={!v.include} onChange={e=>row(i,{fixed:e.target.checked,fixedExcluded:!e.target.checked})}/> 固定音源</label></div></>
          }))}/>
        <p role="status">录入 {included.length} / {rows.length} 首，固定 {fixed.length} 首；未纳入音频或未知成员不推定完整发行。</p>
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={ack} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/>我已审核发行资料、碟轨分组、来源、署名及所选固定范围，确认仅录入所列资料。</label>
        <Status error={error} loading={false}/>
        <Button disabled={!ack||approved||!included.length} onClick={review}>确认新发行与曲目对应</Button>
        {approved&&<p role="status">新发行与对应已审核，尚未提交。</p>}
      </fieldset>
    </>}
  </section>;
}
