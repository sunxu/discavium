import {recheckReceiptMatches} from "./independent-evidence-review";
import type { ArchiveLink, TagSource, Disc, Track } from "./api";
import type { LocalMatchReceipt, ReviewedLocalMatch, ReviewedLocalTrack } from "./local-candidates";
import { readReleaseDetailLocalPreview } from "./release-detail-local-preview";

type Candidate = LocalMatchReceipt["evidence"];
type Coverage = "unknown" | "partial" | "whole";
export type LocalReviewDraft = {
  archiveID: number;
  releaseID: number;
  evidenceKey: string;
  coverage: Coverage;
  sources: readonly TagSource[];
  mappings: readonly ReviewedLocalTrack[];
  // 仅用于人类可读预览，不进入确认请求或证据键。
  sourceDisplays?: readonly SourceDisplay[];
};
export type SourceDisplay = TagSource & { path:string; original_file_id:number; location_id:number; storage_id:number };
export type LocalPlanRow = {
  source: TagSource;
  targetTrackID: number | null;
  action: "new" | "unchanged" | "unassociated";
  reason: string;
  sourceDisplay?: SourceDisplay;
  sourceTitle: string;
  sourceDisc: number|null;
  sourceTrack: number|null;
  target?: {disc:Disc;track:Track};
};
export type LocalPlan = {
  draft: LocalReviewDraft;
  existingLinkID: number | null;
  rows: LocalPlanRow[];
  unchangedTrackIDs: number[];
  remainingUnassociated: number;
  payload: ReviewedLocalMatch;
};
const validID = (id: number) => Number.isSafeInteger(id) && id > 0;
const sameSource = (a: TagSource, b: TagSource) => a.archive_member_id === b.archive_member_id && a.content_version_id === b.content_version_id;
const copySource = (s: TagSource): TagSource => ({archive_member_id: s.archive_member_id, content_version_id: s.content_version_id});
const coverageOK = (v: string): v is Coverage => v === "unknown" || v === "partial" || v === "whole";

// 只对唯一、明确且空闲的目标轨位建议，不增加登记曲目。
export function localQuickSuggestions(candidate: Candidate): ReviewedLocalTrack[] {
  if (candidate.structure_state === "over_limit" || !/^[0-9a-f]{64}$/.test(candidate.evidence_key) || candidate.tracks.some(row => row.observation_state !== "observed_unverified")) return [];
  const targetIDs = new Set((candidate.target_discs ?? []).flatMap(d => d.tracks.map(t => t.id)));
  const active = candidate.active_tracks ?? [];
  const occupied = new Set(active.map(v => v.track_id));
  const fixed = active.flatMap(v => v.reusable_source ? [v.reusable_source] : []);
  const matches = candidate.tracks.filter(row => row.state === "position_equal" && row.title_state === "equal" && row.track_id !== null && targetIDs.has(row.track_id) && !occupied.has(row.track_id) && !fixed.some(s => s.archive_member_id === row.source.archive_member_id || s.content_version_id === row.source.content_version_id));
  return matches.filter(row => matches.filter(other => other.track_id === row.track_id || other.source.archive_member_id === row.source.archive_member_id || other.source.content_version_id === row.source.content_version_id).length === 1).map(row => ({...copySource(row.source), track_id: row.track_id!}));
}

// null 只表示真实查询确认没有活动归属；未知、超限和失败不得作为 null。
export function buildLocalPlan(draft: LocalReviewDraft, candidate: Candidate, link: ArchiveLink | null, requestKey: string): LocalPlan {
  if (!validID(draft.archiveID) || !validID(draft.releaseID) || candidate.release.id !== draft.releaseID || !coverageOK(draft.coverage)) throw new Error("来源、目标发行或归属声明无效");
  if (!/^[0-9a-f]{64}$/.test(draft.evidenceKey) || draft.evidenceKey !== candidate.evidence_key || candidate.structure_state === "over_limit") throw new Error("审核证据已变化，请重新审核");
  if (requestKey.length < 16 || requestKey.length > 128 || requestKey.trim() !== requestKey) throw new Error("确认请求键无效");
  if (link !== null && (!validID(link.id) || link.archive_id !== draft.archiveID || link.release_id !== draft.releaseID || link.ended_at !== null || !coverageOK(link.coverage))) throw new Error("当前归属身份不一致，请重新核查");
  if (link !== null && link.coverage !== draft.coverage) throw new Error("已有归属声明不同，请通过既有归属维护入口处理");
  const expected = new Map<number, number>();
  for (const s of draft.sources) {
    if (!validID(s.archive_member_id) || !validID(s.content_version_id) || expected.has(s.archive_member_id)) throw new Error("审核来源无效或重复");
    expected.set(s.archive_member_id, s.content_version_id);
  }
  const actual = new Map<number, number>();
  for (const row of candidate.tracks) {
    const s = row.source;
    if (actual.has(s.archive_member_id) || expected.get(s.archive_member_id) !== s.content_version_id || row.observation_state !== "observed_unverified") throw new Error("来源范围、版本或观察证据已变化");
    actual.set(s.archive_member_id, s.content_version_id);
  }
  if (!expected.size || actual.size !== expected.size) throw new Error("来源范围不完整");
  const targets = new Set<number>();
  const targetDetails = new Map<number,{disc:Disc;track:Track}>();
  for (const disc of candidate.target_discs ?? []) {
    if (disc.disc.release_id !== draft.releaseID) throw new Error("目标碟片身份不一致");
    for (const track of disc.tracks) {
      if (!validID(track.id) || track.disc_id !== disc.disc.id || targets.has(track.id)) throw new Error("目标曲目身份无效或重复");
      targets.add(track.id);
      targetDetails.set(track.id,{disc:disc.disc,track});
    }
  }
  if (targets.size !== candidate.known_tracks) throw new Error("目标曲目范围不完整");
  const active = new Map<number, NonNullable<Candidate["active_tracks"]>[number]>();
  for (const fixed of candidate.active_tracks ?? []) {
    if (!targets.has(fixed.track_id) || active.has(fixed.track_id)) throw new Error("活动音源证据不完整或重复");
    active.set(fixed.track_id, fixed);
  }
  const selected = new Map<number, ReviewedLocalTrack>();
  const usedTracks = new Set<number>();
  const usedVersions = new Set<number>();
  for (const mapping of draft.mappings) {
    if (expected.get(mapping.archive_member_id) !== mapping.content_version_id || !targets.has(mapping.track_id) || selected.has(mapping.archive_member_id) || usedTracks.has(mapping.track_id) || usedVersions.has(mapping.content_version_id)) throw new Error("映射来源、目标无效或重复");
    const occupied = active.get(mapping.track_id);
    if (occupied && (!occupied.reusable_source || !sameSource(occupied.reusable_source, mapping))) throw new Error("目标已有其他活动音源，不允许覆盖");
    if ([...active.values()].some(v => v.track_id !== mapping.track_id && v.reusable_source && (v.reusable_source.archive_member_id === mapping.archive_member_id || v.reusable_source.content_version_id === mapping.content_version_id))) throw new Error("该来源已有其他固定对应");
    selected.set(mapping.archive_member_id, {...copySource(mapping), track_id: mapping.track_id});
    usedTracks.add(mapping.track_id);
    usedVersions.add(mapping.content_version_id);
  }
  const mappings: ReviewedLocalTrack[] = [];
  const rows: LocalPlanRow[] = candidate.tracks.map(row => {
    const source = copySource(row.source);
    const sourceDisplay=draft.sourceDisplays?.find(v=>sameSource(v,source));
    const display={source,sourceDisplay,sourceTitle:row.source_title.values?.join(" / ")??"",sourceDisc:row.disc,sourceTrack:row.track};
    const picked = selected.get(source.archive_member_id);
    const existing = [...active.values()].find(v => v.reusable_source && sameSource(v.reusable_source, source));
    if (existing) return {...display, targetTrackID: existing.track_id, target:targetDetails.get(existing.track_id), action: "unchanged", reason: "已有固定关系，保持不变"};
    if (!picked) return {...display, targetTrackID: null, action: "unassociated", reason: "本次未明确选择对应"};
    mappings.push(picked);
    return {...display, targetTrackID: picked.track_id, target:targetDetails.get(picked.track_id), action: "new", reason: "明确审核的空闲轨位"};
  });
  if (link && !mappings.length) throw new Error("已有相同归属且无新增对应，本次没有业务变化");
  const payload: ReviewedLocalMatch = {request_key: requestKey, release_id: draft.releaseID, evidence_key: draft.evidenceKey, coverage: draft.coverage, expected_archive_link_id: link?.id ?? 0, sources: candidate.tracks.map(row => copySource(row.source)), mappings};
  return {draft: {...draft, sources: draft.sources.map(copySource), mappings: draft.mappings.map(v => ({...copySource(v), track_id: v.track_id}))}, existingLinkID: link?.id ?? null, rows, unchangedTrackIDs: [...active.keys()], remainingUnassociated: targets.size - active.size - mappings.length, payload};
}

export async function repreviewLocalPlan(draft: LocalReviewDraft, request: Parameters<typeof readReleaseDetailLocalPreview>[0], readLink: (archiveID: number, releaseID: number, signal?: AbortSignal) => Promise<ArchiveLink | null>, requestKey: string, signal?: AbortSignal): Promise<LocalPlan> {
  const frozen = {...draft, sources: draft.sources.map(copySource), mappings: draft.mappings.map(v => ({...copySource(v), track_id: v.track_id}))};
  const candidate = await readReleaseDetailLocalPreview(request, frozen.archiveID, frozen.releaseID, frozen.sources, signal);
  const link = await readLink(frozen.archiveID, frozen.releaseID, signal);
  if (signal?.aborted) throw new Error("审核对象已变化，请重新预览");
  return buildLocalPlan(frozen, candidate, link, requestKey);
}

export function strictLocalReceiptMatches(archiveID: number, p: ReviewedLocalMatch, receipt: LocalMatchReceipt): boolean {
  if(!recheckReceiptMatches(p.recheck,receipt.rechecked_evidence,receipt.mappings?.[0]?.track_asset_link_id))return false;
  const evidenceSources = receipt.evidence?.tracks;
  if (!Array.isArray(evidenceSources) || evidenceSources.length !== p.sources.length || new Set(evidenceSources.map(v=>v.source.archive_member_id)).size !== p.sources.length || !p.sources.every(source=>evidenceSources.some(v=>sameSource(source,v.source)))) return false;
  return p.expected_archive_link_id !== undefined && receipt.request_key === p.request_key && receipt.archive_id === archiveID && receipt.release_id === p.release_id && receipt.coverage === p.coverage && receipt.evidence.release.id === p.release_id && receipt.evidence.evidence_key === p.evidence_key && validID(receipt.archive_release_link_id) && (p.expected_archive_link_id === 0 || receipt.archive_release_link_id === p.expected_archive_link_id) && !receipt.added_tracks?.length && receipt.mappings.length === p.mappings.length && receipt.mappings.every((v, i) => sameSource(v, p.mappings[i]) && v.track_id === p.mappings[i].track_id && validID(v.track_asset_link_id));
}

export function localPlanReceiptMatches(plan: LocalPlan, receipt: LocalMatchReceipt): boolean {
  return strictLocalReceiptMatches(plan.draft.archiveID, plan.payload, receipt);
}
