import { useRef, useState } from "react";
import { api } from "./api";
import type { Release, TagField, TagPreview, TagSource } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Status, Table } from "./common";

type FieldEvidence = { field: string; source: TagField; target: string[]; state: string };
type TrackEvidence = { source: TagSource; disc: number | null; track: number | null; track_id: number | null; title_state: string; source_title: TagField; target_title: string | null; state: string; observation_state: string };
type Candidate = { release: Release; fields: FieldEvidence[]; tracks: TrackEvidence[]; known_tracks: number; matched_tracks: number; structure_state: string };
type Result = { query: string; candidates: Candidate[] };
const states: Record<string, string> = { equal: "相同", different: "不同", ambiguous: "多值或冲突", unknown: "未知", position_equal: "位置相同", position_absent: "未见此位置", positions_equal: "已知位置一致", partial_or_unknown: "部分或未知", over_limit: "结构超限，未比较" };
const label = (state: string) => states[state] ?? state;
export function LocalCandidates({ preview, openRelease, disabled }: { preview: TagPreview; openRelease: (id: number) => void; disabled: boolean }) {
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
      </details>)}
    </>}
  </Card>;
}
