import { recoveryHeaders } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, uploadCover } from "./api";
import type { CoverChange, CoverView, CoverSource, PictureObservation, TagReceipt, FileEntry, MetadataRawSource, ArchiveLink, Member } from "./api";
import { ConfirmedSourcePicker, validID } from "./confirmed-source-picker";
import { Field, Paged, Status, useLoad, useMutation } from "./common";
import { Button, Card, Input } from "./ui";

const modes = { default: "默认规则", selected: "独立封面", cleared: "明确清除" };
function evidence(v: CoverChange) {
  const names: Record<string, string> = { upload: "本地上传", embedded: "FLAC 内嵌图", directory: "登记目录图" };
  return <div>{v.source_kind ? names[v.source_kind] ?? v.source_kind : "—"}{v.source && <p>位置 #{v.source.location_id} · 成员 #{v.source.archive_member_id} · 版本 #{v.source.content_version_id}{v.source.track_id != null && " · 曲目 #" + v.source.track_id}{v.source.picture_index != null && " · 图片 #" + v.source.picture_index}</p>}{v.restored_from_id != null && <p>恢复封面历史 #{v.restored_from_id}</p>}{v.selected_from_id != null && <p>选择发行版封面历史 #{v.selected_from_id}</p>}</div>;
}

function EmbeddedChoices({ source, choose, busy }: { source: CoverSource; choose: (v: CoverSource) => void; busy: boolean }) {
  const result = useLoad<PictureObservation>("/files/" + source.location_id + "/pictures");
  return <div className="space-y-2"><Status error={result.error} loading={!result.data} />{result.data && (result.data.version_id !== source.content_version_id ? <p role="alert">现场版本与所选版本不同，拒绝采用。</p> : result.data.pictures.map((v, i) => <div key={i} className="flex flex-wrap items-center gap-2 text-sm"><span>图片 #{i} · {v.type === 3 ? "正面" : "其他用途"} · {v.mime} · {v.width} × {v.height} · {v.data_length} B</span><Button variant="outline" disabled={busy || v.type !== 3 || !["image/png", "image/jpeg"].includes(v.mime) || v.data_length > 8 * 1024 * 1024} onClick={() => choose({ ...source, picture_index: i })}>预览内嵌封面 #{i}</Button></div>))}</div>;
}

function CandidatePreview({ path, kind, source, busy, adopt }: {
  path: string; kind: "embedded" | "directory"; source: CoverSource; busy: boolean; adopt: (source: CoverSource, sha256: string) => void;
}) {
  const [candidate, setCandidate] = useState<{ url: string; sha256: string } | null>(null);
  const [error, setError] = useState("");
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    let url: string | undefined;
    async function read() {
      try {
        const response = await fetch("/api" + path + "/preview", { method: "POST", credentials: "same-origin", headers: { ...recoveryHeaders(), "Content-Type": "application/json", "X-Discavium-Write": "1" }, body: JSON.stringify({ kind, source }), signal: controller.signal });
        if (!response.ok) throw new Error(response.status + " " + (await response.text()).trim());
        const sha256 = response.headers.get("X-Cover-SHA256") ?? "";
        const blob = await response.blob();
        if (!/^[0-9a-f]{64}$/.test(sha256) || !["image/png", "image/jpeg"].includes(blob.type) || blob.size < 1 || blob.size > 8 * 1024 * 1024) throw new Error("预览响应无效");
        if (controller.signal.aborted) return;
        url = URL.createObjectURL(blob);
        setCandidate({ url, sha256 });
      } catch (e) { if (!controller.signal.aborted) setError(String(e)); }
    }
    void read();
    return () => { controller.abort(); if (url) URL.revokeObjectURL(url); };
  }, [path, kind, source]);
  return <div className="space-y-2">
    <Status error={error} loading={!candidate} />
    {candidate && <><img className="max-h-48 max-w-full object-contain" alt="待确认封面预览" src={candidate.url} onLoad={() => setLoaded(true)} onError={() => { setLoaded(false); setError("图片预览失败"); }} />
      <Button type="button" variant="outline" disabled={busy || !loaded || !!error} onClick={() => adopt(source, candidate.sha256)}>{kind === "embedded" ? "采用内嵌封面 #" + source.picture_index : "采用登记目录图片"}</Button></>}
  </div>;
}

function CoverFileChoices({ originalFileID, versionID, kind, busy, choose }: {
  originalFileID: number; versionID?: number; kind: "embedded" | "directory"; busy: boolean; choose: (v: FileEntry) => void;
}) {
  return <Paged<FileEntry> path={"/files?original_file_id=" + originalFileID} id={v => v.location_id} headers={["位置", "版本", "路径", "格式", "登记观察", "操作"]} cells={v => [v.location_id, v.version_id, v.relative_path, v.format, v.observation_state, <Button type="button" variant="outline" disabled={busy || v.original_file_id !== originalFileID || !validID(v.location_id) || !validID(v.version_id) || v.observation_state !== "observed_unverified" || (kind === "embedded" ? v.version_id !== versionID || v.format !== "flac" || v.parse_state !== "metadata_parsed" : !["jpg", "jpeg", "png"].includes(v.format))} onClick={() => choose(v)}>选择封面文件 #{v.location_id}</Button>]} />;
}

function EmbeddedFileChoices({ source, busy, choose }: { source: MetadataRawSource; busy: boolean; choose: (v: FileEntry) => void }) {
  const result = useLoad<{ version_id: number; original_file_id: number }>("/versions/" + source.content_version_id);
  return <div className="space-y-2"><Status error={result.error} loading={!result.data} />{result.data && result.data.version_id === source.content_version_id && validID(result.data.original_file_id) && <CoverFileChoices key={result.data.original_file_id} originalFileID={result.data.original_file_id} versionID={source.content_version_id} kind="embedded" busy={busy} choose={choose} />}</div>;
}

function CoverSources({ path, releaseID, trackID, done }: { path: string; releaseID: number; trackID: number | null; done: () => void }) {
  const receipt = useLoad<TagReceipt>("/releases/" + releaseID + "/tag-import");
  const [kind, setKind] = useState<"embedded" | "directory">("embedded");
  const [audio, setAudio] = useState<MetadataRawSource | null>(null);
  const [archiveID, setArchiveID] = useState<number | null>(null);
  const [member, setMember] = useState<Member | null>(null);
  const [file, setFile] = useState<FileEntry | null>(null);
  const [preview, setPreview] = useState<CoverSource | null>(null);
  const [candidate, setCandidate] = useState<CoverSource | null>(null);
  const mutation = useMutation(() => { setPreview(null); setCandidate(null); done(); });
  function clearPreview() { setPreview(null); setCandidate(null); }
  function chooseAudio(v: MetadataRawSource | null) { setAudio(v); setFile(null); clearPreview(); }
  function chooseArchive(v: number) { setArchiveID(v); setMember(null); setFile(null); clearPreview(); }
  function chooseFile(v: FileEntry) { setFile(v); clearPreview(); }
  const source: CoverSource | null = !file ? null : kind === "embedded" && audio && file.version_id === audio.content_version_id
    ? { ...audio, location_id: file.location_id, picture_index: null }
    : kind === "directory" && member && file.original_file_id === member.original_file_id
    ? { archive_member_id: member.id, content_version_id: file.version_id, location_id: file.location_id, track_id: null, picture_index: null } : null;
  function adopt(v: CoverSource, sha256: string) {
    if (window.confirm("确认采用所选固定版本图片为当前对象正面封面？原件不会修改。")) void mutation.run(() => api(path + "/adopt", "POST", { kind, source: v, expected_sha256: sha256 }));
  }
  return <div className="space-y-2">
    <h3 className="font-medium">采用已登记原件封面</h3>
    <Field label="封面来源类型"><select className="rounded border border-border p-2" value={kind} disabled={mutation.busy} onChange={e => { setKind(e.target.value as "embedded" | "directory"); chooseAudio(null); setArchiveID(null); setMember(null); }}><option value="embedded">FLAC 内嵌图</option><option value="directory">登记目录图片</option></select></Field>
    {kind === "embedded" ? <>
      {receipt.data?.sources.filter(v => trackID == null || v.track_id === trackID).map(v => <Button key={v.track_id} type="button" variant="outline" disabled={mutation.busy} onClick={() => chooseAudio(v)}>采用凭据曲目 #{v.track_id}</Button>)}
      <ConfirmedSourcePicker releaseID={releaseID} trackID={trackID ?? undefined} busy={mutation.busy} onSelect={chooseAudio} />
      {audio && <EmbeddedFileChoices key={audio.track_id + ":" + audio.archive_member_id + ":" + audio.content_version_id} source={audio} busy={mutation.busy} choose={chooseFile} />}
    </> : <>
      {receipt.data && <Button type="button" variant="outline" disabled={mutation.busy || !validID(receipt.data.archive_id)} onClick={() => chooseArchive(receipt.data!.archive_id)}>选择凭据封面档案 #{receipt.data.archive_id}</Button>}
      <Paged<ArchiveLink> path={"/releases/" + releaseID + "/archive-links"} id={v => v.id} headers={["档案关系", "档案", "状态", "操作"]} cells={v => [v.id, v.archive_id, v.ended_at ? "历史" : v.coverage, <Button type="button" variant="outline" disabled={mutation.busy || !!v.ended_at || !validID(v.archive_id)} onClick={() => chooseArchive(v.archive_id)}>选择封面档案关系 #{v.id}</Button>]} />
      {archiveID !== null && <Paged<Member> key={"archive:" + archiveID} path={"/archives/" + archiveID + "/members"} id={v => v.id} headers={["成员", "原始文件", "状态", "操作"]} cells={v => [v.id, v.original_file_id, v.ended_at ? "历史" : "已确认", <Button type="button" variant="outline" disabled={mutation.busy || !!v.ended_at || !validID(v.id) || !validID(v.original_file_id)} onClick={() => { setMember(v); setFile(null); clearPreview(); }}>选择封面成员 #{v.id}</Button>]} />}
      {member && <CoverFileChoices key={"member:" + member.id} originalFileID={member.original_file_id} kind="directory" busy={mutation.busy} choose={chooseFile} />}
    </>}
    <p className="text-sm text-muted-foreground">明确选择已登记成员、固定版本及文件位置。后端重新核查业务范围及现场版本，不接受任意路径。</p>
    <div className="grid gap-2 sm:grid-cols-2">
      <Field label="封面档案成员 ID"><Input readOnly value={kind === "embedded" ? audio?.archive_member_id ?? "" : member?.id ?? ""} /></Field>
      <Field label="封面内容版本 ID"><Input readOnly value={kind === "embedded" ? audio?.content_version_id ?? "" : file?.version_id ?? ""} /></Field>
      <Field label="封面文件位置 ID"><Input readOnly value={file?.location_id ?? ""} /></Field>
      {kind === "embedded" && <Field label="封面来源曲目 ID"><Input readOnly value={audio?.track_id ?? ""} /></Field>}
    </div>
    {file && <p className="text-sm">已选文件：{file.relative_path}</p>}
    <Status error={mutation.error} loading={false} />
    <Button disabled={mutation.busy || !source} variant="outline" onClick={() => { if (source) { clearPreview(); if (kind === "embedded") setPreview(source); else setCandidate(source); } }}>{kind === "embedded" ? "读取内嵌图片描述" : "预览登记目录图片"}</Button>
    {preview && <EmbeddedChoices key={JSON.stringify(preview)} source={preview} choose={setCandidate} busy={mutation.busy} />}
    {candidate && <><CandidatePreview key={kind + ":" + JSON.stringify(candidate)} path={path} kind={kind} source={candidate} adopt={adopt} busy={mutation.busy}/><Button type="button" variant="outline" disabled={mutation.busy} onClick={()=>setCandidate(null)}>返回封面选择并保留来源</Button><Button type="button" variant="outline" disabled={mutation.busy} onClick={()=>{setFile(null);clearPreview();}}>取消封面预览</Button></>}
  </div>;
}

function CoverContent({ kind, id, releaseID, onChange }: { kind: "release" | "track"; id: number; releaseID: number; onChange?: () => void }) {
  const path = (kind === "release" ? "/releases/" : "/release-tracks/") + id + "/cover";
  const result = useLoad<CoverView>(path);
  const [revision, setRevision] = useState(0);
  const [file, setFile] = useState<File | null>(null);
  const refresh = () => { result.reload(); setRevision(v => v + 1); onChange?.(); };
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

export function CoverPanel({ kind, id, releaseID, onChange, reveal }: { kind: "release" | "track"; id: number; releaseID: number; onChange?: () => void; reveal?:string }) {
  const [open, setOpen] = useState(!!reveal);
  const [visited,setVisited]=useState(!!reveal);
  const entry=useRef<HTMLDivElement>(null);
  useEffect(()=>{if(reveal){setOpen(true);setVisited(true);requestAnimationFrame(()=>{entry.current?.scrollIntoView({block:"start"});entry.current?.focus({preventScroll:true});});}},[reveal]);
  const title = kind === "release" ? "发行版封面" : "曲目封面";
  return <div ref={entry} tabIndex={-1}><Card title={title}><Button variant="outline" aria-expanded={open} onClick={() => {setVisited(true);setOpen(v => !v);}}>{open ? "收起" : "展开"}{title}</Button>{visited&&<div hidden={!open}><CoverContent kind={kind} id={id} releaseID={releaseID} onChange={onChange}/></div>}</Card></div>;
}
