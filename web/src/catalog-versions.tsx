import {useEffect,useRef,useState} from "react";
import {api,APIError,type Release as LocalRelease} from "./api";
import {Status,useLoad} from "./common";
import {Button} from "./ui";
import {importReceiptMatches} from "./musicbrainz-import-receipt";
import {reviewStorage} from "./recovery-storage";

type SourceTrack={id:string;title?:string;number?:string;position?:number;recording?:{title:string}};
type Medium={position?:number;format?:string;"track-count"?:number;tracks?:SourceTrack[]};
type Version={id:string;title:string;date?:string;country?:string;status?:string;disambiguation?:string;barcode?:string;"release-group"?:{id:string;title:string};"artist-credit"?:{name?:string;joinphrase?:string;artist:{name:string}}[];"label-info"?:{"catalog-number"?:string;label?:{name:string}}[];media?:Medium[]};
type VersionPage={group_id:number;group_mbid:string;fetched_at:string;cached:boolean;count:number;offset:number;items:{source:Version;local_release_id?:number;identity_conflict:boolean}[]};
type Detail={value:Version;fetched_at:string;cached:boolean};
type Preview={group_id:number;import:{evidence_key:string;source:Version;fetched_at:string;release:LocalRelease;warnings:string[]};edition_options:{field:string;value:string|null}[]};
type FrozenImport={request_key:string;release_mbid:string;evidence_key:string;expected_group_id:number;edition_fields:string[]};
type Receipt={edition_fields?:string[];request_key:string;release:LocalRelease;preview:{evidence_key:string;source:Version}};
const importKey="discavium:musicbrainz-import";
const names:Record<string,string>={release_date:"发行日期",label:"厂牌",catalog_number:"目录号",region:"地区",barcode:"条码",medium:"介质"};
function credit(v:Version){return v["artist-credit"]?.map(c=>(c.name??c.artist.name)+(c.joinphrase??"")).join("")||"署名未知";}
function medium(v:Version){return v.media?.map(m=>m.format??"未知介质").join(" / ")||"介质未知";}
function catalog(v:Version){return v["label-info"]?.map(l=>[l.label?.name,l["catalog-number"]].filter(Boolean).join(" · ")).filter(Boolean).join(" / ")||"厂牌及目录号未知";}
export function CatalogVersions({groupID,revision,openRelease}:{groupID:number;revision:number;openRelease:(id:number)=>void}){
 const identity=useLoad<{group_id:number;mbid?:string;state:string}>("/release-groups/"+groupID+"/catalog-identity?revision="+revision);
 const [page,setPage]=useState<VersionPage>(),[detail,setDetail]=useState<Detail>(),[preview,setPreview]=useState<Preview>(),[fields,setFields]=useState<string[]>([]),[error,setError]=useState(""),[busy,setBusy]=useState(false),[pending,setPending]=useState<FrozenImport>();
 const request=useRef<AbortController|null>(null),dialog=useRef<HTMLDialogElement>(null);
 const frozenOther=()=>{try{return reviewStorage.getItem(importKey)!==null;}catch{return true;}};
 useEffect(()=>()=>request.current?.abort(),[]);
 useEffect(()=>{const el=dialog.current;if(preview&&el&&!el.open)el.showModal();return()=>{if(el?.open)el.close();};},[preview]);
 async function perform<T>(path:string,body:unknown,done:(value:T)=>void){
  if(request.current||pending)return;const c=new AbortController();request.current=c;setBusy(true);setError("");
  try{const value=await api<T>(path,"POST",body,c.signal);if(!c.signal.aborted)done(value);}catch(e){if(!c.signal.aborted)setError(String(e));}finally{if(request.current===c){request.current=null;setBusy(false);}}
 }
 function fetchPage(offset:number){void perform<VersionPage>("/musicbrainz/group-versions",{group_id:groupID,offset},v=>{if(v.group_id!==groupID||v.group_mbid!==identity.data?.mbid)throw new Error("发行组身份已变化，请重新读取。");setPage(v);setDetail(undefined);});}
 function fetchDetail(id:string){void perform<Detail>("/musicbrainz/lookup",{id},v=>{if(v.value.id!==id||v.value["release-group"]?.id!==page?.group_mbid)throw new Error("发行版归属已变化或无法确认，请核查身份。");setDetail(v);});}
 function review(){if(!detail||frozenOther())return;void perform<Preview>("/musicbrainz/group-version-preview",{group_id:groupID,id:detail.value.id},v=>{if(v.group_id!==groupID||v.import.source.id!==detail.value.id||v.import.source["release-group"]?.id!==page?.group_mbid||v.import.fetched_at!==detail.fetched_at)throw new Error("冻结资料发生变化，请重新获取详情。");setFields(v.edition_options.filter(o=>o.value!=null).map(o=>o.field));setPreview(v);});}
 async function confirm(){
  if(!preview||busy||request.current)return;
  const p=pending??{request_key:crypto.randomUUID(),release_mbid:preview.import.source.id,evidence_key:preview.import.evidence_key,expected_group_id:groupID,edition_fields:fields};
  const raw=JSON.stringify(p),retrying=!!pending;
  const controller=new AbortController();request.current=controller;
  let sent=false,received=false;
  setBusy(true);setError("");
  try{
   if(retrying){if(reviewStorage.getItem(importKey)!==raw)throw Error("冻结发行登记请求已变化，不能覆盖。");}
   else {if(frozenOther())throw Error("存在未决发行采用请求，不能覆盖。");reviewStorage.setItem(importKey,raw);}
   setPending(p);sent=true;
   const r=await api<Receipt>("/musicbrainz/import-confirm","POST",p,controller.signal);
   received=true;
   if(!importReceiptMatches(p,r)||reviewStorage.getItem(importKey)!==raw)throw Error("确认回执与冻结对象或采用字段不一致，保留原请求核查。");
   if(controller.signal.aborted)return;
   reviewStorage.removeItem(importKey);setPending(undefined);setPreview(undefined);openRelease(r.release.id);
  }catch(e){
   // 只有服务明确拒绝、尚未收取回执且仍为原冻结字节时才解除。
   // 后端先检查持久请求键，再检查临时资料缓存；已确认的原样请求可重放。
   if(sent&&!received&&!controller.signal.aborted&&e instanceof APIError&&[400,403,409,413,415].includes(e.status)&&reviewStorage.getItem(importKey)===raw){
    reviewStorage.removeItem(importKey);setPending(undefined);setPreview(undefined);
   }
   if(!controller.signal.aborted)setError(String(e));
  }finally{if(request.current===controller){request.current=null;setBusy(false);}}
 }

 if(identity.error)return <Status error={identity.error} loading={false}/>;
 if(identity.data?.state!=="confirmed")return <p className="text-sm text-muted-foreground">{identity.data?.state==="conflict"?"发行组外部身份存在冲突，先核查身份。":"暂无明确 MusicBrainz 发行组身份；仅展示本地登记版本。"}</p>;
 return <section aria-label="MusicBrainz 发行版本" className="space-y-3 border border-border rounded-lg p-3">
  <div className="flex flex-wrap items-center justify-between gap-2"><div><h3 className="font-semibold">已知发行版本</h3><p className="text-xs text-muted-foreground">{page?("MusicBrainz 返回 "+page.count+" 版 · "+new Date(page.fetched_at).toLocaleString()):"外部发行目录尚未获取"}</p></div><Button variant="outline" disabled={busy||!!pending} onClick={()=>fetchPage(0)}>{page?"重新获取发行版本":"获取发行版本"}</Button></div>
  {busy&&!preview&&<Button variant="outline" onClick={()=>request.current?.abort()}>取消获取</Button>}
  {!preview&&<Status error={error} loading={busy}/>}
  {page&&<><ul aria-label="外部发行版本列表" className="divide-y divide-border">{page.items.map(({source:v,local_release_id,identity_conflict})=><li key={v.id} className="py-3 flex flex-wrap gap-2 justify-between items-center"><div className="min-w-0 flex-1"><p className="font-medium break-words">{v.title}</p><p className="text-sm break-words">{credit(v)} · {v.date||"日期未知"} · {v.country||"地区未知"} · {medium(v)}</p><p className="text-xs text-muted-foreground break-words">{catalog(v)}{v.disambiguation?" · "+v.disambiguation:""} · {v.status||"发行状态未知"}</p><details className="text-xs"><summary>版本身份</summary><p className="break-all">{v.id}</p></details></div>{identity_conflict?<p className="text-sm text-destructive">已有发行身份归属不同，待核查</p>:local_release_id?<Button variant="outline" disabled={busy} onClick={()=>openRelease(local_release_id)}>打开已登记版本</Button>:<Button variant="outline" disabled={busy||!!pending} onClick={()=>fetchDetail(v.id)}>查看版本与曲目</Button>}</li>)}</ul>
  {!page.items.length&&<p className="text-sm text-muted-foreground">本次查询未返回具体版本</p>}{(page.offset>0||page.count>20)&&<div className="flex flex-wrap items-center gap-2"><Button variant="outline" disabled={busy||page.offset===0} onClick={()=>fetchPage(Math.max(0,page.offset-20))}>上一页</Button><span className="text-sm">第 {Math.floor(page.offset/20)+1} 页</span><Button variant="outline" disabled={busy||page.offset+page.items.length>=page.count} onClick={()=>fetchPage(page.offset+20)}>下一页</Button></div>}</>}
  {detail&&<div className="space-y-2 border-t border-border pt-3"><div className="flex flex-wrap justify-between gap-2"><h4 className="font-medium break-words">{detail.value.title} · 版本详情</h4><Button variant="outline" disabled={busy||!!pending} onClick={()=>setDetail(undefined)}>关闭版本详情</Button></div><p className="text-sm">{credit(detail.value)} · {detail.value.date||"日期未知"} · {detail.value.country||"地区未知"} · {medium(detail.value)} · {catalog(detail.value)}</p>
    {detail.value.media?.length?detail.value.media.map((m,i)=><div key={i} className="space-y-1"><h5 className="font-medium text-sm">介质 {m.position??"位置未知"} · {m.format??"格式未知"} · {m["track-count"]??"数量未知"} 首</h5>{m.tracks?.length?<ol className="text-sm list-none">{m.tracks.map(t=><li key={t.id} className="py-1 break-words">{t.number??t.position??"位置未知"} · {t.title??t.recording?.title??"标题未知"}</li>)}</ol>:<p className="text-sm text-muted-foreground">轨清单未返回或未知</p>}</div>):<p className="text-sm text-muted-foreground">介质及轨清单未知</p>}
    <Button disabled={busy||!!pending||frozenOther()} onClick={review}>审核登记此发行版</Button>
  </div>}
  {preview&&<dialog ref={dialog} className="rd-edit-dialog" aria-labelledby="catalog-version-review" onCancel={e=>{e.preventDefault();if(!busy&&!pending)setPreview(undefined);}}><div className="space-y-3"><h2 id="catalog-version-review" className="text-xl font-semibold">确认登记发行版</h2><p className="font-medium break-words">{preview.import.source.title}</p><p className="text-sm">只登记明确选择的版本和资料，并保留真实来源。不会确认任何音频关联、实际收藏或愿望。</p><fieldset className="space-y-2"><legend className="font-medium">采用版本字段</legend>{preview.edition_options.map(o=><label key={o.field} className="flex gap-2 items-start text-sm"><input type="checkbox" disabled={busy||!!pending||o.value==null} checked={fields.includes(o.field)} onChange={e=>setFields(old=>e.target.checked?[...old,o.field]:old.filter(x=>x!==o.field))}/><span>{names[o.field]||o.field}：{o.value??"未知"}</span></label>)}</fieldset>{preview.import.warnings.map((w,i)=><p key={i} className="text-xs text-muted-foreground">{w}</p>)}{pending&&<p role="status" className="text-sm">结果未核实，只能重试同一冻结确认。</p>}<Status error={error} loading={busy}/><div className="flex flex-wrap gap-2 justify-end"><Button variant="outline" disabled={busy||!!pending} onClick={()=>setPreview(undefined)}>取消</Button><Button disabled={busy} onClick={()=>void confirm()}>{pending?"重试同一确认":"确认登记"}</Button></div></div></dialog>}
 </section>;
}
