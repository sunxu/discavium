import { useEffect, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { api } from "./api";
import type { Archive, ArchiveLink, Disc, FileEntry, Member, Release, Track } from "./api";
import { Button, Card, Input } from "./ui";
import "./index.css";

function useLoad<T>(path: string) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let active = true;
    setData(undefined);
    setError("");
    api<T>(path).then(value => { if (active) setData(value); }).catch(e => { if (active) setError(String(e)); });
    return () => { active = false; };
  }, [path, revision]);
  return { data, error, reload: () => setRevision(v => v + 1) };
}
function Status({ error, loading }: { error: string; loading: boolean }) {
  return error ? <p role="alert" className="rounded-md bg-red-50 p-3 text-sm text-red-800">{error}</p> : loading ? <p className="text-muted-foreground">正在读取…</p> : null;
}
function Table({ headers, rows }: { headers: string[]; rows: ReactNode[][] }) {
  return <div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead><tr className="border-b border-border text-muted-foreground">{headers.map((h, i) => <th key={i} className="px-2 py-2 font-medium">{h}</th>)}</tr></thead><tbody>{rows.map((row, i) => <tr className="border-b border-border last:border-0" key={i}>{row.map((cell, j) => <td key={j} className="px-2 py-2 break-all">{cell}</td>)}</tr>)}</tbody></table>{rows.length === 0 && <p className="py-3 text-muted-foreground">暂无记录</p>}</div>;
}
function Paged<T>({ path, id, headers, cells }: { path: string; id: (v: T) => number; headers: string[]; cells: (v: T) => ReactNode[] }) {
  const [history, setHistory] = useState([0]);
  const after = history[history.length - 1];
  const result = useLoad<T[]>(path + (path.includes("?") ? "&" : "?") + "limit=50&after=" + after);
  return <><Status error={result.error} loading={!result.data} />{result.data && <Table headers={headers} rows={result.data.map(cells)} />}<div className="mt-3 flex gap-2"><Button variant="outline" disabled={history.length === 1} onClick={() => setHistory(v => v.slice(0, -1))}>上一页</Button><Button variant="outline" disabled={!result.data || result.data.length < 50} onClick={() => { const list = result.data; if (list?.length) setHistory(v => [...v, id(list[list.length - 1])]); }}>下一页</Button><Button variant="outline" onClick={result.reload}>刷新</Button></div></>;
}
function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label className="block space-y-1 text-sm font-medium"><span>{label}</span>{children}</label>;
}
function Overview() {
  const health = useLoad<{ status: string }>("/health");
  return <Card title="管理服务"><Status error={health.error} loading={!health.data} />{health.data && <p>服务状态：{health.data.status}</p>}<p className="mt-3 text-sm text-muted-foreground">原始档案与发行资料独立管理。关联和标签录入必须由用户确认；登记观察不保证现场可播放。</p></Card>;
}
function ArchivePage() {
  const [selected, setSelected] = useState<number | null>(null);
  return <div className="space-y-4"><Card title="原始档案"><Paged<Archive> path="/archives" id={v => v.id} headers={["ID", "名称", "来源"]} cells={v => [v.id, <Button variant="outline" onClick={() => setSelected(v.id)}>{v.name}</Button>, v.source_kind]} /></Card>{selected !== null && <Card title={"档案成员 #" + selected}><Paged<Member> key={selected} path={"/archives/" + selected + "/members"} id={v => v.id} headers={["成员 ID", "文件 ID", "状态"]} cells={v => [v.id, v.original_file_id, v.ended_at ? "已解除" : "已确认"]} /></Card>}<Card title="登记文件"><Paged<FileEntry> path="/files" id={v => v.location_id} headers={["位置", "文件", "版本", "路径", "观察"]} cells={v => [v.location_id, v.original_file_id, v.version_id, v.relative_path, v.observation_state]} /></Card></div>;
}
type Storage = { id?: number; storage_id?: number; root_path: string; scan_state: string };
type Scan = { id?: number; scan_id?: number; storage_id: number; state: string; error?: string; started_at: string };
function StoragePage() {
  const storages = useLoad<Storage[]>("/storages");
  return <div className="space-y-4"><Card title="存储状态"><Status error={storages.error} loading={!storages.data} />{storages.data && <Table headers={["ID", "根目录", "扫描状态"]} rows={storages.data.map(v => [v.id ?? v.storage_id, v.root_path, v.scan_state])} />}<Button variant="outline" onClick={storages.reload}>刷新</Button></Card><Card title="扫描任务与错误"><Paged<Scan> path="/scans" id={v => v.id ?? v.scan_id ?? 0} headers={["任务", "存储", "状态", "开始时间", "错误"]} cells={v => [v.id ?? v.scan_id, v.storage_id, v.state, v.started_at, v.error ?? ""]} /></Card></div>;
}
function ReleaseEditor({ current, done }: { current?: Release; done: (id: number) => void }) {
  const [title, setTitle] = useState(current?.title ?? "");
  const [edition, setEdition] = useState(current?.edition ?? "");
  const [date, setDate] = useState(current?.release_date ?? "");
  const [label, setLabel] = useState(current?.label ?? "");
  const [catalog, setCatalog] = useState(current?.catalog_number ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault(); setBusy(true); setError("");
    try {
      const body = { title, group_id: current?.group_id ?? null, edition: edition || null, release_date: date || null, label: label || null, catalog_number: catalog || null };
      if (current) { await api("/releases/" + current.id, "PUT", body); done(current.id); }
      else { const out = await api<Release>("/releases", "POST", body); done(out.id); }
    } catch (e) { setError(String(e)); } finally { setBusy(false); }
  }
  return <form onSubmit={submit} className="space-y-3"><Field label="发行版标题"><Input required value={title} onChange={e => setTitle(e.target.value)} /></Field><div className="grid gap-3 sm:grid-cols-2"><Field label="版本说明"><Input value={edition} onChange={e => setEdition(e.target.value)} /></Field><Field label="发行日期（年、月或日精度）"><Input placeholder="2021-03" value={date} onChange={e => setDate(e.target.value)} /></Field><Field label="厂牌"><Input value={label} onChange={e => setLabel(e.target.value)} /></Field><Field label="目录号"><Input value={catalog} onChange={e => setCatalog(e.target.value)} /></Field></div><Status error={error} loading={false} /><Button disabled={busy || !title.trim()} type="submit">{busy ? "提交中…" : current ? "保存" : "创建独立发行版"}</Button></form>;
}
function DiscTracks({ disc }: { disc: Disc }) {
  return <div className="rounded-lg border border-border p-3"><h3 className="mb-2 font-medium">碟片 #{disc.id} · 编号 {disc.number ?? "未知"}</h3><Paged<Track> path={"/discs/" + disc.id + "/tracks"} id={v => v.id} headers={["ID", "轨号", "原始编号", "标题"]} cells={v => [v.id, v.number ?? "未知", v.raw_number ?? "—", v.title ?? "未知"]} /></div>;
}
function ReleaseDetail({ id, onChange }: { id: number; onChange: () => void }) {
  const detail = useLoad<Release>("/releases/" + id);
  const discs = useLoad<Disc[]>("/releases/" + id + "/discs?limit=50");
  const links = useLoad<ArchiveLink[]>("/releases/" + id + "/archive-links?limit=50");
  return <div className="space-y-4"><Card title={"发行版 #" + id}><Status error={detail.error} loading={!detail.data} />{detail.data && <ReleaseEditor key={id} current={detail.data} done={() => { detail.reload(); onChange(); }} />}</Card><Card title="碟片与曲目（前 50 碟）"><Status error={discs.error} loading={!discs.data} />{discs.data && (discs.data.length ? <div className="space-y-3">{discs.data.map(d => <DiscTracks key={d.id} disc={d} />)}</div> : <p>尚未登记碟片</p>)}</Card><Card title="档案关联（前 50 条）"><Status error={links.error} loading={!links.data} />{links.data && <Table headers={["关联", "档案", "范围", "状态"]} rows={links.data.map(v => [v.id, v.archive_id, v.coverage, v.ended_at ? "已解除" : "人工确认"])} />}</Card></div>;
}
function ReleasesPage() {
  const [selected, setSelected] = useState<number | null>(null);
  const [create, setCreate] = useState(false);
  const [revision, setRevision] = useState(0);
  function updated(id: number) { setSelected(id); setCreate(false); setRevision(v => v + 1); }
  return <div className="space-y-4"><Card title="发行版"><Button onClick={() => setCreate(v => !v)}>{create ? "取消新建" : "新建发行版"}</Button><Paged<Release> key={revision} path="/releases" id={v => v.id} headers={["ID", "标题", "版本", "日期"]} cells={v => [v.id, <Button variant="outline" onClick={() => { setSelected(v.id); setCreate(false); }}>{v.title}</Button>, v.edition ?? "—", v.release_date ?? "—"]} /></Card>{create && <Card title="新建独立发行资料"><ReleaseEditor done={updated} /></Card>}{selected !== null && !create && <ReleaseDetail key={selected} id={selected} onChange={() => setRevision(v => v + 1)} />}</div>;
}
const tabs = ["概览", "原始档案", "发行版", "存储管理"] as const;
function App() {
  const [tab, setTab] = useState<typeof tabs[number]>("概览");
  return <div className="mx-auto min-h-screen max-w-7xl px-4 py-6"><header className="mb-6 flex flex-wrap items-center justify-between gap-4"><div><h1 className="text-2xl font-semibold tracking-tight">Discavium</h1><p className="text-sm text-muted-foreground">本地无损音乐档案管理</p></div><nav aria-label="管理入口" className="flex flex-wrap gap-2">{tabs.map(t => <Button key={t} variant={tab === t ? "default" : "outline"} onClick={() => setTab(t)} aria-current={tab === t ? "page" : undefined}>{t}</Button>)}</nav></header><main>{tab === "概览" ? <Overview /> : tab === "原始档案" ? <ArchivePage /> : tab === "发行版" ? <ReleasesPage /> : <StoragePage />}</main></div>;
}
createRoot(document.getElementById("root")!).render(<App />);
