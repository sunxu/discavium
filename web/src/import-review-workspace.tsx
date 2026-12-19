import { parsedAudio, supportedAudio } from "./import-review-state";
import {ImportCoverPanel} from "./import-cover-panel";
import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { FileEntry, TagField } from "./api";
import type { ArchiveSource } from "./archive-batch";
import { Button, Input } from "./ui";
import { ImportStatistics } from "./product-import";
import "./product-review-workspace.css";
import { Field, Status, Table } from "./common";
import { UngroupedLocalComparison } from "./ungrouped-local-comparison";
import { UngroupedNewRelease } from "./ungrouped-new-release";
import { UngroupedMusicBrainzReview } from "./ungrouped-musicbrainz";
import { UngroupedCUEReview } from "./ungrouped-cue-review";
import { acceptCUEInspection, chooseReviewCover, reviewCoverScope, reconcileReviewCover, acceptEvidence, addReviewedMember, approveChoice, changeMembers, confirmable, freezeSelection, freezeCurrentSelection, batchTargetConflicts, hasReviewWork, memberKey, memberDirectories, locationSummary, mergeRows, splitRow, resetReview, reopenLocalReview, reopenMusicBrainzReview, reopenCUEReview, reopenNewReview, toggleDeferred, selectRows, statusLabel, effectiveReviewStatus, reviewStatusText, reviewedDisplay, visibleFocus, visibleRows } from "./import-review-state";
import type { ReviewChoice, ReviewDisplay, ReviewEvidence, ReviewRow, ReviewStatus, ReviewTab } from "./import-review-state";

type Props={initialFocus?:string;rows:ReviewRow[];onRows:(update:(rows:ReviewRow[])=>ReviewRow[])=>void;onConfirm:(items:ReturnType<typeof freezeSelection>)=>void;onBack:()=>void;locked:boolean};
const tabs: [ReviewTab,string][]=[["basic","基本资料"],["members","档案成员"],["edition","发行识别"],["tracks","曲目对应"]];
const hasCUE=(r:ReviewRow)=>r.members.some(f=>/\.cue$/i.test(f.relative_path));
const unresolvedAudio=(evidence:ReviewEvidence[])=>evidence.some(v=>["flac","wav","wave","aiff","aif","ape","wv","alac","m4a","mp3","ogg","opus","aac","wma","dsf","dff","tak","tta","mka"].includes(v.file.format)&&!parsedAudio(v.file));
const independentAudio=(evidence:ReviewEvidence[])=>{
  const audio=evidence.filter(v=>supportedAudio(v.file.format));
  return !unresolvedAudio(evidence)&&audio.length>=2&&audio.every(v=>parsedAudio(v.file)&&v.disc.number!=null&&v.track.number!=null&&!v.duplicate_position&&v.file.observation_state==="observed_unverified");
};
const sourceType=(r:ReviewRow)=>hasCUE(r)?(r.choice&&!r.choice.cue?"普通分轨 · 含 CUE":r.choice?.cue?"CUE 曲目":"含 CUE · 待核查"):"普通资源";
const artist=(r:ReviewRow)=>[...new Set([...(r.cueSummary?.artist?[r.cueSummary.artist]:[]),...(r.evidence?r.evidence.flatMap(v=>v.fields?.ALBUMARTIST?.values??[]):r.candidateArtist?[r.candidateArtist]:[])])].join("；");
const cueSummaryText=(r:ReviewRow)=>{
  if(!hasCUE(r))return "";
  const v=r.cueSummary;
  if(!v)return "CUE 资料待检查";
  const states:Record<string,string>={encoding_ambiguous:"编码有歧义，请明确选择",encoding_unknown:"编码未知，请明确选择",multiple_cue:"存在多个 CUE，请选择",unavailable:"当前 CUE 资料不可读取",not_inspected:"尚未检查 CUE",document_requires_review:"声明存在问题，需核查",title_conflict:"CUE 与标签标题不同，需核查",parsed:"CUE 文本已读取"};
  return [v.declared_tracks===undefined?"曲目数未知":"声明 "+v.declared_tracks+" 轨",states[v.state]??"CUE 资料需核查",v.reference_states?.some(s=>s!=="exact")?"FILE 来源需核查":""].filter(Boolean).join(" · ");
};
function rawField(field:TagField|undefined){
  if(!field||field.state==="missing"||!field.values?.length)return "未知";
  return (field.state==="single"?"单值 ":field.state==="multiple"?"多值 ":field.values.length===1?"单值 ":"多值 ")+JSON.stringify(field.values);
}
function EvidenceTable({rows,tracks=false}:{rows:ReviewEvidence[];tracks?:boolean}){
  return <Table scrollClassName="max-h-[340px] overflow-auto" headers={tracks?["成员","原始碟号","原始轨号","标题","位置状态"]:["成员","专辑","专辑艺术家","标题","提示"]} rows={rows.map(v=>tracks?[v.file.relative_path,rawField(v.fields?.DISCNUMBER),rawField(v.fields?.TRACKNUMBER),rawField(v.fields?.TITLE),v.duplicate_position?"重复碟轨位置":v.disc.number===null||v.track.number===null?"碟轨位置未知":"明确位置"]:[v.file.relative_path,rawField(v.fields?.ALBUM),rawField(v.fields?.ALBUMARTIST),rawField(v.fields?.TITLE),v.tag_state==="none"?"无标签，可人工补录":v.tag_state==="partial"?"标签不完整，需审核":!parsedAudio(v.file)?"无可用音频标签":v.duplicate_position?"重复碟轨位置":v.disc.number===null||v.track.number===null?"碟轨位置未知":"明确位置"])}/>;
}
// 只展示原始资料的实际差异及各自来源，不把冲突标签直接推定为独立发行。
function EditionDifferences({row}:{row:ReviewRow}){
  const audio=row.evidence?.filter(v=>parsedAudio(v.file))??[];
  const fields:[string,string][]=[["ALBUM","专辑标题"],["ALBUMARTIST","专辑艺术家"],["DATE","发行日期"],["LABEL","厂牌"],["CATALOGNUMBER","目录号"]];
  const groups=fields.flatMap(([key,label])=>{
    const values=new Map<string,string[]>(),missing:string[]=[];
    for(const v of audio){
      const names=[...new Set((v.fields?.[key]?.values??[]).map(s=>s.trim().normalize("NFC")).filter(Boolean))];
      if(!names.length)missing.push(v.file.relative_path);
      for(const name of names)values.set(name,[...(values.get(name)??[]),v.file.relative_path]);
    }
    if(values.size<2)return [];
    return [...values,...(missing.length?[["未知",missing] as [string,string[]]]:[])].map(([value,paths])=>[label,value,<details><summary>{paths.length} 个成员</summary><p className="break-all">{paths.join("；")}</p></details>]);
  });
  if(!groups.length)return null;
  return <section aria-label="原始发行资料差异" className="space-y-2">
    <h3 className="font-medium">原始发行资料差异</h3>
    <p className="text-sm text-muted-foreground">这些标签差异需要人工核查，不代表已经证明存在不同发行。可查看各值对应的成员，再决定是否拆分。</p>
    <Table scrollClassName="max-h-[240px] overflow-auto" headers={["字段","原始值","对应成员"]} rows={groups}/>
  </section>;
}
function MemberTable({row,disabled,onChange,onSplit,others,onMerge}:{row:ReviewRow;disabled:boolean;onChange:(members:FileEntry[],excluded:FileEntry[])=>void;onSplit:(ids:Set<number>,name:string)=>void;others:ReviewRow[];onMerge:(id:string)=>void}){
  const [splitIDs,setSplitIDs]=useState<Set<number>>(new Set());
  const [splitName,setSplitName]=useState("");
  const [mergeID,setMergeID]=useState("");
  return <div className="space-y-3">
    <p className="text-sm text-muted-foreground">当前档案包含 {row.members.length} 个成员。仅调整审核范围，不移动或修改原件。</p>
    {new Set(row.members.map(f=>f.original_file_id)).size!==row.members.length&&<p role="alert">存在同一原始文件的多个登记位置。请按位置排除重复来源；正式档案不得重复包含同一原始文件。</p>}
    <Table scrollClassName="max-h-[340px] overflow-auto" headers={["拆分选择","成员","格式","操作"]} rows={row.members.map(f=>[<input type="checkbox" aria-label={"拆分 "+f.relative_path} checked={splitIDs.has(f.location_id)} disabled={disabled} onChange={e=>setSplitIDs(old=>{const next=new Set(old);if(e.target.checked)next.add(f.location_id);else next.delete(f.location_id);return next;})}/>,<span className="break-all">{f.relative_path}</span>,f.format||"未知",<Button variant="outline" disabled={disabled} onClick={()=>onChange(row.members.filter(v=>v.location_id!==f.location_id),[...row.excluded,f])}>排除</Button>])}/>
    <details><summary>调整候选归组</summary><div className="mt-2 flex flex-wrap items-end gap-2"><Field label="拆分后的档案名称"><Input value={splitName} disabled={disabled} onChange={e=>setSplitName(e.target.value)}/></Field><Button variant="outline" disabled={disabled||!splitIDs.size||splitIDs.size>=row.members.length||!splitName.trim()} onClick={()=>onSplit(splitIDs,splitName)}>拆分所选成员</Button></div><div className="mt-2 flex flex-wrap items-end gap-2"><Field label="合并其他候选"><select aria-label="合并其他候选" value={mergeID} disabled={disabled} onChange={e=>setMergeID(e.target.value)}><option value="">选择候选</option>{others.map(r=><option key={r.id} value={r.id}>{r.name} · {r.members.length} 个成员{r.name===row.name||others.some(o=>o.id!==r.id&&o.name===r.name)?" · "+locationSummary(r):""}</option>)}</select></Field><Button variant="outline" disabled={disabled||!mergeID} onClick={()=>onMerge(mergeID)}>合并到当前候选</Button></div></details>
    {!!row.excluded.length&&<details><summary>已排除成员（{row.excluded.length}）</summary><Table headers={["成员","操作"]} rows={row.excluded.map(f=>[f.relative_path,<Button variant="outline" disabled={disabled||row.members.length>=200} onClick={()=>onChange([...row.members,f],row.excluded.filter(v=>v.location_id!==f.location_id))}>恢复</Button>])}/></details>}
  </div>;
}
// 待提交 CUE 的简明摘要与原审核证据分开显示；不解析、替换或重建固定选择。
function ReviewedCUETracks({tracks,complete}:{tracks:ReviewDisplay["tracks"];complete:boolean}){
  const selected=tracks.filter(t=>t.selected).length;
  return <section aria-label="已审核 CUE 曲目清单" className="space-y-2 min-w-0">
    {complete?<p>拟建立对应 {selected} 首 · 保持未关联 {tracks.length-selected} 首</p>:<p>固定选择 {selected} 首；未保存完整逐曲目快照，不推定未关联数量。</p>}
    <div className="cue-track-list cue-reviewed-list"><table><thead><tr><th scope="col">来源曲目</th><th scope="col">目标曲目</th><th scope="col">本次操作</th></tr></thead><tbody>{tracks.map((t,i)=><tr key={i} data-selected={t.selected}>
      <td data-label="来源曲目"><span className="cue-reviewed-source">{t.source}</span></td>
      <td data-label="目标曲目"><span className="cue-reviewed-target">{t.targetSummary??(t.selected?"固定目标（详见证据）":"未选择（详见证据）")}</span></td>
      <td data-label="本次操作"><strong className="cue-reviewed-operation">{t.operation??(t.selected?"已明确选择":"未选择")}</strong>
        {t.reasonSummary&&<p className="text-xs text-muted-foreground">{t.reasonSummary}</p>}
        <details className="cue-reviewed-evidence"><summary aria-label={"查看证据："+t.source}>查看证据</summary><p>目标身份：{t.target}</p><p>审核及采样证据：{t.evidence??"未保存"}</p></details>
      </td>
    </tr>)}</tbody></table>{!tracks.length&&<p className="p-3 text-muted-foreground">未保存逐曲目快照，详见固定审核证据。</p>}</div>
  </section>;
}
// 复核直接读取固定选择和当时已审核的展示证据，不重新查询或改变提交资格。
function ReviewedDetails({row}:{row:ReviewRow}){
  const choice=row.choice,done=row.status==="done",receipt=row.completion;
  const name=choice?.new_release?.release.title??row.targetLabel??"所选发行";
  const coverage=receipt?.coverage??choice?.local_match?.coverage??choice?.new_release?.coverage??choice?.musicbrainz?.coverage??choice?.cue?.coverage;
  const coverageText=coverage==="whole"?"整版":coverage==="partial"?"部分":"未知";
  const sourceName=(v:{location_id:number;original_file_id:number;version_id:number})=>row.members.find(f=>f.location_id===v.location_id&&f.original_file_id===v.original_file_id&&f.version_id===v.version_id)?.relative_path??"来源 #"+v.location_id;
  const display=reviewedDisplay(row);
  const fallback:ReviewDisplay["tracks"]=choice?.local_match?.mappings.map(v=>({source:sourceName(v),target:"目标曲目 #"+v.track_id,selected:true,evidence:"固定选择"}))??choice?.musicbrainz?.mappings.map(v=>({source:sourceName(v),target:"Track MBID "+v.track_mbid,selected:true,evidence:"固定选择"}))??(choice?.cue?[...choice.cue.mappings.map(v=>({source:"CUE 轨 "+v.number,target:"目标曲目 #"+v.track_id,selected:true,evidence:"固定选择"})),...(choice.cue.registration?.additions??[]).map(v=>({source:"CUE 轨 "+(v.number??"未知"),target:v.title??"未知标题",selected:true,evidence:"明确新增"})),...(choice.cue.external?.mappings??[]).map(v=>({source:"CUE 轨 "+v.number,target:"Track MBID "+v.track_mbid,selected:true,evidence:"固定选择"}))]:[]);
  if(!choice)return <p>{done?"本次仅登记原始资源。":"尚未审核发行。"}</p>;
  return <div className="space-y-3">
    {row.tab==="edition"&&<><h3 className="font-medium">{name}</h3><p>发行归属：{coverageText}{done&&receipt?.releaseID?" · 已登记发行 #"+receipt.releaseID:""}</p>
      {display?<Table headers={["审核字段","确认资料"]} rows={display.fields}/>:<p>历史草稿未保存可读字段快照；下方仍保留原确认选择，不推定发行资料。</p>}</>}
    {row.tab==="tracks"&&<><h3 className="font-medium">已审核曲目对应 · {name}</h3>
      {!display&&<p>历史草稿仅保留固定选择标识，未保存当时的可读目标资料。</p>}
      {choice.cue&&!done?<ReviewedCUETracks tracks={display?.tracks??fallback} complete={!!display}/>:<Table scrollClassName="max-h-[340px] overflow-auto" headers={["原始来源","目标曲目","审核选择","证据"]} rows={(display?.tracks??fallback).map(v=>[v.source,v.target,(v.operation??(v.selected?"已明确选择":"未选择")),v.evidence??"—"])}/>}
      {done&&receipt&&<><p>实际固定曲目：{receipt.mappedTracks} 首；音源关联 {receipt.links.length} 条；以下为本次提交的已核验回执，不代表后来状态。</p>{receipt.reviewedTracks!==undefined&&<p>本次审核来源 {receipt.reviewedTracks} 首</p>}{receipt.targetTracks!==undefined&&<p>本次关联 {receipt.mappedTracks} / {receipt.targetTracks} 个登记曲位；本次未关联 {Math.max(0,receipt.targetTracks-receipt.mappedTracks)} 个登记曲位</p>}{receipt.targetDiscTracks!==undefined&&<p>目标碟 {receipt.targetDiscNumber??"未知"}：本次关联 {receipt.mappedTracks} / {receipt.targetDiscTracks} 个登记曲位；本次未关联 {Math.max(0,receipt.targetDiscTracks-receipt.mappedTracks)} 个登记曲位</p>}<Table headers={["原始来源","实际登记目标","固定音源凭据"]} rows={receipt.links.map(v=>[v.source,"曲目 #"+v.trackID,"关联 #"+v.linkID])}/></>}</>}
    <details><summary>固定审核证据</summary><pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(choice,null,2)}</pre></details>
  </div>;
}
function EditionEditor({row,disabled,active,onUpdate,onAddMember,summaryHost}:{row:ReviewRow;disabled:boolean;active:boolean;onUpdate:(fn:(r:ReviewRow)=>ReviewRow)=>void;onAddMember:(source:ArchiveSource)=>void;summaryHost?:HTMLDivElement|null}){
  const [mode,setMode]=useState<"existing"|"new"|"musicbrainz">(row.editMusicBrainz?"musicbrainz":row.editNew||row.newForm?"new":"existing");
  const [modeTouched,setModeTouched]=useState(false);
  const [ordinary,setOrdinary]=useState(!!row.editLocal||!!row.editMusicBrainz||!!row.editNew||!!row.newForm);
  const [loading,setLoading]=useState(false);
  const [error,setError]=useState("");
  const [attempt,setAttempt]=useState(0);
  const {id,revision,evidence,members}=row;
  const key=memberKey(members);
  useEffect(()=>{
    if(!active||disabled||evidence||!members.length||members.length>200){setLoading(false);return;}
    const controller=new AbortController();
    setLoading(true);setError("");
    const sources=members.map(({location_id,original_file_id,version_id})=>({location_id,original_file_id,version_id}));
    void api<ReviewEvidence[]>("/archives/ungrouped-preview","POST",{sources},controller.signal).then(values=>{
      if(controller.signal.aborted)return;
      if(memberKey(values.map(v=>v.file))!==key)throw Error("当前成员证据不一致");
      onUpdate(r=>r.id===id?acceptEvidence(r,revision,values):r);
    }).catch(e=>{if(!controller.signal.aborted)setError(String(e));}).finally(()=>{if(!controller.signal.aborted)setLoading(false);});
    return ()=>controller.abort();
    // revision + key identify the exact request; callbacks only apply to that row and revision.
  },[id,revision,key,active,disabled,evidence,attempt]);
  const draft=(value:ReviewChoice|undefined,label?:string,display?:ReviewDisplay,externalExclusions?:number[])=>onUpdate(r=>r.revision===revision?approveChoice(r,value,label,display,externalExclusions):r);
  const go=(tab:ReviewTab)=>onUpdate(r=>({...r,tab}));
  const section=row.tab==="tracks"?"tracks":"edition";
  const common={disabled,section:section as "edition"|"tracks",onShowTracks:()=>{setModeTouched(true);go(row.tab==="edition"?"basic":"tracks");},onShowEdition:()=>go("edition")};
  const showBasic=()=>{setModeTouched(true);go("basic");};
  function selectMode(next:typeof mode){
    if(disabled||mode===next)return;
    if((modeTouched||mode!=="existing")&&!window.confirm("切换识别方式将放弃本候选尚未提交的发行审核，是否继续？"))return;
    onUpdate(r=>({...approveChoice(r,undefined),coverDraft:undefined,editLocal:undefined,editMusicBrainz:undefined,editCUE:undefined,cueForm:undefined,cueCreditExclusions:undefined,cueExternalExclusions:undefined,editNew:undefined,newForm:undefined,tab:"edition"}));setMode(next);setModeTouched(false);
  }
  if(row.status==="resource"||row.status==="deferred"){
    return <section aria-label="当前候选安排" className="space-y-2">
      <p role="status">{row.status==="resource"?"仅登记原始资源，不采用发行或固定音源。":"稍后整理；保留已有审核草稿，恢复后仍需重新确认。"}</p>
      {row.status==="resource"&&<Button variant="outline" disabled={disabled} onClick={()=>onUpdate(r=>resetReview(r,"review"))}>重新审核发行与曲目</Button>}
    </section>;
  }
  if(row.status==="ready"&&row.choice){
    const choice=row.choice;
    const count=choice.local_match?.mappings.length??choice.new_release?.fixed_sources.length??choice.musicbrainz?.mappings.length??(choice.cue?(choice.cue.external?.mappings.length??(choice.cue.mappings.length+(choice.cue.registration?.additions.length??0))):0);
    return <section aria-label="已审核发行与曲目" className="space-y-2">
      <h3 className="font-medium">{row.targetLabel??choice.new_release?.release.title??"已明确选择的发行"}</h3>
      <p role="status">发行及所选对应已审核，尚未提交。明确选择 {count} 首曲目。{!confirmable(row)&&" 当前成员尚不满足提交条件，请核查档案成员。"}</p>
      <ReviewedDetails row={row}/>
      <Button variant="outline" disabled={disabled} onClick={()=>{if(window.confirm("进入修改模式将暂时撤销提交资格；原发行与对应将保留为待核查选择。是否继续？"))onUpdate(r=>r.choice?.local_match?reopenLocalReview(r):r.choice?.musicbrainz?reopenMusicBrainzReview(r):r.choice?.cue?reopenCUEReview(r):r.choice?.new_release?reopenNewReview(r):resetReview(r,"review"));}}>{choice.local_match?"修改本地曲目对应":choice.musicbrainz?"修改外部曲目对应":choice.cue?"修改 CUE 曲目对应":choice.new_release?"修改新发行资料与对应":"重新审核发行与曲目"}</Button>
    </section>;
  }
  return <div className="space-y-3">
    <Status error={error} loading={loading&&!evidence}/>
    {members.length>200?<p role="alert">当前候选超过 200 个登记位置。成员不会被截断；可逐步拆分或排除，直至每份不超过 200 个成员，再分别审核。</p>:!evidence&&<Button disabled={disabled||loading||!members.length} onClick={()=>setAttempt(v=>v+1)}>重新读取成员证据</Button>}
    {evidence&&<><div hidden={row.tab!=="edition"&&row.tab!=="tracks"&&row.tab!=="basic"&&!(hasCUE(row)&&row.tab==="members")}>
      {hasCUE(row)&&unresolvedAudio(evidence)&&<p role="status">包含尚未解析的其他音频格式；不能据已有标签认定 CUE 仅为附属资料。请核查 FILE 来源或明确调整成员；所有原始文件均可保留。</p>}
      {hasCUE(row)&&independentAudio(evidence)&&<section aria-label="含 CUE 的音频结构审核" className="space-y-2">
      <p className="text-sm text-muted-foreground">存在多个具有明确独立曲位的音频。可按独立音频审核并仅保留 CUE 为档案成员，或按 CUE 声明核查实际采样。两种路径不会混用。</p>
      <div className="flex flex-wrap gap-2"><Button variant={ordinary?"default":"outline"} disabled={disabled||ordinary} onClick={()=>{if(window.confirm("按独立分轨审核，不采用 CUE 采样声明？")){onUpdate(r=>({...approveChoice(r,undefined),editCUE:undefined,cueForm:undefined,cueCreditExclusions:undefined,cueExternalExclusions:undefined,editNew:undefined,newForm:undefined,tab:"edition"}));setOrdinary(true);}}}>按独立音频审核</Button><Button variant={!ordinary?"default":"outline"} disabled={disabled||!ordinary} onClick={()=>{if(window.confirm("放弃当前分轨审核并转入 CUE 采样核查？")){onUpdate(r=>({...approveChoice(r,undefined),editLocal:undefined,editMusicBrainz:undefined,editCUE:undefined,cueForm:undefined,cueCreditExclusions:undefined,cueExternalExclusions:undefined,editNew:undefined,newForm:undefined,tab:"members"}));setOrdinary(false);}}}>按 CUE 核查采样</Button></div>
      </section>}
      {hasCUE(row)&&!ordinary?<UngroupedCUEReview {...common} onShowBasic={showBasic} summaryHost={active?summaryHost:undefined} summaryInHostOnly={!!summaryHost} resume={row.editCUE} form={row.cueForm} savedCreditExclusions={row.cueCreditExclusions} savedExternalExclusions={row.cueExternalExclusions} savedSourceBlocks={row.cueSourceBlocks} onEdit={(v,form)=>onUpdate(r=>r.revision===revision?{...r,editCUE:v,cueForm:form,cueExternalExclusions:undefined,cueSourceBlocks:form.blockedFileScopes}:r)} section={row.tab==="basic"?"basic":row.tab==="members"?"members":section} separateMembers onAddMember={onAddMember} files={evidence.map(v=>v.file)} onInspection={v=>onUpdate(r=>acceptCUEInspection(r,revision,v))} onDraft={(v,label,display,excluded)=>draft(v?{cue:v}:undefined,label,display,excluded)}/>:<>
      {row.tab==="edition"&&<section aria-label="发行识别方式" className="space-y-2 border-t border-border pt-3">
        <p className="text-sm text-muted-foreground">核查本地建议；不明确时调整条件、新建发行或主动查询外部资料。不会自动确认。</p>
        <div className="flex flex-wrap gap-2">
          <Button variant={mode==="existing"?"default":"outline"} disabled={disabled||mode==="existing"} aria-pressed={mode==="existing"} onClick={()=>selectMode("existing")}>本地发行建议</Button>
          <Button variant={mode==="new"?"default":"outline"} disabled={disabled||mode==="new"} aria-pressed={mode==="new"} onClick={()=>selectMode("new")}>审核新发行资料</Button>
          <Button variant={mode==="musicbrainz"?"default":"outline"} disabled={disabled||mode==="musicbrainz"} aria-pressed={mode==="musicbrainz"} onClick={()=>selectMode("musicbrainz")}>MusicBrainz 发行识别</Button>
        </div>
      </section>}
      <div>{mode==="existing"?<UngroupedLocalComparison {...common} section={row.tab==="basic"?"basic":section} active={active&&(row.tab==="edition"||!!row.editLocal&&(row.tab==="tracks"||row.tab==="basic"))} allowCUEAttachment={ordinary} evidence={evidence} resume={row.editLocal} onEdit={v=>onUpdate(r=>r.revision===revision?{...r,editLocal:v}:r)} onAdopt={(v,label,display)=>draft(v?{local_match:v}:undefined,label,display)} />:mode==="new"?<UngroupedNewRelease {...common} section={row.tab==="basic"?"basic":section} allowCUEAttachment={ordinary} evidence={evidence} resume={row.editNew} form={row.newForm} onEdit={v=>onUpdate(r=>r.revision===revision?{...r,newForm:v}:r)} onDraft={v=>draft(v?{new_release:v}:undefined)} />:<UngroupedMusicBrainzReview {...common} section={row.tab==="basic"?"basic":section} onShowBasic={showBasic} allowCUEAttachment={ordinary} evidence={evidence} resume={row.editMusicBrainz} onEdit={v=>onUpdate(r=>r.revision===revision?{...r,editMusicBrainz:v}:r)} onDraft={(v,label,display)=>draft(v?{musicbrainz:v}:undefined,label,display)}/>}</div>

      </>}
    </div></>}
  </div>;
}

export function ImportReviewWorkspace({rows,onRows,onConfirm,onBack,locked:externalLocked,initialFocus}:Props){
  const [query,setQuery]=useState("");
  const [filter,setFilter]=useState<ReviewStatus|"all">("all");
  const [focus,setFocus]=useState<string|undefined>(initialFocus);
  const [collapsed,setCollapsed]=useState(false);
  const [candidateTools,setCandidateTools]=useState(false);
  const [cueSummaryHost,setCUESummaryHost]=useState<HTMLDivElement|null>(null);
  const list=useRef<HTMLDivElement>(null);
  const [visited,setVisited]=useState<string[]>([]);
  const [error,setError]=useState("");
  const [adding,setAdding]=useState(false);
  const locked=externalLocked||adding;
  const latest=useRef(rows);latest.current=rows;
  const busyAdding=useRef(false);
  const visible=visibleRows(rows,query,filter);
  const id=visibleFocus(visible,focus);
  const current=rows.find(r=>r.id===id);
  const index=visible.findIndex(r=>r.id===id);
  const selected=rows.filter(r=>r.selected);
  const conflicts=batchTargetConflicts(rows);
  const visibleIDs=new Set(visible.map(r=>r.id));
  const outside=selected.filter(r=>!visibleIDs.has(r.id)).length;
  useEffect(()=>{if(id){setVisited(v=>v.includes(id)?v:[...v,id]);setFocus(id);}else setFocus(undefined);},[id]);
  useEffect(()=>{const box=list.current,row=box?.querySelector<HTMLElement>('tr[data-current="true"]');if(collapsed||!box||!row)return;const a=row.getBoundingClientRect(),b=box.getBoundingClientRect();if(a.top<b.top)box.scrollTop-=b.top-a.top;else if(a.bottom>b.bottom)box.scrollTop+=a.bottom-b.bottom;if(a.left<b.left)box.scrollLeft-=b.left-a.left;else if(a.right>b.right)box.scrollLeft+=a.right-b.right;},[id,collapsed,current?.tab]);
  function update(rowID:string,fn:(r:ReviewRow)=>ReviewRow){if(busyAdding.current)return;onRows(old=>old.map(r=>r.id===rowID?reconcileReviewCover(fn(r)):r));}
  function select(row:ReviewRow,value:boolean){if(busyAdding.current)return;onRows(old=>selectRows(old,new Set([row.id]),value));}
  function confirm(){
    if(locked||busyAdding.current||!selected.length)return;
    try{setError("");onConfirm(freezeSelection(rows));}catch(e){setError(String(e));}
  }
  function confirmCurrent(){
    if(locked||busyAdding.current||!current)return;
    try{setError("");onConfirm(freezeCurrentSelection(latest.current,current.id));}catch(e){setError(String(e));}
  }
  function regroup(fn:()=>ReviewRow[]){
    if(locked||busyAdding.current||!window.confirm("调整归组将使涉及候选的原审核证据及确认选择失效，是否继续？"))return;
    try{const next=fn();onRows(()=>next);setError("");}catch(e){setError(String(e));}
  }
  async function addMember(r:ReviewRow,source:ArchiveSource){
    if(locked||busyAdding.current||r.status==="done"||r.status==="deferred"||!window.confirm("将明确选中的 FILE 登记来源加入当前候选，并使涉及候选的旧审核失效，是否继续？"))return;
    busyAdding.current=true;setAdding(true);setError("");
    try{
      const values=await api<ReviewEvidence[]>("/archives/ungrouped-preview","POST",{sources:[source]});
      const f=values[0]?.file;
      if(values.length!==1||!f||f.location_id!==source.location_id||f.original_file_id!==source.original_file_id||f.version_id!==source.version_id)throw Error("建议成员登记身份已变化");
      const before=latest.current;
      const next=addReviewedMember(before,r.id,r.revision,f);
      onRows(old=>old===before?next:old);
    }catch(e){setError(String(e));}
    finally{busyAdding.current=false;setAdding(false);}
  }
  function memberChange(r:ReviewRow,members:FileEntry[],excluded:FileEntry[]){
    if(locked||busyAdding.current||r.status==="done")return;
    try{const next=changeMembers(r,members,excluded);update(r.id,()=>next);setError("");}catch(e){setError(String(e));}
  }
  const pending=rows.filter(r=>effectiveReviewStatus(r)==="review"||r.status==="deferred").length;
  const coverScope=current?reviewCoverScope(current):undefined;
  const currentTracks=current?.cueSummary?.declared_tracks??(current?.evidence?.some(v=>parsedAudio(v.file))?current.evidence.filter(v=>parsedAudio(v.file)).length:undefined);
  const reasons:Record<string,string>={members_need_evidence:"成员已调整，待重新读取证据",grouping_requires_review:"同目录存在独立收藏或曲位歧义，需核查成员",optional_tags_require_review:"发行资料存在差异或缺失，在发行识别中核查",core_tags_require_review:"原始标签存在差异、缺失或未知曲位，不代表独立收藏",duplicate_position:"存在重复碟轨位置",duplicate_identity:"存在重复原始身份",observation_requires_review:"来源观察需复核",attachment_unresolved:"附属资料归属待审核",unresolved_metadata:"原始资料不足",position_unknown:"存在未知曲位",member_budget_requires_review:"成员超出单次审核范围"};
  const cueFocused=!!current&&hasCUE(current)&&current.tab==="tracks"&&!!(current.cueForm||current.editCUE||current.choice?.cue);
  const trackFocused=!!current&&current.tab==="tracks";
  const stats=<ImportStatistics label="候选统计" items={[["发现的资源候选",rows.length],["可集中确认",rows.filter(confirmable).length],["需要人工处理",pending]]}/>;
  return <section aria-label="集中审核" className={"product-review"+(trackFocused?" tf-focused-review":"")+(cueFocused?" cue-focused-review":"")}>
    {!trackFocused&&stats}
    <section aria-label="收藏候选" className="product-review-picker">
      <header className="product-review-toolbar">
        <h2>收藏候选 <span>{visible.length}/{rows.length} 项 · 已选 {selected.length} 项</span></h2>
        {trackFocused&&<div className="cue-candidate-navigation">{stats}<div className="product-review-actions"><span>当前 {index+1} / {visible.length}</span><Button variant="outline" disabled={index<=0} onClick={()=>setFocus(visible[index-1].id)}>上一项</Button><Button variant="outline" disabled={index>=visible.length-1} onClick={()=>setFocus(visible[index+1].id)}>下一项</Button></div></div>}
        {trackFocused&&!collapsed&&<Button variant="outline" aria-expanded={candidateTools||!!query||filter!=="all"} onClick={()=>setCandidateTools(v=>!v)}>候选筛选与批量选择</Button>}
        <Button variant="outline" aria-expanded={!collapsed} onClick={()=>setCollapsed(v=>!v)}>{collapsed?"展开候选":"收起候选"}</Button>
      </header>
      <div hidden={collapsed}>
        <div hidden={trackFocused&&!candidateTools&&!query&&filter==="all"}>
        <div className="product-review-controls">
          <Input aria-label="搜索候选" placeholder="搜索专辑、艺术家" value={query} onChange={e=>setQuery(e.target.value)}/>
          <select aria-label="候选状态" value={filter} onChange={e=>setFilter(e.target.value as ReviewStatus|"all")}><option value="all">全部</option>{Object.entries(statusLabel).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select>
        </div>
        <div className="product-review-controls product-review-selection">
          <Button variant="outline" disabled={locked||!visible.some(confirmable)} onClick={()=>onRows(old=>selectRows(old,visibleIDs,true))}>选择筛选中可确认项</Button>
          <Button variant="outline" disabled={locked||!selected.length} onClick={()=>onRows(old=>selectRows(old,new Set(old.map(r=>r.id)),false))}>清除全部选择</Button>
        </div>
        </div>
        <div ref={list} className={"product-review-scroll"+(trackFocused?" cue-candidate-strip":"")}>
          <table role="table"><thead role="rowgroup"><tr role="row">{["选中","专辑 / 艺术家","来源","状态"].map(v=><th role="columnheader" scope="col" key={v}>{v}</th>)}</tr></thead>
          <tbody role="rowgroup">{visible.map(r=><tr role="row" key={r.id} data-current={r.id===id}>
            <td role="cell"><input type="checkbox" aria-label={"选择 "+r.name+" "+r.id} checked={r.selected} disabled={locked||!confirmable(r)} onChange={e=>select(r,e.target.checked)}/></td>
            <td role="cell"><button type="button" className="product-review-link" aria-current={r.id===id?"true":undefined} onClick={()=>setFocus(r.id)}>{r.name}</button><span>{artist(r)||"署名未知"}</span></td>
            <td role="cell">{sourceType(r)}<span>{r.members.length} 个成员</span>{(memberDirectories(r).length>1||rows.some(o=>o.id!==r.id&&o.name===r.name))&&<span className="break-all">{locationSummary(r)}</span>}</td>
            <td role="cell" className={confirmable(r)&&r.status==="ready"||r.status==="done"?"product-review-success":effectiveReviewStatus(r)==="review"?"product-review-warning":""}>{reviewStatusText(r)}</td>
          </tr>)}</tbody></table>
          {!visible.length&&<p className="product-review-empty">没有符合条件的候选。</p>}
        </div>
      </div>
    </section>
    <section aria-label="候选审核工作区" className="product-review-detail">
      {current?<>{!trackFocused&&<header className="product-review-toolbar">
        <span>候选审核 · {index+1} / {visible.length}</span>
        <div className="product-review-actions"><Button variant="outline" disabled={index<=0} onClick={()=>setFocus(visible[index-1].id)}>上一项</Button><Button variant="outline" disabled={index>=visible.length-1} onClick={()=>setFocus(visible[index+1].id)}>下一项</Button></div>
      </header>}
      <div className="product-review-object">
        <div className="product-review-object-heading"><div className="product-review-object-title"><h2>{current.name}</h2><p>{artist(current)||"署名未知"}</p></div><div className="product-review-toolbar"><span className={effectiveReviewStatus(current)==="review"?"product-review-warning":confirmable(current)&&current.status==="ready"||current.status==="done"?"product-review-success":""}>{reviewStatusText(current)}</span><span>{sourceType(current)}</span></div></div>
        <p className="product-review-muted">{current.members.length} 个成员 · {currentTracks===undefined?"曲目数未知":current.cueSummary?.declared_tracks!==undefined?"声明 "+currentTracks+" 轨":"已读取 "+currentTracks+" 个音频成员"}</p>
        {trackFocused?<details className="product-review-technical-path"><summary>查看档案目录</summary><p className="product-review-path">{locationSummary(current)}</p></details>:<p className="product-review-path">{locationSummary(current)}</p>}
        {current.reasons.filter(v=>reasons[v]).length>0&&effectiveReviewStatus(current)==="review"&&(trackFocused?<details className="product-review-technical-path"><summary className="product-review-warning">档案资料待核查</summary><p className="product-review-warning">{current.reasons.filter(v=>reasons[v]).map(v=>reasons[v]).join("；")}</p></details>:<p className="product-review-warning">{current.reasons.filter(v=>reasons[v]).map(v=>reasons[v]).join("；")}</p>)}
        {cueSummaryText(current)&&<p className="product-review-muted">{cueSummaryText(current)}{current.cueSummary?.title&&current.cueSummary.title!==current.name?" · CUE 标题："+current.cueSummary.title:""}（仅文本证据，不代表音源已确认）</p>}
      </div>
      <div role="group" aria-label="候选审核内容" className="product-review-tabs">{tabs.map(([k,label])=><Button key={k} aria-pressed={current.tab===k} variant={current.tab===k?"default":"outline"} onClick={()=>update(current.id,r=>({...r,tab:k}))}>{label}</Button>)}</div>
      <div ref={setCUESummaryHost} className="cue-summary-host">
        {current.choice?.cue&&["ready","done"].includes(current.status)&&<section className="cue-workspace-summary" aria-label="CUE 来源与目标摘要">
          <div className="min-w-0 space-y-1 rounded-md border border-border p-3"><h3 className="font-medium">已审核 CUE 来源</h3>
            <p className="break-all text-sm">{current.members.find(f=>f.location_id===current.choice!.cue!.plan.cue.location_id)?.relative_path??"CUE 路径未提供"}</p>
            <p className="text-xs break-all">原始资源 #{current.choice.cue.plan.cue.original_file_id} · 位置 #{current.choice.cue.plan.cue.location_id} · 版本 #{current.choice.cue.plan.cue.version_id}</p>
            {[current.choice.cue.plan.audio,...(current.choice.cue.plan.additional_audio??[])].map((v,i)=><p key={v.location_id} className="text-xs break-all">FILE 来源 {i+1} · {current.members.find(f=>f.location_id===v.location_id)?.relative_path??"路径未提供"} · 原始资源 #{v.original_file_id} · 位置 #{v.location_id} · 版本 #{v.version_id}</p>)}
          </div>
          <div className="min-w-0 space-y-1 rounded-md border border-border p-3"><h3 className="font-medium">已审核正式目标</h3><p className="break-all text-sm">{current.targetLabel??"已明确审核目标"}</p>
            {current.choice.cue.plan.target_disc_id?<p className="text-xs">碟片 #{current.choice.cue.plan.target_disc_id}</p>:current.choice.cue.external?<p className="text-xs break-all">Release MBID：{current.choice.cue.external.release_mbid} · 碟 {current.choice.cue.external.medium_position}</p>:<p className="text-xs">明确登记新发行</p>}
            <p className="text-sm">{current.status==="done"?"本次登记已完成；以下是历史审核资料。":"已审核，尚未正式提交。"}</p><details><summary className="text-xs">固定审核标识</summary><p className="break-all text-xs">{current.choice.cue.token}</p></details>
          </div>
        </section>}
      </div>
        {current.status==="done"?<section aria-label="已登记候选资料" className="space-y-3">
          <p role="status" className="product-review-success">已登记 · 不重复导入。以下为本次审核留存资料，不代表当前发行或音源状态。</p>
          {current.tab==="basic"&&<dl className="product-review-basic"><div><dt>档案名称</dt><dd>{current.name}</dd></div><div><dt>原始署名</dt><dd>{artist(current)||"未知"}</dd></div></dl>}
          {current.tab==="members"&&<Table scrollClassName="max-h-[340px] overflow-auto" headers={["登记成员","格式"]} rows={current.members.map(f=>[f.relative_path,f.format||"未知"])}/>}
          {current.tab==="basic"&&current.completion&&<p>实际登记档案 #{current.completion.archiveID} · 固定曲目 {current.completion.mappedTracks} 首 · 持有事实 {current.completion.holding==="held"?"持有":"未知"}</p>}
          {(current.tab==="edition"||current.tab==="tracks")&&<ReviewedDetails row={current}/>}
          
        </section>:<>
        {current.rejection&&<div role="alert" className="product-review-warning"><strong>上次提交明确拒绝，需重新核验</strong><p>{current.rejection.reason}</p>{current.rejection.targetLabel&&<p>原审核目标：{current.rejection.targetLabel}</p>}<p>保留原选择作为草稿，重新读取来源及目标证据后须明确确认。</p>{current.rejection.display&&<details><summary>查看上次审核资料（历史证据）</summary><Table headers={["审核字段","原确认资料"]} rows={current.rejection.display.fields}/><Table scrollClassName="max-h-64 overflow-auto" headers={["来源","原目标","原选择"]} rows={current.rejection.display.tracks.map(t=>[t.source,t.target,t.selected?"已选择":"未选择"])}/></details>}</div>}
        {current.tab==="basic"&&<div className="product-review-basic">
          <Field label="档案名称"><Input value={current.name} disabled={locked} onChange={e=>update(current.id,r=>({...r,name:e.target.value,nameEdited:true,selected:e.target.value.trim()?r.selected:false}))}/></Field>
          <dl>{[["原始署名",artist(current)||"未知"],["资源类型",sourceType(current)],["实际成员",current.members.length+" 个"],["发行审核",current.targetLabel??reviewStatusText(current)]].map(([label,value])=><div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
          {current.cueSummary?.state==="title_conflict"&&<p className="product-review-warning">CUE TITLE 与原始音频 ALBUM 不同；当前名称仅为候选建议，发行身份须独立确认。</p>}
          {current.evidence&&<><details><summary>原始标签摘要</summary><EvidenceTable rows={current.evidence}/></details><details><summary>查看原始字段证据</summary><Table scrollClassName="max-h-64 overflow-auto" headers={["成员","原始字段","值"]} rows={current.evidence.flatMap(v=>Object.entries(v.fields??{}).map(([k,f])=>[v.file.relative_path,k,rawField(f)]))}/></details></>}
        </div>}
        {current.tab==="members"&&<><EditionDifferences row={current}/><MemberTable key={current.id+":"+current.revision} row={current} disabled={locked} onChange={(members,excluded)=>memberChange(current,members,excluded)} others={rows.filter(r=>r.id!==current.id&&r.status!=="done")} onMerge={sourceID=>regroup(()=>mergeRows(rows,current.id,sourceID))} onSplit={(ids,name)=>regroup(()=>splitRow(rows,current.id,ids,crypto.randomUUID(),name))}/></>}
        {current.tab==="tracks"&&current.evidence&&!cueFocused&&<details><summary>原始碟轨证据</summary><EvidenceTable rows={current.evidence} tracks/></details>}
      </>}
      </>:<p className="product-review-empty">没有可操作的候选详情。</p>}
      {/* 隐藏保留各候选的证据及草稿，成员修订变化才销毁对应编辑器。 */}
      {rows.filter(r=>visited.includes(r.id)&&r.status!=="done").map(r=><div key={r.id+":"+r.revision} hidden={r.id!==id||(r.tab==="members"&&!hasCUE(r))}><EditionEditor row={r} active={r.id===id} summaryHost={cueSummaryHost} disabled={locked||r.status==="deferred"} onUpdate={fn=>update(r.id,current=>current.revision===r.revision?fn(current):current)} onAddMember={source=>void addMember(r,source)}/></div>)}
      {current&&coverScope&&["review","ready"].includes(current.status)&&current.tab==="basic"&&<ImportCoverPanel key={coverScope} members={current.members} selection={current.choice?.cover??(current.coverDraft&&current.coverDraft.scope===coverScope?current.coverDraft.selection:undefined)} disabled={locked} onSelect={cover=>update(current.id,r=>chooseReviewCover(r,coverScope,cover))}/>}
      {current&&coverScope&&current.status==="review"&&current.tab==="basic"&&<Button disabled={locked} onClick={()=>update(current.id,r=>({...r,tab:"tracks"}))}>继续曲目审核</Button>}
      {current&&coverScope&&current.tab==="tracks"&&["review","ready"].includes(current.status)&&<div className="flex flex-wrap items-center gap-2 text-sm"><span>{current.choice?.cover||current.coverDraft?.scope===coverScope?"已选待采用封面":"本次不采用封面"}</span><Button variant="outline" disabled={locked} onClick={()=>update(current.id,r=>({...r,tab:"basic"}))}>核对基本资料与封面</Button></div>}
      {cueFocused&&current?.evidence&&current.status!=="done"&&<details><summary>原始碟轨证据</summary><EvidenceTable rows={current.evidence} tracks/></details>}
      {current?.status==="ready"&&current.choice?.cue&&<div className="product-review-object-actions">
        <Button disabled={locked||!confirmable(current)} onClick={confirmCurrent}>继续确认当前候选</Button>
        <Button variant="outline" disabled={locked||!confirmable(current)||current.selected} onClick={()=>select(current,true)}>{current.selected?"已加入批量确认":"加入批量确认"}</Button>
        <p className="text-sm text-muted-foreground">继续确认仅包含当前候选，其他勾选保持不变。</p>
      </div>}
      {current&&current.status!=="done"&&<footer className="product-review-object-actions">
        <Button variant="outline" disabled={locked||current.status==="deferred"||current.members.length>200||!current.evidence?.length||!current.name.trim()} onClick={()=>{if(!hasReviewWork(current)||window.confirm("仅登记资源将放弃当前发行、曲目对应及未确认编辑草稿。是否继续？"))update(current.id,r=>resetReview(r,"resource"));}}>仅登记原始资源</Button>
        <Button variant="outline" disabled={locked} onClick={()=>update(current.id,r=>toggleDeferred(r))}>{current.status==="deferred"?"恢复审核":"稍后整理"}</Button>
      </footer>}
    </section>
    {error&&<p role="alert" className="product-review-warning">{error}</p>}
    <footer className="product-review-batch">
      <div className="product-review-actions"><Button variant="outline" disabled={locked} onClick={onBack}>返回选择范围</Button><span>已选择 <strong>{selected.length}</strong> 项{outside?"（含 "+outside+" 个筛选外项目）":""}</span></div>
      {conflicts.length>0&&<div role="alert" className="product-review-warning"><strong>批次目标竞争</strong><p>请选择一份固定音源；另一份可取消选择、清空对应后确认归属或仅登记资源。不会自动更改任何审核。</p><ul className="max-h-32 overflow-auto">{conflicts.map(v=><li key={v}>{v}</li>)}</ul></div>}
      <Button disabled={locked||!selected.length||conflicts.length>0} onClick={confirm}>审核并确认所选</Button>
    </footer>
  </section>;
}
