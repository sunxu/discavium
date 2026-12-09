import { reviewStorage } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import { Button } from "./ui";
import { Status, Table, TechnicalEvidence } from "./common";

type Difference = { field: string; track_id?: number; disc_number?: number; track_number?: number; external_track?: string; managed: string | null; source_value: string | null; mode: string; state: string; selectable: boolean; value_history_id: number | null; mode_history_id: number | null };
type Preview = { release_id: number; fetched_at: string; source: { id: string; title: string }; fields: Difference[]; token: string };
type Request = { release_id: number; request_key: string; release_mbid: string; token: string; fields: string[] };
type Receipt = { release_id: number; request_key: string; namespace: string; license: string; confirmed_at: string; preview: Preview; adopted: { field: string; value_history_id: number; credit_history_ids?: number[] }[] };
const names: Record<string, string> = { title: "标题", release_date: "发行日期", label: "厂牌", catalog_number: "目录号", release_credits: "发行版完整有序署名" };
function fieldName(v: Difference | undefined, field: string) { return v?.track_id ? "碟 " + (v.disc_number ?? "未知") + " · 曲 " + (v.track_number ?? "未知") + (field.startsWith("track_credits:") ? " 完整有序署名" : " 标题") : names[field] ?? field; }
const states: Record<string, string> = { position_conflict: "碟轨位置冲突，待审核", source_structure_incomplete: "外部碟轨资料不完整，待复核", artist_unmapped: "Artist 身份尚未明确对应", incomplete_credits: "来源署名不完整", local_role_present: "本地角色需独立审核", equal: "相同", local_unknown: "本地未知", source_unknown: "来源未知", source_more_precise: "来源精度更高", source_less_precise: "来源精度较低", equivalent_expression: "等价表达", ambiguous: "多值歧义", unsupported: "不支持", different: "不同" };
function readPending(key: string, releaseID: number, mbid: string): Request | null {
  try {
    const raw = reviewStorage.getItem(key);
    if (!raw) return null;
    const v = JSON.parse(raw) as Request;
    return v.release_id === releaseID && v.release_mbid === mbid && typeof v.request_key === "string" && typeof v.token === "string" && Array.isArray(v.fields) ? v : null;
  } catch { return null; }
}
function ReceiptView({ value }: { value: Receipt }) {
  return <div className="space-y-2">
    <p>历史来源 MusicBrainz · {value.license} · 获取 {value.preview.fetched_at} · 确认 {value.confirmed_at}。不代表当前生效值。</p>
    <p className="break-all text-sm">发行 MBID：{value.preview.source.id}；请求：{value.request_key}；审核令牌：{value.preview.token}</p>
    <Table headers={["采用字段", "审核时原值", "采用值", "历史 ID"]} rows={value.adopted.map(v => { const row = value.preview.fields.find(r => r.field === v.field); return [fieldName(row, v.field), row?.managed ?? "未知", row?.source_value ?? "未知", v.credit_history_ids?.join("、") ?? v.value_history_id]; })} />
    <details><summary>查看原始白名单证据</summary><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(value.preview.source, null, 2)}</pre></details>
  </div>;
}
export function MusicBrainzFieldEvidence({ releaseID, requestKey }: { releaseID: number; requestKey: string }) {
  const [value, setValue] = useState<Receipt>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function read() {
    setBusy(true); setError("");
    try {
      const result = await api<Receipt>("/releases/" + releaseID + "/musicbrainz-fields/" + encodeURIComponent(requestKey));
      if (result.release_id !== releaseID || result.request_key !== requestKey) throw new Error("来源凭据不匹配");
      setValue(result);
    } catch (e) { setError(String(e)); }
    finally { setBusy(false); }
  }
  return <div className="space-y-1"><p>明确采用 MusicBrainz · <span className="break-all">{requestKey}</span></p><Button type="button" variant="outline" disabled={busy} onClick={() => void read()}>查看字段采用凭据</Button><Status error={error} loading={busy} />{value && <ReceiptView value={value} />}</div>;
}
export function MusicBrainzFieldReview({ releaseID, mbid, onChange }: { releaseID: number; mbid: string; onChange: () => void }) {
  const key = "discavium:musicbrainz-fields:" + releaseID;
  const [preview, setPreview] = useState<Preview>();
  const [selected, setSelected] = useState<string[]>([]);
  const [pending, setPending] = useState<Request | null>(() => readPending(key, releaseID, mbid));
  const [receipt, setReceipt] = useState<Receipt>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  async function perform(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const c = new AbortController();
    active.current = c; setBusy(true); setError("");
    try { await task(c.signal); } catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (active.current === c) { active.current = null; setBusy(false); } }
  }
  function compare() {
    if (pending || busy) return;
    setPreview(undefined); setSelected([]); setReceipt(undefined);
    void perform(async signal => {
      await api("/musicbrainz/lookup", "POST", { id: mbid }, signal);
      const v = await api<Preview>("/musicbrainz/field-preview", "POST", { release_id: releaseID, release_mbid: mbid }, signal);
      if (v.release_id !== releaseID || v.source.id !== mbid) throw new Error("比较证据不匹配");
      setPreview(v);
    });
  }
  function send(input: Request) {
    void perform(async signal => {
      reviewStorage.setItem(key, JSON.stringify(input)); setPending(input);
      try {
        const out = await api<Receipt>("/musicbrainz/field-confirm", "POST", input, signal);
        if (out.release_id !== releaseID || out.request_key !== input.request_key || out.preview.source.id !== mbid || out.preview.token !== input.token ||
            JSON.stringify(out.adopted.map(v => v.field).sort()) !== JSON.stringify([...input.fields].sort())) throw new Error("采用凭据不匹配，保留原请求");
        reviewStorage.removeItem(key); setPending(null); setPreview(undefined); setSelected([]); setReceipt(out); onChange();
      } catch (e) {
        if (e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status)) {
          reviewStorage.removeItem(key); setPending(null); setPreview(undefined); setSelected([]);
        }
        throw e;
      }
    });
  }
  function confirm() {
    if (!preview || !selected.length || pending || busy) return;
    if (!window.confirm("确认仅采用所选字段：" + selected.map(v => fieldName(preview.fields.find(r => r.field === v), v)).join("、") + "？所选完整署名将替换当前有序列表；未选字段保留；选中的明确清除状态将解除。其他未保存编辑不会提交。")) return;
    send({ release_id: releaseID, request_key: crypto.randomUUID(), release_mbid: mbid, token: preview.token, fields: selected });
  }
  return <div className="space-y-2 border-t border-border pt-3">
    <h3 className="font-medium">MusicBrainz 字段审核</h3>
    <p className="text-sm">仅比较已绑定的发行。请先在外部文字查询区明确启用来源。查询可复用会话缓存，不自动采用，不改变身份或收藏。</p><TechnicalEvidence>发行 MBID：{mbid}</TechnicalEvidence>
    <Button type="button" variant="outline" disabled={busy || !!pending} onClick={compare}>查询并比较外部字段</Button>
    {busy && !pending && <Button type="button" variant="outline" onClick={() => active.current?.abort()}>取消字段查询</Button>}
    <Status error={error} loading={busy} />
    {pending && <div><p>已冻结字段采用请求：{pending.request_key}。响应不确定时仅重试同一请求，支持离线恢复。</p><Button disabled={busy} onClick={() => send(pending)}>重试同一字段采用请求</Button></div>}
    {preview && !pending && <>
      <p>获取时间：{preview.fetched_at}。未知、低精度、多值歧义不允许采用；默认不选择任何字段；每次最多32项。曲目仅使用已有精确身份及一致碟轨位置，不按同名匹配。</p>
      <Table headers={["字段", "当前管理值", "外部值", "差异 / 状态", "明确选择"]} rows={preview.fields.map(v => [fieldName(v, v.field), v.managed ?? "未知", v.source_value ?? "未知", (states[v.state] ?? v.state) + (v.mode === "cleared" ? " / 当前明确清除" : ""), <input type="checkbox" aria-label={"采用外部" + fieldName(v, v.field)} disabled={!v.selectable || busy || (!selected.includes(v.field) && selected.length >= 32)} checked={selected.includes(v.field)} onChange={e => setSelected(old => e.target.checked ? [...old, v.field] : old.filter(x => x !== v.field))} />])} />
      <Button disabled={busy || selected.length === 0} onClick={confirm}>确认采用所选外部字段</Button>
    </>}
    {receipt && <><p role="status">已确认采用 {receipt.adopted.length} 项外部字段</p><ReceiptView value={receipt} /></>}
  </div>;
}
