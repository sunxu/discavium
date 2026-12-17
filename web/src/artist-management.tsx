import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Status, useLoad } from "./common";
import { Button, Input } from "./ui";
import { DirectoryAttemptStatus } from "./artist-directory-attempt";
import { DirectoryRefreshDialog, hasFrozenDirectory } from "./artist-directory-refresh";
import { collectionStates, ManualTargetDialog, hasFrozenManual, type ManualChange } from "./collection-wishlist";
import { ScopeChangeDialog, hasFrozenScope, scopeTypeNames, type ScopeChange } from "./collection-intent-scope";

export type ArtistManagement = { id: number; name: string; profile_id: number; profile_name: string; dynamic_enabled: boolean; paused:boolean; profile_types:string[]; directory_state: "unknown" | "known"; musicbrainz_id?: string };
type ProfileList = { default_profile_id: number; profiles: { id: number; name: string; types: string[] }[] };
type SourceArtist = { id: string; name: string; "sort-name": string; disambiguation: string; country: string; type: string; "life-span"?: { begin?: string; end?: string; ended?: boolean }; aliases?: { name: string; locale?: string }[] };
type SearchPage = { value: { artists: SourceArtist[]; count: number; offset: number }; fetched_at: string; cached: boolean };
type Preview = { source: SourceArtist; fetched_at: string; evidence_key: string; existing_artist_id?: number; bind_artist_id?:number };
type Step = "search" | "local" | "external";

function sourceError(err: unknown) { return err instanceof Error ? err.message : "MusicBrainz 请求失败"; }

function ArtistSourceIdentity({ artist }: { artist: SourceArtist }) {
  const lifespan = artist["life-span"];
  return <div className="min-w-0 space-y-1">
    <p className="font-medium [overflow-wrap:anywhere]">{artist.name}</p>
    <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{[artist.disambiguation, artist.country, artist.type, lifespan?.begin && (lifespan.begin + " — " + (lifespan.end || (lifespan.ended ? "未知" : "")))].filter(Boolean).join(" · ") || "暂无消歧资料"}</p>
    {!!artist.aliases?.length && <p className="text-sm [overflow-wrap:anywhere]">别名：{artist.aliases.map(a => a.name).join("、")}</p>}
    {artist["sort-name"] && artist["sort-name"] !== artist.name && <p className="text-sm">排序名：{artist["sort-name"]}</p>}
    <p className="text-xs text-muted-foreground break-all">MusicBrainz · {artist.id}</p>
  </div>;
}

// 搜索与明确采用分离。用户可主动选择本地身份或可信外部候选。
export function AddArtist({ cancel, done, bindTarget }: { cancel: () => void; done: (artist: Pick<ArtistManagement, "id" | "name">) => void; bindTarget?:Pick<ArtistManagement,"id"|"name"> }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const request = useRef<AbortController | undefined>(undefined);
  const [name, setName] = useState(bindTarget?.name??"");
  const [step, setStep] = useState<Step>("search");
  const [page, setPage] = useState<SearchPage>();
  const [queried, setQueried] = useState("");
  const [preview, setPreview] = useState<Preview>();
  const [selected, setSelected] = useState<number>();
  const [dynamic, setDynamic] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const profiles = useLoad<ProfileList>("/collection-scope/profiles");
  const profileID = selected ?? profiles.data?.default_profile_id;
  useEffect(() => {
    const el = dialog.current;
    if (!el) return;
    const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    el.showModal();
    return () => {
      request.current?.abort();
      if (el.open) el.close();
      requestAnimationFrame(() => { if (trigger?.isConnected && trigger.getClientRects().length) trigger.focus({ preventScroll: true }); });
    };
  }, []);
  useEffect(() => { if (step !== "search") heading.current?.focus(); }, [step]);
  function cancelRequest() {
    const current = request.current;
    request.current = undefined;
    current?.abort();
    setLoading(false);
  }
  function beginRequest() {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    setError("");
    return controller;
  }
  function finishRequest(controller: AbortController) {
    if (request.current === controller) {
      request.current = undefined;
      setLoading(false);
    }
  }
  async function search(offset = 0) {
    const term = name.trim();
    if (!term || busy) return;
    const controller = beginRequest();
    setPage(undefined);
    setQueried(term);
    try {
      const result = await api<SearchPage>("/musicbrainz/artist-search", "POST", { name: term, offset }, controller.signal);
      if (request.current === controller) setPage(result);
    } catch (err) { if (request.current === controller) setError(sourceError(err)); }
    finally { finishRequest(controller); }
  }
  async function choose(artist: SourceArtist) {
    const controller = beginRequest();
    try {
      const result = await api<Preview>("/musicbrainz/artist-preview", "POST", { id: artist.id, ...(bindTarget?{bind_artist_id:bindTarget.id}:{}) }, controller.signal);
      if(bindTarget&&result.bind_artist_id!==bindTarget.id)throw Error("身份核查预览与所选本地身份不一致");
      if (request.current === controller) { setPreview(result); setStep("external"); setSelected(undefined); setDynamic(false); }
    } catch (err) { if (request.current === controller) setError(sourceError(err)); }
    finally { finishRequest(controller); }
  }
  function local() {
    cancelRequest(); setError(""); setSelected(undefined); setStep("local");
  }
  function back() { setStep("search"); setSelected(undefined); setError(""); setPreview(undefined); }
  async function create() {
    if (busy || (!bindTarget&&(!profileID || !profiles.data?.profiles.some(p => p.id === profileID)))) return;
    if(bindTarget&&(step!=="external"||!preview||preview.existing_artist_id&&preview.existing_artist_id!==bindTarget.id))return;
    if (step === "local" && !name.trim()) return;
    if (step === "external" && !preview) return;
    setBusy(true); setError("");
    try {
      if (step === "local") {
        done(await api<ArtistManagement>("/artist-management/local", "POST", { name: name.trim(), profile_id: profileID }));
      } else if (preview) {
        const result = await api<{ artist: ArtistManagement; existing: boolean }>("/musicbrainz/artist-confirm", "POST", { mbid: preview.source.id, evidence_key: preview.evidence_key, profile_id: bindTarget?0:profileID, dynamic_enabled: bindTarget?false:dynamic, ...(bindTarget?{bind_artist_id:bindTarget.id}:{}) });
        if(bindTarget&&result.artist.id!==bindTarget.id)throw Error("绑定回执与固定本地身份不一致");
        done(result.artist);
      }
    } catch (err) { setError(sourceError(err)); }
    finally { setBusy(false); }
  }
  const existing = preview?.existing_artist_id;
  const headingText = bindTarget?(step==="search"?"核查 MusicBrainz 身份":"确认绑定外部身份"):step === "local" ? "确认创建本地身份" : step === "external" ? "确认艺术家身份" : "添加艺术家";
  return <dialog ref={dialog} aria-labelledby="artist-add-heading" className="rd-edit-dialog" onCancel={e => { e.preventDefault(); if (!busy) cancel(); }}>
    <form className="space-y-4" onSubmit={e => { e.preventDefault(); if (step === "search") void search(); else if (existing&&!bindTarget) done({ id: existing, name: preview!.source.name }); else void create(); }}>
      <h2 ref={heading} tabIndex={-1} id="artist-add-heading" className="text-xl font-semibold">{headingText}</h2>
      {step === "search" ? <>
        <label className="block space-y-1 text-sm"><span>艺术家名称</span><Input autoFocus value={name} maxLength={256} placeholder="输入艺术家名称" onChange={e => { cancelRequest(); setName(e.target.value); setPage(undefined); setError(""); }} /></label>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={!name.trim() || loading}>搜索 MusicBrainz</Button>
          {!bindTarget&&<Button type="button" variant="outline" disabled={!name.trim()} onClick={local}>仅创建本地身份</Button>}
          {loading && <Button type="button" variant="outline" onClick={cancelRequest}>取消查询</Button>}
        </div>
        <Status error={error} loading={loading}/>
        {page && queried === name.trim() && <>
          {page.value.artists.length === 0 && <p role="status" className="text-sm text-muted-foreground">MusicBrainz 未返回匹配艺术家。{bindTarget?"可以修改名称后重新搜索。":"可以修改名称或创建本地身份。"}</p>}
          {page.value.artists.map(a => <div key={a.id} className="flex flex-wrap justify-between items-center gap-2 border-b border-border pb-3"><ArtistSourceIdentity artist={a}/><Button type="button" variant="outline" disabled={loading} onClick={() => void choose(a)}>选择此身份</Button></div>)}
          {(page.value.offset > 0 || page.value.offset + page.value.artists.length < page.value.count) && <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" disabled={loading || page.value.offset === 0} onClick={() => void search(Math.max(0, page.value.offset - 20))}>上一页</Button>
            <span className="text-sm">匹配 {page.value.count} 项</span>
            <Button type="button" variant="outline" disabled={loading || page.value.offset + 20 > 1000 || page.value.offset + page.value.artists.length >= page.value.count || !page.value.artists.length} onClick={() => void search(page.value.offset + 20)}>下一页</Button>
          </div>}
        </>}
      </> : <>
        {step === "local" ? <p className="text-sm">创建「{name.trim()}」独立本地身份。名称相同不会自动关联。</p> : preview && <ArtistSourceIdentity artist={preview.source} />}
        {bindTarget?<><p className="text-sm">绑定到「{bindTarget.name}」 · 内部身份 #{bindTarget.id}；只核查身份，不改写本地名称、资料、收藏范围、收藏意愿或持有事实。</p>{existing&&existing!==bindTarget.id&&<p role="alert" className="text-destructive text-sm">该 MusicBrainz 身份已绑定其他内部艺术家 #{existing}，不能合并或覆盖。</p>}</>:existing ? <p className="text-sm">该 MusicBrainz 身份已对应现有艺术家。打开现有对象，不覆盖资料、收藏范围或收藏意愿。</p> : <>
          <Status error={profiles.error} loading={!profiles.data && !profiles.error} />
          {profiles.error && <Button variant="outline" type="button" onClick={profiles.reload}>重新读取收藏范围配置</Button>}
          {profiles.data && <label className="block space-y-1 text-sm"><span>收藏范围配置</span><select className="w-full" value={profileID} disabled={busy} onChange={e => setSelected(Number(e.target.value))}>{profiles.data.profiles.map(p => <option key={p.id} value={p.id}>{p.name}{p.id === profiles.data?.default_profile_id ? "（默认）" : ""}</option>)}</select></label>}
          {step === "local" ? <p className="text-sm text-muted-foreground">仅创建本地身份，不自动开启动态收藏目标。</p> : <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={dynamic} disabled={busy} onChange={e => setDynamic(e.target.checked)}/>启用艺术家动态收藏目标</label>}
        </>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </>}
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="outline" type="button" disabled={busy} onClick={cancel}>取消</Button>
        {step !== "search" && <>
          <Button variant="outline" type="button" disabled={busy} onClick={back}>返回</Button>
          <Button type="submit" disabled={busy || (bindTarget?!!existing&&existing!==bindTarget.id:!existing && !profileID)}>{busy ? "确认中…" : bindTarget?"确认绑定此身份":existing ? "打开现有艺术家" : step === "local" ? "创建本地身份" : "添加艺术家"}</Button>
        </>}
      </div>
    </form>
  </dialog>;
}

type DirectoryEntry = { group_id: number; title: string; source: { id: string; title: string; "first-release-date"?: string; "primary-type"?: string; "secondary-types"?: string[] }; suspected_missing: boolean; official_evidence_at?:string; scope_type:string; excluded:boolean };
type DirectoryPage = { state: "unknown" | "known"; fetched_at?: string; known_groups: number; items: DirectoryEntry[]; has_more: boolean };
const directoryPagesize = 50;

type WorkItem={key:string;kind:"g"|"r";id:number;title:string;date:string;date_state:string;scope_type:string;scope_state:string;state:string;review_evidence:number;local_held:boolean;catalog:boolean;suspected_missing:boolean;excepted:boolean;dynamic:boolean;official_at?:string;registered_versions:number;held_versions:number;artists:string[];source_locations:number;last_scan_unavailable:number;last_scan_observed:number;target_manual:boolean;target_status?:string};
type WorkPage={known:boolean;denominator:number|null;counts:Record<string,number>;items:WorkItem[];total:number};
const directoryTargetLabels:Record<string,string>={wanted:"待收藏",review:"待核查",waiting:"等待发行",achieved:"已达成",cancelled:"无当前目标"};
const workLabels:Record<string,string>={complete:"范围内已完整",partial:"部分收藏",held_unknown:"已收藏 · 完整性未知",needs_review:"待确认",not_held:"未收藏",unknown_date:"日期未知（分母外）",local_held:"本地已持有",future:"未来发行",outside:"范围外或范围待核查",all:"全部状态"};
export function ArtistDirectoryWorkspace({ id, revision, openAlbum, openRelease, openWish, onChange,initialFilter }: { id: number; revision: number; openAlbum: (id: number) => void; openRelease:(id:number)=>void; openWish?:(id:number)=>void; onChange?: () => void;initialFilter?:string }) {
  const [refresh, setRefresh] = useState(0);
  const [history, setHistory] = useState([0]);
  const [workFilter,setWorkFilter]=useState(initialFilter??"all"),[workOffset,setWorkOffset]=useState(0),[workInput,setWorkInput]=useState(""),[workQuery,setWorkQuery]=useState("");
  const [workScope,setWorkScope]=useState("all"),[workType,setWorkType]=useState("all"),[workSort,setWorkSort]=useState("date_desc");
  const [binding,setBinding]=useState(false);
  const [selectedGroups,setSelectedGroups]=useState<string[]>([]),[manual,setManual]=useState<ManualChange>();
  function filterStatistic(k:string){setWorkFilter(k);setWorkInput("");setWorkQuery("");setWorkOffset(0);setWorkType("all");setWorkScope(k==="local_held"||k==="outside"?"all":"inside");requestAnimationFrame(()=>document.getElementById("artist-page-title-"+id)?.focus());}
  const work=useLoad<WorkPage>("/artist-management/"+id+"/workspace?filter="+workFilter+"&q="+encodeURIComponent(workQuery)+"&scope="+workScope+"&type="+workType+"&sort="+workSort+"&offset="+workOffset+"&limit=50&revision="+revision+"-"+refresh);
  const state = useLoad<ArtistManagement>("/artist-management/" + id + "?revision=" + revision);
  const directory = useLoad<DirectoryPage>("/artist-management/" + id + "/directory?limit=" + directoryPagesize + "&after=" + history[history.length - 1] + "&revision=" + revision + "-" + refresh);
  const [updating,setUpdating]=useState(false);
  const [scope,setScope]=useState<ScopeChange>();
  function confirmDirectory(){setUpdating(false);setHistory([0]);setRefresh(r=>r+1);state.reload();onChange?.()}
  const page = directory.data;
  return <>
    <section aria-label="艺术家收藏范围与目录" className="rounded-lg border border-border bg-card p-4 space-y-3">
      <Status error={state.error || directory.error} loading={!state.data && !state.error || !page && !directory.error}/>
      {(state.error || directory.error) && <Button variant="outline" onClick={() => { state.reload(); directory.reload(); }}>重新读取资料</Button>}
      {state.data && <>
        <div className="flex flex-wrap gap-3 justify-between items-start">
          <div className="min-w-0 space-y-1">
            <p className="font-medium">收藏范围：{state.data.profile_name} · {state.data.profile_types.map(t=>scopeTypeNames[t]).join("、")||"空范围"}</p>
            <p className="text-sm">{state.data.paused?"目录管理已暂停 · ":""}{state.data.dynamic_enabled ? "动态收藏目标已开启" : "动态收藏目标未开启"}</p>
            <p className="text-sm text-muted-foreground break-all">{state.data.musicbrainz_id ? "MusicBrainz 身份已关联 · " + state.data.musicbrainz_id : "本地登记身份 #" + state.data.id + " · 未明确关联唯一 MusicBrainz 身份"}</p>
            <p className="text-sm text-muted-foreground">最近成功：{page?.fetched_at ? new Date(page.fetched_at).toLocaleString() : "未获取"}</p>
            <DirectoryAttemptStatus id={id} mbid={state.data.musicbrainz_id}/>
          </div>
          {!state.data.musicbrainz_id&&<Button variant="outline" onClick={()=>setBinding(true)}>核查 MusicBrainz 身份</Button>}{state.data.musicbrainz_id && <div className="flex flex-wrap gap-2"><Button disabled={state.data.paused||hasFrozenScope()||hasFrozenDirectory()} onClick={()=>setUpdating(true)}>{page?.state === "known" ? "更新目录" : "获取目录"}</Button></div>}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"switch_profile",artist_ids:[id],profile_id:state.data!.profile_id})}>更换配置</Button>
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"set_dynamic",artist_ids:[id],enabled:!state.data!.dynamic_enabled})}>{state.data.dynamic_enabled?"关闭动态目标":"开启动态目标"}</Button>
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"set_paused",artist_ids:[id],enabled:!state.data!.paused})}>{state.data.paused?"恢复目录管理":"暂停目录管理"}</Button>
        </div>
        {page?.state === "unknown" && <p className="text-sm text-muted-foreground">目录范围未知，暂无完整性分母。</p>}

      </>}
    </section>
    <section aria-label="艺术家收藏统计及发行目录" className="space-y-3 min-w-0">
      <Status error={work.error} loading={!work.data&&!work.error}/>
      {work.data&&<>
        <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2">{Object.entries(workLabels).filter(([k])=>k!=="all").map(([k,label])=><button key={k} type="button" aria-pressed={workFilter===k} className="rounded-md border border-border bg-card px-2 py-1.5 text-left" onClick={()=>filterStatistic(k)}><strong className="block text-xl tabular-nums">{k==="complete"?(work.data!.denominator==null?"—":work.data!.counts[k]+"/"+work.data!.denominator):!work.data!.known&&["partial","held_unknown","needs_review","not_held","unknown_date","future"].includes(k)?"—":work.data!.counts[k]}</strong><span className="text-sm">{label}</span></button>)}{openWish&&<button type="button" className="rounded-md border border-border bg-card px-2 py-1.5 text-left" onClick={()=>openWish(id)}><strong className="block text-xl tabular-nums">{work.data.counts.pending}</strong><span className="text-sm">待收藏/待核查目标</span></button>}</div>
        <p className="text-xs text-muted-foreground">以已知、已发行且纳入收藏范围的正式发行组为分母；未知目录、类型、正式性及日期不推断为缺失。实际收藏和独立证据单独保留。</p>
        <div className="flex flex-wrap justify-between gap-2 items-center"><h3 className="text-lg font-semibold">发行目录</h3><span className="text-sm text-muted-foreground">{page?.state==="known"?"已知 "+page.known_groups+" 个发行组":"目录未知"}</span></div>
        <form className="flex flex-wrap gap-2 items-end" onSubmit={e=>{e.preventDefault();setWorkQuery(workInput.trim());setWorkOffset(0);}}><label className="flex-1 min-w-[140px] text-sm"><span className="block mb-1">搜索专辑</span><Input type="search" value={workInput} onChange={e=>setWorkInput(e.target.value)}/></label><Button type="submit">搜索</Button><label className="text-sm"><span className="block mb-1">收藏状态</span><select aria-label="收藏状态" value={workFilter} onChange={e=>{setWorkFilter(e.target.value);setWorkOffset(0);}}>{Object.entries(workLabels).map(([k,label])=><option key={k} value={k}>{label}</option>)}</select></label><label className="text-sm"><span className="block mb-1">范围</span><select aria-label="范围" value={workScope} onChange={e=>{setWorkScope(e.target.value);setWorkOffset(0);}}><option value="all">全部范围</option><option value="inside">范围内</option><option value="outside">范围外</option><option value="unknown">范围待核查</option></select></label><label className="text-sm"><span className="block mb-1">类型</span><select aria-label="类型" value={workType} onChange={e=>{setWorkType(e.target.value);setWorkOffset(0);}}><option value="all">全部类型</option>{Object.entries(scopeTypeNames).map(([k,v])=><option key={k} value={k}>{v}</option>)}<option value="unknown">类型未知</option></select></label><label className="text-sm"><span className="block mb-1">排序</span><select aria-label="排序" value={workSort} onChange={e=>{setWorkSort(e.target.value);setWorkOffset(0);}}><option value="date_desc">日期从新到旧</option><option value="date_asc">日期从旧到新</option><option value="name">名称</option></select></label></form>
        <div className="flex flex-wrap items-center gap-2 rounded-md bg-muted/70 p-2"><span className="text-sm">已选 {selectedGroups.length} 张专辑</span><Button variant="outline" disabled={!work.data.items.some(item=>item.kind==="g"&&!selectedGroups.includes(item.key))} onClick={()=>setSelectedGroups(old=>[...new Set([...old,...work.data!.items.filter(item=>item.kind==="g").map(item=>item.key)])])}>选择本页专辑</Button><Button variant="outline" disabled={!selectedGroups.length||hasFrozenManual()||hasFrozenScope()} onClick={()=>setManual({keys:[...selectedGroups],enable:true})}>批量加入任意完整版本愿望</Button><Button variant="outline" disabled={!selectedGroups.length} onClick={()=>setSelectedGroups([])}>清空选择</Button></div>
        <div className="divide-y divide-border rounded-lg border border-border bg-card">{work.data.items.map(item=><div key={item.key} className="p-3 flex gap-3 flex-wrap items-center">{item.kind==="g"&&<input type="checkbox" aria-label={"选择目录专辑 "+item.title+" "+item.key} checked={selectedGroups.includes(item.key)} onChange={e=>setSelectedGroups(old=>e.target.checked?[...old,item.key]:old.filter(k=>k!==item.key))}/>}<div className="min-w-0 flex-1"><button type="button" className="text-left font-semibold text-primary hover:underline [overflow-wrap:anywhere]" aria-label={"打开目录专辑 "+item.title} onClick={()=>item.kind==="g"?openAlbum(item.id):openRelease(item.id)}>{item.title}</button><p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{item.artists?.join("、")||"署名未知"}</p><p className="text-sm text-muted-foreground">{item.date||"发行日期未知"} · {scopeTypeNames[item.scope_type]||"类型未知"} · {item.scope_state==="inside"?"范围内":item.scope_state==="outside"?"范围外":"范围待核查"} · {item.official_at?"有正式发行来源证据":"正式性待核查"}{item.suspected_missing?" · 疑似消失，已保留":""}{!item.catalog?" · 本地关联":""}</p><p className="text-sm">{collectionStates[item.state]}{item.review_evidence?" · 独立待核查 "+item.review_evidence:""}{item.dynamic?" · 动态目标来源":""}</p><p className="text-xs text-muted-foreground">持有 {item.held_versions} / 已登记 {item.registered_versions} 版本{item.catalog?" · 全部外部版本数未核查":""}{item.local_held?" · "+(item.source_locations?("固定位置 "+item.source_locations+" · 最近扫描观察到 "+item.last_scan_observed+" · 存储不可用 "+item.last_scan_unavailable):"尚无固定位置观察")+" · 当前可用性待现场核查":""}</p><p className="text-sm">目标：{directoryTargetLabels[item.target_status??"cancelled"]??"无当前目标"}</p></div><Button variant="outline" disabled={hasFrozenManual()||hasFrozenScope()} onClick={()=>setManual({keys:[item.key],enable:!item.target_manual})}>{item.target_manual?"移除手动愿望":item.kind==="g"?"加入任意完整版本愿望":"加入指定版本愿望"}</Button>{state.data&&item.catalog&&<Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"set_exception",artist_ids:[id],group_id:item.id,enabled:!item.excepted})}>{item.excepted?"恢复此动态来源":"排除此动态来源"}</Button>}</div>)}</div>
        {work.data.items.length===0&&<p role="status" className="text-sm text-muted-foreground">没有符合条件的已登记对象</p>}
        {(workOffset>0||work.data.total>50)&&<div className="flex flex-wrap gap-2 items-center"><Button variant="outline" disabled={workOffset===0} onClick={()=>setWorkOffset(o=>Math.max(0,o-50))}>上一页</Button><span className="text-sm">共 {work.data.total} 项</span><Button variant="outline" disabled={workOffset+50>=work.data.total} onClick={()=>setWorkOffset(o=>o+50)}>下一页</Button></div>}
      </>}
    </section>
    {manual&&<ManualTargetDialog change={manual} cancel={()=>setManual(undefined)} done={()=>{setManual(undefined);setSelectedGroups([]);work.reload();onChange?.()}}/>}
    {binding&&state.data&&<AddArtist bindTarget={state.data} cancel={()=>setBinding(false)} done={()=>{setBinding(false);state.reload();setRefresh(r=>r+1);onChange?.()}}/>}
    {scope&&<ScopeChangeDialog change={scope} cancel={()=>setScope(undefined)} done={()=>{setScope(undefined);state.reload();directory.reload();work.reload();onChange?.();}}/>}
    {updating&&<DirectoryRefreshDialog ids={[id]} cancel={()=>setUpdating(false)} done={confirmDirectory}/>}
  </>;
}
