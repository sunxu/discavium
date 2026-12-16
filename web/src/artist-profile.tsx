import {useEffect,useRef,useState} from "react";
import {api,APIError} from "./api";
import {Status,useLoad} from "./common";
import {Button,Input} from "./ui";
import {reviewStorage} from "./recovery-storage";
import {hasFrozenManual} from "./collection-wishlist";
import {hasFrozenScope} from "./collection-intent-scope";

const labels={name:"名称",sort_name:"排序名称",aliases:"别名",country:"地区",type:"类型",begin:"成立 / 出生日期",end:"解散 / 逝世日期",disambiguation:"辨识说明"};
type Key=keyof typeof labels;
const fields=Object.keys(labels) as Key[];
const origins:Record<string,string>={local:"本地",initial:"首次确认",manual:"手动",musicbrainz:"已采用 MusicBrainz",unknown:"未确认"};
type Field={value:string;origin:string;adopted_at?:string};
type Profile={artist_id:number;revision:number;mbid?:string;fields:Record<Key,Field>;initial_source:Partial<Record<Key,string>>;initial_fetched_at?:string};
type Source={artist_id:number;mbid:string;evidence_key:string;fetched_at:string;cached:boolean;values:Record<Key,string>};
type Change={artist_id:number;manual?:Partial<Record<Key,string>>;adopt?:Key[];source_mbid?:string;source_key?:string};
type Preview={change:Change;before:Profile;after:Record<Key,Field>;source?:Source;evidence_key:string};
type Frozen={preview:Preview;request_key:string};
const storageKey="discavium:artist-profile-edit";
function hasFrozen(){try{return reviewStorage.getItem(storageKey)!==null;}catch{return true;}}
function readFrozen():Frozen|null{const s=reviewStorage.getItem(storageKey);return s?JSON.parse(s):null;}
function value(v:string|undefined){return v?.trim()?v:"—";}
function FieldView({field}:{field:Field}){return <><span className="whitespace-pre-wrap break-words">{value(field.value)}</span><span className="block text-xs text-muted-foreground">{origins[field.origin]||field.origin}{field.adopted_at?" · "+new Date(field.adopted_at).toLocaleString():""}</span></>}

function ProfileDialog({profile,mode,cancel,done}:{profile?:Profile;mode?:"manual"|"source";cancel:()=>void;done:()=>void}){
 const ref=useRef<HTMLDialogElement>(null),heading=useRef<HTMLHeadingElement>(null);
 const [frozen,setFrozen]=useState<Frozen|null>(()=>{try{return readFrozen()}catch{return null}});
 const [preview,setPreview]=useState<Preview|undefined>(frozen?.preview),[receipt,setReceipt]=useState(false);
 const [draft,setDraft]=useState<Partial<Record<Key,string>>>(()=>profile?Object.fromEntries(fields.map(k=>[k,profile.fields[k].value])):{});
 const [source,setSource]=useState<Source>(),[selected,setSelected]=useState<Key[]>([]),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const current=profile??preview?.before;
 useEffect(()=>{const el=ref.current;if(!el)return;const trigger=document.activeElement instanceof HTMLElement?document.activeElement:null;el.showModal();return()=>{if(el.open)el.close();requestAnimationFrame(()=>{if(trigger?.isConnected)trigger.focus({preventScroll:true});});};},[]);
 useEffect(()=>{if(preview)heading.current?.focus()},[preview]);
 async function loadSource(){if(!profile||busy||frozen)return;setBusy(true);setError("");try{const s=await api<Source>("/musicbrainz/artist-profile-source","POST",{artist_id:profile.artist_id});setSource(s);setSelected([])}catch(e){setError(String(e))}finally{setBusy(false)}}
 useEffect(()=>{if(mode==="source"&&!frozen)void loadSource()},[]);
 const manual:Partial<Record<Key,string>>=Object.fromEntries(fields.filter(k=>profile&&draft[k]!==profile.fields[k].value).map(k=>[k,draft[k]??""]));
 async function review(){if(!profile||busy||hasFrozen()||hasFrozenManual()||hasFrozenScope())return;setBusy(true);setError("");try{const change:Change=mode==="manual"?{artist_id:profile.artist_id,manual}:{artist_id:profile.artist_id,adopt:selected,source_mbid:source?.mbid,source_key:source?.evidence_key};setPreview(await api<Preview>("/artist-management/profile-preview","POST",change))}catch(e){setError(String(e))}finally{setBusy(false)}}
 async function send(){if(!preview||busy||receipt)return;const request=frozen??{preview,request_key:crypto.randomUUID()},serialized=JSON.stringify(request);let sent=false,received=false;setBusy(true);setError("");
  try{if(!frozen&&(hasFrozen()||hasFrozenManual()||hasFrozenScope()))throw Error("存在未核实的冻结请求，不能覆盖。");if(frozen&&reviewStorage.getItem(storageKey)!==serialized)throw Error("冻结请求已变化，不能覆盖。");if(!frozen)reviewStorage.setItem(storageKey,serialized);setFrozen(request);sent=true;
   const result=await api<Preview>("/artist-management/profile-confirm","POST",{change:request.preview.change,evidence_key:request.preview.evidence_key,request_key:request.request_key});received=true;
   if(result.evidence_key!==request.preview.evidence_key||result.before.artist_id!==request.preview.before.artist_id||reviewStorage.getItem(storageKey)!==serialized)throw Error("回执与固定请求不一致");
   reviewStorage.removeItem(storageKey);setFrozen(null);setPreview(result);setReceipt(true);
  }catch(e){if(sent&&!frozen&&!received&&e instanceof APIError&&[400,404,409,413,422].includes(e.status)&&reviewStorage.getItem(storageKey)===serialized){reviewStorage.removeItem(storageKey);setFrozen(null);setPreview(undefined);setError("请求未提交，请重新审核："+e.message)}else setError(String(e))}finally{setBusy(false)}
 }
 const changed=preview?fields.filter(k=>k in (preview.change.manual??{})||preview.change.adopt?.includes(k)):[];
 return <dialog className="rd-edit-dialog" ref={ref} aria-labelledby="artist-profile-heading" onCancel={e=>{e.preventDefault();if(!busy&&!frozen)(receipt?done:cancel)()}}>
 <div className="space-y-4 min-w-0">
 <h2 id="artist-profile-heading" ref={heading} tabIndex={-1} className="text-xl font-semibold">{receipt?"艺术家资料变更完成":preview?"确认艺术家资料变更":mode==="source"?"核对 MusicBrainz 资料":"编辑艺术家资料"}</h2>
 {current&&<p className="break-words font-medium">{current.fields.name.value} · 艺术家 #{current.artist_id}{current.mbid&&<span className="block font-normal text-xs text-muted-foreground break-all">MusicBrainz：{current.mbid}</span>}</p>}
 <p className="text-sm text-muted-foreground">仅变更明确选择的艺术家资料。不修改发行署名、收藏证据、目标或原件。</p>
 {preview?<ul className="divide-y divide-border">{changed.map(k=><li key={k} className="grid gap-2 py-3 sm:grid-cols-2"><div><p className="font-medium">{labels[k]} · 当前</p><FieldView field={preview.before.fields[k]}/></div><div><p className="font-medium">{receipt?"已确认":"拟采用"}</p><FieldView field={preview.after[k]}/></div></li>)}</ul>:mode==="manual"?<div className="grid gap-3 sm:grid-cols-2">{fields.map(k=><label key={k} className="min-w-0 text-sm"><span className="mb-1 block">{labels[k]}</span>{k==="aliases"?<textarea className="w-full rounded-md border border-input bg-background p-2" rows={3} value={draft[k]??""} onChange={e=>setDraft(v=>({...v,[k]:e.target.value}))}/>:<Input value={draft[k]??""} onChange={e=>setDraft(v=>({...v,[k]:e.target.value}))} placeholder={k==="begin"||k==="end"?"YYYY / YYYY-MM / YYYY-MM-DD":""}/>}</label>)}</div>:source&&profile?<><p className="text-xs text-muted-foreground">资料时间：{new Date(source.fetched_at).toLocaleString()}{source.cached?"（缓存）":""}。勾选要采用的字段。</p><ul className="space-y-2">{fields.map(k=><li key={k} className="rounded-md border p-3"><label className="flex items-start gap-2"><input type="checkbox" checked={selected.includes(k)} disabled={!source.values[k]?.trim()} onChange={e=>setSelected(v=>e.target.checked?[...v,k]:v.filter(x=>x!==k))}/><span className="font-medium">{labels[k]}</span></label><div className="grid gap-2 pt-2 sm:grid-cols-2 text-sm"><div><p className="text-xs text-muted-foreground">当前确认</p><FieldView field={profile.fields[k]}/></div><div><p className="text-xs text-muted-foreground">MusicBrainz 来源</p><p className="break-words whitespace-pre-wrap">{value(source.values[k])}</p></div></div></li>)}</ul></>:null}
 {frozen&&<p role="status" className="text-sm">结果未核实，只能重试同一冻结请求。</p>}
 <Status error={error} loading={busy}/>
 <div className="flex flex-wrap justify-end gap-2">{receipt?<Button onClick={done}>完成</Button>:<><Button variant="outline" onClick={cancel} disabled={busy||!!frozen}>取消</Button>{preview?<>{!frozen&&<Button variant="outline" onClick={()=>setPreview(undefined)}>返回编辑</Button>}<Button disabled={busy} onClick={()=>void send()}>{busy&&frozen?"正在确认…":frozen?"重试同一确认":"确认变更"}</Button></>:mode==="source"&&!source?<Button disabled={busy} onClick={()=>void loadSource()}>重新读取来源</Button>:<Button disabled={busy||(mode==="manual"?Object.keys(manual).length===0:selected.length===0)||hasFrozenManual()||hasFrozenScope()} onClick={()=>void review()}>预览变更</Button>}</>}</div>
 </div></dialog>
}
export function ArtistProfileEditor({id,revision,onChange}:{id:number;revision:number;onChange:()=>void}){
 const state=useLoad<Profile>("/artist-management/"+id+"/profile?revision="+revision),[mode,setMode]=useState<"manual"|"source"|null>(null);
 const p=state.data?.artist_id===id?state.data:undefined;
 return <section aria-label="艺术家资料" className="rounded-lg border border-border bg-card p-4 space-y-3"><div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-semibold">艺术家资料</h3>{p&&<div className="flex flex-wrap gap-2"><Button variant="outline" disabled={hasFrozen()||hasFrozenManual()||hasFrozenScope()} onClick={()=>setMode("manual")}>编辑资料</Button>{p.mbid&&<Button variant="outline" disabled={hasFrozen()||hasFrozenManual()||hasFrozenScope()} onClick={()=>setMode("source")}>核对 MusicBrainz 资料</Button>}</div>}</div><Status error={state.error} loading={!p}/>{p&&<details><summary className="cursor-pointer text-sm">查看当前资料及来源</summary><dl className="grid gap-3 pt-3 sm:grid-cols-2">{fields.map(k=><div key={k} className="min-w-0"><dt className="text-xs text-muted-foreground">{labels[k]}</dt><dd className="text-sm"><FieldView field={p.fields[k]}/>{p.initial_source[k]&&<span className="block text-xs text-muted-foreground break-words">初始来源资料：{p.initial_source[k]}</span>}</dd></div>)}</dl></details>}{mode&&p&&<ProfileDialog profile={p} mode={mode} cancel={()=>setMode(null)} done={()=>{setMode(null);state.reload();onChange()}}/>}</section>;
}
export function ArtistProfileRecovery({done}:{done:()=>void}){const [recover,setRecover]=useState(hasFrozen);return recover?<ProfileDialog cancel={()=>setRecover(false)} done={()=>{setRecover(false);done()}}/>:null}
