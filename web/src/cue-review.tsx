import {recheckReceiptMatches,type Evidence} from "./independent-evidence-review";
import { reviewStorage } from "./recovery-storage";
import { assertReplacementClear } from "./fixed-source-pending";
import { revokeRegisteredRebind } from "./cue-partial-review";
import { useId, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { Disc, FileEntry, Member, MemberEvidence, Release, Track } from "./api";
import { memberEvidenceCells, memberEvidenceHeaders } from "./member-evidence";
import { Field, Paged, Status, Table } from "./common";
import { ArchiveReviewNavigation, Button, Card, Input } from "./ui";
import { MusicBrainzQuery, MusicBrainzImportHistory } from "./musicbrainz-query";
import { MusicBrainzBindingPanel } from "./musicbrainz-binding";
import { NamedPicker } from "./named-picker";

export type Binding = { member_id: number; location_id: number; version_id: number };
type Selected = { binding: Binding; path: string; storageID: number; format?:string };
type OriginalField = { key: string; value: string; raw: string; line: number };
export type Inspection = { request: { archive_id: number; cue: Binding; encoding?: string }; decoded_encoding: string; cue_path: string; cue_sha256: string; rebind_required?:number[]; document: { fields: OriginalField[]; tracks: { number: number; raw_number: string; kind: string; fields: OriginalField[]; file?:number; indexes?:{number:number;file:number;time:string;frames:number;line:number}[]; gaps?:{kind:string;time:string;frames:number;line:number}[] }[]; issues: { code: string; raw: string; line: number }[] }; files: { reference: string; state: string; candidates: { binding: Binding; path: string; format: string; parse_state: string; match: string; state: string }[] }[] };
type SourceCandidate = Inspection["files"][number]["candidates"][number];
export type Request = { archive_id: number; target_disc_id: number; cue: Binding; audio: Binding; additional_audio?: Binding[]; mode: number; encoding: string; show_short_htoa: boolean; excluded_audio?:number[]; expected_cue_sha256?:string; rebound_files?:number[] };
export type Span = { Source: number; Start: number; End: number };
export type PreviewTrack = { number: number; spans: Span[]; samples: number; confirmable: boolean; reason?: string };
export type Target = { release: Release; disc: Disc; tracks: { track: Track; active_links: number }[] };
export type Preview = { request: Request; target?: Target; decoded_encoding: string; cue_path: string; audio_path: string; cue_sha256: string; frame_evidence_sha256: string; additional_evidence?: { path: string; frame_evidence_sha256: string }[]; source_formats?:string[]; rate: number; bits: number; tracks: PreviewTrack[]; hidden: Span[] | null; token: string };
export type Mapping = { number: number; track_id: number; manual_correspondence?:boolean };
export type RegistrationTrack = { number: number; state: string; existing: Target["tracks"]; draft?: Track };
export type CUEInitialSelection = { track_number: number; field: string; lines: number[]; values?: string[] };
export type CUEInitialField = CUEInitialSelection & { value: string };
const initialKey = (v: CUEInitialSelection) => v.track_number + ":" + v.field;
const initialLabel = (v: CUEInitialSelection) => (v.track_number ? "曲目 " + v.track_number + " " : "发行") + (v.field === "release_date" ? "日期" : v.field === "comment" ? "备注" : v.field === "genres" ? "流派" : "标题");
export type CUEPerformerCandidate = { track_number: number; value: string; lines: number[] };
type CUEArtistDraft = { key: number; name: string };
type CUEPerformerSelection = CUEPerformerCandidate & { artist_id: number; new_artist?: CUEArtistDraft };
const performerLabel = (v: CUEPerformerCandidate) => v.track_number ? "曲目 " + v.track_number + " 署名" : "发行署名";
type RegistrationProposal = { preview: Preview; document: Inspection["document"]; draft_release?: Release; draft_disc?: Disc; tracks: RegistrationTrack[]; initial_fields: CUEInitialField[]; initial_credits: CUEPerformerCandidate[] };
export type RegistrationInput = { new_release?: Release; new_disc?: Disc; additions: Track[]; adopted_fields?: CUEInitialSelection[]; adopted_credits?: CUEPerformerSelection[] };
export type Reviewed = { request_key: string; preview: Request; token: string; coverage: string; mappings: Mapping[]; unassociated?:number[]; registration?: RegistrationInput; expected_archive_link_id?: number; expected_release_id?: number; recheck?:Evidence };
export type Receipt = { request_key: string; archive_release_link_id: number; preview: Preview; registration?: { created_release: boolean; target: Target; added_track_ids: number[]; document: Inspection["document"]; initial_adoptions?: (CUEInitialField & {target_id: number})[]; initial_credits?: (CUEPerformerSelection & {target_id: number})[] }; unassociated?:number[]; mappings: (Mapping & { track_asset_link_id: number; additional_track_asset_link_ids?: number[] })[]; coverage: string; confirmed_at: string; release_track_count?: number; recheck_evidence_id?:number; rechecked_evidence?:Evidence };
export const cueEncodings = ["UTF-8", "UTF-16LE", "UTF-16BE", "UTF-32LE", "UTF-32BE", "GB18030", "GBK", "Big5", "Shift_JIS", "EUC-JP", "EUC-KR", "Windows-1251", "Windows-1252"];
export const cueStorageKey = (id: number) => "discavium:cue-confirm:" + id;
const key = cueStorageKey;
export function readCUEPending(id: number): Reviewed | null {
  try { const raw = reviewStorage.getItem(key(id)); return raw ? JSON.parse(raw) as Reviewed : null; } catch { return null; }
}
const validID = (id: number) => Number.isSafeInteger(id) && id > 0;
const bindingEqual = (a: Binding, b: Binding) => a.member_id === b.member_id && a.location_id === b.location_id && a.version_id === b.version_id;
const bindingsEqual = (a: Binding[] = [], b: Binding[] = []) => a.length === b.length && a.every((v,i) => bindingEqual(v,b[i]));
export const requestEqual = (a: Request, b: Request) => a.archive_id === b.archive_id && (a.target_disc_id ?? 0) === (b.target_disc_id ?? 0) && bindingEqual(a.cue, b.cue) && bindingEqual(a.audio, b.audio) && bindingsEqual(a.additional_audio, b.additional_audio) && a.mode === b.mode && (a.encoding ?? "") === (b.encoding ?? "") && a.show_short_htoa === b.show_short_htoa && JSON.stringify(a.excluded_audio??[])===JSON.stringify(b.excluded_audio??[]) && (a.expected_cue_sha256??"")===(b.expected_cue_sha256??"") && JSON.stringify(a.rebound_files??[])===JSON.stringify(b.rebound_files??[]);
const dir = (name: string) => name.slice(0, name.lastIndexOf("/") + 1);
const eligible = (v: FileEntry) => v.observation_state === "observed_unverified" && validID(v.location_id) && validID(v.version_id);
const sourceState = (s: string) => ({ exact: "精确候选", candidate: "可选择候选", ambiguous: "多个候选，需审核", name_mismatch: "名称不完全相同，不能绑定", missing: "未找到授权来源", unsupported: "格式或声明不支持", unavailable: "登记版本不可用或冲突", unsafe_or_outside_directory: "不安全或超出同目录范围" } as Record<string,string>)[s] ?? "未知状态（" + s + "）";
const issueText = (s: string) => ({ unsafe_file_reference: "不安全的 FILE 引用", unsupported_file_declaration: "不支持的 FILE 声明", unsupported_track_type: "不支持的 TRACK 类型", unsupported_postgap: "不支持 POSTGAP", invalid_index_time_or_number: "INDEX 时间或编号无效", missing_index_01: "缺少 INDEX 01", duplicate_file_reference: "重复 FILE 引用", incomplete_document: "资料结构不完整" } as Record<string,string>)[s] ?? "其他声明异常（" + s + "）";
export const registrationState = (s: string) => ({new:"可新建",missing:"可补齐",existing:"已有曲目",occupied:"已有音频关系，不覆盖",ambiguous:"轨号重复，需人工核查",unknown_existing_number:"既有曲目编号未知，不能推断缺失",unsupported:"当前采样区间不可确认"} as Record<string,string>)[s] ?? "未知状态（" + s + "）";
export const receiptTarget = (v: Receipt) => v.registration?.target ?? v.preview.target;
export function receiptMatches(value: Receipt, payload: Reviewed) {
  const target = receiptTarget(value);
  if(!recheckReceiptMatches(payload.recheck,value.rechecked_evidence,value.mappings?.[0]?.track_asset_link_id))return false;
  if (value.request_key !== payload.request_key || value.preview.token !== payload.token || !requestEqual(value.preview.request,payload.preview) || value.coverage !== payload.coverage || !validID(value.archive_release_link_id) || !target || !validID(target.release.id) || !validID(target.disc.id) || target.disc.release_id !== target.release.id) return false;
  if (payload.expected_archive_link_id !== undefined && (target.release.id !== payload.expected_release_id || (payload.expected_archive_link_id !== 0 && value.archive_release_link_id !== payload.expected_archive_link_id))) return false;
  if(JSON.stringify(value.unassociated??[])!==JSON.stringify(payload.unassociated??[]))return false;
  if(payload.preview.excluded_audio?.length){
    const excluded=new Set(payload.preview.excluded_audio), evidence=[value.preview.frame_evidence_sha256,...(value.preview.additional_evidence??[]).map(v=>v.frame_evidence_sha256)];
    if(value.preview.cue_sha256!==payload.preview.expected_cue_sha256||evidence.length!==1+(payload.preview.additional_audio??[]).length||evidence.some((v,i)=>excluded.has(i)?v!=="":!(/^[0-9a-f]{64}$/.test(v))))return false;
    const selected=value.mappings??[], omitted=new Set(payload.unassociated??[]), ordinary=value.preview.tracks.filter(t=>t.number>0);
    if(!selected.length||new Set(ordinary.map(t=>t.number)).size!==ordinary.length||omitted.size!==(payload.unassociated??[]).length||selected.length+omitted.size!==ordinary.length||ordinary.some(t=>{const mapped=selected.filter(m=>m.number===t.number);return mapped.length>1||((mapped.length===1)===omitted.has(t.number))||mapped.length===1&&(!t.confirmable||t.spans.some(sp=>excluded.has(sp.Source)));}))return false;
  }
  const reg = payload.registration, result = value.registration;
  if (!!reg !== !!result || (payload.preview.target_disc_id > 0 && target.disc.id !== payload.preview.target_disc_id)) return false;
  const expected = [...payload.mappings];
  if (reg && result) {
    if (result.created_release !== !!reg.new_release || result.added_track_ids.length !== reg.additions.length || new Set(result.added_track_ids).size !== result.added_track_ids.length) return false;
    if (reg.new_release && (target.release.title !== reg.new_release.title || target.release.release_date !== reg.new_release.release_date || target.disc.number !== reg.new_disc?.number)) return false;
    for (const [i,a] of reg.additions.entries()) {
      const id = result.added_track_ids[i], track = target.tracks.find(v => v.track.id === id)?.track;
      if (!validID(id) || !track || track.disc_id !== target.disc.id || track.number !== a.number || track.raw_number !== a.raw_number || track.title !== a.title || a.number == null) return false;
      expected.push({number:a.number,track_id:id});
    }
    const actual = result.initial_adoptions ?? [], adopted = reg.adopted_fields ?? [];
    if (actual.length !== adopted.length || actual.some((v,i) => {
      const q = adopted[i];
      const draft = reg.additions.find(t => t.number === q.track_number);
      const id = q.track_number ? target.tracks.find(t => t.track.number === q.track_number)?.track.id : target.release.id;
      const sourceValue = q.field === "genres" ? "" : q.field === "comment" ? q.values?.[0] : q.track_number ? draft?.title : q.field === "release_date" ? reg.new_release?.release_date : reg.new_release?.title;
      return initialKey(v) !== initialKey(q) || v.lines.length !== q.lines.length || v.lines.some((line,j) => line !== q.lines[j]) || v.target_id !== id || v.value !== sourceValue || JSON.stringify(v.values ?? []) !== JSON.stringify(q.values ?? []);
    })) return false;
    const actualCredits = result.initial_credits ?? [], chosenCredits = reg.adopted_credits ?? [];
    const draftIDs = new Map<number,number>();
    const existingIDs = new Set(chosenCredits.filter(v=>!v.new_artist).map(v=>v.artist_id));
    if (actualCredits.length !== chosenCredits.length || actualCredits.some((v,i) => {
      const q = chosenCredits[i];
      const id = q.track_number ? target.tracks.find(t => t.track.number === q.track_number)?.track.id : target.release.id;
      if (q.new_artist) {
        if (!v.new_artist || v.new_artist.key !== q.new_artist.key || v.new_artist.name !== q.new_artist.name || !validID(v.artist_id) || existingIDs.has(v.artist_id)) return true;
        const previous = draftIDs.get(q.new_artist.key);
        if (previous !== undefined && previous !== v.artist_id) return true;
        if (previous === undefined && [...draftIDs.values()].includes(v.artist_id)) return true;
        draftIDs.set(q.new_artist.key,v.artist_id);
      } else if (v.new_artist || v.artist_id !== q.artist_id) return true;
      return v.track_number !== q.track_number || v.value !== q.value || v.target_id !== id || v.lines.length !== q.lines.length || v.lines.some((line,j) => line !== q.lines[j]);
    })) return false;
  }
  return (value.mappings??[]).length === expected.length && (value.mappings??[]).every((v,i) => v.number === expected[i].number && v.track_id === expected[i].track_id && !!v.manual_correspondence === !!expected[i].manual_correspondence && validID(v.track_asset_link_id) && (v.additional_track_asset_link_ids ?? []).every(validID));
}
// 仅控制原始资料展示，重复 REM 与行号仍完整保留，不影响草案或确认。
const isREM = (field: OriginalField) => field.key === "REM" || field.key.startsWith("REM ");
// 不继承专辑署名或猜测标题；重复原始声明分行保留，不表示已经采用。
function originalFieldValues(fields: OriginalField[], key: string) {
  const values = fields.filter(v => v.key === key);
  return values.length ? <div>{values.map((v,i) => <div key={v.line + ":" + i}>{v.value || "（空声明）"}</div>)}</div> : "—";
}
// 强匹配仅是当前预览上的单轨建议，不证明音频或 Recording 身份。
export function strongMappings(p: Pick<Preview,"target"|"rate"|"tracks">, document: Inspection["document"] | undefined, sourcesUnique: boolean): Record<number, number> {
  const target = p.target;
  // REM 语法异常不参与采样或标题证据；未知异常及结构性异常保持全局阻断。
  if (!target || !document || !sourcesUnique || document.issues.some(v => v.code !== "invalid_rem") || p.rate <= 0) return {};
  const out: Record<number, number> = {};
  for (const track of p.tracks) {
    if (!track.confirmable || track.number <= 0 || track.samples <= 0 || p.tracks.filter(v => v.number === track.number).length !== 1) continue;
    const raw = document.tracks.filter(v => v.number === track.number && v.kind.toUpperCase() === "AUDIO");
    const candidates = target.tracks.filter(v => v.track.number === track.number);
    if (raw.length !== 1 || candidates.length !== 1 || candidates[0].active_links !== 0) continue;
    const titles = raw[0].fields.filter(v => v.key === "TITLE");
    const title = titles.length === 1 ? titles[0].value.trim().normalize("NFC") : "";
    if (!title || title !== (candidates[0].track.title ?? "").trim().normalize("NFC")) continue;
    out[track.number] = candidates[0].track.id;
  }
  return out;
}
const range = (span: Span, paths: string[]) => (span.Source === -1 ? "声明静音" : paths[span.Source] ?? "未知来源") + " [" + span.Start + ", " + span.End + ")";

// 仅展示按实际采样计算的时长；精确采样数与范围仍保留，不参与匹配或确认。
export function sampleDuration(samples: number, rate: number) {
  const ms = Math.round(samples / rate * 1000);
  if (!Number.isSafeInteger(ms) || ms < 0 || rate <= 0) return "未知";
  const seconds = Math.floor(ms / 1000);
  const fraction = String(ms % 1000).padStart(3, "0");
  const hh = Math.floor(seconds / 3600);
  const mm = Math.floor(seconds / 60) % 60;
  const ss = String(seconds % 60).padStart(2, "0");
  return (hh > 0 ? hh + ":" + String(mm).padStart(2, "0") : String(mm)) + ":" + ss + "." + fraction;
}

export type DetailCUEReview = {release:Release;coverage?:string;replacement?:boolean;onReturn:(preview:Preview,mappings:Mapping[],coverage:string)=>void};
export function CUEReview({ archiveID, openRelease, detail }: { archiveID: number; openRelease: (id: number) => void; detail?:DetailCUEReview }) {
  const reviewPrefix = useId();
  const [member, setMember] = useState<Member>();
  const [cue, setCUE] = useState<Selected>();
  const [audio, setAudio] = useState<Selected[]>([]);
  const [release, setRelease] = useState<Release|undefined>(detail?.release);
  const [externalReview,setExternalReview] = useState<{releaseID:number; mbid:string; cueSHA:string}>();
  const [releaseTitle, setReleaseTitle] = useState("");
  const [releaseArtist, setReleaseArtist] = useState("");
  const [releaseSearch, setReleaseSearch] = useState("");
  const [disc, setDisc] = useState<Disc>();
  const [encoding, setEncoding] = useState("");
  const [mode, setMode] = useState(0);
  const [short, setShort] = useState(false);
  const [inspection, setInspection] = useState<Inspection>();
  const [rebound,setRebound]=useState<Record<number,Binding>>({});
  const [preview, setPreview] = useState<Preview>();
  const [proposal, setProposal] = useState<RegistrationProposal>();
  const [draftTitle, setDraftTitle] = useState("");
  const [draftDate, setDraftDate] = useState("");
  const [initialSelected, setInitialSelected] = useState<Record<string, boolean>>({});
  const [performerArtists, setPerformerArtists] = useState<Record<number, string>>({});
  const [performerDraftKeys, setPerformerDraftKeys] = useState<Record<number, number>>({});
  const [performerDraftNames, setPerformerDraftNames] = useState<Record<number, string>>({});
  const [draftDiscNumber, setDraftDiscNumber] = useState("");
  const [additions, setAdditions] = useState<Record<number, boolean>>({});
  const [draftTrackTitles, setDraftTrackTitles] = useState<Record<number, string>>({});
  const [mappings, setMappings] = useState<Record<number, number>>({});
  const [strong, setStrong] = useState<Record<number, number>>({});
  const [mappingFilter, setMappingFilter] = useState("all");
  const [coverage, setCoverage] = useState(detail?.coverage ?? "");
  const [ack, setAck] = useState(false);
  const [pending, setPending] = useState(() => readCUEPending(archiveID));
  const [receipt, setReceipt] = useState<Receipt>();
  const [attribution, setAttribution] = useState<{ id: number; releaseID: number; title: string; coverage: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inFlight = useRef(false);
  const reviewRevision = useRef(0);
  function invalidate() { reviewRevision.current++; setPreview(undefined); setProposal(undefined); setAdditions({}); setDraftTitle(""); setDraftDate(""); setInitialSelected({}); setPerformerArtists({}); setPerformerDraftKeys({}); setPerformerDraftNames({}); setDraftDiscNumber(""); setDraftTrackTitles({}); setMappings({}); setStrong({}); setMappingFilter("all"); setCoverage(detail?.coverage ?? ""); setAck(false); setError(""); }
  function choose(v: FileEntry, kind: "cue" | "audio") {
    if (inFlight.current || !member || member.ended_at || member.original_file_id !== v.original_file_id || !eligible(v)) return;
    const s = { path: v.relative_path, storageID: v.storage_id, format:v.format, binding: { member_id: member.id, location_id: v.location_id, version_id: v.version_id } };
    if (kind === "cue") { setCUE(s); setInspection(undefined); setRebound({}); invalidate(); } else addAudio(s);
  }
  function addAudio(s: Selected) {
    setRebound(old=>revokeRegisteredRebind(old,s.binding.member_id));
    setAudio(old => {
      const i = old.findIndex(v => v.binding.member_id === s.binding.member_id);
      if (i >= 0) return old.map((v,j) => j === i ? s : v);
      return old.length < 99 ? [...old,s] : old;
    });
    invalidate();
  }
  function orderReboundAudio(items:Selected[],p:Inspection){
    if(!p.rebind_required?.length)return items;
    const index=(a:Selected)=>{const i=p.files.findIndex(f=>f.candidates.some(v=>v.match==="exact"&&bindingEqual(v.binding,a.binding)));return i<0?Number.MAX_SAFE_INTEGER:i;};
    return [...items].sort((a,b)=>index(a)-index(b));
  }
  function chooseCandidate(v: SourceCandidate,index:number) {
    if (inFlight.current || !cue || !inspection || v.match !== "exact" || v.state !== "candidate") return;
    if(inspection.rebind_required?.includes(index)){
      setAudio(old=>orderReboundAudio([...old.filter(a=>!inspection.files[index].candidates.some(c=>bindingEqual(c.binding,a.binding))),{binding:v.binding,path:v.path,storageID:cue.storageID,format:v.format}],inspection));
      setRebound(old=>({...revokeRegisteredRebind(old,v.binding.member_id),[index]:v.binding}));invalidate();
    }else if(inspection.rebind_required?.length){
      setRebound(old=>revokeRegisteredRebind(old,v.binding.member_id));
      setAudio(old=>orderReboundAudio([...old.filter(a=>a.binding.member_id!==v.binding.member_id),{binding:v.binding,path:v.path,storageID:cue.storageID,format:v.format}],inspection));invalidate();
    }else addAudio({ binding: v.binding, path: v.path, storageID: cue.storageID });
  }
  async function inspect() {
    if (inFlight.current || pending || !cue) return;
    const request = { archive_id: archiveID, cue: cue.binding, encoding };
    invalidate(); setInspection(undefined); inFlight.current = true; setBusy(true);
    try {
      const p = await api<Inspection>("/archives/" + archiveID + "/cue-inspect", "POST", request);
      if (p.request.archive_id !== archiveID || !bindingEqual(p.request.cue, cue.binding) || (p.request.encoding ?? "") !== encoding || p.cue_path !== cue.path || !/^[0-9a-f]{64}$/.test(p.cue_sha256)) throw new Error("资料身份不匹配，请重新读取");
      if(p.rebind_required?.some((n,i)=>!Number.isSafeInteger(n)||n<0||n>=p.files.length||(i>0&&n<=p.rebind_required![i-1])))throw Error("待重绑 FILE 范围无效");
      setInspection(p);setRebound({});
      // 仅在明确读取资料成功后一次性预填；普通渲染与用户移除不会自动选回。
      const unique = p.files.filter((f,i) => !p.rebind_required?.includes(i) && f.state === "exact" && f.candidates.length === 1).map(f => f.candidates[0]).filter(v => v.match === "exact" && v.state === "candidate" && dir(v.path) === dir(cue.path) && !audio.some(a => a.binding.member_id === v.binding.member_id));
      const combined = [cue.binding, ...audio.map(a => a.binding), ...unique.map(v => v.binding)];
      if (unique.length > 0 && audio.length + unique.length <= 99 && ["member_id","location_id","version_id"].every(k => new Set(combined.map(v => v[k as keyof Binding])).size === combined.length)) {
        setAudio(orderReboundAudio([...audio, ...unique.map(v => ({binding:v.binding,path:v.path,storageID:cue.storageID,format:v.format}))],p));
      }
    } catch (e) { setError(String(e)); }
    finally { inFlight.current = false; setBusy(false); }
  }
  function originalValue(key: string) {
    const values = [...new Set(inspection?.document.fields.filter(v => v.key === key).map(v => v.value).filter(Boolean) ?? [])];
    return values.length === 1 ? values[0] : "";
  }
  function queryReleases(clear = false) {
    if (inFlight.current) return;
    const values = new URLSearchParams();
    if (clear) { setReleaseTitle(""); setReleaseArtist(""); }
    else {
      if (releaseTitle.trim()) values.set("title",releaseTitle.trim());
      if (releaseArtist.trim()) values.set("artist",releaseArtist.trim());
    }
    setReleaseSearch(values.toString()); setRelease(undefined); setDisc(undefined); invalidate();
  }
  const requiredRebind=inspection?.rebind_required??[];
  const rebindSatisfied=!requiredRebind.length||audio.length===inspection!.files.length&&requiredRebind.every(i=>!!rebound[i]&&!!audio[i]&&bindingEqual(rebound[i],audio[i].binding)&&inspection!.files[i].candidates.some(v=>v.match==="exact"&&v.state==="candidate"&&bindingEqual(v.binding,audio[i].binding)));
  const compatible = rebindSatisfied && !!cue && audio.length > 0 && audio.every(v => cue.storageID === v.storageID && dir(cue.path) === dir(v.path)) && [ "member_id", "location_id", "version_id" ].every(k => {
    const ids = [cue,...audio].map(v => v.binding[k as keyof Binding]);
    return new Set(ids).size === ids.length;
  });
  const uniqueCandidates = inspection?.files.filter((f,i) => !requiredRebind.includes(i) && f.state === "exact" && f.candidates.length === 1).map(f => f.candidates[0]).filter(v => v.match === "exact" && v.state === "candidate" && !audio.some(a => a.binding.member_id === v.binding.member_id)) ?? [];
  const canSelectUnique = !!cue && uniqueCandidates.length > 0 && audio.length + uniqueCandidates.length <= 99 && [ "member_id", "location_id", "version_id" ].every(k => { const ids = [...(cue ? [cue.binding] : []),...audio.map(a => a.binding),...uniqueCandidates.map(v => v.binding)].map(v => v[k as keyof Binding]); return ids.length === new Set(ids).size; });
  const matchedReferences = inspection?.files.filter(f => f.candidates.some(v => v.match === "exact" && v.state === "candidate" && audio.some(a => bindingEqual(a.binding,v.binding)))).length;
  const unmatchedReferences = inspection?.files.filter(f => !f.candidates.some(v => v.match === "exact" && v.state === "candidate")).length;
  const ambiguousReferences = inspection?.files.filter(f => f.state === "ambiguous").length;
  const paths = preview ? [preview.audio_path,...(preview.additional_evidence ?? []).map(v => v.path)] : [];
  async function load(registration = false) {
    if (inFlight.current || pending || !cue || !audio.length || !compatible || (disc && !release) || (detail && (registration || !disc || release?.id !== detail.release.id || disc.release_id !== detail.release.id))) return;
    const request: Request = { archive_id: archiveID, target_disc_id: disc?.id ?? 0, cue: cue.binding, audio: audio[0].binding, ...(audio.length > 1 ? { additional_audio: audio.slice(1).map(v => v.binding) } : {}), mode, encoding: inspection?.decoded_encoding ?? encoding, show_short_htoa: short, ...(requiredRebind.length?{rebound_files:requiredRebind}:{}) };
    invalidate(); inFlight.current = true; setBusy(true);
    try {
      const plan = registration ? await api<RegistrationProposal>("/archives/" + archiveID + "/cue-registration-preview", "POST", request) : undefined;
      const p = plan?.preview ?? await api<Preview>("/archives/" + archiveID + "/cue-preview", "POST", request);
      if (!requestEqual(p.request, request) || (disc ? p.target?.disc.id !== disc.id || p.target?.release.id !== release?.id : !!p.target) || (inspection && (p.cue_sha256 !== inspection.cue_sha256 || p.decoded_encoding !== inspection.decoded_encoding)) || p.audio_path !== audio[0].path || (p.additional_evidence ?? []).length !== audio.length - 1 || (p.additional_evidence ?? []).some((v,i) => v.path !== audio[i+1].path || !/^[0-9a-f]{64}$/.test(v.frame_evidence_sha256)) || !/^[0-9a-f]{64}$/.test(p.token)) throw new Error("预览身份不匹配，请重新审核");
      setPreview(p);
      const sourceUnique = !!inspection && inspection.files.length === audio.length && inspection.files.every(f => f.state === "exact" && f.candidates.length === 1 && audio.some(a => bindingEqual(a.binding, f.candidates[0].binding)));
      const suggestions = detail?.replacement ? {} : strongMappings(p, inspection?.document, sourceUnique);
      setStrong(suggestions); setMappings(detail ? {} : suggestions);
      if (plan) {
        setProposal(plan); setDraftTitle(plan.draft_release?.title ?? "");
        setDraftTrackTitles(Object.fromEntries(plan.tracks.filter(v => !!v.draft).map(v => [v.number,v.draft?.title ?? ""])));
      }
    } catch (e) { setError(String(e)); }
    finally { inFlight.current = false; setBusy(false); }
  }
  async function send(payload: Reviewed) {
    if (detail || inFlight.current || receipt) return;
    // 持久化未决请求为准；不能用新的草稿或异步回调覆盖。
    const existing = readCUEPending(archiveID) ?? pending;
    if (existing && JSON.stringify(existing) !== JSON.stringify(payload)) {
      setPending(existing); setError("存在未决 CUE 请求，请查看并重试原请求"); return;
    }
    inFlight.current = true; setBusy(true); setError("");
    const retry = existing !== null;
    let received = false;
    try {
      if (!retry) { assertReplacementClear(archiveID,payload.expected_release_id??preview?.target?.release.id); reviewStorage.setItem(key(archiveID), JSON.stringify(payload)); }
      setPending(payload);
      const value = await api<Receipt>("/archives/" + archiveID + "/cue-confirm", "POST", payload);
      received = true;
      if (!receiptMatches(value,payload)) throw new Error("确认凭据不匹配，请保留同一请求重试");
      setReceipt(value); reviewStorage.removeItem(key(archiveID)); setPending(null); setPreview(undefined);setInspection(undefined);setRebound({});
    } catch (e) {
      // 首次明确拒绝才解冻；网络、超时、服务端异常或重试结果未知时保留原请求。
      if (!retry && !received && e instanceof APIError && [400,403,404,409,413,415,422].includes(e.status)) {
        reviewStorage.removeItem(key(archiveID)); setPending(null); invalidate();
      }
      setError(String(e));
    } finally { inFlight.current = false; setBusy(false); }
  }
  const choices = (t: PreviewTrack) => t.number===0&&detail?.replacement ? [] : preview?.target?.tracks.filter(v => (detail ? v.track.number !== null : v.track.number === t.number) && (detail?.replacement ? v.active_links>0 : v.active_links===0)) ?? [];
  const selected = preview?.tracks.filter(t => t.confirmable && mappings[t.number] && choices(t).some(v => v.track.id === mappings[t.number])).map(t => ({ number: t.number, track_id: mappings[t.number], ...(detail && choices(t).find(v=>v.track.id===mappings[t.number])?.track.number!==t.number ? {manual_correspondence:true} : {}) })) ?? [];
  const chosenDrafts = proposal?.tracks.filter(v => additions[v.number] && v.draft && (v.state === "new" || v.state === "missing")).map(v => ({...v.draft!,title:(initialSelected[v.number + ":title"] ? draftTrackTitles[v.number] : draftTrackTitles[v.number]?.trim()) || null})) ?? [];
  const newDraft = !!proposal && !preview?.target;
  const eligibleDrafts = proposal?.tracks.filter(v => v.draft && (v.state === "new" || v.state === "missing")) ?? [];
  function chooseAdditions(numbers: number[], checked: boolean) {
    if (busy || inFlight.current) return;
    const updates = Object.fromEntries(numbers.map(n => [n,checked]));
    setAdditions(old => ({...old,...updates}));
    if (!checked) {
      setInitialSelected(old => Object.fromEntries(Object.entries(old).filter(([key]) => !numbers.includes(Number(key.split(":")[0])))));
      setPerformerArtists(old => ({...old,...Object.fromEntries(numbers.map(n => [n,""]))}));
      setPerformerDraftKeys(old => ({...old,...Object.fromEntries(numbers.map(n => [n,0]))}));
    }
    setAck(false);
  }
  const numberOK = !draftDiscNumber || (/^[1-9][0-9]*$/.test(draftDiscNumber) && Number.isSafeInteger(Number(draftDiscNumber)));
  const selectedInitial = (proposal?.initial_fields ?? []).filter(v => initialSelected[initialKey(v)] && (!v.track_number ? newDraft : !!additions[v.track_number]));
  const activePerformers = (proposal?.initial_credits ?? []).filter(v => !v.track_number ? newDraft : !!additions[v.track_number]);
  const activeDraftKeys = [...new Set(activePerformers.map(v=>performerDraftKeys[v.track_number] || 0).filter(Boolean))];
  const performerDraftsValid = activeDraftKeys.every(key => !!performerDraftNames[key]?.trim() && new TextEncoder().encode(performerDraftNames[key].trim()).length <= 4096);
  const selectedPerformers: CUEPerformerSelection[] = activePerformers.flatMap<CUEPerformerSelection>(v => {
    const key = performerDraftKeys[v.track_number] || 0;
    if (key) return [{...v,artist_id:0,new_artist:{key,name:(performerDraftNames[key] ?? "").trim()}}];
    const id = Number(performerArtists[v.track_number]);
    return validID(id) ? [{...v,artist_id:id}] : [];
  });
  function chooseInitial(v: CUEInitialField, checked: boolean) {
    setInitialSelected(old => ({...old,[initialKey(v)]:checked}));
    if (checked && v.field !== "comment" && v.field !== "genres") {
      if (v.track_number) setDraftTrackTitles(old => ({...old,[v.track_number]:v.value}));
      else if (v.field === "release_date") setDraftDate(v.value);
      else setDraftTitle(v.value);
    }
    setAck(false);
  }
  const dateOK = !draftDate.trim() || /^\d{4}(-\d{2}(-\d{2})?)?$/.test(draftDate.trim());
  const canRegister = !!proposal && !!preview && chosenDrafts.length > 0 && performerDraftsValid && (!newDraft || (!release && !!draftTitle.trim() && dateOK && numberOK));
  function confirmRegistration() {
    if (detail || !canRegister || !preview || !proposal || !ack || !coverage || inFlight.current || pending || new Set(selected.map(v => v.track_id)).size !== selected.length) return;
    const registration: RegistrationInput = {additions:chosenDrafts, ...(selectedInitial.length ? {adopted_fields:selectedInitial.map(({track_number,field,lines,values}) => ({track_number,field,lines,...(values ? {values} : {})}))} : {}), ...(selectedPerformers.length ? {adopted_credits:selectedPerformers} : {})};
    if (newDraft) {
      if (!proposal.draft_release || !proposal.draft_disc) return;
      registration.new_release = {...proposal.draft_release,title:initialSelected["0:title"] ? draftTitle : draftTitle.trim(),release_date:draftDate.trim() || null,catalog_number:null};
      registration.new_disc = {...proposal.draft_disc,number:draftDiscNumber ? Number(draftDiscNumber) : null,raw_number:draftDiscNumber || null};
    }
    if (!window.confirm((newDraft ? "新建发行版及碟片" : "补齐已有碟片") + "，新增 " + chosenDrafts.length + " 首、关联已有 " + selected.length + " 首？所有变更同一事务确认，不修改原件或已有资料。")) return;
    void send({request_key:crypto.randomUUID(),preview:preview.request,token:preview.token,coverage,mappings:selected,registration});
  }
  // 仅复用现有明确人工归属接口；不把已占用曲目重新映射，也不建立第二套确认任务。
  async function confirmAttribution() {
    const target = preview?.target;
    if (detail || !target || proposal || !coverage || selected.length || !target.tracks.some(v => v.active_links > 0) || pending || receipt || inFlight.current) return;
    const range = coverage;
    if (!window.confirm("仅确认当前档案归属于「" + target.release.title + "」？不会固定或替换任何音源，也不声明实际持有。")) return;
    inFlight.current = true; setBusy(true); setError("");
    try {
      assertReplacementClear(archiveID,target.release.id);
      const v = await api<{ id: number }>("/releases/" + target.release.id + "/archive-links", "POST", { archive_id: archiveID, coverage: range });
      if (!validID(v.id)) throw new Error("归属响应无效");
      setAttribution({ id: v.id, releaseID: target.release.id, title: target.release.title, coverage: range });
      invalidate();
    } catch (e) {
      setError(String(e) + "。请在目标发行版核查当前归属；不要据此改变已固定音源。");
    } finally { inFlight.current = false; setBusy(false); }
  }
  function confirm() {
    if (!preview?.target || !ack || !coverage || inFlight.current || pending || new Set(selected.map(v => v.track_id)).size !== selected.length) return;
    if (detail) {
      if (preview.target.release.id !== detail.release.id) return;
      detail.onReturn(preview,selected,coverage);
      return;
    }
    if (!selected.length) return;
    if (!window.confirm("确认所选 " + selected.length + " 首 CUE 固定采样关系？不修改发行资料或原件。")) return;
    void send({ request_key: crypto.randomUUID(), preview: preview.request, token: preview.token, coverage, mappings: selected });
  }
  if (attribution) return <Card title="CUE 档案归属确认成功"><p role="status">已确认档案归属 #{attribution.id}：{attribution.title}；固定关系 0 条。</p><p className="text-sm">既有活动音源保持不变；本次仅确认人工归属，不表示完整原抓或当前持有。</p><div className="mt-2 flex flex-wrap gap-2"><Button onClick={() => openRelease(attribution.releaseID)}>查看 CUE 目标发行版</Button><Button variant="outline" onClick={() => setAttribution(undefined)}>继续审核其他 CUE</Button></div></Card>;
  if (receipt) return <Card title="CUE 分轨确认成功"><p role="status">已确认 {receipt.mappings.length} 首 CUE 分轨；档案归属 #{receipt.archive_release_link_id}。</p><p className="text-sm break-all">历史凭据：{receipt.request_key}；实际编码：{receipt.preview.decoded_encoding}。历史凭据不代表关系仍活动。</p><Table headers={["CUE 轨号", "目标曲目", "音频关系"]} rows={receipt.mappings.map(v => [v.number, v.track_id, [v.track_asset_link_id, ...(v.additional_track_asset_link_ids ?? [])].join("；")])}/><div className="mt-2 flex gap-2"><Button onClick={() => openRelease(receiptTarget(receipt)!.release.id)}>查看 CUE 目标发行版</Button><Button variant="outline" onClick={() => { setReceipt(undefined); invalidate(); }}>继续审核其他 CUE</Button></div></Card>;
  if (pending) return <Card title="已冻结 CUE 确认请求"><p className="break-all">请求键：{pending.request_key}；碟 #{pending.preview.target_disc_id}；已有 {pending.mappings.length} 首，新增 {pending.registration?.additions.length ?? 0} 首。</p><p className="text-sm">结果未知时只重试同一请求。当前标签页刷新后仍可恢复；不重新生成请求键。归属：{({unknown:"未确认",partial:"部分归属",whole:"整版全部归属"} as Record<string,string>)[pending.coverage] ?? pending.coverage}。</p><details><summary>查看原冻结请求</summary><pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all text-xs">{JSON.stringify(pending,null,2)}</pre></details>{!detail&&<Button disabled={busy} onClick={() => void send(pending)}>重试同一 CUE 请求</Button>}<Status error={error} loading={busy}/></Card>;
  return <Card title="CUE 整轨分轨审核">
    <div className="space-y-3">
      <ArchiveReviewNavigation prefix={reviewPrefix}/>
      <section id={reviewPrefix+"-basic"} tabIndex={-1} aria-label="CUE 基本资料" className="scroll-mt-3 space-y-2 rounded-md border border-border p-3">
      <h3 className="font-medium">CUE 审核摘要</h3>
      <p className="text-sm">档案 #{archiveID} · {cue ? cue.path : "未选 CUE"} · 已选音频 {audio.length} 个 · {inspection ? "已读取原始资料" : "待读取原始资料"} · {preview ? "已有采样预览" : "待预览采样"}。</p>
      <p className="text-sm text-muted-foreground">先选择 CUE 读取原始资料，再审核同一授权目录内的音频候选。无需预建发行版即可预览实际采样区间；正式关联仍需明确选择目标。FILE 按精确文件名匹配；每首可确认一个或多个有限物理区间及声明静音；复合关系须整组解除。确认第 01 轨后，归前轨策略下的实际 HTOA 按阈值独立输出 00 轨，不增加正式曲目；纯静音只展示证据。不会自动采用标签、创建曲目或认定整版完整；建档须显式审核。</p>
      </section>
      <section id={reviewPrefix+"-members"} tabIndex={-1} aria-label="CUE 档案成员" className="scroll-mt-3 space-y-3">
      <h3 className="font-medium">固定来源与原始资料</h3>
      <Paged<MemberEvidence> path={"/archives/" + archiveID + "/member-evidence"} id={v => v.id} headers={[...memberEvidenceHeaders, "选择"]} cells={v => [...memberEvidenceCells(v),<Button variant="outline" disabled={busy || !!v.ended_at} onClick={() => setMember(v)}>审核 CUE 来源成员 #{v.id}</Button>]}/>
      {member && <Paged<FileEntry> key={member.id} path={"/files?original_file_id=" + member.original_file_id} id={v => v.location_id} headers={["路径","格式 / 观察状态","字节","技术标识","选择"]} cells={v => [v.relative_path,(v.format || "其他") + " / " + v.observation_state,v.size,<details><summary>位置及版本</summary><span>{v.location_id} / {v.version_id}</span></details>,<Button variant="outline" disabled={busy || !eligible(v) || v.original_file_id !== member.original_file_id || !(v.relative_path.toLowerCase().endsWith(".cue") || (["flac","wav","ape"].includes(v.format) && v.parse_state === "metadata_parsed"))} onClick={() => choose(v,v.relative_path.toLowerCase().endsWith(".cue") ? "cue" : "audio")}>选择 CUE 固定来源 #{v.location_id}</Button>]}/>}
      <Table headers={["来源","路径","操作"]} rows={[["CUE",cue?.path ?? "未选",null],...audio.map((v,i) => [(v.format?.toUpperCase()??"音频")+" "+(i+1),v.path,<Button variant="outline" aria-label={"移除 "+(v.format?.toUpperCase()??"音频")+" 来源 #" + v.binding.location_id} disabled={busy} onClick={() => {setAudio(old => old.filter(x => x.binding.member_id !== v.binding.member_id));setRebound(old=>revokeRegisteredRebind(old,v.binding.member_id));invalidate();}}>移除 {v.path}</Button>])]}/>
      {(cue || audio.length > 0) && <details><summary className="cursor-pointer text-sm">固定来源技术标识</summary><Table headers={["路径","成员 / 位置 / 版本"]} rows={[...(cue ? [[cue.path,Object.values(cue.binding).join(" / ")]] : []),...audio.map(v => [v.path,Object.values(v.binding).join(" / ")])]}/></details>}
      <p role="status" className="text-sm">已选 {audio.length} 个 {audio.length>0&&audio.every(v=>v.format==="flac")?"FLAC":"音频"} 来源。{inspection ? " CUE 声明 " + inspection.files.length + " 个 FILE；已绑定候选 " + matchedReferences + "；待绑定 " + (inspection.files.length - (matchedReferences ?? 0)) + "；无可用精确候选 " + unmatchedReferences + "；歧义引用 " + ambiguousReferences + "（可与待绑定重叠）。" : " FILE 引用及匹配数量：未知（尚未读取 CUE）。"}</p>
      <p className="text-sm text-muted-foreground">最多允许选择 99 个音频来源（技术上限，不是实际文件数或曲目数）。支持 FLAC、WAV 和 APE；实际格式依据登记的容器解析。登记候选不证明当前文件可读或采样有效。</p>
      <Button variant="outline" disabled={busy || !cue} onClick={() => void inspect()}>读取 CUE 原始资料</Button>
      {inspection && <div className="space-y-2 border border-border rounded-md p-3">
        <p role="status">已读取 CUE 原始资料：{inspection.decoded_encoding}；{inspection.document.tracks.length} 首曲目；{inspection.files.length} 个 FILE 引用。尚未验证实际采样范围。</p>
        <Table headers={["专辑资料","原始值"]} rows={inspection.document.fields.filter(v => !isREM(v)).map(v => [v.key,v.value])}/>
        <Table headers={["曲目","类型","原始标题","原始署名","其他原始声明"]} rows={inspection.document.tracks.map(v => [v.raw_number,v.kind,originalFieldValues(v.fields,"TITLE"),originalFieldValues(v.fields,"PERFORMER"),v.fields.filter(f => !isREM(f) && f.key !== "TITLE" && f.key !== "PERFORMER").map(f => f.key + "：" + f.value).join("；") || "—"])}/>
        {[...inspection.document.fields, ...inspection.document.tracks.flatMap(t => t.fields)].some(isREM) && <details key={inspection.cue_sha256}><summary className="cursor-pointer text-sm">其他 REM 原始资料</summary><Table headers={["归属","行号","原始字段","原始值"]} rows={[...inspection.document.fields.filter(isREM).map(v => ["专辑",v.line,v.key,v.value]), ...inspection.document.tracks.flatMap(t => t.fields.filter(isREM).map(v => ["曲目 " + t.raw_number,v.line,v.key,v.value]))]}/></details>}
        <Button variant="outline" disabled={busy || !canSelectUnique} onClick={() => { if (inFlight.current || !cue || !canSelectUnique) return; setAudio(old => orderReboundAudio([...old,...uniqueCandidates.map(v => ({binding:v.binding,path:v.path,storageID:cue.storageID,format:v.format}))],inspection!)); invalidate(); }}>选择全部唯一精确候选（{uniqueCandidates.length}）</Button>
        {inspection.files.map((f,i) => <div key={i} className="border-t border-border pt-2"><p>{f.reference} · {sourceState(f.state)}{requiredRebind.includes(i)&&<strong> · {rebound[i]&&audio.some(a=>bindingEqual(a.binding,rebound[i]))?"已明确重新绑定，待实际采样核验":"继承待核查状态，须明确重新绑定"}</strong>}</p>
          <Table headers={["登记路径","匹配","格式 / 状态","选择"]} rows={f.candidates.map(v => [v.path,v.match === "exact" ? "精确" : "弱候选",(v.format || "未知格式") + " / " + sourceState(v.state),<Button variant="outline" aria-label={"选择候选来源 #" + v.binding.location_id} disabled={busy || v.match !== "exact" || v.state !== "candidate" || (audio.length >= 99&&!audio.some(a => bindingEqual(a.binding,v.binding))) || (!requiredRebind.includes(i)&&audio.some(a => bindingEqual(a.binding,v.binding)))} onClick={() => chooseCandidate(v,i)}>选择 {v.path}</Button>])}/>
        </div>)}
        {inspection.document.issues.length > 0 && <Table headers={["行号","异常或支持边界"]} rows={inspection.document.issues.map(v => [v.line,issueText(v.code)])}/>}
        <details><summary className="cursor-pointer text-sm">原始资料技术证据</summary><p className="break-all text-sm">CUE SHA-256：{inspection.cue_sha256}</p><Table headers={["行号","原始指令"]} rows={[...inspection.document.fields,...inspection.document.tracks.flatMap(t => t.fields)].map(v => [v.line,v.raw])}/></details>
      </div>}
      <div className="flex flex-wrap gap-3">
        <Field label="CUE 编码"><select aria-label="CUE 编码" className="rounded-md border border-border p-2" value={encoding} disabled={busy} onChange={e => {setEncoding(e.target.value);setInspection(undefined);setRebound({});invalidate();}}><option value="">自动（歧义时明确选择）</option>{cueEncodings.map(e => <option key={e}>{e}</option>)}</select></Field>
        <Field label="CUE 间隙策略"><select aria-label="CUE 间隙策略" className="rounded-md border border-border p-2" value={mode} disabled={busy} onChange={e => {setMode(Number(e.target.value));invalidate();}}><option value={0}>追加到前一轨（默认）</option><option value={1}>附加到后一轨</option><option value={2}>排除间隙</option></select></Field>
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={short} disabled={busy} onChange={e => {setShort(e.target.checked);invalidate();}}/>显示短 HTOA 独立 00 轨</label>
      </div>
      {cue && audio.length > 0 && !compatible && <p role="alert">请选择同一授权目录的不同成员、位置及版本，并完成所有待重绑 FILE。</p>}
      <div className="flex flex-wrap gap-2"><Button disabled={busy || !compatible || (!!detail&&!disc)} onClick={() => void load()}>预览 CUE 采样区间</Button><span className="text-sm text-muted-foreground">{detail?"先选择本版目标碟，再预览实际采样。":"无需先登记发行；选择目标后重新预览。"}</span></div>
      </section>
      <section id={reviewPrefix+"-edition"} tabIndex={-1} aria-label="CUE 发行识别" className="scroll-mt-3 space-y-2">
      <h3 className="font-medium">目标发行与外部证据</h3>
      {newDraft ? <Button variant="outline" disabled={busy} onClick={invalidate}>退出新建草案，选择已有目标</Button> : <>
      <div className="space-y-2">
        {detail ? <p className="text-sm font-medium">固定发行目标：{detail.release.title} · #{detail.release.id} · {detail.release.edition??"版本未知"}</p> : <>
        <p className="text-sm font-medium">查询已有发行版（候选不代表确认）</p>
        {inspection && <Button variant="outline" disabled={busy || (!originalValue("TITLE") && !originalValue("PERFORMER"))} onClick={() => {setReleaseTitle(originalValue("TITLE"));setReleaseArtist(originalValue("PERFORMER"));}}>使用 CUE 原始资料作为查询条件</Button>}
        <div className="flex flex-wrap gap-2">
          <Field label="CUE 发行标题条件"><Input value={releaseTitle} disabled={busy} onChange={e => setReleaseTitle(e.target.value)}/></Field>
          <Field label="CUE 发行艺术家条件"><Input value={releaseArtist} disabled={busy} onChange={e => setReleaseArtist(e.target.value)}/></Field>
          <Button disabled={busy || (!releaseTitle.trim() && !releaseArtist.trim())} onClick={() => queryReleases()}>查询 CUE 发行候选</Button>
          <Button variant="outline" disabled={busy} onClick={() => queryReleases(true)}>清除 CUE 查询条件</Button>
        </div>
        <Paged<Release> key={releaseSearch} path={releaseSearch ? "/releases/query?" + releaseSearch : "/releases"} id={v => v.id} headers={["发行版","标题","版本 / 日期","厂牌 / 目录号","选择"]} cells={v => [v.id,v.title,[v.edition,v.release_date].filter(Boolean).join(" / ") || "未知",[v.label,v.catalog_number].filter(Boolean).join(" / ") || "未知",<Button variant="outline" disabled={busy} onClick={() => {setRelease(v);setDisc(undefined);invalidate();}}>选择 CUE 目标发行版 #{v.id}</Button>]}/></>}
      </div>
      {!detail && inspection && <details><summary className="cursor-pointer text-sm">比较 MusicBrainz 外部发行证据</summary>
        <MusicBrainzQuery key={inspection.cue_sha256 + ":" + inspection.decoded_encoding} openRelease={openRelease} selectedReleaseID={release?.id ?? null} selectBinding={mbid => {if (release && !inFlight.current) setExternalReview({releaseID:release.id,mbid,cueSHA:inspection.cue_sha256});}} cueContext={{title:originalValue("TITLE"),artist:originalValue("PERFORMER"),preview,revision:reviewRevision.current,disabled:busy,selectImported:(v,d)=>{if(!inFlight.current){setRelease(v);setDisc(d);invalidate();}}}}/>
        {release && externalReview?.releaseID===release.id && externalReview.cueSHA===inspection.cue_sha256 && <div className="space-y-2"><p>当前采用审核目标：{release.title}。身份、曲目对应及字段采用独立确认；不会建立 CUE 音频关系。采用后重新预览 CUE。</p><MusicBrainzImportHistory key={"import:"+release.id} releaseID={release.id} onChange={invalidate}/><MusicBrainzBindingPanel key={release.id+":"+externalReview.mbid} releaseID={release.id} candidate={externalReview.mbid} onChange={invalidate}/></div>}
      </details>}
      {release && <Paged<Disc> key={release.id} path={"/releases/" + release.id + "/discs"} id={v => v.id} headers={["碟片","编号","选择"]} cells={v => [v.id,v.number ?? v.raw_number ?? "未知",<Button variant="outline" disabled={busy} onClick={() => {setDisc(v);invalidate();}}>选择 CUE 目标碟 #{v.id}</Button>]}/>}
      {release && <Button variant="outline" disabled={busy} onClick={() => {if(!detail)setRelease(undefined);setDisc(undefined);invalidate();}}>取消 CUE 目标选择</Button>}
      <p>目标：{release ? release.title : "未选发行版"}；{disc ? "碟号 " + (disc.number ?? disc.raw_number ?? "未知") : "未选碟"}。</p>
      {release && <details><summary className="cursor-pointer text-sm">目标技术标识</summary><p>发行版 ID：{release.id}；碟片 ID：{disc?.id ?? "未选"}。</p></details>}
      </>}

      </section>
      <section id={reviewPrefix+"-tracks"} tabIndex={-1} aria-label="CUE 曲目对应" className="scroll-mt-3 space-y-3">
      <h3 className="font-medium">实际采样及明确曲目对应</h3>
      {!detail&&<div className="flex flex-wrap gap-2"><Button variant="outline" disabled={busy || !compatible || (!!release && !disc)} onClick={() => void load(true)}>审核 CUE 建档草案</Button></div>}
      {preview && <div className="space-y-2 border-t border-border pt-3">
        <p role="status">实际编码：{preview.decoded_encoding}；{preview.rate} Hz / {preview.bits} bit；{preview.tracks.length} 条轨道证据。</p>
        <p>可确认的采样轨：{preview.tracks.filter(t => t.confirmable).length}；不可确认：{preview.tracks.filter(t => !t.confirmable).length}。已验证采样不等于已登记或已持有。</p>
        {!preview.target && !proposal && <p>尚未选择发行碟；仅展示实际采样证据，不允许确认业务关系。</p>}
        {proposal && <div className="space-y-2 border border-border rounded-md p-3">
          <p role="status">{newDraft ? "新发行版建档草案" : "已有发行碟补齐草案"}；所有新增项默认未选。</p>
          {newDraft && <div className="flex flex-wrap gap-2">
            <Field label="CUE 新发行标题"><Input value={draftTitle} disabled={busy} onChange={e => {setDraftTitle(e.target.value);setInitialSelected(old => ({...old,"0:title":false}));setAck(false);}}/></Field>
            <Field label="CUE 新发行日期（可空）"><Input value={draftDate} placeholder="YYYY / YYYY-MM / YYYY-MM-DD" disabled={busy} onChange={e => {setDraftDate(e.target.value);setInitialSelected(old => ({...old,"0:release_date":false}));setAck(false);}}/></Field>
            <Field label="CUE 新碟编号（可空）"><Input value={draftDiscNumber} disabled={busy} onChange={e => {setDraftDiscNumber(e.target.value);setAck(false);}}/></Field>
          </div>}
          <details><summary>建档原始资料</summary><Table headers={["原始字段","值"]} rows={proposal.document.fields.map(v => [v.key,v.value])}/></details>
          <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={busy || !eligibleDrafts.length} onClick={() => chooseAdditions(eligibleDrafts.map(v => v.number),true)}>全选可新增曲目</Button><Button variant="outline" disabled={busy || !chosenDrafts.length} onClick={() => chooseAdditions(eligibleDrafts.map(v => v.number),false)}>取消全选新增曲目</Button></div>
          {(proposal.initial_fields ?? []).length > 0 && <div className="space-y-2"><p className="text-sm">明确采用原始字段（默认不选；人工修改会解除采用标记）。</p><Table headers={["字段","原始值","原始行","采用"]} rows={proposal.initial_fields.map(v => [initialLabel(v),v.field === "genres" ? <div>{v.values?.map((value,i)=><div key={i}>{value}</div>)}</div> : v.value,v.lines.join("、"),<label><input type="checkbox" aria-label={"采用 CUE " + initialLabel(v)} checked={!!initialSelected[initialKey(v)]} disabled={busy || (v.track_number > 0 && !additions[v.track_number])} onChange={e => chooseInitial(v,e.target.checked)}/> 采用</label>])}/></div>}
          {(proposal.initial_credits ?? []).length > 0 && <div className="space-y-2"><p className="text-sm">CUE 原始 PERFORMER 仅证明署名文字。可明确选择已有艺术家，或在本次确认内新建身份；未选不采用。只有明确共用同一新建草案才复用新身份，不按名称自动合并。</p>{activePerformers.map(v => {
            const own = v.track_number + 1, key = performerDraftKeys[v.track_number] || 0;
            return <div key={v.track_number} className="rounded-md border p-2 space-y-1"><p>{performerLabel(v)}：{v.value}（原始行 {v.lines.join("、")}）</p>
              <label className="block text-sm">身份选择<select aria-label={"CUE " + performerLabel(v) + " 身份方式"} value={key} disabled={busy} onChange={e => {
                const next=Number(e.target.value);setPerformerDraftKeys(old=>({...old,[v.track_number]:next}));
                setPerformerArtists(old=>({...old,[v.track_number]:""}));
                if(next===own) setPerformerDraftNames(old=>({...old,[own]:old[own] ?? v.value}));
                setAck(false);
              }}><option value={0}>选择已有艺术家（可留空）</option><option value={own}>{activeDraftKeys.includes(own) ? "共用新建草案 " : "新建独立身份草案 "}{own}</option>{activeDraftKeys.filter(k=>k!==own).map(k=><option key={k} value={k}>共用新建草案 {k}：{performerDraftNames[k]}</option>)}</select></label>
              {key ? <Field label={"CUE " + performerLabel(v) + " 新 Artist 名称"}><Input value={performerDraftNames[key] ?? ""} disabled={busy} onChange={e=>{setPerformerDraftNames(old=>({...old,[key]:e.target.value}));setAck(false);}}/></Field> : <NamedPicker path="/artists" kind="艺术家" label={"CUE " + performerLabel(v) + " Artist ID"} value={performerArtists[v.track_number] ?? ""} disabled={busy} clearable onChange={id=>{setPerformerArtists(old=>({...old,[v.track_number]:id}));setAck(false);}}/>}
            </div>;
          })}</div>}
          <p role="status">拟新增并关联 {chosenDrafts.length} 首；已有曲目映射仍需在下表明确选择。</p>
        </div>}
        <details><summary className="cursor-pointer text-sm">采样技术证据</summary><p className="text-sm break-all">CUE SHA-256：{preview.cue_sha256}</p><Table headers={["音频来源","实际格式 / 证据类型","SHA-256"]} rows={[{path:preview.audio_path,frame_evidence_sha256:preview.frame_evidence_sha256},...(preview.additional_evidence??[])].map((v,i)=>[v.path,(preview.source_formats?.[i]??"flac").toUpperCase()+" / "+((preview.source_formats?.[i]??"flac")==="flac"?"帧证据":"完整容器证据"),v.frame_evidence_sha256])}/></details>
        <div className="grid gap-2 sm:grid-cols-2"><div className="rounded-md border p-2 text-sm">来源：{preview.cue_path}；{paths.length} 个音频来源；{preview.decoded_encoding}</div><div className="rounded-md border p-2 text-sm">目标：{preview.target?.release.title ?? "未选发行版"}；碟号 {preview.target?.disc.number ?? preview.target?.disc.raw_number ?? "未知"}</div></div>
        <p className="text-sm">{detail?.replacement?"替换模式：默认不选，逐项选择已有固定音源的目标轨位；不新增轨位。":"强匹配建议 "+Object.keys(strong).length+" 首；目标时长未提供，未比对。建议不是确认，仍须人工审核。"}</p>
        {detail&&!detail.replacement&&<Button type="button" variant="outline" disabled={busy||!Object.keys(strong).length||selected.length>0} onClick={()=>{setMappings({...strong});setAck(false);}}>选择明确且空闲的 CUE 轨位</Button>}
        <Field label="CUE 对应筛选"><select value={mappingFilter} onChange={e=>setMappingFilter(e.target.value)}><option value="all">全部</option><option value="strong">强匹配建议</option><option value="review">待逐项审核</option><option value="conflict">未匹配或冲突</option></select></Field>
        <Table scrollClassName="max-h-[60vh] overflow-auto [&_thead]:sticky [&_thead]:top-0 [&_thead]:bg-card" headers={["轨号","时长","采样区间","曲目状态 / 新增选择","审核后标题","明确选择目标曲目"]} rows={preview.tracks.filter(t => mappingFilter === "all" || (mappingFilter === "strong" && !!strong[t.number]) || (mappingFilter === "review" && !strong[t.number] && choices(t).length > 0) || (mappingFilter === "conflict" && (!t.confirmable || choices(t).length === 0))).map(t => {
          const v = proposal?.tracks.find(v => v.number === t.number);
          const draft = v?.draft && (v.state === "new" || v.state === "missing") ? v : undefined;
          return [t.number,sampleDuration(t.samples,preview.rate),<details><summary>采样技术明细</summary><p>{t.spans.map(s => range(s,paths)).join("；")}</p><p>{t.samples} / {(t.samples/preview.rate).toFixed(3)} 秒</p></details>,<div>{v ? registrationState(v.state) : t.confirmable ? (strong[t.number] ? "强匹配建议：唯一轨号、标题一致" : "待逐项审核") : t.reason ?? "不可确认"}{draft && <label className="block"><input type="checkbox" aria-label={"CUE 新增轨 " + t.number} checked={!!additions[t.number]} disabled={busy} onChange={e => chooseAdditions([t.number],e.target.checked)}/> 新增并关联</label>}</div>,draft ? <Input aria-label={"CUE 新增轨 " + t.number + " 标题"} value={draftTrackTitles[t.number] ?? ""} disabled={busy} onChange={e => {setDraftTrackTitles(old => ({...old,[t.number]:e.target.value}));setInitialSelected(old => ({...old,[t.number + ":title"]:false}));setAck(false);}}/> : v?.existing.map(x => x.track.title ?? "未知").join(" / ") || "—",t.confirmable && preview.target && !draft ? <select className="max-w-full rounded-md border border-border p-2" aria-label={"CUE 轨 " + t.number + " 目标曲目"} disabled={busy || !choices(t).length} value={mappings[t.number] || ""} onChange={e => {setMappings(old => ({...old,[t.number]:Number(e.target.value)}));setAck(false);}}><option value="">不关联</option>{choices(t).map(v => <option key={v.track.id} value={v.track.id} disabled={!!detail&&Object.entries(mappings).some(([n,id])=>Number(n)!==t.number&&id===v.track.id)}>#{v.track.id} · {detail?"轨 "+(v.track.number??"未知")+" · ":""}{v.track.title ?? "未知"}</option>)}</select> : draft ? "新增草案（不绑定已有曲目）" : !preview.target ? "待选择发行碟" : t.reason ?? "暂不支持确认"];
        })}/>
        <p className="text-sm">隐藏区间：{preview.hidden?.map(s => range(s,paths)).join("；") || "无"}。目标已有关联或轨号不符时不可选择。</p>
        <div className="rounded-md border border-border p-2 text-sm" aria-label="CUE 范围判断依据">
          <p>本次已选固定采样曲目 {selected.length + chosenDrafts.length} / {preview.tracks.length} 首（采样预览范围）；其中新增 {chosenDrafts.length} 首。{preview.target ? "目标碟已登记 " + preview.target.tracks.length + " 首，本次选择已有目标 " + selected.length + " 首。" : "尚无已登记目标碟，完整发行曲目数未知。"}</p>
          <p>{selected.length + chosenDrafts.length > 0 && (selected.length + chosenDrafts.length < preview.tracks.length || (preview.target && selected.length < preview.target.tracks.length)) ? "建议核查「部分」：本次所选关系未覆盖所有预览曲目或已登记目标；其他关系及档案实际范围需另行核查。" : "建议核查「未知」：即使本次全部预览曲目已选，也没有完整发行及独立原抓的充分证据。"}</p>
          <p className="text-muted-foreground">分母不是完整发行参考；不据此自动声明归属、持有、完整原抓或独立副本。请按实际档案证据人工选择。整版全部归属仅为人工声明，不代表完整原抓已验证。</p>
        </div>
        <Field label="CUE 归属范围"><select aria-label="CUE 归属范围" className="rounded-md border border-border p-2" disabled={busy||!!detail?.coverage} value={coverage} onChange={e => {setCoverage(e.target.value);setAck(false);}}><option value="">请选择</option><option value="partial">部分归属</option><option value="unknown">未确认</option><option value="whole">整版全部归属（人工声明）</option></select></Field>
        {!detail && !proposal && preview.target?.tracks.some(v => v.active_links > 0) && <div className="space-y-2 rounded-md border border-border p-2"><p className="text-sm">目标已有活动音源。可保留原来源，仅确认附加档案的人工归属。此操作不固定任何采样关系；如已选曲目，请先取消选择。</p><Button variant="outline" disabled={busy || !coverage || selected.length > 0} onClick={() => void confirmAttribution()}>仅确认 CUE 档案归属</Button></div>}
        <p role="status">拟确认 {selected.length + chosenDrafts.length} 首（已有目标 {selected.length} 首，新增 {chosenDrafts.length} 首），未选区间不写入。</p>
        <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={ack} disabled={busy} onChange={e => setAck(e.target.checked)}/>{proposal ? "我已审核新建或补齐资料、采样区间及所选关系。" : "我已审核采样区间、编码和目标曲目，仅确认所选固定关系。"}</label>
        {proposal ? <Button disabled={busy || !canRegister || !ack || !coverage} onClick={confirmRegistration}>确认 CUE 建档及关联</Button> : <Button disabled={busy || !preview.target || !ack || !coverage || (!detail&&!selected.length) || (!!detail?.coverage&&!selected.length)} onClick={confirm}>{detail?.replacement?"获取当前 CUE 替换预览":detail?"返回发行详情并重新预览":"确认所选 CUE 分轨"}</Button>}
      </div>}
      </section>
      <Status error={error} loading={busy}/>
    </div>
  </Card>;
}
