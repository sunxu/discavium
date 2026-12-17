import {importReceiptMatches,type MusicBrainzImportRequest} from "./musicbrainz-import-receipt";
import type { EditionOption } from "./musicbrainz-edition-selection";
import { reviewStorage } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { Release as LocalRelease, Disc as LocalDisc, Track as LocalTrack, TagPreview, TagField } from "./api";
import type { ArchiveSource, UngroupedCUEPlanRequest } from "./archive-batch";
import { Button, Card, Input } from "./ui";
import { Field, Status, Table, TechnicalEvidence, useLoad } from "./common";
import { MusicBrainzFieldReview } from "./musicbrainz-fields";
import { MusicBrainzRecordingReview } from "./musicbrainz-recordings";
import "./product-local-review.css";

type SourceStatus = { enabled: boolean; busy: boolean; cache_entries: number; cache_bytes: number };
type Credit = { name: string | null; joinphrase: string | null; artist: { id: string; name: string } };
type Track = { id: string; position: number | null; number: string | null; title: string | null; length: number | null; recording: { id: string; title: string; length: number | null } | null };
type Medium = { position: number | null; format: string | null; "track-count": number | null; "track-offset": number | null; tracks: Track[] | null };
type Release = { id: string; title: string; date: string | null; country: string | null; barcode: string | null; disambiguation: string | null; status: string | null; "artist-credit": Credit[] | null; "release-group": { id: string; title: string } | null; "label-info": { "catalog-number": string | null; label: { id: string; name: string } | null }[] | null; media: Medium[] | null };
type CUEComparisonPreview = {request: unknown; token: string};
type CUEComparison = {release:{namespace:string;object_type:string;external_id:string}; medium_position:number; preview_token:string; fetched_at:string; structure_state:string; rows:{cue_number?:number;external_row?:number;raw_position?:string;cue_title?:string;external_title?:string;samples?:number;rate?:number;external_duration_ms?:number;position_state:string;title_state:string;duration_state:string}[]};
type RetainedComparison = {title:string; edition:string; result:CUEComparison};
const maxRetainedComparisons = 3;
const comparisonKey = (v:CUEComparison) => v.release.external_id + ":" + v.medium_position;
const comparisonState: Record<string,string> = {positions_equal:"返回位置一致",partial_or_unknown:"部分或未知",position_equal:"位置一致",position_absent:"外部位置缺失",cue_position_absent:"CUE 位置缺失",ambiguous:"歧义",unknown:"未知",equal:"一致",different:"不同",not_compared:"未比较",equal_at_reported_precision:"报告精度内相等",within_source_precision:"在来源精度范围内"};
type SearchResult = { count: number; offset: number; releases: (Release & { score?: number })[] };
type SourceResult<T> = { value: T; fetched_at: string; cached: boolean };
type Query = { title: string; artist: string; catalog: string; barcode: string; offset: number };

type ImportPreview = { evidence_key: string; fetched_at: string; source: Release; release: LocalRelease; warnings: string[] };
export type UngroupedMBPreview={edition_options:EditionOption[];import:ImportPreview;review_key:string;sources:{source:ArchiveSource;disc:number|null;track:number|null;title:TagField;observation_state:string;sample_rate?:number;total_samples?:number}[];existing_release_id?:number};
export type UngroupedCUEMBRow={cue_number?:number;external_track_id?:string;external_title?:string;cue_title?:string;samples?:number;rate?:number;external_duration_ms?:number;raw_position?:string;position_state:string;title_state:string;duration_state:string};
export type UngroupedCUEMBPreview={edition_options:EditionOption[];import:ImportPreview;plan_token:string;review_key:string;comparisons:{medium_position:number;structure_state:string;rows:UngroupedCUEMBRow[]}[];existing_release_id?:number};
type UngroupedMBContext={local:Partial<LocalRelease>;localArtist?:string;localTracks:LocalEvidenceTrack[];disabled:boolean;onInvalidate:()=>void}&({sources:ArchiveSource[];onReview:(value:UngroupedMBPreview)=>void;cuePlan?:never}|{cuePlan:{plan:UngroupedCUEPlanRequest;token:string};onReview:(value:UngroupedCUEMBPreview,suggestedMedium?:number)=>void;sources?:never});
type ImportRequest = MusicBrainzImportRequest;
type ImportReceipt = { edition_fields?:string[];edition_details?:{region:string|null;barcode:string|null;medium:string|null};request_key: string; namespace: string; license: string; confirmed_at: string; preview: ImportPreview; release: LocalRelease; discs: { disc: LocalDisc; tracks: LocalTrack[] }[]; identities: { object_type: string; external_id: string; local_id: number; created: boolean }[] };
const importKey = "discavium:musicbrainz-import";
function uniqueImportedDisc(value: ImportReceipt): LocalDisc | undefined {
  const disc = value.discs?.length === 1 ? value.discs[0].disc : undefined;
  return disc && disc.release_id === value.release.id && Number.isSafeInteger(disc.id) && disc.id > 0 ? disc : undefined;
}
function readPendingImport(): ImportRequest | null {
  try { const raw = reviewStorage.getItem(importKey); return raw ? JSON.parse(raw) as ImportRequest : null; } catch { return null; }
}

export function MusicBrainzImportHistory({ releaseID, onChange }: { releaseID: number; onChange: () => void }) {
  const [value, setValue] = useState<ImportReceipt>();
  const [absent, setAbsent] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function read() {
    setBusy(true); setError(""); setAbsent(false); setValue(undefined);
    try { setValue(await api<ImportReceipt>("/releases/" + releaseID + "/musicbrainz-import")); }
    catch (e) { if (e instanceof APIError && e.status === 404) setAbsent(true); else setError(String(e)); }
    finally { setBusy(false); }
  }
  return <Card title="MusicBrainz 导入凭据">
    <Button variant="outline" disabled={busy} onClick={() => void read()}>查看导入时证据</Button>
    <Status error={error} loading={busy} />
    {absent && <p role="status" className="mt-2 text-sm text-muted-foreground">此发行版没有 MusicBrainz 初始导入凭据；可以正常使用本地发行资料，按需审核外部身份。</p>}
    {value && <div className="space-y-2">
      <p>历史来源 {value.namespace} · {value.license} · 获取 {value.preview.fetched_at} · 确认 {value.confirmed_at}。不代表当前生效资料或持有事实。</p>
      <p className="break-all text-sm">发行 MBID：{value.preview.source.id}；证据：{value.preview.evidence_key}</p>
      <Table headers={["导入时字段", "值"]} rows={[["标题", value.release.title], ["日期", value.release.release_date ?? "未知"], ["厂牌", value.release.label ?? "未知"], ["目录号", value.release.catalog_number ?? "未知"], ...(value.edition_details?[["地区", value.edition_details.region??"未采用"],["条码",value.edition_details.barcode??"未采用"],["介质",value.edition_details.medium??"未采用"]]:[])]} />
      <p>原始白名单证据（含未采用字段）</p><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(value.preview.source, null, 2)}</pre>
      <Table headers={["对象类型", "外部 ID", "内部 ID", "确认时操作"]} rows={value.identities.map(v => [v.object_type, v.external_id, v.local_id, v.created ? "创建" : "复用"])} />
      <MusicBrainzFieldReview key={releaseID} releaseID={releaseID} mbid={value.preview.source.id} onChange={onChange} />
      <MusicBrainzRecordingReview key={"recordings:"+releaseID} releaseID={releaseID} mbid={value.preview.source.id} onChange={onChange} />
    </div>}
  </Card>;
}

function credits(r: Release) {
  return r["artist-credit"]?.map(v => (v.name ?? v.artist.name) + (v.joinphrase ?? "")).join("") || "未知";
}


export type LocalEvidenceTrack = { key: string; disc: number | null; track: number | null; position: string; title?: string; duration?: string };
const tagSingle = (v: TagPreview, key: string) => v.fields[key]?.state === "single" ? v.fields[key].values[0] : undefined;
function tagEvidence(v: TagPreview): { local: Partial<LocalRelease>; localArtist?: string; localTracks: LocalEvidenceTrack[] } {
  return {local:{title:tagSingle(v,"ALBUM"),release_date:tagSingle(v,"DATE"),label:tagSingle(v,"LABEL"),catalog_number:tagSingle(v,"CATALOGNUMBER")},localArtist:tagSingle(v,"ALBUMARTIST"),localTracks:v.tracks.map(t=>({key:t.source.archive_member_id+":"+t.source.content_version_id,disc:t.disc.number,track:t.track.number,position:(t.disc.number ?? "未知")+" / "+(t.track.number ?? "未知"),title:t.fields.TITLE?.state === "single" ? t.fields.TITLE.values[0] : undefined}))};
}
type VersionField = { label: string; read: (r: Release) => string | undefined; local?: string };
// 同一外部身份的可读版本摘要贯穿比较、对应、确认与实际回执。
export function externalEditionLabel(r:Release){
  return [r.title,r.date??"未知日期",r.country??"未知地区",joined(r.media?.map(m=>m.format)),joined(r["label-info"]?.map(v=>v["catalog-number"])),r.barcode,r.disambiguation].filter(Boolean).join(" · ");
}
function joined(values: (string | null | undefined)[] | undefined) {
  return values?.length && values.every(v => !!v?.trim()) ? values.join(" / ") : undefined;
}
function totalTracks(r: Release) {
  const media = r.media;
  return media?.length && media.every(m => m["track-count"] != null) ? String(media.reduce((n, m) => n + m["track-count"]!, 0)) : undefined;
}
function totalDuration(r: Release) {
  const media = r.media;
  if (!media?.length || !media.every(m => m.tracks?.length && m["track-count"] === m.tracks.length && m.tracks.every(t => t.length != null))) return undefined;
  return readableComparisonMS(media.reduce((n, m) => n + m.tracks!.reduce((sum, t) => sum + t.length!, 0), 0));
}
// 仅比较声明精度，不补足缺失的月、日，也不将未知视为冲突。
function compatibleDate(a: string, b: string) {
  return /^\d{4}(-\d{2}){0,2}$/.test(a) && /^\d{4}(-\d{2}){0,2}$/.test(b) && (a.startsWith(b + "-") || b.startsWith(a + "-"));
}

type TrackColumn = LocalEvidenceTrack[];
const knownPosition = (n: number | null) => n !== null && Number.isSafeInteger(n) && n > 0;
function trackPosition(v: LocalEvidenceTrack) {
  return knownPosition(v.disc) && knownPosition(v.track) ? v.disc + ":" + v.track : undefined;
}
function externalTracks(r: Release): TrackColumn {
  return (r.media ?? []).flatMap((m,i)=>(m.tracks ?? []).map((t,j)=>({
    key:i+":"+j,disc:m.position,track:t.position,position:(m.position ?? "未知")+" / "+(t.number ?? t.position ?? "未知"),
    title:t.title ?? undefined,duration:t.length == null ? undefined : readableComparisonMS(t.length)
  })));
}
// 只对齐明确数字碟轨位置。重复或缺失位置保留为未知，绝不按列表顺序补猜。
function TrackComparison({values,localTracks,differences}:{values:SourceResult<Release>[];localTracks?:TrackColumn;differences:boolean}) {
  const columns=[localTracks ?? [],...values.map(v=>externalTracks(v.value))];
  const indexed=columns.map(tracks=>{
    const index=new Map<string,TrackColumn>();
    for(const t of tracks) {
      const pos=trackPosition(t);
      if(pos) index.set(pos,[...(index.get(pos) ?? []),t]);
    }
    return index;
  });
  const positions=[...new Set(indexed.flatMap(index=>[...index.keys()]))].sort((a,b)=>{
    const [ad,at]=a.split(":").map(Number),[bd,bt]=b.split(":").map(Number);
    return ad-bd || at-bt;
  });
  const rows=positions.map(pos=>{
    const cells=indexed.map(index=>index.get(pos) ?? []);
    const comparable=cells.every((cell,i)=>i===0 && !localTracks || cell.length===1 && !!cell[0].title?.trim());
    const known=cells.filter(cell=>cell.length===1 && !!cell[0].title?.trim()).map(cell=>cell[0].title!.trim().normalize("NFC"));
    const distinct=new Set(known);
    const durations = new Set(cells.filter(cell=>cell.length===1 && !!cell[0].duration).map(cell=>cell[0].duration));
    const durationComplete = cells.every((cell,i)=>i===0 && !localTracks || cell.length===1 && !!cell[0].duration);
    const state=cells.some(cell=>cell.length>1)?"重复位置，需核查":distinct.size>1?"标题差异":durations.size>1?"声明时长差异（非身份冲突）":!comparable?"未知或未比较":!durationComplete?"标题一致，时长未比较":"声明标题与时长一致";
    return {pos,cells,state};
  });
  const visible=rows.filter(r=>!differences || r.state!=="声明标题与时长一致");
  const unknown=columns.map(tracks=>tracks.filter(t=>!trackPosition(t)));
  function cellText(cell:TrackColumn) {
    return cell.length ? <div className="space-y-1">{cell.map(t=><div key={t.key}><p>{t.title?.trim() ? t.title : "标题未知或多值"}</p><p className="text-xs text-muted-foreground">声明位置 {t.position} · 时长 {t.duration ?? "未知"}</p></div>)}</div> : "未返回 / 未提供";
  }
  return <section aria-label="逐轨证据比较" className="space-y-2">
    <h3 className="font-medium">逐轨证据比较</h3>
    <p className="text-sm text-muted-foreground">仅按已声明的明确碟轨位置并列；位置重复、缺失、时长未知或不可比均需核查。没有返回某轨不证明缺轨，标题一致不证明录音身份。此表不建立映射。</p>
    <Table scrollClassName="max-h-[60vh] overflow-auto [&_thead]:sticky [&_thead]:top-0 [&_thead]:bg-card" headers={["碟 / 轨位","本地原始曲目",...values.map(v=>(v.value.date ?? "未知")+" · "+(v.value.country ?? "未知")),"比较状态"]} rows={[
      ...visible.map(r=>[r.pos.replace(":"," / "),...r.cells.map(cellText),r.state]),
      ...unknown.flatMap((tracks,i)=>tracks.map(t=>["未知位置",...columns.map((_,j)=>i===j?cellText([t]):"—"),"位置未知，未比较"]))
    ]}/>
    {differences && rows.some(r=>r.state==="声明标题与时长一致") && <p className="text-sm">已隐藏 {rows.length-visible.length} 个声明标题与时长一致的明确位置；取消仅显示差异可查看全部。</p>}
  </section>;
}

// CUE 全局轨号没有隐含碟号。按用户明确选定的各候选碟内位置并列，不能作为确认映射。
function CUEVersionTrackComparison({values,localTracks,differences,disabled,chosen,setChosen}:{values:SourceResult<Release>[];localTracks:LocalEvidenceTrack[];differences:boolean;disabled:boolean;chosen:Record<string,number>;setChosen:(id:string,position:number)=>void}){
  const media=values.map(v=>(v.value.media??[]).filter(m=>m.position!==null&&Number.isSafeInteger(m.position)&&m.position>0&&(v.value.media??[]).filter(x=>x.position===m.position).length===1));
  const selected=values.map((v,i)=>media[i].find(m=>m.position===chosen[v.value.id]));
  const columns=selected.map(m=>m?.tracks??[]);
  const known=localTracks.filter(t=>knownPosition(t.track));
  const numbers=[...new Set([...known.map(t=>t.track!),...columns.flatMap(ts=>ts.filter(t=>knownPosition(t.position)).map(t=>t.position!))])].sort((a,b)=>a-b);
  const title=(text:string|undefined|null)=>text?.trim().normalize("NFC")||"";
  const rows=numbers.map(n=>{
    const local=known.filter(t=>t.track===n);
    const targets=columns.map(ts=>ts.filter(t=>t.position===n));
    // 仅过滤标题及显示精度下的已知时长均一致的行；不是服务端采样匹配结论。
    const equal=local.length===1&&!!title(local[0].title)&&!!local[0].duration&&local[0].duration!=="未知"&&targets.every((ts,i)=>!!selected[i]&&ts.length===1&&title(ts[0].title)===title(local[0].title)&&ts[0].length!=null&&readableComparisonMS(ts[0].length)===local[0].duration);
    return {n,local,targets,equal};
  });
  return <section aria-label="CUE 多版本曲目对照" className="space-y-2">
    <div className="product-local-toolbar"><h3>曲序与曲名比较</h3><span>CUE 全局轨号 / 目标碟内轨位</span></div>
    <p className="product-local-note">明确选择每个版本的目标碟后才比较位置；不推断 CUE 碟号、不确认音频关系。标题一致但时长不同或未知的曲目仍保留；时长及采样对应以随后服务端审核为准。</p>
    <div className="product-local-scroll product-local-tracks"><table className="product-local-compare"><thead><tr><th scope="col">CUE 轨号</th><th scope="col">原始曲目</th>{values.map((v,i)=><th key={v.value.id} scope="col"><span className="product-local-column-name">{v.value.date??"未知日期"} · {v.value.country??"未知地区"}</span><select aria-label={"比较 CUE 目标碟 "+v.value.id} disabled={disabled} value={selected[i]?.position??""} onChange={e=>setChosen(v.value.id,Number(e.target.value))}><option value="">选择目标碟</option>{media[i].map(m=><option key={m.position} value={m.position!}>碟 {m.position} · {m["track-count"]??"未知"} 轨</option>)}</select></th>)}</tr></thead>
    <tbody>{rows.filter(r=>!differences||!r.equal).map(r=><tr key={r.n}><th scope="row">{r.n}</th><td>{r.local.length===1?r.local[0].title||"未知":r.local.length?"重复轨号":"无此声明轨号"}<span className="product-local-note">{r.local.length===1?r.local[0].duration??"未知时长":""}</span></td>{r.targets.map((ts,i)=><td key={values[i].value.id} className={r.local.length===1&&ts.length===1&&title(r.local[0].title)&&title(ts[0].title)?title(r.local[0].title)===title(ts[0].title)?"text-emerald-700":"text-amber-800":"text-muted-foreground"}>{!selected[i]?"尚未选择目标碟":ts.length===1?ts[0].title||"未知":ts.length?"重复位置":"未返回此轨位"}{ts.length===1&&<span className="product-local-note">{ts[0].length==null?"未知时长":readableComparisonMS(ts[0].length)}</span>}</td>)}</tr>)}
    {rows.every(r=>differences&&r.equal)&&<tr><td colSpan={2+values.length}>当前未见显示精度下的已知标题或时长差异；可切换全部曲目。</td></tr>}</tbody></table></div>
  </section>;
}

function VersionComparison({ values, current, local, localArtist, localTracks, disabled, choose, remove, product=false, cueProduct=false, cueMedia={}, onCueMedium=()=>{} }: { values: SourceResult<Release>[]; current?: string; local?: Partial<LocalRelease>; localArtist?: string; localTracks?: LocalEvidenceTrack[]; disabled: boolean; choose: (v: SourceResult<Release>) => void; remove: (id: string) => void; product?:boolean; cueProduct?:boolean;cueMedia?:Record<string,number>;onCueMedium?:(id:string,position:number)=>void }) {
  const [differences, setDifferences] = useState(true);
  // 同日版本不能使用相同的操作名称；优先显示已知介质、目录号及地区。
  const editionLabel=(r:Release)=>{
    const date=r.date??"未知日期";
    if(values.filter(v=>(v.value.date??"未知日期")===date).length<2)return r.date??r.id;
    const feature=(v:Release)=>[v.date??"未知日期",v.country,joined(v.media?.map(m=>m.format)),joined(v["label-info"]?.map(x=>x["catalog-number"])),v.barcode,v.disambiguation].filter(Boolean).join(" · ");
    const label=feature(r);
    return values.filter(v=>feature(v.value)===label).length>1?label+" · "+r.id:label;
  };
  const fields: VersionField[] = [
    {label:"标题", read:r=>r.title, local:local?.title},
    {label:"署名", read:r=>r["artist-credit"]?.length ? credits(r) : undefined, local:localArtist},
    {label:"日期", read:r=>r.date ?? undefined, local:local?.release_date ?? undefined},
    {label:"地区", read:r=>r.country ?? undefined},
    {label:"厂牌", read:r=>joined(r["label-info"]?.map(v=>v.label?.name)), local:local?.label ?? undefined},
    {label:"介质", read:r=>joined(r.media?.map(m=>m.format))},
    {label:"目录号", read:r=>joined(r["label-info"]?.map(v=>v["catalog-number"])), local:local?.catalog_number ?? undefined},
    {label:"条码", read:r=>r.barcode ?? undefined},
    {label:"碟数（返回）", read:r=>r.media?.length ? String(r.media.length) : undefined},
    {label:"声明轨数", read:totalTracks},
    {label:"总时长（完整返回时）", read:totalDuration},
    {label:"消歧说明", read:r=>r.disambiguation || undefined},
    ...(cueProduct?[{label:"MusicBrainz Release MBID",read:(r:Release)=>r.id},{label:"Disc ID",read:(_r:Release)=>undefined}]:[]),
  ];
  const rows = fields.map(f => {
    const cells = [f.local, ...values.map(v => f.read(v.value))];
    const known = cells.filter((v): v is string => !!v?.trim());
    const distinct = [...new Set(known)];
    const precision = f.label === "日期" && distinct.length > 1 && distinct.every(a=>distinct.every(b=>a===b || compatibleDate(a,b)));
    const difference = distinct.length > 1 && !precision;
    const state = difference ? "已知差异" : precision ? "精度相容" : cells.some(v=>!v?.trim()) ? "未知或未比较" : "已知一致";
    return {difference, precision, row:[f.label, ...cells.map(v=>v?.trim() ? v : "未知"), state]};
  });
  if(product){
    const visible=rows.filter(r=>!differences||r.difference||r.precision);
    const cellState=(base:string,target:string,field:string)=>base==="未知"||target==="未知"?"text-muted-foreground":base===target?"text-emerald-700":field==="日期"&&compatibleDate(base,target)?"text-muted-foreground":"text-amber-800";
    return <section aria-label="发行版本比较" className="product-local-comparison">
      <div className="product-local-toolbar"><h3>发行版本比较</h3><label><input type="checkbox" checked={differences} onChange={e=>setDifferences(e.target.checked)}/> 仅显示差异</label></div>
      <p className="product-local-note">本地资料与外部版本并列。未知及日期精度相容不代表冲突；选择版本不写入。</p>
      <div className="product-local-scroll product-local-fields"><table className="product-local-compare"><thead><tr><th scope="col">比较项目</th><th scope="col">本地资料</th>{values.map(v=><th scope="col" key={v.value.id}>
        <span className="product-local-column-name">{externalEditionLabel(v.value)}</span>
        <Button type="button" variant={current===v.value.id?"default":"outline"} aria-pressed={current===v.value.id} disabled={disabled} aria-label={"选择此版本 "+editionLabel(v.value)} onClick={()=>choose(v)}>选择此版本</Button>
        <Button type="button" variant="outline" disabled={disabled} aria-label={"移除此版本 "+editionLabel(v.value)} onClick={()=>remove(v.value.id)}>移除</Button>
        <TechnicalEvidence>{v.value.id}</TechnicalEvidence>
      </th>)}</tr></thead><tbody>{visible.length?visible.map(r=><tr key={r.row[0]}><th scope="row">{r.row[0]}</th><td>{r.row[1]}</td>{r.row.slice(2,-1).map((v,i)=><td key={values[i].value.id} className={cellState(r.row[1],v,r.row[0])}>{v}{r.row[0]==="日期"&&compatibleDate(r.row[1],v)&&<span className="product-local-note">精度相容</span>}</td>)}</tr>):<tr><td colSpan={2+values.length}>没有已知字段差异，可切换全部字段核查未知值。</td></tr>}</tbody></table></div>
      <div className="product-external-track-comparison">{cueProduct&&localTracks?<CUEVersionTrackComparison values={values} localTracks={localTracks} differences={differences} disabled={disabled} chosen={cueMedia} setChosen={onCueMedium}/>:<TrackComparison values={values} localTracks={localTracks} differences={differences}/>}</div>
    </section>;
  }
  return <Card title="发行版本比较">
    <p className="text-sm text-muted-foreground">最多保留三个明确查看过的版本；选择仅切换待审核资料，不写入。未知、相容日期精度不代表冲突。</p>
    <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={differences} onChange={e=>setDifferences(e.target.checked)} />仅显示差异</label>
    <div className="overflow-x-auto"><table className="w-full min-w-[640px] text-left text-sm"><thead><tr className="border-b border-border"><th className="p-2">比较项目</th><th className="p-2">本地资料</th>{values.map(v=><th key={v.value.id} className="min-w-36 p-2 align-top"><div className="break-words">{v.value.title}</div><div className="text-xs font-normal">{v.value.date ?? "未知"} · {v.value.country ?? "未知"}</div><TechnicalEvidence>{v.value.id}</TechnicalEvidence><Button type="button" variant={current===v.value.id?"default":"outline"} aria-pressed={current===v.value.id} disabled={disabled} onClick={()=>choose(v)}>选择此版本 {editionLabel(v.value)}</Button><Button type="button" variant="outline" disabled={disabled} onClick={()=>remove(v.value.id)}>移除此版本 {editionLabel(v.value)}</Button></th>)}<th className="p-2">比较状态</th></tr></thead><tbody>{rows.filter(r=>!differences || r.difference || r.precision).map(r=><tr key={r.row[0]} className="border-b border-border">{r.row.map((v,i)=><td key={i} className="p-2 break-words">{v}</td>)}</tr>)}</tbody></table></div>
    {differences && !rows.some(r=>r.difference || r.precision) && <p className="text-sm text-muted-foreground">没有已知字段差异；可切换全部字段核查未知值。</p>}
    <TrackComparison values={values} localTracks={localTracks} differences={differences}/>
  </Card>;
}
function LocalVersionComparison(props: Omit<Parameters<typeof VersionComparison>[0], "local"> & { releaseID: number }) {
  const local = useLoad<LocalRelease>("/releases/" + props.releaseID);
  return <><Status error={local.error} loading={!local.data}/><VersionComparison {...props} local={local.data?.id===props.releaseID ? local.data : undefined}/></>;
}

export function MusicBrainzQuery({ openRelease, selectedReleaseID, selectBinding, cueContext, tagContext, ungroupedContext, controlledQuery }: { openRelease: (id: number) => void; selectedReleaseID: number | null; selectBinding: (mbid: string) => void; controlledQuery?:{value:Query;onChange:(query:Query)=>void;defaults:Query}; tagContext?: { preview: TagPreview; disabled: boolean }; ungroupedContext?:UngroupedMBContext; cueContext?: { title: string; artist: string; preview?: CUEComparisonPreview; revision: number; selectImported: (release: LocalRelease, disc?: LocalDisc) => void; disabled: boolean } }) {
  const status = useLoad<SourceStatus>("/musicbrainz/status");
  const [localQuery, setLocalQuery] = useState<Query>({ title: "", artist: "", catalog: "", barcode: "", offset: 0 });
  const query=controlledQuery?.value??localQuery;
  function setQuery(next:Query|((old:Query)=>Query)){
    if(controlledQuery)controlledQuery.onChange(typeof next==="function"?next(query):next);
    else setLocalQuery(next);
  }
  const [lastQuery, setLastQuery] = useState<Query>();
  const [search, setSearch] = useState<SourceResult<SearchResult>>();
  const [detail, setDetail] = useState<SourceResult<Release>>();
  const [versions, setVersions] = useState<SourceResult<Release>[]>([]);
  const [cueMedia,setCueMedia]=useState<Record<string,number>>({});
  const [searchTask,setSearchTask]=useState(false);
  const [retained, setRetained] = useState<RetainedComparison[]>([]);
  const comparisonToken = cueContext?.preview?.token;
  const latestCUEContext = useRef({cueContext, selectedReleaseID, comparisonToken});
  latestCUEContext.current = {cueContext, selectedReleaseID, comparisonToken};
  const canImport = !ungroupedContext && (!cueContext || (!!comparisonToken && selectedReleaseID === null && !cueContext.disabled));
  const currentRetained = retained.filter(v => v.result.preview_token === comparisonToken);
  useEffect(() => {setRetained([]);}, [comparisonToken]);
  useEffect(() => {if(status.data?.enabled === false) setRetained([]);}, [status.data?.enabled]);
  function retainComparison(value:RetainedComparison) {
    if (!comparisonToken || value.result.preview_token !== comparisonToken || !status.data?.enabled) return;
    setRetained(old => {
      const current = old.filter(v=>v.result.preview_token===comparisonToken);
      const i = current.findIndex(v=>comparisonKey(v.result)===comparisonKey(value.result));
      if(i>=0) return current.map((v,j)=>j===i?value:v);
      return current.length < maxRetainedComparisons ? [...current,value] : current;
    });
  }
  const [preview, setPreview] = useState<ImportPreview>();
  useEffect(() => {setPreview(undefined);setVersions([]);setCueMedia({});}, [comparisonToken, selectedReleaseID]);
  const [pending, setPending] = useState<ImportRequest | null>(()=>ungroupedContext?null:readPendingImport());
  const [receipt, setReceipt] = useState<ImportReceipt>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  async function perform<T>(path: string, body: unknown, done: (value: T) => void) {
    if (controller.current || ungroupedContext?.disabled) return;
    const c = new AbortController();
    controller.current = c; setBusy(true); setError("");
    try {
      const value = await api<T>("/musicbrainz/" + path, "POST", body, c.signal);
      if (!c.signal.aborted) done(value);
    } catch (e) { if (!c.signal.aborted) setError(String(e)); }
    finally { if (controller.current === c) { controller.current = null; setBusy(false); status.reload(); } }
  }
  async function sendImport(payload: ImportRequest) {
    if (controller.current || cueContext?.disabled || tagContext?.disabled || ungroupedContext) return;
    const contextAtSubmit = latestCUEContext.current;
    const raw=JSON.stringify(payload);
    let stored:string|null;
    try{stored=reviewStorage.getItem(importKey);}catch(e){setError(String(e));return;}
    const original=readPendingImport()??pending;
    if((stored!==null&&stored!==raw)||(pending&&stored===null)||(original&&JSON.stringify(original)!==raw)){
      if(original)setPending(original);
      setError("存在不同或无法核实的冻结导入请求，不能覆盖。");return;
    }
    const c = new AbortController();
    controller.current = c; setBusy(true); setError("");
    let sent=false,received=false;
    try {
      if (stored===null) reviewStorage.setItem(importKey,raw);
      setPending(payload);sent=true;
      const value = await api<ImportReceipt>("/musicbrainz/import-confirm", "POST", payload, c.signal);
      received=true;
      if (!importReceiptMatches(payload,value)||reviewStorage.getItem(importKey)!==raw) throw new Error("导入凭据不匹配，保留原请求重试");
      if(c.signal.aborted)return;
      setReceipt(value); setPreview(undefined);
      reviewStorage.removeItem(importKey); setPending(null);
      if (!cueContext) openRelease(value.release.id);
      else {
        const current = latestCUEContext.current;
        // 重放或已改变目标/预览时只显示原回执，不覆盖当前草稿。
        if (!original && !c.signal.aborted && contextAtSubmit.comparisonToken && current.comparisonToken === contextAtSubmit.comparisonToken && current.cueContext?.revision === contextAtSubmit.cueContext?.revision && current.selectedReleaseID === null && !current.cueContext?.disabled) current.cueContext?.selectImported(value.release, uniqueImportedDisc(value));
      }
    } catch (e) {
      // 明确拒绝只发生在未提交该键时；已提交的同键请求先返回历史凭据。
      if (sent && !received && !c.signal.aborted && e instanceof APIError && [400, 403, 409, 413, 415].includes(e.status) && reviewStorage.getItem(importKey)===raw) {
        reviewStorage.removeItem(importKey); setPending(null); setPreview(undefined);
      }
      if (!c.signal.aborted) setError(String(e));
    } finally { if (controller.current === c) { controller.current = null; setBusy(false); status.reload(); } }
  }
  function confirmImport(v: ImportPreview) {
    if (busy || pending || !status.data?.enabled || !canImport || tagContext?.disabled) return;
    if (!window.confirm("确认按已审核资料创建独立新发行版？不自动建立档案归属、收藏或固定音频关联，不覆盖已有人工值。")) return;
    void sendImport({ request_key: crypto.randomUUID(), release_mbid: v.source.id, evidence_key: v.evidence_key });
  }
  // CUE 比较和正式采用分离：仅明确启动采用审核才撤销原正式目标。
  const invalidateComparison=()=>{if(!ungroupedContext?.cuePlan)ungroupedContext?.onInvalidate();};
  function find(q: Query) {
    if(ungroupedContext?.disabled)return;
    invalidateComparison();setSearch(undefined); setDetail(undefined); setLastQuery(undefined); setPreview(undefined);
    void perform<SourceResult<SearchResult>>("search", q, v => { setSearch(v); setLastQuery(q); });
  }
  function change(key: keyof Omit<Query, "offset">, value: string) {
    if(ungroupedContext?.disabled)return;
    invalidateComparison();setQuery(old => ({ ...old, [key]: value }));
    setVersions([]);setCueMedia({});
    setSearch(undefined); setDetail(undefined); setLastQuery(undefined); setPreview(undefined);
  }
  function chooseVersion(v: SourceResult<Release>) {
    if (busy || pending || cueContext?.disabled || tagContext?.disabled || ungroupedContext?.disabled) return;
    invalidateComparison();setPreview(undefined); setDetail(v);
  }
  const comparisonProps = {values:versions,current:detail?.value.id,disabled:busy || !!pending || !!cueContext?.disabled || !!tagContext?.disabled || !!ungroupedContext?.disabled,choose:chooseVersion,remove:(id:string)=>{setVersions(old=>old.filter(v=>v.value.id!==id));setCueMedia(old=>{const next={...old};delete next[id];return next;});}};
  const canPrefill = !!cueContext && [cueContext.title,cueContext.artist].every(v => v.length <= 256) && !!(cueContext.title.trim() || cueContext.artist.trim());
  function prefillCUE() {
    if (!cueContext || !canPrefill || busy || pending) return;
    setQuery({title:cueContext.title,artist:cueContext.artist,catalog:"",barcode:"",offset:0});
    setVersions([]);setCueMedia({});
    setSearch(undefined);setDetail(undefined);setLastQuery(undefined);setPreview(undefined);
  }
  const tagTitle = tagContext ? tagSingle(tagContext.preview,"ALBUM") ?? "" : ungroupedContext?.local.title??"";
  const tagArtist = tagContext ? tagSingle(tagContext.preview,"ALBUMARTIST") ?? "" : ungroupedContext?.localArtist??"";
  const tagCatalog = tagContext ? tagSingle(tagContext.preview,"CATALOGNUMBER") ?? "" : ungroupedContext?.local.catalog_number??"";
  const tagDefaults=controlledQuery?.defaults??{title:tagTitle,artist:tagArtist,catalog:tagCatalog,barcode:"",offset:0};
  const canPrefillTags = !!(tagContext||ungroupedContext) && [tagDefaults.title,tagDefaults.artist,tagDefaults.catalog,tagDefaults.barcode].every(v=>v.length<=256) && !!(tagDefaults.title.trim() || tagDefaults.artist.trim() || tagDefaults.catalog.trim() || tagDefaults.barcode.trim());
  function prefillTags() {
    if (!canPrefillTags || busy || pending || tagContext?.disabled || ungroupedContext?.disabled) return;
    invalidateComparison();
    setQuery(tagDefaults);
    setSearch(undefined);setDetail(undefined);setLastQuery(undefined);setPreview(undefined);setVersions([]);setCueMedia({});
  }
  // 导入产品按任务呈现：查询及挑选候选与并列审核是两个互斥工作区。
  // 比较时保留已获取资料，不重新查询；只有主动返回查询才展示辅助入口。
  const comparing=!!ungroupedContext&&versions.length>=2&&!searchTask;
  function reviewExternal(){
    if(!ungroupedContext||!detail||busy||ungroupedContext.disabled)return;

        const context=ungroupedContext;context.onInvalidate();const id=detail.value.id;
        if(context.cuePlan){
          const plan=context.cuePlan;
          const suggested=cueMedia[id];
          void perform<UngroupedCUEMBPreview>("ungrouped-cue-preview",{release_mbid:id,...plan},v=>{if(v.import.source.id!==id||v.import.fetched_at!==detail.fetched_at||v.plan_token!==plan.token){setError("外部详情或本地采样已变化，请重新审核");return;}context.onReview(v,v.comparisons.filter(m=>m.medium_position===suggested).length===1?suggested:undefined);});
        }else{
          void perform<UngroupedMBPreview>("ungrouped-preview",{release_mbid:id,sources:context.sources},v=>{if(v.import.source.id!==id||v.import.fetched_at!==detail.fetched_at){setError("外部详情已变化，请重新查询");return;}context.onReview(v);});
        }
      
  }
  return <Card className={ungroupedContext?"product-external-review":undefined} title={cueContext||ungroupedContext?.cuePlan ? "MusicBrainz CUE 外部候选比较" : (tagContext||ungroupedContext) ? "MusicBrainz 普通分轨外部候选比较" : "MusicBrainz 外部文字查询"}>
    {comparing?<div className="flex flex-wrap items-center justify-between gap-2"><p className="text-sm text-muted-foreground">已取得 {versions.length} 个版本；比较和切换不联网、不写入。</p><Button type="button" variant="outline" disabled={busy} onClick={()=>setSearchTask(true)}>返回查询与选择版本</Button></div>:<>
    {ungroupedContext&&versions.length>=2&&<Button type="button" variant="outline" disabled={busy} onClick={()=>setSearchTask(false)}>返回已选版本比较（{versions.length}）</Button>}
    <p className="text-sm text-muted-foreground">本地发行优先。MusicBrainz 默认可用，仅明确查询或查看外部详情时联网；无自动搜索、无封面下载。{cueContext ? "比较本身只读；固定预览后可明确进入新发行采用审核，或将候选交给所选本地发行的身份审核。只有明确操作才查询或提交；不自动建档或关联。" : ungroupedContext?"比较与采用审核均不写入；最终集中确认后登记。":"仅明确确认后导入新发行资料。"}请只填写可公开的专辑/艺术家/目录号/条码。</p>

    {status.data && (ungroupedContext?<p className="product-local-note">当前：{status.data.enabled?"可用":"暂不可用"}。<Button type="button" variant="outline" disabled={busy} onClick={status.reload}>刷新外部状态</Button></p>:<p>当前：{status.data.enabled ? "可用" : "暂不可用"}；临时缓存 {status.data.cache_entries} 项 / {status.data.cache_bytes} B。<Button type="button" variant="outline" disabled={busy} onClick={status.reload}>刷新外部状态</Button></p>)}
    {status.data?.enabled && <>
      <Button type="button" variant="outline" disabled={busy || !!pending} onClick={() => { invalidateComparison();setSearch(undefined); setDetail(undefined); setLastQuery(undefined); setPreview(undefined); setRetained([]); setVersions([]);setCueMedia({}); setError(""); }}>清除当前查询结果</Button>
      {cueContext && <Button type="button" variant="outline" disabled={busy || !!pending || !canPrefill} onClick={prefillCUE}>填入 CUE 外部查询条件（不发送）</Button>}
      {(tagContext||ungroupedContext) && <><p className="text-sm">只使用当前已审核的单值原始标签；多值或未知保持空白。外部采用不等于确认档案归属或固定音源。</p><Button type="button" variant="outline" disabled={busy || !!pending || tagContext?.disabled || ungroupedContext?.disabled || !canPrefillTags} onClick={prefillTags}>填入原始标签查询条件（不发送）</Button></>}
      <form className="my-3 grid gap-2 sm:grid-cols-2" onSubmit={e => { e.preventDefault(); if(!ungroupedContext?.disabled)find({ ...query, offset: 0 }); }}>
        <Field label="外部专辑标题"><Input maxLength={256} value={query.title} disabled={busy} onChange={e => change("title", e.target.value)} /></Field>
        <Field label="外部艺术家"><Input maxLength={256} value={query.artist} disabled={busy} onChange={e => change("artist", e.target.value)} /></Field>
        <Field label="外部目录号"><Input maxLength={256} value={query.catalog} disabled={busy} onChange={e => change("catalog", e.target.value)} /></Field>
        <Field label="外部条码"><Input maxLength={256} value={query.barcode} disabled={busy} onChange={e => change("barcode", e.target.value)} /></Field>
        <Button type="submit" disabled={busy || !!pending || ungroupedContext?.disabled || ![query.title, query.artist, query.catalog, query.barcode].some(v => v.trim())}>搜索 MusicBrainz</Button>
      </form>
    </>}
    </>}
    <Status error={status.error || error} loading={!status.data || busy} />
    {comparing&&status.data&&!status.data.enabled&&<p role="alert">外部资料暂不可用。返回查询核查状态，不会自动发送请求。</p>}
    {busy && !pending && <Button type="button" variant="outline" onClick={() => controller.current?.abort()}>取消当前请求</Button>}
    {pending && <div className="space-y-2 border border-border p-3"><p>已冻结导入请求：{pending.request_key}。若响应丢失，仅重试同一请求；已确认凭据可离线重放。</p><Button disabled={busy || cueContext?.disabled || tagContext?.disabled} onClick={() => void sendImport(pending)}>重试同一导入请求</Button></div>}
    {receipt && <div><p role="status">已导入发行版 #{receipt.release.id}，凭据 {receipt.request_key}；未建立收藏或音频关联。</p>{cueContext && <Button variant="outline" disabled={busy || cueContext.disabled} onClick={() => cueContext.selectImported(receipt.release, uniqueImportedDisc(receipt))}>选择已导入发行版作为 CUE 目标</Button>}</div>}
    {!comparing && status.data?.enabled && search && <>
      <p className="text-sm">来源 MusicBrainz · {search.cached ? "临时缓存" : "查询结果"} · {search.fetched_at} · 返回 {search.value.releases.length} 项；来源报告总数 {search.value.count}，不保证全球全集。</p>
      {!search.value.releases.length && <p>来源返回空结果，不表示发行版不存在。</p>}
      <Table headers={["发行版", "艺术家", "日期/地区", "目录号", "来源 ID", "操作"]} rows={search.value.releases.map(r => [r.title, credits(r), (r.date ?? "未知") + " / " + (r.country ?? "未知"), r["label-info"]?.map(v => v["catalog-number"] ?? "未知").join(" / ") || "未知", <TechnicalEvidence>{r.id}</TechnicalEvidence>, <Button type="button" variant="outline" disabled={busy || !!pending} onClick={() => { invalidateComparison();setDetail(undefined); setPreview(undefined); void perform<SourceResult<Release>>("lookup", { id: r.id }, v=>{if(v.value.id!==r.id){setError("外部详情身份不匹配");return;}setDetail(v);}); }}>查看外部详情：{r.title}</Button>])} />
      <div className="flex gap-2"><Button type="button" variant="outline" disabled={busy || !lastQuery || lastQuery.offset < 20} onClick={() => lastQuery && find({ ...lastQuery, offset: Math.max(0, lastQuery.offset - 20) })}>外部上一页</Button><Button type="button" variant="outline" disabled={busy || !lastQuery || search.value.releases.length < 20 || search.value.offset + search.value.releases.length >= search.value.count || search.value.offset >= 1000} onClick={() => lastQuery && find({ ...lastQuery, offset: lastQuery.offset + search.value.releases.length })}>外部下一页</Button></div>
    </>}
    {status.data?.enabled && cueContext?.preview && currentRetained.length > 0 && <RetainedCUEComparisons values={currentRetained} remove={key=>setRetained(old=>old.filter(v=>comparisonKey(v.result)!==key))} clear={()=>setRetained([])}/>}
    {status.data?.enabled && versions.length >= 2 && <div hidden={!!ungroupedContext&&!comparing}>{(selectedReleaseID !== null ? <LocalVersionComparison key={selectedReleaseID} {...comparisonProps} releaseID={selectedReleaseID} /> : <VersionComparison {...comparisonProps} product={!!ungroupedContext} cueProduct={!!ungroupedContext?.cuePlan} cueMedia={cueMedia} onCueMedium={(id,position)=>setCueMedia(old=>({...old,[id]:position}))} {...(ungroupedContext ? {local:ungroupedContext.local,localArtist:ungroupedContext.localArtist,localTracks:ungroupedContext.localTracks} : tagContext ? tagEvidence(tagContext.preview) : {local:{title:cueContext?.title},localArtist:cueContext?.artist})} />)}</div>}
    {comparing&&status.data?.enabled&&detail&&versions.some(v=>v.value.id===detail.value.id)&&<div aria-label="当前外部发行目标" className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3"><div><p className="font-medium">当前待审核版本：{detail.value.title}</p><p className="product-local-note">{[detail.value.date,detail.value.country,joined(detail.value.media?.map(m=>m.format)),joined(detail.value["label-info"]?.map(x=>x["catalog-number"]))].filter(Boolean).join(" · ")||"版本资料未知"}</p></div><Button disabled={busy||ungroupedContext?.disabled} onClick={reviewExternal}>审核此外部发行及对应</Button></div>}
    {!comparing && status.data?.enabled && detail && <div className="mt-4 space-y-2 border-t border-border pt-3">
      <h3 className="font-medium">外部发行详情：{detail.value.title}</h3>
      <Button type="button" variant="outline" disabled={busy || !!pending || !!cueContext?.disabled || versions.some(v=>v.value.id===detail.value.id) || versions.length>=3} onClick={()=>{setVersions(old=>old.length<3 && !old.some(v=>v.value.id===detail.value.id) ? [...old,detail] : old);if(ungroupedContext)setSearchTask(false);}}>加入版本比较（{versions.length}/3）</Button>
      {ungroupedContext?<details className="product-external-details"><summary>查看完整外部资料及原始轨位</summary>      <p className="text-sm">来源 MusicBrainz · {detail.cached ? "临时缓存" : "查询结果"} · {detail.fetched_at} · 仅证据，未采用</p>
      <Table headers={["字段", "来源值"]} rows={[["发行 MBID", <TechnicalEvidence>{detail.value.id}</TechnicalEvidence>], ["发行组", detail.value["release-group"] ? <div>{detail.value["release-group"].title}<TechnicalEvidence>{detail.value["release-group"].id}</TechnicalEvidence></div> : "未知"], ["艺术家", credits(detail.value)], ["日期/地区", (detail.value.date ?? "未知") + " / " + (detail.value.country ?? "未知")], ["条码", detail.value.barcode ?? "未知"], ["厂牌/目录号", detail.value["label-info"]?.map(v => (v.label?.name ?? "未知") + " / " + (v["catalog-number"] ?? "未知")).join("；") || "未知"]]} />
      <p className="text-sm">仅展示返回的结构，缺失或部分数据不证明缺轨、完整性或本地持有。</p>
      {(detail.value.media ?? []).map((m, i) => <div key={i}><h4 className="font-medium">碟 {m.position ?? "未知"} · {m.format ?? "未知"} · 返回 {(m.tracks ?? []).length} / {m["track-count"] ?? "未知"}</h4><Table headers={["位置/原始轨号", "标题", "外部声明时长", "身份标识"]} rows={(m.tracks ?? []).map(t => [(t.position ?? "未知") + " / " + (t.number ?? "未知"), t.title ?? "未知", t.length == null ? "未知" : readableComparisonMS(t.length), <TechnicalEvidence><div>Track MBID：{t.id}</div><div>Recording MBID：{t.recording?.id ?? "未知"}</div>{t.length != null && <div>原始时长：{t.length} ms</div>}</TechnicalEvidence>])} /></div>)}
</details>:<>      <p className="text-sm">来源 MusicBrainz · {detail.cached ? "临时缓存" : "查询结果"} · {detail.fetched_at} · 仅证据，未采用</p>
      <Table headers={["字段", "来源值"]} rows={[["发行 MBID", <TechnicalEvidence>{detail.value.id}</TechnicalEvidence>], ["发行组", detail.value["release-group"] ? <div>{detail.value["release-group"].title}<TechnicalEvidence>{detail.value["release-group"].id}</TechnicalEvidence></div> : "未知"], ["艺术家", credits(detail.value)], ["日期/地区", (detail.value.date ?? "未知") + " / " + (detail.value.country ?? "未知")], ["条码", detail.value.barcode ?? "未知"], ["厂牌/目录号", detail.value["label-info"]?.map(v => (v.label?.name ?? "未知") + " / " + (v["catalog-number"] ?? "未知")).join("；") || "未知"]]} />
      <p className="text-sm">仅展示返回的结构，缺失或部分数据不证明缺轨、完整性或本地持有。</p>
      {(detail.value.media ?? []).map((m, i) => <div key={i}><h4 className="font-medium">碟 {m.position ?? "未知"} · {m.format ?? "未知"} · 返回 {(m.tracks ?? []).length} / {m["track-count"] ?? "未知"}</h4><Table headers={["位置/原始轨号", "标题", "外部声明时长", "身份标识"]} rows={(m.tracks ?? []).map(t => [(t.position ?? "未知") + " / " + (t.number ?? "未知"), t.title ?? "未知", t.length == null ? "未知" : readableComparisonMS(t.length), <TechnicalEvidence><div>Track MBID：{t.id}</div><div>Recording MBID：{t.recording?.id ?? "未知"}</div>{t.length != null && <div>原始时长：{t.length} ms</div>}</TechnicalEvidence>])} /></div>)}
</>}
      {cueContext?.preview && <CUETrackComparison key={cueContext.preview.token + ":" + detail.value.id + ":" + detail.fetched_at} plan={cueContext.preview} detail={detail} disabled={busy || !!pending} retained={currentRetained} retain={retainComparison}/>}
      {selectedReleaseID !== null && <Button type="button" variant="outline" disabled={busy || !!pending || cueContext?.disabled} onClick={() => selectBinding(detail.value.id)}>将此 MBID 送入本地发行 #{selectedReleaseID} 身份审核</Button>}
      {ungroupedContext && <Button type="button" variant="outline" disabled={busy||ungroupedContext.disabled} onClick={reviewExternal}>审核此外部发行及对应</Button>}
      {canImport && <Button type="button" variant="outline" disabled={busy || !!pending} onClick={() => { setPreview(undefined); void perform<ImportPreview>("import-preview", { id: detail.value.id }, v => { if (v.source.id !== detail.value.id) { setError("来源预览不匹配"); return; } setPreview(v); }); }}>{cueContext ? "进入新发行资料采用审核" : "预览新发行资料导入"}</Button>}
      {canImport && preview && <div className="space-y-2 border border-border p-3">
        <h4 className="font-medium">待审核的新发行资料</h4>
        <p>仅采用可表达的字段；以下未采用字段仍作为来源证据保留。已有同类型 MBID 且名称一致才复用；冲突拒绝。</p>
        <Table headers={["本地字段", "采用值"]} rows={[["标题", preview.release.title], ["日期", preview.release.release_date ?? "未知"], ["厂牌", preview.release.label ?? "未知"], ["目录号", preview.release.catalog_number ?? "未知"]]} />
        {preview.warnings.map((v, i) => <p key={i} className="text-sm">{v}</p>)}
        <p className="break-all text-sm">证据 {preview.evidence_key}；获取 {preview.fetched_at}</p>
        <p>以下为确认时服务端来源证据，含署名、发行组、碟轨与录音；并非全部字段都会被采用。</p>
        <details><summary>完整白名单外部证据</summary><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(preview.source, null, 2)}</pre></details>
        <Button disabled={busy || !!pending || tagContext?.disabled} onClick={() => confirmImport(preview)}>确认导入新发行版</Button>
      </div>}
    </div>}
  </Card>;
}

function CUETrackComparison({plan, detail, disabled, retained, retain}: {plan:CUEComparisonPreview; detail:SourceResult<Release>; disabled:boolean; retained:RetainedComparison[]; retain:(v:RetainedComparison)=>void}) {
  const [medium, setMedium] = useState("");
  const [result,setResult] = useState<CUEComparison>();
  const [error,setError] = useState("");
  const [busy,setBusy] = useState(false);
  const controller=useRef<AbortController|null>(null);
  useEffect(()=>()=>controller.current?.abort(),[]);
  const media = (detail.value.media ?? []).filter(m => m.position !== null && Number.isSafeInteger(m.position) && m.position > 0 && (detail.value.media ?? []).filter(v=>v.position===m.position).length===1);
  async function compare() {
    if (disabled || controller.current || !media.some(m=>m.position===Number(medium))) return;
    const c=new AbortController();controller.current=c;setBusy(true);setError("");setResult(undefined);
    try {
      const out=await api<CUEComparison>("/musicbrainz/cue-track-comparison","POST",{preview:plan.request,token:plan.token,release_mbid:detail.value.id,medium_position:Number(medium)},c.signal);
      if (out.preview_token!==plan.token || out.release.external_id!==detail.value.id || out.release.namespace!=="musicbrainz" || out.release.object_type!=="release" || out.medium_position!==Number(medium) || out.fetched_at!==detail.fetched_at) throw new Error("比较证据已变化，请重新明确查询和审核");
      if (!c.signal.aborted) setResult(out);
    } catch(e) {if (!c.signal.aborted) setError(String(e));}
    finally {if (controller.current===c) {controller.current=null;setBusy(false);}}
  }
  return <div className="space-y-2 border rounded-md p-2"><h4 className="font-medium">CUE 与外部碟轨证据</h4><p>仅比较固定采样与已缓存的外部资料；不联网、不建立身份或关联。时长近似不代表录音相同。</p>
    <Field label="比较外部碟"><select aria-label="比较外部碟" value={medium} disabled={busy || disabled} onChange={e=>{setMedium(e.target.value);setResult(undefined);setError("");}}><option value="">明确选择碟</option>{media.map(m=><option key={m.position} value={m.position!}>碟 {m.position}</option>)}</select></Field>
    <Button disabled={disabled || busy || !medium} onClick={()=>void compare()}>比较 CUE 与所选外部碟</Button>{busy && <Button variant="outline" onClick={()=>controller.current?.abort()}>取消碟轨比较</Button>}<Status error={error} loading={busy}/>
    {result && <div role="status"><p>{comparisonState[result.structure_state] ?? result.structure_state}；不证明发行身份或收藏完整性。</p><CUEComparisonRows result={result}/><Button type="button" variant="outline" disabled={disabled || busy || (retained.length>=maxRetainedComparisons && !retained.some(v=>comparisonKey(v.result)===comparisonKey(result)))} onClick={()=>retain({title:detail.value.title,edition:(detail.value.date ?? "未知日期")+" / "+(detail.value.country ?? "未知地区")+" / "+(detail.value["label-info"]?.map(v=>v["catalog-number"] ?? "未知").join(" / ") || "未知目录号"),result})}>加入或更新候选对照</Button></div>}
  </div>;
}

function readableComparisonMS(ms:number) {
  if (!Number.isSafeInteger(ms) || ms<0) return "未知";
  const minutes=Math.floor(ms/60000), seconds=Math.floor(ms/1000)%60;
  return minutes+":"+String(seconds).padStart(2,"0")+"."+String(ms%1000).padStart(3,"0");
}
function CUEComparisonRows({result}:{result:CUEComparison}) {
  return <Table headers={["CUE 轨","外部原始位置","标题（原始 / 外部）","本地采样 / 外部时长","位置","标题","时长"]} rows={result.rows.map(v=>[v.cue_number ?? "未知",v.raw_position || (v.external_row ? "返回行 "+v.external_row : "未知"),(v.cue_title || "未知")+" / "+(v.external_title || "未知"),(v.samples && v.rate ? v.samples+" / "+v.rate+" Hz" : "未知")+" / "+(v.external_duration_ms===undefined ? "未知" : readableComparisonMS(v.external_duration_ms)+" ("+v.external_duration_ms+" ms)"),comparisonState[v.position_state] ?? v.position_state,comparisonState[v.title_state] ?? v.title_state,comparisonState[v.duration_state] ?? v.duration_state])}/>;
}
function comparisonEvidence(v:CUEComparison) {
  let positions=0,titles=0,durations=0,conflicts=0,unknown=0;
  for(const row of v.rows) {
    if(row.position_state==="position_equal") positions++;
    else if(["position_absent","cue_position_absent"].includes(row.position_state)) conflicts++;
    else unknown++;
    if(row.title_state==="equal") titles++;
    else if(row.title_state==="different") conflicts++;
    else unknown++;
    if(["equal_at_reported_precision","within_source_precision"].includes(row.duration_state)) durations++;
    else if(row.duration_state==="different") conflicts++;
    else unknown++;
  }
  return {positions,titles,durations,conflicts,unknown};
}
function RetainedCUEComparisons({values:retained,remove,clear}:{values:RetainedComparison[];remove:(key:string)=>void;clear:()=>void}) {
  const values = retained.map(v=>({...v,evidence:comparisonEvidence(v.result)})).sort((a,b)=>
    b.evidence.positions-a.evidence.positions || b.evidence.titles-a.evidence.titles ||
    b.evidence.durations-a.evidence.durations || a.evidence.conflicts-b.evidence.conflicts ||
    a.evidence.unknown-b.evidence.unknown ||
    (comparisonKey(a.result)<comparisonKey(b.result)?-1:comparisonKey(a.result)>comparisonKey(b.result)?1:0));
  const local = values.map(v=>v.result.rows.filter(row=>row.cue_number!==undefined));
  const aligned = local[0].length>0 && local.every(rows=>rows.length===local[0].length && rows.every((row,i)=>row.cue_number===local[0][i].cue_number && row.samples===local[0][i].samples && row.rate===local[0][i].rate));
  return <Card title="已保留外部候选对照">
    <p>已保留 {values.length}/{maxRetainedComparisons} 项；仅当前固定 CUE 预览的临时比较证据。仅按已有证据排序：位置一致数、标题一致数、时长一致数降序，再按差异数、未知数升序；同分按来源键稳定排序。未知不算差异，排序不代表发行身份、录音相同或资料采用。不自动查询或选择。</p>
    <Button type="button" variant="outline" onClick={clear}>清除候选对照</Button>
    <Table headers={["发行与碟","版本特征","返回结构","一致证据 / 差异 / 未知","获取时间","操作"]} rows={values.map(v=>[v.title+" · 碟 "+v.result.medium_position,v.edition,comparisonState[v.result.structure_state] ?? v.result.structure_state,`位置 ${v.evidence.positions} / 标题 ${v.evidence.titles} / 时长 ${v.evidence.durations}；差异 ${v.evidence.conflicts}；未知 ${v.evidence.unknown}`,v.result.fetched_at,<Button type="button" variant="outline" onClick={()=>remove(comparisonKey(v.result))}>移除候选 {v.title} · 碟 {v.result.medium_position}</Button>])}/>
    {aligned ? <Table headers={["CUE 原轨",...values.map(v=>v.title+" · 碟 "+v.result.medium_position)]} rows={local[0].map((row,i)=>[String(row.cue_number),...local.map(rows=>{const v=rows[i];return <div className="space-y-1"><p>{v.external_title || "未知标题"} · {v.raw_position || "未知位置"}</p><p>{v.external_duration_ms===undefined ? "未知时长" : readableComparisonMS(v.external_duration_ms)+" ("+v.external_duration_ms+" ms)"}</p><p>{comparisonState[v.position_state] ?? v.position_state} / {comparisonState[v.title_state] ?? v.title_state} / {comparisonState[v.duration_state] ?? v.duration_state}</p></div>})])}/> : <p>本地比较行不完全对应，保留各自原始比较行，不强制对齐。</p>}
    {values.map(v=><details key={comparisonKey(v.result)}><summary>完整比较证据：{v.title} · 碟 {v.result.medium_position}</summary><p className="break-all">发行 MBID：{v.result.release.external_id}；固定预览：{v.result.preview_token}</p><CUEComparisonRows result={v.result}/></details>)}
  </Card>;
}
