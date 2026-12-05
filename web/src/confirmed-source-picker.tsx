import { useState } from "react";
import type { AssetLink, Disc, MetadataRawSource, Track } from "./api";
import { Paged } from "./common";
import { Button } from "./ui";

export function validID(v: number) { return Number.isSafeInteger(v) && v > 0; }

// 只从已有业务关系选择固定来源，不创建关系、不自动绑定。
export function ConfirmedSourcePicker({ releaseID, discID, trackID, busy, onSelect }: {
  releaseID: number; discID?: number; trackID?: number; busy: boolean;
  onSelect: (source: MetadataRawSource | null) => void;
}) {
  const [open, setOpen] = useState(false);
  const [disc, setDisc] = useState<number | null>(null);
  const [track, setTrack] = useState<number | null>(null);
  const selectedDisc = discID ?? disc;
  const selectedTrack = trackID ?? track;
  return <div className="space-y-2">
    <Button type="button" variant="outline" disabled={busy} onClick={() => setOpen(v => !v)}>{open ? "收起已确认音频来源" : "从已确认音频关系选择"}</Button>
    {open && <>
      {discID == null && trackID == null && <Paged<Disc> path={"/releases/" + releaseID + "/discs"} id={v => v.id} headers={["碟片", "编号", "操作"]} cells={v => [v.id, v.number ?? v.raw_number ?? "未知", <Button type="button" variant="outline" disabled={busy || !validID(v.id)} onClick={() => { setDisc(v.id); setTrack(null); onSelect(null); }}>选择来源碟片 #{v.id}</Button>]} />}
      {trackID == null && selectedDisc !== null && <Paged<Track> key={"disc:" + selectedDisc} path={"/discs/" + selectedDisc + "/tracks"} id={v => v.id} headers={["曲目", "轨号", "标题", "操作"]} cells={v => [v.id, v.number ?? v.raw_number ?? "未知", v.title ?? "未知", <Button type="button" variant="outline" disabled={busy || !validID(v.id)} onClick={() => { setTrack(v.id); onSelect(null); }}>选择来源曲目 #{v.id}</Button>]} />}
      {selectedTrack !== null && <Paged<AssetLink> key={"track:" + selectedTrack} path={"/release-tracks/" + selectedTrack + "/asset-links"} id={v => v.id} headers={["音频关系", "成员", "版本", "登记观察", "操作"]} cells={v => [v.id, v.archive_member_id, v.content_version_id, v.observation_state, <Button type="button" variant="outline" disabled={busy || !!v.ended_at || v.track_id !== selectedTrack || ["archive_link_ended", "member_ended", "ended"].includes(v.observation_state) || !validID(v.archive_member_id) || !validID(v.content_version_id)} onClick={() => onSelect({ track_id: v.track_id, archive_member_id: v.archive_member_id, content_version_id: v.content_version_id })}>选择固定来源关系 #{v.id}</Button>]} />}
    </>}
  </div>;
}
