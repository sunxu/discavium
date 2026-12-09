import { reviewStorage } from "./recovery-storage";
import { useRef, useState } from "react";
import { api, APIError } from "./api";
import type { BatchRequest, ParentRequest, BatchPreview, ParentPreview, BatchReceipt, BatchSummary, BatchHistoryRefs, Disc, Track, EffectiveField, CoverView, CoverChange } from "./api";
import { Field, Paged, Status, Table, optionalNumber, optionalText, useLoad } from "./common";
import { Button, Card, Input } from "./ui";
import { CreditFields, creditPayload } from "./release-operations";
import type { CreditDraft } from "./release-operations";
import { ListEditor } from "./metadata-panel";
import { MusicBrainzInitialEvidence } from "./musicbrainz-initial-evidence";
import { CUEInitialEvidence } from "./cue-initial-evidence";
import { MusicBrainzFieldEvidence } from "./musicbrainz-fields";

const fields: Record<string, string> = { title: "标题", edition: "版本说明", release_date: "发行日期", label: "厂牌", catalog_number: "目录号", number: "规范编号", raw_number: "原始编号", declared_total: "声明总数", genres: "流派", composers: "作曲家", comment: "备注", credits: "署名", cover: "封面" };
const choices = { track: ["title", "number", "raw_number", "genres", "composers", "comment", "credits", "cover"], release: ["title", "edition", "release_date", "label", "catalog_number", "declared_total", "genres", "composers", "comment", "credits", "cover"], disc: ["number", "raw_number", "declared_total"] };
const ops: Record<string, string> = { set: "设置管理值", cleared: "明确清除", default: "恢复默认", inherit: "显式继承" };
const kinds: Record<string, string> = { release: "发行版", disc: "碟片", track: "曲目" };
const conflicts: Record<string, string> = { duplicate_batch_number: "同碟重复编号", number_occupied: "编号已占用", exceeds_declared_total: "超过声明总数", below_existing_number: "总数小于已登记编号" };
type Scope = keyof typeof choices;
type Preview = { kind: "track"; data: BatchPreview } | { kind: "parent"; data: ParentPreview };
type Pending = { kind: "track" | "parent"; payload: { request_key: string; token: string; request: BatchRequest | ParentRequest } };

function show(v: unknown) { return v == null ? "未知/无" : JSON.stringify(v); }
function projection(v: EffectiveField) {
  return <div key={v.field} className="space-y-1"><p>{v.field} · {ops[v.mode] ?? v.mode}</p><p>管理：{show(v.managed)}</p><p>生效：{show(v.value)}</p><p>{v.inherited ? "继承" : "归属"} {kinds[v.owner_kind]} #{v.owner_id} · {v.origin}{v.change_id ? " · 历史 #" + v.change_id : ""}</p>{v.source && <p>来源版本 #{v.source.content_version_id} · 成员 #{v.source.archive_member_id}</p>}{v.musicbrainz_initial && <MusicBrainzInitialEvidence source={v.musicbrainz_initial} kind={v.owner_kind} id={v.owner_id} field={v.owner_field} />}{v.cue_initial && <CUEInitialEvidence source={v.cue_initial}/>}{v.external_request_key && <MusicBrainzFieldEvidence releaseID={v.owner_id} requestKey={v.external_request_key} />}{v.credit_evidence?.length ? <div><p>署名历史：{v.credit_evidence.map(x => x.id).join(", ")}</p>{v.credit_evidence.map(c => c.cue_initial && <CUEInitialEvidence key={c.id} source={c.cue_initial}/>)}</div> : null}</div>;
}
function coverProjection(v: CoverView) {
  return <div><p>{v.inherited ? "继承" : "归属"} {kinds[v.owner_kind]} #{v.owner_id} · {v.current.mode}</p><p>本地选择 #{v.current.id || "—"}；生效图片 #{v.effective.image?.id ?? "—"}</p>{v.effective.image && <img alt="预览生效封面" className="max-h-20" src={"/api/cover-images/" + v.effective.image.id} />}<p>{v.effective.source_kind ?? "无来源"}{v.effective.source && " · 版本 #" + v.effective.source.content_version_id}</p></div>;
}
function hasConflict(v: Preview) { return v.kind === "parent" ? v.data.conflicts.length > 0 : v.data.items.some(x => !!x.number_check?.conflicts.length); }
export function PreviewTable({ preview }: { preview: Preview }) {
  return <div className="space-y-2"><h3 className="font-medium">批次影响预览（{preview.data.items.length} 个对象）</h3>
    {preview.kind === "parent" && preview.data.conflicts.length > 0 && <p role="alert">{preview.data.conflicts.map(x => conflicts[x] ?? x).join("；")}</p>}
    <Table headers={["对象", "修改前", "修改后", "检查"]} rows={preview.kind === "track" ? preview.data.items.map(v => [ "曲目 #" + v.track_id + " · 碟片 #" + v.disc_id, v.cover_before ? coverProjection(v.cover_before) : projection(v.before), v.cover_after ? coverProjection(v.cover_after) : projection(v.after), v.number_check?.conflicts.length ? <span role="alert">{v.number_check.conflicts.map(x => conflicts[x] ?? x).join("；")}{v.number_check.occupant_id && " · 占位 #" + v.number_check.occupant_id}</span> : "无已知冲突" ]) : preview.data.items.map(v => [kinds[v.kind] + " #" + v.id, v.cover_before ? coverProjection(v.cover_before) : v.before.map(projection), v.cover_after ? coverProjection(v.cover_after) : v.after.map(projection), v.changed ? "受影响" : "不受影响"])} />
    <p className="text-xs text-muted-foreground">预览凭据：{preview.data.token}</p>
  </div>;
}

function refText(refs: BatchHistoryRefs) {
  const ids = (a?: number | null, b?: number | null, c?: number | null) => [a, b, c].map(v => v ?? "—").join(" → ");
  return <div><p>字段历史：{ids(refs.before_value_id, refs.after_value_id, refs.restore_value_id)}</p><p>状态历史：{ids(refs.before_mode_id, refs.after_mode_id, refs.restore_mode_id)}</p>{(refs.before_cover_id || refs.after_cover_id || refs.restore_cover_id) && <p>封面历史：{ids(refs.before_cover_id, refs.after_cover_id, refs.restore_cover_id)}</p>}{refs.before_credits && <p>署名历史：{[refs.before_credits, refs.after_credits, refs.restored_credits].map(v => v ? "[" + v.active_ids.join(", ") + "]" : "—").join(" → ")}</p>}</div>;
}
export function Receipt({ receipt: v }: { receipt: BatchReceipt }) {
  const req = v.parent?.request ?? v.request;
  return <div className="space-y-2"><h3 className="font-medium">批次凭据 #{v.id}</h3><p>{fields[req.field] ?? req.field} · {ops[req.operation] ?? req.operation} · {v.restored_at ? "已恢复" : "已确认"}</p><p>请求值：{show(req.value)}；确认：{v.confirmed_at}{v.restored_at && "；恢复：" + v.restored_at}</p>
    {v.parent ? <><p>{kinds[v.parent.request.kind]} #{v.parent.request.parent_id}；确认时影响范围 {v.parent.impact.length} 个对象</p>{refText(v.parent)}<Table headers={["对象", "确认时影响"]} rows={v.parent.impact.map(x => [kinds[x.kind] + " #" + x.id, x.changed ? "受影响" : "不受影响"])} /></> : <Table headers={["曲目", "实际变更", "原/新/恢复历史"]} rows={v.items.map(x => [x.track_id, x.changed ? "已修改" : "无变化", refText(x)])} />}
  </div>;
}

function BatchContent({ releaseID, onChange }: { releaseID: number; onChange: () => void }) {
  const path = "/releases/" + releaseID + "/metadata";
  const storageKey = "discavium:batch-confirm:" + releaseID;
  const [pending, setPending] = useState<Pending | null>(() => { try { const raw = reviewStorage.getItem(storageKey); return raw ? JSON.parse(raw) as Pending : null; } catch { return null; } });
  const [scope, setScope] = useState<Scope>("track");
  const [disc, setDisc] = useState<Disc | null>(null);
  const [selected, setSelected] = useState<Track[]>([]);
  const [field, setField] = useState("title");
  const [op, setOp] = useState("set");
  const [raw, setRaw] = useState("");
  const [list, setList] = useState<string[] | null>(null);
  const [credits, setCredits] = useState<CreditDraft[]>([]);
  const [coverID, setCoverID] = useState<number | null>(null);
  const [preview, setPreview] = useState<Preview>();
  const [receipt, setReceipt] = useState<BatchReceipt>();
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inFlight = useRef(false);
  const locked = busy || pending !== null;
  function invalidate() { setPreview(undefined); setError(""); }
  function resetField(v: string) { setField(v); setOp("set"); setRaw(""); setList(null); setCredits([]); setCoverID(null); invalidate(); }
  function value(): unknown {
    if (field === "genres" || field === "composers") return list;
    if (field === "credits") return creditPayload(credits);
    if (field === "cover") { if (coverID === null) throw new Error("请选择发行版封面历史"); return coverID; }
    if (field === "number" || field === "declared_total") return optionalNumber(raw);
    return optionalText(raw);
  }
  async function loadPreview() {
    if (inFlight.current || pending) return;
    inFlight.current = true; setBusy(true); invalidate();
    try {
      const edit = { field, operation: op, ...(op === "set" ? { value: value() } : {}) };
      if (scope === "track") {
        const data = await api<BatchPreview>(path + "/batch-preview", "POST", { ...edit, track_ids: selected.map(x => x.id) });
        setPreview({ kind: "track", data });
      } else {
        const data = await api<ParentPreview>(path + "/parent-preview", "POST", { ...edit, kind: scope, parent_id: scope === "release" ? releaseID : disc?.id });
        setPreview({ kind: "parent", data });
      }
    } catch (e) { setError(String(e)); } finally { inFlight.current = false; setBusy(false); }
  }
  function refresh(v: BatchReceipt) { setReceipt(v); setRevision(x => x + 1); setPreview(undefined); setDisc(null); setSelected([]); onChange(); }
  async function send(frozen: Pending) {
    if (inFlight.current) return;
    inFlight.current = true; setBusy(true); setError("");
    const retrying = pending !== null;
    let responded = false;
    try {
      reviewStorage.setItem(storageKey, JSON.stringify(frozen)); setPending(frozen);
      const v = await api<BatchReceipt>(path + (frozen.kind === "track" ? "/batch-confirm" : "/parent-confirm"), "POST", frozen.payload);
      responded = true;
      if (v.release_id !== releaseID || v.request_key !== frozen.payload.request_key || v.token !== frozen.payload.token || (!!v.parent !== (frozen.kind === "parent"))) throw new Error("批次凭据不匹配，保留原请求");
      reviewStorage.removeItem(storageKey); setPending(null); refresh(v);
    } catch (e) {
      if (!retrying && !responded && e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status)) { reviewStorage.removeItem(storageKey); setPending(null); setPreview(undefined); }
      setError(String(e));
    } finally { inFlight.current = false; setBusy(false); }
  }
  async function history(id: number, restore: boolean) {
    if (inFlight.current || pending) return;
    if (restore && !window.confirm("确认恢复本批次？若目标已有后续编辑将拒绝；父级按当前继承生效。其他详情会刷新，请先保存草稿。")) return;
    inFlight.current = true; setBusy(true); setError("");
    try {
      const v = await api<BatchReceipt>(path + "/batches/" + id + (restore ? "/restore" : ""), restore ? "POST" : "GET", restore ? {} : undefined);
      if (restore) refresh(v); else setReceipt(v);
    } catch (e) { setError(String(e)); } finally { inFlight.current = false; setBusy(false); }
  }
  function chooseTrack(t: Track) {
    setSelected(old => old.some(v => v.id === t.id) ? old.filter(v => v.id !== t.id) : old.length < 100 ? [...old, t] : old);
    invalidate();
  }
  return <div className="space-y-4">
    <p className="text-sm text-muted-foreground">单一发行版、单字段、最多 100 条曲目。父级预览完整枚举后代，超限拒绝。先预览，再确认；不会改写音频原件。</p>
    <fieldset disabled={locked} className="space-y-3 disabled:opacity-70">
      <Field label="批次目标"><select className="rounded border border-border p-2" value={scope} onChange={e => { const v = e.target.value as Scope; setScope(v); setDisc(null); setSelected([]); resetField(choices[v][0]); }}><option value="track">选中曲目</option><option value="release">发行版父级</option><option value="disc">碟片父级</option></select></Field>
      {scope !== "release" && <><Paged<Disc> key={"disc:" + revision} path={"/releases/" + releaseID + "/discs"} id={x => x.id} headers={["碟片 ID", "编号", "选择"]} cells={x => [x.id, x.number ?? "未知", <Button variant="outline" onClick={() => { setDisc(x); invalidate(); }}>选择碟片 #{x.id}</Button>]} />{disc && <p>当前碟片 #{disc.id}</p>}</>}
      {scope === "track" && disc && <Paged<Track> key={disc.id + ":" + revision} path={"/discs/" + disc.id + "/tracks"} id={x => x.id} headers={["曲目 ID", "轨号", "标题", "选择"]} cells={x => [x.id, x.number ?? "未知", x.title ?? "未知", <label className="flex gap-2"><input type="checkbox" aria-label={"选择批次曲目 #" + x.id} checked={selected.some(v => v.id === x.id)} disabled={selected.length >= 100 && !selected.some(v => v.id === x.id)} onChange={() => chooseTrack(x)} />选择</label>]} />}
      {scope === "track" && <><h3>已选曲目（{selected.length}/100）</h3><Table headers={["曲目", "碟片", "标题", "操作"]} rows={selected.map(x => [x.id, x.disc_id, x.title ?? "未知", <Button variant="outline" onClick={() => chooseTrack(x)}>移除曲目 #{x.id}</Button>])} /></>}
      <Field label="批次字段"><select className="rounded border border-border p-2" value={field} onChange={e => resetField(e.target.value)}>{choices[scope].map(x => <option key={x} value={x}>{fields[x]}</option>)}</select></Field>
      <Field label="批次操作"><select className="rounded border border-border p-2" value={op} onChange={e => { setOp(e.target.value); invalidate(); }}>{["set", "cleared", "default", ...(scope === "track" && ["genres", "composers", "credits"].includes(field) ? ["inherit"] : [])].map(x => <option key={x} value={x}>{ops[x]}</option>)}</select></Field>
      {op === "set" && (field === "genres" || field === "composers" ? <ListEditor label={"批次" + fields[field]} value={list} setValue={v => { setList(v); invalidate(); }} busy={locked} /> : field === "credits" ? <CreditFields rows={credits} setRows={v => { setCredits(v); invalidate(); }} busy={locked} /> : field === "cover" ? <><Paged<CoverChange> path={"/releases/" + releaseID + "/cover/history"} id={v => v.id} headers={["历史 ID", "原图", "选择"]} cells={v => [v.id, v.image ? <img alt={"封面 #" + v.id} className="max-h-16" src={"/api/cover-images/" + v.image.id} /> : "—", <Button variant="outline" disabled={v.mode !== "selected" || !v.image} onClick={() => { setCoverID(v.id); invalidate(); }}>选择封面历史 #{v.id}</Button>]} /><p>已选封面历史 #{coverID ?? "—"}</p></> : <Field label="批次新值（空为未知）"><Input value={raw} onChange={e => { setRaw(e.target.value); invalidate(); }} /></Field>)}
      <Button disabled={locked || (scope === "track" && selected.length === 0) || (scope === "disc" && !disc)} onClick={() => void loadPreview()}>预览批次影响</Button>
    </fieldset>
    <Status error={error} loading={busy} />
    {preview && !pending && <><PreviewTable preview={preview} /><Button disabled={locked || hasConflict(preview)} onClick={() => { if (window.confirm("确认提交所示批次？其他详情会刷新，请先保存草稿。")) void send({ kind: preview.kind, payload: { request_key: crypto.randomUUID(), token: preview.data.token, request: preview.data.request } }); }}>确认批次</Button></>}
    {pending && <div className="space-y-2 rounded border border-border p-3"><h3>已冻结批次请求</h3><p>请求键：{pending.payload.request_key}</p><p>{fields[pending.payload.request.field]} · {ops[pending.payload.request.operation]} · {show(pending.payload.request)}</p><p>结果不确定时不得换键重提。</p><Button disabled={busy} onClick={() => void send(pending)}>重试同一批次请求</Button></div>}
    <h3 className="font-medium">批次历史</h3>
    <Paged<BatchSummary> key={revision} path={path + "/batches"} id={v => v.id} headers={["批次", "类型", "字段", "操作", "状态", "详情"]} cells={v => [v.id, v.kind === "parent" ? "父级" : "曲目", fields[v.field] ?? v.field, ops[v.operation] ?? v.operation, v.restored_at ? "已恢复" : "已确认", <Button variant="outline" disabled={locked} onClick={() => void history(v.id, false)}>查看批次 #{v.id}</Button>]} />
    {receipt && <><Receipt receipt={receipt} />{receipt.release_batch_id ? <p>属于跨发行批次 #{receipt.release_batch_id}，请在发行版页的跨发行批次历史中整批恢复。</p> : <Button variant="outline" disabled={locked || receipt.restored_at !== null} onClick={() => void history(receipt.id, true)}>恢复批次 #{receipt.id}</Button>}</>}
  </div>;
}

export function BatchPanel({ releaseID, onChange }: { releaseID: number; onChange: () => void }) {
  const [open, setOpen] = useState(() => { try { return reviewStorage.getItem("discavium:batch-confirm:" + releaseID) !== null; } catch { return false; } });
  const [loaded, setLoaded] = useState(open);
  return <Card title="批量编辑及影响预览"><Button variant="outline" onClick={() => { setLoaded(true); setOpen(v => !v); }}>{open ? "收起批量编辑" : "展开批量编辑"}</Button>{loaded && <div hidden={!open}><BatchContent releaseID={releaseID} onChange={onChange} /></div>}</Card>;
}
