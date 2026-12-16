import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Status, useLoad } from "./common";
import { Button, Input } from "./ui";
import { ScopeChangeDialog, hasFrozenScope, scopeTypeNames, type ScopeChange } from "./collection-intent-scope";

export type ArtistManagement = { id: number; name: string; profile_id: number; profile_name: string; dynamic_enabled: boolean; paused:boolean; profile_types:string[]; directory_state: "unknown" | "known"; musicbrainz_id?: string };
type ProfileList = { default_profile_id: number; profiles: { id: number; name: string; types: string[] }[] };
type SourceArtist = { id: string; name: string; "sort-name": string; disambiguation: string; country: string; type: string; "life-span"?: { begin?: string; end?: string; ended?: boolean }; aliases?: { name: string; locale?: string }[] };
type SearchPage = { value: { artists: SourceArtist[]; count: number; offset: number }; fetched_at: string; cached: boolean };
type Preview = { source: SourceArtist; fetched_at: string; evidence_key: string; existing_artist_id?: number };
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
export function AddArtist({ cancel, done }: { cancel: () => void; done: (artist: Pick<ArtistManagement, "id" | "name">) => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const request = useRef<AbortController | undefined>(undefined);
  const [name, setName] = useState("");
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
      const result = await api<Preview>("/musicbrainz/artist-preview", "POST", { id: artist.id }, controller.signal);
      if (request.current === controller) { setPreview(result); setStep("external"); setSelected(undefined); setDynamic(false); }
    } catch (err) { if (request.current === controller) setError(sourceError(err)); }
    finally { finishRequest(controller); }
  }
  function local() {
    cancelRequest(); setError(""); setSelected(undefined); setStep("local");
  }
  function back() { setStep("search"); setSelected(undefined); setError(""); setPreview(undefined); }
  async function create() {
    if (busy || !profileID || !profiles.data?.profiles.some(p => p.id === profileID)) return;
    if (step === "local" && !name.trim()) return;
    if (step === "external" && !preview) return;
    setBusy(true); setError("");
    try {
      if (step === "local") {
        done(await api<ArtistManagement>("/artist-management/local", "POST", { name: name.trim(), profile_id: profileID }));
      } else if (preview) {
        const result = await api<{ artist: ArtistManagement; existing: boolean }>("/musicbrainz/artist-confirm", "POST", { mbid: preview.source.id, evidence_key: preview.evidence_key, profile_id: profileID, dynamic_enabled: dynamic });
        done(result.artist);
      }
    } catch (err) { setError(sourceError(err)); }
    finally { setBusy(false); }
  }
  const existing = preview?.existing_artist_id;
  const headingText = step === "local" ? "确认创建本地身份" : step === "external" ? "确认艺术家身份" : "添加艺术家";
  return <dialog ref={dialog} aria-labelledby="artist-add-heading" className="rd-edit-dialog" onCancel={e => { e.preventDefault(); if (!busy) cancel(); }}>
    <form className="space-y-4" onSubmit={e => { e.preventDefault(); if (step === "search") void search(); else if (existing) done({ id: existing, name: preview!.source.name }); else void create(); }}>
      <h2 ref={heading} tabIndex={-1} id="artist-add-heading" className="text-xl font-semibold">{headingText}</h2>
      {step === "search" ? <>
        <label className="block space-y-1 text-sm"><span>艺术家名称</span><Input autoFocus value={name} maxLength={256} placeholder="输入艺术家名称" onChange={e => { cancelRequest(); setName(e.target.value); setPage(undefined); setError(""); }} /></label>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={!name.trim() || loading}>搜索 MusicBrainz</Button>
          <Button type="button" variant="outline" disabled={!name.trim()} onClick={local}>仅创建本地身份</Button>
          {loading && <Button type="button" variant="outline" onClick={cancelRequest}>取消查询</Button>}
        </div>
        <Status error={error} loading={loading}/>
        {page && queried === name.trim() && <>
          {page.value.artists.length === 0 && <p role="status" className="text-sm text-muted-foreground">MusicBrainz 未返回匹配艺术家。可以修改名称或创建本地身份。</p>}
          {page.value.artists.map(a => <div key={a.id} className="flex flex-wrap justify-between items-center gap-2 border-b border-border pb-3"><ArtistSourceIdentity artist={a}/><Button type="button" variant="outline" disabled={loading} onClick={() => void choose(a)}>选择此身份</Button></div>)}
          {(page.value.offset > 0 || page.value.offset + page.value.artists.length < page.value.count) && <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" disabled={loading || page.value.offset === 0} onClick={() => void search(Math.max(0, page.value.offset - 20))}>上一页</Button>
            <span className="text-sm">匹配 {page.value.count} 项</span>
            <Button type="button" variant="outline" disabled={loading || page.value.offset + 20 > 1000 || page.value.offset + page.value.artists.length >= page.value.count || !page.value.artists.length} onClick={() => void search(page.value.offset + 20)}>下一页</Button>
          </div>}
        </>}
      </> : <>
        {step === "local" ? <p className="text-sm">创建「{name.trim()}」独立本地身份。名称相同不会自动关联。</p> : preview && <ArtistSourceIdentity artist={preview.source} />}
        {existing ? <p className="text-sm">该 MusicBrainz 身份已对应现有艺术家。打开现有对象，不覆盖资料、收藏范围或收藏意愿。</p> : <>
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
          <Button type="submit" disabled={busy || (!existing && !profileID)}>{busy ? "确认中…" : existing ? "打开现有艺术家" : step === "local" ? "创建本地身份" : "添加艺术家"}</Button>
        </>}
      </div>
    </form>
  </dialog>;
}

type DirectoryEntry = { group_id: number; title: string; source: { id: string; title: string; "first-release-date"?: string; "primary-type"?: string; "secondary-types"?: string[] }; suspected_missing: boolean; official_evidence_at?:string; scope_type:string; excluded:boolean };
type DirectoryPage = { state: "unknown" | "known"; fetched_at?: string; known_groups: number; items: DirectoryEntry[]; has_more: boolean };
type DirectoryChange = { mbid: string; group_id?: number; current_title?: string; source_title?: string; state: "new" | "known" | "keep_local_title" | "suspected_missing" };
type DirectoryReview = { token: string; preview: { artist_id: number; fetched_at: string; known_count: number; changes: DirectoryChange[]; evidence_key: string } };

const directoryChangeLabels: Record<DirectoryChange["state"], string> = { new: "新增资料", known: "已有资料", keep_local_title: "标题变化，保留当前标题", suspected_missing: "疑似消失，保留原记录" };
const directoryPagesize = 50;

function DirectoryPreviewDialog({ review, cancel, confirm }: { review: DirectoryReview; cancel: () => void; confirm: () => Promise<void> }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [page, setPage] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const el = dialog.current;
    if (!el) return;
    const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    el.showModal();
    return () => { if (el.open) el.close(); requestAnimationFrame(() => { if (trigger?.isConnected) trigger.focus({ preventScroll: true }); }); };
  }, []);
  const changes = review.preview.changes;
  const counts = { new: 0, known: 0, keep_local_title: 0, suspected_missing: 0 };
  changes.forEach(c => counts[c.state]++);
  async function submit() {
    setBusy(true); setError("");
    try { await confirm(); }
    catch (err) { setError(sourceError(err)); }
    finally { setBusy(false); }
  }
  return <dialog ref={dialog} aria-labelledby="directory-preview-title" className="rd-edit-dialog" onCancel={e => { e.preventDefault(); if (!busy) cancel(); }}>
    <div className="space-y-4">
      <h2 id="directory-preview-title" className="text-xl font-semibold">确认目录更新</h2>
      <p className="text-sm">MusicBrainz 已完整返回 {review.preview.known_count} 个发行组。采用新增资料，保留现有人工标题及疑似消失的记录。</p>
      <div className="grid grid-cols-2 gap-2 text-sm">{Object.entries(counts).map(([k, count]) => <div key={k} className="rounded-md border border-border p-2"><strong>{count}</strong> {directoryChangeLabels[k as DirectoryChange["state"]]}</div>)}</div>
      <ul className="divide-y divide-border">{changes.slice(page * 20, (page + 1) * 20).map(c => <li key={c.mbid} className="py-2 space-y-1"><p className="font-medium [overflow-wrap:anywhere]">{c.current_title || c.source_title}</p><p className="text-sm text-muted-foreground">{directoryChangeLabels[c.state]}</p>{c.state === "keep_local_title" && <p className="text-sm [overflow-wrap:anywhere]">来源候选：{c.source_title}</p>}</li>)}</ul>
      {changes.length > 20 && <div className="flex flex-wrap gap-2 items-center"><Button variant="outline" disabled={page === 0 || busy} onClick={() => setPage(p => p - 1)}>上一页</Button><span className="text-sm">第 {page + 1} / {Math.ceil(changes.length / 20)} 页</span><Button variant="outline" disabled={(page + 1) * 20 >= changes.length || busy} onClick={() => setPage(p => p + 1)}>下一页</Button></div>}
      <Status error={error} loading={busy}/>
      <div className="flex flex-wrap justify-end gap-2"><Button variant="outline" disabled={busy} onClick={cancel}>取消</Button><Button disabled={busy} onClick={() => void submit()}>确认保留并采用新增资料</Button></div>
    </div>
  </dialog>;
}

export function ArtistDirectoryWorkspace({ id, revision, openAlbum, onChange }: { id: number; revision: number; openAlbum: (id: number) => void; onChange?: () => void }) {
  const [refresh, setRefresh] = useState(0);
  const [history, setHistory] = useState([0]);
  const state = useLoad<ArtistManagement>("/artist-management/" + id + "?revision=" + revision);
  const directory = useLoad<DirectoryPage>("/artist-management/" + id + "/directory?limit=" + directoryPagesize + "&after=" + history[history.length - 1] + "&revision=" + revision + "-" + refresh);
  const request = useRef<AbortController | undefined>(undefined);
  const [fetching, setFetching] = useState(false);
  const [error, setError] = useState("");
  const [review, setReview] = useState<DirectoryReview>();
  const [scope,setScope]=useState<ScopeChange>();
  useEffect(() => () => request.current?.abort(), []);
  async function fetchDirectory() {
    const current = new AbortController();
    request.current?.abort(); request.current = current;
    setFetching(true); setError("");
    try {
      const value = await api<DirectoryReview>("/musicbrainz/artist-directory-preview", "POST", { artist_id: id }, current.signal);
      if (request.current === current) setReview(value);
    } catch (err) { if (request.current === current) setError(sourceError(err)); }
    finally { if (request.current === current) { request.current = undefined; setFetching(false); } }
  }
  function cancelFetch() {
    const current = request.current; request.current = undefined; current?.abort(); setFetching(false);
  }
  async function confirm() {
    if (!review) return;
    await api("/musicbrainz/artist-directory-confirm", "POST", { artist_id: id, token: review.token, evidence_key: review.preview.evidence_key });
    setReview(undefined); setHistory([0]); setRefresh(r => r + 1); state.reload(); onChange?.();
  }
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
          </div>
          {state.data.musicbrainz_id && <div className="flex flex-wrap gap-2"><Button disabled={fetching||state.data.paused||hasFrozenScope()} onClick={() => void fetchDirectory()}>{page?.state === "known" ? "更新目录" : "获取目录"}</Button>{fetching && <Button variant="outline" onClick={cancelFetch}>取消获取</Button>}</div>}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"switch_profile",artist_ids:[id],profile_id:state.data!.profile_id})}>更换配置</Button>
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"set_dynamic",artist_ids:[id],enabled:!state.data!.dynamic_enabled})}>{state.data.dynamic_enabled?"关闭动态目标":"开启动态目标"}</Button>
          <Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"set_paused",artist_ids:[id],enabled:!state.data!.paused})}>{state.data.paused?"恢复目录管理":"暂停目录管理"}</Button>
        </div>
        {page?.state === "unknown" && <p className="text-sm text-muted-foreground">目录范围未知，暂无完整性分母。</p>}
        {fetching && <p role="status" className="text-sm">正在获取完整 MusicBrainz 目录…</p>}
        {error && <p role="alert" className="text-sm text-destructive">目录获取失败，已保留原有资料与最近成功记录。{error}</p>}
      </>}
    </section>
    {page?.state === "known" && <section aria-label="发行目录" className="space-y-3">
      <div className="flex flex-wrap justify-between gap-2 items-center"><h3 className="text-lg font-semibold">发行目录</h3><span className="text-sm text-muted-foreground">已知 {page.known_groups} 个发行组</span></div>
      <p className="text-sm text-muted-foreground">目录资料不等同于实际收藏；发行正式性与完整性尚需核查。</p>
      {page.items.length === 0 && <p className="text-sm text-muted-foreground">{page.known_groups===0?"本次完整查询未返回发行组。":"已到最后一页。"}</p>}
      <div className="divide-y divide-border rounded-lg border border-border bg-card">
      {page.items.map(item => <div key={item.group_id} className="p-3 flex gap-3 flex-wrap items-center">
        <span aria-hidden="true" className="h-12 w-12 rounded-md bg-muted grid place-items-center text-muted-foreground">♪</span>
        <div className="min-w-0 flex-1"><button type="button" className="text-left font-semibold text-primary hover:underline [overflow-wrap:anywhere]" aria-label={"打开目录专辑 " + item.title} onClick={() => openAlbum(item.group_id)}>{item.title}</button><p className="text-sm text-muted-foreground">{item.source["first-release-date"] || "发行日期未知"} · {item.suspected_missing ? "疑似消失，已保留" : item.official_evidence_at ? "有正式发行来源证据" : "正式性待核查"} · {scopeTypeNames[item.scope_type]||"类型未知"}</p></div>
        {state.data&&<Button variant="outline" disabled={hasFrozenScope()} onClick={()=>setScope({mode:"set_exception",artist_ids:[id],group_id:item.group_id,enabled:!item.excluded})}>{item.excluded?"恢复此动态来源":"排除此动态来源"}</Button>}
      </div>)}
      </div>
      <div className="flex flex-wrap gap-2 items-center">
        {history.length > 1 && <Button variant="outline" onClick={() => setHistory(h => h.slice(0, -1))}>上一页</Button>}
        {page.has_more && <Button variant="outline" onClick={() => setHistory(h => [...h, page.items[page.items.length - 1].group_id])}>下一页</Button>}
      </div>
    </section>}
    {scope&&<ScopeChangeDialog change={scope} cancel={()=>setScope(undefined)} done={()=>{setScope(undefined);state.reload();directory.reload();onChange?.();}}/>}
    {review && <DirectoryPreviewDialog review={review} cancel={() => setReview(undefined)} confirm={confirm}/>}
  </>;
}
