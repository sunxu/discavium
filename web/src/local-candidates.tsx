import { useRef, useState } from "react";
import { api } from "./api";
import type { Disc, Release, TagField, TagPreview, TagSource, Track } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Status, Table } from "./common";

type FieldEvidence = { field: string; source: TagField; target: string[]; state: string };
type TrackEvidence = { source: TagSource; disc: number | null; track: number | null; track_id: number | null; title_state: string; source_title: TagField; target_title: string | null; state: string; observation_state: string };
type Candidate = { release: Release; fields: FieldEvidence[]; tracks: TrackEvidence[]; known_tracks: number; matched_tracks: number; structure_state: string; evidence_key: string; target_discs?: { disc: Disc; tracks: Track[] }[] };
type Result = { query: string; candidates: Candidate[] };
export type ReviewedLocalTrack = TagSource & { track_id: number };
export type ReviewedLocalMatch = { request_key: string; release_id: number; evidence_key: string; coverage: string; sources: TagSource[]; mappings: ReviewedLocalTrack[] };
export type LocalMatchReceipt = { request_key: string; archive_id: number; release_id: number; archive_release_link_id: number; coverage: string; evidence: Candidate; mappings: (ReviewedLocalTrack & { track_asset_link_id: number })[]; confirmed_at: string };

export function localMatchStorageKey(archiveID: number) { return "discavium:local-match:" + archiveID; }
export function readLocalMatch(archiveID: number): ReviewedLocalMatch | null {
  try { const raw = sessionStorage.getItem(localMatchStorageKey(archiveID)); return raw ? JSON.parse(raw) as ReviewedLocalMatch : null; } catch { return null; }
}

function CandidateConfirmation({ candidate, disabled, submit }: { candidate: Candidate; disabled: boolean; submit: (payload: ReviewedLocalMatch) => void }) {
  const [coverage, setCoverage] = useState("");
  const [selected, setSelected] = useState<Record<number, number>>({});
  const [error, setError] = useState("");
  const targets = (candidate.target_discs ?? []).flatMap(({ disc, tracks }) => tracks.map(track => ({ track, disc })));
  const current = candidate.tracks.length > 0 && candidate.tracks.every(v => v.observation_state === "observed_unverified");
  function confirm() {
    if (disabled || !candidate.evidence_key || !current || !coverage) return;
    const mappings = candidate.tracks.filter(v => selected[v.source.archive_member_id]).map(v => ({ ...v.source, track_id: selected[v.source.archive_member_id] }));
    if (new Set(mappings.map(v => v.track_id)).size !== mappings.length) { setError("目标曲目重复，请逐项审核。"); return; }
    if (!window.confirm("确认档案归属到发行版 #" + candidate.release.id + "，声明范围 " + coverage + "，并固定所选 " + mappings.length + " 条音频关系？未选曲目不关联；不修改资料及原件。")) return;
    submit({ request_key: crypto.randomUUID(), release_id: candidate.release.id, evidence_key: candidate.evidence_key, coverage, sources: candidate.tracks.map(v => v.source), mappings });
  }
  return <div className="mt-3 space-y-2 border-t border-border pt-3">
    <p className="text-sm text-muted-foreground">归属声明和每条固定音频关系均需明确选择。默认不选任何曲目；候选位置/标题相同不证明音频相同。已有关联冲突会拒绝，不会自动切换。未知或冲突可不关联。</p>
    {!candidate.evidence_key || !current ? <p>证据超限、来源非当前或存在冲突；请重新审核，不能在此确认。</p> : <>
      <Field label="声明归属范围"><select className="rounded-md border border-border p-2" value={coverage} disabled={disabled} onChange={e => setCoverage(e.target.value)}><option value="">请选择</option><option value="unknown">未知</option><option value="partial">部分</option><option value="whole">整版（人工声明）</option></select></Field>
      <Table headers={["固定来源", "原始标题", "明确选择目标曲目"]} rows={candidate.tracks.map(v => [v.source.archive_member_id + "/" + v.source.content_version_id, JSON.stringify(v.source_title.values), <select className="max-w-full rounded-md border border-border p-2" aria-label={"关联目标曲目，成员 #" + v.source.archive_member_id} disabled={disabled} value={selected[v.source.archive_member_id] ?? ""} onChange={e => setSelected(old => ({ ...old, [v.source.archive_member_id]: Number(e.target.value) }))}><option value="">不关联</option>{targets.map(({ track, disc }) => <option key={track.id} value={track.id} disabled={Object.entries(selected).some(([member, id]) => Number(member) !== v.source.archive_member_id && id === track.id)}>#{track.id} · 碟{disc.number ?? "未知"} / 轨{track.number ?? track.raw_number ?? "未知"} · {track.title ?? "未知"}{track.id === v.track_id ? "（位置候选）" : ""}</option>)}</select>])} />
      <Status error={error} loading={false} />
      <Button disabled={disabled || !coverage} onClick={confirm}>确认归属及所选固定音频</Button>
    </>}
  </div>;
}

const states: Record<string, string> = { equal: "相同", different: "不同", ambiguous: "多值或冲突", unknown: "未知", position_equal: "位置相同", position_absent: "未见此位置", positions_equal: "已知位置一致", partial_or_unknown: "部分或未知", over_limit: "结构超限，未比较" };
const label = (state: string) => states[state] ?? state;
export function LocalCandidates({ preview, openRelease, disabled, submit }: { preview: TagPreview; openRelease: (id: number) => void; disabled: boolean; submit: (payload: ReviewedLocalMatch) => void }) {
  const album = preview.fields.ALBUM;
  const catalog = preview.fields.CATALOGNUMBER;
  const [query, setQuery] = useState(album?.state === "single" ? album.values[0] : catalog?.state === "single" ? catalog.values[0] : "");
  const [result, setResult] = useState<Result>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef(false);
  async function search() {
    if (running.current || disabled || !query.trim()) return;
    running.current = true; setBusy(true); setError(""); setResult(undefined);
    try {
      setResult(await api<Result>("/archives/" + preview.archive_id + "/local-candidates", "POST", { query, sources: preview.tracks.map(v => v.source) }));
    } catch (e) { setError(String(e) + "；请核查来源或缩小查询范围（最多50个发行候选）。"); }
    finally { running.current = false; setBusy(false); }
  }
  return <Card title="本地已有发行版候选">
    <p className="text-sm text-muted-foreground">仅本地资料。以明确选中的成员及版本比较已知字段和碟轨位置；排序不是置信度，位置相同不证明音频或发行身份一致，不自动建立归属。</p>
    <form className="my-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); void search(); }}>
      <Field label="本地候选搜索"><Input value={query} disabled={busy || disabled} onChange={e => { setQuery(e.target.value); setResult(undefined); }} /></Field>
      <Button type="submit" disabled={busy || disabled || !query.trim()}>比较本地候选</Button>
    </form>
    <Status error={error} loading={busy} />
    {result && <><p>查询：{result.query}；候选 {result.candidates.length} 个。</p>
      {!result.candidates.length && <p>未找到本地候选；不表示外部不存在。</p>}
      {result.candidates.map(v => <details key={v.release.id} className="my-2 rounded-lg border border-border p-3">
        <summary>发行版 #{v.release.id} · {v.release.title} · {v.release.edition ?? "版本未知"} · {v.release.catalog_number ?? "目录号未知"} · {label(v.structure_state)}</summary>
        <Table headers={["字段", "原始标签", "本地值", "比较"]} rows={v.fields.map(f => [f.field, JSON.stringify(f.source.values), JSON.stringify(f.target), label(f.state)])} />
        <p className="my-2 text-sm">已知登记曲目 {v.structure_state === "over_limit" ? "未知（超限）" : v.known_tracks}；位置匹配 {v.matched_tracks}；不证明完整性。</p>
        <Table headers={["成员/版本", "碟/轨", "目标曲目", "位置证据", "原始标题", "目标标题", "标题比较", "观察"]} rows={v.tracks.map(t => [t.source.archive_member_id + "/" + t.source.content_version_id, (t.disc ?? "未知") + "/" + (t.track ?? "未知"), t.track_id ?? "—", label(t.state), JSON.stringify(t.source_title.values), t.target_title ?? "未知", label(t.title_state), t.observation_state])} />
        <Button variant="outline" disabled={disabled} onClick={() => openRelease(v.release.id)}>查看已有发行版 #{v.release.id}</Button>
        <CandidateConfirmation key={v.evidence_key} candidate={v} disabled={disabled} submit={submit} />
      </details>)}
    </>}
  </Card>;
}
