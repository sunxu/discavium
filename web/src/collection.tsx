import { reviewStorage } from "./recovery-storage";
import { useState } from "react";
import type { FormEvent } from "react";
import { api, APIError } from "./api";
import type { ArchiveCollection, CollectionChange, CollectionSummary, ReleaseCollection, HeldArchiveCoverage } from "./api";
import { Button, Card } from "./ui";
import { Field, Paged, Status, Table, coverageLabel, useLoad } from "./common";

const sources: Record<string, string> = { unknown: "未知", rip: "实体抓轨", digital: "数字发行" };
const holdings: Record<string, string> = { unknown: "未知", held: "当前持有", former: "曾持有", lost: "已丢失" };
export const sourceLabel = (value: string) => sources[value] ?? "未知状态（" + value + "）";
export const holdingLabel = (value: string) => holdings[value] ?? "未知状态（" + value + "）";

function CollectionEditor({ value, done }: { value: ArchiveCollection; done: () => void }) {
  const [source, setSource] = useState(value.source_kind);
  const [holding, setHolding] = useState(value.collection_state);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    setBusy(true); setError("");
    try {
      await api("/archives/" + value.archive_id + "/collection", "PUT", { source_kind: source, collection_state: holding, expected_revision: value.revision });
      done();
    } catch (e) { setError(String(e)); } finally { setBusy(false); }
  }
  return <form onSubmit={submit} className="space-y-3">
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label="档案来源分类"><select value={source} onChange={e => setSource(e.target.value)} disabled={busy}>{Object.entries(sources).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></Field>
      <Field label="档案持有事实"><select value={holding} onChange={e => setHolding(e.target.value)} disabled={busy}>{Object.entries(holdings).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></Field>
    </div>
    <p className="text-sm text-muted-foreground">仅记录人工确认的事实；不确定时保留未知。文件离线、存在副本或已关联发行版均不会自动改变持有状态。</p>
    <Status error={error} loading={false} />
    <Button type="submit" disabled={busy || (source === value.source_kind && holding === value.collection_state)}>确认收藏事实</Button>
  </form>;
}

export function CollectionPanel({ archiveID, onChange }: { archiveID: number; onChange: () => void }) {
  const state = useLoad<ArchiveCollection>("/archives/" + archiveID + "/collection");
  const [revision, setRevision] = useState(0);
  const [showHistory, setShowHistory] = useState(false);
  return <Card title="档案收藏事实">
    <Status error={state.error} loading={!state.data} />
    {state.data && <p>已确认来源：{sourceLabel(state.data.source_kind)}；持有事实：{holdingLabel(state.data.collection_state)}。</p>}
    {state.data && <CollectionEditor key={state.data.revision} value={state.data} done={() => { state.reload(); setRevision(v => v + 1); onChange(); }} />}
    <Button variant="outline" onClick={state.reload}>重新读取收藏事实</Button>
    <Button variant="outline" aria-expanded={showHistory} onClick={() => setShowHistory(v => !v)}>{showHistory ? "收起人工确认历史" : "查看人工确认历史"}</Button>
    {showHistory && <><h3 className="mt-4 font-medium">人工确认历史</h3>
    <Paged<CollectionChange> key={revision} path={"/archives/" + archiveID + "/collection-changes"} id={v => v.id} headers={["时间", "来源变化", "持有变化"]} cells={v => [v.changed_at, sourceLabel(v.previous_source_kind) + " → " + sourceLabel(v.source_kind), holdingLabel(v.previous_state) + " → " + holdingLabel(v.collection_state)]} /></>}
  </Card>;
}
export function CollectionOverview() {
  const state = useLoad<CollectionSummary>("/collections/summary");
  return <Card title="收藏统计">
    <Status error={state.error} loading={!state.data} />
    {state.data && <><p>登记发行版：{state.data.registered_releases}；具有当前持有档案归属的发行版：{state.data.held_associated_releases}</p>
    <Table headers={["来源", "持有事实", "独立档案数"]} rows={state.data.archive_counts.map(v => [sourceLabel(v.source_kind), holdingLabel(v.collection_state), v.archives])} /></>}
    <p className="text-sm text-muted-foreground">按独立档案及发行版去重，不按文件、位置、曲目或播放次数计数。</p>
    <Button variant="outline" onClick={state.reload}>刷新收藏统计</Button>
  </Card>;
}
type ReferenceTrack = { disc_id: number; disc_number: number | null; disc_raw_number: string | null; track_id: number; track_number: number | null; track_raw_number: string | null; title: string | null };
type ReferencePreview = { release_id: number; prior_revision: number; tracks: ReferenceTrack[]; structure_hash: string; token: string };
type ReferenceReceipt = { id: number; request_key: string; confirmed_at: string; source: string; preview: ReferencePreview };
type ReferenceStatus = { state: "unknown" | "confirmed" | "stale"; reference: ReferenceReceipt | null; covered_tracks: number | null; complete_archives: number | null };
type ReferenceRequest = { request_key: string; token: string; confirmed: boolean };
function ReferenceTracks({ tracks }: { tracks: ReferenceTrack[] }) {
  return <Table headers={["碟片位置", "曲目位置", "标题"]} rows={tracks.map(t => [t.disc_number ?? t.disc_raw_number ?? "未知", t.track_number ?? t.track_raw_number ?? "未知", t.title ?? "未知"])} />;
}
function CollectionReferenceReview({ releaseID }: { releaseID: number }) {
  const path = "/releases/" + releaseID + "/collection-reference";
  const key = "discavium:collection-reference:" + releaseID;
  const state = useLoad<ReferenceStatus>(path);
  const [preview, setPreview] = useState<ReferencePreview>();
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState<ReferenceRequest | null>(() => {
    try {
      const v = JSON.parse(reviewStorage.getItem(key) ?? "null") as ReferenceRequest | null;
      return v?.confirmed === true && typeof v.request_key === "string" && typeof v.token === "string" ? v : null;
    } catch { return null; }
  });
  const [showHistory, setShowHistory] = useState(false);
  const v = state.data;
  async function review() {
    setBusy(true); setError(""); setPreview(undefined); setConfirmed(false);
    try { setPreview(await api<ReferencePreview>(path + "-preview")); }
    catch (e) { setError(String(e)); } finally { setBusy(false); }
  }
  async function send(input: ReferenceRequest) {
    if (busy) return;
    setBusy(true); setError("");
    try {
      reviewStorage.setItem(key, JSON.stringify(input)); setPending(input);
      const result = await api<ReferenceReceipt>(path, "POST", input);
      if (result.request_key !== input.request_key || result.preview.release_id !== releaseID || result.preview.token !== input.token) throw new Error("参考确认凭据不匹配");
      reviewStorage.removeItem(key); setPending(null); setPreview(undefined); setConfirmed(false); setShowHistory(false); state.reload();
    } catch (e) {
      setError(String(e));
      if (e instanceof APIError && (e.status === 400 || e.status === 409 || e.status === 404)) {
        reviewStorage.removeItem(key); setPending(null); setPreview(undefined); setConfirmed(false); state.reload();
      }
    } finally { setBusy(false); }
  }
  return <div className="space-y-2 border rounded-md p-3">
    <h3 className="font-medium">适用参考清单</h3>
    <Status error={state.error || error} loading={!v || busy} />
    {v && <><p>参考状态：{v.state === "confirmed" ? "人工已确认" : v.state === "stale" ? "轨结构已变化，待重新审核" : "未知，尚未明确确认"}</p>
      {v.reference && <p>确认时间：{v.reference.confirmed_at}；历史参考含 {v.reference.preview.tracks.length} 首。</p>}
      {v.state === "confirmed" && v.reference && <><p>参考轨覆盖：{v.covered_tracks} / {v.reference.preview.tracks.length}</p><p>单档案覆盖全部参考轨：{v.complete_archives} 个</p></>}
    </>}
    <p className="text-sm text-muted-foreground">仅人工确认现有登记轨集合适用于本版收藏比较；不是官方曲目清单、独立物理副本、完整原抓或可播放性证明。</p>
    {!pending && <Button variant="outline" disabled={busy} onClick={() => void review()}>审核现有参考曲目</Button>}
    {preview && !pending && <><ReferenceTracks tracks={preview.tracks} /><Field label="我已审核全部所列曲目并确认适用范围"><input type="checkbox" checked={confirmed} disabled={busy} onChange={e => setConfirmed(e.target.checked)} /></Field>
      <div className="flex flex-wrap gap-2"><Button disabled={!confirmed || busy} onClick={() => void send({request_key: crypto.randomUUID(), token: preview.token, confirmed: true})}>确认适用参考清单</Button><Button variant="outline" disabled={busy} onClick={() => {setPreview(undefined); setConfirmed(false);}}>取消参考审核</Button></div></>}
    {pending && <><p>确认响应尚未核实，请重试同一冻结请求。</p><Button disabled={busy} onClick={() => void send(pending)}>重试同一参考确认</Button></>}
    <Button variant="outline" disabled={busy} onClick={() => {state.reload(); setShowHistory(false);}}>刷新参考状态</Button>
    <Button variant="outline" onClick={() => setShowHistory(x => !x)}>{showHistory ? "收起参考修订历史" : "查看参考修订历史"}</Button>
    {showHistory && <CollectionReferenceHistory path={path} />}
  </div>;
}
function CollectionReferenceHistory({ path }: { path: string }) {
  const [cursors, setCursors] = useState([0]);
  const state = useLoad<ReferenceReceipt[]>(path + "-history?limit=10&after=" + cursors[cursors.length - 1]);
  return <><Status error={state.error} loading={!state.data} />{state.data?.map(v => <details key={v.id}><summary>{v.confirmed_at} · 人工确认 {v.preview.tracks.length} 首</summary><ReferenceTracks tracks={v.preview.tracks} /></details>)}
    <div className="flex gap-2"><Button variant="outline" disabled={cursors.length <= 1} onClick={() => setCursors(v => v.slice(0,-1))}>上一页</Button><Button variant="outline" disabled={!state.data || state.data.length < 10} onClick={() => {const rows=state.data; if(rows?.length) setCursors(v=>[...v,rows[rows.length-1].id]);}}>下一页</Button></div></>;
}

export function ReleaseCollectionPanel({ releaseID }: { releaseID: number }) {
  const state = useLoad<ReleaseCollection>("/releases/" + releaseID + "/collection");
  const v = state.data;
  const [showIndividual, setShowIndividual] = useState(false);
  return <Card title="发行版收藏证据">
    <Status error={state.error} loading={!v} />
    {v && <Table headers={["统计口径", "数量"]} rows={[
      ["当前持有且归属本版的档案", v.held_archives],
      ["其中实体抓轨 / 数字发行 / 未知", [v.held_rip_archives, v.held_digital_archives, v.held_unknown_archives].join(" / ")],
      ["人工声明全部覆盖的抓轨档案", v.declared_whole_rips],
      ["已确认归属的目标轨覆盖 / 已登记轨数", v.known_tracks === 0 ? "未登记目标曲目（无覆盖分母）" : v.covered_known_tracks + " / " + v.known_tracks],
      ["已独立证明完整的抓轨档案", v.verified_complete_rips ?? "未知"],
    ]} />}
    <p className="text-sm text-muted-foreground">已登记目标轨覆盖不代表完整原抓、官方曲目清单或现场可播放性；离线不取消收藏。</p>
    <div className="flex flex-wrap gap-2"><Button variant="outline" onClick={state.reload}>刷新发行版收藏证据</Button><Button variant="outline" onClick={() => setShowIndividual(v => !v)}>{showIndividual ? "收起逐档案覆盖证据" : "逐档案查看覆盖证据"}</Button></div>
    <CollectionReferenceReview key={releaseID} releaseID={releaseID} />
    {showIndividual && <div className="space-y-2"><p>各档案独立统计已登记目标轨的有效归属；人工声明不代表参考清单已确认，不能相加推定完整原抓。</p><Paged<HeldArchiveCoverage> key={releaseID} path={"/releases/"+releaseID+"/collection-archives"} id={v=>v.archive_id} headers={["档案","来源","人工声明覆盖","本档案已覆盖目标轨数"]} cells={v=>[v.archive_name,sourceLabel(v.source_kind),coverageLabel(v.declared_coverage),v.covered_known_tracks]}/></div>}
  </Card>;
}
