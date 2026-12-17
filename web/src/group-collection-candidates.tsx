import {useEffect,useRef,useState} from "react";
import {api,APIError,type Archive} from "./api";
import {Paged,Status,useLoad} from "./common";
import {Button} from "./ui";
import {reviewStorage} from "./recovery-storage";
import {hasFrozenScope} from "./collection-intent-scope";
import {hasFrozenManual} from "./collection-wishlist";
import {hasFrozenDirectory} from "./artist-directory-refresh";

type Link={id:number;release_id:number;title:string};
type Candidate={id:number;group_id:number;archive_id:number;archive_name:string;state:string;action:string;event_id:number;link_id:number;at:string;links:Link[]};
type Change={group_id:number;archive_id:number;candidate_id?:number;action:"register"|"resolve"|"exclude"|"reopen";link_id?:number};
type Member={member_id:number;original_id:number;version_id:number;binding_id:number;observation_state:string};
type Preview={change:Change;group_title:string;before:Candidate;members:Member[];after:string;evidence_key:string};
type Frozen={preview:Preview;request_key:string};
const actions={register:"登记未归版候选",resolve:"确认候选已归版",exclude:"排除此候选",reopen:"重新核查此候选"};
const labels:Record<string,string>={pending:"待核查",resolved:"已归版",rejected:"已排除"};
const key="discavium:collection-group-candidate";
function hasFrozen(){try{return reviewStorage.getItem(key)!==null}catch{return true}}
function readFrozen():Frozen|null{const raw=reviewStorage.getItem(key);return raw?JSON.parse(raw):null}
function CandidateDialog({group,change,cancel,done}:{group?:number;change?:Change;cancel:()=>void;done:()=>void}){
 const ref=useRef<HTMLDialogElement>(null);
 const [draft,setDraft]=useState(change),[frozen,setFrozen]=useState<Frozen|null>(()=>{try{return readFrozen()}catch{return null}});
 const [preview,setPreview]=useState<Preview|undefined>(frozen?.preview),[busy,setBusy]=useState(false),[error,setError]=useState(""),[receipt,setReceipt]=useState(false);
 useEffect(()=>{const el=ref.current;if(!el)return;const target=document.activeElement instanceof HTMLElement?document.activeElement:null;el.showModal();return()=>{if(el.open)el.close();requestAnimationFrame(()=>{if(target?.isConnected)target.focus({preventScroll:true})})}},[]);
 async function load(input:Change){if(busy||hasFrozen()||hasFrozenManual()||hasFrozenScope()||hasFrozenDirectory())return;setDraft(input);setBusy(true);setError("");try{setPreview(await api<Preview>("/collection-group-candidates/preview","POST",input))}catch(e){setError(String(e))}finally{setBusy(false)}}
 useEffect(()=>{if(change&&!frozen)void load(change)},[]);
 async function send(){if(!preview||busy||receipt)return;const request=frozen??{preview,request_key:crypto.randomUUID()},raw=JSON.stringify(request);let sent=false,received=false;setBusy(true);setError("");try{
  if(!frozen&&(hasFrozen()||hasFrozenManual()||hasFrozenScope()||hasFrozenDirectory()))throw Error("存在未核实的冻结请求，不能覆盖");
  if(frozen&&reviewStorage.getItem(key)!==raw)throw Error("冻结请求已变化，不能覆盖");
  if(!frozen)reviewStorage.setItem(key,raw);setFrozen(request);sent=true;
  const result=await api<Preview>("/collection-group-candidates/confirm","POST",{change:request.preview.change,evidence_key:request.preview.evidence_key,request_key:request.request_key});received=true;
  if(result.evidence_key!==request.preview.evidence_key||reviewStorage.getItem(key)!==raw)throw Error("回执不一致");
  reviewStorage.removeItem(key);setFrozen(null);setPreview(result);setReceipt(true);
 }catch(e){if(sent&&!frozen&&!received&&e instanceof APIError&&[400,404,409,413,422].includes(e.status)&&reviewStorage.getItem(key)===raw){reviewStorage.removeItem(key);setFrozen(null);setPreview(undefined);setError("当前证据已变化，必须重新预览："+String(e))}else setError(String(e))}finally{setBusy(false)}}
 return <dialog className="rd-edit-dialog" ref={ref} aria-labelledby="candidate-heading" onCancel={e=>{e.preventDefault();if(!busy&&!frozen)(receipt?done:cancel)()}}><div className="space-y-4 min-w-0">
 <h2 id="candidate-heading" className="text-xl font-semibold">{receipt?"候选证据变更完成":preview?actions[preview.change.action]:draft?actions[draft.action]:"选择原始档案"}</h2>
 <p className="text-sm text-muted-foreground">只变更所选档案与专辑之间的待核查依据。不会创建具体发行版归属、确认持有、修改音轨或原件，也不会清除其他候选。</p>
 {!draft&&!preview&&group&&<Paged<Archive> path="/archives" id={v=>v.id} emptyMessage="没有已登记的原始档案。" objectRow={a=><div className="flex flex-wrap justify-between items-center gap-2"><p className="break-words">{a.name} · 档案 #{a.id}</p><Button disabled={busy} variant="outline" onClick={()=>void load({group_id:group,archive_id:a.id,action:"register"})}>选择此档案</Button></div>}/>}
 {preview&&<><p className="font-medium break-words">{preview.group_title} · 专辑 #{preview.change.group_id}</p><p className="break-words">{preview.before.archive_name} · 档案 #{preview.before.archive_id}{preview.before.id>0?" · 证据 #"+preview.before.id:""}</p><p>{labels[preview.before.state]||"尚无独立候选"} → {labels[preview.after]}</p>{preview.change.action==="register"&&preview.before.links.length>0&&<p className="text-sm">已有本专辑归属 {preview.before.links.length} 项；本次只登记独立待核查候选，不修改已有归属。</p>}{preview.change.link_id&&<p>明确归属：{preview.before.links.find(l=>l.id===preview.change.link_id)?.title} · 发行版 #{preview.before.links.find(l=>l.id===preview.change.link_id)?.release_id} · 归属 #{preview.change.link_id}</p>}<details><summary className="cursor-pointer text-sm">固定档案成员及内容观察（{preview.members.length} 项）</summary><ul className="max-h-72 overflow-y-auto text-xs">{preview.members.map(m=><li key={m.member_id+":"+m.binding_id}>成员 #{m.member_id} · 原件 #{m.original_id} · {m.version_id?"版本 #"+m.version_id:"无当前观察版本"}</li>)}</ul></details></>}
 {frozen&&<p role="status" className="text-sm">确认结果未核实，只能重试同一冻结请求。</p>}<Status error={error} loading={busy}/>
 <div className="flex flex-wrap justify-end gap-2">{receipt?<Button onClick={done}>完成</Button>:<><Button disabled={busy||!!frozen} variant="outline" onClick={cancel}>取消</Button>{preview?<Button disabled={busy} onClick={()=>void send()}>{busy?"正在确认…":frozen?"重试同一确认":"确认变更"}</Button>:draft&&<Button disabled={busy} onClick={()=>void load(draft)}>重新预览</Button>}</>}</div>
 </div></dialog>
}
function History({id}:{id:number}){const data=useLoad<{id:number;at:string;preview:Preview}[]>("/collection-group-candidates/"+id+"/history");return <><Status error={data.error} loading={!data.data}/><ul className="text-xs space-y-1">{data.data?.map(v=><li key={v.id}>{new Date(v.at).toLocaleString()} · {actions[v.preview.change.action]} · {labels[v.preview.before.state]||"未登记"} → {labels[v.preview.after]}</li>)}</ul></>}
function CandidateRow({row,change,openArchive}:{row:Candidate;change:(c:Change)=>void;openArchive?:(id:number)=>void}){
 const [history,setHistory]=useState(false),base={group_id:row.group_id,archive_id:row.archive_id,candidate_id:row.id};
 return <div className="space-y-2"><div className="flex flex-wrap justify-between gap-2"><p className="font-medium break-words">{row.archive_name} · 档案 #{row.archive_id}</p><p className="text-sm">{labels[row.state]}</p></div><p className="text-xs text-muted-foreground">独立未归版依据 #{row.id}{row.state==="pending"&&row.action==="resolve"?" · 既有归属已失效，需重新核查":""}</p><div className="flex flex-wrap gap-2">{openArchive&&<Button variant="outline" onClick={()=>openArchive(row.archive_id)}>查看原始档案并审核归属</Button>}{row.state==="pending"?<><Button variant="outline" disabled={hasFrozen()} onClick={()=>change({...base,action:"exclude"})}>排除此候选</Button>{row.links.map(l=><Button key={l.id} variant="outline" disabled={hasFrozen()} onClick={()=>change({...base,action:"resolve",link_id:l.id})}>核实已归属 {l.title} · 发行版 #{l.release_id}</Button>)}</>:<Button variant="outline" disabled={hasFrozen()} onClick={()=>change({...base,action:"reopen"})}>重新核查此候选</Button>}</div><details onToggle={e=>setHistory(e.currentTarget.open)}><summary className="cursor-pointer text-sm">变更记录</summary>{history&&<History id={row.id}/>}</details></div>;
}
export function GroupCollectionCandidates({groupID,revision,onChange,openArchive}:{groupID:number;revision:number;onChange?:()=>void;openArchive?:(id:number)=>void}){
 const [edit,setEdit]=useState<Change|"register">(),[refresh,setRefresh]=useState(0);
 return <section aria-label="未归版证据" className="rounded-lg border border-border bg-card p-4 space-y-3"><div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-semibold">未归版证据</h3><Button variant="outline" disabled={hasFrozen()||hasFrozenScope()||hasFrozenManual()||hasFrozenDirectory()} onClick={()=>setEdit("register")}>登记未归版候选</Button></div><p className="text-xs text-muted-foreground">独立档案候选。具体版确认不会自动清除这些待核查依据。</p><Paged<Candidate> compactPagination path={"/release-groups/"+groupID+"/collection-candidates"} id={v=>v.id} refreshKey={revision+refresh} emptyMessage="本专辑没有独立未归版候选。" objectRow={row=><CandidateRow row={row} change={setEdit} openArchive={openArchive}/>}/>{edit&&<CandidateDialog group={groupID} change={edit==="register"?undefined:edit} cancel={()=>setEdit(undefined)} done={()=>{setEdit(undefined);setRefresh(r=>r+1);onChange?.()}}/>}</section>;
}
export function GroupCandidateRecovery({done}:{done:()=>void}){const [open,setOpen]=useState(hasFrozen);return open?<CandidateDialog cancel={()=>setOpen(false)} done={()=>{setOpen(false);done()}}/>:null}
