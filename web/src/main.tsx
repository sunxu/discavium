import { useRef, useState } from "react";
import type { FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { api } from "./api";
import type { Archive, FileEntry, Release } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Paged, Status, useLoad } from "./common";
import { ReleaseOperations, IdentityManagement } from "./release-operations";
import { TagReviewWorkflow } from "./tag-review";
import { MetadataPanel } from "./metadata-panel";
import { CoverPanel } from "./cover-panel";
import { BatchPanel } from "./batch-panel";
import { VirtualMountPage } from "./virtual-mount";
import { CollectionOverview, CollectionPanel, ReleaseCollectionPanel, sourceLabel, holdingLabel } from "./collection";
import { SystemDiagnostics } from "./system-diagnostics";
import { StoragePage } from "./storage-page";
import "./index.css";

function Overview() {
  const health = useLoad<{ status: string }>("/health");
  return <div className="space-y-4"><Card title="管理服务"><Status error={health.error} loading={!health.data} />{health.data && <p>服务状态：{health.data.status}</p>}<p className="mt-3 text-sm text-muted-foreground">原始档案与发行资料独立管理。关联和标签录入必须由用户确认；登记观察不保证现场可播放。</p></Card><CollectionOverview /></div>;
}
function UngroupedPreview() {
  const storages = useLoad<{ id: number; root_path: string }[]>("/storages");
  const [storage, setStorage] = useState("");
  const [dir, setDir] = useState(".");
  const [filter, setFilter] = useState("");
  function preview(storageID: string, relativeDir: string) {
    setStorage(storageID);
    setDir(relativeDir);
    setFilter(storageID ? "?storage_id=" + encodeURIComponent(storageID) + "&dir=" + encodeURIComponent(relativeDir) : "");
  }
  return <Card title="未归组文件预览">
    <p className="mb-2 text-sm text-muted-foreground">仅显示没有活动档案成员关系的登记位置；目录及其子目录是审核候选范围，不代表同一档案或来源。观察异常及附属文件仍需审核，本页不创建关系。</p>
    <Status error={storages.error} loading={!storages.data} />
    <form className="mb-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); preview(storage, dir); }}>
      <Field label="候选存储"><select className="max-w-full rounded-md border border-border p-2" value={storage} onChange={e => setStorage(e.target.value)}><option value="">全部登记存储</option>{storages.data?.map(v => <option key={v.id} value={v.id}>{v.root_path}</option>)}</select></Field>
      <Field label="候选相对目录"><Input value={dir} disabled={!storage} onChange={e => setDir(e.target.value)} /></Field>
      <Button type="submit" variant="outline" disabled={!!storage && !dir}>预览未归组文件</Button>
    </form>
    <Paged<FileEntry> key={filter} path={"/archives/ungrouped-files" + filter} id={v => v.location_id} headers={["存储", "文件", "版本", "路径", "观察", "候选范围"]} cells={v => [v.storage_id, v.original_file_id, v.version_id, v.relative_path, v.observation_state, <Button type="button" variant="outline" onClick={() => preview(String(v.storage_id), v.relative_path.slice(0, Math.max(0, v.relative_path.lastIndexOf("/"))) || ".")}>预览所在目录</Button>]} />
  </Card>;
}

function ArchivePage({ openRelease }: { openRelease: (id: number) => void }) {
  const [selected, setSelected] = useState<number | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [revision, setRevision] = useState(0);
  const [name, setName] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState("");
  const creatingRef = useRef(false);
  async function createArchive(e: FormEvent) {
    e.preventDefault();
    if (creatingRef.current || !name.trim()) return;
    creatingRef.current = true; setCreating(true); setError("");
    try {
      const out = await api<Archive>("/archives", "POST", { name });
      setSelected(out.id); setName("");
    } catch (e) { setError(String(e) + "；请先检查档案列表，勿盲目重复新建。"); }
    finally { creatingRef.current = false; setCreating(false); setRevision(v => v + 1); }
  }
  return <div className="space-y-4">
    <Card title="原始档案"><form className="mb-3 flex flex-wrap items-end gap-2" onSubmit={createArchive}><Field label="新档案名称"><Input required value={name} disabled={creating} onChange={e => setName(e.target.value)} /></Field><Button type="submit" disabled={creating || !name.trim()}>创建独立档案</Button></form><Status error={error} loading={creating} /><p className="mb-3 text-sm text-muted-foreground">仅创建逻辑档案；来源与持有事实保持未知，不移动文件、不自动关联发行版。</p><Paged<Archive> key={revision} path="/archives" id={v => v.id} headers={["ID", "名称", "来源", "持有事实"]} cells={v => [v.id, <Button variant="outline" disabled={creating} onClick={() => setSelected(v.id)}>{v.name}</Button>, sourceLabel(v.source_kind), holdingLabel(v.collection_state)]} /></Card>
    <div><Button variant="outline" onClick={() => setPreviewOpen(v => !v)}>{previewOpen ? "收起未归组预览" : "查看未归组文件"}</Button></div>
    {previewOpen && <UngroupedPreview key={revision} />}
    {selected !== null ? <><CollectionPanel key={"collection-" + selected} archiveID={selected} onChange={() => setRevision(v => v + 1)} /><TagReviewWorkflow key={selected} archiveID={selected} openRelease={openRelease} /></> : <Card title="登记文件"><Paged<FileEntry> path="/files" id={v => v.location_id} headers={["位置", "文件", "版本", "路径", "观察"]} cells={v => [v.location_id, v.original_file_id, v.version_id, v.relative_path, v.observation_state]} /></Card>}
  </div>;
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
function ReleaseDetail({ id, onChange }: { id: number; onChange: () => void }) {
  const detail = useLoad<Release>("/releases/" + id);
  return <div className="space-y-4">
    <Card title={"发行版 #" + id}><Status error={detail.error} loading={!detail.data} />{detail.data && <ReleaseEditor key={id} current={detail.data} done={() => { detail.reload(); onChange(); }} />}</Card>
    <ReleaseCollectionPanel releaseID={id} />
    <BatchPanel releaseID={id} onChange={() => { detail.reload(); onChange(); }} />
    {detail.data && <CoverPanel kind="release" id={id} releaseID={id} />}
    {detail.data && <MetadataPanel kind="release" id={id} releaseID={id} onChange={() => { detail.reload(); onChange(); }} />}
    {detail.data && <ReleaseOperations release={detail.data} onChange={() => { detail.reload(); onChange(); }} />}
  </div>;
}
function ReleasesPage({ initialID }: { initialID: number | null }) {
  const [selected, setSelected] = useState<number | null>(initialID);
  const [create, setCreate] = useState(false);
  const [revision, setRevision] = useState(0);
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  function updated(id: number) { setSelected(id); setCreate(false); setRevision(v => v + 1); }
  return <div className="space-y-4"><IdentityManagement /><Card title="发行版"><Button onClick={() => setCreate(v => !v)}>{create ? "取消新建" : "新建发行版"}</Button><form className="my-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); setSearch(query.trim()); }}><Field label="搜索发行版"><Input value={query} onChange={e => setQuery(e.target.value)} placeholder="标题、版本、厂牌、目录号" /></Field><Button type="submit">搜索</Button><Button type="button" variant="outline" onClick={() => { setQuery(""); setSearch(""); }}>清除搜索</Button></form><Paged<Release> key={revision + ":" + search} path={"/releases?q=" + encodeURIComponent(search)} id={v => v.id} headers={["ID", "标题", "版本", "日期", "厂牌", "目录号"]} cells={v => [v.id, <Button variant="outline" onClick={() => { setSelected(v.id); setCreate(false); }}>{v.title}</Button>, v.edition ?? "—", v.release_date ?? "—", v.label ?? "—", v.catalog_number ?? "—"]} /></Card>{create && <Card title="新建独立发行资料"><ReleaseEditor done={updated} /></Card>}{selected !== null && !create && <ReleaseDetail key={selected} id={selected} onChange={() => setRevision(v => v + 1)} />}</div>;
}
const tabs = ["概览", "原始档案", "发行版", "存储管理", "虚拟曲库", "系统设置"] as const;
function App() {
  const [tab, setTab] = useState<typeof tabs[number]>("概览");
  const [releaseID, setReleaseID] = useState<number | null>(null);
  function openRelease(id: number) { setReleaseID(id); setTab("发行版"); }
  return <div className="mx-auto min-h-screen max-w-7xl px-4 py-6"><header className="mb-6 flex flex-wrap items-center justify-between gap-4"><div><h1 className="text-2xl font-semibold tracking-tight">Discavium</h1><p className="text-sm text-muted-foreground">本地无损音乐档案管理</p></div><nav aria-label="管理入口" className="flex flex-wrap gap-2">{tabs.map(t => <Button key={t} variant={tab === t ? "default" : "outline"} onClick={() => setTab(t)} aria-current={tab === t ? "page" : undefined}>{t}</Button>)}</nav></header><main>{tab === "概览" ? <Overview /> : tab === "原始档案" ? <ArchivePage openRelease={openRelease} /> : tab === "发行版" ? <ReleasesPage initialID={releaseID} /> : tab === "虚拟曲库" ? <VirtualMountPage /> : tab === "系统设置" ? <SystemDiagnostics /> : <StoragePage />}</main></div>;
}
createRoot(document.getElementById("root")!).render(<App />);
