import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { ArchiveLink, Release, Track } from "./api";
import { Button, Card } from "./ui";
import { Paged, Status, coverageLabel } from "./common";
import { TagReviewWorkflow } from "./tag-review";
import { strictLocalReceiptMatches, type LocalReviewDraft, type SourceDisplay } from "./release-detail-local-plan";
import { readReleaseDetailLocalPreview } from "./release-detail-local-preview";
import type { LocalMatchReceipt, ReviewedLocalMatch } from "./local-candidates";
import { reviewStorage } from "./recovery-storage";
import { CUEReview, receiptMatches, requestEqual, type Preview as CUEPreview, type Mapping, type Reviewed as CUEReviewed, type Receipt as CUEReceipt } from "./cue-review";

type Source = {archive_id:number;archive_name:string;archive_release_link_id:number;declared_coverage:string;associated_tracks:number;additional_source:boolean};
type Part = {link_id:number;archive_id:number;archive_name:string;archive_release_link_id:number;archive_member_id:number;content_version_id:number;start_sample:number;end_sample:number;cue_confirmation_id:number|null};
type Old = {track:Track;parts:Part[]};
type Preview = {archive_id:number;archive_name:string;release:Release;previous:Old[];mappings:ReviewedLocalMatch["mappings"];evidence:LocalMatchReceipt["evidence"];token:string;new_ranges:{track_id:number;start_sample:number;end_sample:number}[]};
type Frozen = {archive_id:number;replacement:{match:ReviewedLocalMatch;preview_token:string;acknowledged:true}};
type LocalPlan = {kind?:"local";preview:Preview;request:Frozen;displays:readonly SourceDisplay[]};
type CUEPlan = {kind:"cue";preview:{preview:CUEPreview;previous:Old[];mappings:Mapping[];token:string};request:{archive_id:number;replacement:{review:CUEReviewed;preview_token:string;acknowledged:true}}};
type Plan = LocalPlan | CUEPlan;
type Receipt = LocalMatchReceipt & {replaced:Old[]};
export const replacementKey = (releaseID:number)=>"discavium:fixed-source-replacement:"+releaseID;
export function hasReplacementRecovery(releaseID:number) { try{return reviewStorage.getItem(replacementKey(releaseID))!==null;}catch{return true;} }
const positive = (v:number)=>Number.isSafeInteger(v)&&v>0;
const digest = (s:string)=>/^[0-9a-f]{64}$/.test(s);
const sameSource=(a:{archive_member_id:number;content_version_id:number},b:{archive_member_id:number;content_version_id:number})=>a.archive_member_id===b.archive_member_id&&a.content_version_id===b.content_version_id;
const sameMapping=(a:ReviewedLocalMatch["mappings"][number],b:ReviewedLocalMatch["mappings"][number])=>sameSource(a,b)&&a.track_id===b.track_id;
function checkFrozen(p:Plan,releaseID:number) {
  if(p.kind==="cue"){
    const r=p.request.replacement.review,v=p.preview.preview;
    if(r.expected_release_id!==releaseID||v.target?.release.id!==releaseID||v.target?.disc.release_id!==releaseID||v.target?.disc.id!==r.preview.target_disc_id||!positive(p.request.archive_id)||p.request.archive_id!==r.preview.archive_id||!positive(r.expected_archive_link_id??0)||!digest(p.preview.token)||p.preview.token!==p.request.replacement.preview_token||p.request.replacement.acknowledged!==true||!digest(r.token)||r.token!==v.token||!requestEqual(r.preview,v.request)||r.preview.excluded_audio?.length||r.preview.expected_cue_sha256||r.registration||r.unassociated?.length||!r.mappings.length||r.mappings.length!==p.preview.previous.length||JSON.stringify(r.mappings)!==JSON.stringify(p.preview.mappings)||!r.mappings.every(m=>m.number>0&&p.preview.previous.some(o=>o.track.id===m.track_id&&o.parts.length>0)&&v.tracks.some(t=>t.number===m.number&&t.confirmable&&t.spans.length>0)))throw Error("CUE 替换预览或冻结范围不一致");
    return;
  }
  const m=p.request.replacement.match;
  if(m.release_id!==releaseID||p.preview.release.id!==releaseID||p.preview.archive_id!==p.request.archive_id||!positive(p.request.archive_id)||!positive(m.expected_archive_link_id??0)||!digest(p.preview.token)||p.preview.token!==p.request.replacement.preview_token||p.request.replacement.acknowledged!==true||!digest(m.evidence_key)||p.preview.evidence.evidence_key!==m.evidence_key||!m.mappings.length||m.mappings.length!==p.preview.previous.length||m.mappings.length!==p.preview.mappings.length||m.mappings.length!==p.preview.new_ranges.length||!m.mappings.every((v,i)=>sameMapping(v,p.preview.mappings[i]))||!m.mappings.every(v=>p.preview.previous.some(o=>o.track.id===v.track_id&&o.parts.length>0)&&p.preview.new_ranges.some(r=>r.track_id===v.track_id&&r.start_sample===0&&r.end_sample>0)&&p.displays.some(d=>sameSource(d,v)&&!!d.path)))throw Error("替换范围或固定证据不一致，请重新审核");
}
function readFrozen(releaseID:number):Plan|undefined {
  const raw=reviewStorage.getItem(replacementKey(releaseID));if(raw===null)return;
  const p=JSON.parse(raw) as Plan;checkFrozen(p,releaseID);return p;
}
function assertNoOtherPending(releaseID:number,archiveID:number) {
  for(const key of reviewStorage.keys()){
    if(key.startsWith("discavium:fixed-source-replacement:")){
      if(key===replacementKey(releaseID))throw Error("已有未决替换请求，请先恢复");
      const raw=reviewStorage.getItem(key);
      if(raw&&JSON.parse(raw).request.archive_id===archiveID)throw Error("本档案存在其他未决替换");
    }else if(["cue-confirm","tag-confirm","local-match"].some(k=>key==="discavium:"+k+":"+archiveID)){
      throw Error("本档案已有未决确认，请先恢复");
    }else if(key.startsWith("discavium:local-match:")||key.startsWith("discavium:cue-confirm:")){
      const raw=reviewStorage.getItem(key);if(!raw)continue;
      const v=JSON.parse(raw);if(v.release_id===releaseID||v.expected_release_id===releaseID)throw Error("本发行已有未决归属确认，请先恢复");
    }
  }
}
export function FixedSourceReplacement({release,close,changed}:{release:Release;close:()=>void;changed:()=>void}) {
  const id=release.id,key=replacementKey(id),base="/releases/"+id+"/fixed-source-replacement";
  const [source,setSource]=useState<Source>();
  const [cueMode,setCUEMode]=useState(false);
  const [plan,setPlan]=useState<Plan>();
  const [pending,setPending]=useState(false);
  const [blocked,setBlocked]=useState(false);
  const [receipt,setReceipt]=useState<Receipt|CUEReceipt>();
  const [ack,setAck]=useState(false);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const running=useRef(false);
  const heading=useRef<HTMLHeadingElement>(null);
  const controller=useRef<AbortController|null>(null);
  useEffect(()=>{try{const p=readFrozen(id);if(p){setPlan(p);setCUEMode(p.kind==="cue");setPending(true);}}catch(e){setBlocked(true);setError("未决替换证据无法核实，原记录保留："+String(e));}heading.current?.focus();return()=>controller.current?.abort();},[id]);
  function focus(){requestAnimationFrame(()=>heading.current?.focus());}
  async function repreview(d:LocalReviewDraft) {
    if(!source||running.current||pending||blocked||d.archiveID!==source.archive_id||d.releaseID!==id||!d.mappings.length)return;
    running.current=true;setBusy(true);setAck(false);setError("");
    const c=new AbortController();controller.current=c;
    try {
      assertNoOtherPending(id,source.archive_id);
      const candidate=await readReleaseDetailLocalPreview((path,method,body,signal)=>api(path,method,body,signal),d.archiveID,id,d.sources,c.signal);
      const link=await api<ArchiveLink|null>("/releases/"+id+"/detail-archive-link?archive_id="+source.archive_id,"GET",undefined,c.signal);
      if(candidate.evidence_key!==d.evidenceKey||!link||link.id!==source.archive_release_link_id||link.coverage!==d.coverage||link.ended_at!==null||link.release_id!==id||link.archive_id!==source.archive_id)throw Error("来源或归属证据已变化，请重新审核");
      const match:ReviewedLocalMatch={request_key:crypto.randomUUID(),release_id:id,evidence_key:d.evidenceKey,coverage:d.coverage,expected_archive_link_id:link.id,sources:d.sources.map(v=>({...v})),mappings:d.mappings.map(v=>({...v}))};
      const preview=await api<Preview>(base+"/local-preview","POST",{archive_id:source.archive_id,match},c.signal);
      const next:LocalPlan={preview,request:{archive_id:source.archive_id,replacement:{match,preview_token:preview.token,acknowledged:true}},displays:d.sourceDisplays??[]};
      checkFrozen(next,id);
      if(!c.signal.aborted){setPlan(next);focus();}
    }catch(e){if(!c.signal.aborted)setError(String(e));}
    finally{if(controller.current===c){controller.current=null;running.current=false;if(!c.signal.aborted)setBusy(false);}}
  }
  async function repreviewCUE(p:CUEPreview,mappings:Mapping[],coverage:string) {
    if(!source||running.current||pending||blocked||!mappings.length)return;
    running.current=true;setBusy(true);setAck(false);setError("");
    const c=new AbortController();controller.current=c;
    try{
      assertNoOtherPending(id,source.archive_id);
      if(p.request.archive_id!==source.archive_id||p.target?.release.id!==id||p.target?.disc.release_id!==id||p.target?.disc.id!==p.request.target_disc_id||p.request.excluded_audio?.length||p.request.expected_cue_sha256||!digest(p.token)||coverage!==source.declared_coverage)throw Error("CUE 来源、目标或归属不符");
      const link=await api<ArchiveLink|null>("/releases/"+id+"/detail-archive-link?archive_id="+source.archive_id,"GET",undefined,c.signal);
      if(!link||link.id!==source.archive_release_link_id||link.coverage!==coverage||link.ended_at!==null||link.release_id!==id||link.archive_id!==source.archive_id)throw Error("归属证据已变化");
      const review:CUEReviewed={request_key:crypto.randomUUID(),preview:p.request,token:p.token,coverage,mappings:mappings.map(v=>({...v})),expected_release_id:id,expected_archive_link_id:link.id};
      const preview=await api<CUEPlan["preview"]>(base+"/cue-preview","POST",review,c.signal);
      const next:CUEPlan={kind:"cue",preview,request:{archive_id:source.archive_id,replacement:{review,preview_token:preview.token,acknowledged:true}}};
      checkFrozen(next,id);
      if(!c.signal.aborted){setPlan(next);focus();}
    }catch(e){if(!c.signal.aborted)setError(String(e));}
    finally{if(controller.current===c){controller.current=null;running.current=false;if(!c.signal.aborted)setBusy(false);}}
  }
  async function confirm(retry:boolean) {
    if(!plan||running.current||blocked||(!retry&&!ack)||receipt)return;
    running.current=true;setBusy(true);setError("");
    const serialized=JSON.stringify(plan);let sent=false,received=false;
    try{
      checkFrozen(plan,id);
      const existing=reviewStorage.getItem(key);
      if(retry){if(existing!==serialized)throw Error("原冻结替换请求已变化，禁止重新生成");}
      else{assertNoOtherPending(id,plan.request.archive_id);if(existing!==null)throw Error("禁止覆盖未决请求");reviewStorage.setItem(key,serialized);}
      setPending(true);sent=true;
      let out:Receipt|CUEReceipt;
      if(plan.kind==="cue"){
        const value=await api<CUEReceipt&{replaced:Old[]}>(base+"/cue-confirm","POST",plan.request.replacement);received=true;
        if(!receiptMatches(value,plan.request.replacement.review)||JSON.stringify(value.replaced)!==JSON.stringify(plan.preview.previous))throw Error("CUE 实际回执与冻结替换范围不一致");
        out=value;
      }else{
        const value=await api<Receipt>(base+"/local-confirm","POST",plan.request);received=true;
        if(!strictLocalReceiptMatches(plan.request.archive_id,plan.request.replacement.match,value)||JSON.stringify(value.replaced)!==JSON.stringify(plan.preview.previous))throw Error("实际回执与冻结替换范围不一致");
        out=value;
      }
      if(reviewStorage.getItem(key)!==serialized)throw Error("冻结记录已变化");
      reviewStorage.removeItem(key);setPending(false);setReceipt(out);changed();focus();
    }catch(e){
      if(sent&&!retry&&!received&&e instanceof APIError&&[400,403,404,409,413,415,422].includes(e.status)&&reviewStorage.getItem(key)===serialized){reviewStorage.removeItem(key);setPending(false);setPlan(undefined);setAck(false);setError("明确拒绝；请重新审核："+String(e));}
      else setError((sent?"确认结果待核查，保留同一冻结请求：":"未发送确认：")+String(e));
    }finally{running.current=false;setBusy(false);}
  }
  return <section aria-label="固定音源替换" className="rounded-lg border border-border bg-card p-4 space-y-3 min-w-0">
    <div className="flex flex-wrap justify-between gap-2"><h2 tabIndex={-1} ref={heading} className="font-semibold break-words">固定音源替换 · {release.title}</h2><Button variant="outline" disabled={busy||pending||blocked} onClick={close}>{receipt?"完成":"取消替换"}</Button></div>
    <p className="text-sm text-muted-foreground">仅替换已明确选择的活动音源，不新增发行归属、不修改原件或收藏事实。新输出在下次安全应用后生效。</p>
    <Status error={error} loading={busy}/>
    {!source&&!plan&&!blocked&&!receipt&&<Card title="选择已登记归属的新音源"><Paged<Source> path={"/releases/"+id+"/detail-archives"} id={v=>v.archive_id} objectRow={v=><div className="space-y-2"><p className="font-medium break-words">{v.archive_name}</p><p className="text-sm text-muted-foreground">{coverageLabel(v.declared_coverage)} · 当前关联 {v.associated_tracks} 首</p><Button variant="outline" disabled={busy} onClick={()=>{try{assertNoOtherPending(id,v.archive_id);setSource(v);setCUEMode(false);setError("");focus();}catch(e){setError(String(e));}}}>审核替换来源 #{v.archive_id}</Button></div>}/></Card>}
    {source&&!pending&&!receipt&&!blocked&&<div hidden={!!plan} inert={busy||!!plan}><div className="flex flex-wrap gap-2 items-center"><Button variant="outline" disabled={busy} onClick={()=>{setSource(undefined);setError("");}}>返回选择音源</Button><strong className="break-words">{source.archive_name}</strong><Button variant="outline" disabled={busy} onClick={()=>{setCUEMode(v=>!v);setError("");setAck(false);}}>{cueMode?"改用普通分轨替换":"改用 CUE 整轨替换"}</Button></div>{cueMode?<CUEReview key={source.archive_id} archiveID={source.archive_id} openRelease={()=>{}} detail={{release,coverage:source.declared_coverage,replacement:true,onReturn:(p,m,c)=>void repreviewCUE(p,m,c)}}/>:<TagReviewWorkflow key={source.archive_id} archiveID={source.archive_id} openRelease={()=>{}} detail={{releaseID:id,coverage:source.declared_coverage,replacement:true,onReturn:d=>void repreview(d)}}/>}</div>}
    {plan&&!receipt&&!blocked&&<div role="region" className="space-y-3" aria-label="新旧音源逐项预览">
      <h3 className="font-medium">{pending?"原冻结替换请求":"当前替换预览"} · {plan.preview.previous.length} 首</h3>
      {plan.kind==="cue"?plan.preview.previous.map(o=>{
        const p=plan.preview.preview,m=plan.preview.mappings.find(v=>v.track_id===o.track.id)!;
        const next=p.tracks.find(t=>t.number===m.number)!;
        const bindings=[p.request.audio,...(p.request.additional_audio??[])],paths=[p.audio_path,...(p.additional_evidence??[]).map(v=>v.path)];
        return <div key={o.track.id} className="border border-border rounded-md p-3 space-y-2 min-w-0"><strong className="break-words">{o.track.number??o.track.raw_number??"未知轨号"} · {o.track.title??"未知曲目"}</strong><div className="grid gap-3 sm:grid-cols-2"><div><p className="text-xs text-muted-foreground">当前固定音源</p>{o.parts.map(v=><p key={v.link_id} className="text-sm break-words">{v.archive_name} · 成员 #{v.archive_member_id} / 版本 #{v.content_version_id} · 采样 {v.start_sample}–{v.end_sample}</p>)}</div><div><p className="text-xs text-muted-foreground">拟采用 CUE 音源</p><p className="text-sm [overflow-wrap:anywhere]">{p.cue_path} · CUE 轨 {m.number} · {p.decoded_encoding}</p>{next.spans.map((v,i)=><p key={i} className="text-sm [overflow-wrap:anywhere]">{v.Source===-1?"声明静音":paths[v.Source]+" · 版本 #"+bindings[v.Source]?.version_id} · 采样 {v.Start}–{v.End}</p>)}</div></div><details className="text-xs"><summary>技术证据</summary>曲目 #{o.track.id} · 旧关系 {o.parts.map(v=>"#"+v.link_id).join(" / ")}</details></div>;
      }):plan.preview.previous.map(o=>{const mapping=plan.preview.mappings.find(v=>v.track_id===o.track.id)!;const next=plan.displays.find(v=>sameSource(v,mapping));const range=plan.preview.new_ranges.find(v=>v.track_id===o.track.id);return <div key={o.track.id} className="border border-border rounded-md p-3 space-y-2 min-w-0"><strong className="break-words">{o.track.number??o.track.raw_number??"未知轨号"} · {o.track.title??"未知曲目"}</strong><div className="grid gap-3 sm:grid-cols-2"><div className="min-w-0"><p className="text-xs text-muted-foreground">当前固定音源</p>{o.parts.map(p=><p key={p.link_id} className="text-sm break-words">{p.archive_name} · 成员 #{p.archive_member_id} / 版本 #{p.content_version_id} · 采样 {p.start_sample}–{p.end_sample}</p>)}</div><div className="min-w-0"><p className="text-xs text-muted-foreground">拟采用音源</p><p className="text-sm [overflow-wrap:anywhere]">{plan.preview.archive_name} / {next?.path} · 成员 #{mapping.archive_member_id} / 版本 #{mapping.content_version_id} · 采样 {range?.start_sample}–{range?.end_sample}</p></div></div><details className="text-xs"><summary>技术证据</summary>曲目 #{o.track.id} · 旧关系 {o.parts.map(p=>"#"+p.link_id).join(" / ")}</details></div>;})}
      {pending?<><p role="status">确认结果待核查。只能重试完全相同的请求，不能覆盖。</p><Button disabled={busy} onClick={()=>void confirm(true)}>重试同一替换请求</Button></>:<><label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={ack} disabled={busy} onChange={e=>setAck(e.target.checked)}/>我已审核当前固定音源及所选曲目的实际新旧对应关系</label><div className="flex flex-wrap gap-2"><Button variant="outline" disabled={busy} onClick={()=>{setPlan(undefined);setAck(false);}}>返回审核并保留草稿</Button><Button disabled={!ack||busy} onClick={()=>void confirm(false)}>确认替换所选音源</Button></div></>}
    </div>}
    {receipt&&<div role="status" className="space-y-2"><strong>已确认固定音源替换 {receipt.mappings.length} 首</strong><p>旧关系已保留为历史；未选曲目及原件不变。现有挂载不会自动刷新。</p><Button onClick={close}>返回发行详情</Button></div>}
  </section>;
}
