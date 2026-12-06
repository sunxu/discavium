import { useState } from "react";
import { api } from "./api";
import type { Disc, MusicBrainzInitialSource, Release, Track } from "./api";
import { Status, Table } from "./common";
import { Button } from "./ui";

type Receipt = { request_key: string; license: string; confirmed_at: string; release: Release; discs: { disc: Disc; tracks: Track[] }[]; preview: { fetched_at: string; source: { id: string; title: string } } };

export function MusicBrainzInitialEvidence({ source, kind, id, field }: { source: MusicBrainzInitialSource; kind: string; id: number; field: string }) {
  const [value, setValue] = useState<Receipt>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function read() {
    setBusy(true); setError("");
    try {
      const v = await api<Receipt>("/releases/" + source.release_id + "/musicbrainz-import");
      if (v.request_key !== source.request_key || v.release.id !== source.release_id) throw new Error("初始导入凭据不匹配");
      setValue(v);
    } catch (e) { setError(String(e)); }
    finally { setBusy(false); }
  }
  function importedValue(v: Receipt): unknown {
    if (kind === "release" && id === v.release.id) return v.release[field as keyof Release];
    for (const d of v.discs) {
      if (kind === "disc" && id === d.disc.id) return d.disc[field as keyof Disc];
      if (kind === "track") {
        const t = d.tracks.find(x => x.id === id);
        if (t) return t[field as keyof Track];
      }
    }
    return undefined;
  }
  return <div className="space-y-1"><p>MusicBrainz 初始导入 · 发行 #{source.release_id}</p>
    <Button type="button" variant="outline" disabled={busy} onClick={() => void read()}>查看初始导入字段凭据</Button>
    <Status error={error} loading={busy} />
    {value && <div className="space-y-1">
      <p>历史来源 MusicBrainz · {value.license} · 获取 {value.preview.fetched_at} · 确认 {value.confirmed_at}</p>
      <p className="break-all">发行 MBID：{value.preview.source.id}；请求：{value.request_key}</p>
      <Table headers={["导入对象", "字段", "导入时实际值"]} rows={[[kind + " #" + id, field, JSON.stringify(importedValue(value)) ?? "未采用"]]} />
      <details><summary>原始白名单导入证据</summary><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(value.preview.source, null, 2)}</pre></details>
    </div>}
  </div>;
}
