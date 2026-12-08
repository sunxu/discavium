import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { FileEntry } from "./api";
import { Button, Card } from "./ui";
import { Paged, Status, Table } from "./common";
import { CopyConfirmationPanel } from "./copy-confirmation";
import type { CopyComparison } from "./copy-confirmation";

type Availability = { location_id: number; version_id: number; storage_state: string; observation_state: string; parse_state: string; current_check: string; check_reason: string; checked_at: string };
const availabilityStates: Record<string,string> = {openable_unverified:"可打开（未校验内容）",missing_at_check:"完整扫描后确认路径缺失",access_error:"访问权限异常",scan_in_progress:"扫描执行中，未检查",storage_not_ready:"存储扫描未就绪",needs_rescan:"需重新核查"};
const availabilityReasons: Record<string,string> = {matching_observation:"基础观察一致",file_missing_confirmed:"同一授权根内，经完整扫描及现场检查确认路径缺失",root_path_not_visible:"授权根路径当前不可见；不代表设备已离线或文件已丢失",root_identity_conflict:"授权根身份观察不一致；拒绝继承旧根身份",root_identity_unknown:"无法确认授权根身份",root_access_error:"授权根访问权限异常",root_unverified:"授权根无法核实",file_path_not_visible:"文件路径当前不可见；尚不能确认丢失",file_access_error:"文件访问权限异常",file_unverified:"文件无法核实",file_observation_conflict:"文件身份、大小或时间等观察发生变化",file_still_present:"旧路径仍存在",unsafe_registered_path:"登记根或相对路径不安全",unsafe_management_boundary:"管理目录边界异常",root_changed_during_check:"检查期间根目录变化",unsafe_directory_chain:"目录链不安全",directory_identity_conflict:"目录设备或身份观察变化",not_regular_file:"目标不是普通文件",not_checked_running_scan:"扫描执行期间不作现场判断",storage_scan_incomplete:"存储扫描未完成",observation_not_current:"观察记录不足",check_unverified:"现场证据不足"};
type Evidence = { id: number; location_id: number; version_id: number; outcome: string; digest: string; byte_length: number; observed_at: string };
type CopyCandidate = Evidence & { relative_path: string; storage_id: number; same_observed_key: boolean };

const comparisonLabels: Record<string,string> = {equal_at_verification:"校验时字节一致",different:"校验时字节不同",unknown:"未知",same_observed_key:"身份观察相同",distinct_observed_keys:"身份观察不同",same_observed_device:"设备观察相同",distinct_observed_devices:"设备观察不同",not_verified:"未验证"};
type Item = { location_id: number; version_id: number; state: string; verification?: Evidence };
type Result = { items: Item[]; budget_bytes: number; charged_bytes: number };
const stateLabel = (state: string) => ({ baseline: "建立字节基准", match: "与基准一致", conflict: "内容冲突", stale_version: "登记版本已变化", budget_exceeded: "超出本批预算", cancelled: "已取消", not_attempted: "未执行", not_verified: "未取得校验证据" } as Record<string, string>)[state] ?? state;

export type FileReviewFilter = "" | "no_baseline" | "observation_attention";
export function VerificationPanel({ initialReview = "" }: { initialReview?: FileReviewFilter }) {
  const [filter, setFilter] = useState<FileReviewFilter>(initialReview);
  const [selected, setSelected] = useState<FileEntry[]>([]);
  const [result, setResult] = useState<Result | null>(null);
  const [history, setHistory] = useState<FileEntry | null>(null);
  const [revision, setRevision] = useState(0);
  const [copyEvidence, setCopyEvidence] = useState<Evidence[]>([]);
  const [candidateAnchor, setCandidateAnchor] = useState<number | null>(null);
  const [comparison, setComparison] = useState<CopyComparison | null>(null);
  const [comparing, setComparing] = useState(false);
  const [comparisonError, setComparisonError] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef<AbortController | null>(null);
  const availabilityRequest = useRef<AbortController | null>(null);
  const [checkedFile, setCheckedFile] = useState<FileEntry | null>(null);
  const [availability, setAvailability] = useState<Availability | null>(null);
  const [availabilityError, setAvailabilityError] = useState("");
  const [checking, setChecking] = useState(false);
  useEffect(() => () => { running.current?.abort(); availabilityRequest.current?.abort(); }, []);
  async function checkFile(file: FileEntry) {
    if (running.current || availabilityRequest.current) return;
    const controller = new AbortController();
    availabilityRequest.current = controller;
    setCheckedFile(file); setChecking(true); setAvailability(null); setAvailabilityError("");
    try {
      const value = await api<Availability>("/files/" + file.location_id + "/availability", "GET", undefined, controller.signal);
      if (value.location_id !== file.location_id || value.version_id !== file.version_id) throw new Error("登记版本已变化，请刷新登记文件后重新选择；未采用本次结果");
      if (!controller.signal.aborted) setAvailability(value);
    } catch (e) {
      if (!controller.signal.aborted) setAvailabilityError(String(e));
    } finally {
      if (availabilityRequest.current === controller) availabilityRequest.current = null;
      if (!controller.signal.aborted) setChecking(false);
    }
  }
  function choose(file: FileEntry) {
    setSelected(old => old.some(v => v.location_id === file.location_id) ? old.filter(v => v.location_id !== file.location_id) : old.length < 32 ? [...old, file] : old);
  }
  function selectEvidence(v: Evidence) {
    setCandidateAnchor(null); setComparison(null); setComparisonError("");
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
    if (running.current || availabilityRequest.current || selected.length === 0) return;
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
    <div className="my-2 flex flex-wrap items-center gap-2"><span>已选 {selected.length}/32</span><Button disabled={busy || checking || !selected.length} onClick={() => void verify()}>确认校验所选文件</Button><Button variant="outline" disabled={busy || !selected.length} onClick={() => setSelected([])}>清除校验选择</Button>{busy && <Button variant="outline" onClick={() => running.current?.abort()}>请求取消校验</Button>}</div>
    <Status error={error} loading={busy} />
    {selected.length > 0 && <details><summary>已选固定版本</summary><Table headers={["路径", "版本", "操作"]} rows={selected.map(v => [v.relative_path, v.version_id, <Button variant="outline" disabled={busy} onClick={() => choose(v)}>移除</Button>])} /></details>}
    {result && <><p role="status">本次校验取得 {result.items.filter(v => v.verification).length}/{result.items.length} 项字节证据；保守预算占用 {result.charged_bytes} / {result.budget_bytes} 字节（不代表实际磁盘读量）。</p><Table headers={["路径", "固定版本", "结果", "证据"]} rows={result.items.map(v => [selected.find(f => f.location_id === v.location_id)?.relative_path ?? "位置 #" + v.location_id, v.version_id, stateLabel(v.state), v.verification?.id ?? "—"])} /></>}
    <div className="my-2 flex flex-wrap gap-2">
      {([["", "全部登记文件"], ["no_baseline", "待建立字节基准"], ["observation_attention", "登记观察需复查"]] as const).map(([value, title]) => <Button key={value} type="button" variant={filter === value ? "default" : "outline"} aria-pressed={filter === value} onClick={() => setFilter(value)}>{title}</Button>)}
    </div>
    {filter && <p className="text-sm text-muted-foreground">{filter === "no_baseline" ? "当前活动登记尚无字节基准（已确认移动引用的实际基准也计入）；不表示文件损坏。已有基准不保证当前健康。" : "当前登记观察或扫描状态需复查；不代表设备已离线、文件丢失或内容损坏。须按需现场检查。" } 查询不读取原件、不执行校验；切换筛选保留已明确选择的固定版本。</p>}
    <Paged<FileEntry> key={revision + ":" + filter} path={filter ? "/files/review?state=" + filter : "/files"} id={v => v.location_id} headers={["路径", "类型", "字节", "观察", "选择", "历史", "现场检查"]} cells={v => [v.relative_path, v.format || "其他", v.size, v.observation_state, <input type="checkbox" aria-label={"校验位置 #" + v.location_id} checked={selected.some(f => f.location_id === v.location_id)} disabled={busy || (selected.length >= 32 && !selected.some(f => f.location_id === v.location_id))} onChange={() => choose(v)} />, <Button variant="outline" onClick={() => setHistory(v)}>查看校验历史 #{v.location_id}</Button>, <Button variant="outline" disabled={busy || checking} onClick={() => void checkFile(v)}>现场检查 #{v.location_id}</Button>]} />
  </Card>{checkedFile && <Card title="文件现场检查">
    <p>{checkedFile.relative_path} · 固定登记版本 {checkedFile.version_id}</p>
    <Status error={availabilityError} loading={checking} />
    {availability && <div role="status" className="space-y-1"><p>检查结果：{availabilityStates[availability.current_check] ?? "未知状态"}</p><p>证据：{availabilityReasons[availability.check_reason] ?? "未知检查原因"}</p><p>观察时间：{availability.checked_at}；历史扫描状态：{availability.storage_state}；登记观察：{availability.observation_state}</p><details><summary>技术证据</summary><p>位置 {availability.location_id}；版本 {availability.version_id}；{availability.current_check} / {availability.check_reason}</p></details></div>}
    <p className="text-sm text-muted-foreground">仅表示本次现场观察，不是全文件 SHA-256 校验，不确认收藏丢失、独立故障域或可播放性。</p>
    <div className="flex gap-2"><Button variant="outline" disabled={busy || checking} onClick={() => void checkFile(checkedFile)}>重新检查此登记版本</Button><Button variant="outline" disabled={checking} onClick={() => {setCheckedFile(null);setAvailability(null);setAvailabilityError("");}}>关闭现场检查</Button></div>
  </Card>}<Card title="副本证据对照"><p>从不同位置的校验历史明确选择两条证据。历史字节一致不证明当前健康或独立故障域；对照本身不读取原件、不保存关系。</p><Table headers={["位置","证据","时间","操作"]} rows={copyEvidence.map(v => [v.location_id,v.id,v.observed_at,<Button variant="outline" disabled={comparing} onClick={() => selectEvidence(v)}>移除证据 #{v.id}</Button>])}/><div className="flex flex-wrap gap-2"><Button variant="outline" disabled={busy || comparing || copyEvidence.length !== 1 || copyEvidence[0]?.outcome === "conflict"} onClick={() => setCandidateAnchor(copyEvidence[0].id)}>查找同字节候选</Button><Button disabled={comparing || copyEvidence.length !== 2} onClick={() => void compare()}>对照所选校验证据</Button></div>{candidateAnchor !== null && copyEvidence.length === 1 && <div className="space-y-2"><p>仅查询当前登记仍匹配的同字节校验证据；未校验、陈旧或冲突记录不在此结果中。相同身份观察不能证明独立副本；仍需明确选择并对照。</p><Paged<CopyCandidate> key={candidateAnchor + ":" + revision} path={"/files/copy-candidates?verification_id=" + candidateAnchor} id={v => v.location_id} headers={["登记路径","存储","校验时间","身份观察","选择"]} cells={v => [v.relative_path,v.storage_id,v.observed_at,v.same_observed_key ? "相同（不确认独立副本）" : "不同（故障域未知）",<Button variant="outline" disabled={busy || comparing} onClick={() => selectEvidence(v)}>选择候选证据 #{v.id}</Button>]}/><Button variant="outline" onClick={() => setCandidateAnchor(null)}>关闭候选查询</Button></div>}<Status error={comparisonError} loading={comparing}/>{comparison && <div role="status" className="space-y-1"><p>{comparisonLabels[comparison.bytes] ?? comparison.bytes}</p><p>{comparisonLabels[comparison.identity_observation] ?? comparison.identity_observation}；{comparisonLabels[comparison.device_observation] ?? comparison.device_observation}</p><p>左侧登记：{comparison.left.current_registration ? "仍匹配" : "已失效或未知"}；右侧登记：{comparison.right.current_registration ? "仍匹配" : "已失效或未知"}</p><p>独立故障域：{comparisonLabels[comparison.independent_fault_domain] ?? comparison.independent_fault_domain}；当前健康：{comparisonLabels[comparison.current_health] ?? comparison.current_health}</p></div>}<CopyConfirmationPanel comparison={comparison}/></Card>{history && <Card title="文件校验历史"><p>{history.relative_path}；历史证据不代表当前版本健康。</p><Button variant="outline" onClick={() => setHistory(null)}>关闭校验历史</Button><Paged<Evidence> key={history.location_id + ":" + revision} path={"/files/" + history.location_id + "/verifications"} id={v => v.id} headers={["版本", "校验结果", "时间", "字节", "SHA-256","对照选择"]} cells={v => [v.version_id, stateLabel(v.outcome), v.observed_at, v.byte_length, <span className="break-all">{v.digest}</span>,<Button variant="outline" disabled={comparing || (!copyEvidence.some(x=>x.id===v.id) && (copyEvidence.length>=2 || copyEvidence.some(x=>x.location_id===v.location_id)))} onClick={()=>selectEvidence(v)}>{copyEvidence.some(x=>x.id===v.id)?"移除证据 #":"选择证据 #"}{v.id}</Button>]} /></Card>}</div>;
}
