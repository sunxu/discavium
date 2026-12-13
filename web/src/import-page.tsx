import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {api} from "./api";
import type {FileEntry} from "./api";
import {Button,Card,Input} from "./ui";
import {Field,Status,Table,useLoad} from "./common";
import {confirmArchive,useArchiveBatch,cueTrackCount,readArchiveBatch} from "./archive-batch";
import type {ReviewedArchive} from "./archive-batch";
import {reviewStorage} from "./recovery-storage";
import {packImportWorkspace,unpackImportWorkspace} from "./import-workspace-storage";
import {ImportReviewWorkspace} from "./import-review-workspace";
import {ImportStages,ImportPanel,ImportStatistics} from "./product-import";
import {createReviewRows,confirmable,reviewStatusText,reopenRejectedReview} from "./import-review-state";
import type {CandidateSuggestion,ReviewRow,ReviewDisplay} from "./import-review-state";

function FrozenReviewOperations({display,payload}:{display?:ReviewDisplay;payload:ReviewedArchive}){
  if(!payload.cue&&!display)return null;
  const cue=payload.cue;
  // 历史队列缺少可读快照时，只展示实际冻结身份，不推测名称。
  const fallback=cue?[...cue.mappings.map(m=>({source:"CUE 轨 "+m.number,target:"目标碟 #"+cue.plan.target_disc_id+" / 曲目 #"+m.track_id,operation:"建立对应",evidence:"历史冻结请求"})),...(cue.external?.mappings??[]).map(m=>({source:"CUE 轨 "+m.number,target:"Release MBID "+cue.external!.release_mbid+" · 碟 "+cue.external!.medium_position+" · Track MBID "+m.track_mbid,operation:"建立对应",evidence:"历史冻结请求"})),...(cue.registration?.additions??[]).map(t=>({source:"CUE 轨 "+t.number,target:"碟 "+(cue.registration?.new_disc?.number??cue.plan.target_disc_id)+" / 轨 "+t.number+" · "+(t.title??"标题未提供"),operation:"明确新增并关联",evidence:"历史冻结请求"}))]:[];
  return <section aria-label={payload.name+" · 冻结审核摘要"} className="space-y-2">{!!display?.fields.length&&<><h4 className="font-medium">{payload.name} · 本次发行资料采用</h4><Table headers={["资料","审核结果"]} rows={display.fields}/></>}<details><summary>{payload.name} · 冻结逐曲目操作清单（确认时计划）</summary>{!display&&<p>历史请求未保存完整审核说明；仅列实际冻结映射。</p>}<Table headers={["来源曲目","目标","本次操作",cue?"审核说明及 FILE 身份":"审核说明"]} rows={(display?.tracks??fallback).map(t=>[t.source,t.target,t.operation??("selected" in t?(t.selected?"建立对应":"保持未关联"):"原审核选择"),t.evidence??"—"])}/></details></section>;
}

type Draft={storage:string;dir:string;rows:ReviewRow[]|null;holding?:string};
const key="discavium:import-workspace";
const legacyKey="discavium:ungrouped-confirm";
const oldDraftKey="discavium:import-draft";
let memory:{scope:string;draft:Draft}|undefined;
function readWorkspace():Draft {
  if(memory&&memory.scope===document.documentElement.dataset.recoveryScope)return memory.draft;
  try{
    const raw=reviewStorage.getItem(key);
    if(raw){const v=unpackImportWorkspace(raw) as Draft;if(typeof v.storage==="string"&&typeof v.dir==="string"&&(v.rows===null||Array.isArray(v.rows)))return v;}
    // 旧未提交草稿仍可重新审核，不移植旧确认资格；冻结请求另由原回执入口恢复。
    const previous=reviewStorage.getItem(oldDraftKey);
    if(previous){
      const v=JSON.parse(previous) as {storage:string;dir:string;chosen:FileEntry[];excluded:FileEntry[];candidates:CandidateSuggestion[]|null;name:string};
      const taken=new Set([...(v.chosen??[]),...(v.excluded??[])].map(f=>f.original_file_id));
      const suggestions=(v.candidates??[]).map(r=>({...r,members:r.members.filter(f=>!taken.has(f.original_file_id))})).filter(r=>r.members.length);
      const rows=createReviewRows(suggestions);
      if(v.chosen?.length||v.excluded?.length)rows.unshift({id:"restored-manual",name:v.name||"待重新审核的档案",directory:v.dir,members:v.chosen??[],excluded:v.excluded??[],reasons:["manual_members"],revision:0,status:"review",selected:false,tab:"members"});
      return {storage:v.storage??"",dir:v.dir??".",rows:rows.length?rows:null};
    }
  }catch{/* 无法读取的未提交草稿不冒充有效证据。 */}
  return {storage:"",dir:".",rows:null};
}
function sameSources(row:ReviewRow,payload:ReviewedArchive) {
  const keys=payload.sources.map(v=>[v.location_id,v.original_file_id,v.version_id].join(":")).sort();
  const actual=row.members.map(v=>[v.location_id,v.original_file_id,v.version_id].join(":")).sort();
  return keys.length===actual.length&&keys.every((v,i)=>v===actual[i]);
}
function legacyRequest():ReviewedArchive|null {
  try{const raw=reviewStorage.getItem(legacyKey);return raw?JSON.parse(raw):null;}catch{return null;}
}
// 待办仅读取当前管理库、本会话已有审核草稿和实际回执，不扫描、不查询外部、不写入。
export function PendingImportTasks({openImport}:{openImport:(rowID?:string)=>void}){
  const {rows}=readWorkspace();
  const batch=readArchiveBatch();
  const frozen=legacyRequest();
  const unfinished=!!batch?.items.some(v=>v.state==="waiting"||v.state==="unknown");
  const candidates=(rows??[]).filter(r=>r.status!=="done"&&!batch?.items.some(v=>sameSources(r,v.payload)&&v.state!=="rejected")&&!(frozen&&sameSources(r,frozen)));
  const rejected=(r:ReviewRow)=>!!batch?.items.some(v=>v.state==="rejected"&&sameSources(r,v.payload));
  const ready=candidates.filter(r=>!rejected(r)&&confirmable(r));
  const review=candidates.filter(r=>rejected(r)||!confirmable(r));
  const queued=!!batch||!!frozen||!!reviewStorage.getItem("discavium:ungrouped-batch-draft");
  function tasks(title:string,items:ReviewRow[],all=false){
    return <Card title={title+"（"+items.length+"）"}>{all&&items.length>0&&<Button className="mb-2" variant="outline" onClick={()=>openImport()}>集中审核剩余候选</Button>}{items.length?<div className="max-h-80 overflow-auto divide-y divide-border">{items.map(r=><div key={r.id} className="flex flex-wrap items-center justify-between gap-2 py-2"><div className="min-w-0 flex-1"><p className="font-medium break-words">{r.name}</p><p className="text-xs text-muted-foreground">{rejected(r)?"明确拒绝，需重新审核":reviewStatusText(r)} · {r.members.length} 个成员</p></div><Button variant="outline" onClick={()=>openImport(queued?undefined:r.id)}>{queued?"打开导入进度":"继续整理"}</Button></div>)}</div>:<p className="text-sm text-muted-foreground">暂无此类事项。</p>}</Card>;
  }
  return <section aria-label="导入整理任务" className="space-y-3">
    {(unfinished||frozen)&&<Card title="有未决导入提交"><p className="mb-2 text-sm">保留同一冻结请求；不会自动提交其他候选。</p><Button onClick={()=>openImport()}>继续同一提交</Button></Card>}
    {batch&&!unfinished&&<Card title="已结束的导入批次"><p className="mb-2 text-sm">查看实际逐项结果，再继续整理尚未完成的候选。</p><Button variant="outline" onClick={()=>openImport()}>查看导入结果</Button></Card>}
    {tasks("尚未提交的可确认候选",ready,true)}
    {tasks("需审核或暂缓的候选",review)}
    <p className="text-xs text-muted-foreground">仅统计当前标签页已分析的候选，不代表整个音乐收藏的待办总数。</p>
  </section>;
}

export function ImportPage({openStorage,openArchive,openRelease,openPending,openCollection,initialFocus}:{openStorage:()=>void;openArchive:(id:number)=>void;openRelease:(id:number)=>void;openPending:()=>void;openCollection:()=>void;initialFocus?:string}){
  const [restored]=useState(readWorkspace);
  const [storage,setStorage]=useState(restored.storage);
  const [dir,setDir]=useState(restored.dir);
  const [rows,setRows]=useState<ReviewRow[]|null>(restored.rows);
  const [error,setError]=useState("");
  const [busy,setBusy]=useState(false);
  const [saveError,setSaveError]=useState(false);
  const pending=useRef(false);
  const storages=useLoad<{id:number;root_path:string}[]>("/storages");
  const [frozen,setFrozen]=useState(legacyRequest);
  const [holding,setHolding]=useState(restored.holding==="held"?"held":"unknown");
  const batch=useArchiveBatch(()=>{},false);
  const [confirmation,setConfirmation]=useState(batch.hasDrafts);
  const [reviewFocus,setReviewFocus]=useState(initialFocus);
  const locked=busy||batch.locked||!!frozen;
  const scopeStage=rows===null&&!batch.batch&&!confirmation&&!frozen;
  const header=<header className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="text-xl font-semibold">导入音乐</h2><p className="text-sm text-muted-foreground">发现原始收藏，识别发行资料，集中确认。不会移动或修改原始文件。</p></div>{!scopeStage&&<Button variant="outline" disabled={busy||batch.busy} onClick={()=>{if(saveError&&!window.confirm("当前草稿未能写入恢复存储，退出后刷新可能丢失草稿，是否继续？"))return;openCollection();}}>退出导入</Button>}</header>;
  // 在当前 React 提交周期内写入恢复存储；不依赖后续空闲任务。
  useLayoutEffect(()=>{
    const next={storage,dir,rows,holding};memory={scope:document.documentElement.dataset.recoveryScope??"",draft:next};
    try{
      if(rows===null){reviewStorage.removeItem(key);reviewStorage.removeItem(oldDraftKey);}
      else{
        const data=packImportWorkspace(next);
        reviewStorage.setItem(key,data);
        reviewStorage.removeItem(oldDraftKey);
      }
      setSaveError(false);
    }catch{setSaveError(true);try{reviewStorage.removeItem(key);}catch{/* 保留警告 */}}
  },[storage,dir,rows,holding]);
  useEffect(()=>{
    if(!saveError)return;
    const warn=(e:BeforeUnloadEvent)=>{e.preventDefault();e.returnValue="";};
    window.addEventListener("beforeunload",warn);return()=>window.removeEventListener("beforeunload",warn);
  },[saveError]);
  async function analyzeScope(){
    if(locked||pending.current||!storage||!dir.trim())return;
    pending.current=true;setBusy(true);setError("");
    try{setRows(createReviewRows(await api<CandidateSuggestion[]>("/archives/ungrouped-candidates?storage_id="+encodeURIComponent(storage)+"&dir="+encodeURIComponent(dir))));}
    catch(e){setError(String(e));}
    finally{pending.current=false;setBusy(false);}
  }
  async function send(payload:ReviewedArchive){
    if(pending.current)return;
    pending.current=true;setBusy(true);setError("");
    try{const receipt=await confirmArchive(payload);reviewStorage.removeItem(legacyKey);setFrozen(null);openArchive(receipt.archive.id);}
    catch(e){setError(String(e));}
    finally{pending.current=false;setBusy(false);}
  }
  function returnReview(){
    if(locked)return;
    // 仅未提交的确认草稿可返回审核；下一次按当前勾选重新冻结。
    // 未提交的逐档案声明属于审核对象，返回时保留，不改变已审核映射。
    const drafts=batch.drafts;
    if(batch.clearDrafts()){
      setRows(old=>old?.map(r=>{
        const d=drafts.find(v=>sameSources(r,v.payload));
        if(!d||r.status!=="ready"||!r.choice)return r;
        const {local_match,new_release,musicbrainz,cue,cover}=d.payload;
        return {...r,choice:{local_match,new_release,musicbrainz,cue,cover}};
      })??null);
      setConfirmation(false);
    }
  }
  function removeSelected(i:number){
    if(locked)return;
    const draft=batch.drafts[i];if(!draft)return;
    if(!batch.removeDraft(i))return;
    setRows(old=>old?.map(r=>{
      if(!sameSources(r,draft.payload))return r;
      const {local_match,new_release,musicbrainz,cue,cover}=draft.payload;
      return {...r,selected:false,...(r.status==="ready"&&r.choice?{choice:{local_match,new_release,musicbrainz,cue,cover}}:{})};
    })??null);
    if(batch.drafts.length===1)setConfirmation(false);
  }
  function resetFacts(){setConfirmation(false);setHolding("unknown");setError("");}
  function continueRemaining(){
    if(!batch.batch||batch.unfinished||batch.busy)return;
    const items=batch.batch.items;
    if(!batch.resetCompleted())return;
    setRows(old=>old?.map(r=>{
      const item=items.find(v=>sameSources(r,v.payload));
      return !item?r:item.state==="success"?{...r,status:"done",selected:false,choice:(item.payload.local_match||item.payload.new_release||item.payload.musicbrainz||item.payload.cue)?{local_match:item.payload.local_match,new_release:item.payload.new_release,musicbrainz:item.payload.musicbrainz,cue:item.payload.cue,cover:item.payload.cover}:undefined,completion:item.archiveID&&item.result?{archiveID:item.archiveID,releaseID:item.result.releaseID,coverage:item.result.coverage,mappedTracks:item.result.mappedTracks,reviewedTracks:item.result.reviewedTracks,targetTracks:item.result.targetTracks,targetDiscTracks:item.result.targetDiscTracks,targetDiscNumber:item.result.targetDiscNumber,holding:item.result.holding,links:item.result.links??[]}:undefined}: reopenRejectedReview(r,{local_match:item.payload.local_match,new_release:item.payload.new_release,musicbrainz:item.payload.musicbrainz,cue:item.payload.cue},item.error??"服务端明确拒绝",item.targetLabel);
    })??null);resetFacts();
  }
  function newScan(){
    if(batch.batch&&rows?.some(r=>r.status!=="done"&&!batch.batch?.items.some(v=>v.state==="success"&&sameSources(r,v.payload)))&&!window.confirm("更换目录将放弃尚未提交的候选审核草稿，是否继续？"))return;
    if(batch.batch&&!batch.resetCompleted())return;
    setRows(null);resetFacts();
  }
  function back(){
    if(locked||!window.confirm("返回范围选择将放弃本次未提交审核草稿，是否继续？"))return;
    if(batch.clearDrafts())newScan();
  }
  if (rows===null&&!batch.batch&&!confirmation&&!frozen) return <>{header}<ImportStages current={0}/><ImportPanel title="选择要整理的音乐目录">
    <p className="mb-3 text-sm text-muted-foreground">选择已登记存储中的范围。分析只生成候选，不修改原件，不建立正式关系。</p>
    <Status error={storages.error || error} loading={!storages.data || busy} />
    {storages.data?.length === 0 ? <><p className="mb-3">尚未登记音乐存储。先授权登记并扫描音乐目录，再返回这里整理。</p><Button onClick={openStorage}>前往存储管理</Button></> : storages.data && <form className="space-y-3" onSubmit={e=>{e.preventDefault();analyzeScope();}}>
      <Field label="音乐目录"><select aria-label="音乐目录" className="w-full max-w-full rounded-md border border-border p-2" value={storage} disabled={busy} onChange={e=>setStorage(e.target.value)}><option value="">请选择已登记存储</option>{storages.data.map(v=><option key={v.id} value={v.id}>{v.root_path}</option>)}</select></Field>
      <Field label="相对目录（默认整个存储）"><Input value={dir} disabled={busy || !storage} onChange={e=>setDir(e.target.value)} /></Field>
      <p className="text-sm text-muted-foreground">本地目录、标签及 CUE 信息用于形成候选。MusicBrainz 查询需主动发起。</p>
      <div className="flex flex-wrap gap-2"><Button type="submit" disabled={busy || !storage || !dir.trim()}>分析目录</Button><Button type="button" variant="outline" disabled={busy} onClick={openStorage}>管理存储目录</Button></div>
    </form>}
  </ImportPanel></>;

  if(confirmation || batch.batch || frozen) {
    const items=batch.batch?.items ?? [];
    const complete=!!batch.batch && !batch.unfinished && !batch.busy;
    const successful=items.filter(v=>v.state==="success");
    const rejected=items.filter(v=>v.state==="rejected");
    const unknown=items.filter(v=>v.state==="unknown");
    const waiting=items.filter(v=>v.state==="waiting");
    const identified=successful.filter(v=>v.result?.releaseID!==undefined);
    const deferred=successful.filter(v=>!v.result?.releaseID||v.result.mappedTracks<v.result.reviewedTracks||v.result.targetTracks!==undefined&&v.result.mappedTracks<v.result.targetTracks||v.result.targetDiscTracks!==undefined&&v.result.mappedTracks<v.result.targetDiscTracks||v.result.mappedTracks===0);
    // 未选候选仍属于本次分析范围；不能因冻结批次只包含已选项而漏报。
    const outside=(rows??[]).filter(r=>!items.some(v=>sameSources(r,v.payload)));
    const outsideReady=outside.filter(r=>r.status!=="done"&&confirmable(r));
    const outsideReview=outside.filter(r=>r.status!=="done"&&!confirmable(r));
    const outsideDone=outside.filter(r=>r.status==="done");
    const outsideDeferred=outsideDone.filter(r=>!r.completion?.releaseID||r.completion.mappedTracks===0||r.completion.reviewedTracks!==undefined&&r.completion.mappedTracks<r.completion.reviewedTracks||r.completion.targetTracks!==undefined&&r.completion.mappedTracks<r.completion.targetTracks||r.completion.targetDiscTracks!==undefined&&r.completion.mappedTracks<r.completion.targetDiscTracks);
    const remaining=outsideReady.length+outsideReview.length+rejected.length;
    const ready=batch.drafts.filter(v=>v.payload.local_match||v.payload.new_release||v.payload.musicbrainz||v.payload.cue);
    return <>{header}<ImportStages current={complete?3:2}/>
      <ImportPanel title={complete?"本次导入结果":"确认导入"}>
        {frozen ? <><p role="status">原建档请求结果未知。仅重试同一请求，不重新建档。</p><p>{frozen.name} · {frozen.sources.length} 个成员</p><Button disabled={busy} onClick={()=>void send(frozen)}>重试同一建档请求</Button></> :
        !batch.batch ? <><h3 className="mb-2 font-medium">确认 {batch.drafts.length} 份原始收藏</h3><p className="mb-3 text-sm text-muted-foreground">固定本次选择范围；未选中的候选不会提交。只有明确审核的发行目标和曲目对应才会写入。</p>
        <ImportStatistics label="确认范围统计" items={[["新登记资源",batch.drafts.length],["拟完成发行识别",ready.length],["拟固定曲目",ready.reduce((n,v)=>n+(v.payload.local_match?.mappings.length??v.payload.new_release?.fixed_sources.length??v.payload.musicbrainz?.mappings.length??(v.payload.cue?cueTrackCount(v.payload.cue):0)),0)]]}/>
        <Table headers={["原始收藏","成员","本次操作","发行归属","操作"]} rows={batch.drafts.map((v,i)=>[<div>{v.payload.name}<details><summary>冻结成员</summary><ul className="text-xs break-all">{v.paths.map(p=><li key={p}>{p}</li>)}</ul></details></div>,v.payload.sources.length,v.payload.cue?"确认 "+(v.targetLabel??"CUE 发行")+(v.payload.cue.external?(cueTrackCount(v.payload.cue)?" · 所选曲目 "+cueTrackCount(v.payload.cue)+" 首":" · 不关联音源"):" · 所选曲目 "+cueTrackCount(v.payload.cue)+" 首"):v.payload.musicbrainz?"采用 MusicBrainz 发行 · "+(v.targetLabel??"外部发行")+" · 所选音源 "+v.payload.musicbrainz.mappings.length+" 首":v.payload.new_release?"新建发行 · "+v.payload.new_release.release.title+" · 所选音源 "+v.payload.new_release.fixed_sources.length+" 首":v.payload.local_match?"确认 "+(v.targetLabel??"所选本地发行")+" · 所选音源 "+v.payload.local_match.mappings.length+" 首" :"仅登记原始资源",(v.payload.local_match||v.payload.new_release||v.payload.musicbrainz||v.payload.cue)?<select aria-label={ready.length===1?"发行归属范围":"发行归属范围："+v.payload.name+"（"+(i+1)+"）"} value={v.payload.local_match?.coverage??v.payload.new_release?.coverage??v.payload.musicbrainz?.coverage??v.payload.cue?.coverage??"unknown"} onChange={e=>{const coverage=e.target.value;if(!batch.setDraftCoverage(v.payload.request_key,coverage))return;setRows(old=>old?.map(r=>sameSources(r,v.payload)&&r.choice?{...r,choice:{...(r.choice.local_match?{local_match:{...r.choice.local_match,coverage}}:{}),...(r.choice.new_release?{new_release:{...r.choice.new_release,coverage}}:{}),...(r.choice.musicbrainz?{musicbrainz:{...r.choice.musicbrainz,coverage}}:{}),...(r.choice.cue?{cue:{...r.choice.cue,coverage}}:{}),cover:r.choice.cover}}:r)??null);}}><option value="unknown">未知</option><option value="partial">部分</option><option value="whole">整版</option></select>:"不适用",<Button variant="outline" onClick={()=>removeSelected(i)}>移除此项</Button>])}/>
        {batch.drafts.filter(v=>v.payload.cover).map(v=><p key={v.payload.request_key} className="break-all text-sm">{v.payload.name} · 本次采用封面：{v.paths[v.payload.sources.findIndex(s=>s.location_id===v.payload.cover!.source.location_id)]} · SHA-256 {v.payload.cover!.expected_sha256}</p>)}
        {batch.drafts.filter(v=>v.payload.cue||v.display).map(v=><FrozenReviewOperations key={v.payload.request_key} display={v.display} payload={v.payload}/>)}
        <div className="mt-3 grid gap-3 sm:grid-cols-2"><Field label="新登记资源的持有事实"><select aria-label="新登记资源的持有事实" value={holding} onChange={e=>setHolding(e.target.value)}><option value="unknown">暂不声明（未知）</option><option value="held">确认新登记资源当前持有</option></select></Field>{ready.length>0?<p className="text-sm text-muted-foreground">请在每份档案所在行分别声明发行归属。默认未知，改变一项不影响其他项。</p>:<p className="text-sm text-muted-foreground">仅登记资源，不存在发行归属范围。</p>}</div>
        <p className="text-sm text-muted-foreground">整版归属是人工声明，不代表完整原抓或独立副本。已有活动音源不会自动替换。</p>
        <div className="mt-3 flex flex-wrap gap-2"><Button variant="outline" onClick={returnReview}>返回审核</Button><Button disabled={batch.busy || !batch.drafts.length} onClick={()=>batch.startImport(holding)}>确认导入 {batch.drafts.length} 项</Button></div></> :
        <><ImportStatistics label="导入结果统计" columns={4} items={[["登记完成",successful.length+outsideDone.length],["尚未提交",waiting.length+outsideReady.length],["待审核或继续识别",deferred.length+outsideDeferred.length+rejected.length+outsideReview.length],["结果未知",unknown.length]]}/>
        <p className="mb-3 text-sm text-muted-foreground">统计包含当前分析范围；本次未选中的候选不会提交，也不会丢弃。仅登记资源不等同于完成识别，登记完成与待审核可重叠。本次实际确认发行归属 {identified.length} 项，固定 {identified.reduce((n,v)=>n+(v.result?.mappedTracks??0),0)} 首曲目。{identified.every(v=>Array.isArray(v.result?.links))?<>本次实际建立 {identified.reduce((n,v)=>n+(v.result?.links?.length??0),0)} 条音源关联。</>:<>部分历史回执未保留关联明细，不推定实际关联条数。</>}</p>
        <Table headers={["原始收藏","成员数","实际结果","本次覆盖范围","后续操作"]} rows={[...items.map(v=>[<div>{v.payload.name}{v.targetLabel&&<p className="text-xs text-muted-foreground">{v.targetLabel}</p>}</div>,v.payload.sources.length,({waiting:"尚未提交",unknown:"结果未知",rejected:"明确拒绝："+(v.error??""),success:v.result?.releaseID?(v.result.mappedTracks?"已识别，已固定 "+v.result.mappedTracks+" 首曲目":"已登记并归属，音源待审核"):"已登记原始资源，待识别"})[v.state],v.state==="success"&&v.result?.releaseID?<div className="space-y-1"><p>已固定 {v.result.mappedTracks} / {v.result.reviewedTracks} 首本地审核来源</p>{v.result.targetTracks!==undefined?<><p>本次关联 {v.result.mappedTracks} / {v.result.targetTracks} 个登记曲位</p><p className="text-muted-foreground">本次未关联 {Math.max(0,v.result.targetTracks-v.result.mappedTracks)} 个登记曲位</p></>:<p className="text-muted-foreground">整版目标总曲位未核验</p>}{v.result.targetDiscTracks!==undefined&&<><p>目标碟 {v.result.targetDiscNumber??"未知"}：本次关联 {v.result.mappedTracks} / {v.result.targetDiscTracks} 个登记曲位</p><p>目标碟本次未关联 {Math.max(0,v.result.targetDiscTracks-v.result.mappedTracks)} 个登记曲位</p></>}<p className="text-muted-foreground">发行归属：{v.result.coverage==="whole"?"整版":v.result.coverage==="partial"?"部分":"未知"}</p></div>:"—",v.archiveID!==undefined?<div className="flex flex-wrap gap-2">{v.result?.coverAdopted&&<span className="text-sm">本次封面已采用</span>}{v.result?.releaseID&&<Button variant="outline" disabled={!complete} onClick={()=>openRelease(v.result!.releaseID!)}>查看发行资料</Button>}<Button variant="outline" disabled={!complete} onClick={()=>openArchive(v.archiveID!)}>{v.result?.releaseID?"查看原始档案":"继续识别 #"+v.archiveID}</Button></div>:"—"]),...outside.map(r=>[r.name,r.members.length,r.status==="done"?(outsideDeferred.includes(r)?"已登记，仍待继续识别":"已登记，本次未重复导入"):confirmable(r)?"尚未提交":"待审核或稍后整理",r.completion?<div>{r.targetLabel&&<p>{r.targetLabel}</p>}<p>此前固定 {r.completion.mappedTracks} 首曲目</p>{r.completion.reviewedTracks!==undefined&&<p>此前审核来源 {r.completion.reviewedTracks} 首</p>}{r.completion.targetTracks!==undefined&&<p>此前关联 {r.completion.mappedTracks} / {r.completion.targetTracks} 个登记曲位</p>}{r.completion.targetDiscTracks!==undefined&&<p>此前目标碟 {r.completion.targetDiscNumber??"未知"}：关联 {r.completion.mappedTracks} / {r.completion.targetDiscTracks} 个登记曲位</p>}</div>:"—","—"])]}/>
        {items.filter(v=>v.payload.cue||v.display).map(v=><FrozenReviewOperations key={v.payload.request_key} display={v.display} payload={v.payload}/>)}
        {batch.unfinished && <div className="mt-3"><Button disabled={batch.busy} onClick={batch.resume}>继续同一建档批次</Button><p className="text-sm text-muted-foreground">结果未知时不发送后续项；按原请求恢复。</p></div>}
        {complete && <div className="mt-3 flex flex-wrap gap-2">{remaining>0&&<Button onClick={continueRemaining}>继续整理剩余候选</Button>}<Button onClick={openPending}>查看待办事项</Button><Button variant="outline" onClick={openCollection}>查看音乐收藏</Button><Button variant="outline" onClick={newScan}>继续选择并分析目录</Button></div>}</>}
        <Status error={batch.error || error} loading={busy || batch.busy}/>
      </ImportPanel></>;
  }

  return <>{header}<ImportStages current={1}/>{saveError&&<p role="alert">当前草稿无法保存到标签页；刷新或关闭可能丢失未提交审核，请先处理当前候选。</p>}<ImportReviewWorkspace initialFocus={reviewFocus} rows={rows??[]} onRows={fn=>setRows(old=>fn(old??[]))} locked={locked} onBack={back} onConfirm={items=>{if(!locked&&batch.stageSelection(items.map(({payload,paths,targetLabel,display})=>({payload,paths,targetLabel,display})))){if(items.length===1)setReviewFocus(items[0].rowID);setConfirmation(true);}}}/><Status error={batch.error||error} loading={busy}/></>;
}
