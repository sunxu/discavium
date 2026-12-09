import { reviewStorage, initializeRecoveryScope } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { api } from "./api";
import { confirmArchive, rejectedArchive, readArchiveBatch, useArchiveBatch } from "./archive-batch";
import type { ReviewedArchive, ReviewedUngroupedMatch, ReviewedNewRelease, ReviewedUngroupedMusicBrainz, ReviewedUngroupedCUE } from "./archive-batch";
import { cueTrackCount } from "./archive-batch";
import type { Archive, FileEntry, Release, TagField, TagNumber, CollectionSummary } from "./api";
import { Button, Card, Disclosure, Input } from "./ui";
import { Field, Paged, Status, Table, tagFieldLabel, useLoad } from "./common";
import { ReleaseOperations, IdentityManagement } from "./release-operations";
import { CollectionBrowse, CollectionHeader, CollectionTabs, CollectionEmpty, type CollectionDimension } from "./collection-browse";
import { TagReviewWorkflow } from "./tag-review";
import { CUEReview, readCUEPending } from "./cue-review";
import { UngroupedCUEPanel } from "./ungrouped-cue";
import { UngroupedCUEReview } from "./ungrouped-cue-review";
import { UngroupedLocalComparison } from "./ungrouped-local-comparison";
import { UngroupedNewRelease } from "./ungrouped-new-release";
import { UngroupedMusicBrainzReview } from "./ungrouped-musicbrainz";
import type { ArchiveSource } from "./archive-batch";
import { MusicBrainzQuery, MusicBrainzImportHistory } from "./musicbrainz-query";
import { MusicBrainzBindingPanel } from "./musicbrainz-binding";
import { MetadataPanel } from "./metadata-panel";
import { CoverPanel } from "./cover-panel";
import { ReleaseSummary } from "./release-summary";
import { NamedPicker } from "./named-picker";
import { BatchPanel } from "./batch-panel";
import { ReleaseBatchPanel } from "./release-batch-panel";
import { VirtualMountPage } from "./virtual-mount";
import { CollectionOverview, CollectionPanel, ReleaseCollectionPanel, sourceLabel, holdingLabel } from "./collection";
import { SystemDiagnostics } from "./system-diagnostics";
import { StoragePage } from "./storage-page";
import { VerificationPanel } from "./verification-panel";
import type { FileReviewFilter } from "./verification-panel";
import { ReviewRecovery } from "./review-recovery";
import { PendingEvidence } from "./pending-evidence";
import type { PendingCategory, PendingReleaseFilter } from "./pending-evidence";
import "./index.css";

function Overview({ initialPendingCategory, openArchive, openRelease, openPendingRelease, openUngrouped, openVerification, openStorage }: { initialPendingCategory?: PendingCategory; openPendingRelease: (id: number, filter: PendingReleaseFilter) => void; openStorage: () => void; openArchive: (id: number) => void; openRelease: (id: number) => void; openUngrouped: () => void; openVerification: (filter?: FileReviewFilter) => void }) {
  const health = useLoad<{ status: string }>("/health");
  const storages = useLoad<{ id: number }[]>("/storages?limit=1");
  return <div className="space-y-4"><Card title="管理服务"><Status error={health.error} loading={!health.data} />{health.data && <p>服务状态：{health.data.status}</p>}<p className="mt-3 text-sm text-muted-foreground">原始档案与发行资料独立管理。关联和标签录入必须由用户确认；登记观察不保证现场可播放。</p></Card>{storages.data?.length === 0 && <Card title="首次建档"><p className="mb-3 text-sm text-muted-foreground">当前尚未登记存储目录。请选择已有音乐目录并主动扫描；不会自动扫描或移动原件。</p><Button onClick={openStorage}>选择目录并主动扫描</Button></Card>}<ReviewRecovery openArchive={openArchive} openRelease={openRelease} openVerification={openVerification} /><PendingEvidence initialCategory={initialPendingCategory} openRelease={openPendingRelease} openUngrouped={openUngrouped} openVerification={openVerification} /><CollectionOverview /></div>;
}
type UngroupedEvidence = { file: FileEntry; fields: Record<string, TagField> | null; disc: TagNumber; track: TagNumber; duplicate_position: boolean; tag_state: string };
function evidenceField(field?: TagField) {
  return !field || field.state === "missing" ? "未知" : tagFieldLabel(field.state) + " " + JSON.stringify(field.values);
}
const archiveRequestKey = "discavium:ungrouped-confirm";
const maxReviewedArchiveMembers = 200;
type ArchiveCandidate = { name: string; storage_id: number; directory: string; members: FileEntry[]; reasons: string[] };
const candidateReasons: Record<string, string> = { directory_and_tags: "目录及标签建议", unresolved_metadata: "资料不足，需审核", tag_budget_requires_review: "标签超出预览预算", position_unknown: "碟轨位置未知", duplicate_position: "重复碟轨位置", attachment_review: "附属资料需审核", attachment_unresolved: "附属资料归属不明", cue_review_required: "CUE 引用待核查", duplicate_identity: "登记身份重复", observation_requires_review: "观察异常", member_budget_requires_review: "成员超过审核预算", manual_members: "人工调整成员，需重新审核" };
type ImportDraft = { storage: string; dir: string; filter: string; chosen: FileEntry[]; excluded: FileEntry[]; candidates: ArchiveCandidate[] | null; name: string };
const importDraftKey = "discavium:import-draft";
let inMemoryImportDraft: ImportDraft | null = null;
function readImportDraft(): ImportDraft | null {
  if (readArchiveRequest() || readArchiveBatch()) return null;
  if (inMemoryImportDraft) return inMemoryImportDraft;
  try {
    const raw = reviewStorage.getItem(importDraftKey);
    if (!raw) return null;
    const draft = JSON.parse(raw) as ImportDraft;
    return Array.isArray(draft.chosen) && Array.isArray(draft.excluded) ? draft : null;
  } catch { return null; }
}
function saveImportDraft(draft: ImportDraft | null) {
  inMemoryImportDraft = draft;
  try {
    if (!draft) reviewStorage.removeItem(importDraftKey);
    else {
      const text = JSON.stringify(draft);
      if (new TextEncoder().encode(text).length > 2 * 1024 * 1024) throw new Error("草稿超过保存预算");
      reviewStorage.setItem(importDraftKey, text);
    }
    return true;
  } catch {
    // 不能保留过时的磁盘草稿；当前页面导航仍由内存副本保护。
    try { reviewStorage.removeItem(importDraftKey); } catch { /* 保留界面错误提示 */ }
    return false;
  }
}
function readArchiveRequest(): ReviewedArchive | null {
  try { const raw = reviewStorage.getItem(archiveRequestKey); return raw ? JSON.parse(raw) as ReviewedArchive : null; } catch { return null; }
}
function ImportSteps({current}:{current:0|1|2|3}) {
  return <ol aria-label="导入步骤" className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-4">{["选择范围","集中审核","确认导入","查看结果"].map((label,i)=><li key={label} aria-current={current===i?"step":undefined} className={current===i?"rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground":"rounded-md border border-border px-3 py-2 text-sm text-muted-foreground"}>{i+1}. {label}</li>)}</ol>;
}
function UngroupedPreview({ onConfirmed, onBatchChanged, importMode = false, openStorage, openArchive, openPending, openCollection }: { onConfirmed: (id: number) => void; onBatchChanged: () => void; importMode?: boolean; openStorage?: () => void; openArchive?: (id:number)=>void; openPending?:()=>void; openCollection?:()=>void }) {
  const storages = useLoad<{ id: number; root_path: string }[]>("/storages");
  const [restored] = useState(readImportDraft);
  const [storage, setStorage] = useState(restored?.storage ?? "");
  const [dir, setDir] = useState(restored?.dir ?? ".");
  const [filter, setFilter] = useState(restored?.filter ?? "");
  const [chosen, setChosen] = useState<Map<number, FileEntry>>(() => new Map(restored?.chosen.map(v => [v.original_file_id, v])));
  const [candidates, setCandidates] = useState<ArchiveCandidate[] | null>(restored?.candidates ?? null);
  const [candidateQuery, setCandidateQuery] = useState("");
  const [confirmation,setConfirmation]=useState(false);
  const [viewedCandidate, setViewedCandidate] = useState<ArchiveCandidate>();
  const [reviewTab, setReviewTab] = useState<"basic" | "members" | "edition" | "tracks">("members");
  const [excluded, setExcluded] = useState<Map<number, FileEntry>>(() => new Map(restored?.excluded.map(v => [v.original_file_id, v])));
  const [evidence, setEvidence] = useState<UngroupedEvidence[]>();
  const [adoption,setAdoption]=useState<{evidence:UngroupedEvidence[];match:ReviewedUngroupedMatch}>();
  const [holding,setHolding]=useState("unknown");
  const [coverage,setCoverage]=useState("unknown");
  const adopted=adoption?.evidence===evidence?adoption?.match:undefined;
  const [editionMode,setEditionMode]=useState<{evidence:UngroupedEvidence[];mode:"new"|"musicbrainz"}>();
  const [newDraft,setNewDraft]=useState<{evidence:UngroupedEvidence[];draft:ReviewedNewRelease}>();
  const newMode=!!evidence&&editionMode?.evidence===evidence&&editionMode.mode==="new";
  const mbMode=!!evidence&&editionMode?.evidence===evidence&&editionMode.mode==="musicbrainz";
  const [mbDraft,setMBDraft]=useState<{evidence:UngroupedEvidence[];draft:ReviewedUngroupedMusicBrainz;label:string}>();
  const proposedMB=mbMode&&mbDraft?.evidence===evidence?mbDraft?.draft:undefined;
  const proposedNew=newMode&&newDraft?.evidence===evidence?newDraft?.draft:undefined;
  const [cueDraft,setCUEDraft]=useState<{evidence:UngroupedEvidence[];draft:ReviewedUngroupedCUE;label:string}>();
  const hasCUE=!!evidence?.some(v=>/\.cue$/i.test(v.file.relative_path));
  const proposedCUE=hasCUE&&cueDraft?.evidence===evidence?cueDraft?.draft:undefined;
  function changeEditionMode(mode:"existing"|"new"|"musicbrainz"){
    if(!evidence||locked)return;
    if((adopted||newMode||mbMode)&&!window.confirm("切换发行识别方式将放弃当前未提交的发行审核草案，是否继续？"))return;
    setAdoption(undefined);setNewDraft(undefined);setMBDraft(undefined);setEditionMode(mode==="existing"?undefined:{evidence,mode});setReviewTab("edition");
  }
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef(false);
  const [frozen, setFrozen] = useState<ReviewedArchive | null>(readArchiveRequest);
  const [archiveName, setArchiveName] = useState(restored?.name ?? "");
  const [draftSaveError, setDraftSaveError] = useState(false);
  const batch = useArchiveBatch(onBatchChanged, busy || chosen.size > 0);
  const locked = busy || !!frozen || batch.locked;
  useEffect(() => {
    if (frozen || batch.locked) { saveImportDraft(null); setDraftSaveError(false); return; }
    const draft = chosen.size || excluded.size || candidates?.some(v => v.reasons.includes("manual_members")) ? { storage, dir, filter, chosen: Array.from(chosen.values()), excluded: Array.from(excluded.values()), candidates, name: archiveName } : null;
    setDraftSaveError(!saveImportDraft(draft));
  }, [storage, dir, filter, chosen, excluded, candidates, archiveName, frozen, batch.locked]);
  useEffect(() => {
    if (!draftSaveError) return;
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = ""; };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [draftSaveError]);
  async function send(payload: ReviewedArchive) {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError("");
    const retrying = frozen !== null;
    let confirmed = false;
    try {
      // 先持久化本会话待确认请求，再发送；未知结果只重试原内容。
      reviewStorage.setItem(archiveRequestKey, JSON.stringify(payload));
      setFrozen(payload);
      const value = await confirmArchive(payload);
      confirmed = true;
      reviewStorage.removeItem(archiveRequestKey);
      saveImportDraft(null);
      setFrozen(null);
      onConfirmed(value.archive.id);
    } catch (e) {
      if (!retrying && !confirmed && rejectedArchive(e)) {
        reviewStorage.removeItem(archiveRequestKey);
        setFrozen(null); setEvidence(undefined);
      }
      setError(String(e));
    } finally { pending.current = false; setBusy(false); }
  }
  function confirm() {
    if (locked || batch.hasDrafts || !evidence?.length || !archiveName.trim()) return;
    if (!window.confirm("确认以当前审核的 " + evidence.length + " 个登记文件创建独立档案？不修改原件、不关联发行版。")) return;
    void send({ request_key: crypto.randomUUID(), name: archiveName, sources: evidence.map(({ file: v }) => ({ location_id: v.location_id, original_file_id: v.original_file_id, version_id: v.version_id })) });
  }
  function stageArchive(continueToConfirm = false, resourceOnly=false) {
    if (locked || batch.full || !evidence?.length || !archiveName.trim()) return;
    const payload:ReviewedArchive = { request_key: crypto.randomUUID(), name: archiveName, sources: evidence.map(({ file: v }) => ({ location_id: v.location_id, original_file_id: v.original_file_id, version_id: v.version_id })), ...(importMode&&!resourceOnly?(proposedCUE?{cue:proposedCUE}:proposedMB?{musicbrainz:proposedMB}:proposedNew?{new_release:proposedNew}:adopted?{local_match:adopted}:{}):{}) };
    if (batch.stage(payload, evidence.map(({ file: v }) => "#" + v.storage_id + "/" + v.relative_path),payload.cue?cueDraft?.label:payload.musicbrainz?mbDraft?.label:undefined)) {
      setChosen(new Map()); setEvidence(undefined); setAdoption(undefined); setNewDraft(undefined); setMBDraft(undefined); setCUEDraft(undefined); setEditionMode(undefined); setArchiveName(""); setError(""); setReviewTab("members");
      if(continueToConfirm) setConfirmation(true);
    }
  }
  function toggle(file: FileEntry) {
    if (pending.current || frozen || batch.locked || batch.reserved.has(file.original_file_id) || excluded.has(file.original_file_id)) return;
    setEvidence(undefined); setError("");
    setChosen(old => {
      const next = new Map(old);
      if (next.has(file.original_file_id)) next.delete(file.original_file_id);
      else if (next.size < maxReviewedArchiveMembers) next.set(file.original_file_id, file);
      return next;
    });
  }
  function availableMembers(candidate: ArchiveCandidate) {
    return candidate.members.filter(f => !batch.reserved.has(f.original_file_id) && !excluded.has(f.original_file_id));
  }
  function excludeMember(file: FileEntry) {
    if (locked || pending.current || !chosen.has(file.original_file_id)) return;
    setExcluded(old => new Map(old).set(file.original_file_id, file));
    setChosen(old => { const next = new Map(old); next.delete(file.original_file_id); return next; });
    setEvidence(undefined); setError("");
  }
  function restoreMember(file: FileEntry) {
    if (locked || pending.current || batch.reserved.has(file.original_file_id) || chosen.has(file.original_file_id) || chosen.size >= maxReviewedArchiveMembers) return;
    setExcluded(old => { const next = new Map(old); next.delete(file.original_file_id); return next; });
    setChosen(old => new Map(old).set(file.original_file_id, file));
    setEvidence(undefined); setError("");
  }
  function splitCurrent() {
    if (locked || pending.current || !chosen.size || !candidates || !archiveName.trim()) return;
    const members = Array.from(chosen.values());
    const ids = new Set(members.map(f => f.location_id));
    const known = new Set(candidates.flatMap(v => v.members.map(f => f.location_id)));
    if (members.some(f => !known.has(f.location_id))) { setError("拆分仅适用于当前分析范围中的候选成员。"); return; }
    const affected = candidates.filter(v => v.members.some(f => ids.has(f.location_id)));
    if (affected.length !== 1 || affected[0].members.every(f => ids.has(f.location_id))) { setError("请选择同一候选的部分成员进行拆分。"); return; }
    const original = affected[0];
    const next = candidates.map(v => v === original ? { ...v, members: v.members.filter(f => !ids.has(f.location_id)), reasons: ["manual_members"] } : v);
    next.push({ name: archiveName.trim(), storage_id: original.storage_id, directory: original.directory, members, reasons: ["manual_members"] });
    setCandidates(next); setChosen(new Map()); setEvidence(undefined); setArchiveName(""); setError("");
  }
  async function discover(scope = filter) {
    if (locked || pending.current || !scope || chosen.size) return;
    if ((excluded.size || candidates?.some(v => v.reasons.includes("manual_members"))) && !window.confirm("重新分析将清除本次排除记录及候选拆分，是否继续？")) return;
    setExcluded(new Map()); setCandidateQuery(""); pending.current = true; setBusy(true); setError(""); setCandidates(null); setEvidence(undefined);
    try {
      setCandidates(await api<ArchiveCandidate[]>("/archives/ungrouped-candidates" + scope));
    } catch (e) { setError(String(e)); }
    finally { pending.current = false; setBusy(false); }
  }
  function reviewCandidate(candidate: ArchiveCandidate, merge: boolean) {
    if (locked || pending.current || (!merge && chosen.size)) return;
    const next = merge ? new Map(chosen) : new Map<number, FileEntry>();
    for (const file of availableMembers(candidate)) {
      if (next.has(file.original_file_id) || batch.reserved.has(file.original_file_id)) {
        setError("候选含重复身份或已在审核队列的成员，请明确调整后审核。"); return;
      }
      next.set(file.original_file_id, file);
    }
    if (!availableMembers(candidate).length) return;
    if (next.size > maxReviewedArchiveMembers) { setError("候选成员超过审核预算，请明确选择成员。"); return; }
    setChosen(next); setEvidence(undefined); setError(""); setReviewTab("members");
    if (!merge) setArchiveName(candidate.name);
    if(importMode) void inspect(next, candidate.reasons.includes("cue_review_required") || candidate.reasons.includes("manual_members") || candidate.reasons.includes("duplicate_position") ? "members" : "edition");
  }
  async function addCUECandidate(source: ArchiveSource) {
    if (locked || pending.current || chosen.size >= maxReviewedArchiveMembers || chosen.has(source.original_file_id) || batch.reserved.has(source.original_file_id) || excluded.has(source.original_file_id)) return;
    pending.current = true; setBusy(true); setError(""); setEvidence(undefined);
    try {
      const rows = await api<UngroupedEvidence[]>("/archives/ungrouped-preview", "POST", { sources: [source] });
      const f = rows[0]?.file;
      if (rows.length !== 1 || !f || f.location_id !== source.location_id || f.original_file_id !== source.original_file_id || f.version_id !== source.version_id) throw new Error("建议成员登记身份已变化");
      setChosen(old => new Map(old).set(f.original_file_id, f));
    } catch (e) { setError(String(e)); }
    finally { pending.current = false; setBusy(false); }
  }
  async function selectDirectory() {
    if (locked || pending.current || !filter || chosen.size) return;
    pending.current = true; setBusy(true); setError(""); setEvidence(undefined);
    try {
      // 固定已预览目录，而非尚未提交的输入值；多取一条以拒绝静默截断。
      const files = await api<FileEntry[]>("/archives/ungrouped-files" + filter + "&after=0&limit=" + (maxReviewedArchiveMembers + 1));
      if (!files.length) throw new Error("当前目录没有未归组登记文件。");
      if (files.length > maxReviewedArchiveMembers) throw new Error("目录超过" + maxReviewedArchiveMembers + "个登记位置，请缩小目录范围或明确分项选择；未选入任何文件。");
      const next = new Map<number, FileEntry>();
      for (const file of files) {
        if (batch.reserved.has(file.original_file_id) || excluded.has(file.original_file_id) || next.has(file.original_file_id)) throw new Error("目录包含重复登记身份或已在审核队列中的成员，请逐项审核；未选入任何文件。");
        next.set(file.original_file_id, file);
      }
      const sources = Array.from(next.values(), v => ({ location_id: v.location_id, original_file_id: v.original_file_id, version_id: v.version_id }));
      const rows = await api<UngroupedEvidence[]>("/archives/ungrouped-preview", "POST", { sources });
      setChosen(next); setEvidence(rows); setReviewTab("edition");
    } catch (e) { setError(String(e)); }
    finally { pending.current = false; setBusy(false); }
  }
  async function inspect(members=chosen, targetTab:"members"|"edition"="edition") {
    if (pending.current || frozen || batch.locked || !members.size) return;
    pending.current = true; setBusy(true); setError(""); setEvidence(undefined);
    try {
      const sources = Array.from(members.values(), v => ({ location_id: v.location_id, original_file_id: v.original_file_id, version_id: v.version_id }));
      setEvidence(await api<UngroupedEvidence[]>("/archives/ungrouped-preview", "POST", { sources })); setReviewTab(targetTab);
    } catch (e) { setError(String(e) + "；请刷新登记记录并重新选择。"); }
    finally { pending.current = false; setBusy(false); }
  }
  function preview(storageID: string, relativeDir: string) {
    if (pending.current || locked) return;
    if ((excluded.size || candidates?.some(v => v.reasons.includes("manual_members"))) && !window.confirm("切换分析范围会清除本次排除记录及候选拆分，是否继续？")) return;
    setExcluded(new Map()); setCandidates(null); setCandidateQuery("");
    setStorage(storageID);
    setDir(relativeDir);
    setFilter(storageID ? "?storage_id=" + encodeURIComponent(storageID) + "&dir=" + encodeURIComponent(relativeDir) : "");
    setReviewTab("members");
  }
  function analyzeScope() {
    if (!storage || !dir.trim() || locked || chosen.size) return;
    const scope = "?storage_id=" + encodeURIComponent(storage) + "&dir=" + encodeURIComponent(dir);
    setFilter(scope);
    void discover(scope);
  }
  const visibleCandidates = (candidates ?? []).map((candidate, index) => ({candidate,index})).filter(({candidate}) => (candidate.name + " " + candidate.directory).normalize("NFKC").toLowerCase().includes(candidateQuery.trim().normalize("NFKC").toLowerCase()));
  const currentCandidate = visibleCandidates.find(v=>v.candidate===viewedCandidate) ?? visibleCandidates[0];
  const currentIndex = currentCandidate ? visibleCandidates.indexOf(currentCandidate) : -1;
  // 只改变查看对象；筛选、上一项和下一项均不修改成员、名称、冻结请求或确认资格。
  useEffect(() => { if (viewedCandidate !== currentCandidate?.candidate) setViewedCandidate(currentCandidate?.candidate); }, [viewedCandidate,currentCandidate?.candidate]);
  const visibleMemberIDs = new Set(visibleCandidates.flatMap(({candidate})=>candidate.members.map(f=>f.original_file_id)));
  const outsideFilter = candidateQuery.trim() ? Array.from(chosen.keys()).filter(id=>!visibleMemberIDs.has(id)).length : 0;
  const choosing = importMode && candidates === null && !chosen.size && !frozen && !batch.locked && !batch.hasDrafts;
  if (choosing) return <><ImportSteps current={0}/><Card title="选择要整理的音乐目录">
    <p className="mb-3 text-sm text-muted-foreground">选择已登记存储中的范围。分析只生成候选，不修改原件，不建立正式关系。</p>
    <Status error={storages.error || error} loading={!storages.data || busy} />
    {storages.data?.length === 0 ? <><p className="mb-3">尚未登记音乐存储。先授权登记并扫描音乐目录，再返回这里整理。</p><Button onClick={openStorage}>前往存储管理</Button></> : storages.data && <form className="space-y-3" onSubmit={e=>{e.preventDefault();analyzeScope();}}>
      <Field label="音乐目录"><select aria-label="音乐目录" className="w-full max-w-full rounded-md border border-border p-2" value={storage} disabled={busy} onChange={e=>setStorage(e.target.value)}><option value="">请选择已登记存储</option>{storages.data.map(v=><option key={v.id} value={v.id}>{v.root_path}</option>)}</select></Field>
      <Field label="相对目录（默认整个存储）"><Input value={dir} disabled={busy || !storage} onChange={e=>setDir(e.target.value)} /></Field>
      <p className="text-sm text-muted-foreground">本地目录、标签及 CUE 信息用于形成候选。MusicBrainz 查询需主动发起。</p>
      <div className="flex flex-wrap gap-2"><Button type="submit" disabled={busy || !storage || !dir.trim()}>分析目录</Button><Button type="button" variant="outline" disabled={busy} onClick={openStorage}>管理存储目录</Button></div>
    </form>}
  </Card></>;
  // 真实队列与回执驱动步骤；冻结或未知的请求只允许同内容恢复。
  if(importMode && (confirmation || batch.batch || frozen)) {
    const items=batch.batch?.items ?? [];
    const complete=!!batch.batch && !batch.unfinished && !batch.busy;
    const successful=items.filter(v=>v.state==="success");
    const rejected=items.filter(v=>v.state==="rejected");
    const unknown=items.filter(v=>v.state==="unknown");
    const waiting=items.filter(v=>v.state==="waiting");
    const identified=successful.filter(v=>v.result?.releaseID!==undefined);
    const deferred=successful.filter(v=>!v.result?.releaseID||v.result.mappedTracks<v.result.reviewedTracks||v.result.mappedTracks===0);
    const ready=batch.drafts.filter(v=>v.payload.local_match||v.payload.new_release||v.payload.musicbrainz||v.payload.cue);
    return <><ImportSteps current={complete?3:2}/>
      <Card title={complete?"本次导入结果":"确认导入"}>
        {frozen ? <><p role="status">原建档请求结果未知。仅重试同一请求，不重新建档。</p><p>{frozen.name} · {frozen.sources.length} 个成员</p><Button disabled={busy} onClick={()=>void send(frozen)}>重试同一建档请求</Button></> :
        !batch.batch ? <><h3 className="mb-2 font-medium">确认 {batch.drafts.length} 份原始收藏</h3><p className="mb-3 text-sm text-muted-foreground">固定本次选择范围；未加入队列的候选不会提交。只有明确审核的发行目标和曲目对应才会写入。</p>
        <div className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3"><div className="rounded-md border border-border p-3"><strong className="block text-lg">{batch.drafts.length}</strong>新登记资源</div><div className="rounded-md border border-border p-3"><strong className="block text-lg">{ready.length}</strong>拟完成发行识别</div><div className="rounded-md border border-border p-3"><strong className="block text-lg">{ready.reduce((n,v)=>n+(v.payload.local_match?.mappings.length??v.payload.new_release?.fixed_sources.length??v.payload.musicbrainz?.mappings.length??(v.payload.cue?cueTrackCount(v.payload.cue):0)),0)}</strong>拟固定音源</div></div>
        <Table headers={["原始收藏","成员","本次操作","操作"]} rows={batch.drafts.map((v,i)=>[v.payload.name,v.payload.sources.length,v.payload.cue?"确认 "+(v.targetLabel??"CUE 发行")+" · 所选曲目 "+cueTrackCount(v.payload.cue)+" 首":v.payload.musicbrainz?"采用 MusicBrainz 发行 · "+(v.targetLabel??"外部发行")+" · 所选音源 "+v.payload.musicbrainz.mappings.length+" 首":v.payload.new_release?"新建发行 · "+v.payload.new_release.release.title+" · 所选音源 "+v.payload.new_release.fixed_sources.length+" 首":v.payload.local_match?"确认发行版 #"+v.payload.local_match.release_id+" · 所选音源 "+v.payload.local_match.mappings.length+" 首":"仅登记原始资源",<Button variant="outline" onClick={()=>{batch.removeDraft(i);if(batch.drafts.length===1)setConfirmation(false);}}>移除此项</Button>])}/>
        <div className="mt-3 grid gap-3 sm:grid-cols-2"><Field label="新登记资源的持有事实"><select aria-label="新登记资源的持有事实" value={holding} onChange={e=>setHolding(e.target.value)}><option value="unknown">暂不声明（未知）</option><option value="held">确认新登记资源当前持有</option></select></Field>{ready.length>0?<Field label="发行归属范围"><select aria-label="发行归属范围" value={coverage} onChange={e=>setCoverage(e.target.value)}><option value="unknown">暂不声明（未知）</option><option value="partial">确认所选资源仅覆盖部分发行</option><option value="whole">明确声明所选资源覆盖整版</option></select></Field>:<p className="text-sm text-muted-foreground">仅登记资源，不存在发行归属范围。</p>}</div>
        <p className="text-sm text-muted-foreground">整版归属是人工声明，不代表完整原抓或独立副本。已有活动音源不会自动替换。</p>
        <div className="mt-3 flex flex-wrap gap-2"><Button variant="outline" onClick={()=>setConfirmation(false)}>返回审核</Button><Button disabled={batch.busy || !batch.drafts.length || !!chosen.size} onClick={()=>batch.startImport(holding,coverage)}>确认导入 {batch.drafts.length} 项</Button></div></> :
        <><div aria-label="导入结果统计" className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-4">{[["登记完成",successful.length],["尚未提交",waiting.length],["待审核或继续识别",deferred.length+rejected.length],["结果未知",unknown.length]].map(([label,n])=><div key={label} className="rounded-md border border-border p-3"><strong className="block text-xl tabular-nums">{n}</strong>{label}</div>)}</div>
        <p className="mb-3 text-sm text-muted-foreground">统计仅针对本次确认的范围。仅登记资源不等同于完成识别，登记完成与待审核可重叠。本次实际确认发行归属 {identified.length} 项，固定 {identified.reduce((n,v)=>n+(v.result?.mappedTracks??0),0)} 条音频关系。</p>
        <Table headers={["原始收藏","成员数","实际结果","后续操作"]} rows={items.map(v=>[v.payload.name,v.payload.sources.length,({waiting:"尚未提交",unknown:"结果未知",rejected:"明确拒绝："+(v.error??""),success:v.result?.releaseID?(v.result.mappedTracks?"已识别，已固定 "+v.result.mappedTracks+" 条音源":"已登记并归属，音源待审核"):"已登记原始资源，待识别"})[v.state],v.archiveID!==undefined?<Button variant="outline" disabled={!complete} onClick={()=>openArchive?.(v.archiveID!)}>继续识别 #{v.archiveID}</Button>:"—"])}/>
        {batch.unfinished && <div className="mt-3"><Button disabled={batch.busy} onClick={batch.resume}>继续同一建档批次</Button><p className="text-sm text-muted-foreground">结果未知时不发送后续项；按原请求恢复。</p></div>}
        {complete && <div className="mt-3 flex flex-wrap gap-2"><Button onClick={openPending}>查看待办事项</Button><Button variant="outline" onClick={openCollection}>查看音乐收藏</Button><Button variant="outline" onClick={()=>{if(batch.resetCompleted()){setConfirmation(false);setHolding("unknown");setCoverage("unknown");setCandidates(null);setFilter("");setCandidateQuery("");setExcluded(new Map());setChosen(new Map());setEvidence(undefined);setArchiveName("");}}}>继续选择并分析目录</Button></div>}</>}
        <Status error={batch.error || error} loading={busy || batch.busy}/>
      </Card></>;
  }
  return <>{importMode && <ImportSteps current={1}/>}<Card title={importMode ? "集中审核" : "未归组文件预览"}>
    <p className="mb-2 text-sm text-muted-foreground">仅显示没有活动档案成员关系的登记位置；目录及其子目录是审核候选范围，不代表同一档案或来源。观察异常及附属文件仍需审核，预览本身不创建关系。</p>
    {frozen && <div className="space-y-2"><h3 className="font-medium">已冻结建档请求</h3><p>请求键：{frozen.request_key}；档案：{frozen.name}；成员：{frozen.sources.length}。</p><p className="text-sm text-muted-foreground">结果尚未确认；只重试同一请求，不重新建档。</p><Button disabled={busy} onClick={() => void send(frozen)}>重试同一建档请求</Button><Status error={error} loading={busy} /></div>}
    {!frozen && !batch.locked && <>
    {(chosen.size > 0 || excluded.size > 0 || candidates?.some(v => v.reasons.includes("manual_members"))) && <div className="space-y-1"><p className="text-sm text-muted-foreground">未提交草稿保留在当前标签页；重新打开后必须重新比较证据。</p><Button variant="outline" disabled={locked} onClick={() => { if (!window.confirm("放弃当前候选草稿及成员调整？不会影响已登记档案或审核队列。")) return; setChosen(new Map()); setExcluded(new Map()); setCandidates(null); setArchiveName(""); setEvidence(undefined); setError(""); setReviewTab("members"); }}>放弃当前候选草稿</Button></div>}
    {draftSaveError && <p role="alert">草稿无法保存到标签页存储；当前页面导航仍保留草稿，关闭或刷新可能丢失，请先完成审核。</p>}
    <Status error={storages.error} loading={!storages.data} />
    {importMode ? <div className="mb-3 flex flex-wrap items-center justify-between gap-2"><p className="text-sm">当前分析范围：{storages.data?.find(v=>String(v.id)===new URLSearchParams(filter).get("storage_id"))?.root_path ?? "已登记存储"} / {new URLSearchParams(filter).get("dir") ?? "."}</p><Button variant="outline" disabled={locked || !!chosen.size || batch.hasDrafts || excluded.size>0 || !!candidates?.some(v=>v.reasons.includes("manual_members"))} onClick={()=>{setCandidates(null);setFilter("");setCandidateQuery("");}}>返回选择范围</Button></div> : <form className="mb-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); preview(storage, dir); }}>
      <Field label="候选存储"><select className="max-w-full rounded-md border border-border p-2" value={storage} onChange={e => setStorage(e.target.value)}><option value="">全部登记存储</option>{storages.data?.map(v => <option key={v.id} value={v.id}>{v.root_path}</option>)}</select></Field>
      <Field label="候选相对目录"><Input value={dir} disabled={!storage} onChange={e => setDir(e.target.value)} /></Field>
      <Button type="submit" variant="outline" disabled={locked || (!!storage && !dir)}>预览未归组文件</Button>
    </form>}
    {!importMode && filter && <div className="mb-3 space-y-1"><p className="text-sm text-muted-foreground">已预览范围：存储 #{new URLSearchParams(filter).get("storage_id")} / {new URLSearchParams(filter).get("dir")}（含子目录）。只生成明确候选，不证明完整档案。</p><Button type="button" variant="outline" disabled={locked || chosen.size > 0} onClick={() => void selectDirectory()}>选择已预览目录并比较标签</Button> <Button type="button" disabled={locked || chosen.size > 0} onClick={() => void discover()}>分析目录候选</Button></div>}
    {importMode && <div aria-label="本次审核统计" className="grid grid-cols-2 gap-2 sm:grid-cols-3">{[["发现的资源候选",candidates?.length??0],["已审核待确认档案",batch.drafts.length],["当前审核成员",chosen.size]].map(([label,n])=><div key={label} className="rounded-md border border-border p-3"><strong className="block text-lg tabular-nums">{n}</strong>{label}</div>)}</div>}
    {candidates !== null && <section className="space-y-2"><h3 className="font-medium">自动候选（{candidates.length}）</h3><p className="text-sm text-muted-foreground">仅为待审核建议。明确选择成员、调整或合并后必须重新比较证据；不会自动建档。</p><div className="flex flex-wrap items-end gap-2"><Field label="筛选候选名称或目录"><Input value={candidateQuery} onChange={e=>setCandidateQuery(e.target.value)} /></Field><Button type="button" variant="outline" onClick={()=>setCandidateQuery("")}>清除候选筛选</Button><p role="status" className="text-sm">显示 {visibleCandidates.length} / {candidates.length} 项；筛选外已选成员 {outsideFilter} 个。</p></div><details open><summary>查看候选列表</summary><Table scrollClassName="max-h-[170px] md:max-h-[210px] overflow-auto" headers={["建议名称", "目录", "成员数", "证据", "操作"]} rows={visibleCandidates.map(({candidate:v,index:i}) => [v.name, v.directory, availableMembers(v).length, v.reasons.map(reason => candidateReasons[reason] ?? "需审核").join("；"), <div className="flex flex-wrap gap-1"><Button type="button" variant="outline" aria-pressed={currentCandidate?.candidate===v} onClick={()=>setViewedCandidate(v)}>查看候选 #{i+1}</Button><Button type="button" variant="outline" disabled={locked || !availableMembers(v).length || (importMode && chosen.size>0)} onClick={() => {setViewedCandidate(v);reviewCandidate(v, chosen.size > 0);}}>{chosen.size && !importMode ? "合并候选 #" : "审核候选 #"}{i + 1}</Button></div>])} /></details>
    <div className="flex flex-wrap items-center gap-2"><Button type="button" variant="outline" disabled={currentIndex<=0} onClick={()=>setViewedCandidate(visibleCandidates[currentIndex-1].candidate)}>上一项候选</Button><Button type="button" variant="outline" disabled={currentIndex<0 || currentIndex>=visibleCandidates.length-1} onClick={()=>setViewedCandidate(visibleCandidates[currentIndex+1].candidate)}>下一项候选</Button><p role="status">查看 {currentIndex<0 ? 0 : currentIndex+1} / {visibleCandidates.length} 项</p></div>
    {currentCandidate ? <section aria-label="当前查看候选" className="space-y-2 rounded-md border border-border p-3"><h4 className="font-medium">{currentCandidate.candidate.name}</h4><p className="break-all text-sm">{currentCandidate.candidate.directory} · {currentCandidate.candidate.members.length} 个建议成员 · {availableMembers(currentCandidate.candidate).length} 个当前可选</p><p className="text-sm text-muted-foreground">仅查看建议，不改变下方正在审核的成员、已读证据或建档名称。</p><details><summary>查看建议成员路径</summary><Table scrollClassName="max-h-[170px] overflow-auto" headers={["路径","状态"]} rows={currentCandidate.candidate.members.map(f=>[f.relative_path,chosen.has(f.original_file_id)?"已选":excluded.has(f.original_file_id)?"已排除":batch.reserved.has(f.original_file_id)?"已在审核队列":"待选择"])}/></details><Button type="button" variant="outline" disabled={locked || !availableMembers(currentCandidate.candidate).length || (importMode && chosen.size>0)} onClick={()=>reviewCandidate(currentCandidate.candidate,chosen.size>0)}>{chosen.size&&!importMode?"合并当前查看候选":"审核当前查看候选"}</Button>{importMode && chosen.size>0 && <Button type="button" variant="outline" disabled={locked || !availableMembers(currentCandidate.candidate).length} onClick={()=>reviewCandidate(currentCandidate.candidate,true)}>明确合并至正在审核的档案</Button>}</section> : <p role="status">没有符合筛选的候选；查看详情已清除，已有审核草稿保持不变。</p>}
    </section>}
    <div aria-label="当前审核摘要" className="grid grid-cols-2 gap-2 rounded-md border border-border p-3 text-sm sm:grid-cols-4"><div>发现候选 <strong>{candidates?.length ?? "未分析"}</strong></div><div>当前成员 <strong>{chosen.size}</strong></div><div>暂时排除 <strong>{excluded.size}</strong></div><div>证据 <strong>{evidence ? "已读取" : "待审核"}</strong></div></div>
    <h3 className="my-2 font-medium">待审核候选成员（{chosen.size}/{maxReviewedArchiveMembers}）</h3>
    <p role="status" className="text-sm text-muted-foreground">{evidence ? "下一步：核查下方候选证据、填写档案名称并确认建档。" : chosen.size ? "下一步：比较候选标签与碟轨，完成审核后才可建档。" : "下一步：选择文件或使用已预览目录批量比较标签。"}</p>
    <div className="mt-3 flex gap-2"><Button disabled={busy || !chosen.size} onClick={() => void inspect()}>比较候选标签与碟轨</Button><Button variant="outline" disabled={busy || !chosen.size} onClick={() => { setChosen(new Map()); setEvidence(undefined); setArchiveName(""); setError(""); setReviewTab("members"); }}>清空候选</Button>{candidates && <Button variant="outline" disabled={locked || !chosen.size || !archiveName.trim()} onClick={splitCurrent}>拆分所选成员为独立候选</Button>}</div>
    <div role="group" aria-label="候选审核内容" className="flex flex-wrap gap-2">{([["basic","基本资料"],["members","档案成员"],["edition","发行识别"],["tracks","曲目对应"]] as const).map(([key,label])=><Button key={key} type="button" aria-pressed={reviewTab===key} variant={reviewTab===key?"default":"outline"} onClick={()=>setReviewTab(key)}>{label}</Button>)}</div>
    <section hidden={reviewTab!=="basic"} aria-label="基本资料审核" className="space-y-2">
      <h3 className="font-medium">当前候选基本资料</h3>
      <p>建议名称：{archiveName || "未填写"}；成员 {chosen.size} 个；暂时排除 {excluded.size} 个。</p>
      <p className="text-sm text-muted-foreground">建档名称在底部确认区修改。当前只审核独立档案，不推定发行身份或完整性。</p>
    </section>
    <div hidden={reviewTab!=="members"} className="space-y-2">
    {excluded.size > 0 && <section className="space-y-2"><h3 className="font-medium">暂时排除成员（{excluded.size}）</h3><p className="text-sm text-muted-foreground">只调整本次未登记草稿，不删除或修改原件。恢复后需重新审核。</p><Table headers={["路径","操作"]} rows={Array.from(excluded.values(), v => [v.relative_path, <Button variant="outline" disabled={locked || chosen.size >= maxReviewedArchiveMembers || batch.reserved.has(v.original_file_id)} onClick={() => restoreMember(v)}>恢复成员 #{v.original_file_id}</Button>])}/></section>}
    <section aria-label="档案成员" className="space-y-2">
    <p className="mt-3 text-sm font-medium">登记文件列表（可逐项选择或预览所在目录）</p>
    <Paged<FileEntry> key={filter} path={"/archives/ungrouped-files" + filter} id={v => v.location_id} headers={["存储", "文件", "版本", "路径", "观察", "候选范围", "选择"]} cells={v => [v.storage_id, v.original_file_id, v.version_id, v.relative_path, v.observation_state, <Button type="button" variant="outline" disabled={locked} onClick={() => preview(String(v.storage_id), v.relative_path.slice(0, Math.max(0, v.relative_path.lastIndexOf("/"))) || ".")}>预览所在目录</Button>, <input type="checkbox" aria-label={"候选原始文件 #" + v.original_file_id} checked={chosen.has(v.original_file_id)} disabled={busy || batch.reserved.has(v.original_file_id) || excluded.has(v.original_file_id) || (!chosen.has(v.original_file_id) && chosen.size >= maxReviewedArchiveMembers)} onChange={() => toggle(v)} />]} />
    {chosen.size > 0 && <details className="mt-2"><summary>查看已选成员明细（{chosen.size}）</summary>
    {chosen.size > 0 && <Table headers={["文件", "版本", "存储", "路径", "操作"]} rows={Array.from(chosen.values(), v => [v.original_file_id, v.version_id, v.storage_id, v.relative_path, <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={busy} onClick={() => toggle(v)}>移除候选</Button><Button variant="outline" disabled={locked} onClick={() => excludeMember(v)}>排除成员 #{v.original_file_id}</Button></div>])} />}
    </details>}
    </section>
    {Array.from(chosen.values()).filter(f => /\.cue$/i.test(f.relative_path)).map(f => <UngroupedCUEPanel key={f.location_id + ":" + f.version_id + ":" + Array.from(chosen.values(), v => v.location_id + "/" + v.version_id).join(",")} file={f} selected={new Set(chosen.keys())} disabled={locked} add={source => void addCUECandidate(source)} />)}
    </div>
    <Status error={error} loading={busy} />
    {reviewTab==="edition" && <section aria-label="发行识别审核" className="space-y-2">
    {!evidence && <p className="text-sm text-muted-foreground">请先选择成员并比较候选标签。</p>}

    {evidence && <><h3 className="my-2 font-medium">候选证据（仅登记版本）</h3><p className="text-sm text-muted-foreground">逐项比较原始标签，缺失不补猜；重复碟轨位置只是冲突提示，非自动拆分或归属。候选集合不证明完整档案或现场可读。</p><Table headers={["路径", "观察", "专辑", "专辑艺术家", "标题", "碟号", "轨号", "提示"]} rows={evidence.map(v => [v.file.relative_path, v.file.observation_state, evidenceField(v.fields?.ALBUM), evidenceField(v.fields?.ALBUMARTIST), evidenceField(v.fields?.TITLE), evidenceField(v.fields?.DISCNUMBER), evidenceField(v.fields?.TRACKNUMBER), v.tag_state !== "parsed" ? "无可用 FLAC 标签" : v.duplicate_position ? "重复碟轨位置" : v.disc.number === null || v.track.number === null ? "碟轨位置未知" : "有明确碟轨编号"])} /></>}
    </section>}
    {importMode && evidence && <div hidden={reviewTab!=="edition"&&reviewTab!=="tracks"} className="space-y-2">
      {reviewTab==="edition"&&!evidence.some(v=>/\.cue$/i.test(v.file.relative_path))&&<div className="flex flex-wrap gap-2"><Button variant={!newMode&&!mbMode?"default":"outline"} aria-pressed={!newMode&&!mbMode} disabled={locked||(!newMode&&!mbMode)} onClick={()=>changeEditionMode("existing")}>采用已有发行</Button><Button variant={newMode?"default":"outline"} aria-pressed={newMode} disabled={locked||newMode} onClick={()=>changeEditionMode("new")}>审核新发行资料</Button><Button variant={mbMode?"default":"outline"} aria-pressed={mbMode} disabled={locked||mbMode} onClick={()=>changeEditionMode("musicbrainz")}>MusicBrainz 发行识别</Button></div>}
      {hasCUE?<UngroupedCUEReview key={evidence.map(v=>v.file.location_id+":"+v.file.version_id).join(",")} files={evidence.map(v=>v.file)} disabled={locked} section={reviewTab==="tracks"?"tracks":"edition"} onShowTracks={()=>setReviewTab("tracks")} onShowEdition={()=>setReviewTab("edition")} onDraft={(v,label)=>setCUEDraft(v?{evidence,draft:v,label:label??"CUE 发行"}:undefined)}/>:mbMode?<UngroupedMusicBrainzReview key={evidence.map(v=>v.file.location_id+":"+v.file.version_id).join(",")} evidence={evidence} disabled={locked} section={reviewTab==="tracks"?"tracks":"edition"} onShowTracks={()=>setReviewTab("tracks")} onShowEdition={()=>setReviewTab("edition")} onDraft={(v,label)=>setMBDraft(v?{evidence,draft:v,label:label??"外部发行"}:undefined)}/>:newMode?<UngroupedNewRelease key={evidence.map(v=>v.file.location_id+":"+v.file.version_id).join(",")} evidence={evidence} disabled={locked} section={reviewTab==="tracks"?"tracks":"edition"} onShowTracks={()=>setReviewTab("tracks")} onShowEdition={()=>setReviewTab("edition")} onDraft={v=>setNewDraft(v?{evidence,draft:v}:undefined)}/>:<UngroupedLocalComparison key={evidence.map(v=>v.file.location_id+":"+v.file.version_id).join(",")} evidence={evidence} disabled={locked} section={reviewTab==="tracks"?"tracks":"edition"} onShowTracks={()=>setReviewTab("tracks")} onShowEdition={()=>setReviewTab("edition")} onAdopt={v=>setAdoption(v?{evidence,match:v}:undefined)}/>}
    </div>}
    {reviewTab==="tracks" && <section aria-label="曲目对应审核" className="space-y-2">
      <h3 className="font-medium">原始碟轨证据</h3>
      <p className="text-sm text-muted-foreground">当前候选的原始位置和标题；正式对应需明确审核，最终集中确认后生效。</p>
      {evidence ? <Table scrollClassName="max-h-[60vh] overflow-auto" headers={["路径","原始碟号","原始轨号","标题","位置状态"]} rows={evidence.map(v=>[v.file.relative_path,evidenceField(v.fields?.DISCNUMBER),evidenceField(v.fields?.TRACKNUMBER),evidenceField(v.fields?.TITLE),v.duplicate_position?"重复位置，需核查":v.disc.number===null || v.track.number===null?"未知":"明确位置"])} /> : <p>尚未读取候选证据。</p>}
    </section>}
    {evidence && <div aria-label="建档确认区" className="mt-3 flex flex-wrap items-end gap-2 border-t border-border pt-3"><Field label="审核后档案名称"><Input value={archiveName} disabled={locked} onChange={e => setArchiveName(e.target.value)} /></Field>{importMode?<>{(adopted||proposedNew||proposedMB||proposedCUE)?<><p className="text-sm">{proposedCUE?"已审核 "+(cueDraft?.label??"CUE 发行")+" · 所选曲目 "+cueTrackCount(proposedCUE)+" 首":proposedMB?"已审核外部发行 · "+(mbDraft?.label??"外部发行")+" · 所选音源 "+proposedMB.mappings.length+" 首":proposedNew?"已审核新发行 · "+proposedNew.release.title+" · 所选音源 "+proposedNew.fixed_sources.length+" 首":"已审核发行版 #"+adopted!.release_id+" · 所选音源 "+adopted!.mappings.length+" 首"}</p><Button disabled={locked || batch.full || !archiveName.trim()} onClick={()=>stageArchive(true)}>将已审核发行加入确认</Button><Button variant="outline" disabled={locked || batch.full || !archiveName.trim()} onClick={()=>stageArchive(false,true)}>仅登记原始资源</Button></>:<Button disabled={locked || batch.full || !archiveName.trim()} onClick={()=>stageArchive(true,true)}>仅登记并进入确认</Button>}<Button variant="outline" disabled={locked || batch.full || !archiveName.trim()} onClick={()=>stageArchive()}>加入待确认选择</Button></>:<><Button disabled={locked || batch.hasDrafts || !archiveName.trim()} onClick={confirm}>确认原子建档</Button><Button variant="outline" disabled={locked || batch.full || !archiveName.trim()} onClick={()=>stageArchive()}>加入多档案审核队列</Button></>}</div>}

    </>}
    {!frozen && (importMode ? <div className="mt-3 space-y-2 border-t border-border pt-3"><h3 className="font-medium">已审核选择（{batch.drafts.length}）</h3>{batch.drafts.length>0 && <Table headers={["原始收藏","成员数","操作"]} rows={batch.drafts.map((v,i)=>[v.payload.name,v.payload.sources.length,<Button variant="outline" onClick={()=>batch.removeDraft(i)}>移除选择</Button>])}/>}<Status error={batch.error} loading={false}/><Button disabled={!!chosen.size || !batch.drafts.length || busy} onClick={()=>setConfirmation(true)}>核查并确认所选 {batch.drafts.length} 项</Button></div>:batch.panel)}
  </Card></>;
}

// 两条工作流共享档案，但各自保留审核草稿和冻结请求；切换不触发提交。
function ArchiveReviewWorkspaces({ archiveID, openRelease }: { archiveID: number; openRelease: (id: number) => void }) {
  const [mode, setMode] = useState<"ordinary" | "cue">(() => readCUEPending(archiveID) ? "cue" : "ordinary");
  const [visited, setVisited] = useState(() => ({ ordinary: mode === "ordinary", cue: mode === "cue" }));
  function open(next: "ordinary" | "cue") {
    setVisited(old => ({ ...old, [next]: true }));
    setMode(next);
  }
  return <section aria-label="档案审核工作区" className="space-y-3">
    <div className="flex flex-wrap gap-2">
      <Button type="button" variant={mode === "ordinary" ? "default" : "outline"} aria-pressed={mode === "ordinary"} onClick={() => open("ordinary")}>普通分轨审核</Button>
      <Button type="button" variant={mode === "cue" ? "default" : "outline"} aria-pressed={mode === "cue"} onClick={() => open("cue")}>CUE 整轨分轨</Button>
    </div>
    <p className="text-sm text-muted-foreground">两条审核流程独立；切换不提交、清除或覆盖已冻结的请求。</p>
    {visited.ordinary && <div hidden={mode !== "ordinary"}><TagReviewWorkflow archiveID={archiveID} openRelease={openRelease} /></div>}
    {visited.cue && <div hidden={mode !== "cue"}><CUEReview archiveID={archiveID} openRelease={openRelease} /></div>}
  </section>;
}
function ArchivePage({ openRelease, selected, setSelected, initialPreview, initialReview }: { openRelease: (id: number) => void; selected: number | null; setSelected: (id: number | null) => void; initialPreview: boolean; initialReview: FileReviewFilter }) {
  const [previewOpen, setPreviewOpen] = useState(() => initialPreview || readArchiveRequest() !== null || readArchiveBatch() !== null);
  const [revision, setRevision] = useState(0);
  const [batchRevision, setBatchRevision] = useState(0);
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
    <Card title="原始档案"><form className="mb-3 flex flex-wrap items-end gap-2" onSubmit={createArchive}><Field label="新档案名称"><Input required value={name} disabled={creating} onChange={e => setName(e.target.value)} /></Field><Button type="submit" disabled={creating || !name.trim()}>创建独立档案</Button></form><Status error={error} loading={creating} /><p className="mb-3 text-sm text-muted-foreground">仅创建逻辑档案；来源与持有事实保持未知，不移动文件、不自动关联发行版。</p><div className={selected !== null ? "max-h-72 overflow-auto" : ""}><Paged<Archive> key={revision + ":" + batchRevision} path="/archives" id={v => v.id} headers={["ID", "名称", "来源", "持有事实"]} cells={v => [v.id, <Button variant="outline" disabled={creating} aria-pressed={selected === v.id} onClick={() => setSelected(v.id)}>{v.name}</Button>, sourceLabel(v.source_kind), holdingLabel(v.collection_state)]} /></div></Card>
    <div><Button variant="outline" onClick={() => setPreviewOpen(v => !v)}>{previewOpen ? "收起未归组预览" : "查看未归组文件"}</Button></div>
    {previewOpen && <UngroupedPreview key={revision} onBatchChanged={() => setBatchRevision(v => v + 1)} onConfirmed={id => { setSelected(id); setPreviewOpen(false); setRevision(v => v + 1); }} />}
    {selected !== null ? <><Card title={"当前档案 #" + selected}><p className="mb-2 text-sm">先核查收藏事实，再批量审核音频来源；保存后保留当前档案。</p><Button type="button" variant="outline" onClick={() => setSelected(null)}>返回档案列表</Button></Card><CollectionPanel key={"collection-" + selected} archiveID={selected} onChange={() => setRevision(v => v + 1)} /><ArchiveReviewWorkspaces key={selected} archiveID={selected} openRelease={openRelease} /></> : <VerificationPanel key={initialReview} initialReview={initialReview} />}
  </div>;
}
function ReleaseEditor({ current, done, cancel }: { current?: Release; done: (id: number) => void; cancel?: () => void }) {
  const [title, setTitle] = useState(current?.title ?? "");
  const [edition, setEdition] = useState(current?.edition ?? "");
  const [date, setDate] = useState(current?.release_date ?? "");
  const [label, setLabel] = useState(current?.label ?? "");
  const [catalog, setCatalog] = useState(current?.catalog_number ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submitting = useRef(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (submitting.current || !title.trim()) return;
    submitting.current = true; setBusy(true); setError("");
    try {
      const body = { title, group_id: current?.group_id ?? null, edition: edition || null, release_date: date || null, label: label || null, catalog_number: catalog || null };
      if (current) { await api("/releases/" + current.id, "PUT", body); done(current.id); }
      else { const out = await api<Release>("/releases", "POST", body); done(out.id); }
    } catch (e) { setError(String(e)); } finally { submitting.current = false; setBusy(false); }
  }
  return <form onSubmit={submit} className="space-y-3"><fieldset disabled={busy} className="space-y-3"><Field label="发行版标题"><Input required value={title} onChange={e => setTitle(e.target.value)} /></Field><div className="grid gap-3 sm:grid-cols-2"><Field label="版本说明"><Input value={edition} onChange={e => setEdition(e.target.value)} /></Field><Field label="发行日期（年、月或日精度）"><Input placeholder="2021-03" value={date} onChange={e => setDate(e.target.value)} /></Field><Field label="厂牌"><Input value={label} onChange={e => setLabel(e.target.value)} /></Field><Field label="目录号"><Input value={catalog} onChange={e => setCatalog(e.target.value)} /></Field></div></fieldset><Status error={error} loading={false} /><Button disabled={busy || !title.trim()} type="submit">{busy ? "提交中…" : current ? "保存" : "创建独立发行版"}</Button>{cancel && <Button type="button" variant="outline" disabled={busy} onClick={cancel}>取消编辑</Button>}</form>;
}
function hasFrozen(key: string) {
  try { return reviewStorage.getItem(key) !== null; } catch { return false; }
}
function ReleaseDetail({ id, bindingCandidate, onChange, openArchive }: { id: number; bindingCandidate?: string; onChange: () => void; openArchive: (id: number, releaseID: number) => void }) {
  const detail = useLoad<Release>("/releases/" + id);
  const [summaryRevision, setSummaryRevision] = useState(0);
  const [editing, setEditing] = useState(false);
  return <div className="space-y-4">
    {detail.data && <ReleaseSummary key={id + ":" + summaryRevision} release={detail.data} />}
    <Card title={"发行版 #" + id}><Status error={detail.error} loading={!detail.data} />{detail.data && (editing ? <ReleaseEditor key={id} current={detail.data} cancel={() => setEditing(false)} done={() => { setEditing(false); detail.reload(); onChange(); }} /> : <><dl className="grid gap-3 sm:grid-cols-2">{[["标题", detail.data.title], ["版本说明", detail.data.edition], ["发行日期", detail.data.release_date], ["厂牌", detail.data.label], ["目录号", detail.data.catalog_number]].map(([label, value]) => <div key={label}><dt className="text-sm text-muted-foreground">{label}</dt><dd className="break-words">{value ?? "未登记"}</dd></div>)}</dl><Button className="mt-3" variant="outline" onClick={() => setEditing(true)}>编辑发行资料</Button></>)}</Card>
    <ReleaseCollectionPanel releaseID={id} />
    <p className="text-sm text-muted-foreground">整理顺序：核查发行资料 → 明确档案归属 → 确认固定音频来源 → 检查碟轨、封面及标签 → 在虚拟曲库选择挂载。外部资料按需采用。</p>
    {detail.data && <ReleaseOperations release={detail.data} onChange={() => { detail.reload(); onChange(); }} openArchive={openArchive} />}
    <Disclosure title="发行版元数据、封面与批量编辑" initialOpen={hasFrozen("discavium:batch-confirm:" + id)}>
      <BatchPanel releaseID={id} onChange={() => { detail.reload(); onChange(); }} />
      {detail.data && <CoverPanel kind="release" id={id} releaseID={id} onChange={() => { setSummaryRevision(v => v + 1); onChange(); }} />}
      {detail.data && <MetadataPanel kind="release" id={id} releaseID={id} onChange={() => { detail.reload(); onChange(); }} />}
    </Disclosure>
    <Disclosure title="MusicBrainz 外部资料与来源历史" reveal={bindingCandidate} initialOpen={hasFrozen("discavium:musicbrainz-binding:" + id) || hasFrozen("discavium:musicbrainz-track-map:" + id) || hasFrozen("discavium:musicbrainz-fields:" + id) || hasFrozen("discavium:musicbrainz-recording:" + id)}>
      <MusicBrainzImportHistory releaseID={id} onChange={() => { detail.reload(); onChange(); }} />
      <MusicBrainzBindingPanel releaseID={id} candidate={bindingCandidate} onChange={() => { detail.reload(); onChange(); }} />
    </Disclosure>
  </div>;
}
function ReleasesPage({ initialID, initialFilter, openArchive, openImport, openResources }: { initialID: number | null; initialFilter?: PendingReleaseFilter; openArchive: (id: number, releaseID: number) => void; openImport:()=>void; openResources:()=>void }) {
  const [dimension, setDimension] = useState<CollectionDimension>(()=>initialID !== null || initialFilter || hasFrozen("discavium:musicbrainz-import") || hasFrozen("discavium:release-batch-confirm") ? "release" : "album");
  const [returnDimension, setReturnDimension] = useState<CollectionDimension>();
  const [selected, setSelected] = useState<number | null>(initialID);
  const [listRevision, setListRevision] = useState(0);
  const [batchSelection, setBatchSelection] = useState<Release[]>([]);
  const [batchRevision, setBatchRevision] = useState(0);
  const [bindingCandidate, setBindingCandidate] = useState<{ releaseID: number; mbid: string }>();
  const [create, setCreate] = useState(false);
  const [revision, setRevision] = useState(0);
  const summary=useLoad<CollectionSummary>("/collections/summary?revision="+revision);
  const empty=summary.data?.registered_releases===0&&!summary.error?<CollectionEmpty summary={summary.data} openImport={openImport} openResources={openResources}/>:undefined;
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState(initialFilter === "conflict" ? "source_conflict=true" : initialFilter === "unassociated_track" ? "unassociated_track=true" : initialFilter ? "holding=" + initialFilter : "");
  const [titleQuery, setTitleQuery] = useState("");
  const [artistQuery, setArtistQuery] = useState("");
  const [identityFilter, setIdentityFilter] = useState(false);
  const [advancedSearch, setAdvancedSearch] = useState(!!initialFilter);
  const [showExternal, setShowExternal] = useState(()=>hasFrozen("discavium:musicbrainz-import"));
  const [artistID, setArtistID] = useState("");
  const [groupID, setGroupID] = useState("");
  const [labelQuery, setLabelQuery] = useState("");
  const [catalogQuery, setCatalogQuery] = useState("");
  const [ungrouped, setUngrouped] = useState(false);
  const [holdingQuery, setHoldingQuery] = useState(initialFilter === "unassociated" || initialFilter === "unknown" ? initialFilter : "");
  const [sourceConflict, setSourceConflict] = useState(initialFilter === "conflict");
  const [unassociatedTrack, setUnassociatedTrack] = useState(initialFilter === "unassociated_track");
  function submitSearch(e: FormEvent) {
    e.preventDefault();
    const values = new URLSearchParams();
    for (const [key, value] of [["q", query.trim()], ["title", titleQuery.trim()], ["artist", artistQuery.trim()], ["label", labelQuery.trim()], ["catalog_number", catalogQuery]]) {
      if (value) values.set(key, value);
    }
    if (artistID) values.set("artist_id", artistID);
    if (groupID) values.set("group_id", groupID);
    if (ungrouped) values.set("ungrouped", "true");
    if (holdingQuery) values.set("holding", holdingQuery);
    if (sourceConflict) values.set("source_conflict", "true");
    if (unassociatedTrack) values.set("unassociated_track", "true");
    setSearch(values.toString());
  }
  function clearSearch() {
    setQuery(""); setTitleQuery(""); setArtistQuery(""); setLabelQuery(""); setCatalogQuery(""); setArtistID(""); setGroupID(""); setUngrouped(false); setHoldingQuery(""); setSourceConflict(false); setUnassociatedTrack(false); setSearch("");
  }
  function updated(id: number) { setBindingCandidate(undefined); setSelected(id); setCreate(false); setRevision(v => v + 1); }
  function backToList() { const target = returnDimension ?? "release"; setSelected(null); setCreate(false); setShowExternal(false); setBindingCandidate(undefined); setReturnDimension(undefined); setDimension(target); setListRevision(v=>v+1); }
  const reviewingRelease = selected !== null && !create;
  const showList = !reviewingRelease && !create && !showExternal;
  function openFromBrowse(id: number) { setReturnDimension(dimension); updated(id); setDimension("release"); }
  return <div className="space-y-4"><CollectionHeader result={summary} openImport={openImport} openResources={openResources}/><div className="space-y-3 rounded-[9px] border border-border bg-card p-4 sm:p-5"><CollectionTabs dimension={dimension} change={v => { if (v===dimension) return; setReturnDimension(undefined); setSelected(null); setCreate(false); setShowExternal(false); setBindingCandidate(undefined); setDimension(v); }} /><CollectionBrowse empty={empty} dimension={dimension} revision={revision} openRelease={openFromBrowse} onChange={() => setRevision(v => v + 1)} /><div hidden={dimension !== "release"} role="tabpanel" id="collection-panel-release" aria-labelledby="collection-tab-release" className="space-y-4">{!showList && <div className="flex flex-wrap items-center gap-2"><Button variant="outline" disabled={hasFrozen("discavium:musicbrainz-import")} onClick={backToList}>{returnDimension ? "返回收藏浏览" : "返回发行版列表"}</Button>{reviewingRelease && <span className="text-sm text-muted-foreground">正在查看发行版 #{selected}</span>}</div>}<div hidden={!showList}><Card title="发行版" className="border-0 p-0" headingClassName="sr-only"><form className="my-3 flex flex-wrap items-end gap-2" onSubmit={submitSearch}><Field label="搜索发行版"><Input value={query} onChange={e => setQuery(e.target.value)} placeholder="标题、版本、厂牌、目录号" /></Field><Button type="submit">搜索</Button><Button type="button" variant="outline" onClick={clearSearch}>清除搜索</Button><Button type="button" variant="outline" aria-expanded={advancedSearch} onClick={()=>setAdvancedSearch(v=>!v)}>高级筛选</Button><div hidden={!advancedSearch} className={advancedSearch ? "w-full flex flex-wrap items-end gap-2" : "hidden"}><Field label="标题条件"><Input value={titleQuery} onChange={e => setTitleQuery(e.target.value)} /></Field><Field label="艺术家条件"><Input value={artistQuery} onChange={e => setArtistQuery(e.target.value)} /></Field><Field label="厂牌条件"><Input value={labelQuery} onChange={e => setLabelQuery(e.target.value)} /></Field><Field label="精确目录号"><Input value={catalogQuery} onChange={e => setCatalogQuery(e.target.value)} /></Field><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={ungrouped} onChange={e => { setUngrouped(e.target.checked); if (e.target.checked) setGroupID(""); }} />仅未归组</label><Field label="发行收藏条件"><select value={holdingQuery} onChange={e => setHoldingQuery(e.target.value)}><option value="">不限</option><option value="held">有当前持有档案</option><option value="unassociated">当前无档案归属</option><option value="unknown">含未知持有状态档案</option><option value="former">含曾持有档案</option><option value="lost">含已丢失档案</option></select></Field><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={sourceConflict} onChange={e => setSourceConflict(e.target.checked)}/>含活动音频版本的已知内容冲突</label><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={unassociatedTrack} onChange={e => setUnassociatedTrack(e.target.checked)}/>含无活动音频关联曲目</label><Button type="button" variant="outline" onClick={() => setIdentityFilter(v => !v)}>{identityFilter ? "收起精确身份筛选" : "按艺术家或发行组浏览"}</Button>{identityFilter && <div className="w-full space-y-2 rounded-md border border-border p-3"><p className="text-sm">选择已登记的明确身份。同名艺术家或发行组仍相互独立；可叠加现有收藏条件，未归组与指定发行组互斥。</p><NamedPicker path="/artists" kind="筛选艺术家" label="已选艺术家身份" value={artistID} onChange={setArtistID} disabled={false} clearable /><NamedPicker path="/release-groups" kind="筛选发行组" label="已选发行组身份" value={groupID} onChange={v => { setGroupID(v); if (v) setUngrouped(false); }} disabled={false} clearable /></div>}</div></form><Paged<Release> key={search} refreshKey={revision + listRevision} emptyContent={!search?empty:undefined} emptyMessage={search ? "没有符合筛选条件的记录" : "暂无记录"} path={search ? "/releases/query?" + search : "/releases?q="} id={v => v.id} headers={["ID", "标题", "版本", "日期", "厂牌", "目录号", "批次选择"]} cells={v => [v.id, <Button variant="outline" onClick={() => { setBindingCandidate(undefined); setSelected(v.id); setCreate(false); setShowExternal(hasFrozen("discavium:musicbrainz-import")); }}>{v.title}</Button>, v.edition ?? "—", v.release_date ?? "—", v.label ?? "—", v.catalog_number ?? "—", <input type="checkbox" aria-label={"选择批次发行版 #" + v.id} checked={batchSelection.some(r => r.id === v.id)} disabled={batchSelection.length >= 20 && !batchSelection.some(r => r.id === v.id)} onChange={() => setBatchSelection(old => old.some(r => r.id === v.id) ? old.filter(r => r.id !== v.id) : old.length < 20 ? [...old, v] : old)} />]} /><ReleaseBatchPanel selected={batchSelection} remove={id => setBatchSelection(old => old.filter(r => r.id !== id))} openRelease={updated} onChange={() => { setRevision(v => v + 1); setBatchRevision(v => v + 1); }} /></Card><Disclosure title="高级资料维护" lazy><p className="text-sm text-muted-foreground">仅在确实需要独立维护登记资料时使用；普通导入和浏览不要求预建身份。</p><IdentityManagement onChange={() => setRevision(v => v + 1)} /><div className="flex flex-wrap gap-2"><Button variant="outline" onClick={() => {setCreate(v=>!v);setShowExternal(false);}}>{create ? "取消新建" : "新建发行版"}</Button><Button variant="outline" onClick={()=>{setSelected(null);setCreate(false);setShowExternal(true);}}>登记外部发行资料</Button></div></Disclosure></div>{create && <Card title="新建独立发行资料"><ReleaseEditor done={updated} /></Card>}{selected !== null && !create && <ReleaseDetail key={selected + ":" + batchRevision} id={selected} bindingCandidate={bindingCandidate?.releaseID === selected ? bindingCandidate.mbid : undefined} onChange={() => setRevision(v => v + 1)} openArchive={openArchive} />}{selected!==null && !create && <Button variant="outline" aria-expanded={showExternal} onClick={()=>setShowExternal(v=>!v)}>查询 MusicBrainz 外部资料</Button>}{(showExternal || hasFrozen("discavium:musicbrainz-import")) && <section aria-label="主动外部资料审核" className="space-y-2"><Button variant="outline" disabled={hasFrozen("discavium:musicbrainz-import")} onClick={()=>setShowExternal(false)}>关闭外部资料审核</Button><MusicBrainzQuery openRelease={updated} selectedReleaseID={!create ? selected : null} selectBinding={mbid => { if (selected !== null && !create) setBindingCandidate({ releaseID: selected, mbid }); }} /></section>}</div></div></div>;
}
function SettingsPage({ initialStorage = false, returnToImport }: { initialStorage?: boolean; returnToImport?: () => void }) {
  const [storage, setStorage] = useState(initialStorage);
  return <div className="space-y-4">{returnToImport && <Button variant="outline" onClick={returnToImport}>返回导入音乐</Button>}<div className="flex flex-wrap gap-2" aria-label="系统设置分类"><Button variant={storage ? "outline" : "default"} onClick={() => setStorage(false)}>诊断与备份</Button><Button variant={storage ? "default" : "outline"} onClick={() => setStorage(true)}>存储管理</Button></div>{storage ? <StoragePage /> : <SystemDiagnostics />}</div>;
}
const tabs = ["音乐收藏", "导入音乐", "待办事项", "原始资源", "虚拟曲库", "系统设置"] as const;
function App() {
  const [tab, setTab] = useState<typeof tabs[number]>("音乐收藏");
  const [releaseID, setReleaseID] = useState<number | null>(null);
  const [pendingReleaseFilter, setPendingReleaseFilter] = useState<PendingReleaseFilter>();
  const [returnCategory, setReturnCategory] = useState<PendingCategory>();
  const [archiveID, setArchiveID] = useState<number | null>(null);
  const [resourceReturn, setResourceReturn] = useState<number>();
  const [importReview, setImportReview] = useState(false);
  const [storageFromImport, setStorageFromImport] = useState(false);
  const [importResult, setImportResult] = useState<number>();
  function openRelease(id: number) { setResourceReturn(undefined); setPendingReleaseFilter(undefined); setReleaseID(id); setTab("音乐收藏"); }
  function openPendingRelease(id: number, filter: PendingReleaseFilter) { setResourceReturn(undefined); setPendingReleaseFilter(filter); setReleaseID(id); setTab("音乐收藏"); }
  const [ungroupedPreview, setUngroupedPreview] = useState(false);
  const [fileReview, setFileReview] = useState<FileReviewFilter>("");
  function openArchive(id: number) { setResourceReturn(undefined); setFileReview(""); setUngroupedPreview(false); setArchiveID(id); setTab("原始资源"); }
  function openAssociatedArchive(id: number, from: number) { openArchive(id); setResourceReturn(from); }
  function openStorage() { setUngroupedPreview(false); setImportReview(false); setImportResult(undefined); setStorageFromImport(false); setTab("导入音乐"); }
  function configureStorage() { setStorageFromImport(true); setTab("系统设置"); }
  function openUngrouped() { setResourceReturn(undefined); setFileReview(""); setUngroupedPreview(true); setImportReview(true); setArchiveID(null); setTab("导入音乐"); }
  function openVerification(filter: FileReviewFilter = "") { setResourceReturn(undefined); setFileReview(filter); setUngroupedPreview(false); setArchiveID(null); setTab("原始资源"); }
  function returnToPending() {
    setReturnCategory(tab === "音乐收藏" ? pendingReleaseFilter : ungroupedPreview ? "ungrouped" : undefined);
    setPendingReleaseFilter(undefined); setFileReview(""); setUngroupedPreview(false); setTab("待办事项");
  }
  return <div className="app-shell">
    <header className="app-sidebar">
      <div className="flex items-center gap-2.5"><span aria-hidden="true" className="grid h-[29px] w-[29px] shrink-0 place-items-center rounded-full border-2 border-primary"><span className="h-[9px] w-[9px] rounded-full border border-primary"/></span><h1 className="text-[21px] font-semibold tracking-tight">Discavium</h1></div>
      <nav aria-label="管理入口" className="app-nav">{tabs.map(t => <button key={t} type="button" className="app-nav-item" onClick={() => { setResourceReturn(undefined); setFileReview(""); setUngroupedPreview(false); setImportReview(false); setStorageFromImport(false); setImportResult(undefined); setPendingReleaseFilter(undefined); setReturnCategory(undefined); if(t==="音乐收藏") setReleaseID(null); setTab(t); }} aria-current={tab === t ? "page" : undefined}>{t}</button>)}</nav>
    </header>
    <main className="app-main">
      {((tab === "音乐收藏" && pendingReleaseFilter) || (tab === "导入音乐" && ungroupedPreview) || (tab === "原始资源" && fileReview)) && <div className="mb-3"><Button variant="outline" onClick={returnToPending}>返回待核查业务证据</Button></div>}
      {tab === "待办事项" ? <Overview initialPendingCategory={returnCategory} openPendingRelease={openPendingRelease} openStorage={openStorage} openArchive={openArchive} openRelease={openRelease} openUngrouped={openUngrouped} openVerification={openVerification} />
      : tab === "原始资源" ? <>{resourceReturn !== undefined && <Button className="mb-3" variant="outline" onClick={() => openRelease(resourceReturn)}>返回所属发行版</Button>}<ArchivePage openRelease={openRelease} selected={archiveID} setSelected={setArchiveID} initialPreview={false} initialReview={fileReview} /></>
      : tab === "音乐收藏" ? <div className="space-y-4"><ReleasesPage openImport={openStorage} openResources={()=>{setArchiveID(null);setFileReview("");setUngroupedPreview(false);setResourceReturn(undefined);setTab("原始资源");}} key={(pendingReleaseFilter ?? "all") + ":" + (releaseID ?? "browse")} initialID={releaseID} initialFilter={pendingReleaseFilter} openArchive={openAssociatedArchive} /></div>
      : tab === "导入音乐" ? <div className="space-y-4"><header><h2 className="text-xl font-semibold">导入音乐</h2><p className="text-sm text-muted-foreground">发现原始收藏，识别发行资料，集中确认。不会移动或修改原始文件。</p></header>
        {importReview ? <ArchivePage openRelease={openRelease} selected={archiveID} setSelected={setArchiveID} initialPreview initialReview="" /> : importResult !== undefined ? <Card title="本次导入结果"><p>已登记 1 份独立原始资源，发行识别尚待完成。</p><div className="mt-3 flex flex-wrap gap-2"><Button onClick={()=>openArchive(importResult)}>继续识别已登记资源</Button><Button variant="outline" onClick={()=>{setImportResult(undefined);}}>分析其他目录</Button><Button variant="outline" onClick={()=>setTab("待办事项")}>查看待办事项</Button></div></Card> : <UngroupedPreview importMode openStorage={configureStorage} onConfirmed={setImportResult} onBatchChanged={()=>{}} openArchive={openArchive} openPending={()=>setTab("待办事项")} openCollection={()=>{setReleaseID(null);setTab("音乐收藏");}} />}</div>
      : tab === "虚拟曲库" ? <VirtualMountPage /> : <SettingsPage initialStorage={storageFromImport} returnToImport={storageFromImport ? openStorage : undefined} />}
    </main>
  </div>;
}
const root = createRoot(document.getElementById("root")!);
root.render(<p role="status" className="p-6">正在核查当前管理库恢复域…</p>);
void initializeRecoveryScope().then(() => root.render(<App />)).catch(e => {
  root.render(<main className="mx-auto max-w-xl space-y-3 p-6"><h1 className="text-xl font-semibold">无法核查管理库</h1><p role="alert">{String(e)}。为防止跨库误用旧请求，暂不开放管理操作。</p><Button onClick={() => window.location.reload()}>重新连接管理库</Button></main>);
});
