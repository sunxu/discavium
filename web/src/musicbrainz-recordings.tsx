import { reviewStorage } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import { Button } from "./ui";
import { Status, Table, TechnicalEvidence } from "./common";

type Candidate = { track_id: number; track_mbid: string; track_title: string | null; disc_number: number | null; track_number: number | null; source: { id: string; title: string }; existing: { id: number; title: string } | null; current_links: { id: number; recording_id: number; position: number }[]; state: string; selectable: boolean };
type Preview = { release_id: number; release_mbid: string; fetched_at: string; candidates: Candidate[]; token: string };
type Request = { release_id: number; request_key: string; release_mbid: string; token: string; track_ids: number[] };
type Receipt = { release_id: number; request_key: string; namespace: string; license: string; confirmed_at: string; preview: Preview; applied: { track_id: number; recording_id: number; recording_mbid: string; link_id: number; created: boolean }[] };
const states: Record<string,string> = { position_conflict: "碟轨位置冲突", recording_evidence_conflict: "录音证据冲突", already_linked: "已有精确关系", local_recording_conflict: "已有人工或组合关系，需独立处理", reuse_exact_recording: "复用精确录音身份", new_recording: "新建独立录音" };
const pendingKey = (releaseID: number) => "discavium:musicbrainz-recording:" + releaseID;
function readPending(releaseID: number): Request | null {
  try {
    const raw = reviewStorage.getItem(pendingKey(releaseID));
    if (!raw) return null;
    const v = JSON.parse(raw) as Request;
    return v.release_id === releaseID && typeof v.release_mbid === "string" && typeof v.request_key === "string" && typeof v.token === "string" && Array.isArray(v.track_ids) ? v : null;
  } catch { return null; }
}
function ReceiptView({ value }: { value: Receipt }) {
  return <div className="space-y-2"><p>MusicBrainz · {value.license} · 获取 {value.preview.fetched_at} · 确认 {value.confirmed_at}。历史凭据不代表关系当前活动，不证明 PCM 或收藏。</p><p className="break-all text-sm">发行 MBID：{value.preview.release_mbid}；请求：{value.request_key}</p>
    <Table headers={["曲目", "录音身份", "确认时操作", "关系 ID"]} rows={value.applied.map(v => [v.track_id, "#" + v.recording_id + " · " + v.recording_mbid, v.created ? "新建" : "复用", v.link_id])} />
    <details><summary>查看录音审核证据</summary><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(value.preview, null, 2)}</pre></details></div>;
}
export function MusicBrainzRecordingEvidence({ releaseID, requestKey, linkID }: { releaseID: number; requestKey: string; linkID: number }) {
  const [receipt, setReceipt] = useState<Receipt>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function read() {
    setBusy(true); setError("");
    try {
      const v = await api<Receipt>("/releases/" + releaseID + "/musicbrainz-recordings/" + encodeURIComponent(requestKey));
      if (v.release_id !== releaseID || v.request_key !== requestKey || !v.applied.some(a => a.link_id === linkID)) throw new Error("录音来源凭据不匹配");
      setReceipt(v);
    } catch (e) { setError(String(e)); }
    finally { setBusy(false); }
  }
  return <div className="space-y-1"><Button type="button" variant="outline" disabled={busy} onClick={() => void read()}>查看录音确认凭据</Button><Status error={error} loading={busy} />{receipt && <ReceiptView value={receipt} />}</div>;
}
export function MusicBrainzRecordingReview({ releaseID, mbid, onChange }: { releaseID: number; mbid?: string; onChange: () => void }) {
  const [preview, setPreview] = useState<Preview>();
  const [selected, setSelected] = useState<number[]>([]);
  const [pending, setPending] = useState<Request | null>(() => readPending(releaseID));
  const [receipt, setReceipt] = useState<Receipt>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  async function perform(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const c = new AbortController(); active.current = c; setBusy(true); setError("");
    try { await task(c.signal); } catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (active.current === c) { active.current = null; setBusy(false); } }
  }
  function compare() {
    if (!mbid || pending || busy) return;
    setPreview(undefined); setSelected([]); setReceipt(undefined);
    void perform(async signal => {
      await api("/musicbrainz/lookup", "POST", { id: mbid }, signal);
      const v = await api<Preview>("/musicbrainz/recording-preview", "POST", { release_id: releaseID, release_mbid: mbid }, signal);
      if (v.release_id !== releaseID || v.release_mbid !== mbid) throw new Error("录音证据不匹配");
      setPreview(v);
    });
  }
  function send(input: Request) {
    void perform(async signal => {
      reviewStorage.setItem(pendingKey(releaseID), JSON.stringify(input)); setPending(input);
      try {
        const v = await api<Receipt>("/musicbrainz/recording-confirm", "POST", input, signal);
        if (v.release_id !== releaseID || v.request_key !== input.request_key || v.preview.release_mbid !== input.release_mbid || v.preview.token !== input.token || JSON.stringify(v.applied.map(a => a.track_id).sort((a,b) => a-b)) !== JSON.stringify([...input.track_ids].sort((a,b) => a-b))) throw new Error("录音确认凭据不匹配，保留原请求");
        reviewStorage.removeItem(pendingKey(releaseID)); setPending(null); setPreview(undefined); setSelected([]); setReceipt(v); onChange();
      } catch (e) {
        if (e instanceof APIError && [400,403,409,413,415].includes(e.status)) {
          reviewStorage.removeItem(pendingKey(releaseID)); setPending(null); setPreview(undefined); setSelected([]);
        }
        throw e;
      }
    });
  }
  function confirm() {
    if (!preview || pending || busy || !selected.length || preview.release_mbid !== mbid) return;
    if (!window.confirm("确认所选 " + selected.length + " 条独立录音关系？仅复用精确录音身份或新建录音，不覆盖已有关系，不确认音频、PCM、收藏或归属。")) return;
    send({release_id: releaseID, request_key: crypto.randomUUID(), release_mbid: preview.release_mbid, token: preview.token, track_ids: selected});
  }
  if (!mbid && !pending && !receipt) return null;
  return <div className="space-y-2 border-t border-border pt-3">
    <h3 className="font-medium">MusicBrainz 录音身份审核</h3>
    <p className="text-sm">精确曲目对应与 Recording 身份是独立事实。不同曲目可以复用同一录音；同名不作为身份依据。默认不选择，最多32项。</p>
    {mbid && <Button type="button" variant="outline" disabled={busy || !!pending} onClick={compare}>查询并审核录音身份</Button>}
    {busy && !pending && <Button variant="outline" onClick={() => active.current?.abort()}>取消录音查询</Button>}
    <Status error={error} loading={busy} />
    {pending && <div><p>已冻结录音确认请求：{pending.request_key}。仅重试原请求，历史重放不恢复已解除关系。</p><Button disabled={busy} onClick={() => send(pending)}>重试同一录音确认请求</Button></div>}
    {preview && !pending && <><Table headers={["曲目", "外部录音", "本地录音 / 现有关系", "状态", "明确选择"]} rows={preview.candidates.map(v => [(v.disc_number ?? "未知") + " / " + (v.track_number ?? "未知") + " · " + (v.track_title ?? "未知"), <div>{v.source.title}<TechnicalEvidence>{v.source.id}</TechnicalEvidence></div>, (v.existing ? "#" + v.existing.id + " · " + v.existing.title : "—") + (v.current_links.length ? "；已有关系 " + v.current_links.map(l => "#" + l.id + " → 录音 #" + l.recording_id).join("、") : ""), states[v.state] ?? v.state, <input type="checkbox" aria-label={"确认录音关系 #" + v.track_id} checked={selected.includes(v.track_id)} disabled={!v.selectable || busy || (!selected.includes(v.track_id) && selected.length >= 32)} onChange={e => setSelected(old => e.target.checked ? [...old, v.track_id] : old.filter(id => id !== v.track_id))} />])} />
      <Button disabled={busy || !selected.length} onClick={confirm}>确认所选录音关系</Button></>}
    {receipt && <><p role="status">已确认 {receipt.applied.length} 条录音关系</p><ReceiptView value={receipt} /></>}
  </div>;
}
