import type { Evidence } from "./independent-evidence-review";
import { reviewStorage } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { readReleaseDetailLocalPreview } from "./release-detail-local-preview";
import { localQuickSuggestions, type LocalReviewDraft } from "./release-detail-local-plan";
import { api } from "./api";
import type { Disc, Release, TagField, TagPreview, TagSource, Track } from "./api";
import { Button, Card, Input } from "./ui";
import { Field, Status, Table, coverageLabel } from "./common";

type FieldEvidence = { field: string; source: TagField; target: string[]; state: string };
type TrackEvidence = { source: TagSource; disc: number | null; track: number | null; track_id: number | null; title_state: string; source_title: TagField; target_title: string | null; state: string; observation_state: string };
type TrackAddition = TagSource & { track: Track; declared_total: number | null };
type ActiveTrack = { track_id: number; reusable_source?: TagSource };
type Candidate = { active_tracks?: ActiveTrack[]; release: Release; fields: FieldEvidence[]; tracks: TrackEvidence[]; known_tracks: number; matched_tracks: number; structure_state: string; evidence_key: string; target_discs?: { disc: Disc; tracks: Track[] }[]; additions?: TrackAddition[]; addition_key?: string };
type CandidateConditions = { text: string; artist: string; label: string; catalog_number: string };
type Result = { query: string; conditions?: CandidateConditions; candidates: Candidate[] };
export type ReviewedLocalTrack = TagSource & { track_id: number };
export type ReviewedLocalMatch = { request_key: string; release_id: number; evidence_key: string; coverage: string; sources: TagSource[]; mappings: ReviewedLocalTrack[]; addition_key?: string; additions?: TagSource[]; expected_archive_link_id?: number; recheck?:Evidence };
export type LocalMatchReceipt = { request_key: string; archive_id: number; release_id: number; archive_release_link_id: number; coverage: string; evidence: Candidate; mappings: (ReviewedLocalTrack & { track_asset_link_id: number })[]; confirmed_at: string; added_tracks?: TrackAddition[]; rechecked_evidence?:Evidence };

export function localMatchStorageKey(archiveID: number) { return "discavium:local-match:" + archiveID; }
export function readLocalMatch(archiveID: number): ReviewedLocalMatch | null {
  try { const raw = reviewStorage.getItem(localMatchStorageKey(archiveID)); return raw ? JSON.parse(raw) as ReviewedLocalMatch : null; } catch { return null; }
}

type DetailReview = { releaseID: number; archiveID: number; coverage?: string; replacement?: boolean; onReturn: (draft: LocalReviewDraft) => void };
function CandidateConfirmation({ candidate, disabled, submit, detail }: { candidate: Candidate; disabled: boolean; submit: (payload: ReviewedLocalMatch) => void; detail?: DetailReview }) {
  const [coverage, setCoverage] = useState(detail?.coverage ?? "");
  const [selected, setSelected] = useState<Record<number, number>>({});
  const [adding, setAdding] = useState<number[]>([]);
  const [error, setError] = useState("");
  const targets = (candidate.target_discs ?? []).flatMap(({ disc, tracks }) => tracks.map(track => ({ track, disc })));
  const current = candidate.tracks.length > 0 && candidate.tracks.every(v => v.observation_state === "observed_unverified");
  const proposals = detail ? [] : candidate.additions ?? [];
  const active = new Map((candidate.active_tracks ?? []).map(v => [v.track_id, v]));
  function available(trackID: number, source: TagSource) {
    const fixed = active.get(trackID);
    if (detail?.replacement) return !!fixed && !(fixed.reusable_source?.archive_member_id === source.archive_member_id && fixed.reusable_source?.content_version_id === source.content_version_id) && ![...active.values()].some(v => v.track_id !== trackID && v.reusable_source && (v.reusable_source.archive_member_id === source.archive_member_id || v.reusable_source.content_version_id === source.content_version_id));
    if (detail) return !fixed && ![...active.values()].some(v => v.reusable_source && (v.reusable_source.archive_member_id === source.archive_member_id || v.reusable_source.content_version_id === source.content_version_id));
    return !fixed || (fixed.reusable_source?.archive_member_id === source.archive_member_id && fixed.reusable_source?.content_version_id === source.content_version_id);
  }
  const clearMatches = candidate.tracks.filter(v => v.state === "position_equal" && v.title_state === "equal" && v.track_id !== null && v.observation_state === "observed_unverified" && available(v.track_id, v.source));
  const uniqueMatches = clearMatches.filter(v => clearMatches.filter(x => x.track_id === v.track_id).length === 1);
  const mapped = candidate.tracks.filter(v => selected[v.source.archive_member_id]);
  function chooseClear() {
    if (disabled || mapped.length || adding.length) return;
    setSelected(Object.fromEntries(detail ? localQuickSuggestions(candidate).map(v => [v.archive_member_id, v.track_id]) : uniqueMatches.map(v => [v.source.archive_member_id, v.track_id!])));
    setAdding(proposals.map(v => v.archive_member_id));
    setError("");
  }
  function confirm() {
    if (disabled || !candidate.evidence_key || !current || !coverage) return;
    const mappings = candidate.tracks.filter(v => selected[v.source.archive_member_id]).map(v => ({ ...v.source, track_id: selected[v.source.archive_member_id] }));
    if (mappings.some(v => !available(v.track_id, v))) { setError("目标已有其他活动音源，请保留原来源，仅确认档案归属。"); return; }
    if (new Set(mappings.map(v => v.track_id)).size !== mappings.length) { setError("目标曲目重复，请逐项审核。"); return; }
    const additions = proposals.filter(v => adding.includes(v.archive_member_id)).map(({ archive_member_id, content_version_id }) => ({ archive_member_id, content_version_id }));
    if (additions.some(v => selected[v.archive_member_id])) { setError("同一来源不能同时新增和关联已有曲目"); return; }
    if (additions.length && !candidate.addition_key) { setError("补齐证据缺失，请重新比较"); return; }
    if (detail) {
      if (detail.replacement && !mappings.length) { setError("请选择至少一首已有固定音源的曲目"); return; }
      if (detail.releaseID !== candidate.release.id || (coverage !== "unknown" && coverage !== "partial" && coverage !== "whole")) { setError("目标或归属声明无效，请重新审核"); return; }
      detail.onReturn({archiveID: detail.archiveID, releaseID: detail.releaseID, evidenceKey: candidate.evidence_key, coverage, sources: candidate.tracks.map(v => v.source), mappings});
      return;
    }
    if (!window.confirm("确认档案归属到发行版 #" + candidate.release.id + "，声明范围 " + coverageLabel(coverage) + "；新增缺失曲目 " + additions.length + " 首，固定所选 " + (mappings.length + additions.length) + " 条音频关系？保留已有资料及原件，未选曲目不写入。")) return;
    submit({ request_key: crypto.randomUUID(), release_id: candidate.release.id, evidence_key: candidate.evidence_key, coverage, sources: candidate.tracks.map(v => v.source), mappings, ...(additions.length ? { additions, addition_key: candidate.addition_key } : {}) });
  }
  return <div className="mt-3 space-y-2 border-t border-border pt-3">
    <p className="text-sm text-muted-foreground">{detail?.replacement?"固定音源替换：默认不选任何曲目，只能明确选择已有活动音源的轨位。位置、标题相同不证明音频相同；未选曲目不变。":"归属声明和每条固定音频关系均需明确选择。默认不选任何曲目；候选位置/标题相同不证明音频相同。已有关联冲突会拒绝，不会自动切换。未知或冲突可不关联。"}</p>
    {!detail?.replacement && active.size > 0 && <p className="text-sm">已有 {active.size} 首目标曲目具有活动音源；不同来源不可再次固定，仍可仅确认独立档案归属。附加音源保留待审核，不替换当前输出。</p>}
    {!candidate.evidence_key || !current ? <p>证据超限、来源非当前或存在冲突；请重新审核，不能在此确认。</p> : <>
      <div className="rounded-md border border-border p-2 text-sm" aria-label="普通分轨归属范围依据">
        <p>本次已选来源 {mapped.length + adding.length} / {candidate.tracks.length} 首（已审核来源范围）；已登记目标 {candidate.known_tracks} 首，其中本次明确选择 {new Set(mapped.map(v => selected[v.source.archive_member_id])).size} 首，拟补齐 {adding.length} 首。</p>
        <p>{mapped.length + adding.length > 0 && (mapped.length + adding.length < candidate.tracks.length || new Set(mapped.map(v => selected[v.source.archive_member_id])).size < candidate.known_tracks) ? "建议核查「部分」：本次选择未覆盖全部已审核来源或已登记目标；不代表其他来源缺失。" : "建议核查「未知」：所选来源与已登记曲目相符也不能证明完整发行。"}</p>
        <p className="text-muted-foreground">已登记数量不是完整发行参考；「整版」须有独立的人工归属证据，不由匹配、计数或补齐自动推定。</p>
      </div>
      <Field label="声明归属范围"><select className="rounded-md border border-border p-2" value={coverage} disabled={disabled || !!detail?.coverage} onChange={e => setCoverage(e.target.value)}><option value="">请选择</option><option value="unknown">未确认</option><option value="partial">部分归属</option><option value="whole">整版全部归属（人工声明）</option></select></Field>
      <div className="flex flex-wrap gap-2">
        {!detail?.replacement && <Button type="button" variant="outline" disabled={disabled || !!mapped.length || !!adding.length || (detail ? !localQuickSuggestions(candidate).length : !uniqueMatches.length && !proposals.length)} onClick={chooseClear}>{detail ? "选择明确且空闲的轨位" : "批量选择明确匹配及缺失曲目"}</Button>}
        <Button type="button" variant="outline" disabled={disabled || (!mapped.length && !adding.length)} onClick={() => { setSelected({}); setAdding([]); }}>清空本次映射选择</Button>
      </div>
      <p className="text-sm text-muted-foreground">{detail?.replacement ? "只审核替换范围；最终预览将显示每首旧固定来源及新来源。此处不写入。" : detail ? "仅明确选择位置及标题相同的唯一空闲轨位；其他对应由人工审核。本次不新增登记曲目或替换固定来源。" : "仅明确选择后预填位置及标题均相同的唯一候选，并选择已有唯一碟内、标题明确、轨位缺失且不超声明总数的新增建议。未匹配、未知或冲突不自动补齐；新建曲目不修改发行日期、署名或原曲目。"}</p>
      <Table headers={["固定来源", "原始标题", "明确选择目标曲目", "缺失轨位补齐"]} rows={candidate.tracks.map(v => {
        const proposal = proposals.find(p => p.archive_member_id === v.source.archive_member_id);
        return [v.source.archive_member_id + "/" + v.source.content_version_id, JSON.stringify(v.source_title.values), <select className="max-w-full rounded-md border border-border p-2" aria-label={"关联目标曲目，成员 #" + v.source.archive_member_id} disabled={disabled || adding.includes(v.source.archive_member_id)} value={selected[v.source.archive_member_id] || ""} onChange={e => setSelected(old => ({ ...old, [v.source.archive_member_id]: Number(e.target.value) }))}><option value="">不关联</option>{targets.map(({ track, disc }) => <option key={track.id} value={track.id} disabled={!available(track.id, v.source) || Object.entries(selected).some(([member, id]) => Number(member) !== v.source.archive_member_id && id === track.id)}>#{track.id} · 碟{disc.number ?? "未知"} / 轨{track.number ?? track.raw_number ?? "未知"} · {track.title ?? "未知"}{track.id === v.track_id ? "（位置候选）" : ""}{detail?.replacement ? available(track.id,v.source)?"（拟替换）":"（不可替换）" : !available(track.id, v.source) ? "（已有活动音源）" : active.has(track.id) ? "（原关系）" : ""}</option>)}</select>, proposal ? <label className="flex items-start gap-2"><input type="checkbox" aria-label={"补齐缺失曲目，成员 #" + proposal.archive_member_id} disabled={disabled || !!selected[proposal.archive_member_id]} checked={adding.includes(proposal.archive_member_id)} onChange={e => setAdding(old => e.target.checked ? [...old, proposal.archive_member_id] : old.filter(id => id !== proposal.archive_member_id))} /><span>新增碟 #{proposal.track.disc_id} / 轨 {proposal.track.number}（原始编号 {proposal.track.raw_number}）：{proposal.track.title}</span></label> : "—"];
      })} />
      <p role="status">{detail?.replacement ? "本次拟替换 "+mapped.length+" 首；未选来源保持不变。" : "补齐及关联影响：保留并关联 "+mapped.length+" 首，新增并关联 "+adding.length+" 首，未选来源 "+(candidate.tracks.length-mapped.length-adding.length)+" 首；不覆盖已有字段，不自动认定整版完整。"}</p>
      <Status error={error} loading={false} />
      <Button disabled={disabled || !coverage || !!detail?.replacement&&!mapped.length} onClick={confirm}>{detail?.replacement ? "获取当前替换预览" : detail ? "返回发行详情并重新预览" : adding.length ? "确认补齐及所选固定音频" : "确认归属及所选固定音频"}</Button>
    </>}
  </div>;
}

const states: Record<string, string> = { equal: "相同", different: "不同", ambiguous: "多值或冲突", unknown: "未知", position_equal: "位置相同", position_absent: "未见此位置", positions_equal: "已知位置一致", partial_or_unknown: "部分或未知", over_limit: "结构超限，未比较" };
const label = (state: string) => states[state] ?? state;
export function LocalCandidates({ preview, openRelease, disabled, submit }: { preview: TagPreview; openRelease: (id: number) => void; disabled: boolean; submit: (payload: ReviewedLocalMatch) => void }) {
  const album = preview.fields.ALBUM;
  const catalog = preview.fields.CATALOGNUMBER;
  const [query, setQuery] = useState(album?.state === "single" ? album.values[0] : catalog?.state === "single" ? catalog.values[0] : "");
  const [artist, setArtist] = useState("");
  const [labelQuery, setLabelQuery] = useState("");
  const [catalogQuery, setCatalogQuery] = useState("");
  const hasQuery = !!(query.trim() || artist.trim() || labelQuery.trim() || catalogQuery);
  const [result, setResult] = useState<Result>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef(false);
  async function search() {
    if (running.current || disabled || !hasQuery) return;
    running.current = true; setBusy(true); setError(""); setResult(undefined);
    try {
      setResult(await api<Result>("/archives/" + preview.archive_id + "/local-candidates", "POST", { conditions: { text: query.trim(), artist: artist.trim(), label: labelQuery.trim(), catalog_number: catalogQuery }, sources: preview.tracks.map(v => v.source) }));
    } catch (e) { setError(String(e) + "；请核查来源或缩小查询范围（最多50个发行候选）。"); }
    finally { running.current = false; setBusy(false); }
  }
  return <Card title="本地已有发行版候选">
    <p className="text-sm text-muted-foreground">仅本地资料。以明确选中的成员及版本比较已知字段和碟轨位置；排序不是置信度，位置相同不证明音频或发行身份一致，不自动建立归属。</p>
    <form className="my-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); void search(); }}>
      <Field label="本地候选搜索"><Input value={query} disabled={busy || disabled} onChange={e => { setQuery(e.target.value); setResult(undefined); }} /></Field>
      <Field label="候选艺术家条件"><Input value={artist} disabled={busy || disabled} onChange={e => { setArtist(e.target.value); setResult(undefined); }} /></Field>
      <Field label="候选厂牌条件"><Input value={labelQuery} disabled={busy || disabled} onChange={e => { setLabelQuery(e.target.value); setResult(undefined); }} /></Field>
      <Field label="候选精确目录号"><Input value={catalogQuery} disabled={busy || disabled} onChange={e => { setCatalogQuery(e.target.value); setResult(undefined); }} /></Field>
      <Button type="submit" disabled={busy || disabled || !hasQuery}>比较本地候选</Button>
    </form>
    <Status error={error} loading={busy} />
    {result && <><p>查询：{result.conditions ? [result.conditions.text, result.conditions.artist, result.conditions.label, result.conditions.catalog_number].filter(Boolean).join(" / ") : result.query}；候选 {result.candidates.length} 个。</p>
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

/** 复用普通分轨候选审核组件，以固定发行身份返回草稿，不直接写入。 */
export function ExactLocalCandidates({preview, detail, disabled}: {preview: TagPreview; detail: DetailReview; disabled: boolean}) {
  const [candidate,setCandidate]=useState<Candidate>();
  const [error,setError]=useState("");
  const [revision,setRevision]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    setCandidate(undefined);setError("");
    readReleaseDetailLocalPreview((path,method,body,signal)=>api<Result>(path,method,body,signal),detail.archiveID,detail.releaseID,preview.tracks.map(v=>v.source),controller.signal).then(v=>{if(!controller.signal.aborted)setCandidate(v);}).catch(e=>{if(!controller.signal.aborted)setError(String(e));});
    return ()=>controller.abort();
  },[preview,detail.archiveID,detail.releaseID,revision]);
  return <Card title="固定发行目标的普通分轨审核">
    <p>目标发行 #{detail.releaseID} · 来源档案 #{detail.archiveID} · 已审核来源 {preview.tracks.length} 个</p>
    <Status error={error} loading={!candidate}/>
    <Button type="button" variant="outline" disabled={disabled || (!candidate&&!error)} onClick={()=>setRevision(v=>v+1)}>重新读取目标证据</Button>
    {candidate&&<>
      <h3 className="font-medium break-words">{candidate.release.title} · 发行版 #{candidate.release.id}</h3>
      <p className="text-sm">{candidate.release.edition??"版本未知"} · {candidate.known_tracks} 个登记轨位 · {label(candidate.structure_state)}</p>
      <Table headers={["字段","原始标签","目标值","比较"]} rows={candidate.fields.map(f=>[f.field,JSON.stringify(f.source.values),JSON.stringify(f.target),label(f.state)])}/>
      <Table headers={["成员 / 版本","碟 / 轨","原始标题","目标标题","证据"]} rows={candidate.tracks.map(v=>[v.source.archive_member_id+" / "+v.source.content_version_id,(v.disc??"未知")+" / "+(v.track??"未知"),JSON.stringify(v.source_title.values),v.target_title??"未知",label(v.state)+" / "+label(v.title_state)])}/>
      <CandidateConfirmation key={candidate.evidence_key} candidate={candidate} disabled={disabled} detail={detail} submit={()=>{throw new Error("发行详情审核不可直接提交");}}/>
    </>}
  </Card>;
}
