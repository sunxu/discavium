import {validImportCoverSelection} from "./import-review-state";
import {useEffect,useRef,useState} from "react";
import {api} from "./api";
import type {FileEntry} from "./api";
import {recoveryHeaders} from "./recovery-storage";
import {Button} from "./ui";
import {sameCoverSource,sameCoverSelection} from "./import-cover-selection";
import type {ImportCoverCandidates,ImportCoverSelection} from "./import-cover-selection";

export function ImportCoverPanel({members,selection,disabled,onSelect}:{members:FileEntry[];selection?:ImportCoverSelection;disabled:boolean;onSelect:(v:ImportCoverSelection|undefined)=>void}) {
  const [data,setData]=useState<ImportCoverCandidates|null>(null), [loading,setLoading]=useState(false),[error,setError]=useState("");
  const [preview,setPreview]=useState<{selection:ImportCoverSelection;url:string}|null>(null);
  const [decoded,setDecoded]=useState(false);
  const request=useRef<AbortController|null>(null), url=useRef<string|null>(null);
  useEffect(()=>()=>{request.current?.abort();if(url.current)URL.revokeObjectURL(url.current);},[]);
  const label=(v:ImportCoverSelection)=>`${members.find(f=>sameCoverSource(f,v.source))?.relative_path??"来源已失效"} · ${v.kind==="directory"?"目录图片":"内嵌正面图 #"+v.picture_index}`;
  const clearPreview=()=>{if(url.current)URL.revokeObjectURL(url.current);url.current=null;setPreview(null);setDecoded(false);};
  async function discover(){
    if(disabled||loading)return;
    const controller=new AbortController();request.current=controller;setLoading(true);setError("");clearPreview();
    try{const out=await api<ImportCoverCandidates>("/archives/ungrouped-cover-candidates","POST",{sources:members.map(({location_id,original_file_id,version_id})=>({location_id,original_file_id,version_id}))},controller.signal);if(!controller.signal.aborted)setData(out);}
    catch(e){if(!controller.signal.aborted){setData(null);setError(String(e));}}
    finally{if(!controller.signal.aborted)setLoading(false);}
  }
  async function inspect(v:ImportCoverSelection){
    if(disabled||loading||!validImportCoverSelection(v,members))return;
    const controller=new AbortController();request.current=controller;setLoading(true);setError("");clearPreview();
    try{const res=await fetch("/api/archives/ungrouped-cover-preview",{method:"POST",credentials:"same-origin",headers:{...recoveryHeaders(),"Content-Type":"application/json","X-Discavium-Write":"1"},body:JSON.stringify(v),signal:controller.signal});if(!res.ok)throw Error((await res.text()).trim());const blob=await res.blob();if(res.headers.get("X-Cover-SHA256")!==v.expected_sha256||!["image/png","image/jpeg"].includes(blob.type)||blob.size<1||blob.size>8*1024*1024)throw Error("图片证据已变化，请重新查找封面");if(controller.signal.aborted)return;url.current=URL.createObjectURL(blob);setPreview({selection:v,url:url.current});}
    catch(e){if(!controller.signal.aborted)setError(String(e));}
    finally{if(!controller.signal.aborted)setLoading(false);}
  }
  return <section aria-label="导入封面" className="space-y-2 border-t border-border pt-3">
    <h3 className="font-medium">发行封面</h3><p className="text-sm text-muted-foreground">仅核对当前档案成员的目录图与内嵌正面图。相同图片按内容合并；不自动采用或覆盖已有封面。</p>
    <p className="text-sm">{selection?<>已选待采用：{label(selection)}</>:"本次不采用封面"}</p>
    {selection&&<Button variant="outline" disabled={disabled||loading} onClick={()=>onSelect(undefined)}>本次不采用</Button>}
    <Button variant="outline" disabled={disabled||loading} onClick={()=>void discover()}>{loading?"核对中…":data?"重新查找封面":"查找封面候选"}</Button>
    {error&&<p role="alert" className="text-sm text-destructive">{error}</p>}
    {data&&<><p className="text-sm">{data.candidates.length?`${data.candidates.length} 张不同图片`:(data.issues.length?"暂无可核验候选，部分来源未能核验。":"没有符合条件的图片，可正常不采用。")}</p>
      {data.candidates.map(c=><div key={c.image.sha256} className="space-y-1 rounded-md border border-border p-2"><p className="text-sm">{c.image.width} × {c.image.height} · {c.image.mime} · {c.sources.length} 个来源</p>{c.sources.map(s=><div key={s.source.location_id+":"+s.picture_index} className="flex flex-wrap items-center gap-2"><span className="min-w-0 break-all text-sm">{label(s)}</span><Button variant="outline" disabled={disabled||loading} onClick={()=>void inspect(s)}>核对图片</Button></div>)}</div>)}
      {!!data.issues.length&&<details><summary>未能核验的来源（{data.issues.length}）</summary>{data.issues.map((v,i)=><p key={i} className="break-all text-sm">{members.find(f=>sameCoverSource(f,v.source))?.relative_path??"来源已失效"}：{v.reason}</p>)}</details>}
    </>}
    {preview&&<div className="space-y-2"><img src={preview.url} alt="所选候选封面" className="h-40 max-w-full object-contain" onLoad={()=>setDecoded(true)} onError={()=>{setDecoded(false);setError("图片无法显示");}}/><p className="break-all text-sm">{label(preview.selection)}</p><Button disabled={disabled||loading||!decoded||!!selection&&sameCoverSelection(selection,preview.selection)} onClick={()=>onSelect(preview.selection)}>{selection&&sameCoverSelection(selection,preview.selection)?"已选择":"采用此封面"}</Button></div>}
  </section>;
}
