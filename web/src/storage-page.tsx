import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Paged, Status, Table, useLoad } from "./common";

type Storage = { id: number; root_path: string; scan_state: string; last_scan_at: string | null };
type Scan = { id: number; storage_id: number; state: string; error: string | null; started_at: string; finished_at: string | null };
type ScanResult = { storage_id: number; scan_id: number; state: string; observed: number; unchanged: number; new_observations: number; skipped: number; parse_errors: number };
type ScanResponse = { ok: boolean; result: ScanResult };
type ScanTarget = { storageID?: number; path: string };
type ScanItem = ScanTarget & { state: "waiting" | "complete" | "failed" | "unknown"; result?: ScanResult; error?: string };
const maxScanRoots = 10;
export function StoragePage() {
  const storages = useLoad<Storage[]>("/storages");
  const [revision, setRevision] = useState(0);
  const [active, setActive] = useState<number | null>(null);
  const [abandoning, setAbandoning] = useState<number | null>(null);
  const [full, setFull] = useState(false);
  const [root, setRoot] = useState("");
  const [error, setError] = useState("");
  const [result, setResult] = useState<ScanResponse>();
  const [selectedRoots, setSelectedRoots] = useState<number[]>([]);
  const [newRoots, setNewRoots] = useState("");
  const [batch, setBatch] = useState<ScanItem[]>([]);
  const [batchActive, setBatchActive] = useState(false);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => { controller.current?.abort(); }, []);
  const refresh = () => { storages.reload(); setRevision(v => v + 1); };
  function requestScan(target: ScanTarget, allMetadata: boolean, signal: AbortSignal) {
    return api<ScanResponse>(target.storageID ? "/storages/" + target.storageID + "/scan" : "/storages/scan", "POST", target.storageID ? { full: allMetadata } : { path: target.path, authorized: true, full: allMetadata }, signal);
  }
  async function scanBatch() {
    if (controller.current || abandoning !== null || !storages.data) return;
    const registered: ScanTarget[] = [];
    for (const id of selectedRoots) {
      const storage = storages.data.find(v => v.id === id);
      if (!storage || storage.scan_state === "running") { setError("登记存储状态已变化，请刷新后重新选择。"); return; }
      registered.push({ storageID: id, path: storage.root_path });
    }
    const paths = newRoots.split(/\r?\n/).filter(v => v.trim() !== "");
    const targets: ScanTarget[] = [...registered, ...paths.map(path => ({ path }))];
    if (!targets.length || targets.length > maxScanRoots || new Set(targets.map(v => v.path)).size !== targets.length || paths.some(path => storages.data!.some(v => v.root_path === path))) {
      setError("明确选择1至10个不重复的根；已登记根请从列表选择。"); return;
    }
    if (!window.confirm("确认依次只读扫描以下 " + targets.length + " 个根（新增根均明确授权）？\n" + targets.map(v => v.path).join("\n") + "\n请确认原始文件已写入完成。")) return;
    const c = new AbortController();
    controller.current = c; setBatchActive(true); setError(""); setResult(undefined);
    const items: ScanItem[] = targets.map(v => ({ ...v, state: "waiting" }));
    setBatch(items.slice());
    try {
      for (let i = 0; i < targets.length && !c.signal.aborted; i++) {
        const target = targets[i];
        setActive(target.storageID ?? 0);
        items[i] = { ...target, state: "unknown" }; setBatch(items.slice());
        try {
          const out = await requestScan(target, full, c.signal);
          items[i] = { ...target, state: out.ok ? "complete" : "failed", result: out.result };
          setBatch(items.slice());
        } catch (e) {
          // 仅明确的 HTTP 拒绝可继续；断线/取消/服务错误停止，不自动重扫未知项。
          const rejected = e instanceof APIError && [400, 403, 404, 409, 413, 415].includes(e.status);
          items[i] = { ...target, state: rejected ? "failed" : "unknown", error: String(e) };
          setBatch(items.slice());
          if (!rejected || c.signal.aborted) break;
        }
      }
    } finally {
      // 已完成项从下一次选择移除；未知/失败保留，须核查持久任务后明确重试。
      const completed = new Set(items.filter(v => v.state === "complete").map(v => v.path));
      setSelectedRoots(old => old.filter(id => !registered.some(v => v.storageID === id && completed.has(v.path))));
      setNewRoots(old => old.split(/\r?\n/).filter(v => !completed.has(v)).join("\n"));
      controller.current = null; setActive(null); setBatchActive(false); refresh();
    }
  }
  async function scan(storage?: Storage) {
    if (controller.current || abandoning !== null || (!storage && !root.trim())) return;
    const message = storage ? "确认只读重新扫描登记存储 #" + storage.id + "？" : "确认授权登记并只读扫描以下目录及其子目录？\n" + root + "\n请确认这是已写入完成的原始档案范围。";
    if (!window.confirm(message)) return;
    const c = new AbortController();
    controller.current = c;
    setActive(storage?.id ?? 0); setResult(undefined); setError("");
    try {
      const out = await requestScan(storage ? { storageID: storage.id, path: storage.root_path } : { path: root }, full, c.signal);
      setResult(out);
      if (out.ok && !storage) setRoot("");
      if (!out.ok) setError("扫描未完成或被拒绝，请查看存储及任务记录，勿据此判定原件缺失。");
    } catch (e) {
      setError(c.signal.aborted ? "已请求取消；以持久任务最终状态为准，必要时终止遗留任务。" : String(e));
    } finally {
      controller.current = null; setActive(null); refresh();
    }
  }
  async function abandon(id: number) {
    if (controller.current || abandoning !== null || !window.confirm("确认终止任务 #" + id + "？已独立提交的观察保留，不判定缺失。")) return;
    setAbandoning(id); setError("");
    try { await api("/scans/" + id + "/abandon", "POST", {}); }
    catch (e) { setError(String(e)); }
    finally { setAbandoning(null); refresh(); }
  }
  return <div className="space-y-4">
    <Card title="存储状态">
      <Status error={storages.error || error} loading={!storages.data} />
      <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={full} disabled={active !== null || batchActive} onChange={e => setFull(e.target.checked)} />重新读取全部支持的元数据（不是完整哈希校验）</label>
      <form className="my-3 space-y-2" onSubmit={e => { e.preventDefault(); void scan(); }}><Field label="授权根绝对路径"><Input required value={root} disabled={active !== null || batchActive || abandoning !== null} onChange={e => setRoot(e.target.value)} /></Field><Button type="submit" disabled={!root.trim() || active !== null || batchActive || abandoning !== null}>授权登记并扫描</Button><p className="text-sm text-muted-foreground">仅输入明确授权的目录；路径按现有规则解析到实际目录，递归只读扫描，不自动发现磁盘、不自动归组。</p></form>
      {storages.data && <Table headers={["ID", "根目录", "扫描状态", "操作"]} rows={storages.data.map(v => [v.id, v.root_path, v.scan_state, <Button variant="outline" disabled={active !== null || batchActive || abandoning !== null || v.scan_state === "running"} onClick={() => void scan(v)}>重新扫描 #{v.id}</Button>])} />}
      <div className="flex flex-wrap gap-2"><Button variant="outline" onClick={refresh}>刷新状态及任务</Button>{active !== null && <Button variant="outline" onClick={() => controller.current?.abort()}>请求取消本次扫描</Button>}</div>
      {active !== null && <p role="status">正在请求{active === 0 ? "登记及扫描授权根" : "扫描存储 #" + active}；实际总量未知，不显示虚构百分比。离开页面将请求取消。</p>}
      {result && <p role="status">扫描{result.ok ? "完成" : "未完成"}：观察 {result.result.observed}，未变化 {result.result.unchanged}，新观察 {result.result.new_observations}，跳过 {result.result.skipped}，解析异常 {result.result.parse_errors}。解析异常不等于原音频损坏。</p>}
      <p className="text-sm text-muted-foreground">新增根须明确确认；已登记根可重试。换路径重绑仍使用既有本机 CLI；写入中或预分配文件可能无法可靠识别，避免对未完成下载执行最终校验。</p>
    </Card>
    <Card title="多根顺序扫描">
      <p className="text-sm text-muted-foreground">选择已登记根，或逐行填写明确授权的新绝对路径；每批最多10根。逐根使用原扫描入口，完成或明确失败后继续，结果未知时暂停；不自动发现目录。离开页面请求取消，以持久扫描任务为准。</p>
      {storages.data && <Table headers={["选择", "存储", "根目录", "状态"]} rows={storages.data.map(v => [<input type="checkbox" aria-label={"批量扫描存储 #" + v.id} checked={selectedRoots.includes(v.id)} disabled={batchActive || active !== null || v.scan_state === "running"} onChange={e => setSelectedRoots(old => e.target.checked ? [...old, v.id] : old.filter(id => id !== v.id))} />, v.id, v.root_path, v.scan_state])} />}
      <Field label="新增授权根（每行一个绝对路径）"><textarea className="w-full rounded-md border border-border p-2" rows={3} value={newRoots} disabled={batchActive || active !== null} onChange={e => setNewRoots(e.target.value)} /></Field>
      <div className="my-2 flex gap-2"><Button disabled={batchActive || active !== null || abandoning !== null || (!selectedRoots.length && !newRoots.trim())} onClick={() => void scanBatch()}>确认多根顺序扫描</Button>{batchActive && <Button variant="outline" onClick={() => controller.current?.abort()}>停止后续扫描</Button>}</div>
      {batch.length > 0 && <Table headers={["根目录", "结果", "任务 ID", "观察", "未变化", "新观察", "错误"]} rows={batch.map(v => [v.path, ({ waiting: "待执行", complete: "完成", failed: "未完成或拒绝", unknown: "结果未知" })[v.state], v.result?.scan_id ?? "—", v.result?.observed ?? "—", v.result?.unchanged ?? "—", v.result?.new_observations ?? "—", v.error ?? "—"])} />}
      <p className="text-sm text-muted-foreground">已完成根从下一次选择移除。重试前刷新存储及任务记录；明确选择未完成或需重扫的根。已提交观察不会回滚，不将未完成当缺失。页面结果不作为服务端任务凭据。</p>
    </Card>
    <Card title="扫描任务与错误">
      <Paged<Scan> key={revision} path="/scans" id={v => v.id} headers={["任务", "存储", "状态", "开始时间", "结束时间", "错误", "操作"]} cells={v => [v.id, v.storage_id, v.state, v.started_at, v.finished_at ?? "—", v.error ?? "", v.state === "running" ? <Button variant="outline" disabled={abandoning !== null || active !== null || batchActive} onClick={() => void abandon(v.id)}>终止任务 #{v.id}</Button> : "—"]} />
      <p className="text-sm text-muted-foreground">终止使用既有数据库写入栅栏，旧进程即使尚未退出也不能再提交观察。任务终止后可重试，已完成观察不回滚。不要将终止状态当成进程已经退出。</p>
    </Card>
  </div>;
}
