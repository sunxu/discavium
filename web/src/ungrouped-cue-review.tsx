import { EditionSelectionPanel } from "./musicbrainz-edition-selection-panel";
import { editionSummary, reviewedEditionFields, retainEditionSelection } from "./musicbrainz-edition-selection";
import type { ReviewDisplay } from "./import-review-state";
import { mergeCUEBlocks, replaceCUEBlock } from "./import-review-state";
import { useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { CUETrackWorkspace, visibleCUEWorkspaceRows } from "./cue-track-workspace";
import type { CUEWorkspaceRow } from "./cue-track-workspace";
import type { CandidateCUESummary } from "./import-review-state";
import { api } from "./api";
import type { Disc, FileEntry, Release, Track } from "./api";
import type { ArchiveSource, ReviewedUngroupedCUE, UngroupedCUEPlanRequest } from "./archive-batch";
import { cueEncodings, registrationState, sampleDuration, strongMappings } from "./cue-review";
import type { Inspection, Target, PreviewTrack, Span, RegistrationTrack, CUEInitialField, CUEPerformerCandidate, RegistrationInput } from "./cue-review";
import { Field, Status, Table } from "./common";
import { CUEEditionComparison } from "./cue-edition-comparison";
import { Button, Input } from "./ui";
import { NamedPicker } from "./named-picker";
import { applyCUECreditBatch, cueCreditGroups, restoreCUECreditExclusions, restoreCUEExternalExclusions } from "./import-review-state";
import type { CUECreditDraft, CUECreditExclusions, CUECreditIdentity, CUEExternalExclusions } from "./import-review-state";
import { MusicBrainzQuery, externalEditionLabel } from "./musicbrainz-query";
import { cueQueryDefaults, resolveCUEQuery } from "./cue-external-query";
import type { CUEQueryDraft } from "./cue-external-query";
import { externalStrongMappings, externalStrongSelection, externalManualCandidates } from "./cue-external-suggestions";
import type { UngroupedCUEMBPreview, UngroupedCUEMBRow } from "./musicbrainz-query";
import { reconcileCUEChoices, selectCUETrack, reviewCUETrack, cueApprovedMappings, restoreCUEChoices, unresolvedCUESelections, revokeCUEChoices } from "./cue-track-review-state";
import type { CUETrackChoices, CUETrackEvidence } from "./cue-track-review-state";
import { sourceFingerprint, externalFingerprint, localTargetLabel, externalTargetLabel, revokeExternalFileReviews, localCandidateReason, sourceDependencies, reconcileCUEFileBinding } from "./cue-review-operation";
import type { CUEOperation } from "./cue-review-operation";
import { checkedPartialFiles, verifyPartialPlan, partialDisposition, blockedFiles, retainBlockedFiles, explicitlyRebindFile, inspectedCUEBlock } from "./cue-partial-review";
import type { CUEAvailability, CUEBlockedFiles } from "./cue-partial-review";

type Candidate={source:ArchiveSource;path:string;match:string;state:string};
type InspectionResult={request:{cue:ArchiveSource;encoding?:string};decoded_encoding:string;cue_sha256:string;document:Inspection["document"];files:{reference:string;state:string;candidates:Candidate[]}[]};
type Plan={request:UngroupedCUEPlanRequest;token:string;decoded_encoding:string;cue_sha256:string;audio_evidence:{path:string;frame_evidence_sha256:string}[];source_formats?:string[];rate:number;bits:number;samples:PreviewTrack[];hidden:Span[]|null;target?:Target;document:Inspection["document"];draft_release?:Release;draft_disc?:Disc;tracks:RegistrationTrack[];initial_fields:CUEInitialField[];initial_credits:CUEPerformerCandidate[]};
const source=(v:FileEntry):ArchiveSource=>({location_id:v.location_id,original_file_id:v.original_file_id,version_id:v.version_id});
const equal=(a:ArchiveSource,b:ArchiveSource)=>a.location_id===b.location_id&&a.original_file_id===b.original_file_id&&a.version_id===b.version_id;
const fieldKey=(v:CUEInitialField)=>v.track_number+":"+v.field;
function externalTargetRow(rows:UngroupedCUEMBRow[],samples:PreviewTrack[],number:number,id?:string){
  if(samples.filter(t=>t.number===number&&t.confirmable&&t.samples>0).length!==1)return undefined;
  const candidates=rows.filter(r=>r.external_track_id&&r.position_state!=="ambiguous"&&(id?r.external_track_id===id:r.cue_number===number&&r.position_state==="position_equal"));
  if(candidates.length!==1||rows.filter(r=>r.external_track_id===candidates[0].external_track_id).length!==1)return undefined;
  return candidates[0];
}
const externalManual=(number:number,row:UngroupedCUEMBRow)=>row.cue_number!==number||row.position_state!=="position_equal";
const externalMapping=(number:number,row:UngroupedCUEMBRow)=>({number,track_mbid:row.external_track_id!,...(externalManual(number,row)?{manual_correspondence:true}:{})});
// 只保存可编辑输入及待核查计划身份，不保存可直接提交的采样证据。
export type CUEEditForm={cueID:string;encoding:string;mode:number;kind:"existing"|"new"|"musicbrainz";query:string;bindings:Record<number,string>;release?:Release;disc?:Disc;token?:string;title:string;date:string;discNumber:string;titles:Record<number,string>;initial:Record<string,boolean>;credits:Record<number,string>;newArtists?:Record<number,{key:number;name:string}>;trackChoices?:CUETrackChoices;choiceScope?:string;coverage?:string;externalChoices?:Record<number,string>;externalReviewed?:Record<number,string>;externalRefreshRequired?:boolean;externalQuery?:CUEQueryDraft;partialOmitted?:number[];blockedFileScopes?:CUEBlockedFiles[]};

function CUECreditBatch({group,drafts,releaseIdentity,locked,onApply}:{group:ReturnType<typeof cueCreditGroups>[number];drafts:CUECreditDraft[];releaseIdentity?:CUECreditIdentity;locked:boolean;onApply:(identity:CUECreditIdentity)=>void}){
  const [id,setID]=useState("");
  const [pickedDraft,setPickedDraft]=useState<CUECreditDraft>();
  const chosen=drafts.find(d=>d===pickedDraft);
  const identity:CUECreditIdentity|undefined=chosen?{id:"",draft:chosen}:id?{id}:undefined;
  const available=group.available.length;
  const identityLabel=(v:CUECreditIdentity)=>v.draft?v.draft.name+"（本次身份 "+v.draft.key+"）":"已有艺术家 #"+v.id;
  return <section aria-label={"批量采用曲目署名："+group.value} className="rounded-md border border-border p-3 space-y-2">
    <h4 className="font-medium">{group.value} · {group.numbers.length} 首原始曲目署名</h4>
    <p className="text-sm">尚未选择：{available} 首{available?"（曲目 "+group.available.join("、")+"）":""}；已有独立选择或明确排除：{group.numbers.length-available} 首，不会覆盖。</p>
    {releaseIdentity&&<Button type="button" variant="outline" disabled={locked||!available} onClick={()=>onApply(releaseIdentity)}>对 {available} 首采用发行署名身份：{identityLabel(releaseIdentity)}</Button>}
    {available>0&&<details><summary>选择其他明确身份并批量采用</summary>
      <NamedPicker path="/artists" kind="艺术家" label={"批量署名 "+group.value+" 的已有身份"} value={id} disabled={locked} clearable onChange={v=>{setID(v);setPickedDraft(undefined);}}/>
      {!!drafts.length&&<Field label={"批量共用新艺术家："+group.value}><select disabled={locked} value={chosen?String(chosen.key):""} onChange={e=>{setPickedDraft(drafts.find(d=>String(d.key)===e.target.value));setID("");}}><option value="">明确选择已有草案</option>{drafts.map(d=><option key={d.key} value={d.key}>{d.name}（本次身份 {d.key}）</option>)}</select></Field>}
      <Button type="button" disabled={locked||!identity||!available} onClick={()=>{if(identity)onApply(identity);}}>对 {available} 首明确采用此身份</Button>
    </details>}
  </section>;
}

export function UngroupedCUEReview({files,disabled,section,resume,form,savedCreditExclusions,savedExternalExclusions,savedSourceBlocks,onEdit,separateMembers=false,onAddMember,onShowTracks,onShowBasic,onShowEdition,onDraft,onInspection,summaryHost,summaryInHostOnly=false}:{files:FileEntry[];disabled:boolean;summaryHost?:HTMLElement|null;summaryInHostOnly?:boolean;resume?:ReviewedUngroupedCUE;form?:CUEEditForm;savedCreditExclusions?:CUECreditExclusions;savedExternalExclusions?:CUEExternalExclusions;savedSourceBlocks?:CUEBlockedFiles[];onEdit:(v:ReviewedUngroupedCUE|undefined,form:CUEEditForm)=>void;section:"basic"|"members"|"edition"|"tracks";separateMembers?:boolean;onAddMember?:(source:ArchiveSource)=>void;onShowTracks:()=>void;onShowBasic?:()=>void;onShowEdition:()=>void;onDraft:(v:ReviewedUngroupedCUE|undefined,label?:string,display?:ReviewDisplay,externalExclusions?:number[])=>void;onInspection?:(v:CandidateCUESummary|undefined)=>void}){
  const cues=files.filter(v=>/\.cue$/i.test(v.relative_path));
  const [cueID,setCueID]=useState(form?.cueID??(resume?String(resume.plan.cue.location_id):cues.length===1?String(cues[0].location_id):""));
  const [encoding,setEncoding]=useState(form?.encoding??resume?.plan.encoding??"");
  const [mode,setMode]=useState(form?.mode??resume?.plan.mode??0);
  const [inspection,setInspection]=useState<InspectionResult>();
  const [bindings,setBindings]=useState<Record<number,string>>(form?.bindings??{});
  const [kind,setKind]=useState<"existing"|"new"|"musicbrainz">(form?.kind??(resume?.external?"musicbrainz":resume?.registration?.new_release?"new":"existing"));
  const [query,setQuery]=useState(form?.query??"");
  const [externalQuery,setExternalQuery]=useState<CUEQueryDraft|undefined>(form?.externalQuery);
  const [release,setRelease]=useState<Release|undefined>(form?.release);
  const [disc,setDisc]=useState<Disc|undefined>(form?.disc);
  const [plan,setPlan]=useState<Plan>();
  const lastVerifiedPlan=useRef<Plan|undefined>(undefined);
  const [trackChoices,setTrackChoices]=useState<CUETrackChoices>(form?.trackChoices??{});
  const [choiceScope,setChoiceScope]=useState(form?.choiceScope??"");
  const [previewRequired,setPreviewRequired]=useState(false);
  const [fileReport,setFileReport]=useState<CUEAvailability>();
  const [partialOmitted,setPartialOmitted]=useState<number[]>(form?.partialOmitted??resume?.unassociated??[]);
  const [sourceBlocks,setSourceBlocks]=useState<CUEBlockedFiles[]>(()=>mergeCUEBlocks(savedSourceBlocks,form?.blockedFileScopes,resume?.plan.excluded_audio?.length?[{cue:resume.plan.cue,cueSHA256:resume.plan.expected_cue_sha256??"",bindings:resume.plan.excluded_audio.map(index=>({index,source:[resume.plan.audio,...(resume.plan.additional_audio??[])][index]}))}]:undefined));
  const partial=!!plan?.request.excluded_audio?.length;
  const mappings=Object.fromEntries(Object.entries(trackChoices).map(([n,v])=>[n,v.target])) as Record<number,number>;
  const [external,setExternal]=useState<UngroupedCUEMBPreview>();
  const [editionFields,setEditionFields]=useState<string[]>([]);
  const [editionNotice,setEditionNotice]=useState("");
  const [medium,setMedium]=useState(0);
  const [externalMappings,setExternalMappings]=useState<Record<number,string>>({});
  const [externalReviewed,setExternalReviewed]=useState<Record<number,string>>({});
  const [externalRefreshRequired,setExternalRefreshRequired]=useState(false);
  const currentExternal=external?.plan_token===plan?.token?external:undefined;
  const compared=currentExternal?.comparisons.find(v=>v.medium_position===medium);
  const [additions,setAdditions]=useState<Record<number,boolean>>({});
  const [titles,setTitles]=useState<Record<number,string>>({});
  const [title,setTitle]=useState(form?.title??"");
  const [date,setDate]=useState(form?.date??"");
  const [discNumber,setDiscNumber]=useState("");
  const [initial,setInitial]=useState<Record<string,boolean>>({});
  const [credits,setCredits]=useState<Record<number,string>>({});
  const [newArtists,setNewArtists]=useState<Record<number,{key:number;name:string}>>({});
  const [ack,setAck]=useState(false);
  const [approved,setApproved]=useState(false);
  const [filter,setFilter]=useState("all");
  const [trackQuery,setTrackQuery]=useState("");
  const [detailTrack,setDetailTrack]=useState<number>();
  const [batchTracks,setBatchTracks]=useState<number[]>([]);
  const inspectorTitle=useRef<HTMLHeadingElement>(null);
  const detailTrigger=useRef<HTMLButtonElement|null>(null);
  const restoreFocus=useRef(false);
  useLayoutEffect(()=>{
    if(detailTrack!==undefined&&section==="tracks")inspectorTitle.current?.focus();
    else if(restoreFocus.current){restoreFocus.current=false;detailTrigger.current?.focus();}
  },[detailTrack,section]);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const [coverage,setCoverage]=useState(form?.coverage??resume?.coverage??"unknown");
  const [resumeNotice,setResumeNotice]=useState("");
  const running=useRef(false);
  const locked=disabled||busy;
  const cue=cues.find(v=>String(v.location_id)===cueID);
  const sourceBlock=cue?sourceBlocks.find(b=>b.cue.original_file_id===cue.original_file_id):undefined;
  const candidates=(f:InspectionResult["files"][number])=>f.candidates.filter(v=>v.match==="exact"&&v.state==="candidate"&&files.some(a=>equal(source(a),v.source)));
  const selected=inspection?.files.map((f,i)=>candidates(f).find(v=>String(v.source.location_id)===bindings[i]))??[];
  const compatible=!!cue&&!!inspection&&selected.length>0&&selected.every(v=>!!v)&&new Set(selected.map(v=>v?.source.original_file_id)).size===selected.length;
  const [dirty,setDirty]=useState(false);
  const sourcesUnique=!!inspection&&compatible&&inspection.files.every(f=>f.state==="exact"&&candidates(f).length===1);
  const strongExternal=plan&&currentExternal&&!previewRequired?externalStrongMappings(plan,currentExternal,medium,sourcesUnique):{};
  const strongSelected=externalStrongSelection(strongExternal,externalMappings,Object.keys(strongExternal).map(Number)).selected;
  const batchStrong=externalStrongSelection(strongExternal,externalMappings,batchTracks);
  function selectStrongBatch(){
    if(locked||previewRequired||running.current)return;
    const additions=batchStrong.available.filter(n=>!Object.hasOwn(externalMappings,n));
    if(!additions.length)return;
    setPartialOmitted(old=>old.filter(n=>!additions.includes(n)));
    setExternalMappings(old=>({...old,...Object.fromEntries(additions.map(n=>[n,strongExternal[n]]))}));
    setExternalReviewed(old=>Object.fromEntries(Object.entries(old).filter(([n])=>!additions.includes(Number(n)))));
    setExternalRefreshRequired(true);changed();
  }
  function reconcileEditionFields(prior:UngroupedCUEMBPreview|undefined,next:UngroupedCUEMBPreview){
    const scope=(v:UngroupedCUEMBPreview)=>({id:v.import.source.id,evidence:v.import.evidence_key,options:v.edition_options??[]});
    const retained=retainEditionSelection(prior?scope(prior):undefined,scope(next),editionFields);
    if(retained.length!==editionFields.length)setEditionNotice("外部发行或资料证据已变化，原资料采用已失效，请重新核查并明确采用。");
    setEditionFields(retained);
  }
  function initializeExternal(value:UngroupedCUEMBPreview,position:number){
    const sameTarget=currentExternal?.import.source.id===value.import.source.id&&position===medium;
    reconcileEditionFields(currentExternal,value);
    const suggestions=sameTarget?externalMappings:plan&&!previewRequired?Object.fromEntries(Object.entries(externalStrongMappings(plan,value,position,sourcesUnique)).filter(([n])=>!partial||!partialOmitted.includes(Number(n)))):{};
    const retained=sameTarget&&plan?Object.fromEntries(Object.entries(externalReviewed).filter(([n,fingerprint])=>{
      const row=externalTargetRow(value.comparisons.find(c=>c.medium_position===position)?.rows??[],plan.samples,Number(n),suggestions[Number(n)]||undefined);
      return !!suggestions[Number(n)]&&!!row&&externalFingerprint(plan,value,position,Number(n),row)===fingerprint;
    })):{};
    setExternal(value);setMedium(position);setExternalMappings(suggestions);setExternalReviewed(retained);setExternalRefreshRequired(!sameTarget&&Object.values(suggestions).some(Boolean));setDetailTrack(undefined);setBatchTracks([]);changed();
  }
  function changed(){setDirty(true);setAck(false);setApproved(false);onDraft(undefined);}
  function invalidateExternal(){if(editionFields.length)setEditionNotice("来源或目标已变化，原发行资料采用已撤销，请重新审核。");setEditionFields([]);changed();setExternal(undefined);setMedium(0);setExternalMappings({});setExternalReviewed({});setExternalRefreshRequired(false);}
  function invalidate(resetTarget=true,file?:number,revoke=true){setFileReport(undefined);setCoverage("unknown");setResumeNotice("");if(!resetTarget&&kind==="musicbrainz"&&external){changed();setExternalRefreshRequired(true);if(revoke)setExternalReviewed(old=>revokeExternalFileReviews(old,plan??lastVerifiedPlan.current,file));}else invalidateExternal();setPlan(undefined);setPreviewRequired(false);if(resetTarget){setTrackChoices({});setChoiceScope("");}else if(revoke){const prior=plan??lastVerifiedPlan.current;setTrackChoices(old=>revokeCUEChoices(old,n=>file===undefined||!prior||sourceDependencies(prior,n).includes(file)));}setAdditions({});setTitles({});setInitial({});setCredits({});setNewArtists({});setFilter("all");setDetailTrack(undefined);setBatchTracks([]);setError("");}
  function scopeOf(v:Plan){return v.target?v.target.release.id+":"+v.target.disc.id:"";}
  function trackEvidence(v:Plan,suggestions:Record<number,number>={}):CUETrackEvidence[]{
    return v.tracks.filter(t=>t.number>0).map(t=>{
      const sample=v.samples.find(x=>x.number===t.number);
      const eligible=sample?.confirmable?(v.target?.tracks??[]).filter(x=>!x.active_links&&x.track.disc_id===v.target?.disc.id&&x.track.number!=null).map(x=>x.track.id):[];
      return {number:t.number,eligible,suggestion:suggestions[t.number],fingerprint:(id:number)=>JSON.stringify([scopeOf(v),sourceFingerprint(v,t.number),v.target?.tracks.find(x=>x.track.id===id)])};
    });
  }
  function chooseTrack(number:number,target:number){
    if(locked||(target?mappings[number]===target:trackChoices[number]?.status==="unmatched"))return;
    setPartialOmitted(old=>old.filter(n=>n!==number));setTrackChoices(old=>selectCUETrack(old,number,target));if(target)setAdditions(old=>({...old,[number]:false}));setPreviewRequired(true);changed();
  }
  function reviewBatch(){
    if(locked||previewRequired||!plan||!batchTracks.length)return;
    const rows=trackEvidence(plan).filter(r=>batchTracks.includes(r.number));
    setTrackChoices(old=>rows.reduce((next,row)=>reviewCUETrack(next,row),old));changed();
  }
  function reviewTrack(number:number){
    if(locked||previewRequired||!plan)return;
    const row=trackEvidence(plan).find(x=>x.number===number);
    if(row){setTrackChoices(old=>reviewCUETrack(old,row));changed();}
  }
  const externalQueryScope=plan?JSON.stringify([plan.request.cue,plan.cue_sha256,plan.decoded_encoding]):"";
  function original(key:string){const values=[...new Set(inspection?.document.fields.filter(v=>v.key===key).map(v=>v.value)??[])];return values.length===1?values[0]:"";}
  async function inspect(){
    if(locked||running.current||!cue)return;
    running.current=true;setBusy(true);invalidate(false,undefined,false);setInspection(undefined);setBindings({});
    const req={cue:source(cue),encoding};
    try{
      const v=await api<InspectionResult>("/archives/ungrouped-cue-inspect","POST",req);
      if(!equal(v.request.cue,req.cue)||(v.request.encoding??"")!==encoding||!(/^[0-9a-f]{64}$/.test(v.cue_sha256)))throw Error("CUE 资料身份不匹配");
      setInspection(v);
      const single=(key:string)=>{const values=[...new Set(v.document.fields.filter(f=>f.key===key).map(f=>f.value))];return values.length===1&&values[0].trim()?values[0]:undefined;};
      onInspection?.({source:req.cue,state:v.document.issues.length?"document_requires_review":"parsed",encoding:v.decoded_encoding,title:single("TITLE"),artist:single("PERFORMER"),declared_tracks:v.document.tracks.length||undefined,reference_states:v.files.map(f=>f.state)});
      const priorPlan=plan??lastVerifiedPlan.current;
      const oldAudio=priorPlan?[priorPlan.request.audio,...(priorPlan.request.additional_audio??[])]:[];
      const nextBindings=Object.fromEntries(v.files.map((f,i)=>{
        const prior=bindings[i],identity=oldAudio[i]&&String(oldAudio[i].location_id)===prior?oldAudio[i]:inspection?.files[i]&&candidates(inspection.files[i]).find(c=>String(c.source.location_id)===prior)?.source;
        const blocked=sourceBlock?.bindings.some(b=>b.index===i);
        return [i,sourceBlock&&(!equal(sourceBlock.cue,req.cue)||sourceBlock.cueSHA256!==v.cue_sha256)||blocked&&prior===undefined?"":reconcileCUEFileBinding(prior,identity,f.state,candidates(f).map(c=>c.source))];
      }));
      setBindings(nextBindings);
      setSourceBlocks(old=>replaceCUEBlock(old,req.cue,inspectedCUEBlock(old.find(b=>b.cue.original_file_id===req.cue.original_file_id),req.cue,v.cue_sha256,v.files.map((_,i)=>nextBindings[i]??""))));
      if(priorPlan){
        const global=priorPlan.cue_sha256!==v.cue_sha256||priorPlan.decoded_encoding!==v.decoded_encoding||!equal(priorPlan.request.cue,req.cue)||v.files.length!==oldAudio.length;
        const affected=new Set(v.files.flatMap((f,i)=>nextBindings[i]!==String(oldAudio[i]?.location_id)?[i]:[]));
        setTrackChoices(old=>revokeCUEChoices(old,n=>global||sourceDependencies(priorPlan,n).some(i=>affected.has(i))));
        setExternalReviewed(old=>Object.fromEntries(Object.entries(old).map(([n,fp])=>[n,global||sourceDependencies(priorPlan,Number(n)).some(i=>affected.has(i))?"stale":fp])));
      }
      const titles=[...new Set(v.document.fields.filter(f=>f.key==="TITLE").map(f=>f.value))];setQuery(titles.length===1?titles[0]:"");
    }catch(e){setError(String(e));}finally{running.current=false;setBusy(false);}
  }
  async function preview(){
    if(locked||running.current||!cue||!inspection||!compatible||(kind==="existing"&&(!release||!disc||disc.release_id!==release.id)))return;
    running.current=true;setBusy(true);changed();setPlan(undefined);setPreviewRequired(true);setError("");setResumeNotice("");
    if(kind==="new"){invalidate();setPreviewRequired(true);}
    if(kind==="musicbrainz"&&external)setExternalRefreshRequired(true);
    const audio=selected.map(v=>v!.source);
    const request:UngroupedCUEPlanRequest={cue:source(cue),audio:audio[0],additional_audio:audio.slice(1),target_disc_id:kind==="existing"?disc!.id:0,mode,encoding,show_short_htoa:false};
    setFileReport(undefined);
    try{
      Object.assign(request,retainBlockedFiles(sourceBlock,request,inspection.cue_sha256));
      const v=await api<Plan>("/archives/ungrouped-cue-plan","POST",request);
      const q=v.request;
      if(!equal(q.cue,request.cue)||!equal(q.audio,request.audio)||(q.additional_audio??[]).length!==audio.length-1||(q.additional_audio??[]).some((a,i)=>!equal(a,audio[i+1]))||(q.target_disc_id??0)!==request.target_disc_id||q.mode!==mode||(q.encoding??"")!==encoding||q.show_short_htoa!==false||JSON.stringify(q.excluded_audio??[])!==JSON.stringify(request.excluded_audio??[])||(q.expected_cue_sha256??"")!==(request.expected_cue_sha256??"")||v.cue_sha256!==inspection.cue_sha256||!(/^[0-9a-f]{64}$/.test(v.token))||(v.target?.disc.id??0)!==request.target_disc_id)throw Error("固定 CUE 计划与所选来源或目标不一致");
      if(kind==="existing"&&(!v.target||v.target.release.id!==release!.id||v.target.disc.release_id!==release!.id||v.target.tracks.some(t=>t.track.disc_id!==disc!.id)||v.tracks.some(t=>t.existing.some(e=>e.track.disc_id!==disc!.id||!v.target!.tracks.some(x=>x.track.id===e.track.id)))))throw Error("CUE 目标发行、碟片或曲目所属关系不一致");
      setPlan(v);
      lastVerifiedPlan.current=v;
      const samePlan=kind==="existing"&&plan?.token===v.token;
      if(!samePlan){
        setAdditions({});setInitial({});setCredits({});setNewArtists({});
        setTitle(v.draft_release?.title??"");setDate(v.draft_release?.release_date??"");setDiscNumber(v.draft_disc?.number==null?"":String(v.draft_disc.number));
        setTitles(Object.fromEntries(v.tracks.filter(t=>t.draft).map(t=>[t.number,t.draft?.title??""])));
      }
      const unique=inspection.files.every(f=>f.state==="exact"&&candidates(f).length===1);
      const suggested=strongMappings({target:v.target,rate:v.rate,tracks:v.samples},v.document,unique);
      const scope=scopeOf(v);
      setTrackChoices(reconcileCUEChoices(scope&&scope===choiceScope?trackChoices:{},trackEvidence(v,suggested)));
      setChoiceScope(scope);
      if(kind==="musicbrainz"&&external&&medium){
        const next=await api<UngroupedCUEMBPreview>("/musicbrainz/ungrouped-cue-preview","POST",{release_mbid:external.import.source.id,plan:v.request,token:v.token});
        if(next.existing_release_id||next.plan_token!==v.token||next.import.source.id!==external.import.source.id||!next.review_key||!next.comparisons.some(c=>c.medium_position===medium))throw Error("外部发行身份或目标碟已变化，请重新明确选择");
        reconcileEditionFields(external,next);
        setExternal(next);setExternalRefreshRequired(false);onShowTracks();
      }
      setPreviewRequired(false);
      if(kind!=="musicbrainz")onShowTracks();
    }catch(e){setError(String(e));}finally{running.current=false;setBusy(false);}
  }
  // 只恢复明确发起的旧审核。重新检查 FILE、采样 token、目标及对应，失败则不恢复任何选择。
  async function restore(){
    if(!resume||locked||running.current)return;
    running.current=true;setBusy(true);invalidate();setInspection(undefined);setBindings({});setRelease(undefined);setDisc(undefined);
    try{
      // Go 回执省略零目标碟和空编码；恢复比较前统一为原请求的默认值。
      const request:UngroupedCUEPlanRequest={...resume.plan,target_disc_id:resume.plan.target_disc_id??0,encoding:resume.plan.encoding??""}, audio=[request.audio,...(request.additional_audio??[])];
      if(![request.cue,...audio].every(s=>files.some(f=>equal(source(f),s))))throw Error("原 CUE 或 FILE 成员已变化");
      const inspected=await api<InspectionResult>("/archives/ungrouped-cue-inspect","POST",{cue:request.cue,encoding:request.encoding});
      if(!equal(inspected.request.cue,request.cue)||(inspected.request.encoding??"")!==request.encoding||inspected.files.length!==audio.length||inspected.files.some((f,i)=>!candidates(f).some(c=>equal(c.source,audio[i]))))throw Error("原 FILE 对应已变化");
      const carried=retainBlockedFiles(sourceBlocks.find(b=>equal(b.cue,request.cue)),request,inspected.cue_sha256);
      if(JSON.stringify(carried.excluded_audio??[])!==JSON.stringify(request.excluded_audio??[]))throw Error("原 FILE 待核查范围已变化，请明确重新审核");
      const v=await api<Plan>("/archives/ungrouped-cue-plan","POST",request);
      const q=v.request, qAudio=[q.audio,...(q.additional_audio??[])];
      if(v.token!==resume.token||v.cue_sha256!==inspected.cue_sha256||!equal(q.cue,request.cue)||qAudio.length!==audio.length||qAudio.some((a,i)=>!equal(a,audio[i]))||(q.target_disc_id??0)!==request.target_disc_id||q.mode!==request.mode||(q.encoding??"")!==request.encoding||q.show_short_htoa!==request.show_short_htoa||JSON.stringify(q.excluded_audio??[])!==JSON.stringify(request.excluded_audio??[])||(q.expected_cue_sha256??"")!==(request.expected_cue_sha256??"")||(v.target?.disc.id??0)!==request.target_disc_id)throw Error("原采样或目标证据已变化");
      if(v.target&&(v.target.disc.release_id!==v.target.release.id||v.target.tracks.some(t=>t.track.disc_id!==v.target!.disc.id)||v.tracks.some(t=>t.existing.some(e=>e.track.disc_id!==v.target!.disc.id||!v.target!.tracks.some(x=>x.track.id===e.track.id)))))throw Error("原目标发行、碟片或曲目所属关系不一致");
      if(resume.mappings.some(m=>!v.samples.some(s=>s.number===m.number&&s.confirmable)||!v.target?.tracks.some(e=>e.track.id===m.track_id&&!e.active_links&&e.track.disc_id===v.target?.disc.id&&e.track.number!=null&&(m.manual_correspondence||e.track.number===m.number))))throw Error("原本地目标已变化或被占用");
      const reg=resume.registration;
      if(reg?.additions.some(t=>!v.tracks.some(x=>x.number===t.number&&!!x.draft)))throw Error("原新增曲位已变化");
      let ext:UngroupedCUEMBPreview|undefined;
      if(resume.external){
        const prior=resume.external;
        ext=await api<UngroupedCUEMBPreview>("/musicbrainz/ungrouped-cue-preview","POST",{release_mbid:prior.release_mbid,plan:request,token:resume.token});
        const comparison=ext.comparisons.find(x=>x.medium_position===prior.medium_position);
        if(ext.existing_release_id||ext.plan_token!==resume.token||ext.import.source.id!==prior.release_mbid||ext.import.evidence_key!==prior.evidence_key||ext.review_key!==prior.review_key||(prior.medium_position===0?prior.mappings.length!==0:!comparison||prior.mappings.some(m=>{const row=externalTargetRow(comparison.rows,v.samples,m.number,m.track_mbid);return !row||externalManual(m.number,row)!==!!m.manual_correspondence;})))throw Error("原外部发行、目标碟或曲目证据已变化");
      }
      setCueID(String(request.cue.location_id));setEncoding(request.encoding);setMode(request.mode);
      setKind(form?.token===resume.token?form.kind:resume.external?"musicbrainz":reg?.new_release?"new":"existing");
      setInspection(inspected);setBindings(Object.fromEntries(audio.map((a,i)=>[i,String(a.location_id)])));
      setRelease(v.target?.release);setDisc(v.target?.disc);setPlan(v);lastVerifiedPlan.current=v;
      const restored=restoreCUEChoices(resume.mappings,trackEvidence(v));
      if(request.excluded_audio?.length){
        const explicit=form?.token===resume.token?form.partialOmitted??resume.unassociated??[]:resume.unassociated??[];
        setPartialOmitted(explicit.filter(n=>v.samples.some(t=>t.number===n&&t.number>0)));
        for(const n of Object.keys(restored).map(Number))if(!restored[n].target&&!explicit.includes(n))delete restored[n];
      }else setPartialOmitted([]);
      // 恢复旧计划仍须重验；未审核的人工选择只从编辑草稿恢复，不进入正式提交。
      const suggested=strongMappings({target:v.target,rate:v.rate,tracks:v.samples},v.document,inspected.files.every(f=>f.state==="exact"&&candidates(f).length===1));
      setTrackChoices(reconcileCUEChoices(form?.token===resume.token&&form.choiceScope===scopeOf(v)&&form.trackChoices?form.trackChoices:restored,trackEvidence(v,suggested)));
      setChoiceScope(scopeOf(v));setPreviewRequired(false);
      setAdditions(Object.fromEntries((reg?.additions??[]).map(t=>[t.number!,true])));
      setTitles(Object.fromEntries(v.tracks.filter(t=>t.draft).map(t=>[t.number,reg?.additions.some(a=>a.number===t.number)?reg.additions.find(a=>a.number===t.number)?.title??"":t.draft?.title??""])));
      setTitle(reg?.new_release?reg.new_release.title:v.draft_release?.title??"");setDate(reg?.new_release?reg.new_release.release_date??"":v.draft_release?.release_date??"");
      const n=reg?.new_disc?reg.new_disc.number:v.draft_disc?.number;setDiscNumber(n==null?"":String(n));
      setInitial(Object.fromEntries((reg?.adopted_fields??[]).map(f=>[f.track_number+":"+f.field,true])));
      const restoredCredits=Object.fromEntries((reg?.adopted_credits??[]).filter(f=>!f.new_artist).map(f=>[f.track_number,String(f.artist_id)]));
      const restoredArtists=Object.fromEntries((reg?.adopted_credits??[]).flatMap(f=>f.new_artist?[[f.track_number,f.new_artist] as const]:[]));
      setCredits(restoreCUECreditExclusions(v.initial_credits,restoredCredits,restoredArtists,v.token,savedCreditExclusions));
      setNewArtists(restoredArtists);
      if(ext&&resume.external){
        setEditionFields(reviewedEditionFields(ext.edition_options,resume.external.edition_fields??[]));setEditionNotice("");
        setExternal(ext);setMedium(resume.external.medium_position);lastVerifiedPlan.current=v;
        const restored=Object.fromEntries(resume.external.mappings.map(m=>[m.number,m.track_mbid]));
        const saved=form?.token===resume.token?form.externalChoices:undefined;
        const rows=ext.comparisons.find(c=>c.medium_position===resume.external!.medium_position)?.rows??[];
        const valid=(n:string,id:string)=>!!externalTargetRow(rows,v.samples,Number(n),id);
        const choices=saved?{...saved}:restoreCUEExternalExclusions(resume,{...restored,...Object.fromEntries((resume.unassociated??[]).map(n=>[n,""]))},v.samples.map(t=>t.number),savedExternalExclusions);
        const reviewed=Object.fromEntries(Object.entries(restored).filter(([n,id])=>choices[Number(n)]===id&&valid(n,id)).map(([n,id])=>[n,externalFingerprint(v,ext!,resume.external!.medium_position,Number(n),externalTargetRow(rows,v.samples,Number(n),id)!)]));
        setExternalMappings(choices);setExternalReviewed(reviewed);
        setExternalRefreshRequired(!!form?.externalRefreshRequired||Object.entries(choices).some(([n,id])=>!!id&&!reviewed[Number(n)]));
      }
      if(form?.token===resume.token){
        setTitle(form.title);setDate(form.date);setDiscNumber(form.discNumber);setTitles(form.titles);setInitial(form.initial);setCredits(form.credits);setNewArtists(form.newArtists??{});
      }
      setCoverage(resume.coverage);setAck(false);setApproved(false);setDirty(false);setResumeNotice("原 CUE 采样、目标及选择已核验恢复，仍需明确重新确认。");
    }catch(e){
      // 只读恢复失败不是放弃草稿；保留原待核查输入，不能被本次空编辑状态覆盖。
      setPlan(undefined);setExternal(undefined);setDirty(false);setError(String(e)+"；旧选择未恢复，请重新核查。");
    }
    finally{running.current=false;setBusy(false);}
  }
  const activeMappings=plan?cueApprovedMappings(trackChoices,trackEvidence(plan),!previewRequired).map(m=>plan.target?.tracks.find(t=>t.track.id===m.track_id)?.track.number!==m.number?{...m,manual_correspondence:true}:m):[];
  const unresolvedSelections=kind==="existing"?unresolvedCUESelections(trackChoices,activeMappings):[];
  const missingSelections=plan?unresolvedSelections.filter(n=>!plan.tracks.some(t=>t.number===n)):[];
  const trackStatus=(number:number)=>{const v=trackChoices[number];return v?.status==="manual-pending"?"人工选择 · 待审核":v?.status==="stale"?"证据已变化 · 待审核":v?.status==="suggested"?"自动建议":v?.status==="manual"?"人工审核完成":v?.status==="reviewed"?"已审核":v?.status==="unmatched"?"保持未关联":"待审核";};
  const pendingCount=plan?.tracks.filter(t=>t.number>0&&(!activeMappings.some(m=>m.number===t.number)&&!additions[t.number])&&trackChoices[t.number]?.status!=="unmatched").length??0;
  const activeAdditions=plan?.tracks.filter(t=>additions[t.number]&&t.draft&&(!partial||plan.samples.some(s=>s.number===t.number&&s.confirmable))).map(t=>({...t.draft!,title:(initial[t.number+":title"]?titles[t.number]:titles[t.number]?.trim())||null}))??[];
  const activeFields=(plan?.initial_fields??[]).filter(v=>!v.track_number?kind==="new":activeAdditions.some(t=>t.number===v.track_number))??[];
  const activeCredits=(plan?.initial_credits??[]).filter(v=>!v.track_number?kind==="new":activeAdditions.some(t=>t.number===v.track_number))??[];
  const selectedCredits:NonNullable<RegistrationInput["adopted_credits"]>=activeCredits.flatMap<NonNullable<RegistrationInput["adopted_credits"]>[number]>(v=>{
    const draft=newArtists[v.track_number],id=Number(credits[v.track_number]);
    return draft?[{...v,artist_id:0,new_artist:draft}]:Number.isSafeInteger(id)&&id>0?[{...v,artist_id:id}]:[];
  });
  const sharedArtists=[...new Map(activeCredits.flatMap(v=>newArtists[v.track_number]?[[newArtists[v.track_number].key,newArtists[v.track_number]] as const]:[])).values()];
  function chooseCUEArtist(number:number,id:string,draft?:{key:number;name:string}){
    if(locked||previewRequired||running.current)return;
    setCredits(old=>({...old,[number]:id}));setNewArtists(old=>{const next={...old};if(draft)next[number]=draft;else delete next[number];return next;});changed();
  }
  const creditGroups=cueCreditGroups(activeCredits,credits,newArtists);
  const releaseCredit=activeCredits.find(v=>v.track_number===0);
  const releaseArtist:CUECreditIdentity|undefined=newArtists[0]?{id:"",draft:newArtists[0]}:credits[0]?{id:credits[0]}:undefined;
  function applyCreditGroup(group:typeof creditGroups[number],identity:CUECreditIdentity){
    if(locked||previewRequired||running.current)return;
    if(identity.draft&&!sharedArtists.some(d=>d.key===identity.draft?.key&&d.name===identity.draft?.name))return;
    const next=applyCUECreditBatch(activeCredits,credits,newArtists,group.value,group.available,identity);
    if(!next.applied.length)return;
    setCredits(next.credits);setNewArtists(next.drafts);changed();
  }
  function restoreCreditChoice(number:number){
    if(locked||previewRequired||running.current||credits[number]!==""||newArtists[number])return;
    setCredits(old=>{const next={...old};delete next[number];return next;});changed();
  }
  function cueArtistChoice(v:CUEPerformerCandidate){
    const draft=newArtists[v.track_number];
    const freeKey=Array.from({length:100},(_,i)=>i+1).find(k=>!Object.values(newArtists).some(a=>a.key===k));
    return <div key={v.track_number} className="space-y-1">
      <p>{v.track_number?"曲目 "+v.track_number:"发行"} · {v.value}</p>
      {v.track_number>0&&<div className="flex flex-wrap items-center gap-2">{credits[v.track_number]===""&&!draft?<><span className="text-sm text-muted-foreground">已明确排除，不参与批量采用</span><Button type="button" variant="outline" disabled={locked||previewRequired} onClick={()=>restoreCreditChoice(v.track_number)}>恢复曲目 {v.track_number} 为待选择</Button></>:<Button type="button" variant="outline" disabled={locked||previewRequired} onClick={()=>chooseCUEArtist(v.track_number,"")}>排除曲目 {v.track_number} 署名</Button>}</div>}
      {draft?<><p role="status">待新建艺术家：{draft.name}（本次身份 {draft.key}）</p><Button variant="outline" disabled={locked} onClick={()=>chooseCUEArtist(v.track_number,"")}>改选 CUE 署名身份</Button></>:<>
        <NamedPicker path="/artists" kind="艺术家" label={"CUE 署名 "+v.track_number} value={credits[v.track_number]??""} disabled={locked} clearable onChange={id=>chooseCUEArtist(v.track_number,id)}/>
        <Button variant="outline" disabled={locked||!freeKey} onClick={()=>{if(freeKey)chooseCUEArtist(v.track_number,"",{key:freeKey,name:v.value});}}>确认新艺术家：{v.value}</Button>
        {!!sharedArtists.length&&<Field label={"共用本次新艺术家（CUE "+v.track_number+"）"}><select disabled={locked} value="" onChange={e=>{const selected=sharedArtists.find(a=>String(a.key)===e.target.value);if(selected)chooseCUEArtist(v.track_number,"",selected);}}><option value="">明确选择已有草案</option>{sharedArtists.map(a=><option key={a.key} value={a.key}>{a.name}（本次身份 {a.key}）</option>)}</select></Field>}
      </>}
    </div>;
  }
  // 同一输入提交周期保存最新草稿，防止用户立即刷新时恢复上一次选择。
  useLayoutEffect(()=>{
    if(!dirty||busy||approved||disabled)return;
    let draft:ReviewedUngroupedCUE|undefined;
    if(plan&&!previewRequired){
      const registration=kind!=="musicbrainz"&&(activeAdditions.length||kind==="new")?{
        additions:activeAdditions,
        adopted_fields:activeFields.filter(v=>initial[fieldKey(v)]).map(({track_number,field,lines,values})=>({track_number,field,lines,...(values?{values}:{})})),
        adopted_credits:selectedCredits,
        ...(kind==="new"?{new_release:plan.draft_release,new_disc:plan.draft_disc}:{})
      }:undefined;
      draft={plan:plan.request,token:plan.token,coverage,mappings:activeMappings,registration,...(partial?{unassociated:partialOmitted}: {})};
      if(kind==="musicbrainz"&&currentExternal&&!currentExternal.existing_release_id&&currentExternal.review_key){
        const ext=currentExternal.import;
        draft.external={release_mbid:ext.source.id,evidence_key:ext.evidence_key,review_key:currentExternal.review_key,edition_fields:editionFields,medium_position:medium,mappings:plan.samples.filter(t=>t.number>0).flatMap(t=>{const row=externalRow(t.number);return row&&externalMappings[t.number]===row.external_track_id&&isExternalReviewed(t.number,row)?[externalMapping(t.number,row)]:[];})};
      }
    }
    onEdit(draft,{cueID,encoding,mode,kind,query,bindings,release,disc,token:previewRequired?undefined:plan?.token,title,date,discNumber,titles,initial,credits,newArtists,trackChoices,choiceScope,coverage,externalChoices:externalMappings,externalReviewed,externalRefreshRequired,externalQuery,partialOmitted,blockedFileScopes:sourceBlocks});
    // 仅依赖用户输入与证据身份，不因父级持久化重渲染重复保存。
  },[dirty,busy,approved,disabled,cueID,encoding,mode,kind,query,bindings,release,disc,plan,trackChoices,choiceScope,previewRequired,additions,titles,title,date,discNumber,initial,credits,newArtists,external,medium,externalMappings,externalReviewed,externalRefreshRequired,coverage,externalQuery,editionFields,partialOmitted,partial,sourceBlocks]);
  function fileEvidence(span:Span){
    if(span.Source===-1)return "声明静音（非原件）";
    const bound=[plan?.request.audio,...(plan?.request.additional_audio??[])][span.Source];
    const path=plan?.audio_evidence[span.Source]?.path;
    const reference=inspection?.files[span.Source]?.reference;
    return bound?(reference?"FILE "+reference+" → ":"")+(path??"路径未提供")+" · 原始资源 #"+bound.original_file_id+" · 位置 #"+bound.location_id+" · 版本 #"+bound.version_id:"来源未提供";
  }
  function showDetail(number:number,button:HTMLButtonElement){
    detailTrigger.current=button;
    if(detailTrack===number)inspectorTitle.current?.focus();else setDetailTrack(number);
  }
  const sourceTitle=(number:number)=>plan?.document.tracks.find(v=>v.number===number)?.fields.filter(v=>v.key==="TITLE").map(v=>v.value).join("；")||"标题未提供";
  const mappedTarget=(number:number)=>plan?.target?.tracks.find(v=>v.track.id===mappings[number])?.track;
  const proposedCount=activeMappings.length+activeAdditions.length;
  const physicalSummary=(sample:PreviewTrack|undefined)=>sample&&plan?sampleDuration(sample.samples,plan.rate)+" · "+sample.spans.length+" 段 · "+sample.spans.map(span=>(span.Source===-1?"声明静音":("FILE "+(inspection?.files[span.Source]?.reference??plan.audio_evidence[span.Source]?.path??String(span.Source))))+" ["+sampleDuration(span.Start,plan.rate)+", "+sampleDuration(span.End,plan.rate)+")").join("；"):"未知";
  const physicalDetail=(sample:PreviewTrack|undefined)=>sample&&plan?sample.spans.map(span=>fileEvidence(span)+" ["+span.Start+", "+span.End+") · "+plan.rate+" Hz").join("；"):"采样证据未提供";
  const trackCategory=(t:RegistrationTrack):CUEWorkspaceRow["category"]=>{
    const sample=plan?.samples.find(v=>v.number===t.number);
    if(!sample?.confirmable)return "conflict";
    if(previewRequired&&mappings[t.number])return "pending";
    if(additions[t.number])return "selected";
    if(activeMappings.some(m=>m.number===t.number))return trackChoices[t.number]?.status==="suggested"?"suggested":"reviewed";
    if(t.state==="occupied"||t.state==="ambiguous"||t.state==="unknown_existing_number")return "conflict";
    if(trackChoices[t.number]?.status==="unmatched")return "unmatched";
    if(trackChoices[t.number]?.status==="stale")return "pending";
    if(!t.existing.length&&!t.draft)return "unmatched";
    return "pending";
  };
  const localRows:CUEWorkspaceRow[]=(plan?.tracks??[]).map(t=>{
    const sample=plan?.samples.find(v=>v.number===t.number),target=mappedTarget(t.number),category=trackCategory(t);
    return {number:t.number,title:sourceTitle(t.number),interval:physicalSummary(sample),sourceDuration:sample?sampleDuration(sample.samples,plan!.rate):"未提供",targetDuration:"未提供 / 未比对",target:target?(target.number??"未知")+" · "+(target.title??"标题未提供"):additions[t.number]?titles[t.number]||"拟新增曲目":"未选择",category,status:category==="conflict"?"明确冲突":previewRequired&&mappings[t.number]?"待重新预览":additions[t.number]?"明确新增":trackStatus(t.number),reason:category==="pending"&&trackChoices[t.number]?.status==="stale"?"来源或目标证据已变化，须重新审核":sample?.reason??registrationState(t.state)};
  });
  const workspaceProps={filter,query:trackQuery,onFilter:setFilter,onQuery:setTrackQuery,selected:batchTracks,onSelect:setBatchTracks,detail:detailTrack,onDetail:showDetail,disabled:locked};
  // 比较建议与明确人工选择分开；只允许当前正式碟中的唯一 Track MBID。
  function externalRow(number:number){
    return externalTargetRow(compared?.rows??[],plan?.samples??[],number,externalMappings[number]||undefined);
  }
  function externalOptions(number:number){
    return (compared?.rows??[]).filter(row=>row.external_track_id&&externalTargetRow(compared?.rows??[],plan?.samples??[],number,row.external_track_id)===row);
  }
  function isExternalReviewed(number:number,row:UngroupedCUEMBRow){return !!plan&&!!currentExternal&&!previewRequired&&externalReviewed[number]===externalFingerprint(plan,currentExternal,medium,number,row);}
  const externalOperations=plan?.samples.filter(t=>t.number>0).map(sample=>{
    const row=externalRow(sample.number);
    return {sample,row:row&&externalMappings[sample.number]===row.external_track_id&&isExternalReviewed(sample.number,row)&&Object.values(externalMappings).filter(id=>id===row.external_track_id).length===1?row:undefined};
  })??[];
  const externalCount=externalOperations.filter(v=>!!v.row).length;
  const unresolvedExternal=Object.entries(externalMappings).filter(([n,id])=>!!id&&!externalOperations.some(v=>v.sample.number===Number(n)&&v.row?.external_track_id===id)).map(([n])=>Number(n));
  const partialMapped=kind==="musicbrainz"?externalOperations.filter(v=>!!v.row).map(v=>v.sample.number):[...activeMappings.map(m=>m.number),...activeAdditions.map(t=>t.number!)];
  const disposition=partial&&plan?partialDisposition(plan.samples,partialMapped,partialOmitted):undefined;
  const partialPending=partial&&!disposition;
  function omitPartial(number:number){
    if(locked||!partial||!plan?.samples.some(t=>t.number===number&&t.number>0))return;
    setPartialOmitted(old=>[...new Set([...old,number])].sort((a,b)=>a-b));
    setExternalMappings(old=>({...old,[number]:""}));
    setExternalReviewed(old=>Object.fromEntries(Object.entries(old).filter(([n])=>Number(n)!==number)));
    setTrackChoices(old=>selectCUETrack(old,number,0));setAdditions(old=>({...old,[number]:false}));changed();
  }
  async function checkFiles(){
    if(locked||running.current||!plan||partial)return;
    const prior=plan;
    running.current=true;setBusy(true);setError("");setFileReport(undefined);changed();setPreviewRequired(true);
    try{
      const report=await api<CUEAvailability>("/archives/ungrouped-cue-availability","POST",{plan:prior.request,cue_sha256:prior.cue_sha256,audio_evidence:prior.audio_evidence});
      if(!reviewMounted.current||latestExternalReview.current.plan!==prior)return;
      const excluded=checkedPartialFiles(prior,report);
      if(sourceBlock&&equal(sourceBlock.cue,prior.request.cue)){
        for(const b of sourceBlock.bindings)if(!excluded.includes(b.index))throw Error("原待核查 FILE 须明确重新绑定，不能自动恢复旧审核");
      }
      if(!excluded.length){
        const next=await api<Plan>("/archives/ungrouped-cue-plan","POST",prior.request);
        if(!reviewMounted.current||latestExternalReview.current.plan!==prior)return;
        if(next.token!==prior.token)throw Error("当前固定采样证据已变化，请重新预览");
        setPreviewRequired(false);
      }else{
        setSourceBlocks(old=>replaceCUEBlock(old,prior.request.cue,blockedFiles(prior,excluded)));
        setTrackChoices(old=>revokeCUEChoices(old,n=>sourceDependencies(prior,n).some(i=>excluded.includes(i))));
        setExternalReviewed(old=>Object.fromEntries(Object.entries(old).map(([n,fp])=>[n,sourceDependencies(prior,Number(n)).some(i=>excluded.includes(i))?"stale":fp])));
      }
      setFileReport(report);
    }catch(e){if(reviewMounted.current)setError(String(e)+"；旧预览不可提交，请重新核查来源。");}
    finally{running.current=false;if(reviewMounted.current)setBusy(false);}
  }
  async function continuePartial(){
    if(locked||running.current||!plan||partial||!fileReport||fileReport.global_blocked)return;
    const prior=plan,priorExternal=currentExternal,position=medium;
    running.current=true;setBusy(true);setError("");changed();setPreviewRequired(true);
    try{
      const excluded=checkedPartialFiles(prior,fileReport);
      const next=await api<Plan>("/archives/ungrouped-cue-plan","POST",{...prior.request,excluded_audio:excluded,expected_cue_sha256:prior.cue_sha256});
      verifyPartialPlan(prior,next,excluded);
      if(!reviewMounted.current||latestExternalReview.current.plan!==prior)return;
      let nextExternal:UngroupedCUEMBPreview|undefined;
      if(priorExternal&&position){
        nextExternal=await api<UngroupedCUEMBPreview>("/musicbrainz/ungrouped-cue-preview","POST",{release_mbid:priorExternal.import.source.id,plan:next.request,token:next.token});
        if(!reviewMounted.current||latestExternalReview.current.plan!==prior)return;
        if(nextExternal.existing_release_id||nextExternal.plan_token!==next.token||nextExternal.import.source.id!==priorExternal.import.source.id||nextExternal.import.evidence_key!==priorExternal.import.evidence_key||!nextExternal.review_key||!nextExternal.comparisons.some(c=>c.medium_position===position))throw Error("原外部发行证据已变化，不能保留原审核");
      }
      if(JSON.stringify(next.target)!==JSON.stringify(prior.target))throw Error("原目标结构已变化，请重新明确选择");
      setPlan(next);lastVerifiedPlan.current=next;setFileReport(undefined);setPartialOmitted([]);setSourceBlocks(old=>replaceCUEBlock(old,prior.request.cue,blockedFiles(prior,excluded)));
      setTrackChoices(old=>reconcileCUEChoices(old,trackEvidence(next)));
      setAdditions(old=>Object.fromEntries(Object.entries(old).filter(([n])=>next.samples.some(t=>t.number===Number(n)&&t.confirmable))));
      if(nextExternal){reconcileEditionFields(priorExternal,nextExternal);setExternal(nextExternal);setExternalRefreshRequired(false);}
      setPreviewRequired(false);
    }catch(e){if(reviewMounted.current)setError(String(e)+"；旧预览不可提交。");}
    finally{running.current=false;if(reviewMounted.current)setBusy(false);}
  }
  const missingExternal=unresolvedExternal.filter(n=>!plan?.samples.some(t=>t.number===n&&t.number>0));
  const allManual=plan&&currentExternal&&!previewRequired?externalManualCandidates(plan,currentExternal,medium,externalMappings,strongExternal,plan.samples.filter(t=>!partialOmitted.includes(t.number)).map(t=>t.number),(n,id)=>{const row=externalTargetRow(compared?.rows??[],plan.samples,n,id);return !!row&&externalMappings[n]===id&&isExternalReviewed(n,row);}):{choices:{} as Record<number,string>,blocked:{} as Record<number,string>};
  const externalRows:CUEWorkspaceRow[]=(plan?.samples??[]).filter(t=>t.number>0).map(sample=>{
    const row=externalRow(sample.number),chosen=!!row&&externalMappings[sample.number]===row.external_track_id,reviewed=chosen&&!!row&&isExternalReviewed(sample.number,row);
    const category=!sample.confirmable?"conflict":!!externalMappings[sample.number]?reviewed?"reviewed":strongSelected.includes(sample.number)?"suggested":"pending":!row?"unmatched":"pending";
    return {number:sample.number,title:sourceTitle(sample.number),sourceDuration:sampleDuration(sample.samples,plan!.rate),targetDuration:row?.external_duration_ms==null?"目标时长未提供 / 未比对":sampleDuration(row.external_duration_ms,1000),interval:sampleDuration(sample.samples,plan!.rate)+" · "+sample.spans.length+" 段 · "+[...new Set(sample.spans.map(span=>span.Source===-1?"声明静音":"FILE "+(inspection?.files[span.Source]?.reference??String(span.Source))))].join("；"),target:row?(row.raw_position??"未知")+" · "+(row.external_title??"标题未提供"):"未匹配",targetIdentity:allManual.choices[sample.number]&&row?"Track MBID "+row.external_track_id:undefined,category,status:category==="conflict"?(externalMappings[sample.number]===""?"来源需核查 · 保持未关联":"明确冲突"):reviewed?"已明确审核":chosen?strongSelected.includes(sample.number)&&!externalReviewed[sample.number]?"强匹配建议 · 待审核":externalReviewed[sample.number]?"证据已变化 · 待审核":"人工选择 · 待审核":externalMappings[sample.number]?"证据已失效 · 待处理":externalMappings[sample.number]===""?"主动不关联":category==="unmatched"?"未匹配":"待逐项审核",reason:sample.reason??(chosen&&externalReviewed[sample.number]&&!reviewed?"来源或目标证据须重新核验":row?(externalManual(sample.number,row)?"人工跨曲位：核对当前来源与目标的实际标题、时长":externalEvidenceText(row)):undefined)};
  });
  const visibleExternal=new Set(visibleCUEWorkspaceRows(externalRows,filter,trackQuery).map(r=>r.number));
  const manualScope=batchTracks.filter(n=>visibleExternal.has(n));
  const manualChoices=Object.fromEntries(manualScope.filter(n=>allManual.choices[n]).map(n=>[n,allManual.choices[n]]));
  const manualNumbers=Object.keys(manualChoices).map(Number);
  function reviewManualBatch(){
    if(locked||previewRequired||running.current||!manualNumbers.length)return;
    void refreshExternalReview(manualNumbers,false,manualChoices);
  }
  function chooseExternalTrack(number:number,id:string){
    if(locked||externalMappings[number]===id||id&&(!externalTargetRow(compared?.rows??[],plan?.samples??[],number,id)||Object.entries(externalMappings).some(([n,v])=>Number(n)!==number&&v===id)))return;
    setPartialOmitted(old=>old.filter(n=>n!==number));setExternalMappings(old=>({...old,[number]:id}));
    setExternalReviewed(old=>Object.fromEntries(Object.entries(old).filter(([n])=>Number(n)!==number)));
    setExternalRefreshRequired(true);changed();
  }
  // 批量与单曲共用只读重验；捕获动作发起时的明确范围，不自动审核变化后的证据。
  const latestExternalReview=useRef({disabled,plan,currentExternal,medium,externalMappings});
  latestExternalReview.current={disabled,plan,currentExternal,medium,externalMappings};
  const reviewMounted=useRef(false);
  useLayoutEffect(()=>{reviewMounted.current=true;return()=>{reviewMounted.current=false;};},[]);
  async function refreshExternalReview(numbers:number[]=[],strongOnly=false,manualChoices?:Record<number,string>){
    if(locked||running.current||!plan||!currentExternal||!compared||previewRequired)return;
    const prior=currentExternal,selection=externalMappings,position=medium;
    const proposed=manualChoices?{...selection,...manualChoices}:selection;
    const requested=[...new Set(numbers)].flatMap(n=>{
      const id=proposed[n],row=id?externalTargetRow(compared.rows,plan.samples,n,id):undefined;
      return row&&Object.values(proposed).filter(v=>v===id).length===1&&(!strongOnly||strongExternal[n]===id)?[{n,id,fingerprint:externalFingerprint(plan,prior,position,n,row)}]:[];
    });
    if(numbers.length&&requested.length!==new Set(numbers).size){setError("所选曲目存在不可确认、目标重复或不满足本次审核条件的项目，请逐项核查。");return;}
    running.current=true;setBusy(true);setExternalRefreshRequired(true);changed();setError("");
    const stillCurrent=()=>{const v=latestExternalReview.current;return reviewMounted.current&&!v.disabled&&v.plan===plan&&v.currentExternal===prior&&v.medium===position&&v.externalMappings===selection;};
    try{
      // 固定采样 token 必须重新由实际服务端计算；不使用旧资料冒充新预览。
      const refreshed=await api<Plan>("/archives/ungrouped-cue-plan","POST",plan.request);
      if(!stillCurrent())return;
      if(refreshed.token!==plan.token||refreshed.cue_sha256!==plan.cue_sha256||refreshed.decoded_encoding!==plan.decoded_encoding)throw Error("CUE 来源证据已变化，请返回发行识别重新核查");
      const next=await api<UngroupedCUEMBPreview>("/musicbrainz/ungrouped-cue-preview","POST",{release_mbid:prior.import.source.id,plan:plan.request,token:refreshed.token});
      if(!stillCurrent())return;
      const nextRows=next.comparisons.find(c=>c.medium_position===position)?.rows;
      if(next.existing_release_id||next.plan_token!==refreshed.token||next.import.source.id!==prior.import.source.id||!next.review_key||!nextRows)throw Error("外部发行身份或目标碟已变化，请重新明确选择");
      const freshStrong=strongOnly?externalStrongMappings(refreshed,next,position,sourcesUnique):{};
      const freshManual=manualChoices?externalManualCandidates(refreshed,next,position,selection,externalStrongMappings(refreshed,next,position,sourcesUnique),numbers,()=>false).choices:undefined;
      const unchanged=(!manualChoices||next.import.evidence_key===prior.import.evidence_key)&&requested.every(({n,id,fingerprint})=>{
        const row=externalTargetRow(nextRows,refreshed.samples,n,id);
        return !!row&&(!strongOnly||freshStrong[n]===id)&&(!freshManual||freshManual[n]===id)&&externalFingerprint(refreshed,next,position,n,row)===fingerprint;
      });
      // 全局 token 仍由服务端重验；原单曲审核资格仅在当前依赖指纹相同时保留。
      reconcileEditionFields(prior,next);
      setPlan(refreshed);lastVerifiedPlan.current=refreshed;setExternal(next);setExternalRefreshRequired(false);setPreviewRequired(false);
      if(!unchanged){setError("所选曲目的审核证据已变化，未自动完成本次审核，请查看新证据后重新确认。");return;}
      if(manualChoices){setExternalMappings(proposed);setPartialOmitted(old=>old.filter(n=>!numbers.includes(n)));}
      setExternalReviewed(old=>({...old,...Object.fromEntries(requested.map(({n,fingerprint})=>[n,fingerprint]))}));
    }catch(e){if(stillCurrent())setError(String(e));}finally{running.current=false;if(reviewMounted.current)setBusy(false);}
  }
  function reviewExternalTrack(number:number){
    const row=externalRow(number);
    if(locked||previewRequired||!row||externalMappings[number]!==row.external_track_id||!plan||!currentExternal)return;
    if(externalRefreshRequired){void refreshExternalReview([number]);return;}
    setExternalReviewed(old=>({...old,[number]:externalFingerprint(plan,currentExternal,medium,number,row)}));changed();
  }
  function reviewStrongBatch(numbers:number[]){
    if(locked||previewRequired||running.current||!numbers.length||!plan||!currentExternal)return;
    const selected=externalStrongSelection(strongExternal,externalMappings,numbers).selected;
    if(!selected.length)return;
    if(externalRefreshRequired){void refreshExternalReview(selected,true);return;}
    const reviews=selected.flatMap(n=>{const row=externalRow(n);return row&&row.external_track_id===externalMappings[n]?[[n,externalFingerprint(plan,currentExternal,medium,n,row)]]:[];});
    if(reviews.length!==selected.length){setError("所选曲目的当前证据不可用，请重新核查。");return;}
    setExternalReviewed(old=>({...old,...Object.fromEntries(reviews)}));changed();
  }
  function externalEvidenceText(v:UngroupedCUEMBRow){
    const left=(v.cue_title??"").trim().normalize("NFC"),right=(v.external_title??"").trim().normalize("NFC");
    const title=left&&right?left===right?"标题精确一致":"标题精确文本不同，须人工审核":"标题未比对";
    const duration=v.duration_state==="different"?"时长不同"+(v.samples!=null&&v.rate&&v.external_duration_ms!=null?`（差 ${(Math.abs(Math.round(v.samples/v.rate*1000)-v.external_duration_ms)/1000).toFixed(3)} 秒）`:""):v.duration_state==="equal_at_reported_precision"||v.duration_state==="within_source_precision"?"时长相容":v.external_duration_ms==null?"目标时长未提供 / 未比对":"时长未比对";
    return [v.position_state==="position_equal"?"位置相同":"位置需核查",title,duration].join("；");
  }
  function physicalEvidence(sample:PreviewTrack|undefined,number:number){
    if(!plan)return null;
    const raw=plan.document.tracks.find(v=>v.number===number);
    return <><h4 className="font-medium">物理区间与声明静音</h4><p>{sample?.spans.length??0} 个输出区间；同属当前逻辑曲目。</p><Table headers={["FILE / 实际来源","采样边界（半开区间）","时长"]} rows={(sample?.spans??[]).map(span=>[fileEvidence(span),"["+span.Start+", "+span.End+") · "+plan.rate+" Hz",sampleDuration(span.End-span.Start,plan.rate)])}/><details><summary>原始 TRACK / INDEX 声明</summary><Table headers={["TRACK / INDEX","FILE","CUE 时间 / 帧"]} rows={(raw?.indexes??[]).map(i=>["TRACK "+raw?.raw_number+" / INDEX "+String(i.number).padStart(2,"0"),inspection?.files[i.file]?.reference??"FILE 编号 "+i.file,i.time+" / "+i.frames])}/>{!!raw?.gaps?.length&&<p>{raw.gaps.map(g=>g.kind+" "+g.time+"（"+g.frames+" 帧声明）").join("；")}</p>}</details></>;
  }
  function localOperation(t:RegistrationTrack):CUEOperation{
    const sample=plan?.samples.find(v=>v.number===t.number),mapped=mappedTarget(t.number),added=activeAdditions.find(v=>v.number===t.number),selected=activeMappings.some(m=>m.number===t.number)||!!added;
    const rel=plan?.target?.release??(plan?.draft_release?{...plan.draft_release,title}:undefined),targetDisc=plan?.target?.disc??(plan?.draft_disc?{...plan.draft_disc,number:discNumber?Number(discNumber):null,raw_number:discNumber||null}:undefined);
    const targets=mapped?[mapped]:added?[added]:t.existing.map(v=>v.track);
    const target=rel&&targetDisc&&targets.length?targets.map(v=>localTargetLabel(rel,targetDisc,v,!!added)).join("；"):"未选择";
    const candidateReason=localCandidateReason(t,plan?.document.tracks.filter(v=>v.number===t.number).flatMap(v=>v.fields.filter(f=>f.key==="TITLE").map(f=>f.value))??[]);
    const reason=selected?(added?"明确新增":trackStatus(t.number)):t.existing.some(v=>v.active_links>0)?candidateReason!:!sample?.confirmable?(sample?.reason??registrationState(t.state)):trackChoices[t.number]?.status==="stale"?"证据已变化，须重新审核":unresolvedSelections.includes(t.number)?"已选目标尚未取得审核资格":trackChoices[t.number]?.status==="unmatched"?"主动保持未关联":candidateReason??registrationState(t.state)+" · 待审核或未选择";
    const targetSummary=rel&&targetDisc&&targets.length?(selected?"":"候选 · ")+targets.map(v=>"碟 "+(targetDisc.number??targetDisc.raw_number??"未知")+" / 轨 "+(v.number??v.raw_number??"未知")+" · "+(v.title??"标题未提供")).join("；"):"未选择";
    return {source:"CUE 轨 "+t.number+" · "+sourceTitle(t.number),target,targetSummary,reasonSummary:reason,selected,operation:selected?"建立对应":unresolvedSelections.includes(t.number)?"待审核，不能提交":"保持未关联",evidence:reason+"；"+physicalDetail(sample)};
  }
  const localOperationFacts=(plan?.tracks??[]).filter(t=>t.number>0).map(localOperation);
  const externalOperationFacts:CUEOperation[]=externalOperations.map(({sample,row})=>{
    const candidate=row??externalRow(sample.number),target=candidate&&currentExternal?externalTargetLabel(currentExternal,medium,candidate):externalMappings[sample.number]?"原目标已失效 · Track MBID "+externalMappings[sample.number]:"未选择";
    const reason=row?(externalManual(sample.number,row)?"人工跨曲位已审核，待最终确认":"已明确选择，待最终确认"):unresolvedExternal.includes(sample.number)?"已选目标尚未取得审核资格":sample.reason??(externalMappings[sample.number]===""?"主动保持未关联":candidate?"待逐项审核":"未匹配或位置证据不可确认");
    const targetSummary=candidate?(row?"":"候选 · ")+"碟 "+medium+" / 轨 "+(candidate.raw_position??"未知")+" · "+(candidate.external_title??"标题未提供"):externalMappings[sample.number]?"原目标已失效":"未选择";
    const reasonSummary=reason+(candidate&&!externalManual(sample.number,candidate)?"；"+externalEvidenceText(candidate):"");
    return {source:"CUE 轨 "+sample.number+" · "+sourceTitle(sample.number),target,targetSummary,reasonSummary,selected:!!row,operation:row?"建立对应":unresolvedExternal.includes(sample.number)?"待审核，不能提交":"保持未关联",evidence:reason+"；"+physicalDetail(sample)};
  });
  function operationTable(facts:CUEOperation[]){return <Table headers={["来源曲目","目标","本次操作","审核说明及 FILE 身份"]} rows={facts.map(v=>[v.source,v.target,v.operation,v.evidence])}/>;}
  function coverageControl(){return <><Field label="CUE 归属声明"><select disabled={locked} value={coverage} onChange={e=>{setCoverage(e.target.value);changed();}}><option value="unknown">未确认整版归属</option><option value="partial">部分归属</option><option value="whole">明确声明整版归属</option></select></Field><p className="text-sm text-muted-foreground">整版归属由用户独立声明，不从曲目选择数量推导。</p></>;}
  function approve(){
    if(locked||!plan||previewRequired||unresolvedSelections.length||partialPending||!ack||approved)return;
    setError("");
    if(kind==="musicbrainz"){
      if(!currentExternal||currentExternal.existing_release_id||!currentExternal.review_key||!compared||externalRefreshRequired||unresolvedExternal.length){setError("请先审核明确的外部发行与目标碟");return;}
      const selected=externalOperations.flatMap(({sample,row})=>row?[externalMapping(sample.number,row)]:[]);
      const ext=currentExternal.import;
      onDraft({ack:true,plan:plan.request,token:plan.token,coverage,mappings:[],...(partial?{unassociated:disposition}:{}),external:{release_mbid:ext.source.id,evidence_key:ext.evidence_key,review_key:currentExternal.review_key,edition_fields:editionFields,medium_position:medium,mappings:selected}},externalEditionLabel(ext.source)+" · 碟 "+medium,{fields:[["发行名称",ext.source.title],...editionSummary(currentExternal.edition_options??[],editionFields),["目标碟",String(medium)],["编码",plan.decoded_encoding]],tracks:externalOperationFacts},plan.samples.filter(t=>t.number>0&&externalMappings[t.number]==="").map(t=>t.number));
      setApproved(true);return;
    }
    if(kind==="new"&&(!activeAdditions.length||!title.trim()||!plan.draft_release||!plan.draft_disc||discNumber&&!/^[1-9]\d*$/.test(discNumber)||date&&!/^\d{4}(-\d{2}){0,2}$/.test(date))){setError("请审核发行标题、日期、碟号与明确录入曲目");return;}
    let registration:RegistrationInput|undefined;
    if(activeAdditions.length){
      registration={additions:activeAdditions,adopted_fields:activeFields.filter(v=>initial[fieldKey(v)]).map(({track_number,field,lines,values})=>({track_number,field,lines,...(values?{values}:{})})),adopted_credits:selectedCredits};
      if(kind==="new"){
        registration.new_release={...plan.draft_release!,title:initial["0:title"]?title:title.trim(),release_date:date.trim()||null};
        registration.new_disc={...plan.draft_disc!,number:discNumber?Number(discNumber):null,raw_number:discNumber||null};
      }
    }
    const label=(plan.target?.release.title??title)+" · CUE · 碟 "+(plan.target?.disc.number??(discNumber||"未知"));
    onDraft({ack:true,plan:plan.request,token:plan.token,coverage,mappings:activeMappings,registration,...(partial?{unassociated:disposition}:{})},label,{fields:[["发行名称",registration?.new_release?.title??plan.target?.release.title??title],["日期",registration?.new_release?.release_date??plan.target?.release.release_date??"未知"],["目标碟",String(plan.target?.disc.number??(discNumber||"未知"))],["编码",plan.decoded_encoding],["本次署名",selectedCredits.map(c=>(c.track_number?"曲目 "+c.track_number:"发行")+"："+c.value+(c.new_artist?"（待新建 "+c.new_artist.name+" · 本次身份 "+c.new_artist.key+"）":"（已有身份 #"+c.artist_id+"）")).join("；")||"未采用"],["CUE 来源",files.find(f=>f.location_id===plan.request.cue.location_id)?.relative_path??"未知"],["音频来源",plan.audio_evidence.map((v,i)=>v.path+" · "+(plan.source_formats?.[i]??"flac").toUpperCase()).join("；")]],tracks:localOperationFacts});
    setApproved(true);
  }
  const summary=<section aria-label="CUE 来源与目标摘要" className="cue-workspace-summary">
      <div className="min-w-0 space-y-1 rounded-md border border-border p-3">
        <h3 className="font-medium">原始来源 · CUE</h3>
        <p className="break-all text-sm">{cue?.relative_path??"尚未明确选择 CUE"}</p>
        {cue&&section!=="tracks"&&<p className="text-xs text-muted-foreground break-all">原始资源 #{cue.original_file_id} · 位置 #{cue.location_id} · 版本 #{cue.version_id}</p>}
        <p className="text-sm">{inspection?inspection.files.length+" 个 FILE · "+inspection.document.tracks.filter(t=>t.kind.toUpperCase()==="AUDIO").length+" 个 AUDIO 声明 · "+inspection.decoded_encoding:"FILE 和曲目数量待读取"}</p>
        <p className={"text-sm"+(inspection&&(inspection.document.issues.length||!compatible)?" product-review-warning":"")}>{inspection?(inspection.document.issues.length?"CUE 声明存在问题，需核查":"CUE 文本已读取")+" · "+(compatible?"FILE 已明确绑定":"FILE 来源尚需核查"):"CUE 文本尚未读取"}</p>
        {inspection&&<details><summary className="text-xs">FILE 来源证据</summary>{cue&&section==="tracks"&&<p className="text-xs break-all">CUE 原始资源 #{cue.original_file_id} · 位置 #{cue.location_id} · 版本 #{cue.version_id}</p>}{inspection.files.map((f,i)=>{const chosen=selected[i];return <div key={i} className="text-xs break-all"><strong>FILE {f.reference} → </strong>{chosen?<>{chosen.path} · 原始资源 #{chosen.source.original_file_id} · 位置 #{chosen.source.location_id} · 版本 #{chosen.source.version_id}</>:"未绑定"}</div>;})}</details>}
      </div>
      <div className="min-w-0 space-y-1 rounded-md border border-border p-3">
        <h3 className="font-medium">正式目标与预览</h3>
        {kind==="existing"&&release&&disc&&disc.release_id===release.id?<><p className="break-all text-sm">{release.title} · {release.edition??"版本未提供"} · 碟 {disc.number??disc.raw_number??"编号未知"}</p>{section!=="tracks"?<p className="text-xs text-muted-foreground">发行 #{release.id} · 碟片 #{disc.id}</p>:<details><summary className="text-xs">目标登记身份</summary><p className="text-xs">发行 #{release.id} · 碟片 #{disc.id}</p></details>}</>:kind==="musicbrainz"&&currentExternal&&!currentExternal.existing_release_id&&compared?<><p className="break-all text-sm">{externalEditionLabel(currentExternal.import.source)} · 碟 {medium}</p>{section!=="tracks"?<p className="text-xs break-all text-muted-foreground">Release MBID：{currentExternal.import.source.id}</p>:<details><summary className="text-xs">外部发行身份</summary><p className="text-xs break-all">Release MBID：{currentExternal.import.source.id}</p></details>}</>:kind==="new"&&plan?<p className="break-all text-sm">待登记：{title||"标题未提供"} · 碟 {discNumber||"编号待确认"}</p>:<p className="text-sm">尚未明确选择正式目标发行及碟片。</p>}
        <p className={"text-sm"+(previewRequired||externalRefreshRequired?" product-review-warning":"")}>{previewRequired?"来源或目标证据需重新预览":externalRefreshRequired?"当前对应有变更，提交计划待重验":plan?"已取得当前固定采样计划（尚未提交）":"尚未生成当前固定采样计划"}</p>
        <div className="cue-summary-actions">{section==="tracks"&&<Button variant="outline" disabled={locked} onClick={onShowEdition}>返回 CUE 发行识别</Button>}{plan&&<details><summary className="text-xs">{previewRequired?"旧预览标识（不可提交）":externalRefreshRequired?"当前证据标识（提交待重验）":"当前预览标识"}</summary><p className="break-all text-xs">{plan.token}</p></details>}</div>
      </div>
    </section>;
  return <section aria-label="未登记 CUE 集中审核" className="cue-review-workspace space-y-3">
    {summaryHost?createPortal(summary,summaryHost):!summaryInHostOnly?summary:null}
    {form&&!resume&&!plan&&!inspection&&<p role="status">已保存最新 CUE 来源及目标输入；需重新读取 FILE 并生成固定采样计划，不恢复旧计划。</p>}
    <div hidden={section!==(separateMembers?"members":"edition")} className="space-y-3">
      <h3 className="font-medium">CUE 来源与 FILE 绑定</h3>
      <p className="text-sm text-muted-foreground">仅使用当前审核成员；先核对每个 FILE 引用，再选择目标发行及碟片。采样规划不写入。</p>
      <fieldset disabled={locked} className="grid gap-2 sm:grid-cols-2">
        <Field label="CUE 文件"><select aria-label="CUE 文件" value={cueID} onChange={e=>{setCueID(e.target.value);setPartialOmitted([]);onInspection?.(undefined);setInspection(undefined);setBindings({});invalidate();}}><option value="">明确选择</option>{cues.map(v=><option key={v.location_id} value={v.location_id}>{v.relative_path}</option>)}</select></Field>
        <Field label="CUE 编码"><select aria-label="CUE 编码" value={encoding} onChange={e=>{setEncoding(e.target.value);onInspection?.(undefined);setInspection(undefined);setBindings({});invalidate(false);}}><option value="">自动（歧义时明确选择）</option>{cueEncodings.map(v=><option key={v}>{v}</option>)}</select></Field>
        <Button disabled={!cue} onClick={()=>void inspect()}>读取 CUE 与 FILE 来源</Button>
        <Field label="CUE 间隙策略"><select aria-label="CUE 间隙策略" value={mode} onChange={e=>{setMode(Number(e.target.value));invalidate(false);}}><option value={0}>追加到前一轨（默认）</option><option value={1}>附加到后一轨</option><option value={2}>排除间隙</option></select></Field>
      </fieldset>
      {inspection&&<>
        <p>{original("TITLE")||"标题未知"} · {original("PERFORMER")||"署名未知"} · {inspection.decoded_encoding} · {inspection.document.tracks.length} 个原始轨位</p>
        <Table headers={["FILE","选定来源","状态"]} rows={inspection.files.map((f,i)=>[f.reference,<select aria-label={"绑定 FILE "+f.reference} disabled={locked} value={bindings[i]??""} onChange={e=>{const value=e.target.value;setSourceBlocks(old=>cue?replaceCUEBlock(old,source(cue),value?explicitlyRebindFile(old.find(b=>equal(b.cue,source(cue))),i,candidates(f).find(v=>String(v.source.location_id)===value)?.source):inspectedCUEBlock(old.find(b=>b.cue.original_file_id===cue.original_file_id),source(cue),inspection.cue_sha256,inspection.files.map((_,j)=>j===i?value:bindings[j]??""))):old);setBindings(old=>({...old,[i]:value}));invalidate(false,i);}}><option value="">明确选择</option>{candidates(f).map(v=><option key={v.source.location_id} value={v.source.location_id}>{v.path}</option>)}</select>,sourceBlock&&cue&&equal(sourceBlock.cue,source(cue))&&sourceBlock.bindings.some(b=>b.index===i)?"来源需重新核查；明确重绑后重新预览":selected[i]?"已选成员":candidates(f).length?"需选择":"无当前成员中的可用来源"])}/>
        {onAddMember&&inspection.files.some(f=>f.candidates.some(v=>v.state==="candidate"&&!files.some(a=>a.location_id===v.source.location_id)))&&<details open><summary>补充 FILE 建议成员</summary><Table headers={["FILE","登记来源","操作"]} rows={inspection.files.flatMap((f,i)=>f.candidates.flatMap((v,j)=>v.state==="candidate"&&!files.some(a=>a.location_id===v.source.location_id)?[[f.reference,v.path,<Button variant="outline" disabled={locked} onClick={()=>onAddMember(v.source)}>{files.some(a=>a.original_file_id===v.source.original_file_id)?"加入替代位置，随后排除重复成员":"加入 CUE 建议成员"} #{i+1}.{j+1}</Button>]]:[]))}/></details>}
        {!compatible&&<p role="alert">FILE 来源未完整、唯一绑定。请明确调整档案成员；不从 CUE 文本打开任意路径。</p>}
        {separateMembers&&<Button disabled={locked||!compatible} onClick={onShowEdition}>继续发行识别</Button>}
      </>}
    </div>
    <div hidden={section!=="edition"} className="space-y-3">
      {separateMembers&&<h3 className="font-medium">CUE 发行识别</h3>}
      {separateMembers&&!compatible&&<p role="status">先在档案成员标签读取 CUE 并明确 FILE 来源。</p>}
      {inspection&&<><div className="flex flex-wrap gap-2"><Button disabled={locked||kind==="existing"} variant={kind==="existing"?"default":"outline"} onClick={()=>{setKind("existing");invalidate();}}>采用已有 CUE 发行</Button><Button disabled={locked||kind==="new"} variant={kind==="new"?"default":"outline"} onClick={()=>{setKind("new");setRelease(undefined);setDisc(undefined);invalidate();}}>审核 CUE 新发行资料</Button><Button disabled={locked||kind==="musicbrainz"} variant={kind==="musicbrainz"?"default":"outline"} onClick={()=>{setKind("musicbrainz");setRelease(undefined);setDisc(undefined);invalidate();}}>MusicBrainz CUE 发行识别</Button></div>
        {kind==="existing"&&<CUEEditionComparison key={inspection.cue_sha256+":"+inspection.decoded_encoding} document={inspection.document} query={query} onQuery={setQuery} release={release} disc={disc} onTarget={(r,d)=>{setRelease(r);setDisc(d);invalidate();}} disabled={locked}/>}
        <Button disabled={locked||!compatible||(kind==="existing"&&!disc)} onClick={()=>void preview()}>{kind==="musicbrainz"?"预览 CUE 固定采样":"预览固定采样与曲目对应"}</Button>
        {kind==="musicbrainz"&&plan&&<><MusicBrainzQuery key={plan.token} controlledQuery={{value:resolveCUEQuery(externalQueryScope,plan.document.fields,externalQuery),defaults:cueQueryDefaults(plan.document.fields),onChange:query=>{setExternalQuery({scope:externalQueryScope,query});setDirty(true);}}} selectedReleaseID={null} openRelease={()=>{}} selectBinding={()=>{}} ungroupedContext={{cuePlan:{plan:plan.request,token:plan.token},local:{title:original("TITLE"),release_date:original("REM DATE")||original("DATE")||null,catalog_number:original("CATALOG")||null},localArtist:original("PERFORMER"),localTracks:plan.samples.filter(t=>t.number>0).map(t=>({key:String(t.number),disc:null,track:t.number,position:String(t.number),title:plan.document.tracks.find(v=>v.number===t.number)?.fields.find(v=>v.key==="TITLE")?.value,duration:sampleDuration(t.samples,plan.rate)})),disabled:locked,onInvalidate:()=>{setExternalRefreshRequired(true);changed();},onReview:(v:UngroupedCUEMBPreview,suggestedMedium?:number)=>{const latest=latestExternalReview.current;if(!reviewMounted.current||latest.disabled||latest.plan!==plan||latest.currentExternal!==currentExternal||latest.medium!==medium||latest.externalMappings!==externalMappings||v.plan_token!==plan.token)return;initializeExternal(v,suggestedMedium??(currentExternal?.import.source.id===v.import.source.id?medium:0));if(!v.existing_release_id)(onShowBasic??onShowTracks)();}}}/>{currentExternal?.existing_release_id&&<p role="status">已有本地发行 #{currentExternal.existing_release_id} 绑定此外部身份，请转入“采用已有 CUE 发行”，不会重复创建。</p>}</>}
      </>}
    </div>
    {section==="basic"&&kind==="musicbrainz"&&currentExternal&&!currentExternal.existing_release_id&&<section aria-label="CUE 发行资料工作区" className="space-y-2">
      <Field label="MusicBrainz 目标碟"><select disabled={locked} value={medium||""} onChange={e=>initializeExternal(currentExternal,Number(e.target.value))}><option value="">明确选择碟片</option>{currentExternal.comparisons.map(v=><option key={v.medium_position} value={v.medium_position}>碟 {v.medium_position}</option>)}</select></Field>
          {editionNotice&&<p role="status">{editionNotice}</p>}<EditionSelectionPanel title={currentExternal.import.release.title} options={currentExternal.edition_options??[]} selected={editionFields} local={{release_date:original("REM DATE")||original("DATE"),catalog_number:original("CATALOG")}} disabled={locked||previewRequired} onChange={v=>{setEditionFields(v);setEditionNotice("");changed();}}/>
      {!compared&&<p role="status">先明确目标碟，再继续审核曲目。</p>}
    </section>}
    {section==="basic"&&kind==="new"&&plan&&<section aria-label="CUE 新发行资料工作区" className="space-y-2">
        {kind==="new"&&<fieldset disabled={locked} className="grid gap-2 sm:grid-cols-2"><Field label="CUE 新发行标题"><Input value={title} onChange={e=>{setTitle(e.target.value);setInitial(old=>({...old,"0:title":false}));changed();}}/></Field><Field label="CUE 新发行日期"><Input value={date} onChange={e=>{setDate(e.target.value);setInitial(old=>({...old,"0:release_date":false}));changed();}}/></Field><Field label="CUE 新碟编号"><Input value={discNumber} onChange={e=>{setDiscNumber(e.target.value);changed();}} placeholder="未知则留空"/></Field></fieldset>}
        {activeFields.some(v=>v.track_number===0)&&<details><summary>采用原始字段与来源凭据</summary><Table headers={["来源字段","原始值","采用"]} rows={activeFields.filter(v=>v.track_number===0).map(v=>[(v.track_number?"曲目 "+v.track_number:"发行")+" · "+v.field,v.value||v.values?.join("；")||"未知",<input type="checkbox" aria-label={"采用 CUE 字段 "+fieldKey(v)} checked={!!initial[fieldKey(v)]} disabled={locked} onChange={e=>{setInitial(old=>({...old,[fieldKey(v)]:e.target.checked}));if(e.target.checked){if(v.field==="title"){if(v.track_number)setTitles(old=>({...old,[v.track_number]:v.value}));else setTitle(v.value);}if(v.field==="release_date")setDate(v.value);}changed();}}/>])}/></details>}
        {activeCredits.some(v=>v.track_number===0)&&<details><summary>明确采用原始署名</summary><p className="text-sm text-muted-foreground">原始署名仅证明文字。选择已有身份或明确新建；同名不自动合并，最终导入前不写入。</p>{activeCredits.filter(v=>v.track_number===0).map(cueArtistChoice)}</details>}
    </section>}
    {section==="tracks"&&<>
      {resume&&!plan&&<Button variant="outline" disabled={locked} onClick={()=>void restore()}>核查并恢复原 CUE 对应</Button>}
      {resumeNotice&&<p role="status" className="text-xs text-muted-foreground">{resumeNotice}</p>}
      {plan&&plan.audio_evidence.length>1&&<section aria-label="FILE 来源核查" className="space-y-2">
        {!partial&&<Button variant="outline" disabled={locked} onClick={()=>void checkFiles()}>核查 FILE 来源</Button>}
        {fileReport&&<><Table headers={["FILE 来源","核查结果"]} rows={fileReport.files.map(f=>[f.path,f.state==="verified"?((plan.source_formats?.[f.index]??"flac")==="flac"?"实际帧证据一致":"实际容器证据一致"):"来源需重新核查"])}/>{fileReport.global_blocked?<p role="alert">没有可独立确认的曲目，不能部分提交。</p>:fileReport.files.some(f=>f.state==="requires_recheck")&&<Button disabled={locked} onClick={()=>void continuePartial()}>按有效 FILE 来源继续审核</Button>}</>}
        {partial&&<><p role="alert">局部采样计划：{plan.request.excluded_audio!.map(i=>plan.audio_evidence[i].path).join("；")} 仍待核查。排除不代表来源已恢复。</p><p>请逐项处理未关联曲目；有效来源的已审核对应保持独立。再次绑定须返回档案成员明确选择来源。</p><Table headers={["曲目","来源状态","明确处置"]} rows={plan.samples.filter(t=>t.number>0&&!partialMapped.includes(t.number)).map(t=>["CUE 轨 "+t.number+" · "+sourceTitle(t.number),t.confirmable?"未完成对应":"来源需重新核查",partialOmitted.includes(t.number)?"保持未关联":<Button variant="outline" disabled={locked} onClick={()=>omitPartial(t.number)} aria-label={"保持未关联 CUE 曲目 "+t.number}>保持未关联</Button>])}/>{partialPending&&<p role="status">至少一首有效对应及全部其他曲目的明确处置完成后，才能最终确认。</p>}</>}
      </section>}
      {!plan?<><p>先完成 CUE 来源、目标及固定采样预览。</p>{!inspection&&<Button variant="outline" disabled={locked} onClick={()=>void inspect()}>重新读取 CUE 来源</Button>}{inspection&&kind==="musicbrainz"&&<Button variant="outline" disabled={locked} onClick={onShowEdition}>前往发行识别</Button>}{inspection&&compatible&&kind==="existing"&&release&&disc&&<Button disabled={locked} onClick={()=>void preview()}>重新预览当前 CUE 对应</Button>}</>:kind==="musicbrainz"?<>
        {!currentExternal||currentExternal.existing_release_id?<div><p>先审核明确的外部发行版本。</p><Button variant="outline" disabled={locked} onClick={onShowEdition}>前往发行识别</Button></div>:<section aria-label="CUE 外部发行曲目对应" className="space-y-2">
          <div className="tf-task-context"><span className="text-xs text-muted-foreground">已选 {editionFields.length} 项发行资料 · 目标碟 {medium||"未选"}</span><div className="tf-task-context-actions"><Field label="MusicBrainz 目标碟"><select disabled={locked} value={medium||""} onChange={e=>{initializeExternal(currentExternal,Number(e.target.value));onShowBasic?.();}}><option value="">明确选择碟片</option>{currentExternal.comparisons.map(v=><option key={v.medium_position} value={v.medium_position}>碟 {v.medium_position}</option>)}</select></Field>{onShowBasic&&<Button variant="outline" disabled={locked} onClick={onShowBasic}>修改资料采用</Button>}{compared&&<Button variant="outline" disabled={locked} onClick={()=>void refreshExternalReview()}>重新预览外部 CUE 对应</Button>}</div></div>
          {editionNotice&&<p role="status">{editionNotice}</p>}
          {compared&&<>
            {externalRefreshRequired&&<p role="alert">对应草稿已变化，提交计划和 ACK 待重新核验。审核所选曲目时将完成必要重验，其他指纹一致的已审核曲目不必重复审核。</p>}
            <CUETrackWorkspace {...workspaceProps} rows={externalRows} actions={<>{strongSelected.some(n=>!externalRow(n)||!isExternalReviewed(n,externalRow(n)!))&&<Button variant={batchTracks.length?"outline":"default"} disabled={locked} onClick={()=>reviewStrongBatch(strongSelected)}>审核全部已预选强匹配（{strongSelected.length} 首）</Button>}{batchStrong.available.some(n=>!Object.hasOwn(externalMappings,n))&&<Button variant="outline" disabled={locked} onClick={selectStrongBatch}>选择强匹配（{batchStrong.available.filter(n=>!Object.hasOwn(externalMappings,n)).length} 首）</Button>}{batchTracks.length>0&&<><Button disabled={locked||!batchStrong.selected.some(n=>!externalRow(n)||!isExternalReviewed(n,externalRow(n)!))} onClick={()=>reviewStrongBatch(batchStrong.selected)}>审核所选强匹配（{batchStrong.selected.length} 首）</Button><span role="status" className="text-sm">本次批量审核纳入 {batchStrong.selected.length} 首，排除 {batchStrong.excluded.length} 首（未选对应、非强匹配或目标已占用）；排除项须明确处理。</span><Button variant="outline" disabled={locked||previewRequired||!manualNumbers.length} onClick={reviewManualBatch}>人工确认所选可对应（{manualNumbers.length} 首）</Button><span role="status" className="text-sm">人工审核范围：{manualNumbers.length} 首{manualNumbers.length?"（曲目 "+manualNumbers.join("、")+"）":""}；仅当前筛选内明确选择的唯一目标，不改变强匹配资格。筛选外 {batchTracks.length-manualScope.length} 首不处理。</span>{manualScope.some(n=>!manualChoices[n])&&<details><summary>人工审核排除原因</summary>{manualScope.filter(n=>!manualChoices[n]).map(n=><p key={n}>曲目 {n}：{allManual.blocked[n]??"当前证据不可确认"}</p>)}</details>}<Button variant="outline" disabled={locked||!batchTracks.some(n=>externalMappings[n])} onClick={()=>{setExternalMappings(old=>({...old,...Object.fromEntries(batchTracks.map(n=>[n,""]))}));setExternalReviewed(old=>Object.fromEntries(Object.entries(old).filter(([n])=>!batchTracks.includes(Number(n)))));setExternalRefreshRequired(true);changed();}}>清除所选对应</Button></>}</>}/>
            {detailTrack!==undefined&&(()=>{const sample=plan.samples.find(t=>t.number===detailTrack),row=externalRow(detailTrack),raw=plan.document.tracks.find(t=>t.number===detailTrack);if(!sample)return null;
              return <section className="cue-track-inspector" aria-label="当前 CUE 曲目详情">
                <div className="flex flex-wrap justify-between items-center gap-2"><h3 ref={inspectorTitle} tabIndex={-1} className="font-medium">曲目 {sample.number} · {sourceTitle(sample.number)}</h3><Button variant="outline" onClick={()=>{restoreFocus.current=true;setDetailTrack(undefined);}}>收起曲目详情</Button></div>
                <div className="grid gap-3 sm:grid-cols-2"><div><h4 className="font-medium">来源证据</h4><p>原始 TITLE：{sourceTitle(sample.number)}</p><p>原始 PERFORMER：{raw?.fields.filter(f=>f.key==="PERFORMER").map(f=>f.value).join("；")||"未提供"}</p><p>实际来源时长：{sampleDuration(sample.samples,plan.rate)} · {plan.rate} Hz</p></div><div><h4 className="font-medium">目标证据</h4><p>{row?(row.raw_position??"未知")+" · "+(row.external_title??"标题未提供"):"无唯一可确认目标"}</p><p>目标时长：{row?.external_duration_ms==null?"未提供 / 未比对":sampleDuration(row.external_duration_ms,1000)}</p>{row&&<p className="break-all text-xs">Track MBID：{row.external_track_id}</p>}{row&&<p>{externalManual(sample.number,row)?"人工跨曲位：请依据当前来源与目标实际资料判断；原标题和时长同位置比较结果不沿用。":externalEvidenceText(row)}</p>}</div></div>
                <div className="cue-inspector-controls"><Field label={"外部 CUE 目标曲目 "+sample.number}><select aria-label={"外部 CUE 目标曲目 "+sample.number} disabled={locked||!sample.confirmable} value={externalMappings[sample.number]??""} onChange={e=>chooseExternalTrack(sample.number,e.target.value)}><option value="">不关联</option>{externalMappings[sample.number]&&!externalOptions(sample.number).some(v=>v.external_track_id===externalMappings[sample.number])&&<option value={externalMappings[sample.number]} disabled>原目标已失效</option>}{externalOptions(sample.number).map(v=><option key={v.external_track_id} value={v.external_track_id} disabled={Object.entries(externalMappings).some(([n,id])=>Number(n)!==sample.number&&id===v.external_track_id)}>{v.raw_position??"位置未知"} · {v.external_title??"标题未提供"}</option>)}</select></Field><label className="flex gap-2"><input type="checkbox" aria-label={"固定外部 CUE 曲目 "+sample.number} disabled={locked||!row} checked={!!row&&externalMappings[sample.number]===row.external_track_id} onChange={e=>chooseExternalTrack(sample.number,e.target.checked?row!.external_track_id!:"")}/>选择固定此曲目</label>{!!externalMappings[sample.number]&&<><Button variant="outline" disabled={locked||previewRequired||!row||externalMappings[sample.number]!==row.external_track_id||isExternalReviewed(sample.number,row)} onClick={()=>reviewExternalTrack(sample.number)}>确认此外部曲目对应</Button><Button variant="outline" disabled={locked} onClick={()=>chooseExternalTrack(sample.number,"")}>取消此对应</Button></>}</div>
                {!externalMappings[sample.number]&&externalMappings[sample.number]!==""&&<Button variant="outline" disabled={locked} onClick={()=>chooseExternalTrack(sample.number,"")}>保持未关联</Button>}
                {externalMappings[sample.number]===""&&<p className="text-sm">已明确保持未关联；不会恢复旧选择，也不会解除来源或目标阻断。</p>}
                {!row&&<p className="product-review-warning">当前服务端证据不允许建立对应；保持未关联，不改用其他碟或猜测曲位。</p>}
                {physicalEvidence(sample,sample.number)}
              </section>;
            })()}
            {!!plan.hidden?.length&&<details><summary>独立 HTOA / 隐藏区间</summary><Table headers={["FILE / 实际来源","采样边界","时长"]} rows={plan.hidden.map(span=>[fileEvidence(span),"["+span.Start+", "+span.End+") · "+plan.rate+" Hz",sampleDuration(span.End-span.Start,plan.rate)])}/><p>不计入正式曲目，不自动登记。</p></details>}
          </>}
          {currentExternal.import.warnings.slice(1).map((v,i)=><p key={i} className="text-sm">{v}</p>)}
          {compared&&<section className="cue-track-inspector" aria-label="CUE 外部最终操作预览">
            <h3 className="font-medium">本次审核结果</h3>
            <p>拟建立对应 {externalCount} 首 · 保持未关联 {Math.max(0,externalOperations.length-externalCount-(unresolvedExternal.length-missingExternal.length))} 首 · 已选待审核 {unresolvedExternal.length} 首</p>
            {!externalCount&&!unresolvedExternal.length&&<p>本次仅确认外部发行，不关联任何音源；不同于仅登记原始资源。</p>}
            {coverageControl()}
            <details><summary>展开逐曲目操作预览</summary>{operationTable(externalOperationFacts)}</details>
          </section>}
          <details><summary>完整外部来源证据</summary><pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(currentExternal.import.source,null,2)}</pre></details>
          {!!missingExternal.length&&<section aria-label="已消失的外部来源曲位" className="product-review-warning"><p>原来源曲位已消失，不能沿用原对应。请明确取消后继续审核。</p>{missingExternal.map(n=><div key={n}><span>原 CUE 曲目 {n} · 目标 Track MBID：{externalMappings[n]}</span><Button variant="outline" disabled={locked} onClick={()=>chooseExternalTrack(n,"")}>取消已失效的外部曲目 {n} 对应</Button></div>)}</section>}
          {!!unresolvedExternal.length&&<p role="alert">已选但尚未审核：{unresolvedExternal.join("、")}。须完成审核或取消对应。</p>}
          <label className="flex items-start gap-2 text-sm"><input type="checkbox" disabled={locked||previewRequired||!compared||externalRefreshRequired||!!unresolvedExternal.length||partialPending} checked={ack} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/>我已审核当前 CUE 来源、外部发行、目标碟及明确选择，包括资料采用。</label>
          <Button disabled={locked||previewRequired||!ack||!compared||externalRefreshRequired||!!unresolvedExternal.length||partialPending||approved} onClick={approve}>{externalCount?`确认外部发行及所选 ${externalCount} 首对应`:"确认外部发行（不关联音源）"}</Button>{approved&&<p role="status">外部发行及对应已审核，尚未提交。</p>}
        </section>}
      </>:<>
        <h3 className="font-medium">CUE 曲目对应 · {plan.target?.release.title??(title||"新发行")}</h3>
        <p className="text-sm">{plan.audio_evidence.map((v,i)=>v.path+" · "+(plan.source_formats?.[i]??"flac").toUpperCase()).join("；")} · {plan.rate} Hz / {plan.bits} bit · {plan.samples.filter(t=>t.number>0).length} 个采样轨位；目标时长未提供，未比对。</p>
        {!!plan.hidden?.length&&<p>隐藏区间 / HTOA 独立保留，不作为正常正式曲目。</p>}
        {kind==="new"&&<p className="text-sm">发行资料：{title||"未填写标题"} · {date||"日期未知"} · 碟 {discNumber||"未知"}。{onShowBasic&&<Button variant="outline" disabled={locked} onClick={onShowBasic}>修改发行资料</Button>}</p>}
        <p className="text-sm text-muted-foreground">明确已有目标；建议预选只在单轨证据充分时提供。已有活动音源不覆盖；新增轨位由你选择后登记并固定。</p>
        {previewRequired&&<p role="alert">映射已变化，旧预览和 ACK 已失效。重新预览后仍须明确审核人工选择。</p>}
        <Button variant="outline" disabled={locked||!compatible} onClick={()=>void preview()}>重新预览当前 CUE 对应</Button>
        <CUETrackWorkspace {...workspaceProps} rows={localRows} actions={<><Button variant="outline" disabled={locked||previewRequired||!batchTracks.length} onClick={reviewBatch}>审核所选曲目</Button><Button variant="outline" disabled={locked||!batchTracks.some(n=>mappings[n]||additions[n])} onClick={()=>{setTrackChoices(old=>batchTracks.reduce((next,n)=>selectCUETrack(next,n,0),old));setAdditions(old=>Object.fromEntries(Object.entries(old).filter(([n])=>!batchTracks.includes(Number(n)))));setPreviewRequired(kind==="existing");changed();}}>清除所选对应</Button><Button variant="outline" disabled={locked} onClick={()=>{setTrackChoices(Object.fromEntries(plan.tracks.map(t=>[t.number,{target:0,status:"unmatched" as const}])));setAdditions({});setPreviewRequired(true);changed();}}>清空对应选择</Button>{plan.tracks.some(t=>t.draft)&&<Button variant="outline" disabled={locked} onClick={()=>{setAdditions(Object.fromEntries(plan.tracks.filter(t=>t.draft).map(t=>[t.number,true])));changed();}}>选择全部可新增曲目</Button>}</>}/>
        {detailTrack!==undefined&&(()=>{const t=plan.tracks.find(v=>v.number===detailTrack),sample=plan.samples.find(v=>v.number===detailTrack),raw=plan.document.tracks.find(v=>v.number===detailTrack),target=mappedTarget(detailTrack);
          if(!t)return null;
          return <section className="cue-track-inspector" aria-label="当前 CUE 曲目详情">
            <div className="flex flex-wrap justify-between items-center gap-2"><h3 ref={inspectorTitle} tabIndex={-1} className="font-medium">曲目 {t.number} · {sourceTitle(t.number)}</h3><Button variant="outline" onClick={()=>{restoreFocus.current=true;setDetailTrack(undefined);}}>收起曲目详情</Button></div>
            <div className="grid gap-3 sm:grid-cols-2"><div><h4 className="font-medium">来源证据</h4><p>原始 TITLE：{sourceTitle(t.number)}</p><p>原始 PERFORMER：{raw?.fields.filter(f=>f.key==="PERFORMER").map(f=>f.value).join("；")||"未提供"}</p><p>实际来源时长：{sample?sampleDuration(sample.samples,plan.rate):"未提供"}</p><p>采样率：{plan.rate} Hz</p></div><div><h4 className="font-medium">目标证据</h4><p>{target?"目标曲目 #"+target.id+" · "+(target.title??"标题未提供"):"尚未选择已登记目标"}</p><p>目标时长未提供，未比对</p><p>{registrationState(t.state)}</p>{sample?.reason&&<p>{sample.reason}</p>}</div></div>
            {<div className="cue-inspector-controls"><div className="min-w-0 flex-1"><h4 className="font-medium">当前曲目操作</h4>{t.draft&&<div className="space-y-1"><label className="flex gap-2"><input type="checkbox" aria-label={"登记并固定 CUE 曲目 "+t.number} checked={!!additions[t.number]} disabled={locked||(partial&&!sample?.confirmable)} onChange={e=>{setPartialOmitted(old=>old.filter(n=>n!==t.number));setAdditions(old=>({...old,[t.number]:e.target.checked}));if(e.target.checked)setTrackChoices(old=>selectCUETrack(old,t.number,0));changed();}}/>登记并固定</label><Input aria-label={"CUE 新曲目标题 "+t.number} disabled={locked||!additions[t.number]} value={titles[t.number]??""} onChange={e=>{setTitles(old=>({...old,[t.number]:e.target.value}));setInitial(old=>({...old,[t.number+":title"]:false}));changed();}}/></div>}{plan.target&&<select aria-label={"CUE 目标曲目 "+t.number} disabled={locked||(!mappings[t.number]&&!sample?.confirmable)} value={mappings[t.number]||""} onChange={e=>chooseTrack(t.number,Number(e.target.value))}><option value="">不关联</option>{!!mappings[t.number]&&!plan.target.tracks.some(v=>v.track.id===mappings[t.number])&&<option value={mappings[t.number]} disabled>原目标 #{mappings[t.number]}（已失效）</option>}{plan.target.tracks.map(v=><option key={v.track.id} value={v.track.id} disabled={!!v.active_links||v.track.number==null||Object.entries(mappings).some(([n,id])=>Number(n)!==t.number&&id===v.track.id)}>{v.track.number??"编号未知"} · {v.track.title??"未知标题"}{v.active_links?"（已占用）":""}</option>)}</select>}</div>{["manual-pending","stale","suggested"].includes(trackChoices[t.number]?.status??"")&&<Button variant="outline" disabled={locked||previewRequired} onClick={()=>reviewTrack(t.number)} aria-label={"审核 CUE 曲目 "+t.number}>完成审核</Button>}</div>}
            {!mappings[t.number]&&!additions[t.number]&&trackChoices[t.number]?.status!=="unmatched"&&<Button variant="outline" disabled={locked} onClick={()=>chooseTrack(t.number,0)}>保持未关联</Button>}
            {trackChoices[t.number]?.status==="unmatched"&&!additions[t.number]&&<p className="text-sm">已明确保持未关联；来源证据仍按当前计划独立核查。</p>}
            {target&&target.number!==t.number&&<p className="product-review-warning">跨曲位人工对应：CUE {t.number} → 目标碟曲目 {target.number}，须明确核查来源和目标。</p>}
            {trackChoices[t.number]?.status==="manual-pending"&&<p className="product-review-warning">新目标已保留，重新预览并明确审核后才进入拟提交集合。</p>}
            {physicalEvidence(sample,t.number)}
          </section>;
        })()}
        {!!plan.hidden?.length&&<details><summary>独立 HTOA / 隐藏区间</summary><Table headers={["FILE / 实际来源","采样边界","时长"]} rows={plan.hidden.map(span=>[fileEvidence(span),"["+span.Start+", "+span.End+") · "+plan.rate+" Hz",sampleDuration(span.End-span.Start,plan.rate)])}/><p>不计入正式曲目，不自动登记。</p></details>}
        {activeFields.some(v=>v.track_number>0)&&<details><summary>采用原始字段与来源凭据</summary><Table headers={["来源字段","原始值","采用"]} rows={activeFields.filter(v=>v.track_number>0).map(v=>[(v.track_number?"曲目 "+v.track_number:"发行")+" · "+v.field,v.value||v.values?.join("；")||"未知",<input type="checkbox" aria-label={"采用 CUE 字段 "+fieldKey(v)} checked={!!initial[fieldKey(v)]} disabled={locked} onChange={e=>{setInitial(old=>({...old,[fieldKey(v)]:e.target.checked}));if(e.target.checked){if(v.field==="title"){if(v.track_number)setTitles(old=>({...old,[v.track_number]:v.value}));else setTitle(v.value);}if(v.field==="release_date")setDate(v.value);}changed();}}/>])}/></details>}
        {!!creditGroups.length&&<details><summary>明确采用原始署名</summary><p className="text-sm text-muted-foreground">按原始文字显示范围，但不按姓名自动合并。明确选择身份才采用；最终导入前不写入。</p><div className="space-y-2">{creditGroups.map(group=><CUECreditBatch key={(plan?.token??"")+":"+group.value} group={group} drafts={sharedArtists} releaseIdentity={releaseCredit?.value===group.value?releaseArtist:undefined} locked={locked||previewRequired} onApply={identity=>applyCreditGroup(group,identity)}/>)}</div><details><summary>逐轨核查、排除与改选</summary>{activeCredits.filter(v=>v.track_number>0).map(cueArtistChoice)}</details></details>}
        <section className="cue-track-inspector" aria-label="CUE 最终操作预览">
          <h3 className="font-medium">本次审核结果</h3>
          <p>拟建立对应 {proposedCount} 首 · 保持未关联 {Math.max(0,plan.tracks.length-proposedCount-(unresolvedSelections.length-missingSelections.length))} 首 · 已选待审核 {unresolvedSelections.length} 首 · 需人工处理 {pendingCount} 首</p>
          {coverageControl()}
          {!!missingSelections.length&&<div role="alert" className="product-review-warning"><p>以下原曲位已不在当前采样计划中，必须明确放弃原对应后才能继续。</p>{missingSelections.map(n=><div key={n} className="flex flex-wrap gap-2 items-center"><span>CUE 原曲目 {n} → 目标 #{trackChoices[n].target}（已失效）</span><Button variant="outline" disabled={locked} onClick={()=>{setTrackChoices(old=>selectCUETrack(old,n,0));changed();}}>放弃原曲目 {n} 对应</Button></div>)}</div>}
          <details><summary>展开逐曲目操作预览</summary>{operationTable(localOperationFacts)}</details>
        </section>
        {!!unresolvedSelections.length&&<p role="alert" className="product-review-warning">已选择但尚未审核的曲目：{unresolvedSelections.join("、")}。请完成审核或明确取消对应，不能直接确认。</p>}
        <p role="status">已有对应 {activeMappings.length} 首，新增并固定 {activeAdditions.length} 首。{!activeMappings.length&&!activeAdditions.length&&kind==="existing"?"仅确认发行归属，不固定音源。":""}</p>
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" disabled={locked||previewRequired||!!unresolvedSelections.length||partialPending} checked={ack} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/>我已审核当前 CUE 来源、目标、采样和明确选择，确认按所列资料提交。</label>
        <Button disabled={locked||previewRequired||!!unresolvedSelections.length||partialPending||!ack||approved||(kind==="new"&&!activeAdditions.length)} onClick={approve}>确认 CUE 发行与曲目对应</Button>{approved&&<p role="status">CUE 发行及对应已审核，尚未提交。</p>}
      </>}
    </>}
    <Status error={error} loading={busy}/>
  </section>;
}
