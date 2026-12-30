import { parsedAudio } from "./import-review-state";
import type { ReviewDisplay } from "./import-review-state";
import { useLayoutEffect, useRef, useState } from "react";
import { api } from "./api";
import type { FileEntry, TagField, TagNumber } from "./api";
import type { ArchiveSource, ReviewedUngroupedMusicBrainz } from "./archive-batch";
import { MusicBrainzQuery, externalEditionLabel } from "./musicbrainz-query";
import type { UngroupedMBPreview } from "./musicbrainz-query";
import { Button, Input } from "./ui";
import { EditionSelectionPanel } from "./musicbrainz-edition-selection-panel";
import { editionSummary, reviewedEditionFields } from "./musicbrainz-edition-selection";
import { ordinaryReviewState, ordinarySourceMS, ordinaryTargetMS, ordinaryReviewDraftChoices, ordinaryManualCandidates } from "./ordinary-external-suggestions";
import "./product-review-workspace.css";
import { TrackReviewWorkspace } from "./track-review-workspace";

type Evidence={file:FileEntry;fields:Record<string,TagField>|null;tag_state:string;disc:TagNumber;track:TagNumber;duplicate_position:boolean};
const sourceOf=(v:Evidence):ArchiveSource=>({location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id});

export function UngroupedMusicBrainzReview({evidence,disabled,allowCUEAttachment=false,resume,onEdit,section,onShowTracks,onShowBasic,onShowEdition,onDraft}:{evidence:Evidence[];resume?:ReviewedUngroupedMusicBrainz;onEdit:(v:ReviewedUngroupedMusicBrainz|undefined)=>void;allowCUEAttachment?:boolean;disabled:boolean;section:"basic"|"edition"|"tracks";onShowTracks:()=>void;onShowBasic:()=>void;onShowEdition:()=>void;onDraft:(v:ReviewedUngroupedMusicBrainz|undefined,label?:string,display?:ReviewDisplay)=>void}){
  const [preview,setPreview]=useState<UngroupedMBPreview>();
  const [editionFields,setEditionFields]=useState<string[]>([]);
  const [mappings,setMappings]=useState<Record<number,string>>({});
  const [approved,setApproved]=useState(false);
  const [pendingManual,setPendingManual]=useState<Record<number,boolean>>({});
  const [ack,setAck]=useState(false);
  const [differences,setDifferences]=useState(false);
  const [query,setQuery]=useState("");
  const [manualSelection,setManualSelection]=useState<number[]>([]);
  const [manualNotice,setManualNotice]=useState("");
  function resetTrackReview(){setPendingManual({});setAck(false);setDifferences(false);setQuery("");setManualSelection([]);setManualNotice("");}
  const [coverage,setCoverage]=useState("unknown");
  const [resumeBusy,setResumeBusy]=useState(false);
  const [resumeNotice,setResumeNotice]=useState("");
  const running=useRef(false);
  const mounted=useRef(false);
  useLayoutEffect(()=>{mounted.current=true;return()=>{mounted.current=false;};},[]);
  const latest=useRef({preview,mappings,pendingManual,disabled});
  latest.current={preview,mappings,pendingManual,disabled};
  async function restore(){
    if(!resume||disabled||running.current)return;
    running.current=true;setResumeBusy(true);setResumeNotice("");
    try{
      const v=await api<UngroupedMBPreview>("/musicbrainz/ungrouped-preview","POST",{release_mbid:resume.release_mbid,sources:evidence.map(sourceOf)});
      const options=new Set(v.import.source.media?.flatMap(m=>(m.tracks??[]).map(t=>t.id))??[]);
      const key=(s:ArchiveSource)=>[s.location_id,s.original_file_id,s.version_id].join(":");
      const actual=new Set(v.sources.map(s=>key(s.source)));
      if(v.existing_release_id||v.import.source.id!==resume.release_mbid||v.import.evidence_key!==resume.evidence_key||v.review_key!==resume.review_key||v.sources.some(s=>s.observation_state!=="observed_unverified")||resume.mappings.some(m=>!actual.has(key(m))||!options.has(m.track_mbid)))throw Error("原审核证据已变化，旧对应不可恢复，请重新查询及审核");
      const restored=ordinaryReviewDraftChoices(v,resume);
      setEditionFields(reviewedEditionFields(v.edition_options,resume.edition_fields??[]));
      setPreview(v);setMappings(restored);setCoverage(resume.coverage);setApproved(false);resetTrackReview();
      setPendingManual(Object.fromEntries(resume.mappings.map(m=>[m.location_id,true])));
      setResumeNotice("原目标及逐项选择已核验恢复，仍需明确重新确认。");
    }catch(e){setPreview(undefined);setEditionFields([]);setMappings({});setCoverage("unknown");resetTrackReview();setResumeNotice(String(e));}
    finally{running.current=false;setResumeBusy(false);}
  }
  const parsed=evidence.filter(v=>parsedAudio(v.file));
  const single=(k:string)=>{const values=[...new Set(parsed.flatMap(v=>v.fields?.[k]?.values??[]))];return values.length===1?values[0]:undefined;};
  function invalidate(){onEdit(undefined);setPreview(undefined);setEditionFields([]);setMappings({});setCoverage("unknown");setResumeNotice("");setApproved(false);resetTrackReview();onDraft(undefined);}
  if(!parsed.length||parsed.length>100||(!allowCUEAttachment&&evidence.some(v=>/\.cue$/i.test(v.file.relative_path))))return <p className="text-sm text-muted-foreground">当前不适用于普通分轨外部发行确认；CUE 需要独立采样审核。</p>;
  const context={sources:evidence.map(sourceOf),local:{title:single("ALBUM"),release_date:single("DATE"),label:single("LABEL"),catalog_number:single("CATALOGNUMBER")},localArtist:single("ALBUMARTIST"),localTracks:parsed.map(v=>({key:String(v.file.location_id),disc:v.disc.number,track:v.track.number,position:(v.disc.number??"未知")+" / "+(v.track.number??"未知"),title:v.fields?.TITLE?.state==="single"?v.fields.TITLE.values[0]:undefined})),disabled:disabled||resumeBusy,onInvalidate:invalidate,onReview:(v:UngroupedMBPreview)=>{setEditionFields([]);setPreview(v);setMappings({});setCoverage("unknown");setResumeNotice("");setApproved(false);resetTrackReview();onDraft(undefined);if(!v.existing_release_id){onEdit({release_mbid:v.import.source.id,evidence_key:v.import.evidence_key,review_key:v.review_key,coverage:"unknown",edition_fields:[],mappings:[]});onShowBasic();}}};
  const options=preview?.import.source.media?.flatMap(m=>(m.tracks??[]).map(t=>({disc:m.position,track:t})))??[];
  const {current,suggestions,displayed,batchable,unreviewedSuggestions,pendingCount,selected,unresolved,undecided,ready}=ordinaryReviewState(preview,mappings,pendingManual,ack);
  const duration=(ms:number|null)=>ms===null?"未提供 / 未比对":`${Math.floor(ms/60000)}:${String(Math.floor(ms/1000)%60).padStart(2,"0")} · ${ms} ms`;
  function edit(next:Record<number,string>,pending:Record<number,boolean>,fields=editionFields){
    if(!current||!preview||disabled||resumeBusy)return;
    setEditionFields(fields);setMappings(next);setPendingManual(pending);setAck(false);setApproved(false);onDraft(undefined);
    onEdit({release_mbid:preview.import.source.id,evidence_key:preview.import.evidence_key,review_key:preview.review_key,coverage,edition_fields:fields,unassociated:preview.sources.filter(s=>next[s.source.location_id]==="").map(s=>s.source),mappings:preview.sources.filter(s=>next[s.source.location_id]).map(s=>({...s.source,track_mbid:next[s.source.location_id]}))});
  }
  function reviewBatch(){
    const next={...mappings},pending={...pendingManual};
    for(const [id,target] of batchable){next[Number(id)]=target;delete pending[Number(id)];}
    edit(next,pending);
  }
  function choose(id:number,target:string){
    if(target&&(!options.some(o=>o.track.id===target)||Object.entries(displayed).some(([other,v])=>Number(other)!==id&&v===target)))return;
    const pending={...pendingManual};if(target)pending[id]=true;else delete pending[id];
    edit({...mappings,[id]:target},pending);
  }
  function reviewManual(id:number){const pending={...pendingManual};delete pending[id];edit(mappings,pending);}
  const visible=preview?.sources.filter(v=>{
    const id=v.source.location_id;
    const normal=!!suggestions[id]?.target&&displayed[id]===suggestions[id].target&&!pendingManual[id];
    return (!differences||!normal)&&(!query.trim()||((v.disc??"")+" "+(v.track??"")+" "+v.title.values.join("；")).normalize("NFC").toLowerCase().includes(query.trim().normalize("NFC").toLowerCase()));
  })??[];
  const manualCandidates=ordinaryManualCandidates(preview,mappings,pendingManual,preview?.sources.map(v=>v.source.location_id)??[]);
  const visibleManual=visible.filter(v=>manualCandidates[v.source.location_id]).map(v=>v.source.location_id);
  const manualNumbers=visibleManual.filter(n=>manualSelection.includes(n));
  async function reviewManualBatch(){
    if(disabled||resumeBusy||running.current||!current||!preview||!manualNumbers.length)return;
    const prior=preview,original=mappings,originalPending=pendingManual;
    const proposed=Object.fromEntries(manualNumbers.map(n=>[n,manualCandidates[n]]));
    const stillCurrent=()=>mounted.current&&!latest.current.disabled&&latest.current.preview===prior&&latest.current.mappings===original&&latest.current.pendingManual===originalPending;
    running.current=true;setResumeBusy(true);setManualNotice("");setAck(false);setApproved(false);onDraft(undefined);
    try{
      const next=await api<UngroupedMBPreview>("/musicbrainz/ungrouped-preview","POST",{release_mbid:prior.import.source.id,sources:evidence.map(sourceOf)});
      if(!stillCurrent())return;
      const fresh=ordinaryManualCandidates(next,original,originalPending,manualNumbers);
      if(next.import.source.id!==prior.import.source.id||next.import.evidence_key!==prior.import.evidence_key||next.review_key!==prior.review_key||manualNumbers.some(n=>fresh[n]!==proposed[n])){
        invalidate();setManualNotice("外部或来源证据已变化，原审核不可继续，请重新核查。");return;
      }
      const pending={...originalPending};for(const n of manualNumbers)delete pending[n];
      setPreview(next);edit({...original,...proposed},pending);setManualSelection(old=>old.filter(n=>!manualNumbers.includes(n)));
    }catch(e){if(stillCurrent())setManualNotice(String(e)+"；本次人工批量审核未完成。");}
    finally{running.current=false;if(mounted.current)setResumeBusy(false);}
  }
  return <section aria-label="未登记 MusicBrainz 审核" className="space-y-3">
    <div hidden={section!=="edition"}><MusicBrainzQuery selectedReleaseID={null} openRelease={()=>{}} selectBinding={()=>{}} ungroupedContext={context}/>
    {preview?.existing_release_id&&<p role="status">已有本地发行版 #{preview.existing_release_id} 绑定此外部身份。请使用“采用已有发行”审核目标；不能重复新建。</p>}</div>
    {section==="basic"&&<section aria-label="外部发行资料工作区" className="space-y-2">
      {!preview||preview.existing_release_id?<><p>请先取得明确的外部发行资料。</p>{resume&&<Button disabled={disabled||resumeBusy} onClick={()=>void restore()}>核查并恢复原外部对应</Button>}<Button variant="outline" onClick={onShowEdition}>返回外部版本比较</Button></>:<>
      <EditionSelectionPanel title={preview.import.release.title} options={preview.edition_options??[]} selected={editionFields} local={{release_date:single("DATE"),label:single("LABEL"),catalog_number:single("CATALOGNUMBER"),region:single("RELEASECOUNTRY"),barcode:single("BARCODE"),medium:single("MEDIA")}} disabled={disabled||!current||resumeBusy} onChange={fields=>edit(mappings,pendingManual,fields)}/>
      </>}
    </section>}
    {section==="tracks"&&<section aria-label="外部发行曲目对应" className="space-y-2">
      <Button variant="outline" disabled={disabled||resumeBusy} onClick={onShowEdition}>返回外部版本比较</Button>
      {resumeNotice&&<p role="status">{resumeNotice}</p>}{manualNotice&&<p role="alert">{manualNotice}</p>}
      {resume&&!preview&&<Button variant="outline" disabled={disabled||resumeBusy} onClick={()=>void restore()}>核查并恢复原外部对应</Button>}
      {!preview||preview.existing_release_id?<p>先明确审核外部发行版本。</p>:<>
      <h3 className="font-medium">{externalEditionLabel(preview.import.source)}</h3>
      <div className="grid gap-2 sm:grid-cols-2"><div className="rounded-md bg-muted p-3"><strong>原始来源 · 普通分轨</strong><p>{single("ALBUM")??"名称未知"} · {preview.sources.length} 首</p></div><div className="rounded-md bg-muted p-3"><strong>目标 · 外部发行</strong><p>{preview.import.source.title} · {options.length} 轨</p><p className="text-xs text-muted-foreground">{current?"已取得当前预览；提交时服务端重验":"预览证据不足"}</p></div></div>
      <p className="text-sm text-muted-foreground">可靠建议仅供审核，不代表相同录音或正式关系。目标时长未知不以来源填充；未审核或未选择的音源不会关联。</p>
      <p className="text-sm">发行资料：采用 {editionFields.length} 项可选资料。<Button variant="outline" disabled={disabled||resumeBusy} onClick={onShowBasic}>修改资料采用</Button></p>
      {preview.import.warnings.slice(1).map((v,i)=><p className="text-sm" key={i}>{v}</p>)}
      <details><summary>完整外部来源证据</summary><pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(preview.import.source,null,2)}</pre></details>
      <TrackReviewWorkspace label="普通分轨曲目审核" summary={<><strong>{unreviewedSuggestions} 建议 · {selected.length-pendingCount} 已审核 · {preview.sources.length-unreviewedSuggestions-selected.length+pendingCount} 待处理 / 未选</strong><p>可靠建议与人工确认独立；人工批量只作用于当前筛选内明确选择的唯一目标。</p></>}
        actions={<><Button disabled={disabled||!current||resumeBusy||!batchable.length} onClick={reviewBatch}>审核可靠对应 {batchable.length} 首</Button><Button variant="outline" disabled={disabled||!current||resumeBusy||!manualNumbers.length} onClick={()=>void reviewManualBatch()}>人工确认所选可对应（{manualNumbers.length} 首）</Button><Button variant="outline" disabled={disabled||!current||resumeBusy} onClick={()=>edit(Object.fromEntries(preview.sources.map(v=>[v.source.location_id,""])),{})}>清空对应</Button><Button variant="outline" aria-pressed={differences} onClick={()=>setDifferences(v=>!v)}>{differences?"查看全部":"仅看差异"}</Button></>}
        tools={<><Input aria-label="搜索曲目" type="search" placeholder="搜索曲号或曲目标题" value={query} onChange={e=>setQuery(e.target.value)}/><label className="text-sm"><input type="checkbox" aria-label="选择当前筛选的全部人工候选" disabled={disabled||resumeBusy||!visibleManual.length} checked={!!visibleManual.length&&visibleManual.every(n=>manualSelection.includes(n))} onChange={e=>setManualSelection(old=>e.target.checked?[...new Set([...old,...visibleManual])]:old.filter(n=>!visibleManual.includes(n)))}/> 选择当前筛选的全部人工候选</label><span className="text-xs">本次人工范围 {manualNumbers.length} 首；筛选外及排除项不处理。</span></>}
        rows={visible.map(v=>{
        const id=v.source.location_id,target=displayed[id]??"",manualTarget=manualCandidates[id],opt=options.find(o=>o.track.id===(target||manualTarget)),suggested=!!target&&!Object.hasOwn(mappings,id),pending=!!pendingManual[id],reviewed=!!target&&!suggested&&!pending;
        return ({id,position:<>{manualTarget&&<label className="flex gap-1"><input type="checkbox" aria-label={"选择人工审核来源 "+id} checked={manualSelection.includes(id)} disabled={disabled||resumeBusy} onChange={e=>setManualSelection(old=>e.target.checked?[...new Set([...old,id])]:old.filter(n=>n!==id))}/></label>}{v.disc??"未知"} / {v.track??"未知"}</>,source:<><strong>{v.title.values.join("；")||"未知标题"}</strong><p className="text-xs text-muted-foreground">来源 {duration(ordinarySourceMS(v))}</p><details><summary>来源与目标证据</summary><p className="break-all">{evidence.find(e=>e.file.location_id===id)?.file.relative_path??"未知"}</p><p>{v.total_samples??"未知"} 样本 · {v.sample_rate??"未知"} Hz</p><p>来源 #{id} · 版本 #{v.source.version_id}</p>{opt&&<p className="break-all">目标 Track MBID：{opt.track.id}</p>}</details></>,target:<><strong>{opt?(target?"":"人工候选 · ")+`碟 ${opt.disc??"未知"} / 轨 ${opt.track.number??opt.track.position??"未知"} · ${opt.track.title??"未知"}`:"未选择目标"}</strong>{manualTarget&&<p className="text-xs break-all">Track MBID：{manualTarget}</p>}<p className="text-xs text-muted-foreground">目标 {duration(ordinaryTargetMS(opt?.track))}</p><details><summary>改选目标</summary><select aria-label={"外部目标曲目，来源 #"+id} className="w-full max-w-full rounded-md border border-border p-2" disabled={disabled||!current||resumeBusy} value={target} onChange={e=>choose(id,e.target.value)}><option value="">保持未关联</option>{options.map(({disc,track},i)=><option key={track.id+":"+i} value={track.id} disabled={options.filter(o=>o.track.id===track.id).length!==1||Object.entries(displayed).some(([other,val])=>Number(other)!==id&&val===track.id)}>碟 {disc??"未知"} / 轨 {track.number??track.position??"未知"} · {track.title??"未知"}</option>)}</select></details></>,state:<><strong className={reviewed?"text-emerald-700":"text-amber-800"}>{!current?"证据待核查":suggested?"建议预选":pending?"待人工确认":reviewed?"已审核":Object.hasOwn(mappings,id)?"保持未关联":"需审核"}</strong><p className="text-xs text-muted-foreground">{manualTarget?"待明确人工审核；"+(suggestions[id]?.reason??"须核对实际资料"):target&&suggestions[id]?.target!==target?"人工改选；不推断相同录音":suggestions[id]?.reason??"无明确建议"}</p><div className="flex flex-wrap gap-1">{(suggested||pending)&&<Button variant="outline" disabled={disabled||!current||resumeBusy} onClick={()=>{if(suggested){edit({...mappings,[id]:target},pendingManual);}else reviewManual(id);}}>确认此对应</Button>}{(target||!Object.hasOwn(mappings,id))&&<Button variant="outline" disabled={disabled||!current||resumeBusy} onClick={()=>choose(id,"")}>{target?"取消对应":"保持未关联"}</Button>}</div></>});

      })}/>
      <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={ack} disabled={disabled||!current||resumeBusy||!!unreviewedSuggestions||!!pendingCount||!!undecided||unresolved} onChange={e=>{setAck(e.target.checked);if(!e.target.checked){setApproved(false);onDraft(undefined);}}}/> 我已审核所列对应及未关联项，以及资料采用；归属与音源独立。</label>
      <p role="status">明确选择 {selected.length} / {preview.sources.length} 首来源；外部声明轨数不代表本地持有。</p>
      {!current&&<p role="alert">来源证据不足，暂不能确认。</p>}
      <Button disabled={disabled||resumeBusy||!ready||approved} onClick={()=>{if(!ready)return;onDraft({release_mbid:preview.import.source.id,evidence_key:preview.import.evidence_key,review_key:preview.review_key,coverage,edition_fields:editionFields,acknowledged:true,unassociated:preview.sources.filter(s=>mappings[s.source.location_id]==="").map(s=>s.source),mappings:selected},externalEditionLabel(preview.import.source),{fields:[["发行名称",preview.import.source.title],...editionSummary(preview.edition_options??[],editionFields)],tracks:preview.sources.map(v=>{const opt=options.find(o=>o.track.id===mappings[v.source.location_id]);return {source:evidence.find(e=>e.file.location_id===v.source.location_id)?.file.relative_path??"未知",target:opt?"碟 "+(opt.disc??"未知")+" / 轨 "+(opt.track.number??opt.track.position??"未知")+" · "+(opt.track.title??"未知"):"未选择",selected:!!opt};})});setApproved(true);}}>{selected.length===0?"确认外部发行（不关联音源）":"确认外部发行及所选 "+selected.length+" 首对应"}</Button>
      {approved&&<p role="status">外部资料及所选对应已审核，尚未提交。</p>}
      </>}
    </section>}
  </section>;
}
