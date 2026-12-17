import type { Evidence } from "./independent-evidence-review";
import { reviewStorage, initializeRecoveryScope } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { api } from "./api";
import type { Archive, Release, CollectionSummary, CollectionRelease } from "./api";
import { Button, Card, Disclosure, Input } from "./ui";
import { Field, Paged, Status, useLoad } from "./common";
import { ReleaseOperations, IdentityManagement } from "./release-operations";
import { CollectionBrowse, CollectionHeader, CollectionTabs, CollectionEmpty, ReleaseObjectRow, RelatedCollectionView, type RelatedCollectionTarget, type CollectionDimension } from "./collection-browse";
import { TagReviewWorkflow } from "./tag-review";
import { CUEReview, readCUEPending } from "./cue-review";
import { ImportPage, PendingImportTasks } from "./import-page";
import { MusicBrainzQuery, MusicBrainzImportHistory } from "./musicbrainz-query";
import { MusicBrainzBindingPanel } from "./musicbrainz-binding";
import { MetadataPanel } from "./metadata-panel";
import { CoverPanel } from "./cover-panel";
import { ReleaseDetailOverview, type DetailSummary } from "./release-detail-overview";
import { ReleaseDetailTracks } from "./release-detail-tracks";
import { ReleaseDetailEditor } from "./release-detail-editor";
import { ReleaseDetailOrdinaryFlow, hasDetailLocalRecovery } from "./release-detail-ordinary-flow";
import { hasDetailCUERecovery } from "./release-detail-cue-flow";
import { NamedPicker } from "./named-picker";
import { BatchPanel } from "./batch-panel";
import { ReleaseBatchPanel } from "./release-batch-panel";
import { FixedSourceReplacement, hasReplacementRecovery } from "./fixed-source-replacement";
import { VirtualMountPage } from "./virtual-mount";
import { CollectionPanel, ReleaseCollectionPanel, ReleaseEvidenceWorkspace } from "./collection";
import { ResourceBrowse, ResourceSummary } from "./resource-browse";
import { SystemDiagnostics } from "./system-diagnostics";
import { ManualRecovery, useTargetControl, Wishlist, type Target } from "./collection-wishlist";
import { DirectoryRefreshRecovery } from "./artist-directory-refresh";
import { ArtistProfileRecovery } from "./artist-profile";
import { GroupCandidateRecovery } from "./group-collection-candidates";
import { EvidenceRecovery } from "./independent-evidence-review";
import { ScopeRecovery } from "./collection-intent-scope";
import { CollectionScopeSettings } from "./collection-scope-settings";
import { StoragePage } from "./storage-page";
import { VerificationPanel } from "./verification-panel";
import type { FileReviewFilter } from "./verification-panel";
import { ReviewRecovery } from "./review-recovery";
import { PendingEvidence, PendingResourceTasks } from "./pending-evidence";
import type { PendingCategory, PendingReleaseFilter, ResourceTaskKind, ResourceTaskHistory } from "./pending-evidence";
import "./index.css";

function Overview({ initialPendingCategory, openArchive, openRelease, openPendingRelease, openUngrouped, openVerification, openStorage, openCandidate, taskHistory, onTaskHistory, evidenceRevision, evidenceReady }: { evidenceRevision?:number;evidenceReady?:()=>void;taskHistory:ResourceTaskHistory;onTaskHistory:(kind:ResourceTaskKind,v:number[])=>void;openCandidate:(rowID?:string)=>void; initialPendingCategory?: PendingCategory; openPendingRelease: (id: number, filter: PendingReleaseFilter) => void; openStorage: () => void; openArchive: (id: number, review?: boolean) => void; openRelease: (id: number) => void; openUngrouped: () => void; openVerification: (filter?: FileReviewFilter) => void }) {
  const storages = useLoad<{ id: number }[]>("/storages?limit=1");
  return <div className="space-y-4"><header><h2 className="text-xl font-semibold">待办事项</h2><p className="text-sm text-muted-foreground">继续现有整理任务，不新增任务分级。</p></header><PendingImportTasks openImport={openCandidate}/><PendingResourceTasks openArchive={openArchive} history={taskHistory} onHistory={onTaskHistory}/><ReviewRecovery key={evidenceRevision??0} openArchive={openArchive} openRelease={openRelease} openVerification={openVerification} /><PendingEvidence initialCategory={initialPendingCategory} revision={evidenceRevision} onReady={evidenceReady} openRelease={openPendingRelease} openUngrouped={openUngrouped} openVerification={openVerification} />{storages.data?.length === 0 && <Card title="首次建档"><p className="mb-3 text-sm text-muted-foreground">当前尚未登记存储目录。请选择已有音乐目录并主动扫描；不会自动扫描或移动原件。</p><Button onClick={openStorage}>选择目录并主动扫描</Button></Card>}</div>;
}
function ArchiveReviewWorkspaces({ archiveID, openRelease }: { archiveID: number; openRelease: (id: number) => void }) {
  const [mode, setMode] = useState<"ordinary" | "cue">(() => readCUEPending(archiveID) ? "cue" : "ordinary");
  const [visited, setVisited] = useState(() => ({ ordinary: mode === "ordinary", cue: mode === "cue" }));
  function open(next: "ordinary" | "cue") {
    setVisited(old => ({ ...old, [next]: true }));
    setMode(next);
  }
  return <section aria-label="档案审核工作区" className="space-y-3">
    <div className="flex flex-wrap gap-2">
      <Button type="button" variant={mode === "ordinary" ? "default" : "outline"} aria-pressed={mode === "ordinary"} onClick={() => open("ordinary")}>普通分轨审核</Button>
      <Button type="button" variant={mode === "cue" ? "default" : "outline"} aria-pressed={mode === "cue"} onClick={() => open("cue")}>CUE 整轨分轨</Button>
    </div>
    <p className="text-sm text-muted-foreground">两条审核流程独立；切换不提交、清除或覆盖已冻结的请求。</p>
    {visited.ordinary && <div hidden={mode !== "ordinary"}><TagReviewWorkflow archiveID={archiveID} openRelease={openRelease} /></div>}
    {visited.cue && <div hidden={mode !== "cue"}><CUEReview archiveID={archiveID} openRelease={openRelease} /></div>}
  </section>;
}
// 普通查看只展示登记事实；显式识别/恢复进入既有审核工作区。折叠保留已访问表单，不重新提交。
function ArchiveObject({id,initialOpen,revision,onChange,back,openRelease}:{id:number;initialOpen:boolean;revision:number;onChange:()=>void;back:()=>void;openRelease:(id:number)=>void}){
  const [open,setOpen]=useState(()=>initialOpen||["cue-confirm","tag-confirm","local-match"].some(k=>reviewStorage.getItem("discavium:"+k+":"+id)!==null));
  const [visited,setVisited]=useState(open);
  function toggle(){if(open){setOpen(false);onChange();}else{setVisited(true);setOpen(true);}}
  return <><Card title={"当前档案 #"+id}><Button type="button" variant="outline" onClick={back}>返回档案列表</Button><ResourceSummary archiveID={id} revision={revision} openRelease={openRelease}/><div className="mt-3"><Button variant={open?"outline":"default"} aria-expanded={open} onClick={toggle}>{open?"收起档案整理与审核":"整理档案与识别发行"}</Button></div></Card>
    {visited&&<div hidden={!open} className="space-y-4"><CollectionPanel archiveID={id} onChange={onChange}/><ArchiveReviewWorkspaces archiveID={id} openRelease={openRelease}/></div>}
  </>;
}
function ArchivePage({ openRelease, selected, setSelected, openImport, initialReview, verificationOpen, openFileReview, closeFileReview, initialReviewArchive }: { openRelease: (id: number) => void; selected: number | null; setSelected: (id: number | null) => void; openImport: () => void; initialReview: FileReviewFilter; verificationOpen:boolean;openFileReview:()=>void;closeFileReview:()=>void;initialReviewArchive:number|null }) {
  const [revision, setRevision] = useState(0);
  const [name, setName] = useState("");
  const [newArchive,setNewArchive]=useState(false);
  const [reviewTarget,setReviewTarget]=useState<number|null>(initialReviewArchive);
  function selectArchive(id:number,review=false){setReviewTarget(review?id:null);setSelected(id);}
  function backToArchives(){setReviewTarget(null);setSelected(null);}
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState("");
  const creatingRef = useRef(false);
  async function createArchive(e: FormEvent) {
    e.preventDefault();
    if (creatingRef.current || !name.trim()) return;
    creatingRef.current = true; setCreating(true); setError("");
    try {
      const out = await api<Archive>("/archives", "POST", { name });
      selectArchive(out.id,true); setName("");setNewArchive(false);
    } catch (e) { setError(String(e) + "；请先检查档案列表，勿盲目重复新建。"); }
    finally { creatingRef.current = false; setCreating(false); setRevision(v => v + 1); }
  }
  return <div className="space-y-4">
    <header><h2 className="text-xl font-semibold">原始资源</h2><p className="text-sm text-muted-foreground">保留不同抓轨和各自来源；不因发行身份相同而合并档案。</p></header>
    <div hidden={selected!==null||verificationOpen}>
      <div className="mb-3 flex flex-wrap gap-2"><Button onClick={openImport}>整理未归组文件</Button><Button variant="outline" onClick={openFileReview}>文件校验与副本</Button><Button variant="outline" aria-expanded={newArchive} onClick={()=>setNewArchive(v=>!v)}>{newArchive?"取消创建":"手动新建独立档案"}</Button></div>
      <Card title="原始档案">
        {newArchive&&<><form className="mb-3 flex flex-wrap items-end gap-2" onSubmit={createArchive}><Field label="新档案名称"><Input required value={name} disabled={creating} onChange={e=>setName(e.target.value)} /></Field><Button type="submit" disabled={creating || !name.trim()}>创建独立档案</Button></form><Status error={error} loading={creating}/><p className="mb-3 text-sm text-muted-foreground">仅创建逻辑档案；来源与持有事实保持未知，不移动文件、不自动关联发行版。</p></>}
        <ResourceBrowse revision={revision} disabled={creating} openArchive={selectArchive} openRelease={openRelease}/>
      </Card>
    </div>
    {verificationOpen?<><div className="flex flex-wrap items-center gap-2"><Button variant="outline" onClick={closeFileReview}>返回档案列表</Button><h3 className="font-medium">文件校验与副本</h3></div><VerificationPanel key={initialReview} initialReview={initialReview}/></>:selected!==null?<ArchiveObject key={selected} id={selected} initialOpen={reviewTarget===selected} revision={revision} onChange={()=>setRevision(v=>v+1)} back={backToArchives} openRelease={openRelease}/>:null}
  </div>;
}

function ReleaseEditor({ current, done, cancel }: { current?: Release; done: (id: number) => void; cancel?: () => void }) {
  const [title, setTitle] = useState(current?.title ?? "");
  const [edition, setEdition] = useState(current?.edition ?? "");
  const [date, setDate] = useState(current?.release_date ?? "");
  const [label, setLabel] = useState(current?.label ?? "");
  const [catalog, setCatalog] = useState(current?.catalog_number ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submitting = useRef(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (submitting.current || !title.trim()) return;
    submitting.current = true; setBusy(true); setError("");
    try {
      const body = { title, group_id: current?.group_id ?? null, edition: edition || null, release_date: date || null, label: label || null, catalog_number: catalog || null };
      if (current) { await api("/releases/" + current.id, "PUT", body); done(current.id); }
      else { const out = await api<Release>("/releases", "POST", body); done(out.id); }
    } catch (e) { setError(String(e)); } finally { submitting.current = false; setBusy(false); }
  }
  return <form onSubmit={submit} className="space-y-3"><fieldset disabled={busy} className="space-y-3"><Field label="发行版标题"><Input required value={title} onChange={e => setTitle(e.target.value)} /></Field><div className="grid gap-3 sm:grid-cols-2"><Field label="版本说明"><Input value={edition} onChange={e => setEdition(e.target.value)} /></Field><Field label="发行日期（年、月或日精度）"><Input placeholder="2021-03" value={date} onChange={e => setDate(e.target.value)} /></Field><Field label="厂牌"><Input value={label} onChange={e => setLabel(e.target.value)} /></Field><Field label="目录号"><Input value={catalog} onChange={e => setCatalog(e.target.value)} /></Field></div></fieldset><Status error={error} loading={false} /><Button disabled={busy || !title.trim()} type="submit">{busy ? "提交中…" : current ? "保存" : "创建独立发行版"}</Button>{cancel && <Button type="button" variant="outline" disabled={busy} onClick={cancel}>取消编辑</Button>}</form>;
}
function hasFrozen(key: string) {
  try { return reviewStorage.getItem(key) !== null; } catch { return false; }
}
function ReleaseDetail({ id, initialTrackID, bindingCandidate, onChange, openArchive, openRelated }: { id: number; initialTrackID?:number; bindingCandidate?: string; onChange: () => void; openArchive: (id: number, releaseID: number) => void; openRelated:(target:RelatedCollectionTarget)=>void }) {
  const detail = useLoad<Release>("/releases/" + id);
  const summary = useLoad<DetailSummary>("/releases/" + id + "/detail-summary");
  const [lastRelease, setLastRelease] = useState<Release>();
  const [revision, setRevision] = useState(0);
  const [editing, setEditing] = useState(false);
  const [unassociated, setUnassociated] = useState(false);
  const [replacement,setReplacement] = useState(()=>hasReplacementRecovery(id));
  const [sourceFlow,setSourceFlow] = useState<{archiveID?:number;recheck?:Evidence} | null>(()=>(hasDetailLocalRecovery(id)||hasDetailCUERecovery(id))?{}:null);
  const [entry, setEntry] = useState({ name: "", revision: 0 });
  useEffect(() => { if (detail.data?.id === id) setLastRelease(detail.data); }, [detail.data, id]);
  const release = detail.data?.id === id ? detail.data : lastRelease?.id === id ? lastRelease : undefined;
  const reveal = (name: string) => setEntry(v => ({ name, revision: v.revision + 1 }));
  const signal = (name: string) => entry.name === name ? name + ":" + entry.revision : undefined;
  function refresh() { detail.reload(); summary.reload(); setRevision(v => v + 1); onChange(); }
  const targetControl=useTargetControl("r:"+id,revision,refresh);
  function openSources(archiveID?:number) {if(!replacement){setSourceFlow(old=>old??{archiveID});requestAnimationFrame(()=>document.getElementById("release-source-review-"+id)?.scrollIntoView({block:"start"}));}}
  function filterUnassociated() { setUnassociated(true); document.getElementById("release-detail-tracks-"+id)?.scrollIntoView({ block: "start" }); }
  return <div className="space-y-4 min-w-0">
    <Status error={detail.error} loading={!release}/>
    {release && <>
      <ReleaseDetailOverview release={release} revision={revision} summary={summary.data} summaryError={summary.error}
        edit={() => setEditing(true)} cover={() => reveal("cover")} fields={() => reveal("fields")} identity={() => reveal("identity")} external={() => reveal("external")} sources={()=>openSources()} reviewSource={openSources} reviewEvidence={()=>{const section=document.getElementById("release-evidence-"+id);section?.scrollIntoView({block:"start"});section?.focus({preventScroll:true})}} filterUnassociated={filterUnassociated} openArchive={openArchive} openArtist={artistID=>openRelated({kind:"artist",id:artistID})} openGroup={groupID=>openRelated({kind:"group",id:groupID})}
        evidence={pendingCount=><ReleaseEvidenceWorkspace releaseID={id} pendingCount={pendingCount} revision={revision} openArchive={openArchive} onChange={refresh} reviewSource={!replacement&&!sourceFlow?(archiveID,recheck)=>{setSourceFlow({archiveID,recheck});requestAnimationFrame(()=>document.getElementById("release-source-review-"+id)?.scrollIntoView({block:"start"}))}:undefined}/>}
        targetAction={targetControl.action}
        target={<section aria-label="指定发行版收藏意愿" className="rounded-lg border border-border bg-card p-4 space-y-2"><h3 className="font-semibold">专辑与目标</h3>{release.group_id!==null&&<button type="button" className="rd-link text-sm" onClick={()=>openRelated({kind:"group",id:release.group_id!})}>查看专辑所有版本</button>}{targetControl.content}{targetControl.dialog}</section>}
        editor={editing ? <ReleaseDetailEditor key={id} releaseID={id} cancel={()=>setEditing(false)} done={()=>{setEditing(false);refresh();}}/> : undefined}/>
      {!replacement&&<div className="flex flex-wrap gap-2"><Button variant="outline" disabled={!!sourceFlow||hasDetailLocalRecovery(id)||hasDetailCUERecovery(id)} onClick={()=>setReplacement(true)}>替换固定音源</Button></div>}
      {replacement&&<FixedSourceReplacement key={id} release={release} close={()=>setReplacement(false)} changed={refresh}/>}
      {!replacement&&sourceFlow&&<div id={"release-source-review-"+id}><ReleaseDetailOrdinaryFlow release={release} initialArchiveID={sourceFlow.archiveID} recheck={sourceFlow.recheck} close={()=>setSourceFlow(null)} changed={refresh}/></div>}
      <ReleaseDetailTracks releaseID={id} initialTrackID={initialTrackID} summary={summary.data} revision={revision} unassociated={unassociated} setUnassociated={setUnassociated} onChange={refresh}/>
      <Disclosure title="收藏证据与确认历史" initialOpen={hasFrozen("discavium:collection-reference:" + id)} lazy>
        <ReleaseCollectionPanel releaseID={id} revision={revision} onChange={refresh}/>
      </Disclosure>
      <Disclosure title="外部资料与字段来源" reveal={bindingCandidate??signal("external")} focusOnReveal initialOpen={hasFrozen("discavium:musicbrainz-binding:" + id) || hasFrozen("discavium:musicbrainz-track-map:" + id) || hasFrozen("discavium:musicbrainz-fields:" + id) || hasFrozen("discavium:musicbrainz-recording:" + id)} lazy>
        <MusicBrainzImportHistory releaseID={id} onChange={refresh}/>
        <MusicBrainzBindingPanel releaseID={id} candidate={bindingCandidate} onChange={refresh}/>
      </Disclosure>
      <Disclosure title="高级管理与关系修正" reveal={signal("archive")??signal("identity")??signal("cover")??signal("fields")} initialOpen={hasFrozen("discavium:batch-confirm:" + id)} lazy>
        <p className="text-sm text-muted-foreground">仅在需要时修正本版归组、署名、碟轨结构、固定关系及字段历史。跨发行批量操作仍在发行版列表。</p>
        <ReleaseOperations release={release} onChange={refresh} openArchive={openArchive} revealArchive={signal("archive")} revealIdentity={signal("identity")} />
        <Disclosure title="发行版元数据、封面与批量编辑" reveal={signal("cover")??signal("fields")} initialOpen={hasFrozen("discavium:batch-confirm:" + id)} lazy>
          <MetadataPanel kind="release" id={id} releaseID={id} onChange={refresh} onLocalChange={refresh} reveal={signal("fields")}/>
          <CoverPanel kind="release" id={id} releaseID={id} onChange={refresh} reveal={signal("cover")}/>
          <BatchPanel releaseID={id} onChange={refresh}/>
        </Disclosure>
      </Disclosure>
    </>}
  </div>;
}
type ReturnPosition={element:HTMLElement|null;releaseID?:number;key?:string;left:number;top:number};
function capturePosition(releaseID?:number):ReturnPosition {
  const element=document.activeElement instanceof HTMLElement?document.activeElement:null;
  return {element,releaseID,key:element?.dataset.returnKey,left:window.scrollX,top:window.scrollY};
}
function restorePosition(position:ReturnPosition){
  requestAnimationFrame(()=>{
    const candidate=position.element?.isConnected&&position.element.getClientRects().length?position.element:
      position.key?[...document.querySelectorAll<HTMLElement>("[data-return-key]")].find(el=>el.dataset.returnKey===position.key&&el.getClientRects().length>0):
      position.releaseID===undefined?undefined:[...document.querySelectorAll<HTMLElement>('[data-release-open="'+position.releaseID+'"]')].find(el=>el.getClientRects().length>0);
    candidate?.focus({preventScroll:true});
    window.scrollTo({left:position.left,top:position.top,behavior:"instant"});
  });
}
function ReleasesPage({ initialID, initialTrackID, initialFilter, initialGroupID, openArchive, openImport, openResources, externalRevision }: { externalRevision:number; initialGroupID?:number; initialID: number | null; initialTrackID?:number; initialFilter?: PendingReleaseFilter; openArchive: (id: number, releaseID: number) => void; openImport:()=>void; openResources:()=>void }) {
  const [dimension, setDimension] = useState<CollectionDimension>(()=>initialGroupID?"album":initialID !== null || initialFilter || hasFrozen("discavium:musicbrainz-import") || hasFrozen("discavium:release-batch-confirm") ? "release" : "album");
  const [wish,setWish]=useState(false);
  const [wishArtist,setWishArtist]=useState<number>();
  const [wishTarget,setWishTarget]=useState<Target>();
  const [wishRelease,setWishRelease]=useState<number>();
  const wishReturn=useRef<{el:HTMLElement|null;x:number;y:number}|undefined>(undefined);
  const wishDetailReturn=useRef<{el:HTMLElement|null;x:number;y:number}|undefined>(undefined);
  function remember(){return {el:document.activeElement instanceof HTMLElement?document.activeElement:null,x:window.scrollX,y:window.scrollY};}
  function restoreWish(p:{el:HTMLElement|null;x:number;y:number}|undefined){if(p)requestAnimationFrame(()=>{if(p.el?.isConnected&&p.el.getClientRects().length)p.el.focus({preventScroll:true});window.scrollTo(p.x,p.y);});}
  function openWish(artist?:number){wishReturn.current=remember();setWishArtist(artist);setWish(true);window.scrollTo(0,0);}
  function closeWish(){setWish(false);restoreWish(wishReturn.current);}
  function closeWishDetail(){setWishTarget(undefined);setWishRelease(undefined);restoreWish(wishDetailReturn.current);}

  const [returnDimension, setReturnDimension] = useState<CollectionDimension>();
  const [browseDetail,setBrowseDetail]=useState(false);
  const returnPosition=useRef<ReturnPosition|undefined>(undefined);
  // Keep the actual list mounted while displaying its release. Search, filters,
  // selected artist/group, cursor and scroll are not reconstructed from a guessed ID.
  const [selected, setSelected] = useState<number | null>(initialID);
  const [related,setRelated]=useState<{target:RelatedCollectionTarget;origin:number;position:ReturnPosition}>();
  const [relatedShowing,setRelatedShowing]=useState(false);
  const [relatedVisit,setRelatedVisit]=useState<number>();
  const relatedPosition=useRef<ReturnPosition|undefined>(undefined);
  function openRelated(target:RelatedCollectionTarget){
    if(selected===null)return;
    relatedPosition.current=undefined;setRelated({target,origin:selected,position:capturePosition(selected)});setRelatedShowing(true);setRelatedVisit(undefined);window.scrollTo(0,0);
  }
  function closeRelated(){
    const position=related?.position;
    relatedPosition.current=undefined;setRelatedShowing(false);setRelatedVisit(undefined);setRelated(undefined);
    if(position)restorePosition(position);
  }
  const [listRevision, setListRevision] = useState(0);
  const [batchSelection, setBatchSelection] = useState<Release[]>([]);
  const [batchRevision, setBatchRevision] = useState(0);
  const [bindingCandidate, setBindingCandidate] = useState<{ releaseID: number; mbid: string }>();
  const [create, setCreate] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(()=>{if(externalRevision)setRevision(v=>v+1);},[externalRevision]);
  const summary=useLoad<CollectionSummary>("/collections/summary?revision="+revision);
  const empty=summary.data?.registered_releases===0&&!summary.error?<CollectionEmpty summary={summary.data} openImport={openImport} openResources={openResources}/>:undefined;
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState(initialFilter === "conflict" ? "source_conflict=true" : initialFilter === "unassociated_track" ? "unassociated_track=true" : initialFilter ? "holding=" + initialFilter : "");
  const [titleQuery, setTitleQuery] = useState("");
  const [artistQuery, setArtistQuery] = useState("");
  const [identityFilter, setIdentityFilter] = useState(false);
  const [advancedSearch, setAdvancedSearch] = useState(!!initialFilter);
  const [showExternal, setShowExternal] = useState(()=>hasFrozen("discavium:musicbrainz-import"));
  const [artistID, setArtistID] = useState("");
  const [groupID, setGroupID] = useState("");
  const [labelQuery, setLabelQuery] = useState("");
  const [catalogQuery, setCatalogQuery] = useState("");
  const [ungrouped, setUngrouped] = useState(false);
  const [holdingQuery, setHoldingQuery] = useState(initialFilter === "unassociated" || initialFilter === "unknown" ? initialFilter : "");
  const [sourceConflict, setSourceConflict] = useState(initialFilter === "conflict");
  const [unassociatedTrack, setUnassociatedTrack] = useState(initialFilter === "unassociated_track");
  function submitSearch(e: FormEvent) {
    e.preventDefault();
    const values = new URLSearchParams();
    for (const [key, value] of [["q", query.trim()], ["title", titleQuery.trim()], ["artist", artistQuery.trim()], ["label", labelQuery.trim()], ["catalog_number", catalogQuery]]) {
      if (value) values.set(key, value);
    }
    if (artistID) values.set("artist_id", artistID);
    if (groupID) values.set("group_id", groupID);
    if (ungrouped) values.set("ungrouped", "true");
    if (holdingQuery) values.set("holding", holdingQuery);
    if (sourceConflict) values.set("source_conflict", "true");
    if (unassociatedTrack) values.set("unassociated_track", "true");
    setSearch(values.toString());
  }
  function clearSearch() {
    setQuery(""); setTitleQuery(""); setArtistQuery(""); setLabelQuery(""); setCatalogQuery(""); setArtistID(""); setGroupID(""); setUngrouped(false); setHoldingQuery(""); setSourceConflict(false); setUnassociatedTrack(false); setSearch("");
  }
  function updated(id: number) { setBindingCandidate(undefined); setSelected(id); setCreate(false); setRevision(v => v + 1); }
  function backToList() { if(related){closeRelated();return;} const target = returnDimension ?? "release"; const position=returnPosition.current;returnPosition.current=undefined;setSelected(null); setCreate(false); setShowExternal(false); setBindingCandidate(undefined); setReturnDimension(undefined); setDimension(target); if(position)restorePosition(position);else setListRevision(v=>v+1); }
  const reviewingRelease = selected !== null && !create;
  const showList = !reviewingRelease && !create && !showExternal;
  const basicDetail=browseDetail&&(dimension==="artist"||dimension==="album");
  function openFromBrowse(id: number) { returnPosition.current=capturePosition(id);setReturnDimension(dimension);setBindingCandidate(undefined);setSelected(id);setCreate(false);setDimension("release");window.scrollTo(0,0); }
  const wishPanel=wish&&<div className="space-y-4"><div hidden={!!wishTarget}><Wishlist key={wishArtist??0} artistID={wishArtist} revision={revision} back={closeWish} openTarget={t=>{wishDetailReturn.current=remember();setWishTarget(t);if(t.kind==="r")setWishRelease(t.id);window.scrollTo(0,0);}}/></div>{wishTarget&&<>{wishRelease!==undefined&&<Button variant="outline" onClick={closeWishDetail}>返回愿望清单</Button>}{wishTarget.kind==="g"&&wishRelease!==undefined&&<Button variant="outline" onClick={()=>setWishRelease(undefined)}>返回专辑详情</Button>}{wishRelease!==undefined?<ReleaseDetail key={wishRelease} id={wishRelease} onChange={()=>setRevision(v=>v+1)} openArchive={openArchive} openRelated={t=>{setWish(false);setWishTarget(undefined);setWishRelease(undefined);updated(wishRelease);setRelated({target:t,origin:wishRelease,position:capturePosition(wishRelease)});setRelatedShowing(true);setDimension("release");}}/>:<RelatedCollectionView target={{kind:"group",id:wishTarget.id}} revision={revision} back={closeWishDetail} backLabel="返回愿望清单" openArchive={id=>openArchive(id,0)} openRelease={id=>setWishRelease(id)}/>}</>}</div>;
  return <>{wishPanel}<div hidden={wish} className="space-y-4">{!reviewingRelease && !browseDetail && <CollectionHeader result={summary} revision={revision} openImport={openImport} openResources={openResources} openWish={()=>openWish()}/>}<div className={reviewingRelease||basicDetail?"space-y-3 min-w-0":"space-y-3 rounded-[9px] border border-border bg-card p-4 sm:p-5"}><div hidden={reviewingRelease}><div hidden={basicDetail}><CollectionTabs dimension={dimension} change={v => { if (v===dimension) return; setReturnDimension(undefined); setSelected(null); setCreate(false); setShowExternal(false); setBindingCandidate(undefined); setDimension(v); }} /></div><CollectionBrowse openArchive={id=>openArchive(id,0)} initialGroupID={initialGroupID} empty={empty} dimension={dimension} revision={revision} openRelease={openFromBrowse} openWish={openWish} onDetailChange={setBrowseDetail} onChange={() => setRevision(v => v + 1)} /></div><div hidden={dimension !== "release"} role="tabpanel" id="collection-panel-release" aria-labelledby={reviewingRelease?undefined:"collection-tab-release"} aria-label={reviewingRelease?"发行详情":undefined} className="space-y-4">{!showList && !related && <div className="flex flex-wrap items-center gap-2"><Button variant="outline" disabled={hasFrozen("discavium:musicbrainz-import")} onClick={backToList}>{related?"返回发行详情":returnDimension ? "返回收藏浏览" : "返回发行版列表"}</Button></div>}<div hidden={!showList}><Card title="发行版" className="border-0 p-0" headingClassName="sr-only"><form className="my-3 flex flex-wrap items-end gap-2" onSubmit={submitSearch}><Field label="搜索发行版"><Input value={query} onChange={e => setQuery(e.target.value)} placeholder="标题、版本、厂牌、目录号" /></Field><Button type="submit">搜索</Button><Button type="button" variant="outline" onClick={clearSearch}>清除搜索</Button><Button type="button" variant="outline" aria-expanded={advancedSearch} onClick={()=>setAdvancedSearch(v=>!v)}>高级筛选</Button><div hidden={!advancedSearch} className={advancedSearch ? "w-full flex flex-wrap items-end gap-2" : "hidden"}><Field label="标题条件"><Input value={titleQuery} onChange={e => setTitleQuery(e.target.value)} /></Field><Field label="艺术家条件"><Input value={artistQuery} onChange={e => setArtistQuery(e.target.value)} /></Field><Field label="厂牌条件"><Input value={labelQuery} onChange={e => setLabelQuery(e.target.value)} /></Field><Field label="精确目录号"><Input value={catalogQuery} onChange={e => setCatalogQuery(e.target.value)} /></Field><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={ungrouped} onChange={e => { setUngrouped(e.target.checked); if (e.target.checked) setGroupID(""); }} />仅未归组</label><Field label="发行收藏条件"><select value={holdingQuery} onChange={e => setHoldingQuery(e.target.value)}><option value="">不限</option><option value="held">有当前持有档案</option><option value="unassociated">当前无档案归属</option><option value="unknown">含未知持有状态档案</option><option value="former">含曾持有档案</option><option value="lost">含已丢失档案</option></select></Field><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={sourceConflict} onChange={e => setSourceConflict(e.target.checked)}/>含活动音频版本的已知内容冲突</label><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={unassociatedTrack} onChange={e => setUnassociatedTrack(e.target.checked)}/>含无活动音频关联曲目</label><Button type="button" variant="outline" onClick={() => setIdentityFilter(v => !v)}>{identityFilter ? "收起精确身份筛选" : "按艺术家或发行组浏览"}</Button>{identityFilter && <div className="w-full space-y-2 rounded-md border border-border p-3"><p className="text-sm">选择已登记的明确身份。同名艺术家或发行组仍相互独立；可叠加现有收藏条件，未归组与指定发行组互斥。</p><NamedPicker path="/artists" kind="筛选艺术家" label="已选艺术家身份" value={artistID} onChange={setArtistID} disabled={false} clearable /><NamedPicker path="/release-groups" kind="筛选发行组" label="已选发行组身份" value={groupID} onChange={v => { setGroupID(v); if (v) setUngrouped(false); }} disabled={false} clearable /></div>}</div></form><Paged<CollectionRelease> key={search} refreshKey={revision + listRevision} emptyContent={!search?empty:undefined} emptyMessage={search ? "没有符合筛选条件的记录" : "暂无记录"} path={"/releases/query?view=collection"+(search?"&"+search:"")} id={v => v.id} objectRow={v=><ReleaseObjectRow release={v} open={()=>{returnPosition.current=capturePosition(v.id);setBindingCandidate(undefined);setSelected(v.id);setCreate(false);setShowExternal(hasFrozen("discavium:musicbrainz-import"));window.scrollTo(0,0);}} selection={<input type="checkbox" aria-label={"选择批次发行版 #" + v.id} checked={batchSelection.some(r => r.id === v.id)} disabled={batchSelection.length >= 20 && !batchSelection.some(r => r.id === v.id)} onChange={() => setBatchSelection(old => old.some(r => r.id === v.id) ? old.filter(r => r.id !== v.id) : old.length < 20 ? [...old, v] : old)} />}/>} /><ReleaseBatchPanel selected={batchSelection} remove={id => setBatchSelection(old => old.filter(r => r.id !== id))} openRelease={updated} onChange={() => { setRevision(v => v + 1); setBatchRevision(v => v + 1); }} /></Card><Disclosure title="高级资料维护" lazy><p className="text-sm text-muted-foreground">仅在确实需要独立维护登记资料时使用；普通导入和浏览不要求预建身份。</p><IdentityManagement onChange={() => setRevision(v => v + 1)} /><div className="flex flex-wrap gap-2"><Button variant="outline" onClick={() => {setCreate(v=>!v);setShowExternal(false);}}>{create ? "取消新建" : "新建发行版"}</Button><Button variant="outline" onClick={()=>{setSelected(null);setCreate(false);setShowExternal(true);}}>登记外部发行资料</Button></div></Disclosure></div>{create && <Card title="新建独立发行资料"><ReleaseEditor done={updated} /></Card>}{selected !== null && !create && <div hidden={!!related&&(relatedShowing||relatedVisit!==undefined)}><ReleaseDetail key={selected + ":" + batchRevision} id={selected} initialTrackID={selected===initialID?initialTrackID:undefined} bindingCandidate={bindingCandidate?.releaseID === selected ? bindingCandidate.mbid : undefined} onChange={() => setRevision(v => v + 1)} openArchive={openArchive} openRelated={openRelated}/></div>}
    {related&&<div hidden={!relatedShowing}><RelatedCollectionView key={related.target.kind+":"+related.target.id} target={related.target} revision={revision} openArchive={id=>openArchive(id,0)} openWish={openWish} back={closeRelated} openRelease={id=>{if(id===related.origin){closeRelated();return;}relatedPosition.current=capturePosition(id);setRelatedVisit(id);setRelatedShowing(false);window.scrollTo(0,0);}}/></div>}
    {related&&relatedVisit!==undefined&&<div hidden={relatedShowing} className="space-y-3"><Button variant="outline" onClick={()=>{setRelatedShowing(true);if(relatedPosition.current)restorePosition(relatedPosition.current);}}>返回关联发行列表</Button><ReleaseDetail key={relatedVisit} id={relatedVisit} onChange={()=>setRevision(v=>v+1)} openArchive={openArchive} openRelated={target=>{relatedPosition.current=undefined;setRelated({...related,target});setRelatedShowing(true);setRelatedVisit(undefined);window.scrollTo(0,0);}}/></div>}{selected!==null && !create && !related && <Button variant="outline" aria-expanded={showExternal} onClick={()=>setShowExternal(v=>!v)}>查询 MusicBrainz 外部资料</Button>}{(!related&& (showExternal || hasFrozen("discavium:musicbrainz-import"))) && <section aria-label="主动外部资料审核" className="space-y-2"><Button variant="outline" disabled={hasFrozen("discavium:musicbrainz-import")} onClick={()=>setShowExternal(false)}>关闭外部资料审核</Button><MusicBrainzQuery openRelease={updated} selectedReleaseID={!create ? selected : null} selectBinding={mbid => { if (selected !== null && !create) setBindingCandidate({ releaseID: selected, mbid }); }} /></section>}</div></div></div></>;
}
function SettingsPage({ initialStorage = false, returnToImport }: { initialStorage?: boolean; returnToImport?: () => void }) {
  const [category, setCategory] = useState<"diagnostics"|"storage"|"scope">(initialStorage?"storage":"diagnostics");
  return <div className="space-y-4"><header><h2 className="text-xl font-semibold">系统设置</h2><p className="text-sm text-muted-foreground">管理存储目录、收藏范围、运行配置、备份与诊断。</p></header>{returnToImport && <Button variant="outline" onClick={returnToImport}>返回导入音乐</Button>}<div className="flex flex-wrap gap-2" aria-label="系统设置分类"><Button variant={category==="diagnostics"?"default":"outline"} onClick={() => setCategory("diagnostics")}>诊断与备份</Button><Button variant={category==="storage"?"default":"outline"} onClick={() => setCategory("storage")}>存储管理</Button><Button variant={category==="scope"?"default":"outline"} onClick={()=>setCategory("scope")}>收藏范围</Button></div>{category==="storage"?<StoragePage/>:category==="scope"?<CollectionScopeSettings/>:<SystemDiagnostics/>}</div>;
}

const tabs = ["音乐收藏", "导入音乐", "待办事项", "原始资源", "虚拟曲库", "系统设置"] as const;
function App() {
  const [tab, setTab] = useState<typeof tabs[number]>("音乐收藏");
  const [releaseID, setReleaseID] = useState<number | null>(null);
  const [libraryReturn, setLibraryReturn] = useState(false);
  const [libraryVisited, setLibraryVisited] = useState(false);
  const libraryDirty = useRef(false);
  const recordLibraryDirty = useRef((dirty: boolean) => { libraryDirty.current=dirty; }).current;
  const [libraryTrack, setLibraryTrack] = useState<number>();
  const [libraryGroup,setLibraryGroup]=useState<number>();
  const [libraryVisit, setLibraryVisit] = useState(0);
  const [collectionVisit,setCollectionVisit]=useState(0);
  const [pendingOrigin,setPendingOrigin]=useState(false);
  const [pendingVisit,setPendingVisit]=useState(0);
  const [pendingRevision,setPendingRevision]=useState(0);
  const pendingPosition=useRef<ReturnPosition|undefined>(undefined);
  const [archiveOrigin,setArchiveOrigin]=useState(false);
  const archivePosition=useRef<ReturnPosition|undefined>(undefined);
  const [visitArchiveID,setVisitArchiveID]=useState<number|null>(null);
  const [pendingReleaseFilter, setPendingReleaseFilter] = useState<PendingReleaseFilter>();
  const [returnCategory, setReturnCategory] = useState<PendingCategory>();
  const [archiveID, setArchiveID] = useState<number | null>(null);
  const [reviewArchive,setReviewArchive]=useState<number|null>(null);
  const [resourceReturn, setResourceReturn] = useState<number>();
  const [resourceRevision,setResourceRevision]=useState(0);
  const resourcePosition=useRef<ReturnPosition|undefined>(undefined);
  const [pendingArchiveReturn,setPendingArchiveReturn]=useState(false);
  const [taskHistory,setTaskHistory]=useState<ResourceTaskHistory>({unidentified:[0],additional_source:[0]});
  const [storageFromImport, setStorageFromImport] = useState(false);
  const [candidateFocus,setCandidateFocus]=useState<string>();
  function openRelease(id: number) {
    if(tab==="原始资源"&&(resourceReturn===id||resourceReturn===0)){returnAssociatedRelease();return;}
    if(tab==="原始资源"&&resourceReturn===undefined){
      archivePosition.current=capturePosition();setArchiveOrigin(true);
    }else if(tab!=="原始资源"){setArchiveOrigin(false);}
    setPendingArchiveReturn(false);setResourceReturn(undefined);setPendingOrigin(false);setPendingReleaseFilter(undefined);setReleaseID(id);setCollectionVisit(v=>v+1);setTab("音乐收藏");window.scrollTo(0,0);
  }
  function openLibraryIssue(id: number, trackID?: number) {
    setLibraryReturn(true); setLibraryGroup(undefined); setLibraryTrack(trackID); openRelease(id);
  }
  function openLibraryGroup(id:number) {
    setLibraryReturn(true);setLibraryGroup(id);setLibraryTrack(undefined);
    setPendingArchiveReturn(false);setResourceReturn(undefined);setPendingOrigin(false);setArchiveOrigin(false);setPendingReleaseFilter(undefined);setReleaseID(null);setCollectionVisit(v=>v+1);setTab("音乐收藏");window.scrollTo(0,0);
  }
  function openPendingRelease(id: number, filter: PendingReleaseFilter) {
    pendingPosition.current=capturePosition();setPendingOrigin(true);setArchiveOrigin(false);
    setPendingArchiveReturn(false);setResourceReturn(undefined);setPendingReleaseFilter(filter);setReleaseID(id);setCollectionVisit(v=>v+1);setTab("音乐收藏");window.scrollTo(0,0);
  }
  function pendingEvidenceReady(){
    const position=pendingPosition.current;
    if(tab==="待办事项"&&position){pendingPosition.current=undefined;restorePosition(position);}
  }
  function returnOriginArchive(){
    const position=archivePosition.current;archivePosition.current=undefined;
    setArchiveOrigin(false);setResourceReturn(undefined);setTab("原始资源");if(position)restorePosition(position);
  }
  const [ungroupedPreview, setUngroupedPreview] = useState(false);
  const [fileReview, setFileReview] = useState<FileReviewFilter>("");
  const [verificationOpen,setVerificationOpen]=useState(false);
  function openArchive(id: number, review = true) { setPendingArchiveReturn(false);setReviewArchive(review ? id : null);setVerificationOpen(false);setResourceReturn(undefined); setFileReview(""); setUngroupedPreview(false); setArchiveID(id); setTab("原始资源"); }
  function openPendingArchive(id:number,review=true){openArchive(id,review);setPendingArchiveReturn(true);}
  function openAssociatedArchive(id: number, from: number) {
    resourcePosition.current=capturePosition();
    if(archiveOrigin&&from!==0){setVisitArchiveID(id);setTab("原始资源");}else openArchive(id,from===0);
    setResourceReturn(from);window.scrollTo(0,0);
  }
  function returnAssociatedRelease(){const position=resourcePosition.current;resourcePosition.current=undefined;setResourceReturn(undefined);setResourceRevision(v=>v+1);setTab("音乐收藏");if(position)restorePosition(position);}
  function openStorage() { setCandidateFocus(undefined); setUngroupedPreview(false); setStorageFromImport(false); setTab("导入音乐"); }
  function configureStorage() { setStorageFromImport(true); setTab("系统设置"); }
  function openCandidate(rowID?:string){openUngrouped();setCandidateFocus(rowID);}
  function openUngrouped() { setPendingArchiveReturn(false);setCandidateFocus(undefined); setResourceReturn(undefined); setFileReview(""); setUngroupedPreview(true); setArchiveID(null); setTab("导入音乐"); }
  function openVerification(filter: FileReviewFilter = "") { setPendingArchiveReturn(false);setVerificationOpen(true);setResourceReturn(undefined); setFileReview(filter); setUngroupedPreview(false); setArchiveID(null); setTab("原始资源"); }
  function returnToPending() {
    if(pendingOrigin){setPendingOrigin(false);setPendingRevision(v=>v+1);}
    setReturnCategory(tab === "音乐收藏" ? pendingReleaseFilter : ungroupedPreview ? "ungrouped" : undefined);
    setPendingReleaseFilter(undefined); setFileReview(""); setUngroupedPreview(false); setTab("待办事项");
  }
  return <div className="app-shell">
    <header className="app-sidebar">
      <div className="flex items-center gap-2.5"><span aria-hidden="true" className="grid h-[29px] w-[29px] shrink-0 place-items-center rounded-full border-2 border-primary"><span className="h-[9px] w-[9px] rounded-full border border-primary"/></span><h1 className="text-[21px] font-semibold tracking-tight">Discavium</h1></div>
      <nav aria-label="管理入口" className="app-nav">{tabs.map(t => <button key={t} type="button" className="app-nav-item" onClick={() => { if(tab==="虚拟曲库"&&t!=="虚拟曲库"&&libraryDirty.current&&!window.confirm("配置或目标路径尚未应用。离开页面并保留草稿？"))return; if(t==="虚拟曲库")setLibraryVisited(true);setLibraryReturn(false);setPendingOrigin(false);setArchiveOrigin(false);pendingPosition.current=undefined;archivePosition.current=undefined;resourcePosition.current=undefined;setPendingArchiveReturn(false);setCandidateFocus(undefined); setResourceReturn(undefined); setFileReview(""); setUngroupedPreview(false); setStorageFromImport(false); setPendingReleaseFilter(undefined); setReturnCategory(undefined); if(t==="待办事项")setPendingVisit(v=>v+1);if(t==="音乐收藏"){setReleaseID(null);setCollectionVisit(v=>v+1);} if(t==="原始资源"){setReviewArchive(null);setArchiveID(null);setVerificationOpen(false);} setTab(t); }} aria-current={tab === t ? "page" : undefined}>{t}</button>)}</nav>
    </header>
    <main className="app-main">
      <GroupCandidateRecovery done={()=>window.location.reload()}/><EvidenceRecovery done={()=>window.location.reload()}/><ScopeRecovery done={()=>window.location.reload()}/><ManualRecovery done={()=>window.location.reload()}/><ArtistProfileRecovery done={()=>window.location.reload()}/><DirectoryRefreshRecovery done={()=>window.location.reload()}/>
      {tab==="音乐收藏"&&libraryReturn&&<Button variant="outline" className="mb-3" onClick={()=>{setLibraryReturn(false);setLibraryVisit(v=>v+1);setTab("虚拟曲库");}}>返回未输出项</Button>}
      {(libraryVisited||tab==="虚拟曲库"||libraryReturn)&&<div hidden={tab!=="虚拟曲库"}><VirtualMountPage active={tab==="虚拟曲库"} returnRevision={libraryVisit} openRelease={openLibraryIssue} openGroup={openLibraryGroup} onDraftState={recordLibraryDirty}/></div>}
      {((tab === "音乐收藏" && pendingReleaseFilter) || (tab === "导入音乐" && ungroupedPreview) || (tab === "原始资源" && fileReview)) && <div className="mb-3"><Button variant="outline" onClick={returnToPending}>返回待核查业务证据</Button></div>}
      {(tab === "音乐收藏" || resourceReturn !== undefined) && <div hidden={tab!=="音乐收藏"} className="space-y-4"><ReleasesPage externalRevision={resourceRevision} openImport={openStorage} openResources={()=>{setReviewArchive(null);setVerificationOpen(false);setArchiveID(null);setFileReview("");setUngroupedPreview(false);setResourceReturn(undefined);setTab("原始资源");}} key={collectionVisit+":"+(pendingReleaseFilter ?? "all") + ":" + (releaseID ?? "browse")} initialID={releaseID} initialGroupID={libraryReturn?libraryGroup:undefined} initialTrackID={libraryReturn?libraryTrack:undefined} initialFilter={pendingReleaseFilter} openArchive={openAssociatedArchive} /></div>}
      {tab==="音乐收藏"&&archiveOrigin&&<Button className="mb-3" variant="outline" onClick={returnOriginArchive}>返回原始资源</Button>}
      {(tab==="待办事项"||pendingOrigin)&&<div hidden={tab!=="待办事项"}><Overview key={pendingVisit} openCandidate={openCandidate} initialPendingCategory={returnCategory} evidenceRevision={pendingRevision} evidenceReady={pendingEvidenceReady} openPendingRelease={openPendingRelease} openStorage={openStorage} openArchive={openPendingArchive} openRelease={openRelease} openUngrouped={openUngrouped} openVerification={openVerification} taskHistory={taskHistory} onTaskHistory={(kind,v)=>setTaskHistory(old=>({...old,[kind]:v}))}/></div>}
      {tab==="原始资源"&&<>{pendingArchiveReturn&&<Button className="mb-3" variant="outline" onClick={()=>{setPendingArchiveReturn(false);setArchiveID(null);setReviewArchive(null);setTab("待办事项");}}>返回待办事项</Button>}{resourceReturn!==undefined&&<Button className="mb-3" variant="outline" onClick={returnAssociatedRelease}>{resourceReturn===0?"返回专辑详情":"返回所属发行版"}</Button>}</>}
      {(tab==="原始资源"||archiveOrigin)&&<div hidden={tab!=="原始资源"||(archiveOrigin&&resourceReturn!==undefined&&resourceReturn!==0)}><ArchivePage initialReviewArchive={reviewArchive} verificationOpen={verificationOpen} openFileReview={()=>openVerification()} closeFileReview={()=>{setVerificationOpen(false);setFileReview("");}} openRelease={openRelease} selected={archiveID} setSelected={setArchiveID} openImport={openUngrouped} initialReview={fileReview}/></div>}
      {tab==="原始资源"&&archiveOrigin&&resourceReturn!==undefined&&resourceReturn!==0&&<ArchivePage initialReviewArchive={null} verificationOpen={false} openFileReview={()=>{setArchiveOrigin(false);openVerification();}} closeFileReview={()=>{}} openRelease={openRelease} selected={visitArchiveID} setSelected={setVisitArchiveID} openImport={()=>{setArchiveOrigin(false);openUngrouped();}} initialReview=""/>}
      {tab === "待办事项" || tab === "原始资源" || tab === "音乐收藏" ? null
      : tab === "导入音乐" ? <div className="space-y-4">
        {<ImportPage initialFocus={candidateFocus} openStorage={configureStorage} openArchive={openArchive} openRelease={openRelease} openPending={()=>setTab("待办事项")} openCollection={()=>{setReleaseID(null);setTab("音乐收藏");}} />}</div>
      : tab === "虚拟曲库" ? null : <SettingsPage initialStorage={storageFromImport} returnToImport={storageFromImport ? openStorage : undefined} />}
    </main>
  </div>;
}
const root = createRoot(document.getElementById("root")!);
root.render(<p role="status" className="p-6">正在核查当前管理库恢复域…</p>);
void initializeRecoveryScope().then(() => root.render(<App />)).catch(e => {
  root.render(<main className="mx-auto max-w-xl space-y-3 p-6"><h1 className="text-xl font-semibold">无法核查管理库</h1><p role="alert">{String(e)}。为防止跨库误用旧请求，暂不开放管理操作。</p><Button onClick={() => window.location.reload()}>重新连接管理库</Button></main>);
});
