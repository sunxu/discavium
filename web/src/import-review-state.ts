import type {ImportCoverSelection} from "./import-cover-selection";
import type { FileEntry, TagField, TagNumber } from "./api";
import type { ReviewedArchive } from "./archive-batch";
import type { NewEditionForm } from "./ungrouped-new-release";
import type { CUEEditForm } from "./ungrouped-cue-review";
import type { CUEBlockedFiles } from "./cue-partial-review";

// 容器结构与原始标签存在是独立证据；无标签音频仍参与人工审核。
export const supportedAudio=(format:string)=>["flac","wav","ape"].includes(format);
export const parsedAudio=(file:FileEntry)=>supportedAudio(file.format)&&file.parse_state==="metadata_parsed";
export type CandidateCUESummary={state:string;source:{location_id:number;original_file_id:number;version_id:number};title?:string;artist?:string;declared_tracks?:number;encoding?:string;reference_states?:string[]};
export type CandidateSuggestion={name:string;artist?:string;storage_id:number;directory:string;members:FileEntry[];reasons:string[];cue?:CandidateCUESummary};
export type ReviewEvidence={sample_rate?:number;total_samples?:number;file:FileEntry;fields:Record<string,TagField>|null;disc:TagNumber;track:TagNumber;duplicate_position:boolean;tag_state:string};
export type ReviewTab="basic"|"members"|"edition"|"tracks";
export type ReviewStatus="review"|"ready"|"resource"|"deferred"|"done";
export type ReviewChoice=Pick<ReviewedArchive,"local_match"|"new_release"|"musicbrainz"|"cue"|"cover">;
// Local-only draft exclusions are never serialized into the production request.
export type LocalReviewDraft=NonNullable<ReviewChoice["local_match"]>&{unassociated?:ReviewedArchive["sources"]};
export type ReviewDisplay={fields:[string,string][];tracks:{source:string;target:string;selected:boolean;evidence?:string;operation?:string;targetSummary?:string;reasonSummary?:string}[]};
export type ReviewRow={id:string;name:string;nameEdited?:boolean;coverDraft?:{scope:string;selection:ImportCoverSelection};directory:string;members:FileEntry[];excluded:FileEntry[];reasons:string[];candidateArtist?:string;cueSummary?:CandidateCUESummary;tab:ReviewTab;status:ReviewStatus;selected:boolean;evidence?:ReviewEvidence[];choice?:ReviewChoice;editLocal?:LocalReviewDraft;editMusicBrainz?:NonNullable<ReviewChoice["musicbrainz"]>;editCUE?:NonNullable<ReviewChoice["cue"]>;editNew?:NonNullable<ReviewChoice["new_release"]>;newForm?:NewEditionForm;cueForm?:CUEEditForm;cueCreditExclusions?:CUECreditExclusions;cueExternalExclusions?:CUEExternalExclusions;cueSourceBlocks?:CUEBlockedFiles[];display?:ReviewDisplay;completion?:{archiveID:number;releaseID?:number;coverage?:string;mappedTracks:number;reviewedTracks?:number;targetTracks?:number;targetDiscTracks?:number;targetDiscNumber?:number;holding:string;links:{source:string;trackID:number;linkID:number}[]};targetLabel?:string;rejection?:{reason:string;targetLabel?:string;display?:ReviewDisplay};revision:number};
// 登记目录根的相对路径为 "." 的业务语义不变；仅转换面向用户的摘要。
export const memberDirectories=(r:Pick<ReviewRow,"members">)=>[...new Set(r.members.map(f=>f.relative_path.includes("/")?f.relative_path.slice(0,f.relative_path.lastIndexOf("/")):"."))].sort();
export const locationSummary=(r:Pick<ReviewRow,"members"|"directory">)=>{
  const directories=memberDirectories(r);
  return (directories.length?directories:[r.directory]).map(dir=>dir==="."?"登记目录根":dir).join("；");
};
export const sourceKey=(f:FileEntry)=>[f.location_id,f.original_file_id,f.version_id].join(":");
export const memberKey=(files:FileEntry[])=>JSON.stringify(files.map(sourceKey));
// 阻断按 CUE 的固定来源身份保存。合并候选不能覆盖另一份 CUE 的待核查记录。
export const cueBlockKey=(source:CUEBlockedFiles["cue"])=>[source.location_id,source.original_file_id,source.version_id].join(":");
export function mergeCUEBlocks(...groups:(CUEBlockedFiles[]|undefined)[]):CUEBlockedFiles[]{
  const byCue=new Map<string,CUEBlockedFiles>();
  for(const block of groups.flatMap(v=>v??[])){
    const key=cueBlockKey(block.cue),prior=byCue.get(key);
    if(!prior){byCue.set(key,block);continue;}
    if(prior.cueSHA256!==block.cueSHA256)throw Error("同一 CUE 的待核查内容版本不一致，请分别重新核查");
    const byIndex=new Map(prior.bindings.map(v=>[v.index,v]));
    for(const binding of block.bindings){
      const old=byIndex.get(binding.index);
      if(old&&old.source&&binding.source&&cueBlockKey(old.source)!==cueBlockKey(binding.source))throw Error("同一 CUE 的待核查 FILE 绑定不一致，请分别重新核查");
      byIndex.set(binding.index,old&&(!old.source||!binding.source)?{index:binding.index}:binding);
    }
    byCue.set(key,{...prior,bindings:[...byIndex.values()].sort((a,b)=>a.index-b.index)});
  }
  return [...byCue.values()];
}
export function replaceCUEBlock(blocks:CUEBlockedFiles[],cue:CUEBlockedFiles["cue"],next:CUEBlockedFiles|undefined):CUEBlockedFiles[]{
  const key=cueBlockKey(cue);
  if(next&&cueBlockKey(next.cue)!==key)throw Error("不能跨 CUE 解除来源阻断");
  return [...blocks.filter(b=>b.cue.original_file_id!==cue.original_file_id),...(next?[next]:[])];
}

export function validImportCoverSelection(v:ImportCoverSelection,members:FileEntry[]):boolean {
  return /^[0-9a-f]{64}$/.test(v.expected_sha256)&&members.some(s=>s.location_id===v.source.location_id&&s.original_file_id===v.source.original_file_id&&s.version_id===v.source.version_id)&&((v.kind==="directory"&&v.picture_index===undefined)||(v.kind==="embedded"&&Number.isSafeInteger(v.picture_index)&&v.picture_index!>=0));
}
export const confirmable=(r:ReviewRow)=>!!r.evidence?.length&&!!r.name.trim()&&r.members.length<=200&&new Set(r.members.map(f=>f.original_file_id)).size===r.members.length&&memberKey(r.evidence.map(v=>v.file))===memberKey(r.members)&&(r.status==="ready"?!!r.choice&&(!r.choice.cue||r.choice.cue.ack===true):r.status==="resource"&&!r.choice);
// 保留已审核选择，但列表、筛选、统计统一以实际提交资格表示当前状态。
export const effectiveReviewStatus=(r:ReviewRow):ReviewStatus=>(r.status==="ready"||r.status==="resource")&&!confirmable(r)?"review":r.status;
export const reviewStatusText=(r:ReviewRow)=>effectiveReviewStatus(r)==="review"&&r.status!=="review"?(new Set(r.members.map(f=>f.original_file_id)).size!==r.members.length?"需解决成员冲突":r.status==="ready"?(r.choice?.cue&&r.choice.cue.ack!==true?"需重新审核 CUE 确认":"需重新核查成员"):"需核查成员"):statusLabel[r.status];
export const statusLabel:Record<ReviewStatus,string>={review:"需审核",ready:"可确认",resource:"仅登记资源",deferred:"稍后整理",done:"已登记"};
export const defaultTab=(reasons:string[]):ReviewTab=>reasons.some(v=>["cue_review_required","manual_members","duplicate_position","grouping_requires_review","optional_tags_require_review","core_tags_require_review"].includes(v))?"members":"edition";
export function createReviewRows(suggestions:CandidateSuggestion[]):ReviewRow[]{
  return suggestions.map((v,i)=>({id:"candidate-"+(i+1),name:v.name,directory:v.directory,members:v.members.slice(),excluded:[],reasons:v.reasons.slice(),candidateArtist:v.artist,cueSummary:v.cue,tab:defaultTab(v.reasons),status:"review",selected:false,revision:0}));
}
export function visibleRows(rows:ReviewRow[],query:string,status:ReviewStatus|"all"){
  const needle=query.trim().normalize("NFKC").toLowerCase();
  return rows.filter(r=>(status==="all"||effectiveReviewStatus(r)===status)&&[r.name,r.directory,...r.members.map(f=>f.relative_path),r.candidateArtist??"",r.cueSummary?.title??"",r.cueSummary?.artist??"",...(r.evidence??[]).flatMap(v=>v.fields?.ALBUMARTIST?.values??[])].join(" ").normalize("NFKC").toLowerCase().includes(needle));
}
export const visibleFocus=(rows:ReviewRow[],id:string|undefined)=>rows.find(v=>v.id===id)?.id??rows[0]?.id;
export function changeMembers(row:ReviewRow,members:FileEntry[],excluded=row.excluded):ReviewRow{
  if(row.status==="done")throw Error("已登记候选不可修改");
  const all=[...members,...excluded];
  if(members.length>5000||(members.length>200&&members.length>=row.members.length)||new Set(all.map(v=>v.location_id)).size!==all.length)throw Error("候选成员重复或超限；超限草稿只能继续缩小");
  const fallback=row.directory==="."?"未命名档案":row.directory.split("/").pop()??"未命名档案";
  const name=row.nameEdited?row.name:fallback;
  return {...row,coverDraft:undefined,rejection:undefined,name,members,excluded,reasons:["manual_members","members_need_evidence"],revision:row.revision+1,candidateArtist:undefined,cueSummary:undefined,evidence:undefined,choice:undefined,editLocal:undefined,editMusicBrainz:undefined,editCUE:undefined,editNew:undefined,newForm:undefined,cueForm:undefined,cueCreditExclusions:undefined,cueExternalExclusions:undefined,display:undefined,targetLabel:undefined,status:"review",selected:false,tab:"members"};
}
export function acceptEvidence(row:ReviewRow,revision:number,evidence:ReviewEvidence[]):ReviewRow{
  if(row.revision!==revision||row.status==="done")return row;
  if(memberKey(evidence.map(v=>v.file))!==memberKey(row.members))throw Error("审核回执与当前成员不一致");
  const albums=[...new Set(evidence.flatMap(v=>v.fields?.ALBUM?.values??[]).map(v=>v.trim().normalize("NFC")).filter(Boolean))];
  const artists=[...new Set(evidence.flatMap(v=>v.fields?.ALBUMARTIST?.values??[]).map(v=>v.trim().normalize("NFC")).filter(Boolean))];
  const manual=row.reasons.includes("manual_members");
  const reasons=manual?["manual_members"]:row.reasons.slice();
  const add=(v:string)=>{if(!reasons.includes(v))reasons.push(v);};
  if(manual){
    const audio=evidence.filter(v=>supportedAudio(v.file.format));
    if(new Set(row.members.map(f=>f.original_file_id)).size!==row.members.length)add("duplicate_identity");
    if(row.members.some(f=>f.observation_state!=="observed_unverified"))add("observation_requires_review");
    if(row.members.some(f=>/\.cue$/i.test(f.relative_path)))add("cue_review_required");
    if(audio.some(v=>v.duplicate_position)){add("duplicate_position");add("grouping_requires_review");}
    if(audio.some(v=>v.disc.number==null||v.track.number==null))add("position_unknown");
    if(audio.some(v=>!parsedAudio(v.file)||v.tag_state!=="parsed"))add("unresolved_metadata");
    if(audio.some(v=>v.fields?.ALBUM?.state!=="single"||v.fields?.ALBUMARTIST?.state!=="single")||albums.length>1||artists.length>1)add("core_tags_require_review");
    if(albums.length>1||artists.length>1)add("grouping_requires_review");
    for(const key of ["DATE","LABEL","CATALOGNUMBER"]){
      const values=new Set(audio.flatMap(v=>v.fields?.[key]?.values??[]));
      if(values.size>1||values.size===1&&audio.some(v=>!v.fields?.[key]?.values.length))add("optional_tags_require_review");
    }
    if(row.members.length>200)add("member_budget_requires_review");
  }
  const suggested=albums.length===1?albums[0]:row.cueSummary?.title;
  if(albums.length===1)add("directory_and_tags");
  return {...row,evidence,name:!row.nameEdited&&row.cueSummary?.title&&row.cueSummary.state==="title_conflict"&&row.members.filter(f=>supportedAudio(f.format)).length===1?row.cueSummary.title:!row.nameEdited&&albums.length===1?albums[0]:!row.nameEdited&&manual&&suggested?suggested:row.name,candidateArtist:artists.length?artists.join("；"):manual?undefined:row.candidateArtist,reasons};
}
// Cover choice is a draft scoped to actual target evidence and exact members.
export function reviewCoverScope(row:ReviewRow,choice?:ReviewChoice):string|undefined{
  const c=choice??row.choice??{local_match:row.editLocal,musicbrainz:row.editMusicBrainz,cue:row.editCUE,new_release:row.editNew};
  const target=c.cue?(c.cue.external?["cue-external",c.cue.token,c.cue.external.release_mbid,c.cue.external.evidence_key,c.cue.external.review_key,c.cue.external.medium_position]:["cue",c.cue.token,c.cue.plan.target_disc_id??0]):c.musicbrainz?["external",c.musicbrainz.release_mbid,c.musicbrainz.evidence_key,c.musicbrainz.review_key]:c.local_match?["local",c.local_match.release_id,c.local_match.review_key]:!choice&&!row.choice&&row.newForm?.title.trim()?["new",row.newForm.title.trim()]:c.new_release?["new",c.new_release.release.title.trim()]:undefined;
  return target?JSON.stringify([row.id,row.revision,memberKey(row.members),target]):undefined;
}
export function reconcileReviewCover(row:ReviewRow):ReviewRow{
  return row.coverDraft&&row.coverDraft.scope!==reviewCoverScope(row)?{...row,coverDraft:undefined}:row;
}
export function chooseReviewCover(row:ReviewRow,scope:string,selection:ImportCoverSelection|undefined):ReviewRow{
  if(row.status==="done"||row.status==="resource"||row.status==="deferred"||reviewCoverScope(row)!==scope||selection&&!validImportCoverSelection(selection,row.members))return row;
  return {...row,coverDraft:selection?{scope,selection}:undefined,...(row.status==="ready"&&row.choice?{choice:{...row.choice,cover:selection}}:{})};
}
export function acceptCUEInspection(row:ReviewRow,revision:number,value:CandidateCUESummary|undefined):ReviewRow{
  if(row.revision!==revision||row.status==="done"||value&&!row.members.some(f=>f.location_id===value.source.location_id&&f.original_file_id===value.source.original_file_id&&f.version_id===value.source.version_id))return row;
  const fallback=row.directory==="."?"未命名档案":row.directory.split("/").pop()??"未命名档案";
  const audio=(row.evidence??[]).filter(v=>supportedAudio(v.file.format));
  const standalone=audio.length>=2&&audio.every(v=>parsedAudio(v.file)&&v.disc.number!=null&&v.track.number!=null&&!v.duplicate_position&&v.file.observation_state==="observed_unverified");
  const albums=[...new Set(audio.flatMap(v=>v.fields?.ALBUM?.values??[]).map(v=>v.trim().normalize("NFC")).filter(Boolean))];
  const title=value?.title?.trim();
  const uniqueCUE=row.members.filter(f=>/\.cue$/i.test(f.relative_path)).length===1;
  const canSuggest=!!title&&uniqueCUE&&!standalone&&(value?.state==="parsed"||value?.state==="title_conflict");
  const conflict=!!title&&albums.some(a=>a!==title.normalize("NFC"));
  const cueSummary=value?{...value,state:conflict&&value.state==="parsed"?"title_conflict":value.state}:undefined;
  const priorName=row.cueSummary?.title===row.name;
  return {...row,cueSummary,name:row.nameEdited?row.name:canSuggest?title!:priorName?(albums.length===1?albums[0]:fallback):row.name};
}
export function approveChoice(row:ReviewRow,choice:ReviewChoice|undefined,label?:string,display?:ReviewDisplay,externalExclusions?:number[]):ReviewRow{
  if(row.status==="done"||row.status==="deferred")return row;
  const count=choice?[choice.local_match,choice.new_release,choice.musicbrainz,choice.cue].filter(Boolean).length:0;
  if(count>1)throw Error("同一候选只能采用一种发行确认方式");
  const ready=!!row.evidence?.length&&memberKey(row.evidence.map(v=>v.file))===memberKey(row.members)&&count===1&&(!choice?.cue||choice.cue.ack===true);
  const cover=ready&&choice&&row.coverDraft&&row.coverDraft.scope===reviewCoverScope(row,choice)&&validImportCoverSelection(row.coverDraft.selection,row.members)?row.coverDraft.selection:undefined;
  if(ready&&choice&&cover)choice={...choice,cover};
  return {...row,rejection:ready?undefined:row.rejection,choice:ready?choice:undefined,editLocal:ready?undefined:row.editLocal,editMusicBrainz:ready?undefined:row.editMusicBrainz,editCUE:ready?undefined:row.editCUE,editNew:ready?undefined:row.editNew,newForm:ready?undefined:row.newForm,cueForm:ready?undefined:row.cueForm,cueCreditExclusions:ready?(choice?.cue&&row.cueForm?.token===choice.cue.token?cueCreditExclusions(choice.cue.token,row.cueForm.credits,row.cueForm.newArtists??{}):choice?.cue&&row.cueCreditExclusions?.token===choice.cue.token?row.cueCreditExclusions:undefined):row.cueCreditExclusions,cueExternalExclusions:ready?captureCUEExternalExclusions(choice?.cue,externalExclusions??[]):row.cueExternalExclusions,display:ready?display:undefined,targetLabel:ready?label:undefined,status:ready?"ready":"review",selected:ready&&confirmable({...row,status:"ready",choice})?row.selected:false};
}
// 外部取消审核必须使旧编辑器及异步回调失效，但不丢弃同一固定成员的只读证据。
export function resetReview(row:ReviewRow,status:"review"|"resource"|"deferred"):ReviewRow{
  if(row.status==="done")return row;
  return {...row,coverDraft:undefined,rejection:undefined,status,choice:undefined,editLocal:undefined,editMusicBrainz:undefined,editCUE:undefined,editNew:undefined,newForm:undefined,cueForm:undefined,cueCreditExclusions:undefined,cueExternalExclusions:undefined,display:undefined,targetLabel:undefined,selected:false,revision:row.revision+1,tab:status==="review"?defaultTab(row.reasons):row.tab};
}
// 明确进入本地修改模式：保留旧目标及逐项选择作为待复核草稿，不能直接提交。
export function reopenLocalReview(row:ReviewRow):ReviewRow{
  if(row.status!=="ready"||!row.choice?.local_match)return row;
  return {...resetReview(row,"review"),editLocal:row.choice.local_match,tab:"tracks"};
}
// 外部修改保留原精确发行、来源及对应；必须重新取得匹配证据，不能直接提交。
export function reopenMusicBrainzReview(row:ReviewRow):ReviewRow{
  if(row.status!=="ready"||!row.choice?.musicbrainz)return row;
  return {...resetReview(row,"review"),editMusicBrainz:row.choice.musicbrainz,tab:"tracks"};
}
export function reopenCUEReview(row:ReviewRow):ReviewRow{
  if(row.status!=="ready"||!row.choice?.cue)return row;
  return {...resetReview(row,"review"),editCUE:row.choice.cue,cueCreditExclusions:row.cueCreditExclusions?.token===row.choice.cue.token?row.cueCreditExclusions:undefined,cueExternalExclusions:row.cueExternalExclusions?.scope===cueExternalExclusionScope(row.choice.cue)?row.cueExternalExclusions:undefined,tab:"tracks"};
}
// 新发行没有外部身份；重读当前原始证据，保留明确录入及固定范围供重新审核。
export function reopenNewReview(row:ReviewRow):ReviewRow{
  if(row.status!=="ready"||!row.choice?.new_release)return row;
  return {...resetReview(row,"review"),evidence:undefined,editNew:row.choice.new_release,tab:"tracks"};
}
// 暂缓不是放弃：撤销提交资格，但保留待重新核验的审核草稿。
export function toggleDeferred(row:ReviewRow):ReviewRow{
  if(row.status==="done")return row;
  if(row.status==="deferred")return {...row,status:"review",selected:false,revision:row.revision+1,tab:row.editLocal||row.editMusicBrainz||row.editCUE||row.editNew||row.newForm?"tracks":row.cueForm?"members":row.tab};
  const pending=row.choice?.local_match?reopenLocalReview(row):row.choice?.musicbrainz?reopenMusicBrainzReview(row):row.choice?.cue?reopenCUEReview(row):row.choice?.new_release?reopenNewReview(row):row;
  return {...pending,status:"deferred",selected:false,revision:pending.revision+1};
}
// 明确拒绝只撤销提交资格；固定请求不能重放为新请求，保留旧审核供重新核验。
export function reopenRejectedReview(row:ReviewRow,choice:ReviewChoice,reason:string,label?:string):ReviewRow{
  const frozen={...row,choice,status:"ready" as const};
  const pending=choice.local_match?reopenLocalReview(frozen):choice.musicbrainz?reopenMusicBrainzReview(frozen):choice.cue?reopenCUEReview(frozen):choice.new_release?reopenNewReview(frozen):resetReview(row,"review");
  return {...pending,evidence:undefined,selected:false,rejection:{reason,targetLabel:label??row.targetLabel,display:row.display}};
}
export function selectRows(rows:ReviewRow[],ids:Set<string>,selected:boolean):ReviewRow[]{
  return rows.map(r=>ids.has(r.id)?{...r,selected:selected&&confirmable(r)}:r);
}
// 批次内已知的目标竞争必须在写入之前解决；服务端仍独立保护活动音源。
export function batchTargetConflicts(rows:ReviewRow[]):string[]{
  const owners=new Map<string,ReviewRow>(), messages=new Set<string>();
  for(const r of rows.filter(r=>r.selected&&r.status==="ready")){
    const c=r.choice, keys:string[]=[];
    for(const m of [...(c?.local_match?.mappings??[]),...(c?.cue?.mappings??[])])keys.push("本地目标曲目 #"+m.track_id);
    if(c?.cue?.plan.target_disc_id)for(const a of c.cue.registration?.additions??[])if(a.number!=null)keys.push("目标碟 #"+c.cue.plan.target_disc_id+" 新增轨位 "+a.number);
    const ext=c?.musicbrainz??c?.cue?.external;
    // 外部路径均创建尚未登记的发行身份，第二次创建即使没有固定音源也会冲突。
    if(ext)keys.push("外部发行 "+ext.release_mbid);
    for(const k of new Set(keys)){
      const first=owners.get(k);
      if(first&&first.id!==r.id)messages.add(first.name+"（"+first.directory+"）与 "+r.name+"（"+r.directory+"）："+k+" 竞争");
      else owners.set(k,r);
    }
  }
  return [...messages];
}
// 新发行的摘要直接来自明确审核的录入及固定来源，不从标签或候选推测采用事实。
export function reviewedDisplay(row:ReviewRow):ReviewDisplay|undefined{
  const draft=row.choice?.new_release;
  if(!draft)return row.display;
  const credits=(items:typeof draft.credits,refs:typeof draft.new_artist_credits)=>items.map((c,i)=>{const ref=refs?.find(r=>r.position===i+1);return c.credited_name+(ref?"（待新建 "+ref.name+" · 本次身份 "+ref.key+"）":"（已有身份 #"+c.artist_id+"）")+(c.role?"（"+c.role+"）":"")+c.join_phrase;}).join("")||"未录入署名";
  const fixed=new Set(draft.fixed_sources.map(cueBlockKey));
  const members=new Map(row.members.map(f=>[sourceKey(f),f.relative_path]));
  return {fields:[["发行名称",draft.release.title],["日期",draft.release.release_date??"未知"],["厂牌",draft.release.label??"未知"],["目录号",draft.release.catalog_number??"未知"],["版本",draft.release.edition??"未知"],["发行署名",credits(draft.credits,draft.new_artist_credits)]],tracks:draft.discs.flatMap(d=>d.tracks.map(t=>{
    const key=cueBlockKey(t.source),selected=fixed.has(key);
    return {source:members.get(key)??"来源 #"+t.source.location_id,target:"碟 "+(d.disc.number??d.disc.raw_number??"未知")+" / 轨 "+(t.track.number??t.track.raw_number??"未知")+" · "+(t.track.title??"未知"),selected,operation:selected?"明确新增并关联":"新增曲目，保持未关联",evidence:"明确录入目标曲目 · "+credits(t.credits,t.new_artist_credits)};
  }))};
}
export const hasReviewWork=(r:ReviewRow)=>!!(r.choice||r.editLocal||r.editMusicBrainz||r.editCUE||r.editNew||r.newForm||r.cueForm||r.display);
export function freezeSelection(rows:ReviewRow[]):{rowID:string;payload:ReviewedArchive;paths:string[];targetLabel?:string;display?:ReviewDisplay}[]{
  const selected=rows.filter(r=>r.selected);
  if(!selected.length)throw Error("请选择已审核候选");
  const conflicts=batchTargetConflicts(rows);
  if(conflicts.length)throw Error("批次目标竞争，请取消其中一项选择或调整对应："+conflicts.join("；"));
  const seen=new Set<number>();
  if(selected.length>100)throw Error("单次最多确认 100 项");
  return selected.map(r=>{
    if(!confirmable(r))throw Error("候选尚未具备确认条件");
    if(r.choice?.cover&&!validImportCoverSelection(r.choice.cover,r.members))throw Error("封面来源已失效，请重新选择");
    for(const f of r.members){
      if(seen.has(f.original_file_id))throw Error("所选候选包含重复原始文件，请调整成员");
      seen.add(f.original_file_id);
    }
    if(seen.size>5000)throw Error("单次最多确认 5000 个成员");
    const payload:ReviewedArchive={request_key:crypto.randomUUID(),name:r.name.trim(),sources:r.members.map(({location_id,original_file_id,version_id})=>({location_id,original_file_id,version_id})),...(r.status==="ready"?r.choice:{})};
    const blocks=(r.cueSourceBlocks??[]).filter(b=>r.members.some(f=>f.original_file_id===b.cue.original_file_id));
    if(blocks.some(b=>!r.members.some(f=>sourceKey(f)===cueBlockKey(b.cue))))throw Error("CUE 固定身份已变化，请重新核查 FILE 后登记");
    if(blocks.length)payload.cue_rebind_requirements=blocks.map(b=>({cue:b.cue,cue_sha256:b.cueSHA256,files:b.bindings.map(v=>v.index).sort((a,b)=>a-b)}));
    const display=r.status==="ready"&&r.choice?reviewedDisplay(r):undefined;
    return {rowID:r.id,payload,paths:r.members.map(f=>"#"+f.storage_id+"/"+f.relative_path),targetLabel:r.targetLabel,...(display?{display:structuredClone(display)}:{})};
  });
}

// 当前候选确认仅冻结明确范围，不修改批量勾选或绕过原冻结校验。
export function freezeCurrentSelection(rows:ReviewRow[],id:string):ReturnType<typeof freezeSelection>{
  if(!rows.some(r=>r.id===id&&r.status==="ready"&&r.choice?.cue&&confirmable(r)))throw Error("当前 CUE 候选尚未具备确认条件");
  return freezeSelection(rows.map(r=>({...r,selected:r.id===id})));
}

export function mergeRows(rows:ReviewRow[],targetID:string,sourceID:string):ReviewRow[]{
  const target=rows.find(r=>r.id===targetID),source=rows.find(r=>r.id===sourceID);
  if(!target||!source||target===source||target.status==="done"||source.status==="done")throw Error("请选择两个未登记候选");
  const merged=changeMembers({...target,cueSourceBlocks:mergeCUEBlocks(target.cueSourceBlocks,source.cueSourceBlocks)},[...target.members,...source.members],[...target.excluded,...source.excluded]);
  return rows.filter(r=>r.id!==sourceID).map(r=>r.id===targetID?merged:r);
}
// 明确补充 FILE 来源，只移动一项实际登记版本；涉及的旧审核全部失效。
export function addReviewedMember(rows:ReviewRow[],targetID:string,revision:number,file:FileEntry):ReviewRow[]{
  const target=rows.find(r=>r.id===targetID);
  if(!target||target.revision!==revision||target.status==="done"||target.status==="deferred")throw Error("当前候选已变化，请重新审核");
  if(target.members.some(v=>v.location_id===file.location_id))throw Error("当前候选已包含该原始文件");
  if(rows.some(r=>r.excluded.some(v=>v.location_id===file.location_id)))throw Error("该成员已明确排除，请先恢复");
  const owners=rows.filter(r=>r.members.some(v=>v.location_id===file.location_id));
  if(owners.length>1||owners.some(r=>r.status==="done"||r.status==="deferred"||!r.members.some(v=>sourceKey(v)===sourceKey(file))))throw Error("该文件的候选归属或登记版本需重新核查");
  // 被移走的是 CUE 本身时，随固定身份迁移阻断；仅移动音源不解除 CUE 的阻断。
  const moved=owners.flatMap(r=>(r.cueSourceBlocks??[]).filter(b=>cueBlockKey(b.cue)===sourceKey(file)));
  const next=changeMembers({...target,cueSourceBlocks:mergeCUEBlocks(target.cueSourceBlocks,moved)},[...target.members,file]);
  return rows.flatMap(r=>{
    if(r.id===targetID)return [next];
    if(!owners.includes(r))return [r];
    const remaining=r.members.filter(v=>v.location_id!==file.location_id);
    return remaining.length||r.excluded.length?[changeMembers({...r,cueSourceBlocks:r.cueSourceBlocks?.filter(b=>cueBlockKey(b.cue)!==sourceKey(file))},remaining)]:[];
  });
}
export function splitRow(rows:ReviewRow[],id:string,ids:Set<number>,newID:string,name:string):ReviewRow[]{
  const row=rows.find(r=>r.id===id);
  if(!row||row.status==="done"||!name.trim()||rows.some(r=>r.id===newID))throw Error("不能拆分当前候选");
  const selected=row.members.filter(f=>ids.has(f.location_id));
  if(!selected.length||selected.length>=row.members.length||selected.length!==ids.size)throw Error("请选择当前候选的一部分成员");
  const movedKeys=new Set(selected.map(sourceKey));
  const original=changeMembers({...row,cueSourceBlocks:row.cueSourceBlocks?.filter(b=>!movedKeys.has(cueBlockKey(b.cue)))},row.members.filter(f=>!ids.has(f.location_id)));
  const split=changeMembers({...row,id:newID,name:name.trim(),nameEdited:true,excluded:[],reasons:["manual_members"],cueSourceBlocks:row.cueSourceBlocks?.filter(b=>movedKeys.has(cueBlockKey(b.cue)))},selected,[]);
  return rows.flatMap(r=>r.id===id?[original,split]:[r]);
}

// 仅采用同一原始文字、当前有效且尚未明确决定的曲目。
export type CUECreditCandidate={track_number:number;value:string};
export type CUECreditDraft={key:number;name:string};
export type CUECreditIdentity={id:string;draft?:never}|{id:"";draft:CUECreditDraft};
export type CUECreditExclusions={token:string;numbers:number[]};
const decided=(n:number,credits:Record<number,string>,drafts:Record<number,CUECreditDraft>)=>Object.prototype.hasOwnProperty.call(credits,n)||!!drafts[n];

export function cueCreditGroups(candidates:CUECreditCandidate[],credits:Record<number,string>,drafts:Record<number,CUECreditDraft>){
  const groups=new Map<string,number[]>();
  for(const c of candidates)if(c.track_number>0){
    const numbers=groups.get(c.value)??[];
    if(!numbers.includes(c.track_number))numbers.push(c.track_number);
    groups.set(c.value,numbers);
  }
  return [...groups].map(([value,numbers])=>({value,numbers,available:numbers.filter(n=>!decided(n,credits,drafts))}));
}
export function applyCUECreditBatch(candidates:CUECreditCandidate[],credits:Record<number,string>,drafts:Record<number,CUECreditDraft>,value:string,numbers:number[],identity:CUECreditIdentity){
  if(identity.draft?(!Number.isSafeInteger(identity.draft.key)||identity.draft.key<=0||!identity.draft.name.trim()):(!Number.isSafeInteger(Number(identity.id))||Number(identity.id)<=0))return {credits,drafts,applied:[] as number[]};
  const scope=new Set(numbers);
  const applied=(cueCreditGroups(candidates,credits,drafts).find(g=>g.value===value)?.available??[]).filter(n=>scope.has(n));
  if(!applied.length)return {credits,drafts,applied};
  const nextCredits={...credits},nextDrafts={...drafts};
  for(const n of applied){
    nextCredits[n]=identity.id;
    if(identity.draft)nextDrafts[n]=identity.draft;
  }
  return {credits:nextCredits,drafts:nextDrafts,applied};
}
// 空字符串是明确排除或撤销的标记；新身份另有草案。
export function cueCreditExclusions(token:string,credits:Record<number,string>,drafts:Record<number,CUECreditDraft>){
  return {token,numbers:Object.keys(credits).map(Number).filter(n=>Number.isSafeInteger(n)&&n>0&&credits[n]===""&&!drafts[n])};
}
export function restoreCUECreditExclusions(candidates:CUECreditCandidate[],credits:Record<number,string>,drafts:Record<number,CUECreditDraft>,token:string,saved?:CUECreditExclusions){
  if(saved?.token!==token)return credits;
  const next={...credits};
  for(const n of saved.numbers)if(n>0&&candidates.some(c=>c.track_number===n)&&!decided(n,credits,drafts))next[n]="";
  return next;
}

// 完整采样的主动排除只是工作区意图，不能借用局部 FILE 专属 unassociated 请求字段。
// 仅在同一采样、发行、资料、外部预览及目标碟均重验成功后恢复，不恢复任何提交资格。
export type CUEExternalExclusions={scope:string;numbers:number[]};
function cueExternalExclusionScope(cue:ReviewChoice["cue"]):string|undefined{
  const ext=cue?.external;
  return cue?.token&&ext?.release_mbid&&ext.evidence_key&&ext.review_key&&ext.medium_position>0?JSON.stringify([cue.token,ext.release_mbid,ext.evidence_key,ext.review_key,ext.medium_position]):undefined;
}
export function captureCUEExternalExclusions(cue:ReviewChoice["cue"],numbers:number[]):CUEExternalExclusions|undefined{
  const scope=cueExternalExclusionScope(cue);
  if(!scope)return undefined;
  const selected=new Set(cue!.external!.mappings.map(m=>m.number));
  const excluded=[...new Set(numbers)].filter(n=>Number.isSafeInteger(n)&&n>0&&!selected.has(n)).sort((a,b)=>a-b);
  return excluded.length?{scope,numbers:excluded}:undefined;
}
export function restoreCUEExternalExclusions(cue:ReviewChoice["cue"],choices:Record<number,string>,numbers:number[],saved?:CUEExternalExclusions){
  if(!saved||!Array.isArray(saved.numbers)||saved.scope!==cueExternalExclusionScope(cue))return choices;
  const next={...choices},selected=new Set(cue?.external?.mappings.map(m=>m.number));
  for(const n of saved.numbers)if(Number.isSafeInteger(n)&&n>0&&numbers.filter(v=>v===n).length===1&&!selected.has(n)&&!Object.hasOwn(next,n))next[n]="";
  return next;
}
