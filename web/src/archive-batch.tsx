import { reviewStorage, archiveBatchKey as batchKey, archiveRequestKey, withArchiveSubmission } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { Archive, FileEntry } from "./api";
import { Button } from "./ui";
import { Status, Table } from "./common";

export type ArchiveSource = Pick<FileEntry, "location_id" | "original_file_id" | "version_id">;
export type ReviewedArchive = { request_key: string; name: string; sources: ArchiveSource[] };
type ArchiveCreationReceipt = { request_key: string; archive: Archive; confirmed_at: string; sources: (ArchiveSource & { archive_member_id: number })[] };
export async function confirmArchive(payload: ReviewedArchive) {
  const value = await api<ArchiveCreationReceipt>("/archives/ungrouped-confirm", "POST", payload);
  if (value.request_key !== payload.request_key || !Number.isSafeInteger(value.archive.id) || value.archive.id <= 0 || value.archive.name !== payload.name.trim() || value.sources.length !== payload.sources.length || value.sources.some((v, i) => v.location_id !== payload.sources[i].location_id || v.original_file_id !== payload.sources[i].original_file_id || v.version_id !== payload.sources[i].version_id || v.archive_member_id <= 0)) throw new Error("建档凭据不匹配，保留原请求重试");
  return value;
}
export function rejectedArchive(e: unknown) {
  return e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status);
}
type Draft = { payload: ReviewedArchive; paths: string[] };
type BatchItem = Draft & { state: "waiting" | "unknown" | "rejected" | "success"; error?: string; archiveID?: number };
type Batch = { items: BatchItem[] };
const draftKey = "discavium:ungrouped-batch-draft";
const maxArchives = 100;
const maxBatchMembers = 5000;
const maxBatchBytes = 2 * 1024 * 1024;
let activeBatch = false;
export function readArchiveBatch(): Batch | null {
  try { const raw = reviewStorage.getItem(batchKey); return raw ? JSON.parse(raw) as Batch : null; } catch { return null; }
}
function readDrafts(): Draft[] {
  if (readArchiveBatch()) return [];
  try { const raw = reviewStorage.getItem(draftKey); return raw ? JSON.parse(raw) as Draft[] : []; } catch { return []; }
}
export function useArchiveBatch(onChanged: () => void, selectionBusy: boolean) {
  const [drafts, setDrafts] = useState<Draft[]>(readDrafts);
  const [batch, setBatch] = useState<Batch | null>(readArchiveBatch);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef(false);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  function stage(payload: ReviewedArchive, paths: string[]) {
    if (running.current || batch || drafts.length >= maxArchives) return false;
    const seen = new Set(drafts.flatMap(v => v.payload.sources.map(s => s.original_file_id)));
    if (payload.sources.some(s => seen.has(s.original_file_id))) {
      setError("原始文件已在另一待确认档案中，请先移除重复候选。");
      return false;
    }
    const next = [...drafts, { payload, paths }];
    if (next.reduce((n, v) => n + v.payload.sources.length, 0) > maxBatchMembers || new TextEncoder().encode(JSON.stringify(next)).length > maxBatchBytes) {
      setError("审核队列超过成员或数据预算，请先确认已审核批次。"); return false;
    }
    try { reviewStorage.setItem(draftKey, JSON.stringify(next)); }
    catch (e) { setError("未能保存审核队列：" + String(e)); return false; }
    setError("");
    setDrafts(next);
    return true;
  }
  function persist(next: Batch) {
    reviewStorage.setItem(batchKey, JSON.stringify(next));
    setBatch(next);
  }
  async function run(initial: Batch, starting = false) {
    if (running.current) return;
    if (activeBatch) { setError("原批次仍在结束当前请求，请稍后重新打开队列。"); return; }
    activeBatch = true; running.current = true; setBusy(true); setError("");
    let next = initial;
    try {
      await withArchiveSubmission(async () => {
      if (reviewStorage.getItem(archiveRequestKey) !== null) throw new Error("存在未决单档案建档请求，请先恢复原请求");
      const raw = reviewStorage.getItem(batchKey);
      if (starting ? raw !== null : raw !== JSON.stringify(initial)) {
        setBatch(readArchiveBatch());
        throw new Error("原批次已在其他标签页变化，请重新打开并核查当前记录");
      }
      // 冻结整个集合；每项发送前记 unknown，确认成功后保存凭据引用。
      persist(next);
      reviewStorage.removeItem(draftKey);
      for (let i = 0; i < next.items.length && mounted.current; i++) {
        const item = next.items[i];
        if (item.state === "success" || item.state === "rejected") continue;
        const priorUnknown = item.state === "unknown";
        const update = (value: BatchItem) => {
          const items = next.items.slice(); items[i] = value;
          const updated = { items };
          persist(updated); next = updated;
        };
        update({ ...item, state: "unknown", error: undefined });
        let receipt: ArchiveCreationReceipt;
        try { receipt = await confirmArchive(item.payload); }
        catch (e) {
          if (!priorUnknown && rejectedArchive(e)) {
            update({ ...item, state: "rejected", error: String(e) });
            continue;
          }
          update({ ...item, state: "unknown", error: String(e) });
          break;
        }
        update({ ...item, state: "success", archiveID: receipt.archive.id, error: undefined });
      }
      });
    } catch (e) { setError(String(e) + "；已保存的请求不得重新生成，请核查后继续同一批次。"); }
    finally { activeBatch = false; running.current = false; if (mounted.current) { setBusy(false); onChanged(); } }
  }
  function start() {
    if (running.current || activeBatch || selectionBusy || batch || !drafts.length) return;
    if (!window.confirm("确认按所列成员创建 " + drafts.length + " 个独立档案？逐项提交，不自动归属发行版。")) return;
    void run({ items: drafts.map(v => ({ ...v, state: "waiting" })) }, true);
  }
  const unfinished = !!batch?.items.some(v => v.state === "waiting" || v.state === "unknown");
  async function finish() {
    try {
      await withArchiveSubmission(async () => {
        const raw = reviewStorage.getItem(batchKey);
        if (!batch || raw !== JSON.stringify(batch) || unfinished) throw new Error("批次已变化或尚未完成，请核查当前记录");
        reviewStorage.removeItem(draftKey); reviewStorage.removeItem(batchKey); setBatch(null); setDrafts([]); setError("");
      });
    } catch (e) { setError(String(e)); }
  }
  const panel = <div className="mt-4 space-y-2">
    <h3 className="font-medium">多档案审核队列（{batch?.items.length ?? drafts.length}/{maxArchives}）</h3>
    <p className="text-sm text-muted-foreground">逐档案审核并加入队列（最多100个档案、5000个成员）；整批确认后逐项使用原子建档。已成功项不重做，明确拒绝项需重新审核，结果未知时暂停。未确认队列保留在当前标签页；已确认批次离开页面后不再发送新项，当前请求可能已提交。已冻结请求在同一浏览器配置及管理实例重启后可恢复；不自动执行，不是后台任务。</p>
    {!batch && drafts.length > 0 && <><Table headers={["档案", "明确成员", "操作"]} rows={drafts.map((v, i) => [v.payload.name, v.paths.join("；"), <Button variant="outline" disabled={busy} onClick={() => { const next = drafts.filter((_, j) => i !== j); try { if (next.length) reviewStorage.setItem(draftKey, JSON.stringify(next)); else reviewStorage.removeItem(draftKey); setDrafts(next); setError(""); } catch (e) { setError(String(e)); } }}>移除队列档案 #{i + 1}</Button>])} /><Button disabled={busy || selectionBusy} onClick={start}>确认整批建档</Button></>}
    {batch && <><Table headers={["档案", "成员数", "结果", "档案 ID", "错误"]} rows={batch.items.map(v => [v.payload.name, v.payload.sources.length, ({ waiting: "待执行", unknown: "结果未知", rejected: "明确拒绝", success: "成功" })[v.state], v.archiveID ?? "—", v.error ?? "—"])} />
    {unfinished ? <Button disabled={busy} onClick={() => void run(readArchiveBatch() ?? batch)}>继续同一建档批次</Button> : <Button disabled={busy} variant="outline" onClick={() => void finish()}>结束批次并重新审核</Button>}</>}
    <Status error={error} loading={busy} />
  </div>;
  return { stage, panel, locked: busy || !!batch, hasDrafts: drafts.length > 0, full: drafts.length >= maxArchives, reserved: new Set(drafts.flatMap(v => v.payload.sources.map(s => s.original_file_id))) };
}
