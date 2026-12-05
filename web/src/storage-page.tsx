import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Paged, Status, Table, useLoad } from "./common";

type Storage = { id: number; root_path: string; scan_state: string; last_scan_at: string | null };
type Scan = { id: number; storage_id: number; state: string; error: string | null; started_at: string; finished_at: string | null };
type ScanResult = { storage_id: number; scan_id: number; state: string; observed: number; unchanged: number; new_observations: number; skipped: number; parse_errors: number };
type ScanResponse = { ok: boolean; result: ScanResult };
export function StoragePage() {
  const storages = useLoad<Storage[]>("/storages");
  const [revision, setRevision] = useState(0);
  const [active, setActive] = useState<number | null>(null);
  const [abandoning, setAbandoning] = useState<number | null>(null);
  const [full, setFull] = useState(false);
  const [root, setRoot] = useState("");
  const [error, setError] = useState("");
  const [result, setResult] = useState<ScanResponse>();
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => { controller.current?.abort(); }, []);
  const refresh = () => { storages.reload(); setRevision(v => v + 1); };
  async function scan(storage?: Storage) {
    if (controller.current || abandoning !== null || (!storage && !root.trim())) return;
    const message = storage ? "确认只读重新扫描登记存储 #" + storage.id + "？" : "确认授权登记并只读扫描以下目录及其子目录？\n" + root + "\n请确认这是已写入完成的原始档案范围。";
    if (!window.confirm(message)) return;
    const c = new AbortController();
    controller.current = c;
    setActive(storage?.id ?? 0); setResult(undefined); setError("");
    try {
      const out = await api<ScanResponse>(storage ? "/storages/" + storage.id + "/scan" : "/storages/scan", "POST", storage ? { full } : { path: root, authorized: true, full }, c.signal);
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
    if (abandoning !== null || !window.confirm("确认终止任务 #" + id + "？已独立提交的观察保留，不判定缺失。")) return;
    setAbandoning(id); setError("");
    try { await api("/scans/" + id + "/abandon", "POST", {}); }
    catch (e) { setError(String(e)); }
    finally { setAbandoning(null); refresh(); }
  }
  return <div className="space-y-4">
    <Card title="存储状态">
      <Status error={storages.error || error} loading={!storages.data} />
      <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={full} disabled={active !== null} onChange={e => setFull(e.target.checked)} />重新读取全部支持的元数据（不是完整哈希校验）</label>
      <form className="my-3 space-y-2" onSubmit={e => { e.preventDefault(); void scan(); }}><Field label="授权根绝对路径"><Input required value={root} disabled={active !== null || abandoning !== null} onChange={e => setRoot(e.target.value)} /></Field><Button type="submit" disabled={!root.trim() || active !== null || abandoning !== null}>授权登记并扫描</Button><p className="text-sm text-muted-foreground">仅输入明确授权的目录；路径按现有规则解析到实际目录，递归只读扫描，不自动发现磁盘、不自动归组。</p></form>
      {storages.data && <Table headers={["ID", "根目录", "扫描状态", "操作"]} rows={storages.data.map(v => [v.id, v.root_path, v.scan_state, <Button variant="outline" disabled={active !== null || abandoning !== null || v.scan_state === "running"} onClick={() => void scan(v)}>重新扫描 #{v.id}</Button>])} />}
      <div className="flex flex-wrap gap-2"><Button variant="outline" onClick={refresh}>刷新状态及任务</Button>{active !== null && <Button variant="outline" onClick={() => controller.current?.abort()}>请求取消本次扫描</Button>}</div>
      {active !== null && <p role="status">正在请求{active === 0 ? "登记及扫描授权根" : "扫描存储 #" + active}；实际总量未知，不显示虚构百分比。离开页面将请求取消。</p>}
      {result && <p role="status">扫描{result.ok ? "完成" : "未完成"}：观察 {result.result.observed}，未变化 {result.result.unchanged}，新观察 {result.result.new_observations}，跳过 {result.result.skipped}，解析异常 {result.result.parse_errors}。解析异常不等于原音频损坏。</p>}
      <p className="text-sm text-muted-foreground">新增根须明确确认；已登记根可重试。换路径重绑仍使用既有本机 CLI；写入中或预分配文件可能无法可靠识别，避免对未完成下载执行最终校验。</p>
    </Card>
    <Card title="扫描任务与错误">
      <Paged<Scan> key={revision} path="/scans" id={v => v.id} headers={["任务", "存储", "状态", "开始时间", "结束时间", "错误", "操作"]} cells={v => [v.id, v.storage_id, v.state, v.started_at, v.finished_at ?? "—", v.error ?? "", v.state === "running" ? <Button variant="outline" disabled={abandoning !== null} onClick={() => void abandon(v.id)}>终止任务 #{v.id}</Button> : "—"]} />
      <p className="text-sm text-muted-foreground">终止使用既有数据库写入栅栏，旧进程即使尚未退出也不能再提交观察。任务终止后可重试，已完成观察不回滚。不要将终止状态当成进程已经退出。</p>
    </Card>
  </div>;
}
