import {useEffect,useRef,useState} from "react";
import {api,APIError} from "./api";
import {reviewStorage} from "./recovery-storage";
import {Status,useLoad} from "./common";
import {Button,Input} from "./ui";
import {hasFrozenScope} from "./collection-intent-scope";

export const collectionStates:Record<string,string>={complete:"已完整收藏",held_unknown:"已持有 · 完整度未知",partial:"部分收藏",needs_review:"待核查",not_held:"尚未收藏"};
const states:Record<string,string>={pending:"待处理",wanted:"待收藏",review:"待核查",waiting:"等待发行",achieved:"已达成",cancelled:"已取消",all:"所有目标"};
export type Target={key:string;kind:"g"|"r";id:number;title:string;artists:string[];artist_ids:number[];date:string;edition?:string;label?:string;catalog_number?:string;region?:string;medium?:string;manual:boolean;dynamic_sources:{artist_id:number;name:string;profile_id:number;profile_name:string}[];collection_state:string;review_evidence:number;status:string};
type TargetList={items:Target[];total:number;counts:Record<string,number>;unknown_directories:number};
export type ManualChange={keys:string[];enable:boolean};
type Preview={change:ManualChange;items:{target:Target;disposition:"add"|"remove"|"unchanged"|"not_applicable"}[];evidence_key:string};
type Frozen={preview:Preview;request_key:string};
const storageKey="discavium:collection-manual-target";
export function hasFrozenManual(){try{return reviewStorage.getItem(storageKey)!==null;}catch{return true;}}
function readFrozen():Frozen|null{const raw=reviewStorage.getItem(storageKey);return raw?JSON.parse(raw):null;}
function requirement(t:Target){return t.kind==="g"?"任意完整版本":"指定版本 · "+[t.edition,t.medium,t.region,t.date,t.catalog_number,t.label].filter(Boolean).join(" · ");}
function Identity({target:t}:{target:Target}){return <div className="min-w-0 space-y-1"><p className="font-medium break-words">{t.title||"对象 "+t.key}</p><p className="text-sm text-muted-foreground break-words">{t.artists.join("、")||"署名未知"} · {t.date||"日期未知"} · {requirement(t)}</p><p className="text-xs text-muted-foreground">{t.kind==="g"?"专辑":"发行版"} #{t.id}</p></div>;}
function Sources({target:t}:{target:Target}){return <div className="space-y-1 text-sm break-words">{t.manual&&<p>手动目标</p>}{t.dynamic_sources.map(s=><p key={s.artist_id}>艺术家范围：{s.name} #{s.artist_id} · {s.profile_name}</p>)}{!t.manual&&!t.dynamic_sources.length&&<p className="text-muted-foreground">无当前来源</p>}</div>;}
export function ManualTargetDialog({change,cancel,done}:{change?:ManualChange;cancel:()=>void;done:()=>void}){
 const ref=useRef<HTMLDialogElement>(null),heading=useRef<HTMLHeadingElement>(null);
 const [frozen,setFrozen]=useState<Frozen|null>(()=>{try{return readFrozen();}catch{return null;}});
 const [preview,setPreview]=useState<Preview|undefined>(frozen?.preview),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const [receipt,setReceipt]=useState(false);
 useEffect(()=>{const el=ref.current;if(!el)return;const trigger=document.activeElement instanceof HTMLElement?document.activeElement:null;el.showModal();return()=>{if(el.open)el.close();requestAnimationFrame(()=>{if(trigger?.isConnected)trigger.focus({preventScroll:true});});};},[]);
 useEffect(()=>{if(preview)heading.current?.focus();},[preview]);
 async function load(){if(!change||busy||hasFrozenManual()||hasFrozenScope())return;setBusy(true);setError("");try{setPreview(await api<Preview>("/collection-targets/preview","POST",change));}catch(e){setError(String(e));}finally{setBusy(false);}}
 useEffect(()=>{if(!frozen&&change)void load();},[]);
 async function send(){if(!preview||busy||receipt)return;setBusy(true);setError("");const request=frozen??{preview,request_key:crypto.randomUUID()};const retrying=!!frozen;
  try{if(!frozen&&(hasFrozenManual()||hasFrozenScope()))throw new Error("存在未核实的冻结操作，不能覆盖。");reviewStorage.setItem(storageKey,JSON.stringify(request));setFrozen(request);
   const result=await api<Preview>("/collection-targets/confirm","POST",{change:request.preview.change,evidence_key:request.preview.evidence_key,request_key:request.request_key});
   if(result.evidence_key!==request.preview.evidence_key)throw new Error("确认回执与冻结预览不一致");reviewStorage.removeItem(storageKey);setFrozen(null);setPreview(result);setReceipt(true);
  }catch(e){if(!retrying&&e instanceof APIError&&[400,404,409].includes(e.status)){reviewStorage.removeItem(storageKey);setFrozen(null);setPreview(undefined);setError("未提交：当前目标或收藏证据已变化，请重新预览。"+e.message);}else setError(String(e));}finally{setBusy(false);}
 }
 const enable=preview?.change.enable??change?.enable, title=enable?"加入任意完整版本或指定版愿望":"移除手动来源";
 const actions={add:"新增手动来源",remove:"解除手动来源",unchanged:enable?"已有手动来源，不重复":"没有手动来源，保持现状",not_applicable:"不适用，保持现状"};
 return <dialog ref={ref} className="rd-edit-dialog" aria-labelledby="manual-target-heading" onCancel={e=>{e.preventDefault();if(!busy&&!frozen)(receipt?done:cancel)();}}>
  <div className="space-y-4 min-w-0"><h2 id="manual-target-heading" ref={heading} tabIndex={-1} className="text-xl font-semibold">{receipt?"手动目标变更完成":title}</h2>
  <p className="text-sm text-muted-foreground">仅改变所选对象的手动意愿。动态来源、实际收藏、发行资料及原件不变。</p>
  {preview&&<><p role="status" className="text-sm">固定 {preview.items.length} 项 · {receipt?"已处理":"将变更"} {preview.items.filter(i=>i.disposition==="add"||i.disposition==="remove").length} 项 · 保持 {preview.items.filter(i=>i.disposition==="unchanged"||i.disposition==="not_applicable").length} 项</p><ul className="max-h-96 overflow-y-auto divide-y divide-border">{preview.items.map(i=><li key={i.target.key} className="py-3 space-y-2"><Identity target={i.target}/><p className="font-medium text-sm">{actions[i.disposition]}</p><Sources target={i.target}/>{i.target.dynamic_sources.length>0&&!enable&&<p className="text-xs text-muted-foreground">移除后仍保留动态目标</p>}</li>)}</ul></>}
  {frozen&&<p role="status" className="text-sm">结果未核实，只能重试同一冻结请求。</p>}<Status error={error} loading={busy}/>
  <div className="flex flex-wrap justify-end gap-2">{receipt?<Button onClick={done}>完成</Button>:<><Button variant="outline" disabled={busy||!!frozen} onClick={cancel}>取消</Button>{preview?<Button disabled={busy} onClick={()=>void send()}>{busy&&frozen?"正在确认…":frozen?"重试同一确认":"确认变更"}</Button>:<Button disabled={busy||!change} onClick={()=>void load()}>重新预览</Button>}</>}</div></div>
 </dialog>;
}
export function ManualRecovery({done}:{done:()=>void}){const [recover,setRecover]=useState(hasFrozenManual);return recover?<ManualTargetDialog cancel={()=>setRecover(false)} done={()=>{setRecover(false);done();}}/>:null;}
function TargetHistory({targetKey}:{targetKey:string}){const [open,setOpen]=useState(false);return <details onToggle={e=>setOpen(e.currentTarget.open)}><summary className="cursor-pointer text-sm">变更记录</summary>{open&&<History targetKey={targetKey}/>}</details>;}
function History({targetKey}:{targetKey:string}){const data=useLoad<{at:string;source:string;artist_id?:number;active:boolean}[]>("/collection-targets/"+targetKey+"/history");return <><Status error={data.error} loading={!data.data}/>{data.data?.length?<ul className="text-xs space-y-1">{data.data.map((v,i)=><li key={i}>{new Date(v.at).toLocaleString()} · {v.active?"加入":"解除"} · {v.source==="manual"?"手动": "艺术家 #"+v.artist_id}</li>)}</ul>:data.data&&<p className="text-xs text-muted-foreground">暂无变更记录</p>}</>;}
export function useTargetControl(targetKey:string,revision:number,onChange?:()=>void) {
 const result=useLoad<Target>("/collection-targets/"+targetKey+"?revision="+revision);
 const [change,setChange]=useState<ManualChange>();
 const t=result.data;
 const action=t&&<Button type="button" disabled={hasFrozenScope()||hasFrozenManual()} onClick={()=>setChange({keys:[t.key],enable:!t.manual})}>{t.manual?"移除手动来源":t.kind==="g"?"加入任意完整版本愿望":"加入指定版愿望"}</Button>;
 const content=<><Status error={result.error} loading={!t&&!result.error}/>{t&&<><p className="text-sm">{collectionStates[t.collection_state]}{t.review_evidence>0?" · "+t.review_evidence+" 项独立待核查证据":""}{t.manual||t.dynamic_sources.length?" · "+states[t.status]:""}</p><Sources target={t}/><TargetHistory targetKey={t.key}/></>}</>;
 const dialog=change&&<ManualTargetDialog change={change} cancel={()=>setChange(undefined)} done={()=>{setChange(undefined);result.reload();onChange?.();}}/>;
 return {action,content,dialog};
}
export function TargetControl({targetKey,revision=0,onChange,hideAction=false}:{targetKey:string;revision?:number;onChange?:()=>void;hideAction?:boolean}){
 const {action,content,dialog}=useTargetControl(targetKey,revision,onChange);
 return <section aria-label={targetKey.startsWith("g:")?"专辑收藏意愿":"指定发行版收藏意愿"} className="rounded-lg border border-border bg-card p-4 space-y-2"><div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-semibold">收藏意愿</h3>{!hideAction&&action}</div>{content}{dialog}</section>;
}
export function Wishlist({revision,back,openTarget,artistID}:{revision:number;back:()=>void;openTarget:(t:Target)=>void;artistID?:number}){
 const [status,setStatus]=useState("pending"),[input,setInput]=useState(""),[query,setQuery]=useState(""),[offset,setOffset]=useState(0),[source,setSource]=useState(""),[selected,setSelected]=useState<string[]>([]),[change,setChange]=useState<ManualChange>();
 const result=useLoad<TargetList>("/collection-targets?status="+status+"&q="+encodeURIComponent(query)+"&offset="+offset+"&limit=50&source="+source+(artistID?"&artist_id="+artistID:"")+"&revision="+revision);
 const data=result.data;
 return <section aria-label="愿望清单" className="space-y-4 min-w-0">
  <header className="flex flex-wrap justify-between items-center gap-2"><div><Button variant="outline" onClick={back}>返回音乐收藏</Button><h2 className="mt-3 text-2xl font-semibold">愿望清单</h2>{artistID&&<p className="text-sm text-muted-foreground">当前艺术家身份 #{artistID}</p>}</div></header>
  <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">{["wanted","review","waiting","achieved","cancelled"].map(s=><button type="button" key={s} aria-pressed={status===s} className="rounded-lg border border-border bg-card text-left p-3" onClick={()=>{setStatus(s);setOffset(0);}}><span className="text-sm">{states[s]}</span><strong className="block text-xl tabular-nums">{data?.counts[s]??"—"}</strong></button>)}</div>
  {data&&data.unknown_directories>0&&<p className="rounded border border-border p-3 text-sm">{data.unknown_directories} 位艺术家已配置动态目标，目录未知或尚未获取；未计入具体目标数。</p>}
  <form className="flex flex-wrap items-end gap-2" onSubmit={e=>{e.preventDefault();setQuery(input.trim());setOffset(0);}}><label className="flex-1 min-w-[140px] text-sm"><span className="block mb-1">搜索目标（名称、署名）</span><Input type="search" value={input} onChange={e=>setInput(e.target.value)}/></label><Button type="submit">搜索</Button><label className="text-sm"><span className="block mb-1">状态</span><select aria-label="状态" value={status} onChange={e=>{setStatus(e.target.value);setOffset(0);}}>{Object.entries(states).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label><label className="text-sm"><span className="block mb-1">来源</span><select aria-label="来源" value={source} onChange={e=>{setSource(e.target.value);setOffset(0);}}><option value="">全部来源</option><option value="manual">手动</option><option value="dynamic">艺术家范围</option></select></label></form>
  <div className="flex flex-wrap items-center gap-2"><span className="text-sm">已选 {selected.length} 项</span><Button variant="outline" disabled={!data?.items.some(t=>!selected.includes(t.key))} onClick={()=>setSelected(old=>[...new Set([...old,...(data?.items.map(t=>t.key)??[])])])}>选择本页</Button><Button variant="outline" disabled={!selected.length||hasFrozenManual()||hasFrozenScope()} onClick={()=>setChange({keys:[...selected],enable:false})}>批量移除手动来源</Button><Button variant="outline" disabled={!selected.length} onClick={()=>setSelected([])}>清除选择</Button><span className="text-xs text-muted-foreground">筛选、翻页不改变已选成员</span></div>
  <Status error={result.error} loading={!data&&!result.error}/>
  {data&&<><div className="hidden md:grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] gap-3 bg-muted p-2 text-sm font-medium"><span>目标与要求</span><span>收藏事实</span><span>当前来源</span><span>目标状态</span></div><ul className="divide-y divide-border">{data.items.map(t=><li key={t.key} className="grid gap-2 p-3 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)]"><div className="flex items-start gap-2"><input type="checkbox" aria-label={"选择目标 "+t.title+" "+t.key} checked={selected.includes(t.key)} onChange={e=>setSelected(old=>e.target.checked?[...old,t.key]:old.filter(k=>k!==t.key))}/><button type="button" className="min-w-0 text-left" onClick={()=>openTarget(t)}><Identity target={t}/></button></div><div className="text-sm">{collectionStates[t.collection_state]}{t.review_evidence>0&&<p className="text-xs text-muted-foreground">独立待核查 {t.review_evidence}</p>}</div><Sources target={t}/><div className="space-y-1 text-sm"><p>{states[t.status]}</p><TargetHistory targetKey={t.key}/></div></li>)}</ul>{!data.items.length&&<p role="status" className="text-sm text-muted-foreground py-6 text-center">没有符合条件的目标</p>}<div className="flex flex-wrap gap-2 items-center"><Button variant="outline" disabled={offset===0} onClick={()=>setOffset(o=>Math.max(0,o-50))}>上一页</Button><span className="text-sm">第 {offset/50+1} 页 · 共 {data.total} 项</span><Button variant="outline" disabled={offset+50>=data.total} onClick={()=>setOffset(o=>o+50)}>下一页</Button><Button variant="outline" onClick={result.reload}>刷新</Button></div></>}
  {change&&<ManualTargetDialog change={change} cancel={()=>setChange(undefined)} done={()=>{setChange(undefined);setSelected([]);setOffset(0);result.reload();}}/>}
 </section>;
}
