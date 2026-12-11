import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import type { CollectionSummary, CollectionArtist, CollectionArtistSummary, CollectionAlbum, CollectionTrack, CollectionRelease } from "./api";
import { useLoad, Status, Table } from "./common";
import type { TableLayout } from "./common";
import { Button, Input, Card } from "./ui";
import { TrackDetail } from "./release-operations";

export type CollectionDimension = "artist" | "album" | "release" | "track";
const dimensions: { key: CollectionDimension; label: string }[] = [
  { key: "artist", label: "艺术家" }, { key: "album", label: "专辑" },
  { key: "release", label: "发行版" }, { key: "track", label: "曲目" },
];

export type CollectionSummaryState = ReturnType<typeof useLoad<CollectionSummary>>;
export function CollectionHeader({ result, openImport, openResources }: { result: CollectionSummaryState; openImport:()=>void; openResources:()=>void }) {
  const stats = [
    ["已登记艺术家", result.data?.registered_artists], ["专辑（已登记）", result.data?.registered_albums],
    ["已登记发行", result.data?.registered_releases], ["已登记原始资源", result.data?.registered_archives],
  ] as const;
  return <header className="space-y-3">
    <div className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="text-[26px] font-semibold tracking-tight">音乐收藏</h2><p className="mt-1 text-sm text-muted-foreground">浏览已登记的音乐资料及关联原始资源。登记不等同于当前持有或可播放。</p></div>{result.data?.registered_releases===0&&result.data.registered_archives>0?<Button onClick={openResources}>继续识别已有资源</Button>:<Button aria-label="开始导入音乐" onClick={openImport}>导入音乐</Button>}</div>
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

function BrowseList<T>({ path, label, headers, cells, cursor, revision, searchable = true, empty, objectRow, layout }: {
  path: string; label: string; headers?: string[]; cells?: (v: T) => ReactNode[];
  cursor: (v: T) => Cursor; revision: number; searchable?: boolean; empty?:ReactNode; objectRow?:(v:T)=>ReactNode; layout?:TableLayout;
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
    <Status error={result.error} loading={!result.data} />
    {result.data && (result.data.length ? (objectRow?<ul aria-label="浏览结果" className="divide-y divide-border">{result.data.map(v=>{const k=cursor(v);return <li key={(k.kind??"")+":"+k.id} className="py-3">{objectRow(v)}</li>})}</ul>:<Table headers={headers??[]} rows={result.data.map(v=>cells?.(v)??[])} layout={layout} />) : showEmptyGuide?empty:
      <p role="status" className="py-6 text-center text-sm text-muted-foreground">{query ? "没有符合搜索条件的记录" : path.includes("holding=") ? "没有符合筛选条件的记录" : history.length > 1 ? "已到最后一页" : "暂无已登记记录"}</p>)}
    {!showEmptyGuide&&<div className="flex flex-wrap items-center gap-2"><Button variant="outline" disabled={history.length === 1 || !result.data} onClick={() => setHistory(v => v.slice(0, -1))}>上一页</Button>
      <span className="text-sm text-muted-foreground">第 {history.length} 页</span>
      <Button variant="outline" disabled={!result.data || result.data.length < pageSize} onClick={() => { const list = result.data; if (list?.length) setHistory(v => [...v, cursor(list[list.length - 1])]); }}>下一页</Button>
      <Button variant="outline" onClick={result.reload}>刷新</Button></div>}
  </div>;
}

function ArtistSummary({ id, revision }: { id: number; revision: number }) {
  const result = useLoad<CollectionArtistSummary>("/collections/artists/" + id + "?revision=" + revision);
  const stats = [["已声明持有专辑", result.data?.held_albums], ["已登记发行版", result.data?.registered_releases], ["关联原始资源", result.data?.related_archives]] as const;
  return <><Status error={result.error} loading={!result.data} /><div className="my-3 grid grid-cols-2 gap-2 sm:grid-cols-3" aria-label="艺术家登记及持有统计">
    {stats.map(([label, value]) => <div className="rounded-md border border-border p-3" key={label}><strong className="block text-lg">{value ?? "—"}</strong><span className="text-sm">{label}</span></div>)}</div></>;
}

function RelatedReleases({ path, openRelease, revision }: { path: string; openRelease: (id: number) => void; revision: number }) {
  return <BrowseList<CollectionRelease> path={path+"&view=collection"} label="搜索关联发行版" searchable={false} revision={revision} cursor={v => ({ id: v.id })} objectRow={v=><ReleaseObjectRow release={v} open={()=>openRelease(v.id)} identityLabel/>} />;
}

export type RelatedCollectionTarget={kind:"artist"|"group";id:number};
export function RelatedCollectionView({target,revision,openRelease,back}:{target:RelatedCollectionTarget;revision:number;openRelease:(id:number)=>void;back:()=>void}){
  const identity=useLoad<{id:number;name?:string;title?:string}>((target.kind==="artist"?"/artists/":"/release-groups/")+target.id);
  const [holding,setHolding]=useState("");
  const title=(target.kind==="artist"?"艺术家 #":"发行组 #")+target.id;
  return <Card title={title}>
    <Button variant="outline" onClick={back}>返回发行详情</Button>
    <Status error={identity.error} loading={!identity.data}/>
    {identity.data?.id===target.id&&<>
      <h3 className="my-3 text-lg font-semibold break-words">{identity.data.name??identity.data.title}</h3>
      {target.kind==="artist"?<>
        <p className="text-sm text-muted-foreground">按明确艺术家身份浏览，不合并同名艺术家。</p>
        <ArtistSummary id={target.id} revision={revision}/>
        <label className="my-3 flex items-center gap-2 text-sm"><span>艺术家收藏筛选</span><select value={holding} onChange={e=>setHolding(e.target.value)}><option value="">全部</option><option value="held">已声明持有</option><option value="not_held">尚无当前持有声明</option></select></label>
      </>:<p className="text-sm text-muted-foreground">同一明确发行组的不同版本独立管理。</p>}
      <RelatedReleases key={target.kind+":"+target.id} path={"/releases/query?"+(target.kind==="artist"?"artist_id=":"group_id=")+target.id+(holding&&target.kind==="artist"?"&holding="+holding:"")} openRelease={openRelease} revision={revision}/>
    </>}
  </Card>;
}

function AlbumCover({ album }: { album: CollectionAlbum }) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [album.cover_image_id]);
  return <div className="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-md border border-border bg-muted text-center text-xs text-muted-foreground">
    {album.cover_image_id && !failed ? <img loading="lazy" className="h-full w-full object-contain" alt={"发行版 #" + album.cover_release_id + " 本地封面"} src={"/api/cover-images/" + album.cover_image_id} onError={() => setFailed(true)} /> : failed ? "读取失败" : "无封面"}
  </div>;
}

function AlbumMusic({album:v}:{album:CollectionAlbum}) {
  const unknownCredits=v.registered_releases-v.credited_releases, unknownYears=v.registered_releases-v.dated_releases;
  const credit=v.credit_variants>1?`${v.credit_variants} 种不同署名（查看各版本）`:v.credit_text||"未知";
  const year=v.first_year?(v.first_year===v.last_year?v.first_year:`${v.first_year}–${v.last_year}（已知版本范围）`):"未知";
  return <p className="text-sm break-words">发行署名：{credit}{unknownCredits>0&&v.credited_releases>0?` · ${unknownCredits} 版署名未知`:""} · 年份：{year}{unknownYears>0&&v.dated_releases>0?` · ${unknownYears} 版日期未知`:""}</p>;
}
function releaseCredit(v:CollectionTrack){return v.release_credit_mode==="cleared"?"已清除":v.release_credit_text||"未知";}
function trackCredit(v:CollectionTrack){return v.track_credit_mode==="cleared"?"已清除":v.track_credit_mode==="inherit"?"继承发行署名（"+releaseCredit(v)+"）":v.track_credit_text||"未知";}

export function CollectionBrowse({ dimension, revision, openRelease, onChange, empty }: { dimension: CollectionDimension; revision: number; openRelease: (id: number) => void; onChange: () => void; empty?:ReactNode }) {
  const [visited, setVisited] = useState<CollectionDimension[]>([]);
  const [artist, setArtist] = useState<CollectionArtist>();
  const [artistSort, setArtistSort] = useState("name");
  const [artistHolding, setArtistHolding] = useState("");
  const [album, setAlbum] = useState<CollectionAlbum>();
  const [track, setTrack] = useState<CollectionTrack>();
  useEffect(() => { setVisited(v => v.includes(dimension) ? v : [...v, dimension]); }, [dimension]);
  const show = (v: CollectionDimension) => dimension === v || visited.includes(v);
  return <>
    {show("artist") && <div hidden={dimension !== "artist"} role="tabpanel" id="collection-panel-artist" aria-labelledby="collection-tab-artist" className="space-y-3">
      <div hidden={!!artist}><Card title="艺术家浏览" className="border-0 p-0" headingClassName="sr-only"><label className="mb-3 flex items-center gap-2 text-sm"><span>艺术家排序</span><select value={artistSort} onChange={e => setArtistSort(e.target.value)}><option value="name">按名称</option><option value="count">按发行版数量</option></select></label><BrowseList<CollectionArtist> empty={empty} path={"/collections/artists?sort=" + artistSort} label="搜索艺术家" revision={revision} cursor={v => ({ id: v.id })} objectRow={v=><div className="flex items-center gap-3"><span aria-hidden="true" className="grid h-12 w-12 shrink-0 place-items-center rounded-md border border-border bg-muted text-muted-foreground">♪</span><div className="min-w-0 flex-1"><button type="button" className="text-left font-semibold text-primary hover:underline break-words" aria-label={"打开艺术家 #"+v.id} onClick={()=>{setArtistHolding("");setArtist(v);}}>{v.name}</button><p className="text-xs text-muted-foreground">登记 {v.registered_releases} 个发行版 · 艺术家 #{v.id}</p></div></div>} /></Card></div>
      {artist && <Card title={"艺术家 #" + artist.id}><Button variant="outline" onClick={() => setArtist(undefined)}>返回艺术家列表</Button><h3 className="my-3 text-lg font-semibold break-words">{artist.name}</h3><p className="text-sm text-muted-foreground">明确发行署名关联，按登记身份浏览；不按同名合并。</p><ArtistSummary id={artist.id} revision={revision} /><label className="my-3 flex items-center gap-2 text-sm"><span>艺术家收藏筛选</span><select value={artistHolding} onChange={e => setArtistHolding(e.target.value)}><option value="">全部</option><option value="held">已声明持有</option><option value="not_held">尚无当前持有声明</option></select></label><RelatedReleases key={artist.id} path={"/releases/query?artist_id=" + artist.id + (artistHolding ? "&holding=" + artistHolding : "")} openRelease={openRelease} revision={revision} /></Card>}
    </div>}
    {show("album") && <div hidden={dimension !== "album"} role="tabpanel" id="collection-panel-album" aria-labelledby="collection-tab-album" className="space-y-3">
      <div hidden={!!album}><Card title="专辑浏览" className="border-0 p-0" headingClassName="sr-only"><BrowseList<CollectionAlbum> empty={empty} path="/collections/albums" label="搜索专辑" revision={revision} cursor={v => ({ id: v.id, kind: v.kind })} objectRow={v=><div className="flex flex-wrap items-center gap-3"><AlbumCover album={v}/><div className="min-w-0 flex-1"><button type="button" className="text-left font-semibold text-primary hover:underline break-words" aria-label={(v.kind==="group"?"打开发行组 #":"打开独立发行 #")+v.id} onClick={()=>v.kind==="group"?setAlbum(v):openRelease(v.id)}>{v.title}</button><AlbumMusic album={v}/><p className="text-xs text-muted-foreground">{v.kind==="group"?"发行组 #":"独立发行 #"}{v.id} · <span>登记 {v.registered_releases} 版</span> · <span>关联 {v.related_archives} 份原始资源</span></p><p className="text-xs text-muted-foreground">已声明持有 {v.held_releases} 版</p></div>{v.kind==="group"&&<Button variant="outline" aria-label={"查看发行组各版本 #"+v.id} onClick={()=>setAlbum(v)}>查看各版本</Button>}</div>} /></Card></div>
      {album && <Card title={"发行组 #" + album.id}><Button variant="outline" onClick={() => setAlbum(undefined)}>返回专辑列表</Button><div className="my-3 flex items-center gap-3"><AlbumCover album={album} /><div className="min-w-0"><h3 className="text-lg font-semibold break-words">{album.title}</h3><AlbumMusic album={album}/>{album.cover_release_id && <p className="text-xs text-muted-foreground">代表封面来自发行版 #{album.cover_release_id}，不改变各版本封面。</p>}</div></div><p className="text-sm text-muted-foreground">同一明确发行组的不同发行版本独立管理。列表读取时：登记 {album.registered_releases} 版，已声明持有 {album.held_releases} 版，关联 {album.related_archives} 份独立原始资源。</p><RelatedReleases key={album.id} path={"/releases/query?group_id=" + album.id} openRelease={openRelease} revision={revision} /></Card>}
    </div>}
    {show("track") && <div hidden={dimension !== "track"} role="tabpanel" id="collection-panel-track" aria-labelledby="collection-tab-track" className="space-y-3">
      <div hidden={!!track}><Card title="曲目浏览" className="border-0 p-0" headingClassName="sr-only"><BrowseList<CollectionTrack> empty={empty} path="/collections/tracks" label="搜索曲目或发行资料" revision={revision} cursor={v => ({ id: v.id })} headers={["曲目", "曲目署名", "所属发行", "发行署名", "碟位", "轨位", "身份"]} layout={{label:"曲目列表（可横向滚动）",minWidth:960,columns:[22,20,22,20,5,5,6]}} cells={v => [
        <Button variant="outline" className="w-full min-w-0 justify-start whitespace-normal text-left [overflow-wrap:anywhere]" aria-label={"打开曲目 #" + v.id} onClick={() => setTrack(v)}>{v.title ?? "未登记标题"}</Button>, trackCredit(v), <Button variant="outline" className="w-full min-w-0 justify-start whitespace-normal text-left [overflow-wrap:anywhere]" aria-label={"打开曲目所属发行 #" + v.release_id} onClick={() => openRelease(v.release_id)}>{v.release_title}</Button>, releaseCredit(v), v.disc_raw_number ?? v.disc_number ?? "未知", v.raw_number ?? v.number ?? "未知", "#" + v.id]} /></Card></div>
      {track && <><div className="flex flex-wrap gap-2"><Button variant="outline" onClick={() => setTrack(undefined)}>返回曲目列表</Button><Button variant="outline" onClick={() => openRelease(track.release_id)}>打开所属发行版</Button></div><TrackDetail key={track.id} discID={track.disc_id} releaseID={track.release_id} trackID={track.id} done={onChange} /></>}
    </div>}
  </>;
}

export function ReleaseObjectRow({release,open,selection,identityLabel=false}:{release:CollectionRelease;open:()=>void;selection?:ReactNode;identityLabel?:boolean}) {
  const [failed,setFailed]=useState(false);
  useEffect(()=>setFailed(false),[release.cover_image_id]);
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
