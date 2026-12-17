import {useEffect,useRef,useState} from "react";
import {api,APIError} from "./api";
import {reviewStorage} from "./recovery-storage";
import {Button} from "./ui";
import {Status} from "./common";

export type Evidence = {
 evidence_id:number;release_id:number;track_id:number;archive_id:number;archive_name:string;track_title:string;
 archive_release_link_id:number;cue_confirmation_id:number|null;cue_track_number:number|null;
 collection_state:string;state:string;physical_links:number;active_links:number;covered_links:number;can_reopen:boolean;review_revision:number;current_anchor_id:number;can_undo_recheck:boolean;can_undo_confirmation:boolean;
};
export function recheckReceiptMatches(expected:Evidence|undefined,result:Evidence|undefined,newAnchor:number|undefined){
 return expected?!!result&&result.evidence_id===expected.evidence_id&&result.release_id===expected.release_id&&result.archive_id===expected.archive_id&&result.track_id===expected.track_id&&result.state==="confirmed"&&result.current_anchor_id===newAnchor&&result.review_revision>expected.review_revision:!result;
}
export type EvidenceAction="exclude"|"reopen"|"undo-recheck"|"undo-confirmation";
type Action=EvidenceAction;
type Frozen={evidence:Evidence;request_key:string;action?:Action};
const storageKey="discavium:independent-evidence-exclusion";
function read():Frozen|null {const raw=reviewStorage.getItem(storageKey);return raw?JSON.parse(raw):null}
export function hasFrozenEvidence(){try{return reviewStorage.getItem(storageKey)!==null}catch{return true}}
export function EvidenceReview({evidence,action="exclude",done,cancel}:{evidence?:Evidence;action?:Action;done:()=>void;cancel:()=>void}) {
 const ref=useRef<HTMLDialogElement>(null);
 const [frozen,setFrozen]=useState<Frozen|null>(()=>{try{return read()}catch{return null}});
 const [initialAction]=useState<Action>(()=>{try{return read()?.action??action}catch{return action}});
 const [initialEvidence]=useState<Evidence|undefined>(()=>frozen?.evidence??evidence);
 const [error,setError]=useState(""),[busy,setBusy]=useState(false),[complete,setComplete]=useState(false);
 const current=frozen?.evidence??initialEvidence, currentAction=frozen?.action??initialAction;
 const undo=currentAction==="undo-recheck"||currentAction==="undo-confirmation";
 useEffect(()=>{const el=ref.current;if(!el)return;const trigger=document.activeElement instanceof HTMLElement?document.activeElement:null;el.showModal();return()=>{if(el.open)el.close();requestAnimationFrame(()=>{if(trigger?.isConnected)trigger.focus({preventScroll:true})})}},[]);
 async function confirm(){
  if(!current||busy||complete)return;
  const request=frozen??{evidence:current,request_key:crypto.randomUUID(),action:currentAction},raw=JSON.stringify(request);
  const retrying=!!frozen;let sent=false,received=false;
  setBusy(true);setError("");
  try {
   if(retrying&&reviewStorage.getItem(storageKey)!==raw)throw Error("冻结请求已变化，不能覆盖");
   if(!retrying){if(hasFrozenEvidence())throw Error("存在未核实请求");reviewStorage.setItem(storageKey,raw)}
   setFrozen(request);sent=true;
   const result=await api<Evidence>("/releases/"+request.evidence.release_id+"/collection-evidence/"+currentAction,"POST",{evidence:request.evidence,request_key:request.request_key});
   received=true;
   if(result.evidence_id!==request.evidence.evidence_id||result.release_id!==request.evidence.release_id||result.review_revision<=request.evidence.review_revision||result.state!==(currentAction==="exclude"?"ended":"needs_review")||reviewStorage.getItem(storageKey)!==raw)throw Error("回执与冻结证据不一致");
   reviewStorage.removeItem(storageKey);setFrozen(null);setComplete(true);
  }catch(e){
   if(sent&&!retrying&&!received&&e instanceof APIError&&[400,404,409,413,422].includes(e.status)&&reviewStorage.getItem(storageKey)===raw){reviewStorage.removeItem(storageKey);setFrozen(null);setError("证据已变化或无法确认，请关闭并重新核查。"+String(e))}
   else setError(String(e));
  }finally{setBusy(false)}
 }
 return <dialog className="rd-edit-dialog" ref={ref} aria-labelledby="evidence-exclusion-heading" onCancel={e=>{e.preventDefault();if(!busy&&!frozen)(complete?done:cancel)()}}>
  <div className="space-y-4 min-w-0">
   <h2 id="evidence-exclusion-heading" className="text-xl font-semibold">{complete?(currentAction==="exclude"?"证据已排除":undo?(currentAction==="undo-recheck"?"已撤销本次重新确认":"已撤销本项确认"):"证据已重新待核查"):(currentAction==="exclude"?"排除此待核查归属":undo?(currentAction==="undo-recheck"?"撤销此证据的重新确认":"撤销此证据的确认"):"重新核查此证据")}</h2>
   {current&&<><p>{current.track_title||"曲名未知"} · {current.archive_name||"原始档案"}</p><p className="text-sm">发行版 #{current.release_id} · 曲目 #{current.track_id} · 档案 #{current.archive_id} · 证据 #{current.evidence_id}</p><p className="text-sm">{currentAction==="reopen"?(current.active_links>0?"结束本项已失效的固定音频关系，保留待核查证据及历史；下一步可重新选择并审核实际音源。":"仅将此证据重新列为待核查，不恢复已结束的音频关联。"):undo?"结束此项确认的音频关系，恢复此证据的待核查状态。旧音频关系不会恢复。":current.physical_links>1?"将结束该 CUE 逻辑曲目的全部物理关系。":"将结束此项明确归属关系。"}</p></>}
   <p className="text-sm text-muted-foreground">其他证据、收藏事实与原件保持不变。此操作保留历史。</p>
   {frozen&&<p role="status">结果尚未核实，只能重试同一冻结请求。</p>}
   <Status error={error} loading={busy}/>
   <div className="flex flex-wrap justify-end gap-2">{complete?<Button onClick={done}>完成</Button>:<><Button variant="outline" disabled={busy||!!frozen} onClick={cancel}>取消</Button><Button disabled={busy||!current} onClick={()=>void confirm()}>{busy?"正在确认…":frozen?"重试同一确认":currentAction==="exclude"?"确认排除":undo?"确认撤销":"确认重新核查"}</Button></>}</div>
  </div>
 </dialog>
}
export function EvidenceRecovery({done}:{done:()=>void}) {const [open,setOpen]=useState(hasFrozenEvidence);return open?<EvidenceReview cancel={()=>setOpen(false)} done={()=>{setOpen(false);done()}}/>:null}
