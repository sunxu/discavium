import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { Release } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Paged, Status, useLoad } from "./common";

type VirtualFile = { path: string; track_id: number; size: number; cursor_id?: number; htoa_confirmation_id?: number };
type Issue = { track_id: number; reason: string; current?: { release_title: string; disc_number: number | null; disc_raw_number: string | null; track_number: number | null; track_raw_number: string | null; track_title: string | null } };
type MountStatus = { state: string; path: string; release_count: number; release_limit: number; published_snapshot: string; pending: boolean; check_needed: boolean; closing: boolean; active: number; last_error?: string; file_count: number; issue_count: number };
type Preview = { snapshot_id: string; stats: { ready: number; unavailable: number; reused: number; recomputed: number } };
type Preparation = { releases: number; tracks: number; current_releases: number; current_tracks: number; prepared_this_step: number };
const endpoint = "/virtual-mount";
const states: Record<string, string> = { idle: "未挂载", mounted: "已挂载", unmounted: "待重试（路径已保留）", uncertain: "挂载状态未确认" };
const reasons: Record<string, string> = { missing_asset_link: "缺少有效音频关联：在发行版确认档案归属和固定音频来源", source_location_unavailable: "固定版本无当前可用登记位置：检查存储状态并重新扫描", unsupported_source_range: "固定来源格式或采样范围暂不支持：核查来源格式及 CUE 区间，不自动更换音源", source_site_unavailable: "现场文件无法安全打开：检查磁盘、文件身份及权限", source_unavailable: "来源不可用：核查固定版本及登记位置，不据此判断文件丢失", source_ambiguous: "存在多个来源：审核固定音频关系，不自动选择", source_conflict: "来源冲突：核查登记版本、关联与校验证据", unsupported_flac_layout: "不支持的 FLAC 结构：查看原始格式及技术证据，保持原件不变" };

function Contents({ base }: { base: string }) {
  return <><h3 className="mt-3 font-medium">可用虚拟文件</h3><Paged<VirtualFile> path={base + "/files"} id={v => v.cursor_id ?? v.track_id} headers={["曲目 ID / 派生来源", "虚拟路径", "字节数"]} cells={v => [v.htoa_confirmation_id ? `HTOA（确认 ${v.htoa_confirmation_id}）` : v.track_id, v.path, v.size]} /><h3 className="mt-3 font-medium">未输出曲目</h3><p className="text-sm text-muted-foreground">原因来自对应快照；发行、碟片、曲目名称为当前登记资料，可能与冻结时不同。无法查到的资料显示未知。</p><Paged<Issue> path={base + "/issues"} id={v => v.track_id} headers={["发行版", "碟片", "轨号", "曲目", "原因"]} cells={v => [v.current?.release_title ?? "未知", v.current?.disc_raw_number ?? v.current?.disc_number ?? "未知", v.current?.track_raw_number ?? v.current?.track_number ?? "未知", v.current?.track_title ?? "未知", <div>{reasons[v.reason] ?? "未知原因；请核查固定来源证据"}<details className="text-sm text-muted-foreground"><summary>技术证据</summary>曲目 ID：{v.track_id}；原因：{v.reason}</details></div>]} /></>;
}

export function VirtualMountPage() {
  const result = useLoad<MountStatus>(endpoint);
  const state = result.data;
  const [selected, setSelected] = useState<Set<number>>(() => new Set());
  const [path, setPath] = useState("");
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [preview, setPreview] = useState<Preview>();
  const [preparation, setPreparation] = useState<Preparation>();
  const prepareController = useRef<AbortController | null>(null);
  useEffect(() => () => prepareController.current?.abort(), []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const ready = !!state && state.state === "idle" && !state.closing;
  async function selectMatches() {
    if (busy || !state || !ready) return;
    setBusy(true); setError("");
    try {
      const ids = await api<number[]>(endpoint + "/selection?q=" + encodeURIComponent(search));
      if (ids.length > state.release_limit || ids.some(id => !Number.isSafeInteger(id) || id <= 0) || new Set(ids).size !== ids.length) throw new Error("选择范围或 ID 无效");
      setSelected(new Set(ids)); setPreview(undefined); setPreparation(undefined);
    } catch (e) { setError(String(e)); }
    finally { setBusy(false); }
  }
  async function prepare(advance: boolean) {
    if (busy || !selected.size || !ready) return;
    const controller = new AbortController();
    prepareController.current = controller;
    const body = { release_ids: Array.from(selected) };
    setBusy(true); setError(""); setPreview(undefined);
    try {
      let progress = await api<Preparation>(endpoint + "/preparation", "POST", body, controller.signal);
      setPreparation(progress);
      while (advance && !controller.signal.aborted && progress.current_releases < progress.releases) {
        const next = await api<Preparation>(endpoint + "/prepare", "POST", body, controller.signal);
        setPreparation(next);
        if (next.prepared_this_step === 0 || next.current_releases <= progress.current_releases) {
          setError("准备进度未增加，可能存在并发修改；请核查后继续。");
          break;
        }
        progress = next;
      }
    } catch (e) {
      setError(controller.signal.aborted ? "已请求停止；已提交批次保留，请读取进度后继续。" : String(e) + "；已提交批次保留，请读取进度后继续。");
    } finally { prepareController.current = null; setBusy(false); result.reload(); }
  }
  async function act(action: string, body: unknown = {}) {
    if (busy) return;
    setBusy(true); setError("");
    try {
      if (action === "preview") setPreview(await api<Preview>(endpoint + "/preview", "POST", body));
      else { await api(endpoint + "/" + action, "POST", body); setPreview(undefined); }
    } catch (e) {
      setPreview(undefined);
      setError(String(e) + "；请先核查实际挂载状态，不自动重试。");
    }
    finally { setBusy(false); result.reload(); }
  }
  return <div className="space-y-4">
    <Card title="虚拟曲库挂载"><Status error={error || result.error} loading={!state || busy} />
      {state && <div className="space-y-2"><p>状态：{states[state.state] ?? state.state}；活跃句柄及操作：{state.active}</p>{state.closing && <p>服务正在等待安全卸载。</p>}
        <p>挂载点：{state.path || "—"}</p><p>已选发行版：{state.release_count} 个</p>
        <p className="break-all">已发布快照：{state.published_snapshot || "—"}</p>
        {state.state !== "idle" && <p>{state.check_needed ? "管理资料已操作，需检查是否待刷新" : state.pending ? "待刷新" : "上次检查无待刷新；外部变化须主动检查"}</p>}
        {state.last_error && <p role="alert">{state.last_error}</p>}
        <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={busy} onClick={result.reload}>读取状态</Button><Button disabled={busy || state.closing || state.state !== "mounted"} onClick={() => act("check")}>检查待刷新</Button><Button disabled={busy || state.closing || !["mounted", "unmounted"].includes(state.state)} onClick={() => act("refresh")}>安全重挂载 / 重试</Button><Button variant="outline" disabled={busy || state.state === "idle"} onClick={() => act("unmount")}>正常卸载</Button></div>
      </div>}
    </Card>
    {ready && <Card title="明确选择挂载范围"><p className="text-sm text-muted-foreground">仅输出具有已确认固定音频来源的曲目。Linux/macOS 使用已存在的空绝对目录；Windows 使用不存在的目录路径。不可与原件根或管理目录重叠。</p>
      <form className="my-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); if (!busy) setSearch(query.trim()); }}><Field label="搜索挂载发行版"><Input value={query} disabled={busy} onChange={e => setQuery(e.target.value)} /></Field><Button type="submit" disabled={busy}>搜索</Button></form>
      <div className="my-2 flex flex-wrap gap-2"><Button variant="outline" disabled={busy} onClick={selectMatches}>以全部搜索结果替换选择</Button><Button variant="outline" disabled={busy || !selected.size} onClick={() => { setSelected(new Set()); setPreview(undefined); setPreparation(undefined); }}>清空选择</Button></div>
      <p className="text-sm text-muted-foreground">批量选择按当前已提交的搜索条件固定 ID；空搜索匹配全部发行版。超限则保留原选择，不自动挂载。</p>
      <Paged<Release> key={search} path={"/releases?q=" + encodeURIComponent(search)} id={v => v.id} headers={["选择", "ID", "发行版", "版本", "日期", "厂牌", "目录号"]} cells={v => [<input aria-label={"选择挂载发行版 #" + v.id} type="checkbox" checked={selected.has(v.id)} disabled={busy || !Number.isSafeInteger(v.id) || v.id <= 0 || (!selected.has(v.id) && selected.size >= state.release_limit)} onChange={e => { const checked = e.target.checked; setSelected(ids => { const next = new Set(ids); if (checked && next.size < state.release_limit) next.add(v.id); else if (!checked) next.delete(v.id); return next; }); setPreview(undefined); setPreparation(undefined); }} />, v.id, v.title, v.edition ?? "—", v.release_date ?? "—", v.label ?? "—", v.catalog_number ?? "—"]} />
      <p className="my-2">已选 {selected.size}/{state.release_limit} 个发行版</p><Field label="挂载绝对路径"><Input value={path} disabled={busy} onChange={e => setPath(e.target.value)} /></Field>
      <p className="my-2 text-sm text-muted-foreground">大型曲库建议先准备投影；准备可停止和继续，已完成批次保留。当前代际投影数量包含不可用原因，不代表现场可读。挂载时仍检查来源与完整性。</p>
      {preparation && <p role="status">当前投影 {preparation.current_releases}/{preparation.releases} 个发行版；{preparation.current_tracks}/{preparation.tracks} 首正式曲目</p>}
      <div className="mt-3 flex flex-wrap gap-2"><Button variant="outline" disabled={busy || !selected.size} onClick={() => prepare(false)}>读取准备进度</Button><Button disabled={busy || !selected.size} onClick={() => prepare(true)}>准备 / 继续准备</Button><Button variant="outline" disabled={!busy || !prepareController.current} onClick={() => prepareController.current?.abort()}>停止准备</Button></div>
      <div className="mt-3 flex flex-wrap gap-2"><Button variant="outline" disabled={busy || !selected.size} onClick={() => act("preview", { release_ids: Array.from(selected) })}>预览虚拟文件</Button><Button disabled={busy || !selected.size || !path.trim()} onClick={() => act("mount", { path, release_ids: Array.from(selected) })}>确认只读挂载</Button></div>
    </Card>}
    {ready && preview && <Card title="候选虚拟文件（未发布）"><p>可用 {preview.stats.ready}；不可用 {preview.stats.unavailable}；复用属性 {preview.stats.reused}；重新计算 {preview.stats.recomputed}</p><Contents key={preview.snapshot_id} base={endpoint + "/previews/" + encodeURIComponent(preview.snapshot_id)} /></Card>}
    {state?.state === "mounted" && <Card title="当前已发布虚拟文件"><p>可用 {state.file_count}；不可用 {state.issue_count}</p><Contents key={state.published_snapshot} base={endpoint + "/published/" + encodeURIComponent(state.published_snapshot)} /></Card>}
  </div>;
}
