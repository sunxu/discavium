import { useState } from "react";
import { api } from "./api";
import type { ArtistCredit, Disc, Release, Track } from "./api";
import { Button, Input } from "./ui";
import { Field, Paged, Status } from "./common";
import { LocalEditionGrid } from "./local-edition-grid";
import type { Inspection } from "./cue-review";

type ExternalSource={id:string;country:string|null;barcode:string|null;media:{position:number|null;format:string|null;"track-count":number|null;tracks:{length:number|null;position:number|null}[]|null}[]|null};
type ExternalReceipt={release?:Release;preview:{release:Release;source:ExternalSource;fetched_at:string}};
type ExternalEvidence={source:ExternalSource;fetchedAt:string;kind:"初始导入"|"活动绑定"};
type Version={release:Release;credits:ArtistCredit[];discs:{disc:Disc;tracks:Track[]}[];external?:ExternalEvidence;externalUnavailable?:boolean};
async function readExternal(id:number):Promise<ExternalEvidence|undefined>{
  const binding=await api<{imported:boolean;active:ExternalReceipt|null}>("/releases/"+id+"/musicbrainz-binding");
  const receipt=binding.imported?await api<ExternalReceipt>("/releases/"+id+"/musicbrainz-import"):binding.active;
  if(!receipt)return undefined;
  const localID=binding.imported?receipt.release?.id:receipt.preview.release.id;
  if(localID!==id||!receipt.preview.source.id)throw Error("外部发行凭据身份不一致");
  return {source:receipt.preview.source,fetchedAt:receipt.preview.fetched_at,kind:binding.imported?"初始导入":"活动绑定"};
}
function externalDuration(source:ExternalSource):string|undefined{
  const media=source.media;
  if(!media?.length||media.some((m,i)=>m.position!==i+1||!m.tracks?.length||m["track-count"]!==m.tracks.length||m.tracks.some((t,j)=>t.position!==j+1||t.length==null||!Number.isSafeInteger(t.length)||t.length<=0)))return undefined;
  const ms=media.reduce((sum,m)=>sum+m.tracks!.reduce((n,t)=>n+t.length!,0),0);
  if(!Number.isSafeInteger(ms))return undefined;
  const sec=Math.round(ms/1000);return Math.floor(sec/60)+":"+String(sec%60).padStart(2,"0")+"（外部声明）";
}
async function readAll<T extends {id:number}>(path:string):Promise<T[]>{
  const out:T[]=[];let after=0;
  for(;;){
    const page=await api<T[]>(path+"?limit=50&after="+after);
    if(page.some(v=>v.id<=after)||out.length+page.length>1000)throw Error("登记结构超出比较范围或分页身份无效");
    out.push(...page);if(page.length<50)return out;after=page[page.length-1].id;
  }
}
const known=(v:string|null|undefined)=>v?.trim()||"未知";
export function CUEEditionComparison({document,query,onQuery,release,disc,onTarget,disabled}:{document:Inspection["document"];query:string;onQuery:(v:string)=>void;release?:Release;disc?:Disc;onTarget:(r:Release|undefined,d:Disc|undefined)=>void;disabled:boolean}){
  const [searched,setSearched]=useState<string>();
  const [selected,setSelected]=useState<Release[]>([]);
  const [versions,setVersions]=useState<Version[]>([]);
  const [compared,setCompared]=useState(false);
  const [differences,setDifferences]=useState(true);
  const [discs,setDiscs]=useState<Record<number,number>>({});
  const [busy,setBusy]=useState(false),[error,setError]=useState("");
  const locked=disabled||busy;
  // 比较范围不是正式采用范围；只有明确的目标操作才改变审核上下文。
  const reset=()=>{setSelected([]);setVersions([]);setCompared(false);setDiscs({});setError("");};
  const outsideComparison=!!release&&!!disc&&(!selected.some(v=>v.id===release.id)||(compared&&(!versions.some(v=>v.release.id===release.id&&v.discs.some(d=>d.disc.id===disc.id))||discs[release.id]!==disc.id)));
  async function compare(){
    if(locked||!selected.length)return;
    setBusy(true);setError("");
    try{
      const next=await Promise.all(selected.map(async r=>{
        const [ds,credits,evidence]=await Promise.all([readAll<Disc>("/releases/"+r.id+"/discs"),api<ArtistCredit[]>("/releases/"+r.id+"/credits"),readExternal(r.id).then(external=>({external,externalUnavailable:false})).catch(()=>({external:undefined,externalUnavailable:true}))]);
        if(ds.some(d=>d.release_id!==r.id))throw Error("登记碟片归属已变化");
        if(ds.length>100)throw Error("登记碟片超出比较范围，请缩小目标");
        const result=await Promise.all(ds.map(async d=>{const tracks=await readAll<Track>("/discs/"+d.id+"/tracks");if(tracks.some(t=>t.disc_id!==d.id))throw Error("登记曲目归属已变化");return {disc:d,tracks};}));
        return {release:r,credits:credits??[],discs:result,...evidence};
      }));
      setVersions(next);setDiscs(old=>Object.fromEntries(next.flatMap(v=>v.discs.some(d=>d.disc.id===old[v.release.id])?[[v.release.id,old[v.release.id]]]:[])));setCompared(true);
    }catch(e){setError(String(e));}finally{setBusy(false);}
  }
  const local=(...keys:string[])=>{const v=[...new Set(document.fields.filter(f=>keys.includes(f.key)).map(f=>f.value.trim()).filter(Boolean))];return v.length?v.join("；"):"未知";};
  const candidateName=(v:Version)=>[v.release.edition,v.release.release_date,v.release.catalog_number].filter(Boolean).join(" · ")||v.release.title;
  const chosen=(v:Version)=>v.discs.find(d=>d.disc.id===discs[v.release.id]);
  const rawTracks=document.tracks.filter(t=>t.kind.toUpperCase()==="AUDIO");
  const unavailable="未提供 / 未比对";
  const count=(v:Version)=>v.discs.reduce((sum,d)=>sum+d.tracks.length,0);
  const external=(v:Version,read:(s:ExternalSource)=>string|null|undefined)=>v.external?read(v.external.source)?.trim()||unavailable:v.externalUnavailable?"外部凭据读取失败":unavailable;
  // 登记结构并不是外部发行的完整结构；不从单份 CUE 推断整版碟数、介质或总时长。
  const fields=[
    {key:"title",label:"发行名称",local:local("TITLE"),values:versions.map(v=>v.release.title)},
    {key:"artist",label:"艺术家署名",local:local("PERFORMER"),values:versions.map(v=>v.credits.map(c=>c.credited_name+c.join_phrase).join("").trim()||"未知")},
    {key:"date",label:"日期",local:local("DATE","REM DATE"),values:versions.map(v=>known(v.release.release_date))},
    {key:"edition",label:"版本",local:"未知",values:versions.map(v=>known(v.release.edition))},
    {key:"region",label:"地区",local:unavailable,values:versions.map(v=>external(v,s=>s.country))},
    {key:"label",label:"厂牌",local:unavailable,values:versions.map(v=>known(v.release.label))},
    {key:"medium",label:"介质",local:unavailable,values:versions.map(v=>external(v,s=>s.media?.map(m=>"碟 "+(m.position??"未知")+" · "+(m.format??"未知")).join("；")))},
    {key:"catalog",label:"目录号",local:local("CATALOG"),values:versions.map(v=>known(v.release.catalog_number))},
    {key:"barcode",label:"条码",local:unavailable,values:versions.map(v=>external(v,s=>s.barcode))},
    {key:"discs",label:"碟数（登记）",local:unavailable,values:versions.map(v=>String(v.discs.length))},
    {key:"tracks",label:"曲目数（本地声明 / 发行登记）",local:String(rawTracks.length),values:versions.map(v=>String(count(v)))},
    {key:"structure",label:"登记碟片结构",local:"单份 CUE 不证明整版碟数",values:versions.map(v=>v.discs.map(d=>"碟 "+(d.disc.number??d.disc.raw_number??"未知")+" · "+d.tracks.length+" 个曲位").join("；")||"无登记碟")},
    {key:"order",label:"曲目顺序（比较碟）",local:rawTracks.map(t=>t.raw_number).join(" / ")||unavailable,values:versions.map(v=>{const d=chosen(v);return d?d.tracks.slice().sort((a,b)=>(a.number??Infinity)-(b.number??Infinity)||a.id-b.id).map(t=>t.raw_number??t.number??"未知").join(" / ")||"无登记曲目":"请选择比较碟";})},
    {key:"duration",label:"总时长",local:unavailable,values:versions.map(v=>external(v,externalDuration))},
    {key:"mbid",label:"MusicBrainz Release MBID",local:unavailable,values:versions.map(v=>external(v,s=>s.id))},
    {key:"disc-id",label:"Disc ID",local:unavailable,values:versions.map(()=>unavailable)},
    {key:"external-source",label:"外部资料凭据",local:unavailable,values:versions.map(v=>v.external?v.external.kind+" · "+v.external.fetchedAt:v.externalUnavailable?"外部凭据读取失败":unavailable)},
  ].map(f=>({...f,local:f.local==="未知"?unavailable:f.local,values:f.values.map(v=>v==="未知"?unavailable:v)}))
    .filter(f=>!differences||f.values.some(v=>v!==f.local));
  const positions=[...new Set([...rawTracks.map(t=>t.number),...versions.flatMap(v=>chosen(v)?.tracks.flatMap(t=>t.number==null?[]:[t.number])??[])])].sort((a,b)=>a-b);
  const trackRows=positions.map(n=>{
    const original=rawTracks.filter(t=>t.number===n);
    const title=original.length===1?original[0].fields.filter(f=>f.key==="TITLE").map(f=>f.value).join("；")||"未知":original.length?"位置歧义":"未见本地轨位";
    const matches=versions.map(v=>chosen(v)?.tracks.filter(t=>t.number===n));
    const values=matches.map(m=>!m?"请选择比较碟":m.length!==1?m.length?"登记位置歧义":"未见此位置":known(m[0].title));
    return {key:String(n),label:String(n),local:title,values,diff:title==="未知"||values.some(v=>v!==title)};
  }).filter(v=>!differences||v.diff);
  return <section aria-label="CUE 本地发行版本比较" className="product-local-review">
    {!compared?<><div className="product-local-intro"><h3>本地发行建议</h3><p>只读查询登记版本；选择 1–3 个版本进行并列比较。采样证据将在明确目标碟后独立核验。登记资料未提供的字段不推测填写。</p></div>
      <form className="product-local-query" onSubmit={e=>{e.preventDefault();reset();setSearched(query.trim());}}>
        <Field label="CUE 本地发行标题"><Input disabled={locked} value={query} onChange={e=>{onQuery(e.target.value);setSearched(undefined);reset();}}/></Field>
        <Button type="submit" disabled={locked}>查询本地 CUE 发行</Button>
      </form>
      {searched!==undefined&&<><Paged<Release> key={searched} path={searched?"/releases/query?title="+encodeURIComponent(searched):"/releases"} id={v=>v.id} headers={["比较","发行名称","日期","版本","目录号"]} cells={v=>[<input type="checkbox" aria-label={"比较 CUE 发行版 #"+v.id} checked={selected.some(x=>x.id===v.id)} disabled={locked||selected.length>=3&&!selected.some(x=>x.id===v.id)} onChange={e=>{setSelected(old=>e.target.checked?[...old,v]:old.filter(x=>x.id!==v.id));}}/>,v.title,known(v.release_date),known(v.edition),known(v.catalog_number)]}/>
      <div className="product-local-toolbar"><span>已选 {selected.length}/3</span><Button disabled={locked||!selected.length} onClick={()=>void compare()}>比较所选 CUE 版本（{selected.length}）</Button></div></>}
    </>:<section aria-label="候选 CUE 版本并列比较" className="product-local-comparison">
      <div className="product-local-toolbar"><h3>发行版本比较</h3><Button variant="outline" disabled={locked} onClick={()=>setCompared(false)}>返回查询与选择版本</Button><label><input type="checkbox" checked={differences} onChange={e=>setDifferences(e.target.checked)}/> 仅显示差异</label></div>
      <LocalEditionGrid columns={versions.map(v=>({key:v.release.id,header:<><span className="product-local-column-name">{candidateName(v)}</span><span className="product-local-note">{v.release.title}</span><Field label={"比较碟片 #"+v.release.id}><select disabled={locked} value={discs[v.release.id]??""} onChange={e=>{setDiscs(old=>({...old,[v.release.id]:Number(e.target.value)}));}}><option value="">明确选择</option>{v.discs.map(d=><option key={d.disc.id} value={d.disc.id}>碟 {d.disc.number??d.disc.raw_number??"未知"}</option>)}</select></Field><Button aria-label={"使用 CUE 发行版 #"+v.release.id} disabled={locked||!chosen(v)} aria-pressed={release?.id===v.release.id&&disc?.id===chosen(v)?.disc.id} onClick={()=>{const next=chosen(v);if(next&&(release?.id!==v.release.id||disc?.id!==next.disc.id))onTarget(v.release,next.disc);}}>使用此版本及碟片</Button></>}))} rows={fields}/>
      <p className="product-local-note">曲目数为本地 CUE 的 AUDIO 声明及各发行的实际登记数量；未提供或未比对不等于冲突。地区、介质、条码、外部总时长及 Release MBID 来自已保存的初始导入或活动绑定凭据，并非当前正式采用字段或实时外部查询；缺失或读取失败明确标出。现有来源接口未提供 Disc ID。</p>
      <h3>曲序与曲名比较</h3><p className="product-local-note">按明确选择的各版碟片对照；未知时长不补造。此处不确认音频关系。</p>
      <LocalEditionGrid kind="tracks" columns={versions.map(v=>({key:v.release.id,header:candidateName(v)}))} rows={trackRows}/>
      {versions.some(v=>chosen(v)?.tracks.some(t=>t.number==null))&&<p role="status">存在未知登记轨号，请在明确目标后的曲目审核中核查。</p>}
    </section>}
    <div aria-label="正式 CUE 目标" className="product-local-toolbar">
      {release&&disc?<><p role="status">已选目标：{release.title} · {release.edition??"版本未知"} · 碟 {disc.number??disc.raw_number??"未知"}</p><Button variant="outline" disabled={locked} onClick={()=>onTarget(undefined,undefined)}>撤销已选正式目标</Button></>:<p role="status">尚未明确选择正式目标发行及碟片。</p>}
      {outsideComparison&&<p role="status">当前比较范围与正式目标不同；已保留原目标。可明确选择其他版本及碟片，或撤销已选目标。</p>}
    </div>
    <Status error={error} loading={busy}/>
  </section>;
}
