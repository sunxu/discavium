import { GroupCollectionCandidates } from "./group-collection-candidates";
import { useEffect, useId, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { CollectionSummary, CollectionArtist, CollectionArtistSummary, CollectionAlbum, CollectionTrack, CollectionRelease } from "./api";
import { DirectoryRefreshDialog, hasFrozenDirectory } from "./artist-directory-refresh";
import { ArtistProfileEditor } from "./artist-profile";
import { CatalogVersions } from "./catalog-versions";
import { ManualTargetDialog, TargetControl, hasFrozenManual, collectionStates, type Target } from "./collection-wishlist";
import { ScopeChangeDialog, hasFrozenScope } from "./collection-intent-scope";
import { useLoad, Status, Table } from "./common";
import type { TableLayout } from "./common";
import { Button, Input, Card } from "./ui";
import { TrackDetail } from "./release-operations";
import { ReleasePreference } from "./release-preference";
import { AddArtist, ArtistDirectoryWorkspace } from "./artist-management";

export type CollectionDimension = "artist" | "album" | "release" | "track";
const dimensions: { key: CollectionDimension; label: string }[] = [
  { key: "artist", label: "艺术家" }, { key: "album", label: "专辑" },
  { key: "release", label: "发行版" }, { key: "track", label: "曲目" },
];

export type CollectionSummaryState = ReturnType<typeof useLoad<CollectionSummary>>;
export function CollectionHeader({ result, revision, openImport, openResources, openWish }: { result: CollectionSummaryState; revision:number; openImport:()=>void; openResources:()=>void; openWish:()=>void }) {
  const pending=useLoad<{total:number}>("/collection-targets?status=pending&limit=1&revision="+revision);
  const stats = [
    ["已登记艺术家", result.data?.registered_artists], ["专辑（已登记）", result.data?.registered_albums],
    ["已登记发行", result.data?.registered_releases], ["已登记原始资源", result.data?.registered_archives],
  ] as const;
  return <header className="space-y-3">
    <div className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="text-[26px] font-semibold tracking-tight">音乐收藏</h2><p className="mt-1 text-sm text-muted-foreground">浏览已登记的音乐资料及关联原始资源。登记不等同于当前持有或可播放。</p></div><div className="flex flex-wrap gap-2"><Button variant="outline" aria-label="愿望清单" onClick={openWish}>愿望清单 {pending.data?.total??"—"}</Button>{result.data?.registered_releases===0&&result.data.registered_archives>0?<Button onClick={openResources}>继续识别已有资源</Button>:<Button aria-label="开始导入音乐" onClick={openImport}>导入音乐</Button>}</div></div>
    <div aria-label="全库登记统计" className="grid grid-cols-2 gap-3 sm:grid-cols-4">{stats.map(([label, value]) =>
      <div className="min-w-0 rounded-lg border border-border bg-card px-4 py-3.5" key={label}><strong className="block text-[25px] font-semibold tabular-nums">{value ?? "—"}</strong><span className="text-sm">{label}</span></div>)}</div>
    <Status error={result.error} loading={!result.data} />
    {result.error && <Button variant="outline" onClick={result.reload}>重新读取全库统计</Button>}
  </header>;
}

export function CollectionTabs({dimension,change}:{dimension:CollectionDimension;change:(v:CollectionDimension)=>void}) {
  return <div role="tablist" aria-label="收藏浏览维度" className="flex gap-2 overflow-x-auto pb-1">{dimensions.map((v, i) =>
      <Button key={v.key} role="tab" id={"collection-tab-" + v.key} aria-controls={"collection-panel-" + v.key} aria-selected={dimension === v.key} tabIndex={dimension === v.key ? 0 : -1} variant={dimension === v.key ? "default" : "outline"} onClick={() => change(v.key)} onKeyDown={e => {
        const n = e.key === "ArrowRight" ? (i + 1) % dimensions.length : e.key === "ArrowLeft" ? (i + dimensions.length - 1) % dimensions.length : e.key === "Home" ? 0 : e.key === "End" ? dimensions.length - 1 : -1;
        if (n >= 0) { e.preventDefault(); change(dimensions[n].key); document.getElementById("collection-tab-" + dimensions[n].key)?.focus(); }
      }}>{v.label}</Button>)}</div>;
}

export function CollectionEmpty({summary,openImport,openResources}:{summary:CollectionSummary|undefined;openImport:()=>void;openResources:()=>void}) {
  if(!summary||summary.registered_releases>0)return null;
  const hasResources=summary.registered_archives>0;
  return <section aria-label="收藏整理引导" className="flex min-h-[220px] flex-col items-center justify-center gap-3 px-2 py-7 text-center">
    <span aria-hidden="true" className="grid h-[76px] w-[76px] place-items-center rounded-md bg-muted text-primary"><span className="grid h-8 w-8 place-items-center rounded-full border-2 border-current"><span className="h-2 w-2 rounded-full border border-current"/></span></span>
    <h3 className="text-lg font-medium">{hasResources?"已有原始资源，尚未识别发行资料":"开始整理你的音乐收藏"}</h3>
    <p className="text-sm text-muted-foreground">{hasResources?"已登记 "+summary.registered_archives+" 份原始资源，无需重新导入。可直接选择已有资源继续识别。":"从已有音乐目录导入。无需先建立艺术家、发行版或曲目。"}</p>
    <Button aria-label={hasResources?"查看已有原始资源":"选择目录并主动扫描"} onClick={hasResources?openResources:openImport}>{hasResources?"继续识别已有资源":"导入音乐"}</Button>
  </section>;
}

type Cursor = { id: number; kind?: "group" | "release" };
const first: Cursor = { id: 0 };
const pageSize = 50;

function BrowseList<T>({ path, label, headers, cells, cursor, revision, searchable = true, empty, objectRow, objectHeader, layout, compactPagination = false, pageActions }: {
  path: string; label: string; headers?: string[]; cells?: (v: T) => ReactNode[];
  cursor: (v: T) => Cursor; revision: number; searchable?: boolean; empty?:ReactNode; objectRow?:(v:T)=>ReactNode; objectHeader?:ReactNode; layout?:TableLayout; compactPagination?:boolean; pageActions?:(items:readonly T[])=>ReactNode;
}) {
  const [input, setInput] = useState("");
  const [query, setQuery] = useState("");
  const [history, setHistory] = useState<Cursor[]>([first]);
  useEffect(() => { setHistory([first]); }, [path]);
  const after = history[history.length - 1];
  const url = path + (path.includes("?") ? "&" : "?") + "limit=" + pageSize + "&after=" + after.id +
    (after.kind ? "&after_kind=" + after.kind : "") + (searchable && query ? "&q=" + encodeURIComponent(query) : "") + "&revision=" + revision;
  // 既有严格组合查询不接受额外参数；revision 变化由 useLoad.reload 处理。
  const result = useLoad<T[]>(url.replace(/&revision=\d+$/, ""));
  useEffect(() => { if (revision) result.reload(); }, [revision]);
  const showEmptyGuide=!!empty&&!result.error&&result.data?.length===0&&!query&&history.length===1;
  return <div className="space-y-3">
    {searchable && <form className="flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); setQuery(input.trim()); setHistory([first]); }}>
      <label className="min-w-0 flex-1 text-sm"><span className="mb-1 block">{label}</span><Input type="search" value={input} onChange={e => setInput(e.target.value)} /></label>
      <Button type="submit">搜索</Button><Button type="button" variant="outline" onClick={() => { setInput(""); setQuery(""); setHistory([first]); }}>清除搜索</Button>
    </form>}
    {pageActions?.(result.data??[])}
    <Status error={result.error} loading={!result.data} />
    {result.data && (result.data.length ? (objectRow?<><div className="hidden md:block">{objectHeader}</div><ul aria-label="浏览结果" className="divide-y divide-border">{result.data.map(v=>{const k=cursor(v);return <li key={(k.kind??"")+":"+k.id} className="py-3">{objectRow(v)}</li>})}</ul></>:<Table headers={headers??[]} rows={result.data.map(v=>cells?.(v)??[])} layout={layout} />) : showEmptyGuide?empty:
      <p role="status" className="py-6 text-center text-sm text-muted-foreground">{query ? "没有符合搜索条件的记录" : path.includes("holding=") ? "没有符合筛选条件的记录" : history.length > 1 ? "已到最后一页" : "暂无已登记记录"}</p>)}
    {!showEmptyGuide&&<div className="flex flex-wrap items-center gap-2">{(!compactPagination||history.length>1||(result.data?.length??0)>=pageSize)&&<><Button variant="outline" disabled={history.length === 1 || !result.data} onClick={() => setHistory(v => v.slice(0, -1))}>上一页</Button>
      <span className="text-sm text-muted-foreground">第 {history.length} 页</span>
      <Button variant="outline" disabled={!result.data || result.data.length < pageSize} onClick={() => { const list = result.data; if (list?.length) setHistory(v => [...v, cursor(list[list.length - 1])]); }}>下一页</Button></>}
      <Button variant="outline" onClick={result.reload}>刷新</Button></div>}
  </div>;
}

function ArtistSummary({ data }: { data: CollectionArtistSummary }) {
  const stats = [["已声明持有专辑", data.held_albums], ["已登记发行版", data.registered_releases], ["关联原始资源", data.related_archives]] as const;
  return <><p className="text-sm text-muted-foreground">登记 {data.registered_albums} 个专辑 · {data.registered_releases} 个发行版</p>
    <div aria-label="艺术家登记及持有统计" className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      {stats.map(([label,value])=><span key={label}>{label} <strong className="font-medium tabular-nums text-foreground">{value}</strong></span>)}
    </div></>;
}

type AlbumIdentity=Pick<CollectionAlbum,"kind"|"id">;
function RelatedReleases({ path, openRelease, revision, openAlbum }: { path: string; openRelease: (id: number) => void; revision: number; openAlbum?:(album:AlbumIdentity)=>void }) {
  return <BrowseList<CollectionRelease> path={path+"&view=collection"} label="搜索关联发行版" searchable={false} compactPagination revision={revision} cursor={v => ({ id: v.id })} objectRow={v=><><ReleaseObjectRow release={v} open={()=>openRelease(v.id)} identityLabel detailMode albumAction={openAlbum&&<button type="button" className="text-sm text-primary underline underline-offset-2" aria-label={"查看发行版 #"+v.id+" 所属专辑"} onClick={()=>openAlbum(v.group_id!=null?{kind:"group",id:v.group_id}:{kind:"release",id:v.id})}>查看专辑</button>}/></>} />;
}

function CollectionIdentityDetail({identity,dimension,back,backLabel,children}:{identity:string;dimension:string;back:()=>void;backLabel:string;children:ReactNode}) {
  return <section aria-label={identity} className="min-w-0 space-y-5">
    <nav aria-label="收藏详情导航" className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
      <button type="button" className="text-primary underline underline-offset-2" onClick={back}>{backLabel}</button>
      <span className="text-muted-foreground">音乐收藏 / {dimension}</span>
    </nav>
    {children}
    <details className="text-xs text-muted-foreground"><summary className="cursor-pointer">登记身份</summary><p>{identity}</p></details>
  </section>;
}
function RelatedVersionPanel({title,label,holding,change,children}:{title:string;label:string;holding:string;change:(v:string)=>void;children:ReactNode}){
  return <section aria-label={title} className="min-w-0 rounded-lg border border-border bg-card p-4 space-y-2">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h3 className="text-lg font-semibold">{title}</h3>
      <label className="flex flex-wrap items-center gap-2 text-sm"><span>{label}</span><select className="min-h-9 rounded-md border border-border bg-card px-2" value={holding} onChange={e=>change(e.target.value)}><option value="">全部</option><option value="held">已声明持有</option><option value="not_held">尚无当前持有声明</option></select></label>
    </div>
    {children}
  </section>;
}

export type RelatedCollectionTarget={kind:"artist"|"group";id:number};
export function RelatedCollectionView({target,revision,openRelease,openArchive,openWish,back,backLabel="返回发行详情"}:{target:RelatedCollectionTarget;revision:number;openRelease:(id:number,fromAlbum?:boolean)=>void;openArchive?:(id:number)=>void;openWish?:(id:number)=>void;back:()=>void;backLabel?:string}){
  if(target.kind==="group")return <AlbumDetail kind="group" id={target.id} revision={revision} openRelease={openRelease} openArchive={openArchive} back={back} backLabel={backLabel}/>;
  return <ArtistDetail id={target.id} revision={revision} openRelease={openRelease} openArchive={openArchive} openWish={openWish} back={back} backLabel={backLabel} showRelatedReleases/>;
}
function ArtistDetail({id,revision,openRelease,openArchive,back,backLabel="返回艺术家列表",onChange,openWish,initialFilter,showRelatedReleases=false}:{id:number;revision:number;openRelease:(id:number,fromAlbum?:boolean)=>void;openArchive?:(id:number)=>void;back:()=>void;backLabel?:string;onChange?:()=>void;openWish?:(id:number)=>void;initialFilter?:string;showRelatedReleases?:boolean}){
  const identity=useLoad<CollectionArtistSummary>("/collections/artists/"+id+"?revision="+revision);
  const heading=useRef<HTMLHeadingElement>(null),headingID=useId();
  const [holding,setHolding]=useState("");
  const [album,setAlbum]=useState<AlbumIdentity>();
  const albumReturn=useRef<{element:HTMLElement|null;left:number;top:number}|undefined>(undefined);
  function openAlbum(v:AlbumIdentity){albumReturn.current={element:document.activeElement instanceof HTMLElement?document.activeElement:null,left:window.scrollX,top:window.scrollY};setAlbum(v);window.scrollTo(0,0);}
  function closeAlbum(){const position=albumReturn.current;albumReturn.current=undefined;setAlbum(undefined);if(position)requestAnimationFrame(()=>{if(position.element?.isConnected&&position.element.getClientRects().length)position.element.focus({preventScroll:true});window.scrollTo({left:position.left,top:position.top,behavior:"instant"});});}
  return <><div hidden={!!album}><CollectionIdentityDetail identity={"艺术家 #"+id} dimension="艺术家" back={back} backLabel={backLabel}>
    <Status error={identity.error} loading={!identity.data}/>
    {identity.error&&<Button variant="outline" onClick={identity.reload}>重新读取艺术家详情</Button>}
    {identity.data?.id===id&&<>
      <header aria-label="艺术家主体" className="min-w-0 space-y-1">
        <h2 ref={heading} id={"artist-page-title-"+id+"-"+headingID} data-artist-page-title={id} tabIndex={-1} className="text-2xl font-semibold [overflow-wrap:anywhere]">{identity.data.name}</h2>
        <ArtistSummary data={identity.data}/>
      </header>
      <ArtistProfileEditor id={id} revision={revision} onChange={()=>{identity.reload();onChange?.()}}/>
      <ArtistDirectoryWorkspace focusHeading={()=>heading.current?.focus()} id={id} revision={revision} initialFilter={initialFilter} openAlbum={groupId=>openAlbum({kind:"group",id:groupId})} openRelease={openRelease} openWish={openWish} onChange={onChange}/>
      <details open={showRelatedReleases||undefined} className="rounded-lg border border-border bg-card p-3"><summary className="cursor-pointer text-sm font-medium">查看已登记发行关联</summary><RelatedVersionPanel title="专辑与独立发行" label="艺术家收藏筛选" holding={holding} change={setHolding}>
        <RelatedReleases key={id} path={"/releases/query?artist_id="+id+(holding?"&holding="+holding:"")} openRelease={openRelease} openAlbum={openAlbum} revision={revision}/>
      </RelatedVersionPanel></details>
    </>}
  </CollectionIdentityDetail></div>{album&&<AlbumDetail key={album.kind+":"+album.id} kind={album.kind} id={album.id} revision={revision} openRelease={id=>openRelease(id,true)} openArchive={openArchive} back={closeAlbum} backLabel="返回艺术家详情"/>}</>;
}

function AlbumCover({ album, large=false }: { album: CollectionAlbum; large?:boolean }) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [album.cover_image_id]);
  return <div className={(large?"h-24 w-24 sm:h-28 sm:w-28":"h-12 w-12")+" flex shrink-0 items-center justify-center overflow-hidden rounded-md border border-border bg-muted text-center text-xs text-muted-foreground"}>
    {album.cover_image_id && !failed ? <img loading="lazy" className="h-full w-full object-contain" alt={"发行版 #" + album.cover_release_id + " 本地封面"} src={"/api/cover-images/" + album.cover_image_id} onError={() => setFailed(true)} /> : failed ? "读取失败" : "无封面"}
  </div>;
}

function AlbumMusic({album:v}:{album:CollectionAlbum}) {
  const unknownCredits=v.registered_releases-v.credited_releases, unknownYears=v.registered_releases-v.dated_releases;
  const credit=v.credit_variants>1?`${v.credit_variants} 种不同署名（查看各版本）`:v.credit_text||"未知";
  const year=v.first_year?(v.first_year===v.last_year?v.first_year:`${v.first_year}–${v.last_year}（已知版本范围）`):"未知";
  return <p className="text-sm break-words">发行署名：{credit}{unknownCredits>0&&v.credited_releases>0?` · ${unknownCredits} 版署名未知`:""} · 年份：{year}{unknownYears>0&&v.dated_releases>0?` · ${unknownYears} 版日期未知`:""}</p>;
}
// 专辑详情与列表共用真实的类型化投影。读详情时重新取得当前身份、封面及版本事实，
// 不以打开列表时的快照代替当前收藏状态；已归组的独立发行返回未找到。
function AlbumDetail({kind,id,revision,openRelease,openArchive,back,backLabel="返回专辑列表"}:{kind:CollectionAlbum["kind"];id:number;revision:number;openRelease:(id:number)=>void;openArchive?:(id:number)=>void;back:()=>void;backLabel?:string}){
  const result=useLoad<CollectionAlbum>("/collections/albums/"+kind+"/"+id+"?revision="+revision);
  const album=result.data?.kind===kind&&result.data.id===id?result.data:undefined;
  const identity=(kind==="group"?"发行组 #":"独立专辑 #")+id;
  const [holding,setHolding]=useState("");
  const [candidateRevision,setCandidateRevision]=useState(0);
  const [targetChange,setTargetChange]=useState(false);
  const groupTarget=useLoad<Target>("/collection-targets/"+(kind==="group"?"g:":"r:")+id+"?revision="+(revision+candidateRevision));
  const path=(kind==="group"?"/releases/query?group_id="+id:"/releases/query?id="+id+"&ungrouped=true")+(holding?"&holding="+holding:"");
  return <CollectionIdentityDetail identity={identity} dimension="专辑" back={back} backLabel={backLabel}>
    <Status error={result.error} loading={!result.data}/>
    {result.error&&<Button variant="outline" onClick={result.reload}>重新读取专辑详情</Button>}
    {album&&<>
      <header aria-label="专辑主体" className="flex items-start gap-3 sm:gap-4">
        <AlbumCover album={album} large/>
        <div className="min-w-0 flex-1 space-y-1">
          <h2 className="text-2xl font-semibold [overflow-wrap:anywhere]">{album.title}</h2>
          <AlbumMusic album={album}/>
          {kind==="group"&&<>{groupTarget.data?<p className="font-semibold">{collectionStates[groupTarget.data.collection_state]}{groupTarget.data.review_evidence>0?" · 独立待核查 "+groupTarget.data.review_evidence:""}</p>:groupTarget.error?<p className="text-sm">收藏状态暂时不可用</p>:<p className="text-sm">正在读取收藏状态…</p>}</>}
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">登记 {album.registered_releases} 版，已声明持有 {album.held_releases} 版，关联 {album.related_archives} 份独立原始资源</p>
          {album.cover_release_id&&<p className="text-xs text-muted-foreground">代表封面来自发行版 #{album.cover_release_id}，不改变各版本封面。</p>}
        </div>
      </header>
      {kind==="group"&&groupTarget.data&&<div className="flex flex-wrap gap-2"><Button disabled={hasFrozenManual()||hasFrozenScope()} onClick={()=>setTargetChange(true)}>{groupTarget.data.manual?"移除手动来源":"加入愿望"}</Button></div>}
      {kind==="group"&&<TargetControl targetKey={"g:"+id} revision={revision+candidateRevision} hideAction/>}
      <RelatedVersionPanel title="发行版本" label="专辑收藏筛选" holding={holding} change={setHolding}>
        <RelatedReleases path={path} openRelease={openRelease} revision={revision}/>
      </RelatedVersionPanel>
      {kind==="group"&&<><CatalogVersions key={id} groupID={id} revision={revision} openRelease={openRelease}/><GroupCollectionCandidates groupID={id} revision={revision} openArchive={openArchive} onChange={()=>setCandidateRevision(v=>v+1)}/><ReleasePreference key={id} groupID={id}/></>}
      {targetChange&&groupTarget.data&&<ManualTargetDialog change={{keys:[groupTarget.data.key],enable:!groupTarget.data.manual}} cancel={()=>setTargetChange(false)} done={()=>{setTargetChange(false);setCandidateRevision(v=>v+1)}}/>}
    </>}
  </CollectionIdentityDetail>;
}
function releaseCredit(v:CollectionTrack){return v.release_credit_mode==="cleared"?"已清除":v.release_credit_text||"未知";}
function trackCredit(v:CollectionTrack){return v.track_credit_mode==="cleared"?"已清除":v.track_credit_mode==="inherit"?"继承发行署名（"+releaseCredit(v)+"）":v.track_credit_text||"未知";}

export function CollectionBrowse({ dimension, revision, openRelease, openArchive, onChange, empty, onDetailChange, initialGroupID, openWish }: { initialGroupID?:number; openWish?:(id:number)=>void; openArchive?:(id:number)=>void; dimension: CollectionDimension; revision: number; openRelease: (id: number) => void; onChange: () => void; empty?:ReactNode; onDetailChange?:(detail:boolean)=>void }) {
  const [visited, setVisited] = useState<CollectionDimension[]>([]);
  const [addingArtist, setAddingArtist] = useState(false);
  const [artist, setArtist] = useState<CollectionArtist>();
  const [artistSort, setArtistSort] = useState("name");
  const [artistFilter,setArtistFilter]=useState("all"),[artistInitialFilter,setArtistInitialFilter]=useState("all");
  const [selectedArtists,setSelectedArtists]=useState<number[]>([]);
  const [bulkScope,setBulkScope]=useState<number[]>();
  const artistReturn=useRef<{element:HTMLElement|null;left:number;top:number}|undefined>(undefined);
  function openArtist(v:CollectionArtist,filter="all"){
    setArtistInitialFilter(filter);
    artistReturn.current={element:document.activeElement instanceof HTMLElement?document.activeElement:null,left:window.scrollX,top:window.scrollY};
    setArtist(v);window.scrollTo(0,0);
  }
  function closeArtist(){
    const position=artistReturn.current;artistReturn.current=undefined;setArtist(undefined);
    if(position)requestAnimationFrame(()=>{if(position.element?.isConnected&&position.element.getClientRects().length)position.element.focus({preventScroll:true});window.scrollTo({left:position.left,top:position.top,behavior:"instant"});});
  }
  const [bulkRefresh,setBulkRefresh]=useState<number[]>();
  const [album, setAlbum] = useState<Pick<CollectionAlbum,"kind"|"id">|undefined>(()=>initialGroupID?{kind:"group",id:initialGroupID}:undefined);
  const [albumHolding,setAlbumHolding]=useState("");
  const [selectedGroups,setSelectedGroups]=useState<string[]>([]);
  const [manualGroups,setManualGroups]=useState<string[]>();
  const albumReturn=useRef<{element:HTMLElement|null;left:number;top:number}|undefined>(undefined);
  function openAlbum(v:CollectionAlbum){
    albumReturn.current={element:document.activeElement instanceof HTMLElement?document.activeElement:null,left:window.scrollX,top:window.scrollY};
    setAlbum({kind:v.kind,id:v.id});window.scrollTo(0,0);
  }
  function closeAlbum(){
    const position=albumReturn.current;albumReturn.current=undefined;setAlbum(undefined);
    if(position)requestAnimationFrame(()=>{if(position.element?.isConnected&&position.element.getClientRects().length)position.element.focus({preventScroll:true});window.scrollTo({left:position.left,top:position.top,behavior:"instant"});});
  }
  const [track, setTrack] = useState<CollectionTrack>();
  useEffect(() => { setVisited(v => v.includes(dimension) ? v : [...v, dimension]); }, [dimension]);
  useEffect(()=>{onDetailChange?.(dimension==="artist"?!!artist:dimension==="album"?!!album:dimension==="track"?!!track:false);},[dimension,artist,album,track,onDetailChange]);
  const show = (v: CollectionDimension) => dimension === v || visited.includes(v);
  return <>
    {show("artist") && <div hidden={dimension !== "artist"} role="tabpanel" id="collection-panel-artist" aria-labelledby="collection-tab-artist" className="space-y-3">
      <div hidden={!!artist}>
        <Card title="艺术家浏览" className="border-0 p-0" headingClassName="sr-only">
          <div className="flex flex-wrap justify-between items-center gap-3"><h2 className="text-lg font-semibold">艺术家</h2><Button onClick={()=>setAddingArtist(true)}>添加艺术家</Button></div>
          <div className="flex flex-wrap gap-3"><label className="flex items-center gap-2 text-sm"><span>筛选</span><select aria-label="艺术家筛选" value={artistFilter} onChange={e=>setArtistFilter(e.target.value)}><option value="all">全部状态</option><option value="held">已收藏</option><option value="metadata">仅资料</option><option value="goal">已设目标</option><option value="pending">有待收藏</option><option value="not_updated">未更新</option></select></label><label className="flex items-center gap-2 text-sm"><span>排序</span><select aria-label="艺术家排序" value={artistSort} onChange={e => setArtistSort(e.target.value)}><option value="name">名称升序</option><option value="name_desc">名称降序</option><option value="pending">待收藏最多</option><option value="count">登记发行版最多</option></select></label></div>

            <BrowseList<CollectionArtist>
            empty={empty}
            pageActions={items=><div className="flex flex-wrap items-center gap-2 rounded-md bg-muted/70 p-2"><span className="text-sm">已选 {selectedArtists.length} 位艺术家</span><Button variant="outline" disabled={!items.some(v=>!selectedArtists.includes(v.id))} onClick={()=>setSelectedArtists(old=>[...new Set([...old,...items.map(v=>v.id)])])}>选择本页</Button><Button variant="outline" disabled={!selectedArtists.length||hasFrozenDirectory()||hasFrozenScope()||hasFrozenManual()} onClick={()=>setBulkRefresh([...selectedArtists])}>更新选中目录</Button><Button variant="outline" disabled={!selectedArtists.length||hasFrozenScope()} onClick={()=>setBulkScope([...selectedArtists])}>批量更换配置</Button><Button variant="outline" disabled={!selectedArtists.length} onClick={()=>setSelectedArtists([])}>清空选择</Button><span className="text-xs text-muted-foreground">筛选、翻页不改变已选成员</span></div>}
            path={"/collections/artists?view=management&sort=" + artistSort+"&filter="+artistFilter} label="搜索艺术家（名称、别名、地区）" revision={revision} cursor={v => ({ id: v.id })}
            objectHeader={<div className="grid grid-cols-[minmax(0,2fr)_minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)] gap-3 bg-muted px-2 py-2 text-sm font-medium text-muted-foreground"><span>艺术家</span><span>范围内收藏</span><span>待收藏目标</span><span>最近成功更新</span></div>}
            objectRow={v=><div className="grid gap-3 px-2 md:grid-cols-[minmax(0,2fr)_minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)] md:items-center">
              <div className="flex items-center gap-3"><input type="checkbox" aria-label={"选择艺术家 "+v.name+" #"+v.id} checked={selectedArtists.includes(v.id)} onChange={e=>setSelectedArtists(old=>e.target.checked?[...old,v.id]:old.filter(id=>id!==v.id))}/><span aria-hidden="true" className="grid h-12 w-12 shrink-0 place-items-center rounded-md bg-primary/10 text-primary text-lg">{Array.from(v.name)[0] || "♪"}</span>
                <div className="min-w-0 flex-1"><button type="button" className="text-left font-semibold text-primary hover:underline break-words" aria-label={"打开艺术家 #"+v.id} onClick={()=>openArtist(v)}>{v.name}</button>
                  <p className="text-xs text-muted-foreground">{[v.profile_country,v.profile_type,v.profile_disambiguation].filter(Boolean).join(" · ") || "地区与类型未确认"}</p>{[v.source_country,v.source_type,v.source_disambiguation].some(Boolean)&&<p className="text-xs text-muted-foreground break-words">初始来源：{[v.source_country,v.source_type,v.source_disambiguation].filter(Boolean).join(" · ")}</p>}<p className="text-xs text-muted-foreground">{v.profile_name} · 身份 #{v.id}</p>
                </div>
              </div>
              <div className="text-sm space-y-1">{v.denominator==null?<p className="text-muted-foreground">目录未获取 · 分母未知</p>:<><p><button className="text-primary underline" onClick={()=>openArtist(v,"complete")}>完整 {v.counts?.complete??0}</button> / {v.denominator}</p><div className="flex flex-wrap gap-x-3 gap-y-1">{([["partial","部分"],["not_held","未有"],["held_unknown","完整性未知"],["needs_review","待确认"],["unknown_date","日期未知"]] as const).map(([key,label])=><button key={key} className="text-primary underline text-xs" onClick={()=>openArtist(v,key)}>{label} {v.counts?.[key]??0}</button>)}</div><p className="text-xs text-muted-foreground">已知目录 {v.directory_groups} 项</p></>}<button className="text-primary underline" onClick={()=>openArtist(v,"local_held")}>本地已持有 {v.counts?.local_held??0}</button></div>
              <div className="text-sm">{openWish&&<button className="text-primary underline" aria-label={"艺术家 #"+v.id+" 待处理目标"} onClick={()=>openWish(v.id)}>{v.counts?.pending??0} 项待处理</button>}<p className="text-muted-foreground">{v.has_goal?v.dynamic_enabled&&v.directory_groups==null?"已设目标 · 目录未知":"已设目标":"未设目标"}</p></div>
              <div className="text-sm text-muted-foreground">{v.directory_fetched_at?new Date(v.directory_fetched_at).toLocaleString():"未更新"}</div>
            </div>}/>
        </Card>
      </div>
      {bulkRefresh&&<DirectoryRefreshDialog ids={bulkRefresh} cancel={()=>setBulkRefresh(undefined)} done={()=>{setBulkRefresh(undefined);onChange()}} inspect={id=>{setBulkRefresh(undefined);onChange();openArtist({id,name:"",registered_releases:0})}}/>}
      {bulkScope&&<ScopeChangeDialog change={{mode:"switch_profile",artist_ids:bulkScope}} cancel={()=>setBulkScope(undefined)} done={()=>{setBulkScope(undefined);setSelectedArtists([]);onChange();}}/>}
      {addingArtist && <AddArtist cancel={()=>setAddingArtist(false)} done={v=>{setAddingArtist(false);onChange();openArtist({...v,registered_releases:0});}}/>}
      {artist && <ArtistDetail key={artist.id} id={artist.id} revision={revision} openRelease={openRelease} openArchive={openArchive} back={closeArtist} onChange={onChange} openWish={openWish} initialFilter={artistInitialFilter}/>}
    </div>}
    {show("album") && <div hidden={dimension !== "album"} role="tabpanel" id="collection-panel-album" aria-labelledby="collection-tab-album" className="space-y-3">
      <div hidden={!!album}><Card title="专辑浏览" className="border-0 p-0" headingClassName="sr-only"><label className="mb-3 flex items-center gap-2 text-sm"><span>专辑持有筛选</span><select value={albumHolding} onChange={e=>setAlbumHolding(e.target.value)}><option value="">全部</option><option value="held">已声明持有</option><option value="not_held">尚无当前持有声明</option></select></label><BrowseList<CollectionAlbum> pageActions={items=><div className="flex flex-wrap items-center gap-2 rounded-md bg-muted/70 p-2"><span className="text-sm">已选 {selectedGroups.length} 个专辑</span><Button variant="outline" disabled={!items.some(v=>v.kind==="group"&&!selectedGroups.includes("g:"+v.id))} onClick={()=>setSelectedGroups(old=>[...new Set([...old,...items.filter(v=>v.kind==="group").map(v=>"g:"+v.id)])])}>选择本页</Button><Button variant="outline" disabled={!selectedGroups.length||hasFrozenScope()||hasFrozenManual()} onClick={()=>setManualGroups([...selectedGroups])}>批量加入任意完整版本愿望</Button><Button variant="outline" disabled={!selectedGroups.length} onClick={()=>setSelectedGroups([])}>清除选择</Button><span className="text-xs text-muted-foreground">仅选本页发行组；筛选、翻页不改变已选成员</span></div>} empty={albumHolding?undefined:empty} path={"/collections/albums"+(albumHolding?"?holding="+albumHolding:"")} label="搜索专辑" revision={revision} cursor={v => ({ id: v.id, kind: v.kind })} objectRow={v=><div className="flex flex-wrap items-center gap-3">{v.kind==="group"&&<input type="checkbox" aria-label={"选择专辑 "+v.title+" #"+v.id} checked={selectedGroups.includes("g:"+v.id)} onChange={e=>setSelectedGroups(old=>e.target.checked?[...old,"g:"+v.id]:old.filter(k=>k!=="g:"+v.id))}/>}<AlbumCover album={v}/><div className="min-w-0 flex-1"><button type="button" className="text-left font-semibold text-primary hover:underline break-words" aria-label={(v.kind==="group"?"打开发行组 #":"打开独立专辑 #")+v.id} onClick={()=>openAlbum(v)}>{v.title}</button><AlbumMusic album={v}/><p className="text-xs text-muted-foreground">{v.kind==="group"?"发行组 #":"独立发行 #"}{v.id} · <span>登记 {v.registered_releases} 版</span> · <span>关联 {v.related_archives} 份原始资源</span></p><p className="text-xs text-muted-foreground">已声明持有 {v.held_releases} 版</p></div>{v.kind==="group"&&<Button variant="outline" aria-label={"查看发行组各版本 #"+v.id} onClick={()=>openAlbum(v)}>查看各版本</Button>}</div>} /></Card></div>
      {manualGroups&&<ManualTargetDialog change={{keys:manualGroups,enable:true}} cancel={()=>setManualGroups(undefined)} done={()=>{setManualGroups(undefined);setSelectedGroups([]);onChange();}}/>}
      {album && <AlbumDetail key={album.kind+":"+album.id} kind={album.kind} id={album.id} revision={revision} openRelease={openRelease} openArchive={openArchive} back={closeAlbum}/>}
    </div>}
    {show("track") && <div hidden={dimension !== "track"} role="tabpanel" id="collection-panel-track" aria-labelledby="collection-tab-track" className="space-y-3">
      <div hidden={!!track}><Card title="曲目浏览" className="border-0 p-0" headingClassName="sr-only"><BrowseList<CollectionTrack> empty={empty} path="/collections/tracks" label="搜索曲目或发行资料" revision={revision} cursor={v => ({ id: v.id })} headers={["曲目", "曲目署名", "所属发行", "发行署名", "碟位", "轨位", "身份"]} layout={{label:"曲目列表（可横向滚动）",minWidth:960,columns:[22,20,22,20,5,5,6]}} cells={v => [
        <Button variant="outline" className="w-full min-w-0 justify-start whitespace-normal text-left [overflow-wrap:anywhere]" aria-label={"打开曲目 #" + v.id} onClick={() => setTrack(v)}>{v.title ?? "未登记标题"}</Button>, trackCredit(v), <Button variant="outline" className="w-full min-w-0 justify-start whitespace-normal text-left [overflow-wrap:anywhere]" aria-label={"打开曲目所属发行 #" + v.release_id} onClick={() => openRelease(v.release_id)}>{v.release_title}</Button>, releaseCredit(v), v.disc_raw_number ?? v.disc_number ?? "未知", v.raw_number ?? v.number ?? "未知", "#" + v.id]} /></Card></div>
      {track && <><div className="flex flex-wrap gap-2"><Button variant="outline" onClick={() => setTrack(undefined)}>返回曲目列表</Button><Button variant="outline" onClick={() => openRelease(track.release_id)}>打开所属发行版</Button></div><TrackDetail key={track.id} discID={track.disc_id} releaseID={track.release_id} trackID={track.id} done={onChange} /></>}
    </div>}
  </>;
}

export function ReleaseObjectRow({release,open,selection,identityLabel=false,detailMode=false,albumAction}:{release:CollectionRelease;open:()=>void;selection?:ReactNode;identityLabel?:boolean;detailMode?:boolean;albumAction?:ReactNode}) {
  const [failed,setFailed]=useState(false);
  useEffect(()=>setFailed(false),[release.cover_image_id]);
  if(detailMode)return <div className="flex flex-wrap items-center gap-3 sm:flex-nowrap">
    <div className="grid h-[58px] w-[58px] shrink-0 place-items-center overflow-hidden rounded-md border border-border bg-muted text-xs text-muted-foreground">
      {release.cover_image_id&&!failed?<img loading="lazy" className="h-full w-full object-contain" alt={"发行版 #"+release.id+" 本地封面"} src={"/api/cover-images/"+release.cover_image_id} onError={()=>setFailed(true)}/>:failed?"读取失败":"无封面"}
    </div>
    <div className="min-w-[100px] flex-1 space-y-1">
      <p className="font-semibold [overflow-wrap:anywhere]">{release.title}</p>
      <p className="text-sm [overflow-wrap:anywhere]">{release.credit_text||"署名未知"} · {release.release_date??"日期未知"} · {release.catalog_number??"目录号未知"}{release.edition?" · "+release.edition:""}{release.label?" · "+release.label:""}</p>
      <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{release.held_archives>0?"已声明持有 "+release.held_archives+" 份":"尚无当前持有声明"} · 关联 {release.related_archives} 份原始资源 · {release.has_active_audio?"有活动音频关联 · 可用性未复验":"尚无活动音频关联"}</p>
      {albumAction}
      <details className="text-xs text-muted-foreground"><summary>登记身份</summary>发行版 #{release.id}</details>
    </div>
    <Button variant="outline" data-release-open={release.id} aria-label={"打开发行版 #"+release.id} className="shrink-0" onClick={open}>查看发行</Button>
  </div>;
  return <div className="flex flex-wrap items-center gap-3">
    {selection}
    <div className="grid h-12 w-12 shrink-0 place-items-center overflow-hidden rounded-md border border-border bg-muted text-xs text-muted-foreground">
      {release.cover_image_id&&!failed?<img loading="lazy" className="h-full w-full object-contain" alt={"发行版 #"+release.id+" 本地封面"} src={"/api/cover-images/"+release.cover_image_id} onError={()=>setFailed(true)}/>:failed?"读取失败":"无封面"}
    </div>
    <div className="min-w-[120px] flex-1 space-y-1">
      <button type="button" data-release-open={release.id} aria-label={identityLabel?"打开发行版 #"+release.id:undefined} className="min-h-8 text-left font-semibold text-primary hover:underline break-words" onClick={open}>{release.title}</button>
      <p className="text-sm text-muted-foreground break-words">{release.credit_text || "署名未知"} · {release.release_date ?? "日期未知"} · {release.edition ?? "版本未知"}</p>
      <p className="text-xs text-muted-foreground break-words">{[release.label,release.catalog_number,"发行版 #"+release.id].filter(Boolean).join(" · ")}</p>
    </div>
    <div className="min-w-0 text-sm sm:text-right">
      <p>{release.held_archives>0?"已声明持有 "+release.held_archives+" 份":"尚无当前持有声明"}</p>
      <p className="text-muted-foreground">关联 {release.related_archives} 份原始资源</p>
      <p className="text-muted-foreground">{release.has_active_audio?"有活动音频关联":"尚无活动音频关联"}</p>
    </div>
  </div>;
}
