import {useEffect,useRef,useState} from "react";
import {api,APIError} from "./api";
import {Status} from "./common";
import {Button} from "./ui";
import {recordDirectoryAttempt} from "./artist-directory-attempt";
import {reviewStorage} from "./recovery-storage";
import {hasFrozenScope} from "./collection-intent-scope";
import {hasFrozenManual} from "./collection-wishlist";

type Identity={id:number;name:string;musicbrainz_id?:string;paused:boolean};
type Change={mbid:string;group_id?:number;current_title?:string;source_title?:string;state:"new"|"known"|"keep_local_title"|"suspected_missing"};
type Review={token:string;preview:{artist_id:number;artist_mbid:string;fetched_at:string;known_count:number;changes:Change[];evidence_key:string}};
type Row={id:number;identity?:Identity;review?:Review;state:"waiting"|"fetching"|"ready"|"failed"|"not_applicable"|"confirmed";error?:string;attemptedAt?:string};
type Frozen={rows:Row[];pending:number};
const key="discavium:artist-directory-refresh";
const labels={waiting:"待获取",fetching:"正在获取",ready:"待确认",failed:"获取或确认失败",not_applicable:"不适用",confirmed:"已确认"};
const changes={new:"新增资料",known:"已有资料",keep_local_title:"标题变化，保留当前标题",suspected_missing:"疑似消失，保留原记录"};
export function hasFrozenDirectory(){try{return reviewStorage.getItem(key)!==null}catch{return true}}
function readFrozen():Frozen|null{const raw=reviewStorage.getItem(key);return raw?JSON.parse(raw):null}

export function DirectoryRefreshDialog({ids,cancel,done,inspect}:{ids?:number[];cancel:()=>void;done:()=>void;inspect?:(id:number)=>void}){
 const ref=useRef<HTMLDialogElement>(null),controller=useRef<AbortController|undefined>(undefined);
 const [frozen,setFrozen]=useState<Frozen|null>(()=>{try{return readFrozen()}catch{return null}});
 const [rows,setRows]=useState<Row[]>(()=>frozen?.rows??Array.from(new Set(ids??[])).map(id=>({id,state:"waiting"})));
 const [busy,setBusy]=useState(false),[error,setError]=useState(""),[receipt,setReceipt]=useState(false);
 useEffect(()=>{const el=ref.current;if(!el)return;const trigger=document.activeElement instanceof HTMLElement?document.activeElement:null;el.showModal();return()=>{controller.current?.abort();if(el.open)el.close();requestAnimationFrame(()=>{if(trigger?.isConnected)trigger.focus({preventScroll:true})})}},[]);
 function replace(list:Row[],id:number,row:Partial<Row>){return list.map(v=>v.id===id?{...v,...row}:v)}
 async function fetchRows(){if(busy||frozen||hasFrozenDirectory()||hasFrozenScope()||hasFrozenManual())return;const current=new AbortController();controller.current=current;setBusy(true);setError("");let next=rows;
  try{for(const row of rows.filter(r=>r.state==="waiting"||r.state==="failed")){if(current.signal.aborted)break;next=replace(next,row.id,{state:"fetching",review:undefined,error:undefined});setRows(next);
   let identity:Identity|undefined;let attemptedAt:string|undefined;
   try{identity=await api<Identity>("/artist-management/"+row.id,"GET",undefined,current.signal);
    if(identity.id!==row.id)throw Error("服务返回了不同内部身份");
    if(row.identity&&identity.musicbrainz_id!==row.identity.musicbrainz_id)throw Error("当前 MusicBrainz 身份已变化，必须单独核查");
    if(!identity.musicbrainz_id||identity.paused){next=replace(next,row.id,{identity,state:"not_applicable",error:identity.paused?"目录管理已暂停":"未关联明确 MusicBrainz 身份"})}
    else{attemptedAt=new Date().toISOString();const review=await api<Review>("/musicbrainz/artist-directory-preview","POST",{artist_id:row.id},current.signal);
     if(review.preview.artist_id!==row.id||review.preview.artist_mbid!==identity.musicbrainz_id)throw Error("目录来源身份与所选对象不同");
     recordDirectoryAttempt(row.id,identity.musicbrainz_id,"ready",attemptedAt);next=replace(next,row.id,{identity,review,state:"ready",attemptedAt})}
   }catch(e){if(attemptedAt)recordDirectoryAttempt(row.id,identity?.musicbrainz_id,current.signal.aborted?"cancelled":"failed",attemptedAt);next=replace(next,row.id,{identity:row.identity??identity,state:current.signal.aborted?"waiting":"failed",attemptedAt,error:current.signal.aborted?"已取消，原数据不变":String(e)})}
   setRows(next);
  }}finally{controller.current=undefined;setBusy(false)}
 }
 useEffect(()=>{if(!frozen&&ids?.length)void fetchRows()},[]);
 async function confirmRows(){if(busy||receipt)return;setBusy(true);setError("");let next=frozen?.rows??rows;let current=frozen;let recovered=false;
  try{for(const row of next.filter(r=>r.state==="ready"&&(!current||r.id===current.pending))){if(!row.review)throw Error("缺少冻结目录预览");const retry=!!current;
   if(!retry&&(hasFrozenDirectory()||hasFrozenScope()||hasFrozenManual()))throw Error("存在未核实的冻结请求，不能覆盖。");
   const request:Frozen={rows:next,pending:row.id},raw=JSON.stringify(request);
   if(retry&&reviewStorage.getItem(key)!==raw)throw Error("冻结请求已变化，不能覆盖");
   if(!retry)reviewStorage.setItem(key,raw);current=request;setFrozen(request);
   let response=false;
   try{const out=await api<{confirmed:boolean}>("/musicbrainz/artist-directory-confirm","POST",{artist_id:row.id,token:row.review.token,evidence_key:row.review.preview.evidence_key});response=true;
    if(!out.confirmed||reviewStorage.getItem(key)!==raw)throw Error("确认回执与固定请求不一致");
    reviewStorage.removeItem(key);current=null;setFrozen(null);recordDirectoryAttempt(row.id,row.identity?.musicbrainz_id,"confirmed",row.attemptedAt??new Date().toISOString());next=replace(next,row.id,{state:"confirmed",error:undefined});setRows(next);
    if(retry){recovered=true;break}
   }catch(e){if(!retry&&!response&&e instanceof APIError&&[400,404,409,413,422].includes(e.status)&&reviewStorage.getItem(key)===raw){reviewStorage.removeItem(key);current=null;setFrozen(null);recordDirectoryAttempt(row.id,row.identity?.musicbrainz_id,"failed",row.attemptedAt??new Date().toISOString());next=replace(next,row.id,{state:"failed",review:undefined,error:String(e)});setRows(next)}
    else{recordDirectoryAttempt(row.id,row.identity?.musicbrainz_id,"unresolved",row.attemptedAt??new Date().toISOString());setError("结果未核实，必须重试同一固定请求："+String(e));return}
   }
  }
  if(!next.some(r=>["ready","failed","waiting"].includes(r.state)))setReceipt(true);
  else if(recovered)setError("已核实原请求。其余固定对象未自动提交，请继续确认或重新获取失败项。");
  }catch(e){setError(String(e))}finally{setBusy(false)}
 }
 function close(){for(const row of rows)if(row.state==="ready"&&row.attemptedAt)recordDirectoryAttempt(row.id,row.identity?.musicbrainz_id,"cancelled",row.attemptedAt);(rows.some(r=>r.state==="confirmed")?done:cancel)()}
 const unresolved=!!frozen,ready=rows.filter(r=>r.state==="ready").length,failed=rows.filter(r=>r.state==="failed"||r.state==="waiting").length;
 return <dialog ref={ref} className="rd-edit-dialog" aria-labelledby="directory-refresh-heading" onCancel={e=>{e.preventDefault();if(!busy&&!unresolved)close()}}>
 <div className="space-y-4 min-w-0">
 <h2 id="directory-refresh-heading" className="text-xl font-semibold">{receipt?"目录更新完成":rows.length===1?"确认目录更新":"更新选中艺术家目录"}</h2>
 <p className="text-sm">固定 {rows.length} 位艺术家 · 待确认 {ready} · 已确认 {rows.filter(r=>r.state==="confirmed").length} · 未完成 {failed}。每位艺术家的完整目录独立确认；失败与疑似消失保留此前成功资料。</p>
 <ul className="divide-y divide-border">{rows.map(r=><li key={r.id} className="py-3 space-y-2"><div className="flex flex-wrap justify-between gap-2"><div className="min-w-0"><p className="font-medium break-words">{r.identity?.name??"艺术家"} #{r.id}</p>{r.identity?.musicbrainz_id&&<p className="text-xs break-all text-muted-foreground">MusicBrainz · {r.identity.musicbrainz_id}</p>}</div><span className="text-sm">{labels[r.state]}</span></div>{r.attemptedAt&&<p className="text-xs text-muted-foreground">本次尝试：<time dateTime={r.attemptedAt}>{new Date(r.attemptedAt).toLocaleString()}</time></p>}{r.error&&<p className="text-sm text-muted-foreground break-words">{r.error}</p>}{r.review&&<details open={rows.length===1&&r.state==="ready"}><summary className="cursor-pointer text-sm">完整返回 {r.review.preview.known_count} 项 · 新增 {r.review.preview.changes.filter(c=>c.state==="new").length} · 需保留差异 {r.review.preview.changes.filter(c=>c.state==="keep_local_title"||c.state==="suspected_missing").length}</summary><p className="text-xs text-muted-foreground">{new Date(r.review.preview.fetched_at).toLocaleString()}</p><ul className="max-h-72 overflow-y-auto divide-y">{r.review.preview.changes.map(c=><li key={c.mbid} className="py-2 text-sm break-words"><p>{c.current_title||c.source_title} · {changes[c.state]}</p>{c.state==="keep_local_title"&&<p>来源候选：{c.source_title}</p>}<p className="text-xs text-muted-foreground break-all">{c.group_id?"发行组 #"+c.group_id+" · ":""}{c.mbid}</p></li>)}</ul></details>}{inspect&&r.state==="failed"&&!busy&&!frozen&&<Button variant="outline" onClick={()=>inspect(r.id)}>核查此艺术家</Button>}</li>)}</ul>
 {unresolved&&<p role="status" className="text-sm">艺术家 #{frozen.pending} 的结果未核实，仅允许重试该请求。</p>}
 <Status error={error} loading={busy}/>
 <div className="flex flex-wrap justify-end gap-2">{busy&&controller.current&&<Button variant="outline" onClick={()=>controller.current?.abort()}>取消获取</Button>}{!unresolved&&<Button variant="outline" disabled={busy} onClick={close}>{receipt?"完成":"关闭"}</Button>}{!unresolved&&failed>0&&<Button variant="outline" disabled={busy} onClick={()=>void fetchRows()}>重试未完成获取</Button>}{!receipt&&(ready>0||unresolved)&&<Button disabled={busy} onClick={()=>void confirmRows()}>{busy?"正在确认…":unresolved?"重试同一确认":"确认保留并采用新增资料"}</Button>}</div>
 </div></dialog>
}
export function DirectoryRefreshRecovery({done}:{done:()=>void}){const [open,setOpen]=useState(hasFrozenDirectory);return open?<DirectoryRefreshDialog cancel={()=>setOpen(false)} done={()=>{setOpen(false);done()}}/>:null}
