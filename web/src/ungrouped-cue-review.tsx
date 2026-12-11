import type { ReviewDisplay } from "./import-review-state";
import { useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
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
import { MusicBrainzQuery, externalEditionLabel } from "./musicbrainz-query";
import type { UngroupedCUEMBPreview, UngroupedCUEMBRow } from "./musicbrainz-query";
import { reconcileCUEChoices, selectCUETrack, reviewCUETrack, cueApprovedMappings, restoreCUEChoices } from "./cue-track-review-state";
import type { CUETrackChoices, CUETrackEvidence } from "./cue-track-review-state";

type Candidate={source:ArchiveSource;path:string;match:string;state:string};
type InspectionResult={request:{cue:ArchiveSource;encoding?:string};decoded_encoding:string;cue_sha256:string;document:Inspection["document"];files:{reference:string;state:string;candidates:Candidate[]}[]};
type Plan={request:UngroupedCUEPlanRequest;token:string;decoded_encoding:string;cue_sha256:string;audio_evidence:{path:string;frame_evidence_sha256:string}[];rate:number;bits:number;samples:PreviewTrack[];hidden:Span[]|null;target?:Target;document:Inspection["document"];draft_release?:Release;draft_disc?:Disc;tracks:RegistrationTrack[];initial_fields:CUEInitialField[];initial_credits:CUEPerformerCandidate[]};
const source=(v:FileEntry):ArchiveSource=>({location_id:v.location_id,original_file_id:v.original_file_id,version_id:v.version_id});
const equal=(a:ArchiveSource,b:ArchiveSource)=>a.location_id===b.location_id&&a.original_file_id===b.original_file_id&&a.version_id===b.version_id;
const fieldKey=(v:CUEInitialField)=>v.track_number+":"+v.field;
// 只保存可编辑输入及待核查计划身份，不保存可直接提交的采样证据。
export type CUEEditForm={cueID:string;encoding:string;mode:number;kind:"existing"|"new"|"musicbrainz";query:string;bindings:Record<number,string>;release?:Release;disc?:Disc;token?:string;title:string;date:string;discNumber:string;titles:Record<number,string>;initial:Record<string,boolean>;credits:Record<number,string>;trackChoices?:CUETrackChoices;choiceScope?:string;coverage?:string};

export function UngroupedCUEReview({files,disabled,section,resume,form,onEdit,separateMembers=false,onAddMember,onShowTracks,onShowEdition,onDraft,onInspection,summaryHost,summaryInHostOnly=false}:{files:FileEntry[];disabled:boolean;summaryHost?:HTMLElement|null;summaryInHostOnly?:boolean;resume?:ReviewedUngroupedCUE;form?:CUEEditForm;onEdit:(v:ReviewedUngroupedCUE|undefined,form:CUEEditForm)=>void;section:"basic"|"members"|"edition"|"tracks";separateMembers?:boolean;onAddMember?:(source:ArchiveSource)=>void;onShowTracks:()=>void;onShowEdition:()=>void;onDraft:(v:ReviewedUngroupedCUE|undefined,label?:string,display?:ReviewDisplay)=>void;onInspection?:(v:CandidateCUESummary|undefined)=>void}){
  const cues=files.filter(v=>/\.cue$/i.test(v.relative_path));
  const [cueID,setCueID]=useState(form?.cueID??(resume?String(resume.plan.cue.location_id):cues.length===1?String(cues[0].location_id):""));
  const [encoding,setEncoding]=useState(form?.encoding??resume?.plan.encoding??"");
  const [mode,setMode]=useState(form?.mode??resume?.plan.mode??0);
  const [inspection,setInspection]=useState<InspectionResult>();
  const [bindings,setBindings]=useState<Record<number,string>>(form?.bindings??{});
  const [kind,setKind]=useState<"existing"|"new"|"musicbrainz">(form?.kind??(resume?.external?"musicbrainz":resume?.registration?.new_release?"new":"existing"));
  const [query,setQuery]=useState(form?.query??"");
  const [release,setRelease]=useState<Release|undefined>(form?.release);
  const [disc,setDisc]=useState<Disc|undefined>(form?.disc);
  const [plan,setPlan]=useState<Plan>();
  const [trackChoices,setTrackChoices]=useState<CUETrackChoices>(form?.trackChoices??{});
  const [choiceScope,setChoiceScope]=useState(form?.choiceScope??"");
  const [previewRequired,setPreviewRequired]=useState(false);
  const mappings=Object.fromEntries(Object.entries(trackChoices).map(([n,v])=>[n,v.target])) as Record<number,number>;
  const [external,setExternal]=useState<UngroupedCUEMBPreview>();
  const [medium,setMedium]=useState(0);
  const [externalMappings,setExternalMappings]=useState<Record<number,string>>({});
  const currentExternal=external?.plan_token===plan?.token?external:undefined;
  const compared=currentExternal?.comparisons.find(v=>v.medium_position===medium);
  const eligibleExternal=(row:UngroupedCUEMBRow)=>!!row.cue_number&&!!row.samples&&!!row.external_track_id&&row.position_state==="position_equal";
  const [additions,setAdditions]=useState<Record<number,boolean>>({});
  const [titles,setTitles]=useState<Record<number,string>>({});
  const [title,setTitle]=useState("");
  const [date,setDate]=useState("");
  const [discNumber,setDiscNumber]=useState("");
  const [initial,setInitial]=useState<Record<string,boolean>>({});
  const [credits,setCredits]=useState<Record<number,string>>({});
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
  const candidates=(f:InspectionResult["files"][number])=>f.candidates.filter(v=>v.match==="exact"&&v.state==="candidate"&&files.some(a=>equal(source(a),v.source)));
  const selected=inspection?.files.map((f,i)=>candidates(f).find(v=>String(v.source.location_id)===bindings[i]))??[];
  const compatible=!!cue&&!!inspection&&selected.length>0&&selected.every(v=>!!v)&&new Set(selected.map(v=>v?.source.original_file_id)).size===selected.length;
  const [dirty,setDirty]=useState(false);
  function changed(){setDirty(true);setAck(false);setApproved(false);onDraft(undefined);}
  function invalidateExternal(){changed();setExternal(undefined);setMedium(0);setExternalMappings({});}
  function invalidate(resetTarget=true){setCoverage("unknown");setResumeNotice("");invalidateExternal();setPlan(undefined);setPreviewRequired(false);if(resetTarget){setTrackChoices({});setChoiceScope("");}setAdditions({});setTitles({});setInitial({});setCredits({});setFilter("all");setDetailTrack(undefined);setBatchTracks([]);setError("");}
  function scopeOf(v:Plan){return v.target?v.target.release.id+":"+v.target.disc.id:"";}
  function trackEvidence(v:Plan,suggestions:Record<number,number>={}):CUETrackEvidence[]{
    const sources=[v.request.audio,...(v.request.additional_audio??[])];
    return v.tracks.filter(t=>t.number>0).map(t=>{
      const sample=v.samples.find(x=>x.number===t.number);
      const raw=v.document.tracks.filter(x=>x.number===t.number);
      const deps=[...new Set([...(sample?.spans??[]).map(x=>x.Source),...raw.flatMap(x=>[x.file,...(x.indexes??[]).map(i=>i.file)])].filter((x):x is number=>typeof x==="number"&&x>=0))].sort((a,b)=>a-b);
      const eligible=sample?.confirmable?t.existing.filter(x=>!x.active_links&&x.track.disc_id===v.target?.disc.id&&x.track.number===t.number).map(x=>x.track.id):[];
      return {number:t.number,eligible,suggestion:suggestions[t.number],fingerprint:(id:number)=>JSON.stringify([scopeOf(v),v.request.cue,v.cue_sha256,v.decoded_encoding,v.request.mode,v.rate,v.bits,sample,raw,deps.map(i=>[i,sources[i],v.audio_evidence[i]?.frame_evidence_sha256]),v.target?.tracks.find(x=>x.track.id===id)])};
    });
  }
  function chooseTrack(number:number,target:number){
    if(locked||(mappings[number]??0)===target)return;
    setTrackChoices(old=>selectCUETrack(old,number,target));setPreviewRequired(true);changed();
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
  function original(key:string){const values=[...new Set(inspection?.document.fields.filter(v=>v.key===key).map(v=>v.value)??[])];return values.length===1?values[0]:"";}
  async function inspect(){
    if(locked||running.current||!cue)return;
    running.current=true;setBusy(true);invalidate(false);setInspection(undefined);setBindings({});
    const req={cue:source(cue),encoding};
    try{
      const v=await api<InspectionResult>("/archives/ungrouped-cue-inspect","POST",req);
      if(!equal(v.request.cue,req.cue)||(v.request.encoding??"")!==encoding||!(/^[0-9a-f]{64}$/.test(v.cue_sha256)))throw Error("CUE 资料身份不匹配");
      setInspection(v);
      const single=(key:string)=>{const values=[...new Set(v.document.fields.filter(f=>f.key===key).map(f=>f.value))];return values.length===1&&values[0].trim()?values[0]:undefined;};
      onInspection?.({source:req.cue,state:v.document.issues.length?"document_requires_review":"parsed",encoding:v.decoded_encoding,title:single("TITLE"),artist:single("PERFORMER"),declared_tracks:v.document.tracks.length||undefined,reference_states:v.files.map(f=>f.state)});
      setBindings(Object.fromEntries(v.files.flatMap((f,i)=>{const opts=candidates(f);const prior=bindings[i];return prior===""?[[i,""]]:prior&&opts.some(c=>String(c.source.location_id)===prior)?[[i,prior]]:f.state==="exact"&&opts.length===1?[[i,String(opts[0].source.location_id)]]:[];})));
      const titles=[...new Set(v.document.fields.filter(f=>f.key==="TITLE").map(f=>f.value))];setQuery(titles.length===1?titles[0]:"");
    }catch(e){setError(String(e));}finally{running.current=false;setBusy(false);}
  }
  async function preview(){
    if(locked||running.current||!cue||!inspection||!compatible||(kind==="existing"&&(!release||!disc||disc.release_id!==release.id)))return;
    running.current=true;setBusy(true);changed();setPlan(undefined);setPreviewRequired(true);setError("");setResumeNotice("");
    if(kind!=="existing"){invalidate();setPreviewRequired(true);}
    const audio=selected.map(v=>v!.source);
    const request:UngroupedCUEPlanRequest={cue:source(cue),audio:audio[0],additional_audio:audio.slice(1),target_disc_id:kind==="existing"?disc!.id:0,mode,encoding,show_short_htoa:false};
    try{
      const v=await api<Plan>("/archives/ungrouped-cue-plan","POST",request);
      const q=v.request;
      if(!equal(q.cue,request.cue)||!equal(q.audio,request.audio)||(q.additional_audio??[]).length!==audio.length-1||(q.additional_audio??[]).some((a,i)=>!equal(a,audio[i+1]))||(q.target_disc_id??0)!==request.target_disc_id||q.mode!==mode||(q.encoding??"")!==encoding||q.show_short_htoa!==false||v.cue_sha256!==inspection.cue_sha256||!(/^[0-9a-f]{64}$/.test(v.token))||(v.target?.disc.id??0)!==request.target_disc_id)throw Error("固定 CUE 计划与所选来源或目标不一致");
      if(kind==="existing"&&(!v.target||v.target.release.id!==release!.id||v.target.disc.release_id!==release!.id||v.target.tracks.some(t=>t.track.disc_id!==disc!.id)||v.tracks.some(t=>t.existing.some(e=>e.track.disc_id!==disc!.id||!v.target!.tracks.some(x=>x.track.id===e.track.id)))))throw Error("CUE 目标发行、碟片或曲目所属关系不一致");
      setPlan(v);
      const samePlan=kind==="existing"&&plan?.token===v.token;
      if(!samePlan){
        setAdditions({});setInitial({});setCredits({});
        setTitle(v.draft_release?.title??"");setDate(v.draft_release?.release_date??"");setDiscNumber(v.draft_disc?.number==null?"":String(v.draft_disc.number));
        setTitles(Object.fromEntries(v.tracks.filter(t=>t.draft).map(t=>[t.number,t.draft?.title??""])));
      }
      const unique=inspection.files.every(f=>f.state==="exact"&&candidates(f).length===1);
      const suggested=strongMappings({target:v.target,rate:v.rate,tracks:v.samples},v.document,unique);
      const scope=scopeOf(v);
      setTrackChoices(reconcileCUEChoices(scope&&scope===choiceScope?trackChoices:{},trackEvidence(v,suggested)));
      setChoiceScope(scope);setPreviewRequired(false);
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
      const v=await api<Plan>("/archives/ungrouped-cue-plan","POST",request);
      const q=v.request, qAudio=[q.audio,...(q.additional_audio??[])];
      if(v.token!==resume.token||v.cue_sha256!==inspected.cue_sha256||!equal(q.cue,request.cue)||qAudio.length!==audio.length||qAudio.some((a,i)=>!equal(a,audio[i]))||(q.target_disc_id??0)!==request.target_disc_id||q.mode!==request.mode||(q.encoding??"")!==request.encoding||q.show_short_htoa!==request.show_short_htoa||(v.target?.disc.id??0)!==request.target_disc_id)throw Error("原采样或目标证据已变化");
      if(v.target&&(v.target.disc.release_id!==v.target.release.id||v.target.tracks.some(t=>t.track.disc_id!==v.target!.disc.id)||v.tracks.some(t=>t.existing.some(e=>e.track.disc_id!==v.target!.disc.id||!v.target!.tracks.some(x=>x.track.id===e.track.id)))))throw Error("原目标发行、碟片或曲目所属关系不一致");
      if(resume.mappings.some(m=>!v.samples.some(s=>s.number===m.number&&s.confirmable)||!v.tracks.some(t=>t.number===m.number&&t.existing.some(e=>e.track.id===m.track_id&&!e.active_links))))throw Error("原本地目标已变化或被占用");
      const reg=resume.registration;
      if(reg?.additions.some(t=>!v.tracks.some(x=>x.number===t.number&&!!x.draft)))throw Error("原新增曲位已变化");
      let ext:UngroupedCUEMBPreview|undefined;
      if(resume.external){
        const prior=resume.external;
        ext=await api<UngroupedCUEMBPreview>("/musicbrainz/ungrouped-cue-preview","POST",{release_mbid:prior.release_mbid,plan:request,token:resume.token});
        const comparison=ext.comparisons.find(x=>x.medium_position===prior.medium_position);
        if(ext.existing_release_id||ext.plan_token!==resume.token||ext.import.source.id!==prior.release_mbid||ext.import.evidence_key!==prior.evidence_key||ext.review_key!==prior.review_key||(prior.medium_position===0?prior.mappings.length!==0:!comparison||prior.mappings.some(m=>!comparison.rows.some(x=>eligibleExternal(x)&&x.cue_number===m.number&&x.external_track_id===m.track_mbid))))throw Error("原外部发行、目标碟或曲目证据已变化");
      }
      setCueID(String(request.cue.location_id));setEncoding(request.encoding);setMode(request.mode);
      setKind(form?.token===resume.token?form.kind:resume.external?"musicbrainz":reg?.new_release?"new":"existing");
      setInspection(inspected);setBindings(Object.fromEntries(audio.map((a,i)=>[i,String(a.location_id)])));
      setRelease(v.target?.release);setDisc(v.target?.disc);setPlan(v);
      const restored=restoreCUEChoices(resume.mappings,trackEvidence(v));
      // 恢复旧计划仍须重验；未审核的人工选择只从编辑草稿恢复，不进入正式提交。
      const suggested=strongMappings({target:v.target,rate:v.rate,tracks:v.samples},v.document,inspected.files.every(f=>f.state==="exact"&&candidates(f).length===1));
      setTrackChoices(reconcileCUEChoices(form?.token===resume.token&&form.choiceScope===scopeOf(v)&&form.trackChoices?form.trackChoices:restored,trackEvidence(v,suggested)));
      setChoiceScope(scopeOf(v));setPreviewRequired(false);
      setAdditions(Object.fromEntries((reg?.additions??[]).map(t=>[t.number!,true])));
      setTitles(Object.fromEntries(v.tracks.filter(t=>t.draft).map(t=>[t.number,reg?.additions.some(a=>a.number===t.number)?reg.additions.find(a=>a.number===t.number)?.title??"":t.draft?.title??""])));
      setTitle(reg?.new_release?reg.new_release.title:v.draft_release?.title??"");setDate(reg?.new_release?reg.new_release.release_date??"":v.draft_release?.release_date??"");
      const n=reg?.new_disc?reg.new_disc.number:v.draft_disc?.number;setDiscNumber(n==null?"":String(n));
      setInitial(Object.fromEntries((reg?.adopted_fields??[]).map(f=>[f.track_number+":"+f.field,true])));
      setCredits(Object.fromEntries((reg?.adopted_credits??[]).map(f=>[f.track_number,String(f.artist_id)])));
      if(ext&&resume.external){setExternal(ext);setMedium(resume.external.medium_position);setExternalMappings(Object.fromEntries(resume.external.mappings.map(m=>[m.number,m.track_mbid])));}
      if(form?.token===resume.token){
        setTitle(form.title);setDate(form.date);setDiscNumber(form.discNumber);setTitles(form.titles);setInitial(form.initial);setCredits(form.credits);
      }
      setCoverage(resume.coverage);setAck(false);setApproved(false);setDirty(false);setResumeNotice("原 CUE 采样、目标及选择已核验恢复，仍需明确重新确认。");
    }catch(e){setError(String(e)+"；旧选择未恢复，请重新核查。");}
    finally{running.current=false;setBusy(false);}
  }
  const activeMappings=plan?cueApprovedMappings(trackChoices,trackEvidence(plan),!previewRequired):[];
  const trackStatus=(number:number)=>{const v=trackChoices[number];return v?.status==="manual-pending"?"人工选择 · 待审核":v?.status==="stale"?"证据已变化 · 待审核":v?.status==="suggested"?"自动建议":v?.status==="manual"?"人工审核完成":v?.status==="reviewed"?"已审核":v?.status==="unmatched"?"保持未关联":"待审核";};
  const pendingCount=plan?.tracks.filter(t=>t.number>0&&(!activeMappings.some(m=>m.number===t.number)&&!additions[t.number])&&trackChoices[t.number]?.status!=="unmatched").length??0;
  const activeAdditions=plan?.tracks.filter(t=>additions[t.number]&&t.draft).map(t=>({...t.draft!,title:(initial[t.number+":title"]?titles[t.number]:titles[t.number]?.trim())||null}))??[];
  const activeFields=(plan?.initial_fields??[]).filter(v=>!v.track_number?kind==="new":activeAdditions.some(t=>t.number===v.track_number))??[];
  const activeCredits=(plan?.initial_credits??[]).filter(v=>!v.track_number?kind==="new":activeAdditions.some(t=>t.number===v.track_number))??[];
  // 同一输入提交周期保存最新草稿，防止用户立即刷新时恢复上一次选择。
  useLayoutEffect(()=>{
    if(!dirty||busy||approved||disabled)return;
    let draft:ReviewedUngroupedCUE|undefined;
    if(plan&&!previewRequired){
      const registration=kind!=="musicbrainz"&&(activeAdditions.length||kind==="new")?{
        additions:activeAdditions,
        adopted_fields:activeFields.filter(v=>initial[fieldKey(v)]).map(({track_number,field,lines,values})=>({track_number,field,lines,...(values?{values}:{})})),
        adopted_credits:activeCredits.filter(v=>Number(credits[v.track_number])>0).map(v=>({...v,artist_id:Number(credits[v.track_number])})),
        ...(kind==="new"?{new_release:plan.draft_release,new_disc:plan.draft_disc}:{})
      }:undefined;
      draft={plan:plan.request,token:plan.token,coverage,mappings:activeMappings,registration};
      if(kind==="musicbrainz"&&currentExternal&&!currentExternal.existing_release_id&&currentExternal.review_key){
        const ext=currentExternal.import;
        draft.external={release_mbid:ext.source.id,evidence_key:ext.evidence_key,review_key:currentExternal.review_key,medium_position:medium,mappings:(compared?.rows??[]).filter(v=>eligibleExternal(v)&&externalMappings[v.cue_number!]===v.external_track_id).map(v=>({number:v.cue_number!,track_mbid:v.external_track_id!}))};
      }
    }
    onEdit(draft,{cueID,encoding,mode,kind,query,bindings,release,disc,token:previewRequired?undefined:plan?.token,title,date,discNumber,titles,initial,credits,trackChoices,choiceScope,coverage});
    // 仅依赖用户输入与证据身份，不因父级持久化重渲染重复保存。
  },[dirty,busy,approved,disabled,cueID,encoding,mode,kind,query,bindings,release,disc,plan,trackChoices,choiceScope,previewRequired,additions,titles,title,date,discNumber,initial,credits,external,medium,externalMappings,coverage]);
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
  const trackCategory=(t:RegistrationTrack)=>{
    const sample=plan?.samples.find(v=>v.number===t.number);
    if(!sample?.confirmable||t.state==="occupied"||t.state==="ambiguous")return "conflict";
    if(additions[t.number]||["suggested","manual","reviewed"].includes(trackChoices[t.number]?.status??""))return "suggested";
    if(trackChoices[t.number]?.status==="unmatched"||(!t.existing.length&&!t.draft))return "unmatched";
    return "pending";
  };
  const categoryCount=(category:string)=>plan?.tracks.filter(t=>trackCategory(t)===category).length??0;
  const filteredTracks=(plan?.tracks??[]).filter(t=>(filter==="all"||filter==="conflict"&&["conflict","unmatched"].includes(trackCategory(t))||trackCategory(t)===filter)&&(!trackQuery.trim()||(String(t.number)+" "+sourceTitle(t.number)).normalize("NFC").toLowerCase().includes(trackQuery.trim().normalize("NFC").toLowerCase())));
  const allVisibleSelected=filteredTracks.length>0&&filteredTracks.every(t=>batchTracks.includes(t.number));
  function selectVisibleTracks(checked:boolean){
    const ids=new Set(filteredTracks.map(t=>t.number));setBatchTracks(old=>checked?[...new Set([...old,...ids])]:old.filter(n=>!ids.has(n)));
  }
  const externalOperations=plan?.samples.filter(t=>t.number>0).map(sample=>{
    const row=compared?.rows.find(v=>v.cue_number===sample.number&&eligibleExternal(v)&&externalMappings[sample.number]===v.external_track_id);
    return {sample,row};
  })??[];
  const externalCount=externalOperations.filter(v=>!!v.row).length;
  function coverageControl(){return <><Field label="CUE 归属声明"><select disabled={locked} value={coverage} onChange={e=>{setCoverage(e.target.value);changed();}}><option value="unknown">未确认整版归属</option><option value="partial">部分归属</option><option value="whole">明确声明整版归属</option></select></Field><p className="text-sm text-muted-foreground">整版归属由用户独立声明，不从曲目选择数量推导。</p></>;}
  function approve(){
    if(locked||!plan||previewRequired||!ack||approved)return;
    setError("");
    if(kind==="musicbrainz"){
      if(!currentExternal||currentExternal.existing_release_id||!currentExternal.review_key||!compared){setError("请先审核明确的外部发行与目标碟");return;}
      const selected=compared.rows.filter(v=>eligibleExternal(v)&&externalMappings[v.cue_number!]===v.external_track_id).map(v=>({number:v.cue_number!,track_mbid:v.external_track_id!}));
      const ext=currentExternal.import;
      onDraft({plan:plan.request,token:plan.token,coverage,mappings:[],external:{release_mbid:ext.source.id,evidence_key:ext.evidence_key,review_key:currentExternal.review_key,medium_position:medium,mappings:selected}},externalEditionLabel(ext.source)+" · 碟 "+medium,{fields:[["发行名称",ext.source.title],["日期",ext.source.date??"未知"],["地区",ext.source.country??"未知"],["目录号",ext.release.catalog_number??"未知"],["目标碟",String(medium)],["编码",plan.decoded_encoding]],tracks:compared.rows.filter(v=>v.cue_number!==undefined).map(v=>({source:"CUE 轨 "+v.cue_number,target:v.external_title??"未知目标",selected:selected.some(x=>x.number===v.cue_number),evidence:(v.samples??"未知")+" 采样 / "+plan.rate+" Hz"}))});
      setApproved(true);return;
    }
    if(kind==="new"&&(!activeAdditions.length||!title.trim()||!plan.draft_release||!plan.draft_disc||discNumber&&!/^[1-9]\d*$/.test(discNumber)||date&&!/^\d{4}(-\d{2}){0,2}$/.test(date))){setError("请审核发行标题、日期、碟号与明确录入曲目");return;}
    let registration:RegistrationInput|undefined;
    if(activeAdditions.length){
      registration={additions:activeAdditions,adopted_fields:activeFields.filter(v=>initial[fieldKey(v)]).map(({track_number,field,lines,values})=>({track_number,field,lines,...(values?{values}:{})})),adopted_credits:activeCredits.filter(v=>Number(credits[v.track_number])>0).map(v=>({...v,artist_id:Number(credits[v.track_number])}))};
      if(kind==="new"){
        registration.new_release={...plan.draft_release!,title:initial["0:title"]?title:title.trim(),release_date:date.trim()||null};
        registration.new_disc={...plan.draft_disc!,number:discNumber?Number(discNumber):null,raw_number:discNumber||null};
      }
    }
    const label=(plan.target?.release.title??title)+" · CUE · 碟 "+(plan.target?.disc.number??(discNumber||"未知"));
    onDraft({plan:plan.request,token:plan.token,coverage,mappings:activeMappings,registration},label,{fields:[["发行名称",registration?.new_release?.title??plan.target?.release.title??title],["日期",registration?.new_release?.release_date??plan.target?.release.release_date??"未知"],["目标碟",String(plan.target?.disc.number??(discNumber||"未知"))],["编码",plan.decoded_encoding],["CUE 来源",files.find(f=>f.location_id===plan.request.cue.location_id)?.relative_path??"未知"],["音频来源",plan.audio_evidence.map(v=>v.path).join("；")]],tracks:plan.samples.filter(t=>t.number>0).map(t=>{const mapped=activeMappings.find(v=>v.number===t.number);const added=activeAdditions.find(v=>v.number===t.number);const target=plan.target?.tracks.find(v=>v.track.id===mapped?.track_id)?.track;return {source:"CUE 轨 "+t.number,target:added?.title??target?.title??(mapped?"目标曲目 #"+mapped.track_id:"未选择"),selected:!!mapped||!!added,evidence:t.samples+" 采样 / "+plan.rate+" Hz；"+t.spans.map(s=>"来源 "+s.Source+" ["+s.Start+", "+s.End+")").join("；")};})});
    setApproved(true);
  }
  const summary=<section aria-label="CUE 来源与目标摘要" className="cue-workspace-summary">
      <div className="min-w-0 space-y-1 rounded-md border border-border p-3">
        <h3 className="font-medium">CUE 来源</h3>
        <p className="break-all text-sm">{cue?.relative_path??"尚未明确选择 CUE"}</p>
        {cue&&<p className="text-xs text-muted-foreground break-all">原始资源 #{cue.original_file_id} · 位置 #{cue.location_id} · 版本 #{cue.version_id}</p>}
        <p className="text-sm">{inspection?inspection.files.length+" 个 FILE · "+inspection.document.tracks.filter(t=>t.kind.toUpperCase()==="AUDIO").length+" 个 AUDIO 声明 · "+inspection.decoded_encoding:"FILE 和曲目数量待读取"}</p>
        <p className="text-sm">{inspection?(inspection.document.issues.length?"CUE 声明存在问题，需核查":"CUE 文本已读取"):"CUE 文本尚未读取"}</p>
        {inspection?.files.map((f,i)=>{const chosen=selected[i];return <div key={i} className="text-xs break-all"><strong>FILE {f.reference} → </strong>{chosen?<>{chosen.path} · 原始资源 #{chosen.source.original_file_id} · 位置 #{chosen.source.location_id} · 版本 #{chosen.source.version_id}</>:"未绑定"}</div>;})}
        {inspection&&<p className="text-sm">{compatible?"FILE 已明确绑定":"FILE 来源尚需核查"}</p>}
      </div>
      <div className="min-w-0 space-y-1 rounded-md border border-border p-3">
        <h3 className="font-medium">正式目标与预览</h3>
        {kind==="existing"&&release&&disc&&disc.release_id===release.id?<><p className="break-all text-sm">{release.title} · {release.edition??"版本未提供"} · 碟 {disc.number??disc.raw_number??"编号未知"}</p><p className="text-xs text-muted-foreground">发行 #{release.id} · 碟片 #{disc.id}</p></>:kind==="musicbrainz"&&currentExternal&&!currentExternal.existing_release_id&&compared?<><p className="break-all text-sm">{currentExternal.import.source.title} · 碟 {medium}（待确认外部发行）</p><p className="text-xs break-all text-muted-foreground">Release MBID：{currentExternal.import.source.id}</p></>:kind==="new"&&plan?<p className="break-all text-sm">待登记：{title||"标题未提供"} · 碟 {discNumber||"编号待确认"}</p>:<p className="text-sm">尚未明确选择正式目标发行及碟片。</p>}
        <p className="text-sm">{previewRequired?"旧预览已失效，需重新预览":plan?"已取得当前固定采样计划（尚未提交）":"尚未生成当前固定采样计划"}</p>
        {plan&&!previewRequired&&<details><summary className="text-xs">当前预览标识</summary><p className="break-all text-xs">{plan.token}</p></details>}
      </div>
    </section>;
  return <section aria-label="未登记 CUE 集中审核" className="cue-review-workspace space-y-3">
    {summaryHost?createPortal(summary,summaryHost):!summaryInHostOnly?summary:null}
    {form&&!resume&&!plan&&!inspection&&<p role="status">已保存最新 CUE 来源及目标输入；需重新读取 FILE 并生成固定采样计划，不恢复旧计划。</p>}
    <div hidden={section!==(separateMembers?"members":"edition")} className="space-y-3">
      <h3 className="font-medium">CUE 来源与 FILE 绑定</h3>
      <p className="text-sm text-muted-foreground">仅使用当前审核成员；先核对每个 FILE 引用，再选择目标发行及碟片。采样规划不写入。</p>
      <fieldset disabled={locked} className="grid gap-2 sm:grid-cols-2">
        <Field label="CUE 文件"><select aria-label="CUE 文件" value={cueID} onChange={e=>{setCueID(e.target.value);onInspection?.(undefined);setInspection(undefined);setBindings({});invalidate();}}><option value="">明确选择</option>{cues.map(v=><option key={v.location_id} value={v.location_id}>{v.relative_path}</option>)}</select></Field>
        <Field label="CUE 编码"><select aria-label="CUE 编码" value={encoding} onChange={e=>{setEncoding(e.target.value);onInspection?.(undefined);setInspection(undefined);setBindings({});invalidate(false);}}><option value="">自动（歧义时明确选择）</option>{cueEncodings.map(v=><option key={v}>{v}</option>)}</select></Field>
        <Button disabled={!cue} onClick={()=>void inspect()}>读取 CUE 与 FILE 来源</Button>
        <Field label="CUE 间隙策略"><select aria-label="CUE 间隙策略" value={mode} onChange={e=>{setMode(Number(e.target.value));invalidate(false);}}><option value={0}>追加到前一轨（默认）</option><option value={1}>附加到后一轨</option><option value={2}>排除间隙</option></select></Field>
      </fieldset>
      {inspection&&<>
        <p>{original("TITLE")||"标题未知"} · {original("PERFORMER")||"署名未知"} · {inspection.decoded_encoding} · {inspection.document.tracks.length} 个原始轨位</p>
        <Table headers={["FILE","选定来源","状态"]} rows={inspection.files.map((f,i)=>[f.reference,<select aria-label={"绑定 FILE "+f.reference} disabled={locked} value={bindings[i]??""} onChange={e=>{setBindings(old=>({...old,[i]:e.target.value}));invalidate(false);}}><option value="">明确选择</option>{candidates(f).map(v=><option key={v.source.location_id} value={v.source.location_id}>{v.path}</option>)}</select>,selected[i]?"已选成员":candidates(f).length?"需选择":"无当前成员中的可用来源"])}/>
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
        {kind==="musicbrainz"&&plan&&<><MusicBrainzQuery key={plan.token} selectedReleaseID={null} openRelease={()=>{}} selectBinding={()=>{}} ungroupedContext={{cuePlan:{plan:plan.request,token:plan.token},local:{title:original("TITLE"),release_date:original("REM DATE")||original("DATE")||null,catalog_number:original("CATALOG")||null},localArtist:original("PERFORMER"),localTracks:plan.samples.filter(t=>t.number>0).map(t=>({key:String(t.number),disc:null,track:t.number,position:String(t.number),title:plan.document.tracks.find(v=>v.number===t.number)?.fields.find(v=>v.key==="TITLE")?.value,duration:sampleDuration(t.samples,plan.rate)})),disabled:locked,onInvalidate:invalidateExternal,onReview:(v:UngroupedCUEMBPreview,suggestedMedium?:number)=>{setExternal(v);setMedium(suggestedMedium??0);setExternalMappings({});changed();if(!v.existing_release_id)onShowTracks();}}}/>{currentExternal?.existing_release_id&&<p role="status">已有本地发行 #{currentExternal.existing_release_id} 绑定此外部身份，请转入“采用已有 CUE 发行”，不会重复创建。</p>}</>}
      </>}
    </div>
    {section==="tracks"&&<><Button variant="outline" disabled={locked} onClick={onShowEdition}>返回 CUE 发行识别</Button>
      {resume&&!plan&&<Button variant="outline" disabled={locked} onClick={()=>void restore()}>核查并恢复原 CUE 对应</Button>}
      {resumeNotice&&<p role="status">{resumeNotice}</p>}
      {!plan?<><p>先完成 CUE 来源、目标及固定采样预览。</p>{!inspection&&<Button variant="outline" disabled={locked} onClick={()=>void inspect()}>重新读取 CUE 来源</Button>}{inspection&&compatible&&kind==="existing"&&release&&disc&&<Button disabled={locked} onClick={()=>void preview()}>重新预览当前 CUE 对应</Button>}</>:kind==="musicbrainz"?<>
        {!currentExternal||currentExternal.existing_release_id?<p>先审核明确的外部发行版本。</p>:<section aria-label="CUE 外部发行曲目对应" className="space-y-2">
          <h3 className="font-medium">{externalEditionLabel(currentExternal.import.source)}</h3>
          <p className="text-sm text-muted-foreground">明确选择一张碟；位置、标题及实际采样时长只提供比较证据，不证明同一录音。不同或未知证据需人工判断。</p>
          <Table headers={["待采用字段","值"]} rows={[["标题",currentExternal.import.release.title],["日期",currentExternal.import.release.release_date??"未知"],["厂牌",currentExternal.import.release.label??"未知"],["目录号",currentExternal.import.release.catalog_number??"未知"]]}/>
          <p className="text-sm text-muted-foreground">比较中已选择的碟片仅作为待审核建议；可调整，必须明确确认实际对应。</p><Field label="MusicBrainz 目标碟"><select disabled={locked} value={medium||""} onChange={e=>{setMedium(Number(e.target.value));setExternalMappings({});changed();}}><option value="">明确选择碟片</option>{currentExternal.comparisons.map(v=><option key={v.medium_position} value={v.medium_position}>碟 {v.medium_position}</option>)}</select></Field>
          {compared&&<><Table scrollClassName="max-h-[55vh] overflow-auto" headers={["CUE 曲目","外部目标","实际来源时长","外部时长","证据","固定音源"]} rows={compared.rows.map(v=>[(v.cue_number??"—")+" · "+(v.cue_title??"未知"),(v.raw_position??"—")+" · "+(v.external_title??"未知"),v.samples&&v.rate?sampleDuration(v.samples,v.rate):"未知",v.external_duration_ms==null?"未提供":sampleDuration(v.external_duration_ms,1000),[v.position_state==="position_equal"?"位置相同":"位置需核查",v.title_state==="equal"?"标题一致":v.title_state==="different"?"标题不同":"标题未比对",v.duration_state==="different"?"时长不同":v.duration_state==="equal_at_reported_precision"||v.duration_state==="within_source_precision"?"时长相容":"时长未比对"].join("；"),<input type="checkbox" aria-label={"固定外部 CUE 曲目 "+(v.cue_number??"未知")} disabled={locked||!eligibleExternal(v)} checked={eligibleExternal(v)&&externalMappings[v.cue_number!]===v.external_track_id} onChange={e=>{setExternalMappings(old=>({...old,[v.cue_number!]:e.target.checked?v.external_track_id!:""}));changed();}}/>])}/><p role="status">所选固定曲目 {Object.values(externalMappings).filter(Boolean).length} 首；未选择的曲目不建立音频关系。</p></>}
          {currentExternal.import.warnings.map((v,i)=><p key={i} className="text-sm">{v}</p>)}
          {compared&&<section className="cue-track-inspector" aria-label="CUE 外部最终操作预览">
            <h3 className="font-medium">本次审核结果</h3>
            <p>拟建立对应 {externalCount} 首 · 保持未关联 {externalOperations.length-externalCount} 首</p>
            {coverageControl()}
            <details><summary>展开逐曲目操作预览</summary><Table headers={["来源及 FILE 身份","目标","本次操作","审核说明"]} rows={externalOperations.map(({sample,row})=>[<div>{sample.number} · {sourceTitle(sample.number)}{sample.spans.map((span,i)=><p key={i}>{fileEvidence(span)}</p>)}</div>,row?.external_title??"未选择",row?"建立对应":"保持未关联",row?"已明确选择，待最终确认":"未选或位置证据不可确认"])}/></details>
          </section>}
          <details><summary>完整外部来源证据</summary><pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(currentExternal.import.source,null,2)}</pre></details>
          <label className="flex items-start gap-2 text-sm"><input type="checkbox" disabled={locked||!compared} checked={ack} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/>我已审核当前 CUE 来源、外部发行、目标碟及明确选择。</label>
          <Button disabled={locked||!ack||!compared||approved} onClick={approve}>确认 CUE 外部发行与曲目对应</Button>{approved&&<p role="status">外部发行及对应已审核，尚未提交。</p>}
        </section>}
      </>:<>
        <h3 className="font-medium">CUE 曲目对应 · {plan.target?.release.title??(title||"新发行")}</h3>
        <p className="text-sm">{plan.audio_evidence.map(v=>v.path).join("；")} · {plan.rate} Hz / {plan.bits} bit · {plan.samples.filter(t=>t.number>0).length} 个采样轨位；目标时长未提供，未比对。</p>
        {!!plan.hidden?.length&&<p>隐藏区间 / HTOA 独立保留，不作为正常正式曲目。</p>}
        {kind==="new"&&<fieldset disabled={locked} className="grid gap-2 sm:grid-cols-2"><Field label="CUE 新发行标题"><Input value={title} onChange={e=>{setTitle(e.target.value);setInitial(old=>({...old,"0:title":false}));changed();}}/></Field><Field label="CUE 新发行日期"><Input value={date} onChange={e=>{setDate(e.target.value);setInitial(old=>({...old,"0:release_date":false}));changed();}}/></Field><Field label="CUE 新碟编号"><Input value={discNumber} onChange={e=>{setDiscNumber(e.target.value);changed();}} placeholder="未知则留空"/></Field></fieldset>}
        <p className="text-sm text-muted-foreground">明确已有目标；建议预选只在单轨证据充分时提供。已有活动音源不覆盖；新增轨位由你选择后登记并固定。</p>
        {previewRequired&&<p role="alert">映射已变化，旧预览和 ACK 已失效。重新预览后仍须明确审核人工选择。</p>}
        <Button variant="outline" disabled={locked||!compatible} onClick={()=>void preview()}>重新预览当前 CUE 对应</Button>
        <section className="cue-mapping-section" aria-label="曲目对应概况">
          <header><h3>曲目对应概况</h3><p>全局结构先行判断；每首曲目独立评估。建议不等于正式关系。</p></header>
          <div className="cue-mapping-metrics">{[["来源曲目",plan.tracks.length],["建议 / 已审核",categoryCount("suggested")],["待逐项审核",categoryCount("pending")],["明确冲突",categoryCount("conflict")],["未匹配",categoryCount("unmatched")]].map(([label,count])=><div key={label}><strong>{count}</strong><span>{label}</span></div>)}</div>
          <div className="cue-mapping-toolbar"><div role="group" aria-label="曲目筛选">{[["all","全部",plan.tracks.length],["suggested","建议",categoryCount("suggested")],["pending","待审核",categoryCount("pending")],["conflict","冲突 / 未匹配",categoryCount("conflict")+categoryCount("unmatched")]].map(([key,label,count])=><Button key={key} variant={filter===key?"default":"outline"} aria-pressed={filter===key} onClick={()=>setFilter(String(key))}>{label} {count}</Button>)}</div><Input aria-label="搜索曲目" type="search" placeholder="搜索曲号或曲目标题" value={trackQuery} onChange={e=>setTrackQuery(e.target.value)}/></div>
          <div className="cue-track-list" aria-label="CUE 曲目对应列表">
            <table><thead><tr><th scope="col"><input type="checkbox" aria-label="选择当前筛选的全部曲目" checked={allVisibleSelected} disabled={locked||!filteredTracks.length} onChange={e=>selectVisibleTracks(e.target.checked)}/> 曲号 / 来源曲目</th><th scope="col">物理区间</th><th scope="col">目标曲目</th><th scope="col">审核状态</th><th scope="col">详情</th></tr></thead>
              <tbody>{filteredTracks.map(t=>{const sample=plan.samples.find(v=>v.number===t.number),target=mappedTarget(t.number);return <tr key={t.number} data-current={detailTrack===t.number} data-selected={batchTracks.includes(t.number)}>
                <th scope="row"><label className="flex items-start gap-2"><input type="checkbox" aria-label={"选择批量审核 CUE 曲目 "+t.number} disabled={locked} checked={batchTracks.includes(t.number)} onChange={e=>setBatchTracks(old=>e.target.checked?[...old,t.number]:old.filter(n=>n!==t.number))}/><span>{t.number} · {sourceTitle(t.number)}</span></label></th>
                <td data-label="物理区间">{sample?sampleDuration(sample.samples,plan.rate)+" · "+sample.spans.length+" 段":"未知"}</td>
                <td data-label="目标曲目">{target?(target.number??"未知")+" · "+(target.title??"标题未提供"):additions[t.number]?titles[t.number]||"拟新增曲目":"未选择"}{t.draft&&(t.draft?<div className="space-y-1"><label className="flex gap-2"><input type="checkbox" aria-label={"登记并固定 CUE 曲目 "+t.number} checked={!!additions[t.number]} disabled={locked} onChange={e=>{setAdditions(old=>({...old,[t.number]:e.target.checked}));changed();}}/>登记并固定</label><Input aria-label={"CUE 新曲目标题 "+t.number} disabled={locked||!additions[t.number]} value={titles[t.number]??""} onChange={e=>{setTitles(old=>({...old,[t.number]:e.target.value}));setInitial(old=>({...old,[t.number+":title"]:false}));changed();}}/></div>:<select aria-label={"CUE 目标曲目 "+t.number} disabled={locked||!sample?.confirmable||!t.existing.some(v=>!v.active_links)} value={mappings[t.number]||""} onChange={e=>chooseTrack(t.number,Number(e.target.value))}><option value="">不关联</option>{t.existing.map(v=><option key={v.track.id} value={v.track.id} disabled={!!v.active_links||Object.entries(mappings).some(([n,id])=>Number(n)!==t.number&&id===v.track.id)}>{v.track.title??"未知标题"}{v.active_links?"（已占用）":""}</option>)}</select>)}</td>
                <td data-label="审核状态"><strong className="cue-track-state" data-category={trackCategory(t)}>{trackStatus(t.number)}</strong><p>{registrationState(t.state)}</p></td>
                <td><Button variant="outline" aria-label={"查看 CUE 曲目 "+t.number+" 证据"} aria-expanded={detailTrack===t.number} onClick={e=>showDetail(t.number,e.currentTarget)}>查看证据</Button></td>
              </tr>;})}</tbody>
            </table>{!filteredTracks.length&&<p className="product-review-empty">没有符合条件的曲目。</p>}
          </div>
          <div className="cue-mapping-toolbar"><span>已选 {batchTracks.length} 首（含筛选外选择）</span><Button variant="outline" disabled={locked||previewRequired||!batchTracks.length} onClick={reviewBatch}>审核所选曲目</Button><Button variant="outline" disabled={locked||!batchTracks.length} onClick={()=>setBatchTracks([])}>取消批量选择</Button><Button variant="outline" disabled={locked} onClick={()=>{setTrackChoices(Object.fromEntries(plan.tracks.map(t=>[t.number,{target:0,status:"unmatched" as const}])));setAdditions({});setPreviewRequired(true);changed();}}>清空对应选择</Button>{plan.tracks.some(t=>t.draft)&&<Button variant="outline" disabled={locked} onClick={()=>{setAdditions(Object.fromEntries(plan.tracks.filter(t=>t.draft).map(t=>[t.number,true])));changed();}}>选择全部可新增曲目</Button>}</div>
        </section>
        {detailTrack!==undefined&&(()=>{const t=plan.tracks.find(v=>v.number===detailTrack),sample=plan.samples.find(v=>v.number===detailTrack),raw=plan.document.tracks.find(v=>v.number===detailTrack),target=mappedTarget(detailTrack);
          if(!t)return null;
          return <section className="cue-track-inspector" aria-label="当前 CUE 曲目详情">
            <div className="flex flex-wrap justify-between items-center gap-2"><h3 ref={inspectorTitle} tabIndex={-1} className="font-medium">曲目 {t.number} · {sourceTitle(t.number)}</h3><Button variant="outline" onClick={()=>{restoreFocus.current=true;setDetailTrack(undefined);}}>收起曲目详情</Button></div>
            <div className="grid gap-3 sm:grid-cols-2"><div><h4 className="font-medium">来源证据</h4><p>原始 TITLE：{sourceTitle(t.number)}</p><p>原始 PERFORMER：{raw?.fields.filter(f=>f.key==="PERFORMER").map(f=>f.value).join("；")||"未提供"}</p><p>实际来源时长：{sample?sampleDuration(sample.samples,plan.rate):"未提供"}</p><p>采样率：{plan.rate} Hz</p></div><div><h4 className="font-medium">目标证据</h4><p>{target?"目标曲目 #"+target.id+" · "+(target.title??"标题未提供"):"尚未选择已登记目标"}</p><p>目标时长未提供，未比对</p><p>{registrationState(t.state)}</p>{sample?.reason&&<p>{sample.reason}</p>}</div></div>
            {!t.draft&&<div className="cue-inspector-controls"><Field label="对应目标曲目">{t.draft?<div className="space-y-1"><label className="flex gap-2"><input type="checkbox" aria-label={"登记并固定 CUE 曲目 "+t.number} checked={!!additions[t.number]} disabled={locked} onChange={e=>{setAdditions(old=>({...old,[t.number]:e.target.checked}));changed();}}/>登记并固定</label><Input aria-label={"CUE 新曲目标题 "+t.number} disabled={locked||!additions[t.number]} value={titles[t.number]??""} onChange={e=>{setTitles(old=>({...old,[t.number]:e.target.value}));setInitial(old=>({...old,[t.number+":title"]:false}));changed();}}/></div>:<select aria-label={"CUE 目标曲目 "+t.number} disabled={locked||!sample?.confirmable||!t.existing.some(v=>!v.active_links)} value={mappings[t.number]||""} onChange={e=>chooseTrack(t.number,Number(e.target.value))}><option value="">不关联</option>{t.existing.map(v=><option key={v.track.id} value={v.track.id} disabled={!!v.active_links||Object.entries(mappings).some(([n,id])=>Number(n)!==t.number&&id===v.track.id)}>{v.track.title??"未知标题"}{v.active_links?"（已占用）":""}</option>)}</select>}</Field>{["manual-pending","stale","suggested"].includes(trackChoices[t.number]?.status??"")&&<Button variant="outline" disabled={locked||previewRequired} onClick={()=>reviewTrack(t.number)} aria-label={"审核 CUE 曲目 "+t.number}>完成审核</Button>}</div>}
            {trackChoices[t.number]?.status==="manual-pending"&&<p className="product-review-warning">新目标已保留，重新预览并明确审核后才进入拟提交集合。</p>}
            <h4 className="font-medium">物理区间与声明静音</h4>
            <p>{sample?.spans.length??0} 个输出区间；同属当前逻辑曲目。</p>
            <Table headers={["FILE / 实际来源","采样边界（半开区间）","时长"]} rows={(sample?.spans??[]).map(span=>[fileEvidence(span),"["+span.Start+", "+span.End+") · "+plan.rate+" Hz",sampleDuration(span.End-span.Start,plan.rate)])}/>
            <h4 className="font-medium">原始 TRACK / INDEX 声明</h4>
            <Table headers={["TRACK / INDEX","FILE","CUE 时间 / 帧"]} rows={(raw?.indexes??[]).map(i=>["TRACK "+raw?.raw_number+" / INDEX "+String(i.number).padStart(2,"0"),inspection?.files[i.file]?.reference??"FILE 编号 "+i.file,i.time+" / "+i.frames])}/>
            {!!raw?.gaps?.length&&<p>{raw.gaps.map(g=>g.kind+" "+g.time+"（"+g.frames+" 帧声明）").join("；")}</p>}
          </section>;
        })()}
        {!!plan.hidden?.length&&<details><summary>独立 HTOA / 隐藏区间</summary><Table headers={["FILE / 实际来源","采样边界","时长"]} rows={plan.hidden.map(span=>[fileEvidence(span),"["+span.Start+", "+span.End+") · "+plan.rate+" Hz",sampleDuration(span.End-span.Start,plan.rate)])}/><p>不计入正式曲目，不自动登记。</p></details>}
        {!!activeFields.length&&<details><summary>采用原始字段与来源凭据</summary><Table headers={["来源字段","原始值","采用"]} rows={activeFields.map(v=>[(v.track_number?"曲目 "+v.track_number:"发行")+" · "+v.field,v.value||v.values?.join("；")||"未知",<input type="checkbox" aria-label={"采用 CUE 字段 "+fieldKey(v)} checked={!!initial[fieldKey(v)]} disabled={locked} onChange={e=>{setInitial(old=>({...old,[fieldKey(v)]:e.target.checked}));if(e.target.checked){if(v.field==="title"){if(v.track_number)setTitles(old=>({...old,[v.track_number]:v.value}));else setTitle(v.value);}if(v.field==="release_date")setDate(v.value);}changed();}}/>])}/></details>}
        {!!activeCredits.length&&<details><summary>明确采用原始署名</summary>{activeCredits.map(v=><div key={v.track_number} className="space-y-1"><p>{v.track_number?"曲目 "+v.track_number:"发行"} · {v.value}</p><NamedPicker path="/artists" kind="艺术家" label={"CUE 署名 "+v.track_number} value={credits[v.track_number]??""} disabled={locked} clearable onChange={id=>{setCredits(old=>({...old,[v.track_number]:id}));changed();}}/></div>)}</details>}
        <section className="cue-track-inspector" aria-label="CUE 最终操作预览">
          <h3 className="font-medium">本次审核结果</h3>
          <p>拟建立对应 {proposedCount} 首 · 保持未关联 {plan.tracks.length-proposedCount} 首 · 需人工处理 {pendingCount} 首</p>
          {coverageControl()}
          <details><summary>展开逐曲目操作预览</summary><Table headers={["来源及 FILE 身份","目标","本次操作","审核说明"]} rows={plan.tracks.map(t=>{const sample=plan.samples.find(v=>v.number===t.number),mapped=mappedTarget(t.number),added=activeAdditions.find(v=>v.number===t.number);return [<div>{t.number} · {sourceTitle(t.number)}{(sample?.spans??[]).map((span,i)=><p key={i}>{fileEvidence(span)}</p>)}</div>,mapped?mapped.title??"目标标题未提供":added?added.title??"新曲目标题未提供":"未选择",activeMappings.some(m=>m.number===t.number)||added?"建立对应":"保持未关联",added?"明确新增":trackStatus(t.number)];})}/></details>
        </section>
        <p role="status">已有对应 {activeMappings.length} 首，新增并固定 {activeAdditions.length} 首。{!activeMappings.length&&!activeAdditions.length&&kind==="existing"?"仅确认发行归属，不固定音源。":""}</p>
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" disabled={locked||previewRequired} checked={ack} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/>我已审核当前 CUE 来源、目标、采样和明确选择，确认按所列资料提交。</label>
        <Button disabled={locked||previewRequired||!ack||approved||(kind==="new"&&!activeAdditions.length)} onClick={approve}>确认 CUE 发行与曲目对应</Button>{approved&&<p role="status">CUE 发行及对应已审核，尚未提交。</p>}
      </>}
    </>}
    <Status error={error} loading={busy}/>
  </section>;
}
