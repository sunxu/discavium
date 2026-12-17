import type { Evidence } from "./independent-evidence-review";
import {useEffect,useRef,useState} from "react";
import {api,APIError} from "./api";
import type {ArchiveLink,Release} from "./api";
import {Button} from "./ui";
import {Status,coverageLabel} from "./common";
import {CUEReview,cueStorageKey,receiptMatches,requestEqual,sampleDuration,type Mapping,type Preview,type Reviewed,type Receipt} from "./cue-review";
import {reviewStorage} from "./recovery-storage";
import {assertReplacementClear} from "./fixed-source-pending";

export type FrozenCUE={archiveID:number;payload:Reviewed};
export function pendingDetailCUE(releaseID:number):FrozenCUE[]{
  const out:FrozenCUE[]=[];
  for(const k of reviewStorage.keys()){
    if(!k.startsWith("discavium:cue-confirm:"))continue;
    const raw=reviewStorage.getItem(k);
    if(raw===null)continue;
    const p=JSON.parse(raw) as Reviewed;
    const archiveID=Number(k.slice("discavium:cue-confirm:".length));
    if(!Number.isSafeInteger(archiveID)||archiveID<=0||!p?.preview||p.preview.archive_id!==archiveID)throw Error("未决 CUE 请求无法核实，请先恢复原请求");
    if(p.expected_release_id===releaseID&&p.expected_archive_link_id!==undefined)out.push({archiveID,payload:p});
  }
  return out;
}
export function hasDetailCUERecovery(releaseID:number){
  try{return pendingDetailCUE(releaseID).length>0;}catch{return true;}
}
const sameLink=(a:ArchiveLink|null,b:ArchiveLink|null)=>a===null&&b===null||a!==null&&b!==null&&a.id===b.id&&a.archive_id===b.archive_id&&a.release_id===b.release_id&&a.coverage===b.coverage&&a.ended_at===b.ended_at;
function otherPending(archiveID:number,releaseID:number){
  if(["local-match","tag-confirm"].some(k=>reviewStorage.getItem("discavium:"+k+":"+archiveID)!==null))return true;
  return reviewStorage.keys().filter(k=>k.startsWith("discavium:local-match:")).some(k=>{
    const raw=reviewStorage.getItem(k);
    if(raw===null)return false;
    const value=JSON.parse(raw);
    return value?.release_id===releaseID&&value.expected_archive_link_id!==undefined;
  });
}
function makePayload(releaseID:number,archiveID:number,p:Preview,mappings:Mapping[],coverage:string,link:ArchiveLink|null):Reviewed{
  if(!p.target||p.target.release.id!==releaseID||p.target.disc.release_id!==releaseID||p.target.disc.id!==p.request.target_disc_id||p.request.archive_id!==archiveID||!(/^[0-9a-f]{64}$/.test(p.token)))throw Error("CUE 目标或来源证据不一致");
  if(!["unknown","partial","whole"].includes(coverage)||link&&(link.archive_id!==archiveID||link.release_id!==releaseID||link.ended_at!==null||link.coverage!==coverage))throw Error("归属声明或身份变化");
  if(link&&!mappings.length)throw Error("已有相同归属，本次没有业务变化");
  if(new Set(mappings.map(v=>v.number)).size!==mappings.length||new Set(mappings.map(v=>v.track_id)).size!==mappings.length)throw Error("重复对应");
  for(const m of mappings){
    const target=p.target.tracks.find(v=>v.track.id===m.track_id);
    if(!target||target.track.disc_id!==p.target.disc.id||target.active_links!==0||target.track.number===null||(!m.manual_correspondence&&target.track.number!==m.number)||!p.tracks.some(v=>v.number===m.number&&v.confirmable))throw Error("目标已占用或采样不可确认");
  }
  return {request_key:crypto.randomUUID(),preview:p.request,token:p.token,coverage,mappings:mappings.map(v=>({...v})),expected_release_id:releaseID,expected_archive_link_id:link?.id??0};
}
type Plan={preview:Preview;payload:Reviewed};
export function ReleaseDetailCUEFlow({release,archiveID,link,recheck,recovery,close,back,changed,active=true}:{release:Release;archiveID:number;link:ArchiveLink|null;recheck?:Evidence;recovery?:FrozenCUE;close:()=>void;back?:()=>void;changed:()=>void;active?:boolean}){
  const [plan,setPlan]=useState<Plan>();
  const [pending,setPending]=useState<Reviewed|undefined>(recovery?.payload);
  const [receipt,setReceipt]=useState<Receipt>();
  const [ack,setAck]=useState(false);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const running=useRef(false);
  const controller=useRef<AbortController|null>(null);
  const heading=useRef<HTMLHeadingElement>(null);
  useEffect(()=>()=>controller.current?.abort(),[]);
  useEffect(()=>{if(active)heading.current?.focus();},[active]);
  function focus(){requestAnimationFrame(()=>heading.current?.focus());}
  async function repreview(p:Preview,mappings:Mapping[],coverage:string){
    if(running.current||pending||receipt)return;
    running.current=true;setBusy(true);setError("");setAck(false);setPlan(undefined);
    const read=new AbortController();controller.current=read;
    try{
      assertReplacementClear(archiveID,release.id);
      if(otherPending(archiveID,release.id)||reviewStorage.getItem(cueStorageKey(archiveID))!==null)throw Error("档案已有未决确认，请先恢复");
      // 返回的是未提交草稿；以同一请求重新核验实际 CUE 字节、采样、目标及归属。
      const next=await api<Preview>("/archives/"+archiveID+"/cue-preview","POST",p.request,read.signal);
      const now=await api<ArchiveLink|null>("/releases/"+release.id+"/detail-archive-link?archive_id="+archiveID,"GET",undefined,read.signal);
      if(read.signal.aborted)return;
      if(!requestEqual(next.request,p.request)||next.token!==p.token||!sameLink(link,now))throw Error("来源、采样、目标或归属已变化，请重新审核");
      const payload=makePayload(release.id,archiveID,next,mappings,coverage,now);
      if(recheck){if(payload.mappings.length!==1||payload.mappings[0].track_id!==recheck.track_id)throw Error("重新确认必须仅选择原证据对应的曲目 #"+recheck.track_id);payload.recheck=recheck;}
      setPlan({preview:next,payload});focus();
    }catch(e){if(!read.signal.aborted)setError(String(e));}
    finally{if(controller.current===read){controller.current=null;running.current=false;if(!read.signal.aborted)setBusy(false);}}
  }
  async function submit(p:Reviewed,retry:boolean){
    if(running.current||receipt||(!retry&&!ack)||p.expected_release_id!==release.id||p.preview.archive_id!==archiveID||p.expected_archive_link_id===undefined)return;
    running.current=true;setBusy(true);setError("");
    const k=cueStorageKey(archiveID),raw=JSON.stringify(p);
    let sent=false,received=false;
    try{
      const old=reviewStorage.getItem(k);
      if(retry){if(old===null||JSON.stringify(JSON.parse(old))!==raw)throw Error("冻结请求不存在或变化，禁止另建");}
      else{
        assertReplacementClear(archiveID,release.id);
        if(old!==null||otherPending(archiveID,release.id)||pendingDetailCUE(release.id).length)throw Error("存在未决请求，禁止覆盖");
        reviewStorage.setItem(k,raw);
      }
      setPending(p);sent=true;
      const value=await api<Receipt>("/archives/"+archiveID+"/cue-confirm","POST",p);
      received=true;
      if(!receiptMatches(value,p))throw Error("确认凭据不匹配，保留原请求");
      if(reviewStorage.getItem(k)===raw)reviewStorage.removeItem(k);
      setReceipt(value);setPending(undefined);setPlan(undefined);changed();focus();
    }catch(e){
      if(sent&&!retry&&!received&&e instanceof APIError&&[400,403,404,409,413,415,422].includes(e.status)&&reviewStorage.getItem(k)===raw){
        reviewStorage.removeItem(k);setPending(undefined);setPlan(undefined);setAck(false);
        setError("明确拒绝，请重新核查采样及目标："+String(e));
      }else setError((sent?"提交结果待核查，保留原冻结请求；":"未发送确认；")+String(e));
    }finally{running.current=false;setBusy(false);}
  }
  const target=plan?.preview.target;
  return <section aria-label="发行详情 CUE 来源整理" className="rounded-lg border border-border bg-card p-3 space-y-3 min-w-0">
    <h2 ref={heading} tabIndex={-1} className="font-semibold break-words">CUE 继续整理 · {release.title}</h2>
    <p className="text-sm">档案 #{archiveID} → 发行 #{release.id}。原件及已固定来源保持不变。</p>
    <div className="flex flex-wrap gap-2">{back&&!pending&&!receipt&&<Button type="button" variant="outline" disabled={busy} onClick={()=>{setPlan(undefined);setAck(false);back();}}>返回选择审核方式</Button>}<Button type="button" variant="outline" disabled={busy||!!pending} onClick={close}>{receipt?"返回发行详情":"取消 CUE 来源整理"}</Button></div>
    {(recheck??pending?.recheck)&&<p className="text-sm font-medium">重新确认独立证据 #{(recheck??pending?.recheck)?.evidence_id} · 曲目 #{(recheck??pending?.recheck)?.track_id}，仅提交本项。</p>}
    <Status error={error} loading={busy}/>
    {!recovery&&!receipt&&<div hidden={!!pending||!!plan} inert={busy||!!pending||!!plan}><CUEReview archiveID={archiveID} openRelease={()=>{}} detail={{release,coverage:link?.coverage,onReturn:(p,m,c)=>void repreview(p,m,c)}}/></div>}
    {!pending&&!receipt&&plan&&target&&<section aria-label="发行详情 CUE 最终操作预览" className="space-y-3">
      <h3 className="font-semibold">CUE 操作预览</h3>
      <p>目标碟 #{target.disc.id} · {plan.payload.expected_archive_link_id===0?"新建独立归属":"保持归属 #"+plan.payload.expected_archive_link_id} · {coverageLabel(plan.payload.coverage)}</p>
      <p>新增关联 {plan.payload.mappings.length} 首 · 本碟保持已有音源 {target.tracks.filter(v=>v.active_links>0).length} 首 · 本碟操作后未关联 {target.tracks.filter(v=>v.active_links===0).length-plan.payload.mappings.length} 首。</p>
      <p className="text-sm [overflow-wrap:anywhere]">CUE：{plan.preview.cue_path} · 内容版本 #{plan.preview.request.cue.version_id} · {plan.preview.decoded_encoding}；音频：{[plan.preview.audio_path,...(plan.preview.additional_evidence??[]).map(v=>v.path)].join("；")}</p>
      <ul className="divide-y divide-border">{plan.preview.tracks.map(t=>{
        const m=plan.payload.mappings.find(v=>v.number===t.number);
        const dest=target.tracks.find(v=>v.track.id===m?.track_id)?.track;
        return <li key={t.number} className="py-2 text-sm [overflow-wrap:anywhere]">CUE 轨 {t.number} · {sampleDuration(t.samples,plan.preview.rate)} → {m?"新增：轨 "+(dest?.number??"未知")+" · "+(dest?.title??"未知")+" #"+m.track_id+(m.manual_correspondence?"（人工跨轨号对应）":""):"不关联："+(t.confirmable?"本次未明确选择空闲目标":t.reason??"采样不可确认")}
          <details><summary>固定采样区间及声明静音</summary>{t.spans.map((v,i)=><p key={i}>{v.Source===-1?"声明静音":"内容版本 #"+[plan.preview.request.audio,...(plan.preview.request.additional_audio??[])][v.Source]?.version_id} · [{v.Start}, {v.End})</p>)}</details>
        </li>;
      })}</ul>
      <p className="rd-muted">HTOA、复合采样和声明静音沿用现有 CUE 契约；不增加正式轨位，不推断完整原抓。</p>
      <label className="flex gap-2 items-start"><input type="checkbox" checked={ack} disabled={busy} onChange={e=>setAck(e.target.checked)}/>我已核对来源、采样、目标和归属声明</label>
      <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={busy} onClick={()=>{setPlan(undefined);setAck(false);focus();}}>返回 CUE 审核并保留草稿</Button><Button type="button" disabled={!ack||busy} onClick={()=>void submit(plan.payload,false)}>确认本次 CUE 来源整理</Button></div>
    </section>}
    {pending&&!receipt&&<section aria-label="发行详情冻结 CUE 请求" className="space-y-2"><h3>请求结果待核查</h3><p>碟 #{pending.preview.target_disc_id} · 固定 {pending.mappings.length} 首</p><p className="break-all">{pending.request_key}</p><Button type="button" disabled={busy} onClick={()=>void submit(pending,true)}>重试同一 CUE 请求</Button></section>}
    {receipt&&<section aria-label="发行详情 CUE 实际确认回执"><p role="status">{receipt.rechecked_evidence?"证据 #"+receipt.rechecked_evidence.evidence_id+" 已重新确认 · ":""}档案归属 #{receipt.archive_release_link_id} · 新增固定 {receipt.mappings?.length??0} 首</p><p className="break-all">{receipt.request_key} · {receipt.confirmed_at}</p></section>}
  </section>;
}
