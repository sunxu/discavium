import { reviewStorage } from "./recovery-storage";
import { useRef, useState } from "react";
import { api, APIError } from "./api";
import type { Release, ReleaseBatchRequest, ReleaseBatchPreview, ReleaseBatchConfirm, ReleaseBatchReceipt, ReleaseBatchSummary } from "./api";
import { Field, Paged, Status, Table } from "./common";
import { Button, Card, Input } from "./ui";
import { PreviewTable, Receipt } from "./batch-panel";

const path = "/release-batches";
const storageKey = "discavium:release-batch-confirm";
const labels: Record<string, string> = { release_date: "发行日期", label: "厂牌", catalog_number: "目录号" };
const operations: Record<string, string> = { set: "设置管理值", cleared: "明确清除", default: "恢复默认" };
const selectionKey = (ids: number[]) => [...ids].sort((a, b) => a - b).join(",");
function readPending(): ReleaseBatchConfirm | null {
  try {
    const raw = reviewStorage.getItem(storageKey);
    if (!raw) return null;
    const v = JSON.parse(raw) as ReleaseBatchConfirm;
    return typeof v.request_key === "string" && typeof v.token === "string" && Array.isArray(v.request.release_ids) ? v : null;
  } catch { return null; }
}
export function ReleaseBatchPanel({ selected, remove, openRelease, onChange }: { selected: Release[]; remove: (id: number) => void; openRelease: (id: number) => void; onChange: () => void }) {
  const [open, setOpen] = useState(() => readPending() !== null);
  const [pending, setPending] = useState(readPending);
  const [field, setField] = useState("release_date");
  const [operation, setOperation] = useState("set");
  const [value, setValue] = useState("");
  const [preview, setPreview] = useState<ReleaseBatchPreview>();
  const [receipt, setReceipt] = useState<ReleaseBatchReceipt>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const inFlight = useRef(false);
  const request: ReleaseBatchRequest = { release_ids: selected.map(r => r.id).sort((a, b) => a - b), field, operation, ...(operation === "set" ? { value: value.trim() ? value : null } : {}) };
  const currentPreview = preview && selectionKey(preview.request.release_ids) === selectionKey(request.release_ids) ? preview : undefined;
  const locked = busy || !!pending;
  async function run(action: () => Promise<void>) {
    if (inFlight.current) return;
    inFlight.current = true; setBusy(true); setError("");
    try { await action(); } catch (e) { setError(String(e)); }
    finally { inFlight.current = false; setBusy(false); }
  }
  function refresh(v: ReleaseBatchReceipt) {
    setReceipt(v); setPreview(undefined); setRevision(x => x + 1); onChange();
  }
  function loadPreview() {
    if (pending || !selected.length) return;
    setPreview(undefined);
    void run(async () => {
      const v = await api<ReleaseBatchPreview>(path + "/preview", "POST", request);
      if (selectionKey(v.request.release_ids) !== selectionKey(request.release_ids) || v.request.field !== request.field || v.request.operation !== request.operation) throw new Error("跨发行预览范围不匹配");
      setPreview(v);
    });
  }
  function send(input: ReleaseBatchConfirm) {
    const retrying = !!pending;
    void run(async () => {
      reviewStorage.setItem(storageKey, JSON.stringify(input)); setPending(input);
      let responded = false;
      try {
        const v = await api<ReleaseBatchReceipt>(path + "/confirm", "POST", input);
        responded = true;
        if (v.request_key !== input.request_key || v.token !== input.token || selectionKey(v.request.release_ids) !== selectionKey(input.request.release_ids)) throw new Error("跨发行批次凭据不匹配，保留原请求");
        reviewStorage.removeItem(storageKey); setPending(null); refresh(v);
      } catch (e) {
        if (!retrying && !responded && e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status)) { reviewStorage.removeItem(storageKey); setPending(null); setPreview(undefined); }
        throw e;
      }
    });
  }
  function history(id: number, restore: boolean) {
    if (pending || busy) return;
    if (restore && !window.confirm("确认整批恢复跨发行批次 #" + id + "？任何已修改目标存在后续编辑时整批拒绝。请先保存其他编辑草稿。")) return;
    void run(async () => {
      const v = await api<ReleaseBatchReceipt>(path + "/" + id + (restore ? "/restore" : ""), restore ? "POST" : "GET", restore ? {} : undefined);
      if (v.id !== id) throw new Error("跨发行历史凭据不匹配");
      if (restore) refresh(v); else setReceipt(v);
    });
  }
  if (!open) return <div className="mt-3 flex flex-wrap gap-2">{selected.length > 0 && <Button onClick={()=>setOpen(true)}>编辑所选（{selected.length}）</Button>}<Button variant="outline" onClick={()=>setOpen(true)}>批量编辑历史</Button></div>;
  return <Card title="跨发行版批量元数据">
    <Button variant="outline" disabled={locked} onClick={() => setOpen(false)}>收起跨发行批量编辑</Button>
    {open && <div className="space-y-3">
      <p>在上方发行列表明确勾选，跨页及搜索保留选择。最多 20 个发行版、500 个影响对象；单发行的既有上限仍生效。不改变身份、关联或原件。</p>
      <h3>已选发行版（{selected.length}/20）</h3>
      <Table headers={["ID", "标题", "版本", "操作"]} rows={selected.map(r => [r.id, r.title, r.edition ?? "未知", <Button variant="outline" disabled={locked} onClick={() => remove(r.id)}>移除发行版 #{r.id}</Button>])} />
      <fieldset disabled={locked} className="space-y-2">
        <Field label="跨发行批次字段"><select value={field} onChange={e => { setField(e.target.value); setPreview(undefined); }}>{Object.entries(labels).map(([k,v]) => <option key={k} value={k}>{v}</option>)}</select></Field>
        <Field label="跨发行批次操作"><select value={operation} onChange={e => { setOperation(e.target.value); setPreview(undefined); }}>{Object.entries(operations).map(([k,v]) => <option key={k} value={k}>{v}</option>)}</select></Field>
        {operation === "set" && <Field label="跨发行批次新值（空为未知）"><Input value={value} onChange={e => { setValue(e.target.value); setPreview(undefined); }} /></Field>}
        <Button disabled={!selected.length || locked} onClick={loadPreview}>预览跨发行批次</Button>
      </fieldset>
      <Status error={error} loading={busy} />
      {currentPreview && !pending && <>
        <p>完整影响：{currentPreview.object_count} 个对象，其中 {currentPreview.changed_count} 个发生变化。</p>
        {currentPreview.items.map(item => <details key={item.release.id} open><summary>发行版 #{item.release.id} · {item.release.title}</summary><PreviewTable preview={{ kind: "parent", data: item.impact }} /></details>)}
        <Button disabled={locked || currentPreview.items.some(x => x.impact.conflicts.length > 0)} onClick={() => { if (window.confirm("确认整批提交所示 " + currentPreview.items.length + " 个发行版？请先保存其他编辑草稿。")) send({ request_key: crypto.randomUUID(), token: currentPreview.token, request: currentPreview.request }); }}>确认跨发行批次</Button>
      </>}
      {pending && <div><p>已冻结跨发行批次请求：{pending.request_key}</p><p>原请求：{JSON.stringify(pending.request)}。响应不确定时只重试原请求，列表勾选不改变该请求。</p><Button disabled={busy} onClick={() => send(pending)}>重试同一跨发行批次</Button></div>}
      <h3>跨发行批次历史</h3>
      <Paged<ReleaseBatchSummary> key={revision} path={path} id={v => v.id} headers={["批次", "发行数", "字段", "操作", "状态", "详情"]} cells={v => [v.id, v.release_count, labels[v.field], operations[v.operation], v.restored_at ? "已恢复" : "已确认", <Button variant="outline" disabled={locked} onClick={() => history(v.id, false)}>查看跨发行批次 #{v.id}</Button>]} />
      {receipt && <><h3>跨发行批次凭据 #{receipt.id}</h3><p>{receipt.restored_at ? "已恢复" : "已确认"} · {receipt.members.length} 个发行版 · {receipt.confirmed_at}</p>{receipt.members.map(v => <details key={v.id} open><summary>发行版 #{v.release_id}</summary><Button variant="outline" disabled={busy} onClick={() => openRelease(v.release_id)}>打开成员发行版 #{v.release_id}</Button><Receipt receipt={v} /></details>)}<Button variant="outline" disabled={locked || !!receipt.restored_at} onClick={() => history(receipt.id, true)}>恢复跨发行批次 #{receipt.id}</Button></>}
    </div>}
  </Card>;
}
