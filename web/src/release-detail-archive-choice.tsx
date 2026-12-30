import { parsedAudio } from "./import-review-state";
import {useEffect,useState} from "react";
import {api} from "./api";
import type {FileEntry,MemberEvidence,TagPreview,TagTrack} from "./api";
import {Button} from "./ui";
import {Status,useLoad} from "./common";

type Root={id:number;root_path:string};
function TagEvidence({archiveID,memberID,file}:{archiveID:number;memberID:number;file:FileEntry}){
  const [tag,setTag]=useState<TagTrack>();
  const [error,setError]=useState("");
  useEffect(()=>{
    const controller=new AbortController();
    api<TagPreview>("/archives/"+archiveID+"/tag-preview","POST",{sources:[{archive_member_id:memberID,content_version_id:file.version_id}]},controller.signal).then(v=>{
      if(controller.signal.aborted)return;
      const row=v.tracks[0];
      if(v.archive_id!==archiveID||v.tracks.length!==1||row?.source.archive_member_id!==memberID||row.source.content_version_id!==file.version_id)throw Error("返回的标签身份不一致");
      setTag(row);
    }).catch(e=>{if(!controller.signal.aborted)setError(String(e));});
    return ()=>controller.abort();
  },[archiveID,memberID,file.version_id]);
  return <>{error?<p className="rd-muted">碟轨证据读取失败：{error}</p>:tag?<p>标签碟 {tag.disc.number??"未知"} · 轨 {tag.track.number??"未知"} · {tag.fields.TITLE?.values?.join(" / ")||"标题未知"}（登记标签，不是已确认对应）</p>:<p className="rd-muted">正在读取碟轨标签…</p>}</>;
}
function LocationEvidence({archiveID,member,file,roots,automatic}:{archiveID:number;member:MemberEvidence;file:FileEntry;roots:Root[];automatic:boolean}){
  const [show,setShow]=useState(automatic);
  const root=roots.find(v=>v.id===file.storage_id);
  const eligible=!member.ended_at&&parsedAudio(file)&&file.observation_state==="observed_unverified";
  return <li className="rd-choice-location">
    <p className="[overflow-wrap:anywhere]">{root?<>{root.root_path} / </>:"存储 #"+file.storage_id+" · "}{file.relative_path}</p>
    <p className="rd-muted">存储 #{file.storage_id} · 位置 #{file.location_id} · 成员 #{member.id} · 内容版本 #{file.version_id} · {file.format} · {file.observation_state==="observed_unverified"?"已观察，未校验":"登记观察待核查"}</p>
    {eligible?(show?<TagEvidence archiveID={archiveID} memberID={member.id} file={file}/>:<Button type="button" variant="outline" onClick={()=>setShow(true)}>读取此版本碟轨标签</Button>):<p className="rd-muted">{file.format==="cue"?"CUE 碟轨需在审核中明确来源与编码":"此位置不具备明确普通分轨标签读取条件"}</p>}
  </li>;
}
function MemberLocations({archiveID,member,roots}:{archiveID:number;member:MemberEvidence;roots:Root[]}){
  const [cursors,setCursors]=useState([0]);
  const page=useLoad<FileEntry[]>("/files?original_file_id="+member.original_file_id+"&limit=5&after="+cursors.at(-1));
  const files=page.data?.filter(v=>v.original_file_id===member.original_file_id);
  return <li className="space-y-1 border-t border-border py-2 min-w-0">
    <p className="font-medium">成员 #{member.id} · {member.ended_at?"已解除（历史）":"活动"} · {member.location_count} 个登记位置</p>
    <Status error={page.error||(page.data&&files?.length!==page.data.length?"返回的文件身份不一致":"")} loading={!page.data}/>
    {files?.length?<ul>{files.map(v=><LocationEvidence key={v.location_id+":"+v.version_id} archiveID={archiveID} member={member} file={v} roots={roots} automatic={files.length===1&&cursors.length===1&&member.location_count===1}/>)}</ul>:page.data&&<p>无当前登记位置，不能据此认定文件丢失。</p>}
    {files&&(cursors.length>1||files.length===5)&&<div className="rd-pagination"><Button type="button" variant="outline" disabled={cursors.length===1} onClick={()=>setCursors(v=>v.slice(0,-1))}>上一组成员位置</Button><Button type="button" variant="outline" disabled={files.length<5} onClick={()=>setCursors(v=>[...v,files.at(-1)!.location_id])}>下一组成员位置</Button></div>}
  </li>;
}
function EvidencePage({archiveID,roots}:{archiveID:number;roots:Root[]}){
  const [cursors,setCursors]=useState([0]);
  const page=useLoad<MemberEvidence[]>("/archives/"+archiveID+"/member-evidence?limit=5&after="+cursors.at(-1));
  return <div className="space-y-2">
    <p className="rd-muted">登记来源与标签证据，仅供辨识；不扫描、不确认归属或音源。每页最多 5 个成员，可继续核对其余位置。</p>
    <Status error={page.error} loading={!page.data}/>
    {page.data&&<><ul aria-label="档案登记来源证据">{page.data.map(v=><MemberLocations key={v.id} archiveID={archiveID} member={v} roots={roots}/>)}</ul>{!page.data.length&&<p>本页无登记成员。</p>}
    {(cursors.length>1||page.data.length===5)&&<div className="rd-pagination"><Button type="button" variant="outline" disabled={cursors.length===1} onClick={()=>setCursors(v=>v.slice(0,-1))}>上一组档案成员</Button><Button type="button" variant="outline" disabled={page.data.length<5} onClick={()=>setCursors(v=>[...v,page.data!.at(-1)!.id])}>下一组档案成员</Button></div>}</>}
  </div>;
}
export function ArchiveChoiceEvidence({archiveID,roots}:{archiveID:number;roots:Root[]}){
  const [open,setOpen]=useState(false);
  return <details onToggle={e=>setOpen(e.currentTarget.open)} className="text-sm min-w-0"><summary className="rd-link cursor-pointer">核对来源路径、版本及碟轨</summary>{open&&<EvidencePage archiveID={archiveID} roots={roots}/>}</details>;
}
