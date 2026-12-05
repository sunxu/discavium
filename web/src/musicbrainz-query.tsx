import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Status, Table, useLoad } from "./common";

type SourceStatus = { enabled: boolean; busy: boolean; cache_entries: number; cache_bytes: number };
type Credit = { name: string | null; joinphrase: string | null; artist: { id: string; name: string } };
type Track = { id: string; position: number | null; number: string | null; title: string | null; length: number | null; recording: { id: string; title: string; length: number | null } | null };
type Medium = { position: number | null; format: string | null; "track-count": number | null; "track-offset": number | null; tracks: Track[] | null };
type Release = { id: string; title: string; date: string | null; country: string | null; barcode: string | null; disambiguation: string | null; status: string | null; "artist-credit": Credit[] | null; "release-group": { id: string; title: string } | null; "label-info": { "catalog-number": string | null; label: { id: string; name: string } | null }[] | null; media: Medium[] | null };
type SearchResult = { count: number; offset: number; releases: (Release & { score?: number })[] };
type SourceResult<T> = { value: T; fetched_at: string; cached: boolean };
type Query = { title: string; artist: string; catalog: string; barcode: string; offset: number };

function credits(r: Release) {
  return r["artist-credit"]?.map(v => (v.name ?? v.artist.name) + (v.joinphrase ?? "")).join("") || "未知";
}

export function MusicBrainzQuery() {
  const status = useLoad<SourceStatus>("/musicbrainz/status");
  const [contact, setContact] = useState("");
  const [query, setQuery] = useState<Query>({ title: "", artist: "", catalog: "", barcode: "", offset: 0 });
  const [lastQuery, setLastQuery] = useState<Query>();
  const [search, setSearch] = useState<SourceResult<SearchResult>>();
  const [detail, setDetail] = useState<SourceResult<Release>>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  async function perform<T>(path: string, body: unknown, done: (value: T) => void) {
    if (controller.current) return;
    const c = new AbortController();
    controller.current = c; setBusy(true); setError("");
    try {
      const value = await api<T>("/musicbrainz/" + path, "POST", body, c.signal);
      if (!c.signal.aborted) done(value);
    } catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (controller.current === c) { controller.current = null; setBusy(false); status.reload(); } }
  }
  function find(q: Query) {
    setSearch(undefined); setDetail(undefined); setLastQuery(undefined);
    void perform<SourceResult<SearchResult>>("search", q, v => { setSearch(v); setLastQuery(q); });
  }
  function change(key: keyof Omit<Query, "offset">, value: string) {
    setQuery(old => ({ ...old, [key]: value }));
    setSearch(undefined); setDetail(undefined); setLastQuery(undefined);
  }
  function enable() {
    if (!window.confirm("启用本次服务会话的 MusicBrainz 查询？仅发送明确填写的文字字段、选择的公开 MBID 和应用联系入口，不读取本地文件或自动关联。")) return;
    void perform<SourceStatus>("enable", { authorized: true, contact: contact.trim() }, () => {});
  }
  return <Card title="MusicBrainz 外部文字查询">
    <p className="text-sm text-muted-foreground">本地发行优先。外部查询默认禁用，启用仅在本次服务进程有效；无自动搜索、无封面下载、无资料采用。请只填写可公开的专辑/艺术家/目录号/条码。</p>
    <Status error={status.error || error} loading={!status.data || busy} />
    {status.data && <p>当前：{status.data.enabled ? "已启用" : "已禁用"}；临时缓存 {status.data.cache_entries} 项 / {status.data.cache_bytes} B。<Button type="button" variant="outline" disabled={busy} onClick={status.reload}>刷新外部状态</Button></p>}
    {status.data && !status.data.enabled && <div className="space-y-2">
      <Field label="应用公开联系 HTTPS 地址"><Input value={contact} disabled={busy} onChange={e => setContact(e.target.value)} placeholder="由操作者填写有效联系入口" /></Field>
      <Button type="button" disabled={busy || !contact.trim()} onClick={enable}>明确启用本次会话</Button>
    </div>}
    {status.data?.enabled && <>
      <Button type="button" variant="outline" disabled={busy} onClick={() => void perform<SourceStatus>("disable", {}, () => { setSearch(undefined); setDetail(undefined); setLastQuery(undefined); })}>禁用并清除临时缓存</Button>
      <form className="my-3 grid gap-2 sm:grid-cols-2" onSubmit={e => { e.preventDefault(); find({ ...query, offset: 0 }); }}>
        <Field label="外部专辑标题"><Input maxLength={256} value={query.title} disabled={busy} onChange={e => change("title", e.target.value)} /></Field>
        <Field label="外部艺术家"><Input maxLength={256} value={query.artist} disabled={busy} onChange={e => change("artist", e.target.value)} /></Field>
        <Field label="外部目录号"><Input maxLength={256} value={query.catalog} disabled={busy} onChange={e => change("catalog", e.target.value)} /></Field>
        <Field label="外部条码"><Input maxLength={256} value={query.barcode} disabled={busy} onChange={e => change("barcode", e.target.value)} /></Field>
        <Button type="submit" disabled={busy || ![query.title, query.artist, query.catalog, query.barcode].some(v => v.trim())}>搜索 MusicBrainz</Button>
      </form>
    </>}
    {busy && <Button type="button" variant="outline" onClick={() => controller.current?.abort()}>取消当前请求</Button>}
    {status.data?.enabled && search && <>
      <p className="text-sm">来源 MusicBrainz · {search.cached ? "临时缓存" : "查询结果"} · {search.fetched_at} · 返回 {search.value.releases.length} 项；来源报告总数 {search.value.count}，不保证全球全集。</p>
      {!search.value.releases.length && <p>来源返回空结果，不表示发行版不存在。</p>}
      <Table headers={["发行版", "艺术家", "日期/地区", "目录号", "来源 ID", "操作"]} rows={search.value.releases.map(r => [r.title, credits(r), (r.date ?? "未知") + " / " + (r.country ?? "未知"), r["label-info"]?.map(v => v["catalog-number"] ?? "未知").join(" / ") || "未知", r.id, <Button type="button" variant="outline" disabled={busy} onClick={() => { setDetail(undefined); void perform<SourceResult<Release>>("lookup", { id: r.id }, setDetail); }}>查看外部详情 {r.id}</Button>])} />
      <div className="flex gap-2"><Button type="button" variant="outline" disabled={busy || !lastQuery || lastQuery.offset < 20} onClick={() => lastQuery && find({ ...lastQuery, offset: Math.max(0, lastQuery.offset - 20) })}>外部上一页</Button><Button type="button" variant="outline" disabled={busy || !lastQuery || search.value.releases.length < 20 || search.value.offset + search.value.releases.length >= search.value.count || search.value.offset >= 1000} onClick={() => lastQuery && find({ ...lastQuery, offset: lastQuery.offset + search.value.releases.length })}>外部下一页</Button></div>
    </>}
    {status.data?.enabled && detail && <div className="mt-4 space-y-2 border-t border-border pt-3">
      <h3 className="font-medium">外部发行详情：{detail.value.title}</h3>
      <p className="text-sm">来源 MusicBrainz · {detail.cached ? "临时缓存" : "查询结果"} · {detail.fetched_at} · 仅证据，未采用</p>
      <Table headers={["字段", "来源值"]} rows={[["发行 MBID", detail.value.id], ["发行组", detail.value["release-group"] ? detail.value["release-group"].title + " / " + detail.value["release-group"].id : "未知"], ["艺术家", credits(detail.value)], ["日期/地区", (detail.value.date ?? "未知") + " / " + (detail.value.country ?? "未知")], ["条码", detail.value.barcode ?? "未知"], ["厂牌/目录号", detail.value["label-info"]?.map(v => (v.label?.name ?? "未知") + " / " + (v["catalog-number"] ?? "未知")).join("；") || "未知"]]} />
      <p className="text-sm">仅展示返回的结构，缺失或部分数据不证明缺轨、完整性或本地持有。</p>
      {(detail.value.media ?? []).map((m, i) => <div key={i}><h4 className="font-medium">碟 {m.position ?? "未知"} · {m.format ?? "未知"} · 返回 {(m.tracks ?? []).length} / {m["track-count"] ?? "未知"}</h4><Table headers={["位置/原始轨号", "标题", "时长(ms)", "Track MBID", "Recording MBID"]} rows={(m.tracks ?? []).map(t => [(t.position ?? "未知") + " / " + (t.number ?? "未知"), t.title ?? "未知", t.length ?? "未知", t.id, t.recording?.id ?? "未知"])} /></div>)}
    </div>}
  </Card>;
}
