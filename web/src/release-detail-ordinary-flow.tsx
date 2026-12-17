import type { Evidence } from "./independent-evidence-review";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { Archive, ArchiveLink, Release } from "./api";
import { ReleaseDetailCUEFlow, pendingDetailCUE, type FrozenCUE } from "./release-detail-cue-flow";
import { Button, Card } from "./ui";
import { Paged, Status, coverageLabel, useLoad } from "./common";
import { ArchiveChoiceEvidence } from "./release-detail-archive-choice";
import { sourceLabel, holdingLabel } from "./collection";
import { TagReviewWorkflow } from "./tag-review";
import { localMatchStorageKey } from "./local-candidates";
import type { LocalMatchReceipt, ReviewedLocalMatch } from "./local-candidates";
import { repreviewLocalPlan, strictLocalReceiptMatches, type LocalPlan, type LocalReviewDraft } from "./release-detail-local-plan";
import { reviewStorage } from "./recovery-storage";
import { assertReplacementClear } from "./fixed-source-pending";

type Source = Archive & {member_count:number;release_count:number;release_id:number|null;release_title:string|null;release_edition:string|null;release_coverage:string|null;additional_source:boolean};
type Frozen = {archiveID:number;payload:ReviewedLocalMatch};
type Choice = {source:Source;link:ArchiveLink|null;generation:number};

function pendingForRelease(releaseID:number): Frozen[] {
  const found:Frozen[]=[];
  for(const key of reviewStorage.keys()){
    if(!key.startsWith("discavium:local-match:"))continue;
    const raw=reviewStorage.getItem(key);
    if(!raw)continue;
    const archiveID=Number(key.slice("discavium:local-match:".length));
    const p=JSON.parse(raw) as ReviewedLocalMatch;
    if(!Number.isSafeInteger(archiveID)||archiveID<=0||!p||!Number.isSafeInteger(p.release_id))throw Error("未决归属请求无法核实，请先处理原请求。");
    if(p.release_id===releaseID&&p.expected_archive_link_id!==undefined)found.push({archiveID,payload:p});
  }
  return found;
}
export function hasDetailLocalRecovery(releaseID:number) {
  try{return pendingForRelease(releaseID).length>0;}catch{return true;}
}
function assertOtherRequestsClear(archiveID:number){
  for(const kind of ["tag-confirm","cue-confirm"]){
    if(reviewStorage.getItem("discavium:"+kind+":"+archiveID)!==null)throw Error("该档案已有未决录入或 CUE 请求，请先在待办事项恢复原请求。");
  }
}
async function readLink(archiveID:number,releaseID:number,signal?:AbortSignal){
  return api<ArchiveLink|null>("/releases/"+releaseID+"/detail-archive-link?archive_id="+archiveID,"GET",undefined,signal);
}
function sameLink(a:ArchiveLink|null,b:ArchiveLink|null){
  return a===null&&b===null||a!==null&&b!==null&&a.id===b.id&&a.archive_id===b.archive_id&&a.release_id===b.release_id&&a.coverage===b.coverage&&a.ended_at===b.ended_at;
}

export function ReleaseDetailOrdinaryFlow({release,initialArchiveID,recheck,close,changed}:{release:Release;initialArchiveID?:number;recheck?:Evidence;close:()=>void;changed:()=>void}) {
  const releaseID=release.id,title=release.title;
  const [cueMode,setCueMode]=useState(false);
  const [cueGeneration,setCueGeneration]=useState<number>();
  const roots=useLoad<{id:number;root_path:string}[]>("/storages?limit=500&after=0");
  const [cueRecovery,setCueRecovery]=useState<FrozenCUE>();
  const [stage,setStage]=useState<"choose"|"review"|"preview">("choose");
  const [choice,setChoice]=useState<Choice>();
  const [plan,setPlan]=useState<LocalPlan>();
  const [pending,setPending]=useState<Frozen>();
  const [receipt,setReceipt]=useState<LocalMatchReceipt>();
  const [recoveryBlock,setRecoveryBlock]=useState(false);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [ack,setAck]=useState(false);
  const running=useRef(false);
  const reading=useRef<AbortController|null>(null);
  const heading=useRef<HTMLHeadingElement>(null);
  useEffect(()=>()=>reading.current?.abort(),[]);
  function focus(){requestAnimationFrame(()=>heading.current?.focus());}
  async function choose(archiveID:number){
    if(running.current||pending||receipt||recoveryBlock)return;
    if(recheck&&archiveID!==recheck.archive_id){setError("只能审核本次选中的证据档案");return;}
    running.current=true;setBusy(true);setError("");setPlan(undefined);setAck(false);
    const controller=new AbortController();reading.current=controller;
    try{
      const existing=pendingForRelease(releaseID);
      if(existing.length||pendingDetailCUE(releaseID).length){setRecoveryBlock(true);throw Error("本发行已有未决归属请求，请先恢复原请求。");}
      assertReplacementClear(archiveID,releaseID);
      assertOtherRequestsClear(archiveID);
      if(reviewStorage.getItem(localMatchStorageKey(archiveID))!==null)throw Error("该档案已有未决归属请求，请先恢复。");
      const [source,link]=await Promise.all([api<Source>("/archives/"+archiveID+"/browse","GET",undefined,controller.signal),readLink(archiveID,releaseID,controller.signal)]);
      if(controller.signal.aborted)return;
      if(source.id!==archiveID||link&&(link.archive_id!==archiveID||link.release_id!==releaseID||link.ended_at!==null))throw Error("档案或归属身份不一致");
      setChoice(old=>({source,link,generation:old&&old.source.id===source.id&&sameLink(old.link,link)?old.generation:(old?.generation??0)+1}));
      setStage("review");focus();
    }catch(e){if(!controller.signal.aborted)setError(String(e));}
    finally{if(reading.current===controller){reading.current=null;running.current=false;if(!controller.signal.aborted)setBusy(false);}}
  }
  useEffect(()=>{
    try{
      const found=pendingForRelease(releaseID);
      const cues=pendingDetailCUE(releaseID);
      if(found.length+cues.length>1){setRecoveryBlock(true);setError("存在多个未决归属请求，请先在待办事项逐一恢复。");return;}
      if(cues.length===1){setCueRecovery(cues[0]);setCueMode(true);return;}
      if(found.length===1){setPending(found[0]);setStage("preview");focus();return;}
      if(initialArchiveID!==undefined)void choose(initialArchiveID);
      else focus();
    }catch(e){setRecoveryBlock(true);setError(String(e));}
  },[]);
  async function returnDraft(draft:LocalReviewDraft){
    if(!choice||pending||running.current||draft.archiveID!==choice.source.id||draft.releaseID!==releaseID)return;
    running.current=true;setBusy(true);setError("");setAck(false);setPlan(undefined);
    const controller=new AbortController();reading.current=controller;
    try{
      assertOtherRequestsClear(draft.archiveID);
      if(reviewStorage.getItem(localMatchStorageKey(draft.archiveID))!==null)throw Error("已有未决归属请求，请先恢复。");
      const p=await repreviewLocalPlan(draft,(path,method,body,signal)=>api(path,method,body,signal),async(a,r,signal)=>{
        const link=await readLink(a,r,signal);
        if(!sameLink(choice.link,link))throw Error("归属身份已变化，请重新选择档案后审核。");
        return link;
      },crypto.randomUUID(),controller.signal);
      if(controller.signal.aborted)return;
      if(p.rows.some(v=>!v.sourceDisplay?.path||!Number.isSafeInteger(v.sourceDisplay.location_id)||v.sourceDisplay.location_id<=0||!Number.isSafeInteger(v.sourceDisplay.storage_id)||v.sourceDisplay.storage_id<=0))throw Error("已审核文件位置证据不完整，请返回审核重新选择。");
      if(recheck){if(p.payload.mappings.length!==1||p.payload.mappings[0].track_id!==recheck.track_id)throw Error("重新确认必须仅选择原证据对应的曲目 #"+recheck.track_id);p.payload.recheck=recheck;}
      setPlan(p);setStage("preview");focus();
    }catch(e){if(!controller.signal.aborted)setError(String(e));}
    finally{if(reading.current===controller){reading.current=null;running.current=false;if(!controller.signal.aborted)setBusy(false);}}
  }
  async function submit(frozen:Frozen,retrying:boolean){
    if(running.current||receipt||(!retrying&&!ack))return;
    if(frozen.payload.release_id!==releaseID||frozen.payload.expected_archive_link_id===undefined)return;
    running.current=true;setBusy(true);setError("");
    const key=localMatchStorageKey(frozen.archiveID);
    const serialized=JSON.stringify(frozen.payload);
    let sent=false,received=false;
    try{
      // 恢复只能重放同一份冻结请求，不因后续其他审核请求而无法核查已有结果。
      if(!retrying){assertReplacementClear(frozen.archiveID,releaseID);assertOtherRequestsClear(frozen.archiveID);}
      const raw=reviewStorage.getItem(key);
      if(retrying){
        if(raw===null||JSON.stringify(JSON.parse(raw))!==serialized)throw Error("原冻结请求不存在或已变化，禁止另建请求。");
      }else{
        if(raw!==null||pendingForRelease(releaseID).length||pendingDetailCUE(releaseID).length)throw Error("已有未决归属请求，禁止覆盖。");
        reviewStorage.setItem(key,serialized);
      }
      setPending(frozen);
      sent=true;
      const result=await api<LocalMatchReceipt>("/archives/"+frozen.archiveID+"/local-match-confirm","POST",frozen.payload);
      received=true;
      if(!strictLocalReceiptMatches(frozen.archiveID,frozen.payload,result))throw Error("回执不匹配，保留冻结请求；只能重试同一内容。");
      if(reviewStorage.getItem(key)===serialized)reviewStorage.removeItem(key);
      setReceipt(result);setPending(undefined);setPlan(undefined);changed();focus();
    }catch(e){
      if(sent&&!retrying&&!received&&e instanceof APIError&&[400,403,404,409,413,415].includes(e.status)&&reviewStorage.getItem(key)===serialized){
        reviewStorage.removeItem(key);setPending(undefined);setPlan(undefined);setAck(false);setStage("review");
        setError("明确拒绝，未确认本次操作。请重新核查："+String(e));
      }else{
        setError((sent?"提交结果待核查，保留原冻结请求；":"未发送确认；")+String(e));
      }
    }finally{running.current=false;setBusy(false);}
  }
  const locked=!!pending||busy;
  if(cueRecovery)return <ReleaseDetailCUEFlow key={cueRecovery.archiveID} release={release} archiveID={cueRecovery.archiveID} link={null} recovery={cueRecovery} close={close} changed={changed}/>;
  const retainCue=choice!==undefined&&cueGeneration===choice.generation&&!receipt&&!pending;
  return <>
  {retainCue&&<div hidden={!cueMode} inert={!cueMode}><ReleaseDetailCUEFlow key={choice!.source.id+":"+choice!.generation} release={release} archiveID={choice!.source.id} link={choice!.link} recheck={recheck} active={cueMode} close={close} changed={changed} back={()=>{setCueMode(false);focus();}}/></div>}
  <section hidden={cueMode} inert={cueMode} aria-label="发行详情来源整理" className="rounded-lg border border-border bg-card p-3 space-y-3 min-w-0">
    <div className="flex flex-wrap justify-between gap-2"><h2 ref={heading} tabIndex={-1} className="font-semibold break-words">继续整理 · {title}</h2><Button type="button" variant="outline" disabled={locked} onClick={close}>{receipt?"完成":"取消来源整理"}</Button></div>
    <p className="text-sm">目标发行 #{releaseID}。普通分轨与 CUE 审核仅返回明确草稿；最终确认前不写入。保留原固定音源。</p>
    {(recheck??pending?.payload.recheck)&&<p className="text-sm font-medium">重新确认独立证据 #{(recheck??pending?.payload.recheck)?.evidence_id} · 曲目 #{(recheck??pending?.payload.recheck)?.track_id}，仅提交本项。</p>}
    <Status error={error} loading={busy}/>
    {!pending&&!receipt&&!recoveryBlock&&stage==="choose"&&<Card title="选择已有原始资源">
      <Paged<Source> path="/archives/browse" id={v=>v.id} objectRow={v=><div className="space-y-2" data-choice-archive-id={v.id}>
        <p className="font-medium [overflow-wrap:anywhere]">{v.name} · #{v.id}</p>
        <p className="text-sm">{sourceLabel(v.source_kind)} · {holdingLabel(v.collection_state)} · {v.member_count} 个活动成员</p>
        <p className="text-sm">{v.release_count===0?"尚未归属":v.release_count===1?"发行 #"+v.release_id+" · "+(v.release_title??"未知")+" · "+(v.release_edition??"版本未知"):"关联 "+v.release_count+" 个发行"}</p>
        {v.additional_source&&<p className="rd-attention">附加来源待确认</p>}
        <ArchiveChoiceEvidence archiveID={v.id} roots={roots.data??[]}/>
        <Button type="button" variant="outline" disabled={busy} onClick={()=>void choose(v.id)}>审核普通分轨档案 #{v.id}</Button>
      </div>} emptyMessage="没有已登记原始资源，请先导入或登记资源。"/>
    </Card>}
    {!receipt&&choice&&<div hidden={stage!=="review"||!!pending} inert={busy||!!pending}>
      <div className="flex flex-wrap items-center gap-2">
        {!recheck&&<Button type="button" variant="outline" disabled={busy} onClick={()=>{setStage("choose");setPlan(undefined);setAck(false);focus();}}>返回选择档案</Button>}
        <Button type="button" variant="outline" disabled={busy} onClick={()=>{setCueGeneration(choice.generation);setCueMode(true);}}>改用 CUE 整轨分轨审核</Button>
        <span className="font-medium break-words">{choice.source.name} · #{choice.source.id}</span>
      </div>
      <p className="text-sm">当前归属：{choice.link?coverageLabel(choice.link.coverage)+" · #"+choice.link.id:"无活动归属，需明确声明"}</p>
      <TagReviewWorkflow key={choice.source.id+":"+choice.generation} archiveID={choice.source.id} openRelease={()=>{}} detail={{releaseID,coverage:choice.link?.coverage,onReturn:draft=>void returnDraft(draft)}}/>
    </div>}
    {!pending&&!receipt&&stage==="preview"&&plan&&<section aria-label="发行详情最终操作预览" className="space-y-3">
      <h3 className="font-medium">操作预览</h3>
      <p>档案 #{plan.draft.archiveID} → 发行 #{releaseID} · {plan.existingLinkID===null?"新建独立归属":"保留归属 #"+plan.existingLinkID} · {coverageLabel(plan.payload.coverage)}</p>
      <p>新增关联 {plan.payload.mappings.length} 首 · 保持原目标关系 {plan.unchangedTrackIDs.length} 首 · 本次未选择来源 {plan.rows.filter(v=>v.action==="unassociated").length} 个 · 操作后仍未关联 {plan.remainingUnassociated} 首。</p>
      <div className="rd-plan-head" aria-hidden="true"><span>已审核来源</span><span>目标曲目</span><span>操作</span></div>
      <ul aria-label="逐项操作" className="divide-y divide-border">{plan.rows.map(v=><li className="rd-plan-row" key={v.source.archive_member_id}>
        <div><span className="rd-plan-label">已审核来源</span><strong>{v.sourceDisplay?.path.replaceAll("\\","/").split("/").at(-1)||v.sourceTitle||"文件名未知"}</strong><p className="rd-muted">{roots.data?.find(r=>r.id===v.sourceDisplay?.storage_id)?.root_path??("存储 #"+v.sourceDisplay?.storage_id)} / {v.sourceDisplay?.path}</p><p className="rd-muted">{v.sourceTitle||"标签标题未知"} · 标签碟 {v.sourceDisc??"未知"} / 轨 {v.sourceTrack??"未知"}</p></div>
        <div><span className="rd-plan-label">目标曲目</span>{v.target?<><strong>CD{v.target.disc.number??v.target.disc.raw_number??"未知"}-{String(v.target.track.number??v.target.track.raw_number??"未知").padStart(2,"0")} {v.target.track.title??"未登记标题"}</strong></>:<span>本次不关联</span>}</div>
        <div><span className="rd-plan-label">操作</span><strong>{v.action==="new"?"新增关联":v.action==="unchanged"?"保持原关系":"未关联"}</strong><p className="rd-muted">{v.reason}</p></div>
        <details className="rd-plan-evidence rd-muted"><summary>技术标识</summary>成员 #{v.source.archive_member_id} · 文件 #{v.sourceDisplay?.original_file_id} · 位置 #{v.sourceDisplay?.location_id} · 版本 #{v.source.content_version_id}{v.target&&<> · 碟 #{v.target.disc.id} · 曲目 #{v.target.track.id}</>}</details>
      </li>)}</ul>
      <p className="rd-muted">未选关系、原件、收藏事实、资料和虚拟输出契约不作额外修改。声明整版不代表完整原抓。</p>
      <label className="flex gap-2 items-start text-sm"><input type="checkbox" checked={ack} disabled={busy} onChange={e=>setAck(e.target.checked)}/>我已核对目标、来源版本、归属声明及逐项操作</label>
      <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={busy} onClick={()=>{setStage("review");setPlan(undefined);setAck(false);focus();}}>返回审核并保留草稿</Button><Button type="button" disabled={!ack||busy} onClick={()=>void submit({archiveID:plan.draft.archiveID,payload:plan.payload},false)}>确认本次来源整理</Button></div>
    </section>}
    {pending&&!receipt&&<section aria-label="发行详情冻结归属请求" className="space-y-2">
      <h3 className="font-semibold">请求结果待核查</h3><p>档案 #{pending.archiveID} · 发行 #{pending.payload.release_id} · 固定 {pending.payload.mappings.length} 首</p>
      <p className="break-all text-sm">请求键：{pending.payload.request_key}</p><p className="text-sm">只能重试原冻结请求，不可覆盖、取消或改写。</p>
      <Button type="button" disabled={busy} onClick={()=>void submit(pending,true)}>重试同一归属请求</Button>
    </section>}
    {receipt&&<section aria-label="发行详情实际确认回执" className="space-y-2"><h3 className="font-semibold">已确认本次来源整理</h3><p role="status">{receipt.rechecked_evidence?"证据 #"+receipt.rechecked_evidence.evidence_id+" 已重新确认 · ":""}档案归属 #{receipt.archive_release_link_id} · 发行 #{receipt.release_id} · 新增固定 {receipt.mappings.length} 首</p><p className="rd-muted break-all">请求键：{receipt.request_key} · {receipt.confirmed_at}</p><ul>{receipt.mappings.map(v=><li key={v.track_asset_link_id}>曲目 #{v.track_id} · 成员 #{v.archive_member_id} · 关系 #{v.track_asset_link_id}</li>)}</ul><Button type="button" onClick={close}>返回发行详情</Button></section>}
  </section></>;
}
