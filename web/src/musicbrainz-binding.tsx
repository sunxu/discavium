import { reviewStorage } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { ArtistCredit, Disc, Release, Track } from "./api";
import { Field, Paged, Status, Table, TechnicalEvidence, useLoad } from "./common";
import { Button, Card, Input } from "./ui";
import { MusicBrainzFieldReview } from "./musicbrainz-fields";
import { MusicBrainzRecordingReview } from "./musicbrainz-recordings";

type SourceRelease = { id: string; title: string; date: string | null; country: string | null; barcode: string | null; "artist-credit": { name: string | null; artist: { name: string }; joinphrase: string | null }[] | null; "label-info": { "catalog-number": string | null; label: { name: string } | null }[] | null; media: { position: number | null; format: string | null; "track-count": number | null; tracks: { id: string; position: number | null; number: string | null; title: string | null; recording: { id: string } | null }[] | null }[] | null };
type TrackPair = { track_id: number; mbid: string };
type TrackCandidate = TrackPair & { disc_number: number; track_number: number; local_title: string | null; source_title: string | null };
type MapRequest = Request & { binding_id: number; pairs: TrackPair[] };
type MapReceipt = { id: number; request_key: string; confirmed_at: string; preview: Preview; pairs: TrackPair[] };
type MapHistory = TrackPair & { id: number; binding_id: number; confirmed_at: string; ended_at: string | null };
type Preview = { release: Release; credits: ArtistCredit[] | null; discs: { disc: Disc; tracks: Track[] }[]; source: SourceRelease; fetched_at: string; token: string; binding_id?: number; candidates?: TrackCandidate[] };
type Request = { release_id: number; request_key: string; release_mbid: string; token: string };
type Receipt = { id: number; request_key: string; namespace: string; license: string; confirmed_at: string; preview: Preview };
type BindingState = { imported: boolean; active: Receipt | null };
type History = { id: number; mbid: string; confirmed_at: string; ended_at: string | null };
type Record = { receipt: Receipt; ended_at: string | null };

function Comparison({ preview: p }: { preview: Preview }) {
  const source = p.source;
  return <div className="space-y-2">
    <p>本地发行 {p.release.title} 与外部发行 {source.title}；获取 {p.fetched_at}。人工判断是否同一发行版，未知或同名不构成身份依据。</p><TechnicalEvidence>本地发行 #{p.release.id}；发行 MBID {source.id}</TechnicalEvidence>
    <Table headers={["字段", "本地登记", "外部资料"]} rows={[
      ["标题", p.release.title, source.title],
      ["署名", p.credits?.map(v => v.credited_name + v.join_phrase).join("") || "未知", source["artist-credit"]?.map(v => (v.name ?? v.artist.name) + (v.joinphrase ?? "")).join("") || "未知"],
      ["日期 / 地区", p.release.release_date ?? "未知", (source.date ?? "未知") + " / " + (source.country ?? "未知")],
      ["版本说明 / 条码", p.release.edition ?? "未知", source.barcode ?? "未知"],
      ["厂牌 / 目录号", (p.release.label ?? "未知") + " / " + (p.release.catalog_number ?? "未知"), source["label-info"]?.map(v => (v.label?.name ?? "未知") + " / " + (v["catalog-number"] ?? "未知")).join("；") || "未知"],
    ]} />
    <div className="grid gap-2 lg:grid-cols-2">
      <div><h4 className="font-medium">本地登记碟轨（可能不完整）</h4>{p.discs.map(d => <div key={d.disc.id}><p>碟 {d.disc.number ?? "未知"} · {d.tracks.length} 首登记曲目</p><Table headers={["内部 ID", "位置/原始编号", "标题"]} rows={d.tracks.map(t => [t.id, (t.number ?? "未知") + " / " + (t.raw_number ?? "未知"), t.title ?? "未知"])} /></div>)}</div>
      <div><h4 className="font-medium">外部返回碟轨</h4>{(source.media ?? []).map((d, i) => <div key={i}><p>碟 {d.position ?? "未知"} · {d.format ?? "未知"} · {d["track-count"] ?? "未知"} 首</p><Table headers={["位置/原始编号", "标题", "Track / Recording MBID"]} rows={(d.tracks ?? []).map(t => [(t.position ?? "未知") + " / " + (t.number ?? "未知"), t.title ?? "未知", <TechnicalEvidence><div>Track：{t.id}</div><div>Recording：{t.recording?.id ?? "未知"}</div></TechnicalEvidence>])} /></div>)}</div>
    </div>
    <details><summary>完整白名单外部证据</summary><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(source, null, 2)}</pre></details>
  </div>;
}
// 当前结构单独查询，绝不把绑定时的历史快照展示为当前对应。
function BoundTrackReview({ releaseID, binding }: { releaseID: number; binding: Receipt }) {
  const key = "discavium:musicbrainz-track-map:" + releaseID;
  const [pending, setPending] = useState<MapRequest | null>(() => {
    try {
      const raw = reviewStorage.getItem(key);
      if (!raw) return null;
      const v = JSON.parse(raw) as MapRequest;
      return v.release_id === releaseID && typeof v.request_key === "string" && Number.isSafeInteger(v.binding_id) && typeof v.release_mbid === "string" && typeof v.token === "string" && Array.isArray(v.pairs) && v.pairs.length > 0 && v.pairs.length <= 32 ? v : null;
    } catch { return null; }
  });
  const [preview, setPreview] = useState<Preview>();
  const [selected, setSelected] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  async function perform(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const c = new AbortController(); active.current = c;
    setBusy(true); setError(""); setNotice("");
    try { await task(c.signal); }
    catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (active.current === c) {active.current = null; setBusy(false);} }
  }
  function compare() {
    if (pending || busy) return;
    setPreview(undefined); setSelected([]);
    void perform(async signal => {
      const id = binding.preview.source.id;
      await api("/musicbrainz/lookup", "POST", { id }, signal);
      const p = await api<Preview>("/musicbrainz/bound-track-preview", "POST", {release_id: releaseID, binding_id: binding.id, release_mbid: id}, signal);
      if (p.release.id !== releaseID || p.binding_id !== binding.id || p.source.id !== id) throw new Error("活动绑定结构复核证据不匹配");
      if (!signal.aborted) setPreview(p);
    });
  }
  function send(input: MapRequest) {
    void perform(async signal => {
      reviewStorage.setItem(key, JSON.stringify(input)); setPending(input);
      try {
        const out = await api<MapReceipt>("/musicbrainz/bound-track-confirm", "POST", input, signal);
        if (out.request_key !== input.request_key || out.preview.release.id !== releaseID || out.preview.binding_id !== input.binding_id || out.preview.source.id !== input.release_mbid || out.preview.token !== input.token || !Number.isSafeInteger(out.id) || out.id <= 0 || JSON.stringify(out.pairs) !== JSON.stringify(input.pairs)) throw new Error("对应凭据不匹配，保留原请求");
        reviewStorage.removeItem(key); setPending(null); setPreview(undefined); setSelected([]); setRevision(v => v+1); setNotice("已收到曲目对应历史凭据 #" + out.id + "，活动状态另行读取");
      } catch (e) {
        if (e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status)) { reviewStorage.removeItem(key); setPending(null); setPreview(undefined); setSelected([]); setRevision(v => v+1); }
        throw e;
      }
    });
  }
  function confirm() {
    if (!preview || pending || busy || selected.length === 0) return;
    const pairs = (preview.candidates ?? []).filter(v => selected.includes(v.track_id)).map(v => ({track_id: v.track_id, mbid: v.mbid})).sort((a,b) => a.track_id-b.track_id);
    if (pairs.length !== selected.length || pairs.length > 32) return;
    if (!window.confirm("确认明确选中的 " + pairs.length + " 组精确曲目对应？仅建立身份，不采用字段或建立音频、录音及收藏关系。")) return;
    send({release_id: releaseID, request_key: crypto.randomUUID(), release_mbid: preview.source.id, binding_id: binding.id, token: preview.token, pairs});
  }
  return <div className="space-y-2 border rounded-md p-3">
    <h4 className="font-medium">当前绑定碟轨复核</h4>
    <p className="text-sm">独立比较当前本地与新获取的外部碟轨；相同位置、标题或曲目数均不构成精确身份确认。默认不选任何候选，每次最多32组，不采用资料。</p>
    <Status error={error} loading={busy} />
    {notice && <p role="status">{notice}</p>}
    {pending && <div><p>冻结曲目对应请求 {pending.request_key}，仅重试原请求。</p><Button disabled={busy} onClick={() => send(pending)}>重试同一曲目对应请求</Button></div>}
    <Button variant="outline" disabled={busy || !!pending} onClick={compare}>查询并复核当前碟轨</Button>
    {busy && !pending && <Button variant="outline" onClick={() => active.current?.abort()}>取消碟轨复核</Button>}
    {preview && <><p>当前复核基于活动绑定 #{preview.binding_id}，不是初始历史凭据。</p><Comparison preview={preview} />
      <h4 className="font-medium">可审核的一对一候选</h4>
      <Table headers={["本地位置 / ID", "本地标题", "外部标题 / Track MBID", "明确选择"]} rows={(preview.candidates ?? []).map(v => [v.disc_number + " / " + v.track_number + " · #" + v.track_id, v.local_title ?? "未知", <div>{v.source_title ?? "未知"}<TechnicalEvidence>{v.mbid}</TechnicalEvidence></div>, <input type="checkbox" aria-label={"确认曲目对应 #" + v.track_id} checked={selected.includes(v.track_id)} disabled={busy || !!pending || (!selected.includes(v.track_id) && selected.length >= 32)} onChange={e => setSelected(old => e.target.checked ? [...old, v.track_id] : old.filter(id => id !== v.track_id))}/>])} />
      <Button disabled={busy || !!pending || selected.length === 0} onClick={confirm}>确认所选曲目对应</Button>
    </>}
    <details><summary>当前及历史曲目对应</summary><Paged<MapHistory> key={revision} path={"/releases/" + releaseID + "/musicbrainz-track-mappings"} id={v => v.id} headers={["ID", "发行绑定", "本地曲目", "Track MBID", "确认时间", "解除时间"]} cells={v => [v.id,v.binding_id,v.track_id,v.mbid,v.confirmed_at,v.ended_at ?? "活动"]}/></details>
  </div>;
}
function readPending(key: string, releaseID: number): Request | null {
  try { const raw = reviewStorage.getItem(key); if (!raw) return null; const v = JSON.parse(raw) as Request; return v.release_id === releaseID && typeof v.request_key === "string" && typeof v.release_mbid === "string" && typeof v.token === "string" ? v : null; } catch { return null; }
}
export function MusicBrainzBindingPanel({ releaseID, candidate, onChange }: { releaseID: number; candidate?: string; onChange: () => void }) {
  const path = "/releases/" + releaseID + "/musicbrainz-binding";
  const state = useLoad<BindingState>(path);
  const key = "discavium:musicbrainz-binding:" + releaseID;
  const [pending, setPending] = useState<Request | null>(() => readPending(key, releaseID));
  const [mbid, setMBID] = useState(candidate ?? "");
  const [preview, setPreview] = useState<Preview>();
  const [evidence, setEvidence] = useState<Record>();
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  const appliedCandidate = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (candidate && candidate !== appliedCandidate.current && !pending && !busy) {
      appliedCandidate.current = candidate; setMBID(candidate); setPreview(undefined);
    }
  }, [candidate, pending, busy]);
  async function perform(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const c = new AbortController(); active.current = c; setBusy(true); setError(""); setNotice("");
    try { await task(c.signal); } catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (active.current === c) { active.current = null; setBusy(false); } }
  }
  function compare() {
    if (pending || busy) return;
    setPreview(undefined);
    const id = mbid.trim();
    void perform(async signal => {
      await api("/musicbrainz/lookup", "POST", { id }, signal);
      const p = await api<Preview>("/musicbrainz/binding-preview", "POST", { release_id: releaseID, release_mbid: id }, signal);
      if (p.release.id !== releaseID || p.source.id !== id) throw new Error("身份审核证据不匹配");
      setPreview(p);
    });
  }
  function send(input: Request) {
    void perform(async signal => {
      reviewStorage.setItem(key, JSON.stringify(input)); setPending(input);
      try {
        const out = await api<Receipt>("/musicbrainz/binding-confirm", "POST", input, signal);
        if (out.request_key !== input.request_key || out.preview.release.id !== releaseID || out.preview.source.id !== input.release_mbid || out.preview.token !== input.token || !Number.isSafeInteger(out.id) || out.id <= 0) throw new Error("绑定凭据不匹配，保留原请求");
        reviewStorage.removeItem(key); setPending(null); setPreview(undefined); state.reload(); setRevision(v => v + 1); setNotice("已收到历史绑定凭据 #" + out.id + "，当前关系另行读取");
      } catch (e) {
        if (e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status)) { reviewStorage.removeItem(key); setPending(null); setPreview(undefined); state.reload(); }
        throw e;
      }
    });
  }
  function confirm() {
    if (!preview || pending || busy) return;
    if (!window.confirm("确认本地发行 #" + releaseID + " 与外部 MBID " + preview.source.id + " 是同一精确发行版？仅建立身份绑定，不采用字段、不建立曲目或收藏关系。")) return;
    send({ release_id: releaseID, request_key: crypto.randomUUID(), release_mbid: preview.source.id, token: preview.token });
  }
  function end(id: number) {
    if (reviewStorage.getItem("discavium:musicbrainz-track-map:" + releaseID)) { setError("存在待恢复的曲目对应请求，请先重试原请求"); return; }
    if (reviewStorage.getItem("discavium:musicbrainz-fields:" + releaseID)) { setError("存在待恢复的字段采用请求，请先重试原请求"); return; }
    if (reviewStorage.getItem("discavium:musicbrainz-recording:" + releaseID)) { setError("存在待恢复的录音确认请求，请先重试原请求"); return; }
    if (!window.confirm("确认解除此外部身份绑定？相关活动曲目对应同时终止；已采用资料、独立确认的录音关系及历史仍保留，不会恢复旧值。")) return;
    void perform(async signal => {
      try { await api(path + "s/" + id + "/end", "POST", {}, signal); setNotice("已解除绑定"); }
      finally { state.reload(); setRevision(v => v + 1); }
    });
  }
  if (state.data?.imported && !pending) return null;
  return <Card title="MusicBrainz 发行身份绑定">
    <p className="text-sm">仅针对当前明确选择的既有发行版，先在外部查询区启用来源。绑定不等于字段采用；不合并实体、不建立档案归属或音频关联。</p>
    <Status error={error || state.error} loading={busy || !state.data} />
    {notice && <p role="status">{notice}</p>}
    {pending && <div><p>已冻结身份确认请求：{pending.request_key}。响应不确定时仅重试原请求，历史重放不复活旧绑定。</p><Button disabled={busy} onClick={() => send(pending)}>重试同一身份绑定请求</Button></div>}
    {state.data && !state.data.imported && !state.data.active && !pending && <>
      <Field label="待审核外部发行 MBID"><Input value={mbid} disabled={busy} onChange={e => { setMBID(e.target.value); setPreview(undefined); }} /></Field>
      <Button disabled={busy || !mbid.trim()} onClick={compare}>查询并比较发行身份</Button>
      {busy && <Button variant="outline" onClick={() => active.current?.abort()}>取消身份查询</Button>}
      {preview && <><Comparison preview={preview} /><Button disabled={busy} onClick={confirm}>确认精确发行身份绑定</Button></>}
    </>}
    {state.data?.active && <div className="space-y-2">
      <p>当前活动绑定：{state.data.active.preview.source.title}</p><TechnicalEvidence>绑定 #{state.data.active.id} · MBID {state.data.active.preview.source.id}</TechnicalEvidence>
      <Button variant="outline" disabled={busy || !!pending} onClick={() => end(state.data!.active!.id)}>解除当前外部身份绑定</Button>
      {!pending && <BoundTrackReview key={'tracks:' + state.data.active.id} releaseID={releaseID} binding={state.data.active} />}
      {!pending && <MusicBrainzFieldReview key={state.data.active.id} releaseID={releaseID} mbid={state.data.active.preview.source.id} onChange={onChange} />}
    </div>}
    {state.data && !state.data.imported && !pending && <MusicBrainzRecordingReview key={"recordings:"+ (state.data.active?.id ?? "ended")} releaseID={releaseID} mbid={state.data.active?.preview.source.id} onChange={onChange} />}
    {!state.data?.active && <details><summary>历史曲目对应</summary><Paged<MapHistory> key={revision} path={"/releases/" + releaseID + "/musicbrainz-track-mappings"} id={v => v.id} headers={["ID", "发行绑定", "本地曲目", "Track MBID", "确认时间", "解除时间"]} cells={v => [v.id,v.binding_id,v.track_id,v.mbid,v.confirmed_at,v.ended_at ?? "活动"]}/></details>}
    <Button variant="outline" disabled={busy} onClick={state.reload}>刷新身份状态</Button>
    <details><summary>身份绑定历史</summary><Paged<History> key={revision} path={path + "s"} id={v => v.id} headers={["ID", "MBID", "确认时间", "解除时间", "证据"]} cells={v => [v.id, v.mbid, v.confirmed_at, v.ended_at ?? "活动", <Button variant="outline" disabled={busy} onClick={() => void perform(async signal => { setEvidence(await api<Record>(path + "s/" + v.id, "GET", undefined, signal)); })}>查看身份凭据 #{v.id}</Button>]} />{evidence && <><p>历史凭据 #{evidence.receipt.id} · {evidence.receipt.license} · {evidence.ended_at ? "已解除" : "读取时活动"}</p><Comparison preview={evidence.receipt.preview} /></>}</details>
  </Card>;
}
