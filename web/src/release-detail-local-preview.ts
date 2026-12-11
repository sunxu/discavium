import type { TagSource } from "./api";
import type { LocalMatchReceipt } from "./local-candidates";

type Candidate = LocalMatchReceipt["evidence"];
type CandidateResult = { candidates: Candidate[] };
type Request = (path: string, method: string, body: unknown, signal?: AbortSignal) => Promise<CandidateResult>;

// 固定目标真实 ID 和明确成员/版本；不按名称或候选顺序选择发行。
export async function readReleaseDetailLocalPreview(request: Request, archiveID: number, releaseID: number, sources: readonly TagSource[], signal?: AbortSignal): Promise<Candidate> {
  const validID = (id: number) => Number.isSafeInteger(id) && id > 0;
  if (!validID(archiveID) || !validID(releaseID) || !sources.length || sources.length > 50) throw new Error("请明确选择档案、目标发行及不超过50个音频成员");
  const expected = new Map<number, number>();
  for (const source of sources) {
    if (!validID(source.archive_member_id) || !validID(source.content_version_id) || expected.has(source.archive_member_id)) throw new Error("来源成员或版本无效、重复，请重新选择");
    expected.set(source.archive_member_id, source.content_version_id);
  }
  const result = await request("/archives/" + archiveID + "/local-candidates", "POST", {
    conditions: { id: releaseID },
    sources: Array.from(expected, ([archive_member_id, content_version_id]) => ({ archive_member_id, content_version_id })),
  }, signal);
  if (signal?.aborted) throw new Error("审核对象已变化，请重新预览");
  const candidate = result.candidates[0];
  if (result.candidates.length !== 1 || candidate?.release.id !== releaseID) throw new Error("目标发行不存在或候选身份不一致，请重新核查");
  if (candidate.structure_state === "over_limit" || !/^[0-9a-f]{64}$/.test(candidate.evidence_key)) throw new Error("当前结构证据不完整，不能继续确认");
  const seen = new Set<number>();
  for (const row of candidate.tracks) {
    const source = row.source;
    if (seen.has(source.archive_member_id) || expected.get(source.archive_member_id) !== source.content_version_id) throw new Error("返回的来源成员或版本与审核范围不一致，请重新预览");
    seen.add(source.archive_member_id);
  }
  if (seen.size !== expected.size) throw new Error("返回的来源范围不完整，请重新预览");
  return candidate;
}
