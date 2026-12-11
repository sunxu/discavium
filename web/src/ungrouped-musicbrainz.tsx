import type { ReviewDisplay } from "./import-review-state";
import { useRef, useState } from "react";
import { api } from "./api";
import type { FileEntry, TagField, TagNumber } from "./api";
import type { ArchiveSource, ReviewedUngroupedMusicBrainz } from "./archive-batch";
import { MusicBrainzQuery, externalEditionLabel } from "./musicbrainz-query";
import type { UngroupedMBPreview } from "./musicbrainz-query";
import { Button } from "./ui";
import { Table } from "./common";

type Evidence={file:FileEntry;fields:Record<string,TagField>|null;tag_state:string;disc:TagNumber;track:TagNumber;duplicate_position:boolean};
const sourceOf=(v:Evidence):ArchiveSource=>({location_id:v.file.location_id,original_file_id:v.file.original_file_id,version_id:v.file.version_id});

export function UngroupedMusicBrainzReview({evidence,disabled,allowCUEAttachment=false,resume,onEdit,section,onShowTracks,onShowEdition,onDraft}:{evidence:Evidence[];resume?:ReviewedUngroupedMusicBrainz;onEdit:(v:ReviewedUngroupedMusicBrainz|undefined)=>void;allowCUEAttachment?:boolean;disabled:boolean;section:"edition"|"tracks";onShowTracks:()=>void;onShowEdition:()=>void;onDraft:(v:ReviewedUngroupedMusicBrainz|undefined,label?:string,display?:ReviewDisplay)=>void}){
  const [preview,setPreview]=useState<UngroupedMBPreview>();
  const [mappings,setMappings]=useState<Record<number,string>>({});
  const [approved,setApproved]=useState(false);
  const [coverage,setCoverage]=useState("unknown");
  const [resumeBusy,setResumeBusy]=useState(false);
  const [resumeNotice,setResumeNotice]=useState("");
  const running=useRef(false);
  async function restore(){
    if(!resume||disabled||running.current)return;
    running.current=true;setResumeBusy(true);setResumeNotice("");
    try{
      const v=await api<UngroupedMBPreview>("/musicbrainz/ungrouped-preview","POST",{release_mbid:resume.release_mbid,sources:evidence.map(sourceOf)});
      const options=new Set(v.import.source.media?.flatMap(m=>(m.tracks??[]).map(t=>t.id))??[]);
      const key=(s:ArchiveSource)=>[s.location_id,s.original_file_id,s.version_id].join(":");
      const actual=new Set(v.sources.map(s=>key(s.source)));
      if(v.existing_release_id||v.import.source.id!==resume.release_mbid||v.import.evidence_key!==resume.evidence_key||v.review_key!==resume.review_key||v.sources.some(s=>s.observation_state!=="observed_unverified")||resume.mappings.some(m=>!actual.has(key(m))||!options.has(m.track_mbid)))throw Error("原审核证据已变化，旧对应不可恢复，请重新查询及审核");
      setPreview(v);setMappings(Object.fromEntries(resume.mappings.map(m=>[m.location_id,m.track_mbid])));setCoverage(resume.coverage);setApproved(false);
      setResumeNotice("原目标及逐项选择已核验恢复，仍需明确重新确认。");
    }catch(e){setPreview(undefined);setMappings({});setCoverage("unknown");setResumeNotice(String(e));}
    finally{running.current=false;setResumeBusy(false);}
  }
  const parsed=evidence.filter(v=>v.tag_state==="parsed");
  const single=(k:string)=>{const values=[...new Set(parsed.flatMap(v=>v.fields?.[k]?.values??[]))];return values.length===1?values[0]:undefined;};
  function invalidate(){onEdit(undefined);setPreview(undefined);setMappings({});setCoverage("unknown");setResumeNotice("");setApproved(false);onDraft(undefined);}
  if(!parsed.length||parsed.length>100||(!allowCUEAttachment&&evidence.some(v=>/\.cue$/i.test(v.file.relative_path))))return <p className="text-sm text-muted-foreground">当前不适用于普通分轨外部发行确认；CUE 需要独立采样审核。</p>;
  const context={sources:evidence.map(sourceOf),local:{title:single("ALBUM"),release_date:single("DATE"),label:single("LABEL"),catalog_number:single("CATALOGNUMBER")},localArtist:single("ALBUMARTIST"),localTracks:parsed.map(v=>({key:String(v.file.location_id),disc:v.disc.number,track:v.track.number,position:(v.disc.number??"未知")+" / "+(v.track.number??"未知"),title:v.fields?.TITLE?.state==="single"?v.fields.TITLE.values[0]:undefined})),disabled:disabled||resumeBusy,onInvalidate:invalidate,onReview:(v:UngroupedMBPreview)=>{setPreview(v);setMappings({});setCoverage("unknown");setResumeNotice("");setApproved(false);onDraft(undefined);if(!v.existing_release_id){onEdit({release_mbid:v.import.source.id,evidence_key:v.import.evidence_key,review_key:v.review_key,coverage:"unknown",mappings:[]});onShowTracks();}}};
  const options=preview?.import.source.media?.flatMap(m=>(m.tracks??[]).map(t=>({disc:m.position,track:t})))??[];
  const selected=preview?.sources.filter(v=>mappings[v.source.location_id]).map(v=>({...v.source,track_mbid:mappings[v.source.location_id]}))??[];
  const current=!!preview?.review_key&&!preview.existing_release_id&&preview.sources.every(v=>v.observation_state==="observed_unverified");
  return <section aria-label="未登记 MusicBrainz 审核" className="space-y-3">
    <div hidden={section!=="edition"}><MusicBrainzQuery selectedReleaseID={null} openRelease={()=>{}} selectBinding={()=>{}} ungroupedContext={context}/>
    {preview?.existing_release_id&&<p role="status">已有本地发行版 #{preview.existing_release_id} 绑定此外部身份。请使用“采用已有发行”审核目标；不能重复新建。</p>}</div>
    {section==="tracks"&&<section aria-label="外部发行曲目对应" className="space-y-2">
      <Button variant="outline" disabled={disabled||resumeBusy} onClick={onShowEdition}>返回外部版本比较</Button>
      {resumeNotice&&<p role="status">{resumeNotice}</p>}
      {resume&&!preview&&<Button variant="outline" disabled={disabled||resumeBusy} onClick={()=>void restore()}>核查并恢复原外部对应</Button>}
      {!preview||preview.existing_release_id?<p>先明确审核外部发行版本。</p>:<>
      <h3 className="font-medium">{externalEditionLabel(preview.import.source)}</h3>
      <p className="text-sm text-muted-foreground">仅采用已审核的外部发行资料；以下对应默认不选择。Track MBID 表示发行轨位，不证明相同录音。未选择的音源不会关联。</p>
      <Table headers={["待采用字段","值"]} rows={[["标题",preview.import.release.title],["日期",preview.import.release.release_date??"未知"],["厂牌",preview.import.release.label??"未知"],["目录号",preview.import.release.catalog_number??"未知"]]}/>
      {preview.import.warnings.map((v,i)=><p className="text-sm" key={i}>{v}</p>)}
      <details><summary>完整外部来源证据</summary><pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(preview.import.source,null,2)}</pre></details>
      <Table scrollClassName="max-h-[55vh] overflow-auto" headers={["原始来源","本地碟 / 轨","外部目标轨位"]} rows={preview.sources.map(v=>[<div>{v.title.values.join("；")||"未知"}<div className="text-xs text-muted-foreground">{evidence.find(e=>e.file.location_id===v.source.location_id)?.file.relative_path}</div></div>,(v.disc??"未知")+" / "+(v.track??"未知"),<select aria-label={"外部目标曲目，来源 #"+v.source.location_id} className="max-w-full rounded-md border border-border p-2" disabled={disabled||!current} value={mappings[v.source.location_id]??""} onChange={e=>{const next={...mappings,[v.source.location_id]:e.target.value};setMappings(next);setApproved(false);onDraft(undefined);if(current)onEdit({release_mbid:preview.import.source.id,evidence_key:preview.import.evidence_key,review_key:preview.review_key,coverage,mappings:preview.sources.filter(s=>next[s.source.location_id]).map(s=>({...s.source,track_mbid:next[s.source.location_id]}))});}}><option value="">不关联</option>{options.map(({disc,track})=><option key={track.id} value={track.id} disabled={Object.entries(mappings).some(([id,val])=>Number(id)!==v.source.location_id&&val===track.id)}>碟 {disc??"未知"} / 轨 {track.number??track.position??"未知"} · {track.title??"未知"}</option>)}</select>])}/>
      <p role="status">明确选择 {selected.length} / {preview.sources.length} 首来源；外部声明轨数不代表本地持有。</p>
      {!current&&<p role="alert">来源证据不足，暂不能确认。</p>}
      <Button disabled={disabled||!current||approved} onClick={()=>{onDraft({release_mbid:preview.import.source.id,evidence_key:preview.import.evidence_key,review_key:preview.review_key,coverage,mappings:selected},externalEditionLabel(preview.import.source),{fields:[["发行名称",preview.import.source.title],["日期",preview.import.source.date??"未知"],["地区",preview.import.source.country??"未知"],["厂牌",preview.import.release.label??"未知"],["目录号",preview.import.release.catalog_number??"未知"],["条码",preview.import.source.barcode??"未知"],["介质",preview.import.source.media?.map(m=>m.format??"未知").join("；")||"未知"]],tracks:preview.sources.map(v=>{const opt=options.find(o=>o.track.id===mappings[v.source.location_id]);return {source:evidence.find(e=>e.file.location_id===v.source.location_id)?.file.relative_path??"未知",target:opt?"碟 "+(opt.disc??"未知")+" / 轨 "+(opt.track.number??opt.track.position??"未知")+" · "+(opt.track.title??"未知"):"未选择",selected:!!opt};})});setApproved(true);}}>{selected.length===0?"确认外部发行（不关联音源）":"确认外部发行及所选 "+selected.length+" 首对应"}</Button>
      {approved&&<p role="status">外部资料及所选对应已审核，尚未提交。</p>}
      </>}
    </section>}
  </section>;
}
