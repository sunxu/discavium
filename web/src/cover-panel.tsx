import { useState } from "react";
import { api, uploadCover } from "./api";
import type { CoverChange, CoverView, CoverSource, PictureObservation, TagReceipt, FileEntry } from "./api";
import { Field, Paged, Status, positiveID, useLoad, useMutation } from "./common";
import { Button, Card, Input } from "./ui";

const modes = { default: "默认规则", selected: "独立封面", cleared: "明确清除" };
function evidence(v: CoverChange) {
  const names: Record<string, string> = { upload: "本地上传", embedded: "FLAC 内嵌图", directory: "登记目录图" };
  return <div>{v.source_kind ? names[v.source_kind] ?? v.source_kind : "—"}{v.source && <p>位置 #{v.source.location_id} · 成员 #{v.source.archive_member_id} · 版本 #{v.source.content_version_id}{v.source.track_id != null && " · 曲目 #" + v.source.track_id}{v.source.picture_index != null && " · 图片 #" + v.source.picture_index}</p>}{v.restored_from_id != null && <p>恢复封面历史 #{v.restored_from_id}</p>}{v.selected_from_id != null && <p>选择发行版封面历史 #{v.selected_from_id}</p>}</div>;
}

function EmbeddedChoices({ source, adopt, busy }: { source: CoverSource; adopt: (v: CoverSource) => void; busy: boolean }) {
  const result = useLoad<PictureObservation>("/files/" + source.location_id + "/pictures");
  return <div className="space-y-2"><Status error={result.error} loading={!result.data} />{result.data && (result.data.version_id !== source.content_version_id ? <p role="alert">现场版本与所选版本不同，拒绝采用。</p> : result.data.pictures.map((v, i) => <div key={i} className="flex flex-wrap items-center gap-2 text-sm"><span>图片 #{i} · {v.type === 3 ? "正面" : "其他用途"} · {v.mime} · {v.width} × {v.height} · {v.data_length} B</span><Button variant="outline" disabled={busy || v.type !== 3 || !["image/png", "image/jpeg"].includes(v.mime) || v.data_length > 8 * 1024 * 1024} onClick={() => adopt({ ...source, picture_index: i })}>采用内嵌封面 #{i}</Button></div>))}</div>;
}

function CoverSources({ path, releaseID, trackID, done }: { path: string; releaseID: number; trackID: number | null; done: () => void }) {
  const receipt = useLoad<TagReceipt>("/releases/" + releaseID + "/tag-import");
  const [kind, setKind] = useState<"embedded" | "directory">("embedded");
  const [member, setMember] = useState("");
  const [version, setVersion] = useState("");
  const [location, setLocation] = useState("");
  const [track, setTrack] = useState(trackID == null ? "" : String(trackID));
  const [preview, setPreview] = useState<CoverSource | null>(null);
  const [error, setError] = useState("");
  const mutation = useMutation(() => { setPreview(null); done(); });
  function source(): CoverSource {
    return { location_id: positiveID(location), archive_member_id: positiveID(member), content_version_id: positiveID(version), track_id: kind === "embedded" ? positiveID(track) : null, picture_index: null };
  }
  function adopt(v: CoverSource) {
    if (window.confirm("确认采用所选固定版本图片为当前对象正面封面？原件不会修改。")) void mutation.run(() => api(path + "/adopt", "POST", { kind, source: v }));
  }
  function prepare() {
    setError("");
    try {
      const v = source();
      if (kind === "embedded") setPreview(v); else adopt(v);
    } catch (e) { setError(String(e)); }
  }
  function chooseFile(v: FileEntry) { setLocation(String(v.location_id)); setVersion(String(v.version_id)); setPreview(null); }
  return <div className="space-y-2">
    <h3 className="font-medium">采用已登记原件封面</h3>
    <Field label="封面来源类型"><select className="rounded border border-border p-2" value={kind} disabled={mutation.busy} onChange={e => { setKind(e.target.value as "embedded" | "directory"); setPreview(null); setMember(""); setVersion(""); setLocation(""); }}><option value="embedded">FLAC 内嵌图</option><option value="directory">登记目录图片</option></select></Field>
    {kind === "embedded" && receipt.data?.sources.filter(v => trackID == null || v.track_id === trackID).map(v => <Button key={v.track_id} variant="outline" disabled={mutation.busy} onClick={() => { setTrack(String(v.track_id)); setMember(String(v.archive_member_id)); setVersion(String(v.content_version_id)); setLocation(""); setPreview(null); }}>采用凭据曲目 #{v.track_id}</Button>)}
    <p className="text-sm text-muted-foreground">明确填写活动档案成员与固定版本；成员 ID 可在原始档案页查阅。后端核查归属及现场版本，不接受任意路径。</p>
    <div className="grid gap-2 sm:grid-cols-2">
      <Field label="封面档案成员 ID"><Input value={member} disabled={mutation.busy} onChange={e => { setMember(e.target.value); setPreview(null); }} /></Field>
      <Field label="封面内容版本 ID"><Input value={version} disabled={mutation.busy} onChange={e => { setVersion(e.target.value); setPreview(null); }} /></Field>
      <Field label="封面文件位置 ID"><Input value={location} disabled={mutation.busy} onChange={e => { setLocation(e.target.value); setPreview(null); }} /></Field>
      {kind === "embedded" && <Field label="封面来源曲目 ID"><Input value={track} disabled={mutation.busy || trackID != null} onChange={e => { setTrack(e.target.value); setPreview(null); }} /></Field>}
    </div>
    <details><summary className="cursor-pointer text-sm">查找登记文件位置与版本</summary><Paged<FileEntry> path="/files" id={v => v.location_id} headers={["位置", "文件", "版本", "路径", "操作"]} cells={v => [v.location_id, v.original_file_id, v.version_id, v.relative_path, <Button variant="outline" disabled={mutation.busy || (kind === "embedded" ? v.format !== "flac" : !["jpg", "jpeg", "png"].includes(v.format))} onClick={() => chooseFile(v)}>选择封面文件 #{v.location_id}</Button>]} /></details>
    <Status error={error || mutation.error} loading={false} />
    <Button disabled={mutation.busy} variant="outline" onClick={prepare}>{kind === "embedded" ? "读取内嵌图片描述" : "采用登记目录图片"}</Button>
    {preview && <EmbeddedChoices key={JSON.stringify(preview)} source={preview} adopt={adopt} busy={mutation.busy} />}
  </div>;
}

function CoverContent({ kind, id, releaseID }: { kind: "release" | "track"; id: number; releaseID: number }) {
  const path = (kind === "release" ? "/releases/" : "/release-tracks/") + id + "/cover";
  const result = useLoad<CoverView>(path);
  const [revision, setRevision] = useState(0);
  const [file, setFile] = useState<File | null>(null);
  const refresh = () => { result.reload(); setRevision(v => v + 1); };
  const mutation = useMutation(refresh);
  function change(mode: string, historyID?: number) {
    if (window.confirm("确认调整当前对象封面？原件及历史图片保留。")) void mutation.run(() => api(path, "PUT", { mode, ...(historyID == null ? {} : { history_id: historyID }) }));
  }
  const v = result.data;
  return <div className="mt-3 space-y-4">
    <Status error={result.error || mutation.error} loading={!v} />
    {v && <div className="space-y-2"><p>本对象：{modes[v.current.mode]} · 生效：{modes[v.effective.mode]} · {v.inherited ? "继承发行版 #" : "本对象 #"}{v.owner_id}</p>
      {v.effective.image ? <><img className="max-h-48 max-w-full object-contain" alt="生效正面封面" src={"/api/cover-images/" + v.effective.image.id} /><p className="text-sm">图片 #{v.effective.image.id} · {v.effective.image.width} × {v.effective.image.height} · {v.effective.image.byte_length} B</p>{evidence(v.effective)}</> : <p>无生效封面</p>}
      <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={mutation.busy || v.current.mode === "cleared"} onClick={() => change("cleared")}>明确清除封面</Button><Button variant="outline" disabled={mutation.busy || v.current.mode === "default"} onClick={() => change("default")}>恢复默认封面</Button><Button variant="outline" onClick={refresh}>刷新封面</Button></div>
    </div>}
    <div className="space-y-2"><h3 className="font-medium">本地上传正面封面</h3><Field label="本地封面文件"><Input type="file" accept="image/jpeg,image/png" disabled={mutation.busy} onChange={e => setFile(e.target.files?.[0] ?? null)} /></Field><Button disabled={mutation.busy || !file} onClick={() => { if (file && window.confirm("确认上传并选择此原图？")) void mutation.run(() => uploadCover(path, file)); }}>上传并选择封面</Button></div>
    <CoverSources path={path} releaseID={releaseID} trackID={kind === "track" ? id : null} done={refresh} />
    <div><h3 className="font-medium">封面选择历史</h3><Paged<CoverChange> key={revision} path={path + "/history"} id={v => v.id} headers={["ID", "状态", "图片", "来源", "时间", "操作"]} cells={v => [v.id, modes[v.mode], v.image ? <a className="underline" href={"/api/cover-images/" + v.image.id} target="_blank" rel="noreferrer">原图 #{v.image.id}</a> : "—", evidence(v), v.changed_at, <Button variant="outline" disabled={mutation.busy} onClick={() => change("restore", v.id)}>恢复封面 #{v.id}</Button>]} /></div>
  </div>;
}

export function CoverPanel({ kind, id, releaseID }: { kind: "release" | "track"; id: number; releaseID: number }) {
  const [open, setOpen] = useState(false);
  const title = kind === "release" ? "发行版封面" : "曲目封面";
  return <Card title={title}><Button variant="outline" onClick={() => setOpen(v => !v)}>{open ? "收起" : "展开"}{title}</Button>{open && <CoverContent kind={kind} id={id} releaseID={releaseID} />}</Card>;
}
