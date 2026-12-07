import type { CUEInitialSource } from "./api";

export function CUEInitialEvidence({source}: {source: CUEInitialSource}) {
  return <details className="space-y-1"><summary className="cursor-pointer">CUE 初始采用 · {source.cue_path}</summary><p>固定版本 #{source.cue_version_id} · {source.track_number ? "曲目 " + source.track_number : "发行"}</p><ul>{source.fields.map(f => <li key={f.line}>第 {f.line} 行：{f.raw}</li>)}</ul><p className="break-all">SHA-256：{source.cue_sha256}</p><p className="break-all">确认凭据：{source.request_key}</p></details>;
}
