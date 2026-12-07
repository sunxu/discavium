import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { FileEntry } from "./api";
import { Button, Card } from "./ui";
import { Paged, Status, Table } from "./common";

type Evidence = { id: number; location_id: number; version_id: number; outcome: string; digest: string; byte_length: number; observed_at: string };
type CopyObservation = Evidence & { binding_id: number; original_file_id: number; storage_id: number; scan_id: number; current_registration: boolean };
type CopyComparison = { left: CopyObservation; right: CopyObservation; bytes: string; identity_observation: string; device_observation: string; independent_fault_domain: string; current_health: string };
const comparisonLabels: Record<string,string> = {equal_at_verification:"校验时字节一致",different:"校验时字节不同",unknown:"未知",same_observed_key:"身份观察相同",distinct_observed_keys:"身份观察不同",same_observed_device:"设备观察相同",distinct_observed_devices:"设备观察不同",not_verified:"未验证"};
type Item = { location_id: number; version_id: number; state: string; verification?: Evidence };
type Result = { items: Item[]; budget_bytes: number; charged_bytes: number };
const stateLabel = (state: string) => ({ baseline: "建立字节基准", match: "与基准一致", conflict: "内容冲突", stale_version: "登记版本已变化", budget_exceeded: "超出本批预算", cancelled: "已取消", not_attempted: "未执行", not_verified: "未取得校验证据" } as Record<string, string>)[state] ?? state;

export function VerificationPanel() {
  const [selected, setSelected] = useState<FileEntry[]>([]);
  const [result, setResult] = useState<Result | null>(null);
  const [history, setHistory] = useState<FileEntry | null>(null);
  const [revision, setRevision] = useState(0);
  const [copyEvidence, setCopyEvidence] = useState<Evidence[]>([]);
  const [comparison, setComparison] = useState<CopyComparison | null>(null);
  const [comparing, setComparing] = useState(false);
  const [comparisonError, setComparisonError] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef<AbortController | null>(null);
  useEffect(() => () => running.current?.abort(), []);
  function choose(file: FileEntry) {
    setSelected(old => old.some(v => v.location_id === file.location_id) ? old.filter(v => v.location_id !== file.location_id) : old.length < 32 ? [...old, file] : old);
  }
  function selectEvidence(v: Evidence) {
    setComparison(null); setComparisonError("");
    setCopyEvidence(old => old.some(x => x.id === v.id) ? old.filter(x => x.id !== v.id) : old.length < 2 && !old.some(x => x.location_id === v.location_id) ? [...old,v] : old);
  }
  async function compare() {
    if (copyEvidence.length !== 2 || comparing) return;
    setComparing(true); setComparison(null); setComparisonError("");
    try {
      const value = await api<CopyComparison>("/files/copy-comparison?left=" + copyEvidence[0].id + "&right=" + copyEvidence[1].id);
      if (value.left.id !== copyEvidence[0].id || value.right.id !== copyEvidence[1].id) throw new Error("校验证据不匹配");
      setComparison(value);
    } catch(e) {setComparisonError(String(e));}
    finally {setComparing(false);}
  }
  async function verify() {
    if (running.current || selected.length === 0) return;
    if (!window.confirm("确认对所选 " + selected.length + " 个固定登记版本读取 SHA-256？请确认原件已写入完成；不修改原件。")) return;
    const controller = new AbortController();
    const targets = selected.map(v => ({ location_id: v.location_id, version_id: v.version_id }));
    running.current = controller;
    setBusy(true); setError(""); setResult(null);
    try {
      setResult(await api<Result>("/files/verify-batch", "POST", { targets }, controller.signal));
    } catch (e) {
      setError(String(e) + "；结果可能已部分提交，请核查各文件校验历史后再选择重试。");
    } finally {
      running.current = null;
      setBusy(false); setRevision(v => v + 1);
    }
  }
  return <div className="space-y-4"><Card title="登记文件">
    <p className="text-sm text-muted-foreground">明确选择登记版本进行只读校验；首次 SHA-256 仅建立此次读取的字节基准，不证明原抓或独立副本。每批最多 32 项、4 GiB 保守读取预算，依次执行；超限可拆批，单个大文件仍可使用既有本机校验命令。</p>
    <div className="my-2 flex flex-wrap items-center gap-2"><span>已选 {selected.length}/32</span><Button disabled={busy || !selected.length} onClick={() => void verify()}>确认校验所选文件</Button><Button variant="outline" disabled={busy || !selected.length} onClick={() => setSelected([])}>清除校验选择</Button>{busy && <Button variant="outline" onClick={() => running.current?.abort()}>请求取消校验</Button>}</div>
    <Status error={error} loading={busy} />
    {selected.length > 0 && <details><summary>已选固定版本</summary><Table headers={["路径", "版本", "操作"]} rows={selected.map(v => [v.relative_path, v.version_id, <Button variant="outline" disabled={busy} onClick={() => choose(v)}>移除</Button>])} /></details>}
    {result && <><p role="status">本次校验取得 {result.items.filter(v => v.verification).length}/{result.items.length} 项字节证据；保守预算占用 {result.charged_bytes} / {result.budget_bytes} 字节（不代表实际磁盘读量）。</p><Table headers={["路径", "固定版本", "结果", "证据"]} rows={result.items.map(v => [selected.find(f => f.location_id === v.location_id)?.relative_path ?? "位置 #" + v.location_id, v.version_id, stateLabel(v.state), v.verification?.id ?? "—"])} /></>}
    <Paged<FileEntry> key={revision} path="/files" id={v => v.location_id} headers={["路径", "类型", "字节", "观察", "选择", "历史"]} cells={v => [v.relative_path, v.format || "其他", v.size, v.observation_state, <input type="checkbox" aria-label={"校验位置 #" + v.location_id} checked={selected.some(f => f.location_id === v.location_id)} disabled={busy || (selected.length >= 32 && !selected.some(f => f.location_id === v.location_id))} onChange={() => choose(v)} />, <Button variant="outline" onClick={() => setHistory(v)}>查看校验历史 #{v.location_id}</Button>]} />
  </Card><Card title="副本证据对照"><p>从不同位置的校验历史明确选择两条证据。历史字节一致不证明当前健康或独立故障域；本操作不读取原件、不保存副本关系。</p><Table headers={["位置","证据","时间","操作"]} rows={copyEvidence.map(v => [v.location_id,v.id,v.observed_at,<Button variant="outline" disabled={comparing} onClick={() => selectEvidence(v)}>移除证据 #{v.id}</Button>])}/><Button disabled={comparing || copyEvidence.length !== 2} onClick={() => void compare()}>对照所选校验证据</Button><Status error={comparisonError} loading={comparing}/>{comparison && <div role="status" className="space-y-1"><p>{comparisonLabels[comparison.bytes] ?? comparison.bytes}</p><p>{comparisonLabels[comparison.identity_observation] ?? comparison.identity_observation}；{comparisonLabels[comparison.device_observation] ?? comparison.device_observation}</p><p>左侧登记：{comparison.left.current_registration ? "仍匹配" : "已失效或未知"}；右侧登记：{comparison.right.current_registration ? "仍匹配" : "已失效或未知"}</p><p>独立故障域：{comparisonLabels[comparison.independent_fault_domain] ?? comparison.independent_fault_domain}；当前健康：{comparisonLabels[comparison.current_health] ?? comparison.current_health}</p></div>}</Card>{history && <Card title="文件校验历史"><p>{history.relative_path}；历史证据不代表当前版本健康。</p><Button variant="outline" onClick={() => setHistory(null)}>关闭校验历史</Button><Paged<Evidence> key={history.location_id + ":" + revision} path={"/files/" + history.location_id + "/verifications"} id={v => v.id} headers={["版本", "校验结果", "时间", "字节", "SHA-256","对照选择"]} cells={v => [v.version_id, stateLabel(v.outcome), v.observed_at, v.byte_length, <span className="break-all">{v.digest}</span>,<Button variant="outline" disabled={comparing || (!copyEvidence.some(x=>x.id===v.id) && (copyEvidence.length>=2 || copyEvidence.some(x=>x.location_id===v.location_id)))} onClick={()=>selectEvidence(v)}>{copyEvidence.some(x=>x.id===v.id)?"移除证据 #":"选择证据 #"}{v.id}</Button>]} /></Card>}</div>;
}
