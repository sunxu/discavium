import { useRef, useState } from "react";
import { api } from "./api";
import type { FileEntry } from "./api";
import type { ArchiveSource } from "./archive-batch";
import { cueEncodings } from "./cue-review";
import { Field, Status, Table } from "./common";
import { Button } from "./ui";

type Reference = { reference: string; state: string; candidates: { source: ArchiveSource; path: string; match: string; state: string }[] };
type Evidence = { request: { cue: ArchiveSource; encoding?: string }; decoded_encoding: string; cue_sha256: string; document: { fields: { key: string; value: string }[]; tracks: { number: number; fields: { key: string; value: string }[] }[] }; files: Reference[] };
const states: Record<string, string> = { exact: "名称准确对应（仅建议）", ambiguous: "多个候选，需审核", missing: "无未归组对应来源", unsupported: "格式不支持", name_mismatch: "名称不完全一致", unsafe_or_outside_directory: "不安全或超出同目录", unavailable: "登记观察不可用", candidate: "候选" };
export function UngroupedCUEPanel({ file, selected, disabled, add }: { file: FileEntry; selected: Set<number>; disabled: boolean; add: (source: ArchiveSource) => void }) {
  const [encoding, setEncoding] = useState("");
  const [evidence, setEvidence] = useState<Evidence>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inFlight = useRef(false);
  async function inspect() {
    if (disabled || inFlight.current) return;
    inFlight.current = true; setBusy(true); setError(""); setEvidence(undefined);
    const source = { location_id: file.location_id, original_file_id: file.original_file_id, version_id: file.version_id };
    try {
      const p = await api<Evidence>("/archives/ungrouped-cue-inspect", "POST", { cue: source, encoding });
      if (p.request.cue.location_id !== source.location_id || p.request.cue.original_file_id !== source.original_file_id || p.request.cue.version_id !== source.version_id || (p.request.encoding ?? "") !== encoding || !/^[0-9a-f]{64}$/.test(p.cue_sha256)) throw new Error("CUE 资料身份不匹配，请重新检查");
      setEvidence(p);
    } catch (e) { setError(String(e)); }
    finally { inFlight.current = false; setBusy(false); }
  }
  return <section className="space-y-2">
    <h3 className="font-medium">建档前 CUE 证据</h3>
    <p className="text-sm break-all">{file.relative_path}</p>
    <p className="text-sm text-muted-foreground">仅读取明确选择的登记 CUE。同目录 FILE 对应是成员建议，不证明音频可读、采样范围或发行归属。</p>
    <div className="flex flex-wrap items-end gap-2"><Field label="建档前 CUE 编码"><select className="rounded-md border border-border p-2" disabled={disabled || busy} value={encoding} onChange={e => { setEncoding(e.target.value); setEvidence(undefined); }}><option value="">自动（歧义时明确选择）</option>{cueEncodings.map(e => <option key={e}>{e}</option>)}</select></Field><Button disabled={disabled || busy} onClick={() => void inspect()}>读取未归组 CUE</Button></div>
    <Status error={error} loading={busy}/>
    {evidence && <><p role="status">CUE 原始资料：{evidence.decoded_encoding}；{evidence.document.tracks.length} 首；{evidence.files.length} 个 FILE 引用。</p>
      <Table headers={["FILE", "状态", "登记来源", "操作"]} rows={evidence.files.flatMap((ref, i) => ref.candidates.length ? ref.candidates.map((v, j) => [ref.reference, states[ref.state] ?? "需审核", v.path + " · " + (v.match === "exact" ? "名称一致" : "弱名称证据"), selected.has(v.source.original_file_id) ? "已选成员" : <Button variant="outline" disabled={disabled || busy || v.state !== "candidate"} onClick={() => add(v.source)}>加入 CUE 建议成员 #{i + 1}.{j + 1}</Button>]) : [[ref.reference, states[ref.state] ?? "需审核", "—", "—"]])}/>
      <details><summary>查看原始声明与曲目</summary><Table headers={["字段","值"]} rows={(evidence.document.fields ?? []).map(v => [v.key,v.value])}/><Table headers={["轨号","原始标题"]} rows={evidence.document.tracks.map(v => [v.number, (v.fields ?? []).filter(f => f.key === "TITLE").map(f => f.value).join("；") || "未知"])}/></details>
    </>}
  </section>;
}
