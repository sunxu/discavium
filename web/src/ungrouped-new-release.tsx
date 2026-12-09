import { useState } from "react";
import type { FileEntry, TagField, TagNumber } from "./api";
import type { ArchiveSource, ReviewedNewRelease } from "./archive-batch";
import { Field, Status, Table, optionalNumber, optionalText } from "./common";
import { Button, Input } from "./ui";
import { CreditFields, creditPayload } from "./release-operations";
import type { CreditDraft } from "./release-operations";

type Evidence={file:FileEntry;fields:Record<string,TagField>|null;tag_state:string;disc:TagNumber;track:TagNumber;duplicate_position:boolean};
type Row={source:ArchiveSource;path:string;fields:Record<string,TagField>;discKey:number;number:string;raw:string;title:string;include:boolean;fixed:boolean;credits:CreditDraft[];duplicate:boolean};
type DiscDraft={key:number;number:string;raw:string};
const single=(v?:TagField)=>v?.state==="single"?v.values[0]:"";
const known=(n:number|null)=>n!==null&&Number.isSafeInteger(n)&&n>0?String(n):"";

function prepare(evidence:Evidence[]){
  const discs:DiscDraft[]=[], rows:Row[]=[];
  for(const v of evidence){
    if(v.tag_state!=="parsed"||!v.fields||v.file.observation_state!=="observed_unverified")continue;
    const number=known(v.disc.number),raw=single(v.disc.raw);
    let disc=number?discs.find(d=>d.number===number):undefined;
    if(!disc){disc={key:discs.length+1,number,raw};discs.push(disc);}
    else if(disc.raw!==raw)disc.raw="";
    rows.push({source:{location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id},path:v.file.relative_path,fields:v.fields,discKey:disc.key,number:known(v.track.number),raw:single(v.track.raw),title:single(v.fields.TITLE),include:true,fixed:false,credits:[],duplicate:v.duplicate_position});
  }
  return {discs,rows};
}

export function UngroupedNewRelease({evidence,disabled,allowCUEAttachment=false,section,onShowTracks,onShowEdition,onDraft}:{evidence:Evidence[];allowCUEAttachment?:boolean;disabled:boolean;section:"edition"|"tracks";onShowTracks:()=>void;onShowEdition:()=>void;onDraft:(draft:ReviewedNewRelease|undefined)=>void}){
  const [initial]=useState(()=>prepare(evidence));
  const albumValues=(key:string)=>[...new Set(initial.rows.flatMap(v=>v.fields[key]?.values??[]))];
  const album=(key:string)=>{const v=albumValues(key);return v.length===1?v[0]:"";};
  const [title,setTitle]=useState(()=>album("ALBUM"));
  const [date,setDate]=useState(()=>album("DATE"));
  const [label,setLabel]=useState(()=>album("LABEL"));
  const [catalog,setCatalog]=useState(()=>album("CATALOGNUMBER"));
  const [edition,setEdition]=useState("");
  const [credits,setCredits]=useState<CreditDraft[]>([]);
  const [discs,setDiscs]=useState(initial.discs);
  const [rows,setRows]=useState(initial.rows);
  const [approved,setApproved]=useState(false);
  const [ack,setAck]=useState(false);
  const [error,setError]=useState("");
  function changed(){setApproved(false);setAck(false);setError("");onDraft(undefined);}
  function row(i:number,change:Partial<Row>){setRows(old=>old.map((v,j)=>j===i?{...v,...change}:v));changed();}
  function disc(key:number,change:Partial<DiscDraft>){setDiscs(old=>old.map(v=>v.key===key?{...v,...change}:v));changed();}
  const included=rows.filter(v=>v.include),fixed=included.filter(v=>v.fixed);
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
          return {track:{number:n,raw_number:optionalText(v.raw),title:optionalText(v.title)},source:v.source,credits:creditPayload(v.credits)};
        })};
      });
      onDraft({release:{title:title.trim(),group_id:null,edition:optionalText(edition),release_date:optionalText(date),label:optionalText(label),catalog_number:optionalText(catalog)},credits:creditPayload(credits),discs:payload,coverage:"unknown",fixed_sources:fixed.map(v=>v.source)});
      setApproved(true);setError("");
    }catch(e){setError(String(e));}
  }
  if(!rows.length||rows.length>50||(!allowCUEAttachment&&evidence.some(v=>/\.cue$/i.test(v.file.relative_path))))return <p className="text-sm text-muted-foreground">当前普通分轨证据不足、超出单次审核范围或含 CUE，不能直接录入新发行。</p>;
  return <section aria-label="未登记新发行审核" className="space-y-3 border-t border-border pt-3">
    {section==="edition"?<>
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
      <CreditFields rows={credits} setRows={v=>{setCredits(v);changed();}} busy={disabled} initialNames={albumValues("ALBUMARTIST")} label="发行版署名（选择独立艺术家）"/>
      <Button disabled={disabled||!title.trim()} onClick={onShowTracks}>审核新发行碟轨与对应</Button>
    </>:<>
      <h3 className="font-medium">新发行碟轨与对应 · {title||"未填写标题"}</h3>
      <p className="text-sm text-muted-foreground">未知碟轨号不补造；每条录入曲目源自明确音频，录入资料与固定音源分开选择。默认不固定音源。</p>
      <Button variant="outline" disabled={disabled} onClick={onShowEdition}>返回发行资料</Button>
      <fieldset disabled={disabled} className="space-y-2">
        <h4 className="font-medium">碟片分组</h4>
        <Table headers={["分组","规范碟号","原始编号"]} rows={discs.map(d=>[d.key,<Input value={d.number} onChange={e=>disc(d.key,{number:e.target.value})}/>,<Input value={d.raw} onChange={e=>disc(d.key,{raw:e.target.value})}/>])}/>
        <Button variant="outline" disabled={discs.length>=50} onClick={()=>{setDiscs(old=>[...old,{key:old.length+1,number:"",raw:""}]);changed();}}>新增审核分组</Button>
        <div className="flex flex-wrap items-center gap-2"><Button variant="outline" disabled={!included.length} onClick={()=>{setRows(old=>old.map(v=>({...v,fixed:v.include})));changed();}}>选择固定全部已录入音源</Button><Button variant="outline" disabled={!fixed.length} onClick={()=>{setRows(old=>old.map(v=>({...v,fixed:false})));changed();}}>清空固定选择</Button></div>
        <Table scrollClassName="max-h-[55vh] overflow-auto" headers={["录入","原始音频","目标碟","规范轨号","原始编号","曲目标题及署名","固定音源"]} rows={rows.map((v,i)=>[
          <input type="checkbox" aria-label={"录入曲目 "+v.path} checked={v.include} onChange={e=>row(i,{include:e.target.checked,fixed:false})}/>,
          <div className="min-w-32 break-all">{v.path}<div className="text-xs text-muted-foreground">{v.duplicate?"原始位置重复，需审核":single(v.fields.TITLE)||"标题未知"}</div></div>,
          <select aria-label={"碟片分组 "+v.path} value={v.discKey} disabled={!v.include} onChange={e=>row(i,{discKey:Number(e.target.value)})}>{discs.map(d=><option key={d.key} value={d.key}>{d.key} · {d.number||"未知"}</option>)}</select>,
          <Input aria-label={"规范轨号 "+v.path} value={v.number} disabled={!v.include} onChange={e=>row(i,{number:e.target.value})}/>,
          <Input aria-label={"原始轨号 "+v.path} value={v.raw} disabled={!v.include} onChange={e=>row(i,{raw:e.target.value})}/>,
          <div className="min-w-40 space-y-1"><Input aria-label={"曲目标题 "+v.path} value={v.title} disabled={!v.include} onChange={e=>row(i,{title:e.target.value})}/><details><summary className="text-xs">原始标签与曲目署名</summary><p className="text-xs">{Object.entries(v.fields).map(([k,f])=>k+": "+(f.values.join("；")||"未知")).join(" · ")}</p><CreditFields rows={v.credits} setRows={x=>row(i,{credits:x})} busy={disabled||!v.include} initialNames={v.fields.ARTIST?.values} label="曲目署名"/></details></div>,
          <input type="checkbox" aria-label={"固定音源 "+v.path} checked={v.fixed&&v.include} disabled={!v.include} onChange={e=>row(i,{fixed:e.target.checked})}/>
        ])}/>
        <p role="status">录入 {included.length} / {rows.length} 首，固定 {fixed.length} 首；未纳入音频或未知成员不推定完整发行。</p>
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={ack} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/>我已审核发行资料、碟轨分组、来源、署名及所选固定范围，确认仅录入所列资料。</label>
        <Status error={error} loading={false}/>
        <Button disabled={!ack||approved||!included.length} onClick={review}>确认新发行与曲目对应</Button>
        {approved&&<p role="status">新发行与对应已审核，尚未提交。</p>}
      </fieldset>
    </>}
  </section>;
}
