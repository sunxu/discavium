import { parsedAudio, supportedAudio } from "./import-review-state";
import { reviewStorage } from "./recovery-storage";
import { assertReplacementClear } from "./fixed-source-pending";
import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent } from "react";
import { api, APIError } from "./api";
import type { FileEntry, Member, MemberEvidence, ReviewedTagRelease, TagField, TagPreview, TagReceipt, TagSource, TagTrack } from "./api";
import { memberEvidenceCells, memberEvidenceHeaders } from "./member-evidence";
import { Field, Paged, Status, Table, tagFieldLabel, optionalNumber, optionalText, useLoad } from "./common";
import { ArchiveReviewNavigation, Button, Card, Disclosure, Input } from "./ui";
import { ExactLocalCandidates, LocalCandidates, localMatchStorageKey, readLocalMatch } from "./local-candidates";
import { strictLocalReceiptMatches, type LocalReviewDraft } from "./release-detail-local-plan";
import type { LocalMatchReceipt, ReviewedLocalMatch } from "./local-candidates";
import { CreditFields, creditPayload } from "./release-operations";
import { MusicBrainzQuery } from "./musicbrainz-query";
import type { CreditDraft } from "./release-operations";

type Selected = TagSource & { path: string; original_file_id: number; location_id:number; storage_id:number };
type SourceAudit = { member: Member; files: FileEntry[]; state: "clear" | "attachment" | "review" | "overflow" };
const eligible = (file: FileEntry) => parsedAudio(file) && file.observation_state === "observed_unverified";
const sourceOf = (member: Member, file: FileEntry): Selected => ({ archive_member_id: member.id, content_version_id: file.version_id, original_file_id: file.original_file_id, path: file.relative_path, location_id:file.location_id, storage_id:file.storage_id });
type DiscDraft = { key: number; number: string; raw: string };
type TrackDraft = { tag: TagTrack; discKey: number; number: string; raw: string; title: string; include: boolean; credits: CreditDraft[] };

const single = (field?: TagField) => field?.state === "single" ? field.values[0] : "";
const num = (value: number | null) => value !== null && Number.isSafeInteger(value) && value > 0 ? String(value) : "";
function Tags({ fields }: { fields: Record<string, TagField> }) {
  return <Table headers={["原始字段", "值", "状态"]} rows={Object.entries(fields).map(([key, field]) => [key, field.values.length ? field.values.map((v, i) => <div key={i}>{JSON.stringify(v)}</div>) : "未知", tagFieldLabel(field.state)])} />;
}
function initialStructure(preview: TagPreview) {
  const discs: DiscDraft[] = [];
  const tracks: TrackDraft[] = [];
  for (const tag of preview.tracks) {
    const number = num(tag.disc.number);
    const raw = single(tag.disc.raw);
    // 明确相同规范编号才作为初始分组建议；未知编号分别暂存，不推定为第一碟。
    let disc = number ? discs.find(d => d.number === number) : undefined;
    if (!disc) {
      disc = { key: discs.length + 1, number, raw };
      discs.push(disc);
    } else if (disc.raw !== raw) {
      disc.raw = "";
    }
    tracks.push({ tag, discKey: disc.key, number: num(tag.track.number), raw: single(tag.track.raw), title: single(tag.fields.TITLE), include: true, credits: [] });
  }
  return { discs, tracks };
}
function ReviewForm({ preview, paths, audit, submit, busy, error }: { preview: TagPreview; paths: Selected[]; audit?: SourceAudit[]; submit: (payload: ReviewedTagRelease) => void; busy: boolean; error: string }) {
  const [title, setTitle] = useState(single(preview.fields.ALBUM));
  const [date, setDate] = useState(single(preview.fields.DATE));
  const [label, setLabel] = useState(single(preview.fields.LABEL));
  const [catalog, setCatalog] = useState(single(preview.fields.CATALOGNUMBER));
  const [edition, setEdition] = useState("");
  const [credits, setCredits] = useState<CreditDraft[]>([]);
  const [structure] = useState(() => initialStructure(preview));
  const [discs, setDiscs] = useState(structure.discs);
  const [tracks, setTracks] = useState(structure.tracks);
  const [ack, setAck] = useState(false);
  const [partialAck, setPartialAck] = useState(false);
  const included = tracks.filter(t => t.include);
  const uncovered = audit?.filter(row => row.state !== "attachment" && !included.some(t => t.tag.source.archive_member_id === row.member.id));
  const partial = !audit || !!uncovered?.length || included.length !== paths.length;
  const [localError, setLocalError] = useState("");
  function updateTrack(i: number, change: Partial<TrackDraft>) {
    setTracks(old => old.map((v, j) => j === i ? { ...v, ...change } : v));
    setAck(false); setPartialAck(false);
  }
  function updateDisc(key: number, change: Partial<DiscDraft>) {
    setDiscs(old => old.map(v => v.key === key ? { ...v, ...change } : v));
    setAck(false);
  }
  function confirm(e: FormEvent) {
    e.preventDefault();
    setLocalError("");
    try {
      if (!ack || !title.trim()) throw new Error("请审核并明确确认发行资料");
      const chosen = tracks.filter(t => t.include);
      if (!chosen.length) throw new Error("至少选择一条曲目");
      if (partial && !partialAck) throw new Error("来源覆盖不完整或未知，请明确确认仅录入所选曲目");
      if (chosen.some(t => t.tag.observation_state !== "observed_unverified")) throw new Error("存在非当前登记观察或冲突版本，请排除或重新扫描后预览");
      const used = discs.filter(d => chosen.some(t => t.discKey === d.key));
      const knownDiscs = new Set<number>();
      const payloadDiscs = used.map(d => {
        const number = optionalNumber(d.number);
        if (number !== null && knownDiscs.has(number)) throw new Error("规范碟号重复，请审核分组");
        if (number !== null) knownDiscs.add(number);
        const seen = new Set<number>();
        const reviewedTracks = chosen.filter(t => t.discKey === d.key).map(t => {
          const n = optionalNumber(t.number);
          if (n !== null && seen.has(n)) throw new Error("同一碟片规范轨号重复，请修正或保留未知");
          if (n !== null) seen.add(n);
          return { source: t.tag.source, track: { number: n, raw_number: optionalText(t.raw), title: optionalText(t.title) }, credits: creditPayload(t.credits) };
        });
        return { disc: { number, raw_number: optionalText(d.raw) }, tracks: reviewedTracks };
      });
      submit({ request_key: crypto.randomUUID(), release: { title, group_id: null, edition: optionalText(edition), release_date: optionalText(date), label: optionalText(label), catalog_number: optionalText(catalog) }, credits: creditPayload(credits), discs: payloadDiscs });
    } catch (e) { setLocalError(String(e)); }
  }
  return <form aria-label="普通分轨录入审核" className="space-y-4" onSubmit={confirm}>
    <fieldset disabled={busy} className="space-y-4">
      <Card title="录入覆盖范围"><p>拟录入 {included.length} / {paths.length} 首已选音频；{audit ? "未纳入或待处理的音频/未知成员：" + uncovered!.length : "尚未核查全部档案成员，整体覆盖未知"}。</p><p className="text-sm text-muted-foreground">登记范围不证明发行版完整。录入只创建所选碟轨，不自动关联档案或音频。</p>{partial && <label className="flex items-start gap-2"><input type="checkbox" checked={partialAck} onChange={e => { setPartialAck(e.target.checked); setAck(false); }} />我确认来源覆盖不完整或未知，仅录入所选曲目</label>}</Card>
      <Card title="发行资料审核">
        <Tags fields={preview.fields} />
        <div className="mt-3 grid gap-3 sm:grid-cols-2" onChange={() => setAck(false)}>
          <Field label="发行版标题"><Input required value={title} onChange={e => setTitle(e.target.value)} /></Field>
          <Field label="发行日期"><Input value={date} onChange={e => setDate(e.target.value)} placeholder="YYYY / YYYY-MM / YYYY-MM-DD" /></Field>
          <Field label="厂牌"><Input value={label} onChange={e => setLabel(e.target.value)} /></Field>
          <Field label="目录号"><Input value={catalog} onChange={e => setCatalog(e.target.value)} /></Field>
          <Field label="版本说明"><Input value={edition} onChange={e => setEdition(e.target.value)} /></Field>
        </div>
        <div className="mt-3"><CreditFields rows={credits} setRows={rows => { setCredits(rows); setAck(false); }} busy={busy} initialNames={preview.fields.ALBUMARTIST?.values} label="发行版署名（搜索并选择独立艺术家）" /></div>
      </Card>
      <Card title="碟片分组审核">
        <p className="mb-3 text-sm text-muted-foreground">同编号仅为分组建议，缺少编号不补造。每条曲目可选择实际碟片；不录入没有选中曲目的空碟片。</p>
        {discs.map(d => <div key={d.key} className="mb-2 grid items-end gap-2 rounded-lg border border-border p-3 sm:grid-cols-3">
          <p>分组 {d.key}</p><Field label="规范碟号"><Input value={d.number} onChange={e => updateDisc(d.key, { number: e.target.value })} /></Field><Field label="原始编号"><Input value={d.raw} onChange={e => updateDisc(d.key, { raw: e.target.value })} /></Field>
        </div>)}
        <Button type="button" variant="outline" disabled={discs.length >= 50} onClick={() => { setDiscs(old => [...old, { key: old.length + 1, number: "", raw: "" }]); setAck(false); }}>新增审核分组</Button>
      </Card>
      {tracks.map((t, i) => <Card key={t.tag.source.archive_member_id} title={"曲目来源 " + t.tag.source.archive_member_id + " / 版本 " + t.tag.source.content_version_id}>
        <p className="break-all text-sm">{paths.find(p => p.archive_member_id === t.tag.source.archive_member_id)?.path}</p>
        <p className="text-sm">登记观察：{t.tag.observation_state}{t.tag.duplicate_position ? " · 原始碟轨位置重复，需审核" : ""}</p>
        <details className="my-2"><summary>查看原始标签与冲突</summary><Tags fields={t.tag.fields} /></details>
        <label className="flex items-center gap-2"><input type="checkbox" checked={t.include} onChange={e => updateTrack(i, { include: e.target.checked })} />录入该曲目</label>
        {t.include && <div className="mt-3 space-y-2">
          <Field label="目标碟片分组"><select className="w-full rounded-md border border-border p-2" value={t.discKey} onChange={e => updateTrack(i, { discKey: Number(e.target.value) })}>{discs.map(d => <option key={d.key} value={d.key}>分组 {d.key} · 碟号 {d.number || "未知"}</option>)}</select></Field>
          <div className="grid gap-2 sm:grid-cols-2"><Field label="规范轨号"><Input value={t.number} onChange={e => updateTrack(i, { number: e.target.value })} /></Field><Field label="原始轨号"><Input value={t.raw} onChange={e => updateTrack(i, { raw: e.target.value })} /></Field></div>
          <Field label="曲目标题"><Input value={t.title} onChange={e => updateTrack(i, { title: e.target.value })} /></Field>
          <CreditFields rows={t.credits} setRows={rows => updateTrack(i, { credits: rows })} busy={busy} initialNames={t.tag.fields.ARTIST?.values} label="曲目署名" />
        </div>}
      </Card>)}
      <label className="flex items-start gap-2"><input type="checkbox" checked={ack} onChange={e => setAck(e.target.checked)} />我已审核标题、署名、碟轨、未知值及来源；只创建独立发行资料，不自动确认档案或音频归属。</label>
      <Status error={localError || error} loading={false} />
      <Button type="submit" disabled={!ack || busy || (partial && !partialAck) || !included.length}>{busy ? "提交中…" : "确认录入独立发行版"}</Button>
    </fieldset>
  </form>;
}

function ArchiveMemberPicker({ archiveID, disabled, onSubmit }: { archiveID: number; disabled: boolean; onSubmit: (ids: number[]) => Promise<boolean> }) {
  const storages = useLoad<{ id: number; root_path: string }[]>("/storages");
  const [storage, setStorage] = useState("");
  const [dir, setDir] = useState(".");
  const [filter, setFilter] = useState("");
  const [chosen, setChosen] = useState<Map<number, FileEntry>>(() => new Map());
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  function toggle(file: FileEntry) {
    setChosen(old => {
      const next = new Map(old);
      if (next.has(file.original_file_id)) next.delete(file.original_file_id);
      else if (next.size < 500) next.set(file.original_file_id, file);
      return next;
    });
  }
  async function submit() {
    if (disabled || inFlight.current || !chosen.size || !window.confirm("确认将选中的 " + chosen.size + " 个登记文件加入档案 #" + archiveID + "？仅添加管理关系，不修改原件。")) return;
    inFlight.current = true; setBusy(true);
    try { if (await onSubmit(Array.from(chosen.keys()))) setChosen(new Map()); }
    finally { inFlight.current = false; setBusy(false); }
  }
  const locked = disabled || busy;
  return <Card title="添加档案成员">
    <p className="mb-2 text-sm text-muted-foreground">可按已登记存储及相对目录筛选；目录只用于预览，不自动归组。逐项确认原始文件身份，可跨页选择。</p>
    <Status error={storages.error} loading={!storages.data} />
    <form className="mb-3 flex flex-wrap items-end gap-2" onSubmit={e => { e.preventDefault(); setFilter(storage ? "storage_id=" + encodeURIComponent(storage) + "&dir=" + encodeURIComponent(dir) : ""); }}>
      <Field label="登记存储"><select className="max-w-full rounded-md border border-border p-2" value={storage} disabled={locked} onChange={e => setStorage(e.target.value)}><option value="">全部登记存储</option>{storages.data?.map(v => <option key={v.id} value={v.id}>{v.root_path}</option>)}</select></Field>
      <Field label="相对目录（. 表示根）"><Input value={dir} disabled={locked || !storage} onChange={e => setDir(e.target.value)} /></Field>
      <Button type="submit" variant="outline" disabled={locked || (!!storage && !dir)}>筛选登记文件</Button>
    </form>
    <Paged<FileEntry> key={filter} path={"/files" + (filter ? "?" + filter : "")} id={v => v.location_id} headers={["存储", "文件", "版本", "路径", "观察", "选择"]} cells={v => [v.storage_id, v.original_file_id, v.version_id, v.relative_path, v.observation_state, <input type="checkbox" aria-label={"选择原始文件 #" + v.original_file_id} checked={chosen.has(v.original_file_id)} disabled={locked || !Number.isSafeInteger(v.original_file_id) || v.original_file_id <= 0 || (!chosen.has(v.original_file_id) && chosen.size >= 500)} onChange={() => toggle(v)} />]} />
    <h3 className="my-2 font-medium">待确认成员（{chosen.size}/500）</h3>
    <Table headers={["文件", "存储", "路径", "操作"]} rows={Array.from(chosen.values()).map(v => [v.original_file_id, v.storage_id, v.relative_path, <Button variant="outline" disabled={locked} onClick={() => toggle(v)}>取消选择</Button>])} />
    <div className="mt-3 flex gap-2"><Button disabled={locked || !chosen.size} onClick={() => void submit()}>确认添加成员</Button><Button variant="outline" disabled={locked || !chosen.size} onClick={() => setChosen(new Map())}>清空成员选择</Button></div>
  </Card>;
}

export function TagReviewWorkflow({ archiveID, openRelease, detail }: { archiveID: number; openRelease: (id: number) => void; detail?: {releaseID:number; coverage?:string; replacement?:boolean; onReturn:(draft:LocalReviewDraft)=>void} }) {
  const reviewPrefix = useId();
  const [member, setMember] = useState<Member | null>(null);
  const [memberRevision, setMemberRevision] = useState(0);
  const [audit, setAudit] = useState<SourceAudit[]>();
  const auditController = useRef<AbortController | null>(null);
  useEffect(() => () => auditController.current?.abort(), []);
  const [selected, setSelected] = useState<Selected[]>([]);
  const [preview, setPreview] = useState<TagPreview>();
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const [error, setError] = useState("");
  const [receipt, setReceipt] = useState<TagReceipt>();
  const storageKey = "discavium:tag-confirm:" + archiveID;
  function readTagPending(): ReviewedTagRelease | null {
    try { const raw = reviewStorage.getItem(storageKey); return raw ? JSON.parse(raw) as ReviewedTagRelease : null; } catch { return null; }
  }
  const [pending, setPending] = useState<ReviewedTagRelease | null>(readTagPending);
  const [localPending, setLocalPending] = useState<ReviewedLocalMatch | null>(() => readLocalMatch(archiveID));
  const [localReceipt, setLocalReceipt] = useState<LocalMatchReceipt>();
  const localLocked = !!localPending || !!localReceipt;
  async function sendLocal(payload: ReviewedLocalMatch) {
    if (detail || inFlight.current || pending || receipt || localReceipt) return;
    const tagRequest = readTagPending();
    if (tagRequest) { setPending(tagRequest); setError("存在未决录入请求，请先重试原请求"); return; }
    const original = readLocalMatch(archiveID) ?? localPending;
    if (original && JSON.stringify(original) !== JSON.stringify(payload)) {
      setLocalPending(original); setError("存在未决归属请求，请重试原请求"); return;
    }
    inFlight.current = true; setBusy(true); setError("");
    const retrying = original !== null;
    let received = false;
    const key = localMatchStorageKey(archiveID);
    try {
      if (!retrying) { assertReplacementClear(archiveID,payload.release_id); reviewStorage.setItem(key, JSON.stringify(payload)); }
      setLocalPending(payload);
      const value = await api<LocalMatchReceipt>("/archives/" + archiveID + "/local-match-confirm", "POST", payload);
      received = true;
      const sameSource = (a: TagSource, b: TagSource) => a.archive_member_id === b.archive_member_id && a.content_version_id === b.content_version_id;
      const additions = payload.additions ?? [];
      const created = value.added_tracks ?? [];
      const matchingAdditions = created.length === additions.length && created.every((v, i) => {
        const proposal = value.evidence.additions?.find(p => sameSource(p, v));
        return sameSource(v, additions[i]) && proposal && v.track.id > 0 && Number.isSafeInteger(v.track.id) && v.track.disc_id === proposal.track.disc_id && v.track.number === proposal.track.number && v.track.raw_number === proposal.track.raw_number && v.track.title === proposal.track.title;
      });
      const expected = [...payload.mappings, ...created.map(v => ({ archive_member_id: v.archive_member_id, content_version_id: v.content_version_id, track_id: v.track.id }))];
      if (value.request_key !== payload.request_key || value.archive_id !== archiveID || value.release_id !== payload.release_id || value.evidence.evidence_key !== payload.evidence_key || value.coverage !== payload.coverage || !Number.isSafeInteger(value.archive_release_link_id) || value.archive_release_link_id <= 0 || !matchingAdditions || (additions.length && value.evidence.addition_key !== payload.addition_key) || value.mappings.length !== expected.length || value.mappings.some((v, i) => !sameSource(v, expected[i]) || v.track_id !== expected[i].track_id || !Number.isSafeInteger(v.track_asset_link_id) || v.track_asset_link_id <= 0)) throw new Error("归属或补齐凭据不匹配，保留原请求重试");
      if (payload.expected_archive_link_id !== undefined && !strictLocalReceiptMatches(archiveID, payload, value)) throw new Error("严格归属凭据不匹配，保留原请求重试");
      setLocalReceipt(value);
      reviewStorage.removeItem(key);
      setLocalPending(null);
      setPreview(undefined);
    } catch (e) {
      if (!retrying && !received && e instanceof APIError && [400, 403, 404, 409, 413, 415].includes(e.status)) {
        reviewStorage.removeItem(key); setLocalPending(null); setPreview(undefined);
      }
      setError(String(e));
    } finally { inFlight.current = false; setBusy(false); }
  }
  async function editMembers(path: string, body: unknown): Promise<boolean> {
    if (detail || inFlight.current || pending || localLocked || selected.length || receipt) return false;
    inFlight.current = true; setBusy(true); setError("");
    try { await api(path, "POST", body); return true; }
    catch (e) { setError(String(e) + "；请核查成员状态后再操作。"); return false; }
    finally {
      setMember(null); setPreview(undefined); setAudit(undefined); setMemberRevision(v => v + 1);
      inFlight.current = false; setBusy(false);
    }
  }
  const memberEditLocked = busy || !!pending || localLocked || selected.length > 0 || !!receipt;
  async function selectClearSources() {
    if (inFlight.current || pending || localLocked || receipt || selected.length) return;
    const controller = new AbortController();
    auditController.current = controller;
    inFlight.current = true; setBusy(true); setError(""); setPreview(undefined); setAudit(undefined);
    try {
      // 只读取当前档案的有界成员及各自登记位置；不遍历全库，不静默截断。
      const members = await api<Member[]>("/archives/" + archiveID + "/members?after=0&limit=500", "GET", undefined, controller.signal);
      if (members.length === 500 && (await api<Member[]>("/archives/" + archiveID + "/members?after=" + members[499].id + "&limit=1", "GET", undefined, controller.signal)).length) throw new Error("成员历史超过500条，请使用下方逐项审核；未批量选择任何来源。");
      const active = members.filter(v => !v.ended_at);
      const rows: SourceAudit[] = [];
      for (let i = 0; i < active.length; i += 4) {
        rows.push(...await Promise.all(active.slice(i, i + 4).map(async member => {
          const files = await api<FileEntry[]>("/files?original_file_id=" + member.original_file_id + "&after=0&limit=51", "GET", undefined, controller.signal);
          if (files.some(v => v.original_file_id !== member.original_file_id)) throw new Error("成员与登记文件身份不一致");
          const state: SourceAudit["state"] = files.length > 50 ? "overflow" :
            files.length === 1 && eligible(files[0]) ? "clear" :
            files.length > 0 && files.every(v => !supportedAudio(v.format)) ? "attachment" : "review";
          return { member, files, state };
        })));
      }
      if (controller.signal.aborted) return;
      setAudit(rows);
      const clear = rows.filter(row => row.state === "clear");
      if (clear.length > 50) throw new Error("明确音频来源超过50条，请明确分项选择；未批量选择任何来源。");
      setMember(null);
      setSelected(clear.map(row => sourceOf(row.member, row.files[0])));
    } catch (e) { if (!controller.signal.aborted) setError(String(e)); }
    finally {
      if (auditController.current === controller) { auditController.current = null; inFlight.current = false; setBusy(false); }
    }
  }
  function choose(file: FileEntry) {
    if (localLocked || !member || member.ended_at || member.original_file_id !== file.original_file_id || !eligible(file)) return;
    setSelected(old => {
      const next = old.filter(v => v.archive_member_id !== member.id);
      if (next.length >= 50) return old;
      return [...next, sourceOf(member, file)];
    });
    setPreview(undefined);
    setError("");
  }
  async function loadPreview() {
    if (inFlight.current || pending || localLocked || !selected.length) return;
    inFlight.current = true; setBusy(true); setError(""); setPreview(undefined);
    try {
      const sources = selected.map(({ archive_member_id, content_version_id }) => ({ archive_member_id, content_version_id }));
      setPreview(await api<TagPreview>("/archives/" + archiveID + "/tag-preview", "POST", { sources }));
    } catch (e) { setError(String(e)); } finally { inFlight.current = false; setBusy(false); }
  }
  async function send(payload: ReviewedTagRelease) {
    if (detail || inFlight.current || receipt || localLocked) return;
    const localRequest = readLocalMatch(archiveID);
    if (localRequest) { setLocalPending(localRequest); setError("存在未决归属请求，请先重试原请求"); return; }
    const original = readTagPending() ?? pending;
    if (original && JSON.stringify(original) !== JSON.stringify(payload)) {
      setPending(original); setError("存在未决录入请求，请重试原请求"); return;
    }
    inFlight.current = true; setBusy(true); setError("");
    let confirmed = false;
    const retrying = original !== null;
    try {
      // 发送前固化请求；网络/服务端结果不确定时只能重试同一份内容。
      if (!retrying) { assertReplacementClear(archiveID); reviewStorage.setItem(storageKey, JSON.stringify(payload)); }
      setPending(payload);
      const result = await api<{ release_id: number }>("/archives/" + archiveID + "/tag-confirm", "POST", payload);
      confirmed = true;
      const value = await api<TagReceipt>("/releases/" + result.release_id + "/tag-import");
      if (value.archive_id !== archiveID || value.release_id !== result.release_id || value.request_key !== payload.request_key) throw new Error("来源凭据不匹配，保留原请求重试");
      setReceipt(value);
      reviewStorage.removeItem(storageKey);
      setPending(null);
      setPreview(undefined);
    } catch (e) {
      // 只有首次提交明确拒绝才可重新审核；重试被拒绝不证明此前未成功。
      if (!retrying && !confirmed && e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status)) {
        reviewStorage.removeItem(storageKey);
        setPending(null);
      }
      setError(String(e));
    } finally { inFlight.current = false; setBusy(false); }
  }
  return <div className="space-y-4">
    {!detail&&<ArchiveReviewNavigation prefix={reviewPrefix}/>}
    <section id={reviewPrefix+"-basic"} tabIndex={-1} aria-label="普通分轨基本资料" className="scroll-mt-3 rounded-md border border-border p-3">
      <h3 className="font-medium">普通分轨审核摘要</h3>
      <p className="text-sm">档案 #{archiveID} · 已选来源 {selected.length} 个 · {pending || localPending ? "请求结果待核查" : receipt || localReceipt ? "本次已取得确认凭据" : preview ? "原始标签已读取" : "待读取原始标签"}。来源范围不代表整版完整。</p>
    </section>
    <section id={reviewPrefix+"-members"} tabIndex={-1} aria-label="普通分轨档案成员" className="scroll-mt-3 space-y-3">
    {!receipt && !pending && !localLocked && <Card title="选择登记文件版本">
      <p className="mb-2 text-sm">优先批量选择当前档案中只有一个明确、已解析音频登记位置的成员；仅生成待审核来源，不确认发行或音频关系。多位置、缺失、异常及超限需人工处理。</p>
      <Button type="button" disabled={busy || selected.length > 0} onClick={() => void selectClearSources()}>批量选择明确音频来源</Button>
      {audit && <div className="my-3 space-y-2">
        <p role="status">已核查活动成员 {audit.length}；明确音频 {audit.filter(row => row.state === "clear").length}；其他登记文件 {audit.filter(row => row.state === "attachment").length}；待人工处理 {audit.filter(row => row.state === "review" || row.state === "overflow").length}。</p>
        <details open={audit.some(row => row.state === "review" || row.state === "overflow")}><summary className="cursor-pointer text-sm">查看来源审核明细（{audit.length}）</summary>
        <Table headers={["成员", "登记文件", "审核状态", "操作"]} rows={audit.map(row => [row.member.id, row.files[0]?.relative_path ?? "无当前登记位置", row.state === "clear" ? "唯一明确来源" : row.state === "attachment" ? "其他登记文件（不参与录入）" : row.state === "overflow" ? "位置超限" : "需人工核查", <Button type="button" variant="outline" disabled={busy || row.state === "attachment"} onClick={() => setMember(row.member)}>审核成员 #{row.member.id}</Button>])} />
        </details>
      </div>}
      <p className="my-2 text-sm">{member ? "当前选择成员 #" + member.id + "，文件 #" + member.original_file_id + "。仅显示同一登记文件的版本。" : "需要逐项审核时，在档案成员列表选择指定成员。"}</p>
      {member && <Paged<FileEntry> key={member.id} path={"/files?original_file_id=" + member.original_file_id} id={v => v.location_id} headers={["位置", "文件", "版本", "路径", "观察", "操作"]} cells={v => [v.location_id, v.original_file_id, v.version_id, v.relative_path, v.observation_state, <Button variant="outline" disabled={busy || member.original_file_id !== v.original_file_id || !eligible(v) || (selected.length >= 50 && !selected.some(s => s.archive_member_id === member.id))} onClick={() => choose(v)}>选择版本</Button>]} />}
      <h3 className="mt-3 font-medium">已选来源（{selected.length}/50）</h3>
      <Table headers={["成员", "版本", "路径", "操作"]} rows={selected.map(v => [v.archive_member_id, v.content_version_id, v.path, <Button variant="outline" disabled={busy} onClick={() => { setSelected(old => old.filter(s => s.archive_member_id !== v.archive_member_id)); setPreview(undefined); }}>移除</Button>])} />
      <p className="mt-2 text-sm text-muted-foreground">{audit ? "未纳入的音频/未知成员：" + audit.filter(row => row.state !== "attachment" && !selected.some(s => s.archive_member_id === row.member.id)).length : "未核查全部档案成员，来源覆盖未知。"}请审核所选范围后预览。</p>
      <div className="mt-3 flex flex-wrap gap-2"><Button disabled={busy || !selected.length} onClick={() => void loadPreview()}>预览原始标签</Button><Button type="button" variant="outline" disabled={busy || !selected.length} onClick={() => { setSelected([]); setPreview(undefined); }}>清空已选来源</Button></div>
    </Card>}

    {!detail && !pending && !receipt && !localLocked && <Disclosure title="添加或补充档案成员" lazy><ArchiveMemberPicker archiveID={archiveID} disabled={memberEditLocked} onSubmit={ids => editMembers("/archives/" + archiveID + "/members", { original_file_ids: ids })} /></Disclosure>}
    <details open={!audit && !preview && !localLocked && !receipt && !pending} className="rounded-lg border border-border p-3"><summary className="cursor-pointer font-medium">档案成员及历史记录</summary>
    <Card title={"档案成员 #" + archiveID}>
      <Paged<MemberEvidence> key={memberRevision} path={"/archives/" + archiveID + "/member-evidence"} id={v => v.id} headers={[...memberEvidenceHeaders, "操作"]} cells={v => [...memberEvidenceCells(v), <div className="flex flex-wrap gap-2"><Button disabled={!!pending || localLocked || busy || !!v.ended_at || !!receipt} variant="outline" onClick={() => setMember(v)}>{member?.id === v.id ? "已选择" : "选择成员"}</Button>{!detail && !v.ended_at && <Button variant="outline" disabled={memberEditLocked} onClick={() => { if (window.confirm("确认解除成员 #" + v.id + "？保留历史，不删除原件。")) void editMembers("/archives/" + archiveID + "/members/" + v.id + "/end", {}); }}>解除成员</Button>}</div>]} />
      <p className="text-sm text-muted-foreground">标签审核已选来源时暂停成员编辑；解除只结束指定关系，保留历史，已有固定来源不会自动改绑。</p>
    </Card></details>
    </section>
    <section id={reviewPrefix+"-edition"} tabIndex={-1} aria-label="普通分轨发行识别" className="scroll-mt-3 space-y-2">
      <h3 className="font-medium">发行候选与归属审核</h3>
      {preview && !receipt && !localLocked ? detail ? <ExactLocalCandidates preview={preview} detail={{...detail,archiveID,onReturn:draft=>detail.onReturn({...draft,sourceDisplays:selected.map(v=>({...v}))})}} disabled={busy||!!pending}/> : <div hidden={!!pending}><LocalCandidates preview={preview} openRelease={openRelease} disabled={busy || !!pending} submit={payload => void sendLocal(payload)} /><Disclosure title="比较普通分轨 MusicBrainz 外部发行证据" lazy><MusicBrainzQuery key={preview.tracks.map(v=>v.source.archive_member_id+":"+v.source.content_version_id).join(",")} openRelease={openRelease} selectedReleaseID={null} selectBinding={()=>{}} tagContext={{preview,disabled:busy || !!pending}} /></Disclosure></div> : <p className="text-sm text-muted-foreground">读取明确来源的原始标签后可比较候选；已冻结请求及凭据在下方查看。</p>}
    </section>
    <section hidden={!!detail} id={reviewPrefix+"-tracks"} tabIndex={-1} aria-label="普通分轨曲目对应" className="scroll-mt-3 space-y-2">
      <h3 className="font-medium">独立发行碟轨审核</h3>
      {!detail && preview && !receipt && !localLocked ? <div hidden={!!pending}><ReviewForm preview={preview} paths={selected} audit={audit} submit={payload => void send(payload)} busy={busy || !!pending} error={error} /></div> : <p className="text-sm text-muted-foreground">如需新建独立发行，先读取来源证据；已有发行的对应及归属在发行候选内明确确认。</p>}
    </section>

    {localPending && !localReceipt && <Card title="已冻结归属请求">
      <p>请求键：{localPending.request_key}；发行版 #{localPending.release_id}；拟新增 {localPending.additions?.length ?? 0} 首；固定关系 {localPending.mappings.length + (localPending.additions?.length ?? 0)} 条。</p>
      <p className="text-sm text-muted-foreground">结果未知时只重试同一请求；同标签页刷新可恢复。已解除的关系不会被原请求重新激活。</p>
      <details><summary>查看原冻结归属请求</summary><pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(localPending, null, 2)}</pre></details>
      {!detail&&<Button disabled={busy} onClick={() => void sendLocal(localPending)}>重试同一归属请求</Button>}
      <Status error={error} loading={busy} />
    </Card>}
    {localReceipt && <Card title="已确认归属及固定音频">
      <p role="status">档案归属 #{localReceipt.archive_release_link_id}；发行版 #{localReceipt.release_id}；固定关系 {localReceipt.mappings.length} 条；新增曲目 {localReceipt.added_tracks?.length ?? 0} 首。</p>
      <p className="break-all text-sm">历史凭据：{localReceipt.request_key}；证据：{localReceipt.evidence.evidence_key}。凭据记录确认时事实，不代表当前关系仍活动。</p>
      <Table headers={["曲目", "成员", "版本", "关系 ID", "确认时操作"]} rows={localReceipt.mappings.map(v => [v.track_id, v.archive_member_id, v.content_version_id, v.track_asset_link_id, localReceipt.added_tracks?.some(t => t.track.id === v.track_id) ? "新增并关联" : "关联已有曲目"])} />
      <Button onClick={() => openRelease(localReceipt.release_id)}>查看已确认发行版</Button>
    </Card>}
    {pending && !receipt && <Card title="已冻结录入请求">
      <p>请求键：{pending.request_key}</p><p>发行标题：{pending.release.title}；曲目：{pending.discs.reduce((n, d) => n + d.tracks.length, 0)} 条。</p>
      <p className="my-2 text-sm text-muted-foreground">请求已保存在当前浏览器标签页会话。结果未知时不得改变内容或另建请求；可安全重试。关闭标签页可能丢失待重试记录。</p>
      <details><summary>查看原冻结录入请求</summary><pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(pending, null, 2)}</pre></details>
      {!detail&&<Button disabled={busy} onClick={() => void send(pending)}>重试同一请求</Button>}
      <Status error={error} loading={busy} />
    </Card>}
    {receipt && <Card title="人工录入成功">
      <p role="status">已创建独立发行版 #{receipt.release_id}，共录入 {receipt.sources.length} 首曲目，未自动建立归属。</p>
      <p className="my-2 text-sm">下一步：打开该发行版，在「档案归属（人工确认）」选择本档案、声明覆盖范围，再确认固定音频来源。若只录入部分曲目，先核查范围，勿重复创建发行版。</p>
      <Table headers={["曲目", "成员", "内容版本"]} rows={receipt.sources.map(s => [s.track_id, s.archive_member_id, s.content_version_id])} />
      <Button onClick={() => openRelease(receipt.release_id)}>查看已创建发行版</Button>
    </Card>}
    {!pending && !preview && !receipt && !localLocked && <Status error={error} loading={busy} />}
  </div>;
}
