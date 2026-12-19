import type { LocalMatchReceipt } from "./local-candidates";
import { useState } from "react";
import type { FormEvent, ReactNode } from "react";
import { api } from "./api";
import type { Archive, ArchiveLink, ArtistCredit, AssetLink, Disc, FileEntry, Member, MemberEvidence, RecordingLink, Release, TagReceipt, Track } from "./api";
import { memberEvidenceCells, memberEvidenceHeaders } from "./member-evidence";
import { Field, Paged, Status, Table, coverageLabel, optionalNumber, optionalText, positiveID, useLoad, useMutation } from "./common";
import { Button, Card, Disclosure, Input } from "./ui";
import { MetadataPanel } from "./metadata-panel";
import { CoverPanel } from "./cover-panel";
import { NamedPicker } from "./named-picker";
import { MusicBrainzRecordingEvidence } from "./musicbrainz-recordings";

function Submit({ busy, error, children }: { busy: boolean; error: string; children: ReactNode }) {
  return <><Status error={error} loading={false} /><Button type="submit" disabled={busy}>{busy ? "提交中…" : children}</Button></>;
}

type NamedIdentity = { id: number; name?: string; title?: string };
function IdentityEditor({ path, label, field, onChange }: { path: string; label: string; field: "name" | "title"; onChange?: () => void }) {
  const [selected, setSelected] = useState<NamedIdentity | null>(null);
  const [text, setText] = useState("");
  const [revision, setRevision] = useState(0);
  const mutation = useMutation(() => { setSelected(null); setText(""); setRevision(v => v + 1); onChange?.(); });
  function submit(e: FormEvent) {
    e.preventDefault();
    void mutation.run(() => api(path + (selected ? "/" + selected.id : ""), selected ? "PUT" : "POST", { [field]: text }));
  }
  return <Card title={label}>
    <Paged<NamedIdentity> key={revision} path={path} id={v => v.id} headers={["ID", "名称", "操作"]} cells={v => [v.id, v[field], <Button type="button" variant="outline" disabled={mutation.busy} onClick={() => { setSelected(v); setText(v[field] ?? ""); }}>编辑</Button>]} />
    <form onSubmit={submit} className="mt-3 space-y-2">
      <Field label={selected ? "编辑 #" + selected.id : "新建名称"}><Input required value={text} onChange={e => setText(e.target.value)} /></Field>
      <div className="flex flex-wrap gap-2"><Submit busy={mutation.busy} error={mutation.error}>{selected ? "保存" : "新建独立身份"}</Submit>{selected && <Button type="button" variant="outline" disabled={mutation.busy} onClick={() => { setSelected(null); setText(""); }}>取消编辑</Button>}</div>
    </form>
  </Card>;
}
export function IdentityManagement({ onChange }: { onChange?: () => void } = {}) {
  const [open, setOpen] = useState(false);
  return <section><Button variant="outline" onClick={() => setOpen(v => !v)}>{open ? "收起独立身份管理" : "艺术家、发行组、录音管理"}</Button>{open && <div className="mt-3 grid gap-3 lg:grid-cols-3">
    <IdentityEditor path="/artists" field="name" label="艺术家" onChange={onChange} />
    <IdentityEditor path="/release-groups" field="title" label="发行组" onChange={onChange} />
    <IdentityEditor path="/recordings" field="title" label="录音" />
  </div>}</section>;
}

function GroupEditor({ release, done }: { release: Release; done: () => void }) {
  const [value, setValue] = useState(release.group_id?.toString() ?? "");
  const mutation = useMutation(done);
  return <Card title="发行组归属">
    <p className="mb-2 text-sm text-muted-foreground">当前发行组：{release.group_id ?? "未知"}。清除选择后须明确确认解除。</p>
    <form className="space-y-2" onSubmit={e => { e.preventDefault(); void mutation.run(() => api("/releases/" + release.id + "/group", "PUT", { expected_group_id: release.group_id, group_id: optionalNumber(value) })); }}>
      <NamedPicker path="/release-groups" kind="发行组" label="目标发行组 ID" value={value} onChange={setValue} disabled={mutation.busy} clearable />
      <Submit busy={mutation.busy} error={mutation.error}>确认归组修正</Submit>
    </form>
    <Paged<{ id: number; previous_group_id: number | null; new_group_id: number | null; confirmed_at: string }> path={"/releases/" + release.id + "/group-changes"} id={v => v.id} headers={["历史", "原归组", "新归组", "确认时间"]} cells={v => [v.id, v.previous_group_id ?? "未知", v.new_group_id ?? "未知", v.confirmed_at]} />
  </Card>;
}

export type ImportArtistDraft = {key:number;name:string};
export type ImportArtistCredit = ImportArtistDraft & {position:number};
export type CreditDraft = { key: number; artist: string; name: string; role: string; join: string; newArtist?:ImportArtistDraft };
export function creditPayload(rows: CreditDraft[]): ArtistCredit[] {
  return rows.map(row => ({ artist_id: positiveID(row.artist), credited_name: row.name, role: optionalText(row.role), join_phrase: row.join }));
}
// Only import calls this converter. Ordinary maintenance still requires a real ID.
export function importCreditPayload(rows:CreditDraft[]):{credits:ArtistCredit[];new_artist_credits?:ImportArtistCredit[]}{
  const refs:ImportArtistCredit[]=[];
  const credits=rows.map((row,i)=>{
    if(!row.name.trim())throw Error("请明确实际署名");
    if(!row.newArtist){
      if(!row.artist)throw Error("请为署名 "+row.name+" 明确选择已有艺术家或确认新艺术家");
      return creditPayload([row])[0];
    }
    if(row.artist||!Number.isSafeInteger(row.newArtist.key)||row.newArtist.key<=0||row.newArtist.key>10000||!row.newArtist.name.trim())throw Error("新艺术家草案无效，请重新选择");
    refs.push({...row.newArtist,position:i+1});
    return {artist_id:0,credited_name:row.name,role:optionalText(row.role),join_phrase:row.join};
  });
  return {credits,...(refs.length?{new_artist_credits:refs}:{})};
}
export function restoreImportCredits(credits:ArtistCredit[],refs:ImportArtistCredit[]=[]):CreditDraft[]{
  return credits.map((v,key)=>{
    const ref=refs.find(r=>r.position===key+1&&v.artist_id===0);
    return {key,artist:ref?"":String(v.artist_id),name:v.credited_name,role:v.role??"",join:v.join_phrase,...(ref?{newArtist:{key:ref.key,name:ref.name}}:{})};
  });
}
export function CreditFields({ rows, setRows, busy, initialNames = [], label, importArtists }: { rows: CreditDraft[]; setRows: (rows: CreditDraft[]) => void; busy: boolean; initialNames?: string[]; label?: string; importArtists?:{drafts:ImportArtistDraft[];nextKey:()=>number} }) {
  function change(key: number, field: "artist" | "name" | "role" | "join", value: string) {
    setRows(rows.map(row => row.key === key ? { ...row, [field]: value, ...(field==="artist"?{newArtist:undefined}:{}) } : row));
  }
  function move(i: number, step: number) {
    const next = [...rows]; [next[i], next[i + step]] = [next[i + step], next[i]]; setRows(next);
  }
  function add(name = "") {
    const key = rows.reduce((max, row) => Math.max(max, row.key), -1) + 1;
    setRows([...rows, { key, artist: "", name, role: "", join: "" }]);
  }
  return <div className="space-y-2">
    {label && <h4 className="font-medium">{label}</h4>}
    <p className="text-sm text-muted-foreground">{importArtists?"明确选择已有艺术家，或确认本次新建独立身份。只有明确共用同一草案才复用身份；最终导入前不写入。":"按名称搜索并明确选择既有艺术家身份（同名不自动合并），按实际顺序维护署名；空列表表示不登记署名。"}</p>
    {rows.map((row, i) => <div key={row.key} className="space-y-2 rounded-lg border border-border p-3">
      <div className="grid gap-2 sm:grid-cols-2">
        <div className="space-y-2">
          {row.newArtist?<><p role="status">待新建艺术家：{row.newArtist.name}（本次身份 {row.newArtist.key}）</p><Button type="button" variant="outline" disabled={busy} onClick={()=>setRows(rows.map(v=>v.key===row.key?{...v,artist:"",newArtist:undefined}:v))}>改选艺术家身份</Button></>:<>
          <NamedPicker path="/artists" kind="艺术家" label="艺术家 ID" value={row.artist} onChange={v => change(row.key, "artist", v)} disabled={busy} />
          {importArtists&&<><Button type="button" variant="outline" disabled={busy||!row.name.trim()} onClick={()=>setRows(rows.map(v=>v.key===row.key?{...v,artist:"",newArtist:{key:importArtists.nextKey(),name:row.name.trim()}}:v))}>确认新艺术家：{row.name.trim()||"先填写署名"}</Button>
          {!!importArtists.drafts.length&&<Field label="共用本次新艺术家"><select disabled={busy} value="" onChange={e=>{const draft=importArtists.drafts.find(d=>String(d.key)===e.target.value);if(draft)setRows(rows.map(v=>v.key===row.key?{...v,artist:"",newArtist:draft}:v));}}><option value="">明确选择已有草案</option>{importArtists.drafts.map(d=><option key={d.key} value={d.key}>{d.name}（本次身份 {d.key}）</option>)}</select></Field>}</>}
          </>}
        </div>
        <Field label="实际署名"><Input required value={row.name} onChange={e => change(row.key, "name", e.target.value)} /></Field>
        <Field label="角色（可未知）"><Input value={row.role} onChange={e => change(row.key, "role", e.target.value)} /></Field>
        <Field label="连接语"><Input value={row.join} onChange={e => change(row.key, "join", e.target.value)} /></Field>
      </div>
      <div className="flex gap-2"><Button type="button" variant="outline" disabled={i === 0 || busy} onClick={() => move(i, -1)}>上移</Button><Button type="button" variant="outline" disabled={i === rows.length - 1 || busy} onClick={() => move(i, 1)}>下移</Button><Button type="button" variant="outline" disabled={busy} onClick={() => setRows(rows.filter(v => v.key !== row.key))}>移除</Button></div>
    </div>)}
    <div className="flex flex-wrap gap-2">
      {initialNames.filter(v => v.trim()).map((name, i) => <Button key={i} type="button" variant="outline" disabled={busy} onClick={() => add(name)}>采用署名：{name}</Button>)}
      <Button type="button" variant="outline" disabled={busy} onClick={() => add()}>添加署名</Button>
    </div>
  </div>;
}
function CreditsForm({ path, initial, done }: { path: string; initial: ArtistCredit[]; done: () => void }) {
  const [rows, setRows] = useState<CreditDraft[]>(() => initial.map((v, i) => ({ key: i, artist: String(v.artist_id), name: v.credited_name, role: v.role ?? "", join: v.join_phrase })));
  const mutation = useMutation(done);
  return <form className="space-y-3" onSubmit={e => { e.preventDefault(); void mutation.run(() => api(path, "PUT", creditPayload(rows))); }}>
    <CreditFields rows={rows} setRows={setRows} busy={mutation.busy} />
    <p className="text-sm text-muted-foreground">保存空列表将解除现有署名。</p>
    <Submit busy={mutation.busy} error={mutation.error}>确认保存署名</Submit>
  </form>;
}
function Credits({ path, title, onChange }: { path: string; title: string; onChange?: () => void }) {
  const result = useLoad<ArtistCredit[]>(path);
  return <Card title={title}><Status error={result.error} loading={!result.data} />{result.data && <CreditsForm path={path} initial={result.data} done={() => { result.reload(); onChange?.(); }} />}</Card>;
}

function DiscEditor({ releaseID, disc, done }: { releaseID: number; disc?: Disc; done: () => void }) {
  const [number, setNumber] = useState(disc?.number?.toString() ?? "");
  const [raw, setRaw] = useState(disc?.raw_number ?? "");
  const mutation = useMutation(done);
  return <form className="space-y-2" onSubmit={e => { e.preventDefault(); void mutation.run(() => api("/discs" + (disc ? "/" + disc.id : ""), disc ? "PUT" : "POST", { release_id: releaseID, number: optionalNumber(number), raw_number: optionalText(raw) })); }}>
    <div className="grid gap-2 sm:grid-cols-2"><Field label="规范碟号（留空为未知）"><Input value={number} onChange={e => setNumber(e.target.value)} /></Field><Field label="原始碟号"><Input value={raw} onChange={e => setRaw(e.target.value)} /></Field></div>
    <Submit busy={mutation.busy} error={mutation.error}>{disc ? "保存碟片" : "创建碟片"}</Submit>
  </form>;
}
export function TrackEditor({ discID, track, done }: { discID: number; track?: Track; done: () => void }) {
  const [number, setNumber] = useState(track?.number?.toString() ?? "");
  const [raw, setRaw] = useState(track?.raw_number ?? "");
  const [title, setTitle] = useState(track?.title ?? "");
  const mutation = useMutation(done);
  return <form className="space-y-2" onSubmit={e => { e.preventDefault(); void mutation.run(() => api("/release-tracks" + (track ? "/" + track.id : ""), track ? "PUT" : "POST", { disc_id: discID, number: optionalNumber(number), raw_number: optionalText(raw), title: optionalText(title) })); }}>
    <div className="grid gap-2 sm:grid-cols-2"><Field label="规范轨号（留空为未知）"><Input value={number} onChange={e => setNumber(e.target.value)} /></Field><Field label="原始轨号"><Input value={raw} onChange={e => setRaw(e.target.value)} /></Field></div>
    <Field label="曲目标题（可未知）"><Input value={title} onChange={e => setTitle(e.target.value)} /></Field>
    <Submit busy={mutation.busy} error={mutation.error}>{track ? "保存曲目" : "创建曲目"}</Submit>
  </form>;
}

function EndLink({ path, done, group = false }: { path: string; done: () => void; group?: boolean }) {
  const mutation = useMutation(done);
  return <div><Button type="button" variant="outline" disabled={mutation.busy} onClick={() => { if (window.confirm(group ? "确认解除整组 CUE 物理关系？保留历史，不删除原件或实体。" : "确认解除此关系？保留历史，不删除原件或实体。")) void mutation.run(() => api(path, "DELETE")); }}>{group ? "整组解除" : "解除"}</Button><Status error={mutation.error} loading={false} /></div>;
}
type LocalMatchHistoryEntry = { id: number; request_key: string; confirmed_at: string };
function LocalMatchHistory({ linkID }: { linkID: number }) {
  const [key, setKey] = useState("");
  return <div className="my-2 space-y-2">
    <Paged<LocalMatchHistoryEntry> path={"/archive-release-links/" + linkID + "/local-match-history"} id={v => v.id} headers={["确认时间", "凭据", "操作"]} cells={v => [v.confirmed_at, v.request_key, <Button variant="outline" onClick={() => setKey(v.request_key)}>查看确认时证据</Button>]} />
    {key && <LocalMatchHistoryDetail key={key} requestKey={key} />}
  </div>;
}
function LocalMatchHistoryDetail({ requestKey }: { requestKey: string }) {
  const result = useLoad<LocalMatchReceipt>("/local-match-receipts/" + encodeURIComponent(requestKey));
  const value = result.data;
  return <div className="space-y-2"><Status error={result.error} loading={!value && !result.error} />{value && <>
    <p className="text-sm">确认时发行版 #{value.release_id} · {value.evidence.release.title}；档案 #{value.archive_id}；范围 {coverageLabel(value.coverage)}。不是当前活动状态。</p>
    <Table headers={["字段", "原始标签", "确认时目标", "状态"]} rows={value.evidence.fields.map(v => [v.field, JSON.stringify(v.source.values), JSON.stringify(v.target), v.state])} />
    <Table headers={["曲目", "成员", "版本", "关联", "确认时操作"]} rows={value.mappings.map(v => [v.track_id, v.archive_member_id, v.content_version_id, v.track_asset_link_id, value.added_tracks?.some(t => t.track.id === v.track_id) ? "新增并关联" : "关联已有曲目"])} />
    {!!value.added_tracks?.length && <><p>确认时新增曲目（历史资料，不代表当前生效值）：</p><Table headers={["曲目 ID", "碟 ID", "轨号", "原始编号", "标题"]} rows={value.added_tracks.map(v => [v.track.id, v.track.disc_id, v.track.number, v.track.raw_number, v.track.title])} /></>}
  </>}</div>;
}
function ArchiveLinks({ releaseID, done, openArchive }: { releaseID: number; done: () => void; openArchive: (id: number, releaseID: number) => void }) {
  const [archive, setArchive] = useState("");
  const [historyLink, setHistoryLink] = useState<number | null>(null);
  const [coverage, setCoverage] = useState("unknown");
  const [revision, setRevision] = useState(0);
  const refresh = () => { setRevision(v => v + 1); done(); };
  const mutation = useMutation(refresh);
  const receipt = useLoad<TagReceipt>("/releases/" + releaseID + "/tag-import");
  return <Card title="档案归属（人工确认）">
    <p className="mb-2 text-sm">第 1 步：明确本版与原始档案的关系。先核对档案和声明范围，再确认；完成后在下方选择固定音频来源。</p>
    <Paged<ArchiveLink> key={revision} path={"/releases/" + releaseID + "/archive-links"} id={v => v.id} headers={["关联 ID", "档案 ID", "声明范围", "确认时间", "解除时间", "操作"]} cells={v => [v.id, <Button variant="outline" onClick={() => openArchive(v.archive_id, releaseID)}>打开原始资源 #{v.archive_id}</Button>, coverageLabel(v.coverage), v.confirmed_at, v.ended_at ?? "—", <div>{v.ended_at ? <span>历史</span> : <EndLink path={"/archive-release-links/" + v.id} done={refresh} />}<Button variant="outline" onClick={() => setHistoryLink(v.id)}>审核凭据 #{v.id}</Button></div>]} />
    {historyLink !== null && <LocalMatchHistory key={historyLink + ":" + revision} linkID={historyLink} />}
    {receipt.data && <Button type="button" variant="outline" disabled={mutation.busy} onClick={() => setArchive(String(receipt.data!.archive_id))}>选择已审核录入档案 #{receipt.data.archive_id}</Button>}
    <details className="my-2"><summary>从登记档案选择</summary><Paged<Archive> path="/archives" id={v => v.id} headers={["档案", "名称", "操作"]} cells={v => [v.id, v.name, <Button variant="outline" disabled={mutation.busy} onClick={() => setArchive(String(v.id))}>选择档案</Button>]} /></details>
    <form className="mt-3 space-y-2" onSubmit={e => { e.preventDefault(); void mutation.run(() => api("/releases/" + releaseID + "/archive-links", "POST", { archive_id: positiveID(archive), coverage })); }}>
      <Field label="目标档案 ID（原始档案页可查）"><Input readOnly value={archive} placeholder="请从档案列表选择" /></Field>
      <Field label="人工声明覆盖范围"><select className="w-full rounded-md border border-border p-2" value={coverage} onChange={e => setCoverage(e.target.value)}><option value="unknown">未确认</option><option value="partial">部分归属</option><option value="whole">整版全部归属</option></select></Field>
      <p className="text-sm text-muted-foreground">归属不代表完整收藏或音频验证。修正时解除旧关系并重新确认。</p>
      <Submit busy={mutation.busy} error={mutation.error}>确认档案归属</Submit>
    </form>
  </Card>;
}
// 录入凭据是候选而不是音频归属。只对逐项勾选的固定版本调用既有确认 API。
function ReviewedSources({ releaseID, revision, done }: { releaseID: number; revision: number; done: () => void }) {
  const receipt = useLoad<TagReceipt>("/releases/" + releaseID + "/tag-import");
  if (receipt.error.startsWith("Error: 404")) return null;
  if (!receipt.data) return <Status error={receipt.error} loading={!receipt.error} />;
  return <ReviewedSourceSelection key={receipt.data.request_key + ":" + revision} receipt={receipt.data} done={done} />;
}
function ReviewedSourceSelection({ receipt, done }: { receipt: TagReceipt; done: () => void }) {
  const [link, setLink] = useState<ArchiveLink | null>(null);
  const [selected, setSelected] = useState<number[]>([]);
  const [results, setResults] = useState<Record<number, string>>({});
  const [busy, setBusy] = useState(false);
  async function confirm() {
    if (busy || !link || !selected.length) return;
    setBusy(true);
    try {
      // 顺序提交，各项独立事务；失败不冒充整批成功，不自动改选其他来源。
      for (const source of receipt.sources.filter(v => selected.includes(v.track_id))) {
        try {
          await api("/release-tracks/" + source.track_id + "/asset-links", "POST", { archive_release_link_id: link.id, archive_member_id: source.archive_member_id, content_version_id: source.content_version_id });
          setResults(old => ({ ...old, [source.track_id]: "已确认" }));
          setSelected(old => old.filter(id => id !== source.track_id));
        } catch (e) { setResults(old => ({ ...old, [source.track_id]: String(e) })); }
      }
      done();
    } finally { setBusy(false); }
  }
  return <Card title="从已审核录入凭据确认音频">
    <p className="mb-2 text-sm">第 2 步：本次标签录入凭据含 {receipt.sources.length} 首曲目；已选择 {selected.length} 首。若凭据仅覆盖部分发行资料，不代表整版音频完整。</p>
    <p className="text-sm text-muted-foreground">先确认档案归属，再选择对应的有效档案关系，勾选确实属于本发行版的完整分轨音频。凭据本身不自动建立关系。每条独立提交，失败项保留待重试；已有相同关系重复确认幂等。其他不同来源不会被自动解除。</p>
    <Paged<ArchiveLink> path={"/releases/" + receipt.release_id + "/archive-links"} id={v => v.id} headers={["档案关系", "档案", "范围", "选择"]} cells={v => [v.id, v.archive_id, coverageLabel(v.coverage), v.ended_at || v.archive_id !== receipt.archive_id ? "不适用" : <Button variant="outline" disabled={busy} onClick={() => { setLink(v); setSelected([]); setResults({}); }}>选择凭据对应归属 #{v.id}</Button>]} />
    <p>当前选择档案关系：{link?.id ?? "未选择"}</p>
    <Table headers={["确认", "曲目", "已审核成员", "固定版本", "结果"]} rows={receipt.sources.map(v => [<input type="checkbox" aria-label={"确认凭据曲目 #" + v.track_id} disabled={!link || busy} checked={selected.includes(v.track_id)} onChange={e => setSelected(old => e.target.checked ? [...old, v.track_id] : old.filter(id => id !== v.track_id))} />, v.track_id, v.archive_member_id, v.content_version_id, results[v.track_id] ?? "未提交"])} />
    <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={!link || busy} onClick={() => setSelected(receipt.sources.map(v => v.track_id).filter(id => results[id] !== "已确认"))}>选择所有未成功曲目</Button><Button disabled={!link || busy || !selected.length} onClick={() => void confirm()}>明确确认所选音频来源（{selected.length}）</Button></div>
  </Card>;
}
function TrackLinks({ trackID, releaseID, onChange }: { trackID: number; releaseID: number; onChange: () => void }) {
  const [archiveLink, setArchiveLink] = useState<ArchiveLink | null>(null);
  const [member, setMember] = useState("");
  const [originalFile, setOriginalFile] = useState<number | null>(null);
  const [version, setVersion] = useState("");
  const [selectedPath, setSelectedPath] = useState("");
  const [recording, setRecording] = useState("");
  const [position, setPosition] = useState("1");
  const [assetRev, setAssetRev] = useState(0);
  const [recRev, setRecRev] = useState(0);
  const refreshAsset = () => { setAssetRev(v => v + 1); onChange(); };
  const refreshRec = () => setRecRev(v => v + 1);
  const assetMutation = useMutation(refreshAsset);
  const recMutation = useMutation(refreshRec);
  const receipt = useLoad<TagReceipt>("/releases/" + releaseID + "/tag-import");
  const candidate = receipt.data?.sources.find(v => v.track_id === trackID);
  function selectLink(link: ArchiveLink) {
    setArchiveLink(link); setMember(""); setOriginalFile(null); setVersion(""); setSelectedPath("");
  }
  function selectMember(row: Member) {
    setMember(String(row.id)); setOriginalFile(row.original_file_id); setVersion(""); setSelectedPath("");
  }
  const sourceReady = !!archiveLink && !!member && !!version;
  return <div className="space-y-3">
    <Card title="音频资产关联（固定内容版本）">
      <Paged<AssetLink> key={"assets:" + assetRev} path={"/release-tracks/" + trackID + "/asset-links"} id={v => v.id} headers={["关系", "档案关系", "成员", "版本", "采样范围", "登记观察", "解除时间", "操作"]} cells={v => [v.id, v.archive_release_link_id, v.archive_member_id, v.content_version_id, v.start_frame + "–" + v.end_frame, v.observation_state, v.ended_at ?? "—", v.ended_at ? "历史" : v.cue_group_anchor_id ? (v.id === v.cue_group_anchor_id ? <EndLink path={"/cue-track-groups/" + v.cue_group_anchor_id} done={refreshAsset} group /> : "随整组解除") : <EndLink path={"/track-asset-links/" + v.id} done={refreshAsset} />]} />
      <p className="mt-3 text-sm text-muted-foreground">依次选择本发行版有效档案关系、已确认成员及当前登记的固定音频版本。登记观察不证明 PCM 或现场可播放；最终由服务端核查版本和关系。</p>
      <Paged<ArchiveLink> key={"archives:" + assetRev} path={"/releases/" + releaseID + "/archive-links"} id={v => v.id} headers={["档案关联 ID", "档案 ID", "状态"]} cells={v => [v.ended_at ? v.id : <Button variant="outline" disabled={assetMutation.busy || !Number.isSafeInteger(v.id) || !Number.isSafeInteger(v.archive_id)} onClick={() => selectLink(v)}>选择档案关联 #{v.id}</Button>, v.archive_id, v.ended_at ? "历史" : coverageLabel(v.coverage)]} />
      {archiveLink && <div className="space-y-2">
        <h4 className="font-medium">档案 #{archiveLink.archive_id} 的成员</h4>
        <Paged<MemberEvidence> key={archiveLink.id} path={"/archives/" + archiveLink.archive_id + "/member-evidence"} id={v => v.id} headers={[...memberEvidenceHeaders, "操作"]} cells={v => [...memberEvidenceCells(v), <Button variant="outline" disabled={assetMutation.busy || !!v.ended_at || !Number.isSafeInteger(v.id) || !Number.isSafeInteger(v.original_file_id)} onClick={() => selectMember(v)}>选择音频成员 #{v.id}</Button>]} />
      </div>}
      {originalFile !== null && <div className="space-y-2">
        <h4 className="font-medium">原始文件 #{originalFile} 的登记版本</h4>
        <Paged<FileEntry> key={member + ":" + originalFile} path={"/files?original_file_id=" + originalFile} id={v => v.location_id} headers={["位置", "版本", "路径", "格式", "观察", "操作"]} cells={v => [v.location_id, v.version_id, v.relative_path, v.format, v.observation_state, <Button variant="outline" disabled={assetMutation.busy || v.original_file_id !== originalFile || !["flac","wav","ape"].includes(v.format) || v.parse_state !== "metadata_parsed" || !Number.isSafeInteger(v.version_id) || v.version_id <= 0} onClick={() => { setVersion(String(v.version_id)); setSelectedPath(v.relative_path); }}>选择音频版本 #{v.version_id}</Button>]} />
      </div>}
      {candidate && <Button variant="outline" disabled={assetMutation.busy || !archiveLink || archiveLink.archive_id !== receipt.data?.archive_id} onClick={() => { setMember(String(candidate.archive_member_id)); setOriginalFile(null); setVersion(String(candidate.content_version_id)); setSelectedPath("已审核固定来源"); }}>选择本曲目已审核固定来源</Button>}
      <form className="mt-3 space-y-2" onSubmit={e => { e.preventDefault(); if (!archiveLink || !sourceReady) return; void assetMutation.run(() => api("/release-tracks/" + trackID + "/asset-links", "POST", { archive_release_link_id: positiveID(String(archiveLink.id)), archive_member_id: positiveID(member), content_version_id: positiveID(version) })); }}>
        <Field label="档案关联 ID"><Input readOnly value={archiveLink ? String(archiveLink.id) : ""} /></Field>
        <Field label="档案成员 ID"><Input readOnly value={member} /></Field>
        <Field label="内容版本 ID"><Input readOnly value={version} /></Field>
        {selectedPath && <p className="text-sm">已选来源：{selectedPath}</p>}
        <Status error={assetMutation.error} loading={false} /><Button type="submit" disabled={assetMutation.busy || !sourceReady}>{assetMutation.busy ? "提交中…" : "确认音频来源"}</Button>
      </form>
    </Card>
    <Card title="录音关系">
      <Paged<RecordingLink> key={recRev} path={"/release-tracks/" + trackID + "/recording-links"} id={v => v.id} headers={["关系", "录音 ID", "顺序", "解除时间", "来源", "操作"]} cells={v => [v.id, v.recording_id, v.position, v.ended_at ?? "—", v.external_request_key ? <MusicBrainzRecordingEvidence releaseID={releaseID} requestKey={v.external_request_key} linkID={v.id} /> : "—", v.ended_at ? "历史" : <EndLink path={"/track-recording-links/" + v.id} done={refreshRec} />]} />
      <form className="mt-3 space-y-2" onSubmit={e => { e.preventDefault(); void recMutation.run(() => api("/release-tracks/" + trackID + "/recording-links", "POST", { recording_id: positiveID(recording), position: positiveID(position) })); }}>
        <NamedPicker path="/recordings" kind="录音" label="明确录音 ID" value={recording} onChange={setRecording} disabled={recMutation.busy} />
        <Field label="录音顺序"><Input required value={position} onChange={e => setPosition(e.target.value)} /></Field>
        <Submit busy={recMutation.busy} error={recMutation.error}>确认录音关系</Submit>
      </form>
    </Card>
  </div>;
}

export function TrackDetail({ discID, releaseID, trackID, done }: { discID: number; releaseID: number; trackID: number; done: () => void }) {
  const result = useLoad<Track>("/release-tracks/" + trackID);
  const [creditRev, setCreditRev] = useState(0);
  return <div className="space-y-3">
    <Card title={"曲目 #" + trackID}><Status error={result.error} loading={!result.data} />{result.data && <TrackEditor discID={discID} track={result.data} done={() => { result.reload(); done(); }} />}</Card>
    {result.data && <CoverPanel kind="track" id={trackID} releaseID={releaseID} />}
    {result.data && <MetadataPanel kind="track" id={trackID} releaseID={releaseID} onChange={() => { result.reload(); done(); setCreditRev(v => v + 1); }} />}
    <Credits key={creditRev} path={"/release-tracks/" + trackID + "/credits"} title="曲目署名" onChange={() => { result.reload(); done(); }} />
    <TrackLinks trackID={trackID} releaseID={releaseID} onChange={done} />
  </div>;
}
type TrackEvidence = Track & { credits: ArtistCredit[]; source_state: "registered_covered" | "needs_review" | "unassociated"; duration_state: "fixed" | "unknown" | "ambiguous"; samples: number | null; rate: number | null; musicbrainz_duration: { milliseconds: number | null; fetched_at: string } | null };
function readableMilliseconds(ms: number) {
  return Math.floor(ms / 60000) + ":" + String(Math.floor(ms / 1000) % 60).padStart(2,"0") + "." + String(ms % 1000).padStart(3,"0");
}
function externalDuration(v: TrackEvidence) {
  const e = v.musicbrainz_duration;
  if (!e) return "未确认对应";
  return <span title={"MusicBrainz 确认时资料 · " + e.fetched_at}>{e.milliseconds === null || !Number.isSafeInteger(e.milliseconds) ? "未知" : readableMilliseconds(e.milliseconds)}</span>;
}
function trackDuration(v: TrackEvidence) {
  if (v.duration_state === "ambiguous") return "多个来源，待核查";
  if (v.duration_state !== "fixed" || !v.samples || !v.rate) return "未知";
  const ms = Math.round(v.samples * 1000 / v.rate);
  const text = readableMilliseconds(ms);
  return <span title={v.samples + " samples / " + v.rate + " Hz"}>{text}</span>;
}
const trackSourceLabels: Record<string, string> = { registered_covered: "有完整逻辑来源登记", needs_review: "来源登记待核查", unassociated: "无活动音频关联" };

function DiscDetail({ discID, releaseID, done }: { discID: number; releaseID: number; done: () => void }) {
  const result = useLoad<Disc>("/discs/" + discID);
  const [track, setTrack] = useState<number | null>(null);
  const [creating, setCreating] = useState(false);
  const [revision, setRevision] = useState(0);
  const refresh = () => setRevision(v => v + 1);
  return <div className="space-y-3">
    <Card title={"碟片 #" + discID}><Status error={result.error} loading={!result.data} />{result.data && <DiscEditor releaseID={releaseID} disc={result.data} done={() => { result.reload(); done(); }} />}</Card>
    {result.data && <MetadataPanel kind="disc" id={discID} releaseID={releaseID} onChange={() => { result.reload(); done(); }} />}
    <Card title="曲目">
      <p className="text-sm text-muted-foreground">曲目署名为已登记值；完整逻辑来源登记不是当前健康或可播放性。时长取唯一完整登记逻辑来源的固定采样证据，含 CUE 声明静音；不代表独立解码或外部声明时长。实际固定范围在曲目详情核查。</p>
      <Paged<TrackEvidence> key={revision} path={"/discs/" + discID + "/track-evidence"} id={v => v.id} headers={["ID", "轨号", "原始编号", "标题", "已登记署名", "固定采样时长", "MusicBrainz 声明时长", "固定来源登记"]} cells={v => [v.id, v.number ?? "未知", v.raw_number ?? "—", <Button variant="outline" onClick={() => { setTrack(v.id); setCreating(false); }}>{v.title ?? "未知"}</Button>, v.credits.length ? v.credits.map(c => c.credited_name + c.join_phrase).join("") : "未知", trackDuration(v), externalDuration(v), trackSourceLabels[v.source_state] ?? "未知"]} />
      <Button className="mt-3" variant="outline" onClick={() => { setCreating(v => !v); setTrack(null); }}>{creating ? "取消" : "创建曲目"}</Button>
      {creating && <div className="mt-3"><TrackEditor discID={discID} done={() => { refresh(); setCreating(false); }} /></div>}
    </Card>
    {track !== null && !creating && <TrackDetail key={track} trackID={track} discID={discID} releaseID={releaseID} done={refresh} />}
  </div>;
}
export function ReleaseOperations({ release, onChange, openArchive, revealArchive, revealIdentity }: { release: Release; onChange: () => void; openArchive: (id: number, releaseID: number) => void; revealArchive?: string; revealIdentity?: string }) {
  const [disc, setDisc] = useState<number | null>(null);
  const [creating, setCreating] = useState(false);
  const [revision, setRevision] = useState(0);
  const [linkRev, setLinkRev] = useState(0);
  const refresh = () => setRevision(v => v + 1);
  return <div className="space-y-4">
    <Disclosure title="档案归属与固定音频" reveal={revealArchive} lazy>
      <ArchiveLinks releaseID={release.id} done={() => { setLinkRev(v => v + 1); onChange(); }} openArchive={openArchive} />
      <ReviewedSources releaseID={release.id} revision={linkRev} done={() => { refresh(); onChange(); }} />
    </Disclosure>
    <Disclosure title="碟片与曲目" lazy>
    <Card title="碟片">
      <Paged<Disc> key={revision} path={"/releases/" + release.id + "/discs"} id={v => v.id} headers={["ID", "编号", "原始编号", "操作"]} cells={v => [v.id, v.number ?? "未知", v.raw_number ?? "—", <Button variant="outline" onClick={() => { setDisc(v.id); setCreating(false); }}>碟片详情</Button>]} />
      <Button className="mt-3" variant="outline" onClick={() => { setCreating(v => !v); setDisc(null); }}>{creating ? "取消" : "新建碟片"}</Button>
      {creating && <div className="mt-3"><DiscEditor releaseID={release.id} done={() => { refresh(); setCreating(false); }} /></div>}
    </Card>
    {disc !== null && !creating && <DiscDetail key={disc + ":" + linkRev} discID={disc} releaseID={release.id} done={refresh} />}
    </Disclosure>
    <Disclosure title="发行组与署名" reveal={revealIdentity} focusOnReveal lazy>
      <GroupEditor release={release} done={onChange} />
      <Credits path={"/releases/" + release.id + "/credits"} title="发行版署名" onChange={onChange} />
    </Disclosure>
  </div>;
}
