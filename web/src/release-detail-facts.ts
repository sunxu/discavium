import type { CollectionRelease, EffectiveField, ReleaseCollection } from "./api";

// 持有覆盖的补集不表示未关联，覆盖与现场健康是独立事实。
export function collectionFacts(value?: ReleaseCollection, related?: CollectionRelease) {
  return {
    archives: related?.related_archives ?? null,
    held: value?.held_archives ?? null,
    coverage: !value ? "未知" : value.known_tracks === 0 ? "未登记目标曲目（无覆盖分母）" : value.covered_known_tracks + " / " + value.known_tracks,
    complete: value?.verified_complete_rips ?? null,
    activeAudio: related ? related.has_active_audio ? "有活动音频关联" : "无活动音频关联" : "未知",
  };
}

export function metadataText(field?: Pick<EffectiveField, "state" | "mode" | "value">, fallback?: string | null): string {
  if (!field) return fallback ?? "未知";
  if (field.mode === "cleared" || field.state === "cleared") return "已清除";
  if (field.value === null || field.value === undefined) return "未知";
  if (Array.isArray(field.value)) return field.value.length ? field.value.join("、") : "空列表";
  return typeof field.value === "string" || typeof field.value === "number" ? String(field.value) : "未知";
}
