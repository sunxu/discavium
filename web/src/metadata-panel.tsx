import { useEffect, useRef, useState } from "react";
import { api } from "./api";
import type { MetadataKind, MetadataFields, MetadataRawSource, MetadataRaw, MetadataAdoptionSource, MetadataChange, CreditHistory, TagReceipt, EffectiveMetadata, MetadataModeChange } from "./api";
import { Field, Paged, Status, Table, optionalNumber, optionalText, positiveID, useLoad, useMutation } from "./common";
import { NamedPicker } from "./named-picker";
import { ConfirmedSourcePicker } from "./confirmed-source-picker";
import { MusicBrainzFieldEvidence } from "./musicbrainz-fields";
import { MusicBrainzInitialEvidence } from "./musicbrainz-initial-evidence";
import { CUEInitialEvidence } from "./cue-initial-evidence";
import { Button, Card, Input } from "./ui";

const title: Record<MetadataKind, string> = { release: "发行版元数据", disc: "碟片元数据", track: "曲目元数据" };
const paths: Record<MetadataKind, string> = { release: "/releases/", disc: "/discs/", track: "/release-tracks/" };
const labels: Record<string, string> = { title: "标题", edition: "版本说明", release_date: "发行日期", label: "厂牌", catalog_number: "目录号", region: "地区", barcode: "条码", medium: "介质", declared_total: "声明总数", number: "规范编号", raw_number: "原始编号", genres: "流派", composers: "作曲家", comment: "备注", credit: "署名文字" };
type Choice = { field: string; keys: string[] };
const textChoices: Choice[] = [{ field: "genres", keys: ["GENRE"] }, { field: "composers", keys: ["COMPOSER"] }, { field: "comment", keys: ["COMMENT"] }];
const choices: Record<MetadataKind, Choice[]> = {
  release: [{ field: "title", keys: ["ALBUM"] }, { field: "release_date", keys: ["DATE"] }, { field: "label", keys: ["LABEL", "ORGANIZATION"] }, { field: "catalog_number", keys: ["CATALOGNUMBER"] }, { field: "region", keys: ["RELEASECOUNTRY"] }, { field: "barcode", keys: ["BARCODE"] }, { field: "medium", keys: ["MEDIA"] }, { field: "declared_total", keys: ["DISCTOTAL", "TOTALDISCS", "DISCNUMBER"] }, ...textChoices, { field: "credit", keys: ["ALBUMARTIST"] }],
  disc: [{ field: "number", keys: ["DISCNUMBER"] }, { field: "raw_number", keys: ["DISCNUMBER"] }, { field: "declared_total", keys: ["TRACKTOTAL", "TOTALTRACKS", "TRACKNUMBER"] }],
  track: [{ field: "title", keys: ["TITLE"] }, { field: "number", keys: ["TRACKNUMBER"] }, { field: "raw_number", keys: ["TRACKNUMBER"] }, ...textChoices, { field: "credit", keys: ["ARTIST"] }],
};
const textareaClass = "w-full rounded-md border border-border bg-card px-3 py-2 text-sm";
function sourceText(source: MetadataAdoptionSource | null) {
  if (!source) return "人工编辑 / 既有登记（无原始来源凭据）";
  return <div className="space-y-1"><p>曲目 #{source.track_id} · 成员 #{source.archive_member_id} · 版本 #{source.content_version_id}</p>{source.selections.map(v => <p key={v.position} className="whitespace-pre-wrap break-all">[{v.position}] {v.comment}</p>)}</div>;
}
function valueText(value: unknown) { return value === null ? "未知" : JSON.stringify(value); }

export function ListEditor({ label, value, setValue, busy }: { label: string; value: string[] | null; setValue: (v: string[] | null) => void; busy: boolean }) {
  const rows = value ?? [];
  return <div className="space-y-2 rounded-md border border-border p-2">
    <p className="text-sm font-medium">{label}：{value === null ? "未知" : value.length === 0 ? "空列表" : value.length + " 项"}</p>
    {rows.map((v, i) => <div key={i} className="flex items-end gap-2"><div className="flex-1"><Field label={label + " " + (i + 1)}><textarea aria-label={label + " " + (i + 1)} rows={1} required className={textareaClass} value={v} onChange={e => setValue(rows.map((x, j) => j === i ? e.target.value : x))} disabled={busy} /></Field></div><Button type="button" variant="outline" disabled={busy || i === 0} onClick={() => { const next = [...rows]; [next[i - 1], next[i]] = [next[i], next[i - 1]]; setValue(next); }}>上移</Button><Button type="button" variant="outline" disabled={busy} onClick={() => setValue(rows.filter((_, j) => j !== i))}>移除</Button></div>)}
    <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={busy || (value?.length ?? 0) >= 32} onClick={() => setValue([...(value ?? []), ""])}>添加{label}</Button><Button type="button" variant="outline" disabled={busy} onClick={() => setValue([])}>设为空列表</Button><Button type="button" variant="outline" disabled={busy} onClick={() => setValue(null)}>设为未知</Button></div>
  </div>;
}
function FieldsForm({ kind, path, initial, done }: { kind: MetadataKind; path: string; initial: MetadataFields; done: () => void }) {
  const [total, setTotal] = useState(initial.declared_total?.toString() ?? "");
  const [genres, setGenres] = useState(initial.genres);
  const [composers, setComposers] = useState(initial.composers);
  const [comment, setComment] = useState(initial.comment ?? "");
  const mutation = useMutation(done);
  return <form className="space-y-3" onSubmit={e => { e.preventDefault(); void mutation.run(() => api(path, "PUT", { declared_total: kind === "track" ? null : optionalNumber(total), genres: kind === "disc" ? null : genres, composers: kind === "disc" ? null : composers, comment: kind === "disc" ? null : optionalText(comment) })); }}>
    {kind !== "track" && <Field label={kind === "release" ? "声明碟片总数" : "声明曲目总数"}><Input value={total} onChange={e => setTotal(e.target.value)} disabled={mutation.busy} placeholder="未知" /></Field>}
    {kind !== "disc" && <><ListEditor label="流派" value={genres} setValue={setGenres} busy={mutation.busy} /><ListEditor label="作曲家" value={composers} setValue={setComposers} busy={mutation.busy} /><Field label="备注"><textarea aria-label="备注" rows={2} className={textareaClass} value={comment} onChange={e => setComment(e.target.value)} disabled={mutation.busy} /></Field></>}
    <p className="text-sm text-muted-foreground">仅保存当前管理资料。空值为未知，空多值列表独立保留；投影状态在下方单独调整。实际改值恢复默认规则，未改值保留原状态。</p>
    <Status error={mutation.error} loading={false} /><Button type="submit" disabled={mutation.busy}>保存基础元数据</Button>
  </form>;
}
function RawReview({ kind, path, query, done }: { kind: MetadataKind; path: string; query: string; done: (refreshCore: boolean) => void }) {
  const result = useLoad<MetadataRaw>(path + "/raw?" + query);
  return <><Status error={result.error} loading={!result.data} />{result.data && <RawChoices kind={kind} path={path} raw={result.data} done={done} />}</>;
}
function RawChoices({ kind, path, raw, done }: { kind: MetadataKind; path: string; raw: MetadataRaw; done: (refreshCore: boolean) => void }) {
  const [field, setField] = useState(choices[kind][0].field);
  const [selected, setSelected] = useState<number[]>([]);
  const [page, setPage] = useState(0);
  const [artist, setArtist] = useState("");
  const [position, setPosition] = useState("1");
  const [role, setRole] = useState("");
  const [join, setJoin] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const multi = field === "genres" || field === "composers";
  const allowed = choices[kind].find(v => v.field === field)?.keys ?? [];
  const mutation = useMutation(() => done(!["genres", "composers", "comment", "declared_total"].includes(field)));
  const selection = selected.map(i => ({ position: i, comment: raw.comments[i] }));
  function toggle(i: number) {
    setSelected(v => v.includes(i) ? v.filter(x => x !== i) : multi ? [...v, i] : [i]);
    setConfirmed(false);
  }
  return <div className="space-y-3 rounded-md border border-border p-3">
    <p className="text-sm">登记观察：{raw.observation_state}；原始标签 {raw.comments.length} 条，未知键与重复值均保留。</p>
    <Field label="采用目标字段"><select className={textareaClass} value={field} disabled={mutation.busy} onChange={e => { setField(e.target.value); setSelected([]); setConfirmed(false); }}>{choices[kind].map(v => <option key={v.field} value={v.field}>{labels[v.field]}（{v.keys.join(" / ")}）</option>)}</select></Field>
    <Table headers={["位置", "原始标签", "选择"]} rows={raw.comments.slice(page * 50, page * 50 + 50).map((comment, offset) => { const i = page * 50 + offset; const equals = comment.indexOf("="); const eligible = equals > 0 && allowed.includes(comment.slice(0, equals).toUpperCase()) && comment.slice(equals + 1).trim() !== ""; return [i, <span className="whitespace-pre-wrap">{comment}</span>, <input type="checkbox" aria-label={"选择原始标签 " + i + " " + comment} checked={selected.includes(i)} disabled={!eligible || mutation.busy || (!selected.includes(i) && selected.length >= 32 && multi)} onChange={() => toggle(i)} />]; })} />
    <div className="flex gap-2"><Button variant="outline" disabled={page === 0} onClick={() => setPage(v => v - 1)}>上一页标签</Button><Button variant="outline" disabled={(page + 1) * 50 >= raw.comments.length} onClick={() => setPage(v => v + 1)}>下一页标签</Button></div>
    <p className="text-sm font-medium">已选（采用顺序）：{selected.length ? selected.join(" → ") : "无"}</p>
    {selection.map(v => <div key={v.position} className="flex flex-wrap items-center gap-2"><span className="break-all">[{v.position}] {v.comment}</span><Button variant="outline" disabled={mutation.busy} onClick={() => toggle(v.position)}>取消此项</Button></div>)}
    {field === "credit" && <div className="grid gap-2 sm:grid-cols-2">
      <NamedPicker path="/artists" kind="艺术家" label="署名采用艺术家 ID" value={artist} disabled={mutation.busy} onChange={v => { setArtist(v); setConfirmed(false); }} /><Field label="署名采用位置（从 1 开始）"><Input value={position} disabled={mutation.busy} onChange={e => { setPosition(e.target.value); setConfirmed(false); }} /></Field>
      <Field label="署名采用角色"><Input value={role} disabled={mutation.busy} onChange={e => { setRole(e.target.value); setConfirmed(false); }} /></Field><Field label="署名采用连接语"><Input value={join} disabled={mutation.busy} onChange={e => { setJoin(e.target.value); setConfirmed(false); }} /></Field>
      <p className="text-sm text-muted-foreground sm:col-span-2">只采用实际署名文字；身份必须为已存在的 Artist，位置将替换对应署名或追加至末尾。</p>
    </div>}
    <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={confirmed} disabled={mutation.busy} onChange={e => setConfirmed(e.target.checked)} />我确认将所选原始标签用于当前业务字段</label>
    <Status error={mutation.error} loading={false} />
    <Button disabled={!confirmed || selected.length === 0 || raw.observation_state !== "observed_unverified" || mutation.busy} onClick={() => void mutation.run(() => {
      const source = { ...raw.source, selections: selection };
      if (field === "credit") return api(path + "/adopt-credit", "POST", { position: positiveID(position), credit: { artist_id: positiveID(artist), credited_name: selection[0].comment.slice(selection[0].comment.indexOf("=") + 1), role: optionalText(role), join_phrase: join }, source });
      return api(path + "/adopt", "POST", { field, source });
    })}>确认采用原始标签</Button>
  </div>;
}
function RawSourceForm({ kind, id, releaseID, path, done }: { kind: MetadataKind; id: number; releaseID: number; path: string; done: (refreshCore: boolean) => void }) {
  const receipt = useLoad<TagReceipt>("/releases/" + releaseID + "/tag-import");
  const [selected, setSelected] = useState<MetadataRawSource | null>(null);
  const query = selected ? new URLSearchParams({ track_id: String(selected.track_id), archive_member_id: String(selected.archive_member_id), content_version_id: String(selected.content_version_id) }).toString() : "";
  const candidates = receipt.data?.sources.filter(v => kind !== "track" || v.track_id === id) ?? [];
  return <div className="space-y-2">
    <h3 className="font-medium">原始标签与人工采用</h3>
    {candidates.length > 0 && <><p className="text-sm text-muted-foreground">录入凭据中的明确来源（碟片范围由服务端验证）：</p><Table headers={["曲目", "成员", "版本", "操作"]} rows={candidates.map(v => [v.track_id, v.archive_member_id, v.content_version_id, <Button type="button" variant="outline" onClick={() => setSelected(v)}>查看来源 #{v.track_id}</Button>])} /></>}
    {receipt.error && !receipt.error.startsWith("Error: 404") && <Status error={receipt.error} loading={false} />}
    <ConfirmedSourcePicker releaseID={releaseID} discID={kind === "disc" ? id : undefined} trackID={kind === "track" ? id : undefined} busy={false} onSelect={setSelected} />
    <p className="text-sm text-muted-foreground">选择已确认来源后读取原始标签，仍需明确选择字段及确认采用。</p>
    <div className="grid gap-2 sm:grid-cols-3"><Field label="来源曲目 ID"><Input readOnly value={selected?.track_id ?? (kind === "track" ? id : "")} /></Field><Field label="来源成员 ID"><Input readOnly value={selected?.archive_member_id ?? ""} /></Field><Field label="来源版本 ID"><Input readOnly value={selected?.content_version_id ?? ""} /></Field></div>
    {query && <RawReview key={query} kind={kind} path={path} query={query} done={done} />}
  </div>;
}
const effectiveLabels: Record<string, string> = { ...labels, album_title: "专辑标题", album_credits: "专辑署名", disc_total: "声明碟片总数", disc_number: "规范碟号", disc_raw_number: "原始碟号", track_total: "声明曲目总数", track_title: "曲目标题", track_number: "规范轨号", track_raw_number: "原始轨号", track_credits: "曲目署名" };
const modeNames: Record<string, string> = { default: "默认规则 / 登记值", cleared: "明确清除", inherit: "显式继承发行版" };
function EffectivePreview({ path, kind, releaseID }: { path: string; kind: MetadataKind; releaseID: number }) {
  const result = useLoad<EffectiveMetadata>(path + "/effective");
  const [historyRevision, setHistoryRevision] = useState(0);
  // A projection-only change does not change managed values. Refresh only the
  // projection and its history, without unmounting other editors or their drafts.
  const mutation = useMutation(() => { result.reload(); setHistoryRevision(v => v + 1); });
  const origins: Record<string, string> = { registered: "既有登记", manual: "人工编辑", raw_tag: "明确采用原始标签", musicbrainz: "明确采用 MusicBrainz", musicbrainz_import: "初始 MusicBrainz 导入", cue_initial: "初始 CUE 采用", unknown: "未知", credit_history: "有序署名", suppressed: "明确清除" };
  function change(field: string, mode: string) {
    if (window.confirm("确认调整 " + (labels[field] ?? field) + " 的生效状态为：" + modeNames[mode] + "？保留原管理值及历史。")) void mutation.run(() => api(path + "/mode", "PUT", { field, mode }));
  }
  return <div className="space-y-2">
    <h3 className="font-medium">生效元数据预览</h3>
    <p className="text-sm text-muted-foreground">明确清除仅抑制输出，显式继承停用本对象覆盖但保留登记值；恢复默认规则可重新启用登记值。专辑、碟片的固定投影在所属对象修改。尚未生成虚拟 FLAC。</p>
    <Status error={result.error || mutation.error} loading={!result.data} />
    {result.data && <Table headers={["字段", "本对象管理值", "生效值", "归属与来源", "生效状态"]} rows={result.data.fields.map(v => {
      const flexible = kind === "track" && ["genres", "composers", "track_credits"].includes(v.field);
      const editable = v.owner_kind === kind || flexible;
      const field = v.field === "track_credits" ? "credits" : v.owner_field;
      return [effectiveLabels[v.field] ?? v.field, v.inherited && !flexible ? "—（上级投影）" : valueText(v.managed), valueText(v.value), <div className="space-y-1"><p>{title[v.owner_kind]} #{v.owner_id} · {v.inherited ? "上级 · " : ""}{origins[v.origin] ?? v.origin}</p>{v.source && sourceText(v.source)}{v.external_request_key && <MusicBrainzFieldEvidence key={v.external_request_key} releaseID={releaseID} requestKey={v.external_request_key} />}{v.musicbrainz_initial && <MusicBrainzInitialEvidence key={v.musicbrainz_initial.request_key} source={v.musicbrainz_initial} kind={v.owner_kind} id={v.owner_id} field={v.owner_field} />}{v.cue_initial && <CUEInitialEvidence source={v.cue_initial}/>}{v.credit_evidence?.map(c => <div key={c.id}><p>{c.credited_name}</p>{c.external_request_key ? <MusicBrainzFieldEvidence releaseID={releaseID} requestKey={c.external_request_key}/> : c.cue_initial ? <CUEInitialEvidence source={c.cue_initial}/> : sourceText(c.source)}</div>)}</div>, <div className="space-y-1"><p>{modeNames[v.mode] ?? v.mode}{v.inherited && v.owner_mode === "cleared" ? "（上级已清除）" : ""}</p>{editable && <div className="flex flex-wrap gap-1"><Button variant="outline" disabled={mutation.busy || v.mode === "cleared"} onClick={() => change(field, "cleared")}>明确清除</Button>{flexible && <Button variant="outline" disabled={mutation.busy || v.mode === "inherit"} onClick={() => change(field, "inherit")}>显式继承</Button>}<Button variant="outline" disabled={mutation.busy || v.mode === "default"} onClick={() => change(field, "default")}>恢复默认规则</Button></div>}</div>];
    })} />}
    <Button variant="outline" onClick={result.reload}>刷新生效预览</Button>
    <details><summary className="cursor-pointer text-sm font-medium">投影状态历史</summary><Paged<MetadataModeChange> key={historyRevision} path={path + "/mode-history"} id={v => v.id} headers={["ID", "字段", "原状态", "新状态", "时间"]} cells={v => [v.id, labels[v.field] ?? v.field, modeNames[v.previous_mode] ?? v.previous_mode, modeNames[v.mode] ?? v.mode, v.changed_at]} /></details>
  </div>;
}

function CreditRestorePanel({ path, releaseID, done }: { path: string; releaseID: number; done: () => void }) {
  const [selected, setSelected] = useState<CreditHistory[]>([]);
  const mutation = useMutation(done);
  function submit() {
    const description = selected.length ? selected.map((v, i) => (i + 1) + ". #" + v.id + " " + v.credited_name + " (Artist #" + v.artist_id + ")").join("\n") : "空列表（解除全部当前署名）";
    if (window.confirm("确认用以下完整有序署名替换当前列表？将恢复默认投影状态，保留历史，未保存的其他编辑不会提交。\n" + description)) void mutation.run(() => api(path + "/restore-credits", "POST", { history_ids: selected.map(v => v.id) }));
  }
  return <div className="space-y-2"><h3 className="mb-2 font-medium">署名来源及历史</h3>
    <p className="text-sm text-muted-foreground">明确选取本对象历史行，按选择顺序组成完整恢复列表，不推断历史快照。未选中的当前署名将解除。</p>
    <Paged<CreditHistory> path={path + "/credit-history"} id={v => v.id} headers={["ID", "顺序", "Artist ID", "实际署名", "角色 / 连接语", "来源", "确认 / 解除", "恢复选择"]} cells={v => [v.id, v.position, v.artist_id, v.credited_name, [v.role, v.join_phrase].filter(Boolean).join(" / ") || "—", <div>{v.external_request_key ? <MusicBrainzFieldEvidence releaseID={releaseID} requestKey={v.external_request_key}/> : v.cue_initial ? <CUEInitialEvidence source={v.cue_initial}/> : sourceText(v.source)}{v.restored_from_id != null && <p>恢复署名历史 #{v.restored_from_id}</p>}</div>, v.confirmed_at + (v.ended_at ? " / " + v.ended_at : " / 当前"), <Button variant="outline" disabled={mutation.busy || selected.some(x => x.id === v.id) || selected.length >= 100} onClick={() => setSelected(old => [...old, v])}>选择署名 #{v.id}</Button>]} />
    <h4 className="text-sm font-medium">拟恢复完整署名列表</h4>
    {selected.length === 0 && <p className="text-sm text-muted-foreground">尚未选择署名。</p>}
    {selected.map((v, i) => <div key={v.id} className="flex flex-wrap items-center gap-2"><span>{i + 1}. #{v.id} · {v.credited_name} · Artist #{v.artist_id} · {v.role ?? "—"} · {v.join_phrase || "—"}</span><Button variant="outline" disabled={mutation.busy || i === 0} onClick={() => setSelected(old => { const next = [...old]; [next[i-1], next[i]] = [next[i], next[i-1]]; return next; })}>上移署名</Button><Button variant="outline" disabled={mutation.busy} onClick={() => setSelected(old => old.filter(x => x.id !== v.id))}>取消署名 #{v.id}</Button></div>)}
    <Status error={mutation.error} loading={false} /><Button disabled={mutation.busy} onClick={submit}>{selected.length ? "确认恢复完整署名列表" : "确认解除全部署名"}</Button>
  </div>;
}

type EditionDetails = {region:string|null;barcode:string|null;medium:string|null};
function EditionDetailsForm({path,initial,done}:{path:string;initial:EditionDetails;done:()=>void}){
  const [editing,setEditing]=useState(false);
  const [region,setRegion]=useState(initial.region??"");
  const [barcode,setBarcode]=useState(initial.barcode??"");
  const [medium,setMedium]=useState(initial.medium??"");
  const mutation=useMutation(done);
  function reset(){setRegion(initial.region??"");setBarcode(initial.barcode??"");setMedium(initial.medium??"");setEditing(false);}
  return <section aria-label="发行版本资料" className="space-y-2 border-t border-border pt-3">
    <h4 className="font-medium">发行版本资料</h4>
    {!editing?<><dl className="rd-facts"><dt>地区</dt><dd>{initial.region??"未知"}</dd><dt>条码</dt><dd>{initial.barcode??"未知"}</dd><dt>介质</dt><dd>{initial.medium??"未知"}</dd></dl><Button type="button" variant="outline" onClick={()=>setEditing(true)}>编辑版本资料</Button></>:
    <form className="space-y-3" onSubmit={e=>{e.preventDefault();void mutation.run(()=>api(path,"PUT",{region:optionalText(region),barcode:optionalText(barcode),medium:optionalText(medium)}));}}>
      <Field label="地区"><Input aria-label="地区" value={region} onChange={e=>setRegion(e.target.value)} disabled={mutation.busy} maxLength={4096}/></Field>
      <Field label="条码"><Input aria-label="条码" value={barcode} onChange={e=>setBarcode(e.target.value)} disabled={mutation.busy} maxLength={4096}/></Field>
      <Field label="介质"><Input aria-label="介质" value={medium} onChange={e=>setMedium(e.target.value)} disabled={mutation.busy} maxLength={4096}/></Field>
      <p className="text-sm text-muted-foreground">空值为未知；条码保留原文字及前导零。仅确认保存才写入发行资料，明确清除状态另在生效值中维护。</p>
      <Status error={mutation.error} loading={mutation.busy}/>
      <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={mutation.busy} onClick={reset}>取消版本资料编辑</Button><Button type="submit" disabled={mutation.busy}>保存版本资料</Button></div>
    </form>}
  </section>;
}
function ReleaseEditionDetailsPanel({path,done}:{path:string;done:()=>void}){
  const result=useLoad<EditionDetails>(path);
  return <><Status error={result.error} loading={!result.data}/>{result.error&&<Button type="button" variant="outline" onClick={result.reload}>重新读取版本资料</Button>}{result.data&&<EditionDetailsForm path={path} initial={result.data} done={done}/>}</>;
}

function MetadataContent({ kind, id, releaseID, done }: { kind: MetadataKind; id: number; releaseID: number; done: (refreshCore: boolean) => void }) {
  const path = paths[kind] + id + "/metadata";
  const fields = useLoad<MetadataFields>(path);
  const current = useLoad<MetadataChange[]>(path + "/sources");
  const restore = useMutation(() => {});
  const managedRef = useRef<HTMLElement>(null);
  const effectiveRef = useRef<HTMLElement>(null);
  const rawRef = useRef<HTMLElement>(null);
  const historyRef = useRef<HTMLElement>(null);
  const sections = [{name:"管理值",ref:managedRef},{name:"生效值",ref:effectiveRef},{name:"原始标签",ref:rawRef},{name:"来源与历史",ref:historyRef}];
  function restoreValue(v: MetadataChange, side: "value" | "baseline") {
    const core = !["genres", "composers", "comment", "declared_total"].includes(v.field);
    if (!window.confirm("确认恢复" + (labels[v.field] ?? v.field) + "至" + (side === "baseline" ? "首次编辑前的登记值" : "历史值 " + valueText(v.value)) + "？将恢复默认投影状态，保留原有历史。其他未保存的编辑不会提交。")) return;
    void restore.run(async () => { await api(path + "/restore", "POST", { history_id: v.id, side }); done(core); });
  }
  return <div className="mt-3 space-y-4">
    <nav aria-label="元数据审核区导航" className="flex flex-wrap gap-2 border-b border-border pb-3">{sections.map(({name,ref})=><Button key={name} type="button" variant="outline" onClick={()=>{ref.current?.scrollIntoView({block:"start"});ref.current?.focus({preventScroll:true});}}>{name}</Button>)}</nav>
    <p className="text-sm text-muted-foreground">管理值、投影、生效值与原始资料分别核查。导航不提交编辑；来源与历史只记录实际已有证据。</p>
    <section ref={managedRef} tabIndex={-1} aria-label="管理值编辑" className="space-y-2 rounded-md border border-border p-3 scroll-mt-3">
      <h3 className="font-medium">管理值编辑</h3>
      <Status error={fields.error} loading={!fields.data} />
      {fields.data && <FieldsForm kind={kind} path={path} initial={fields.data} done={() => done(false)} />}
      {kind==="release"&&<ReleaseEditionDetailsPanel path={path+"/edition-details"} done={()=>done(false)}/>} 
    </section>
    <section ref={effectiveRef} tabIndex={-1} aria-label="生效值与投影" className="rounded-md border border-border p-3 scroll-mt-3"><EffectivePreview path={path} kind={kind} releaseID={releaseID} /></section>
    <section ref={rawRef} tabIndex={-1} aria-label="原始资料采用" className="rounded-md border border-border p-3 scroll-mt-3"><RawSourceForm kind={kind} id={id} releaseID={releaseID} path={path} done={done} /></section>
    <section ref={historyRef} tabIndex={-1} aria-label="来源与历史审核" className="space-y-4 rounded-md border border-border p-3 scroll-mt-3">
    <div><h3 className="mb-2 font-medium">当前字段来源</h3><p className="text-sm text-muted-foreground">未修改的初始导入字段来源见生效预览及导入凭据；其他未列出的字段为既有登记或未知，不补造历史。</p><Status error={current.error} loading={!current.data} />{current.data && <Table headers={["字段", "当前登记值", "来源"]} rows={current.data.map(v => [labels[v.field] ?? v.field, valueText(v.value), v.external_request_key ? <MusicBrainzFieldEvidence key={v.external_request_key} releaseID={releaseID} requestKey={v.external_request_key} /> : v.musicbrainz_initial ? <MusicBrainzInitialEvidence key={v.musicbrainz_initial.request_key} source={v.musicbrainz_initial} kind={kind} id={id} field={v.field} /> : v.cue_initial ? <CUEInitialEvidence source={v.cue_initial}/> : sourceText(v.source)])} />}</div>
    <div><h3 className="mb-2 font-medium">字段修改历史</h3><Status error={restore.error} loading={false} /><Paged<MetadataChange> path={path + "/history"} id={v => v.id} headers={["ID", "字段", "原值", "新值", "来源", "时间", "恢复"]} cells={v => [v.id, labels[v.field] ?? v.field, valueText(v.previous), valueText(v.value), <div>{v.external_request_key ? <MusicBrainzFieldEvidence key={v.external_request_key} releaseID={releaseID} requestKey={v.external_request_key} /> : v.musicbrainz_initial ? <MusicBrainzInitialEvidence key={v.musicbrainz_initial.request_key} source={v.musicbrainz_initial} kind={kind} id={id} field={v.field} /> : v.cue_initial ? <CUEInitialEvidence source={v.cue_initial}/> : sourceText(v.source)}{v.restored_from_id != null && <p>恢复历史 #{v.restored_from_id}（{v.restore_side === "baseline" ? "登记基线" : "历史新值"}）</p>}</div>, v.changed_at, <div className="flex flex-wrap gap-1"><Button variant="outline" disabled={restore.busy} onClick={() => restoreValue(v, "value")}>恢复此值</Button><Button variant="outline" disabled={restore.busy} onClick={() => restoreValue(v, "baseline")}>恢复首次编辑前</Button></div>]} /></div>
    {kind !== "disc" && <CreditRestorePanel path={path} releaseID={releaseID} done={() => done(true)} />}
    </section>
  </div>;
}
export function MetadataPanel({ kind, id, releaseID, onChange, onLocalChange, reveal }: { kind: MetadataKind; id: number; releaseID: number; onChange: () => void; onLocalChange?: () => void; reveal?:string }) {
  const [open, setOpen] = useState(!!reveal);
  const [visited, setVisited] = useState(!!reveal);
  const entry=useRef<HTMLDivElement>(null);
  useEffect(()=>{if(reveal){setOpen(true);setVisited(true);requestAnimationFrame(()=>{entry.current?.scrollIntoView({block:"start"});entry.current?.focus({preventScroll:true});});}},[reveal]);
  const [revision, setRevision] = useState(0);
  return <div ref={entry} tabIndex={-1}><Card title={title[kind]}><Button variant="outline" aria-expanded={open} onClick={() => {setVisited(true);setOpen(v=>!v);}}>{open ? "收起" : "展开"}{title[kind]}</Button>{visited && <div hidden={!open}><MetadataContent key={kind+":"+id+":"+revision} kind={kind} id={id} releaseID={releaseID} done={refreshCore => { setRevision(v => v + 1); if (refreshCore) onChange(); else onLocalChange?.(); }} /></div>}</Card></div>;
}
