import { reviewStorage, archiveRequestKey, archiveBatchKey } from "./recovery-storage";
import { useState } from "react";
import { Button, Card } from "./ui";
import { Status, Table } from "./common";
import { copyRequestKey } from "./copy-confirmation";

// 仅发现当前浏览器会话中既有确认入口的冻结记录；不读取载荷、不代发请求。
// 记录存在不证明业务已提交，记录消失不证明技术检查通过。
const kinds = [
  ["cue-confirm", "archive", "CUE 分轨确认"],
  ["tag-confirm", "archive", "原始标签录入"],
  ["local-match", "archive", "归属及固定音频确认"],
  ["batch-confirm", "release", "发行版元数据批次"],
  ["collection-reference", "release", "收藏适用参考"],
  ["musicbrainz-binding", "release", "MusicBrainz 发行身份绑定"],
  ["musicbrainz-track-map", "release", "MusicBrainz 曲目对应"],
  ["musicbrainz-fields", "release", "MusicBrainz 字段采用"],
  ["musicbrainz-recording", "release", "MusicBrainz 录音身份确认"],
] as const;
type Item = { key: string; kind: "archive" | "release"; id: number; label: string };
function readRecords(): { items: Item[]; copyPending: boolean; archivePending: boolean; batchPending: boolean; error: string } {
  try {
    const items: Item[] = [];
    for (const key of reviewStorage.keys()) {
      for (const [prefix, kind, label] of kinds) {
        const start = "discavium:" + prefix + ":";
        if (!key.startsWith(start)) continue;
        const tail = key.slice(start.length);
        const id = Number(tail);
        if (Number.isSafeInteger(id) && id > 0 && String(id) === tail) items.push({ key, kind, id, label });
      }
    }
    items.sort((a,b) => a.kind.localeCompare(b.kind) || a.id-b.id || a.label.localeCompare(b.label));
    return { items, copyPending: reviewStorage.getItem(copyRequestKey) !== null, archivePending: reviewStorage.getItem(archiveRequestKey) !== null, batchPending: reviewStorage.getItem(archiveBatchKey) !== null, error: "" };
  } catch { return { items: [], copyPending: false, archivePending: false, batchPending: false, error: "当前浏览器会话的冻结记录无法读取" }; }
}
export function ReviewRecovery({ openArchive, openRelease, openVerification, openUngrouped }: { openArchive: (id: number) => void; openRelease: (id: number) => void; openVerification: () => void; openUngrouped: () => void }) {
  const [state, setState] = useState(readRecords);
  return <Card title="本会话待恢复的确认">
    <p className="text-sm text-muted-foreground">仅列出当前管理实例中支持导航的冻结记录（建档跨浏览器重启保留，其他确认仍限当前会话），不是完整待处理清单。响应丢失时不能判断是否已提交。打开原对象后核查并重试同一请求；这里不会自动提交、清除记录或改变任何业务状态。</p>
    <Status error={state.error} loading={false} />
    {!state.error && <><p role="status">检测到 {state.items.length + Number(state.copyPending) + Number(state.archivePending) + Number(state.batchPending)} 条冻结记录。</p>
      <Table headers={["对象", "确认类型", "操作"]} rows={[...(state.archivePending ? [["未归组资源","单档案建档",<Button variant="outline" onClick={openUngrouped}>打开建档请求恢复入口</Button>]] : []), ...(state.batchPending ? [["未归组资源","多档案建档",<Button variant="outline" onClick={openUngrouped}>打开建档批次恢复入口</Button>]] : []), ...state.items.map(v => [v.kind === "archive" ? "档案 #" + v.id : "发行版 #" + v.id, v.label, <Button key={v.key} variant="outline" onClick={() => v.kind === "archive" ? openArchive(v.id) : openRelease(v.id)}>打开{v.kind === "archive" ? "档案" : "发行版"} #{v.id} · {v.label}</Button>]), ...(state.copyPending ? [["校验证据","副本人工确认",<Button variant="outline" onClick={openVerification}>打开副本确认恢复入口</Button>]] : [])]} /></>}
    <Button type="button" variant="outline" onClick={() => setState(readRecords())}>刷新本会话冻结记录</Button>
  </Card>;
}
