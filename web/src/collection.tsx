import { useState } from "react";
import type { FormEvent } from "react";
import { api } from "./api";
import type { ArchiveCollection, CollectionChange, CollectionSummary, ReleaseCollection, HeldArchiveCoverage } from "./api";
import { Button, Card } from "./ui";
import { Field, Paged, Status, Table, useLoad } from "./common";

const sources: Record<string, string> = { unknown: "未知", rip: "实体抓轨", digital: "数字发行" };
const holdings: Record<string, string> = { unknown: "未知", held: "当前持有", former: "曾持有", lost: "已丢失" };
export const sourceLabel = (value: string) => sources[value] ?? value;
export const holdingLabel = (value: string) => holdings[value] ?? value;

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
  return <Card title="档案收藏事实">
    <Status error={state.error} loading={!state.data} />
    {state.data && <CollectionEditor key={state.data.revision} value={state.data} done={() => { state.reload(); setRevision(v => v + 1); onChange(); }} />}
    <Button variant="outline" onClick={state.reload}>重新读取收藏事实</Button>
    <h3 className="mt-4 font-medium">人工确认历史</h3>
    <Paged<CollectionChange> key={revision} path={"/archives/" + archiveID + "/collection-changes"} id={v => v.id} headers={["时间", "来源变化", "持有变化"]} cells={v => [v.changed_at, sourceLabel(v.previous_source_kind) + " → " + sourceLabel(v.source_kind), holdingLabel(v.previous_state) + " → " + holdingLabel(v.collection_state)]} />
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
    {showIndividual && <div className="space-y-2"><p>各档案独立统计已登记目标轨的有效归属；人工声明不代表参考清单已确认，不能相加推定完整原抓。</p><Paged<HeldArchiveCoverage> key={releaseID} path={"/releases/"+releaseID+"/collection-archives"} id={v=>v.archive_id} headers={["档案","来源","人工声明覆盖","本档案已覆盖目标轨数"]} cells={v=>[v.archive_name,sourceLabel(v.source_kind),({unknown:"未知",partial:"部分",whole:"全部"} as Record<string,string>)[v.declared_coverage] ?? "未知",v.covered_known_tracks]}/></div>}
  </Card>;
}
