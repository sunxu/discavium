import type { MemberEvidence } from "./api";

export const memberEvidenceHeaders = ["登记路径", "格式", "字节", "关系 / 登记观察", "技术标识及历史"];
export function memberEvidenceCells(v: MemberEvidence) {
  const single = v.location_count === 1;
  return [
    <div>{v.location_count ? v.relative_path : "无当前登记位置"}{v.location_count > 1 && <div className="text-sm text-muted-foreground">共 {v.location_count} 个位置，仅展示首个；需另选固定来源</div>}</div>,
    single ? v.format || "其他" : "待核查",
    single ? v.size : "—",
    <div>{v.ended_at ? "已解除" : "已确认"}<div>{single ? v.observation_state : "未知 / 待选择"}</div></div>,
    <details><summary>标识及历史</summary><p>成员 ID：{v.id}；文件 ID：{v.original_file_id}</p><p>确认：{v.confirmed_at}；解除：{v.ended_at ?? "—"}</p></details>,
  ];
}
