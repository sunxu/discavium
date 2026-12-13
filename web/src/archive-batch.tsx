import {importCoverReceiptMatches} from "./import-cover-selection";
import type {ImportCoverSelection} from "./import-cover-selection";
import { editionReceiptMatches } from "./musicbrainz-edition-selection";
import type { ReviewDisplay } from "./import-review-state";
import { reviewStorage } from "./recovery-storage";
import { useEffect, useRef, useState } from "react";
import { api, APIError } from "./api";
import type { Archive, FileEntry, ArtistCredit, Release, Disc, Track, TagReceipt, CoverView } from "./api";
import { Button } from "./ui";
import { Status, Table } from "./common";
import { receiptMatches, receiptTarget } from "./cue-review";
import type { Request as CUERequest, RegistrationInput as CUERegistrationInput, Mapping as CUEMapping, Receipt as CUEReceipt } from "./cue-review";

export type ArchiveSource = Pick<FileEntry, "location_id" | "original_file_id" | "version_id">;
export type ReviewedUngroupedMatch = {release_id:number;review_key:string;coverage:string;mappings:(ArchiveSource & {track_id:number})[]};
type ImportArtistCredit=import("./release-operations").ImportArtistCredit;
export type ReviewedNewRelease = {release:Omit<Release,"id">;credits:ArtistCredit[];new_artist_credits?:ImportArtistCredit[];discs:{disc:Omit<Disc,"id"|"release_id">;tracks:{track:Omit<Track,"id"|"disc_id">;source:ArchiveSource;credits:ArtistCredit[];new_artist_credits?:ImportArtistCredit[]}[]}[];coverage:string;fixed_sources:ArchiveSource[]};
export type ReviewedUngroupedMusicBrainz={release_mbid:string;evidence_key:string;review_key:string;coverage:string;edition_fields?:string[];acknowledged?:boolean;unassociated?:ArchiveSource[];mappings:(ArchiveSource&{track_mbid:string})[]};
export type UngroupedCUEPlanRequest={cue:ArchiveSource;audio:ArchiveSource;additional_audio?:ArchiveSource[];target_disc_id:number;mode:number;encoding:string;show_short_htoa:boolean;excluded_audio?:number[];expected_cue_sha256?:string};
export type ReviewedCUEMusicBrainz={release_mbid:string;evidence_key:string;review_key:string;edition_fields?:string[];medium_position:number;mappings:{number:number;track_mbid:string;manual_correspondence?:boolean}[]};
export type ReviewedUngroupedCUE={ack?:boolean;plan:UngroupedCUEPlanRequest;token:string;coverage:string;mappings:CUEMapping[];unassociated?:number[];registration?:CUERegistrationInput;external?:ReviewedCUEMusicBrainz};
export const cueTrackCount=(v:ReviewedUngroupedCUE)=>v.external?v.external.mappings.length:v.mappings.length+(v.registration?.additions.length??0);
export type CUERebindRequirement={cue:ArchiveSource;cue_sha256:string;files:number[]};
export type ReviewedArchive = { request_key: string; name: string; sources: ArchiveSource[]; cue_rebind_requirements?:CUERebindRequirement[]; holding?:string; local_match?:ReviewedUngroupedMatch;new_release?:ReviewedNewRelease;musicbrainz?:ReviewedUngroupedMusicBrainz;cue?:ReviewedUngroupedCUE;cover?:ImportCoverSelection };
type LocalImportReceipt = {request_key:string;archive_id:number;release_id:number;archive_release_link_id:number;coverage:string;evidence:{tracks:unknown[];known_tracks?:number;structure_state?:string};mappings:{archive_member_id:number;content_version_id:number;track_id:number;track_asset_link_id:number}[];added_tracks?:unknown[]};
type MBImportReceipt={edition_fields?:string[];edition_details?:Record<string,unknown>;edition_options?:import("./musicbrainz-edition-selection").EditionOption[];request_key:string;preview:{evidence_key:string;source:{id:string}};release:Release;discs:{disc:Disc;tracks:Track[]}[];identities:{object_type:string;external_id:string;local_id:number;created:boolean}[]};
type ArchiveCreationReceipt = { cue_rebind_requirements?:CUERebindRequirement[]; request_key: string; archive: Archive; confirmed_at: string; sources: (ArchiveSource & { archive_member_id: number })[];local_match?:LocalImportReceipt;new_release?:TagReceipt;new_artists?:{key:number;name:string;artist_id:number}[];musicbrainz?:MBImportReceipt;cue?:CUEReceipt;cue_review_token?:string;cover?:CoverView };
export async function confirmArchive(payload: ReviewedArchive) {
  const value = await api<ArchiveCreationReceipt>(payload.cue?.external?"/musicbrainz/ungrouped-cue-confirm":payload.musicbrainz?"/musicbrainz/ungrouped-confirm":"/archives/ungrouped-confirm", "POST", payload);
  if (value.request_key !== payload.request_key || !Number.isSafeInteger(value.archive.id) || value.archive.id <= 0 || value.archive.name !== payload.name.trim() || value.sources.length !== payload.sources.length || value.sources.some((v, i) => v.location_id !== payload.sources[i].location_id || v.original_file_id !== payload.sources[i].original_file_id || v.version_id !== payload.sources[i].version_id || v.archive_member_id <= 0)) throw new Error("建档凭据不匹配，保留原请求重试");
  if(value.archive.collection_state !== (payload.holding || "unknown")) throw new Error("持有事实回执不匹配，保留原请求重试");
  const rebind=value.cue_rebind_requirements??[],expectedRebind=[...(payload.cue_rebind_requirements??[])];
  if(payload.cue?.plan.excluded_audio?.length&&!expectedRebind.some(r=>r.cue.original_file_id===payload.cue!.plan.cue.original_file_id))expectedRebind.push({cue:payload.cue.plan.cue,cue_sha256:payload.cue.plan.expected_cue_sha256??"",files:payload.cue.plan.excluded_audio});
  if(rebind.length!==expectedRebind.length||rebind.some((v,i)=>{const q=expectedRebind[i];return v.cue.location_id!==q.cue.location_id||v.cue.original_file_id!==q.cue.original_file_id||v.cue.version_id!==q.cue.version_id||v.cue_sha256!==q.cue_sha256||JSON.stringify(v.files)!==JSON.stringify(q.files);}))throw new Error("CUE 待重绑凭据不匹配，保留原请求重试");
  const validID=(id:number)=>Number.isSafeInteger(id)&&id>0;
  const memberFor=(v:ArchiveSource)=>value.sources.find(s=>s.location_id===v.location_id&&s.original_file_id===v.original_file_id&&s.version_id===v.version_id);
  let requested=payload.local_match;
  const draft=payload.new_release, tag=value.new_release;
  if(!!draft!==!!tag) throw new Error("新发行录入回执不匹配，保留原请求重试");
  if(draft&&tag) {
    const tracks=draft.discs.flatMap(d=>d.tracks);
    const groups=[draft,...tracks];
    const identities=new Map<number,string>();
    for(const g of groups)for(const ref of g.new_artist_credits??[]){
      if(identities.has(ref.key)&&identities.get(ref.key)!==ref.name)throw Error("新艺术家草案不一致");
      identities.set(ref.key,ref.name);
    }
    const actual=value.new_artists??[],existing=new Set(groups.flatMap(g=>g.credits.map(c=>c.artist_id)).filter(validID));
    if(actual.length!==identities.size||new Set(actual.map(a=>a.key)).size!==actual.length||new Set(actual.map(a=>a.artist_id)).size!==actual.length||actual.some(a=>identities.get(a.key)!==a.name||!validID(a.artist_id)||existing.has(a.artist_id)))throw Error("新艺术家身份回执不匹配，保留原请求重试");
    if(requested||tag.request_key!==payload.request_key||tag.archive_id!==value.archive.id||!validID(tag.release_id)||!Array.isArray(tag.sources)||tag.sources.length!==tracks.length||new Set(tag.sources.map(v=>v.track_id)).size!==tracks.length) throw new Error("新发行来源回执不匹配，保留原请求重试");
    for(const v of tracks){
      const member=memberFor(v.source), found=tag.sources.filter(s=>s.archive_member_id===member?.archive_member_id&&s.content_version_id===v.source.version_id);
      if(!member||found.length!==1||!validID(found[0].track_id)) throw new Error("新曲目来源回执不匹配，保留原请求重试");
    }
    requested={release_id:tag.release_id,review_key:"",coverage:draft.coverage,mappings:draft.fixed_sources.map(v=>{const member=memberFor(v);const source=tag.sources.find(s=>s.archive_member_id===member?.archive_member_id&&s.content_version_id===v.version_id);if(!source)throw new Error("新曲目固定范围不匹配");return {...v,track_id:source.track_id};})};
  }
  if(!draft&&value.new_artists?.length)throw Error("非新发行请求返回意外新艺术家回执");
  const external=payload.musicbrainz, mb=value.musicbrainz;
  if(!!(external||payload.cue?.external)!==!!mb)throw new Error("外部发行录入回执不匹配，保留原请求重试");
  const fieldSelection=external?.edition_fields??payload.cue?.external?.edition_fields;
  if(fieldSelection!==undefined&&(!mb||!editionReceiptMatches(mb,fieldSelection)))throw new Error("外部资料采用回执不匹配，保留原请求重试");
  if(external&&mb){
    if(requested||mb.request_key!==payload.request_key||mb.preview.source.id!==external.release_mbid||mb.preview.evidence_key!==external.evidence_key||!validID(mb.release.id)||!Array.isArray(mb.identities)||!Array.isArray(mb.discs))throw new Error("外部来源回执不匹配，保留原请求重试");
    const tracks=mb.discs.flatMap(d=>d.tracks);
    requested={release_id:mb.release.id,review_key:"",coverage:external.coverage,mappings:external.mappings.map(v=>{
      const target=mb.identities.filter(i=>i.object_type==="track"&&i.external_id===v.track_mbid&&i.created);
      if(target.length!==1||!validID(target[0].local_id)||!tracks.some(t=>t.id===target[0].local_id))throw new Error("外部曲目身份回执不匹配");
      const {track_mbid,...source}=v;
      return {...source,track_id:target[0].local_id};
    })};
  }
  const cue=payload.cue, cr=value.cue;
  if(!!cue!==!!cr)throw new Error("CUE 确认凭据不匹配，保留原请求重试");
  if(cue&&cr){
    if(requested||value.cue_review_token!==cue.token)throw new Error("CUE 审核摘要不匹配");
    const bind=(v:ArchiveSource)=>{const m=memberFor(v);if(!m)throw new Error("CUE 来源回执不匹配");return {member_id:m.archive_member_id,location_id:v.location_id,version_id:v.version_id};};
    const plan=cue.plan;
    let targetDiscID=plan.target_disc_id, mappings=cue.mappings;
    if(cue.external){
      const ext=cue.external;
      if(!mb||mb.request_key!==payload.request_key||mb.preview.source.id!==ext.release_mbid||mb.preview.evidence_key!==ext.evidence_key||!validID(mb.release.id)||!Array.isArray(mb.identities)||!Array.isArray(mb.discs))throw new Error("CUE 外部发行回执不匹配");
      const discs=mb.discs.filter(v=>v.disc.number===ext.medium_position&&v.disc.release_id===mb.release.id);
      if(discs.length!==1||!validID(discs[0].disc.id)||receiptTarget(cr)?.release.id!==mb.release.id)throw new Error("CUE 外部目标碟回执不匹配");
      targetDiscID=discs[0].disc.id;
      mappings=ext.mappings.map(v=>{const ids=mb.identities.filter(i=>i.object_type==="track"&&i.external_id===v.track_mbid&&i.created);if(ids.length!==1||!validID(ids[0].local_id)||!discs[0].tracks.some(t=>t.id===ids[0].local_id&&t.number!=null&&(v.manual_correspondence||t.number===v.number)))throw new Error("CUE 外部轨位回执不匹配");return {number:v.number,track_id:ids[0].local_id,...(v.manual_correspondence?{manual_correspondence:true}:{})};});
    }
    const request:CUERequest={archive_id:value.archive.id,target_disc_id:targetDiscID,cue:bind(plan.cue),audio:bind(plan.audio),additional_audio:(plan.additional_audio??[]).map(bind),mode:plan.mode,encoding:plan.encoding,show_short_htoa:plan.show_short_htoa,excluded_audio:plan.excluded_audio,expected_cue_sha256:plan.expected_cue_sha256};
    if(!/^[0-9a-f]{64}$/.test(cr.preview.token)||!receiptMatches(cr,{request_key:payload.request_key,preview:request,token:cr.preview.token,coverage:cue.coverage,mappings,unassociated:cue.unassociated,registration:cue.registration}))throw new Error("CUE 正式采样与曲目回执不匹配，保留原请求重试");
  }
  const actual=value.local_match;
  if(!!requested !== !!actual) throw new Error("发行归属回执不匹配，保留原请求重试");
  if(requested && actual) {
    if(actual.request_key!==payload.request_key||actual.archive_id!==value.archive.id||actual.release_id!==requested.release_id||actual.coverage!==requested.coverage||!validID(actual.archive_release_link_id)||!Array.isArray(actual.evidence?.tracks)||!Array.isArray(actual.mappings)||actual.mappings.length!==requested.mappings.length||actual.added_tracks?.length) throw new Error("发行归属或曲目回执不匹配，保留原请求重试");
    for(let i=0;i<requested.mappings.length;i++){
      const v=requested.mappings[i], a=actual.mappings[i];
      const member=memberFor(v);
      if(!member||a.archive_member_id!==member.archive_member_id||a.content_version_id!==v.version_id||a.track_id!==v.track_id||!validID(a.track_asset_link_id)) throw new Error("固定音源回执不匹配，保留原请求重试");
    }
  }
  if(!importCoverReceiptMatches(payload.cover,value.cover,value.sources,actual?.release_id??(cr?receiptTarget(cr)?.release.id:undefined)))throw new Error("封面采用回执不匹配，保留原请求重试");
  return value;
}
export function rejectedArchive(e: unknown) {
  return e instanceof APIError && [400, 403, 409, 413, 415, 422].includes(e.status);
}
type Draft = { payload: ReviewedArchive; paths: string[];targetLabel?:string;display?:ReviewDisplay };
type BatchItem = Draft & { state: "waiting" | "unknown" | "rejected" | "success"; error?: string; archiveID?: number; result?:{releaseID?:number;mappedTracks:number;reviewedTracks:number;targetTracks?:number;targetDiscTracks?:number;targetDiscNumber?:number;holding:string;coverage?:string;coverAdopted?:boolean;links?:{source:string;trackID:number;linkID:number}[]} };
type Batch = { items: BatchItem[] };
const batchKey = "discavium:ungrouped-batch";
const draftKey = "discavium:ungrouped-batch-draft";
const maxArchives = 100;
const maxBatchMembers = 5000;
const maxBatchBytes = 2 * 1024 * 1024;
let activeBatch = false;
export function readArchiveBatch(): Batch | null {
  try { const raw = reviewStorage.getItem(batchKey); return raw ? JSON.parse(raw) as Batch : null; } catch { return null; }
}
function readDrafts(): Draft[] {
  if (readArchiveBatch()) return [];
  try { const raw = reviewStorage.getItem(draftKey); return raw ? JSON.parse(raw) as Draft[] : []; } catch { return []; }
}
export function useArchiveBatch(onChanged: () => void, selectionBusy: boolean) {
  const [drafts, setDrafts] = useState<Draft[]>(readDrafts);
  const [batch, setBatch] = useState<Batch | null>(readArchiveBatch);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const running = useRef(false);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  function stage(payload: ReviewedArchive, paths: string[],targetLabel?:string) {
    return stageSelection([...drafts,{payload,paths,targetLabel}]);
  }
  // 新集中审核直接提交完整选择快照；保存失败时旧队列不变，不逐项写入半个选择。
  function stageSelection(next: Draft[]) {
    if (running.current || activeBatch || batch || busy || !next.length || next.length > maxArchives) return false;
    const seen=new Set<number>(), keys=new Set<string>();
    for(const draft of next) {
      const {payload}=draft;
      if(!payload.request_key||keys.has(payload.request_key)||!payload.name.trim()||!payload.sources.length||payload.sources.length>200||draft.paths.length!==payload.sources.length) {
        setError("所选档案的请求、名称或成员范围无效。");return false;
      }
      keys.add(payload.request_key);
      for(const source of payload.sources) {
        if(seen.has(source.original_file_id)) {
          setError("原始文件已在另一待确认档案中，请先移除重复候选。");return false;
        }
        seen.add(source.original_file_id);
      }
    }
    if (next.reduce((n, v) => n + v.payload.sources.length, 0) > maxBatchMembers || new TextEncoder().encode(JSON.stringify(next)).length > maxBatchBytes) {
      setError("审核队列超过成员或数据预算，请先确认已审核批次。"); return false;
    }
    try { reviewStorage.setItem(draftKey, JSON.stringify(next)); }
    catch (e) { setError("未能保存审核队列：" + String(e)); return false; }
    setError("");
    setDrafts(next);
    return true;
  }
  function persist(next: Batch) {
    reviewStorage.setItem(batchKey, JSON.stringify(next));
    setBatch(next);
  }
  async function run(initial: Batch) {
    if (running.current) return;
    if (activeBatch) { setError("原批次仍在结束当前请求，请稍后重新打开队列。"); return; }
    activeBatch = true; running.current = true; setBusy(true); setError("");
    let next = initial;
    try {
      // 冻结整个集合；每项发送前记 unknown，确认成功后保存凭据引用。
      persist(next);
      reviewStorage.removeItem(draftKey);
      for (let i = 0; i < next.items.length && mounted.current; i++) {
        const item = next.items[i];
        if (item.state === "success" || item.state === "rejected") continue;
        const priorUnknown = item.state === "unknown";
        const update = (value: BatchItem) => {
          const items = next.items.slice(); items[i] = value;
          const updated = { items };
          persist(updated); next = updated;
        };
        update({ ...item, state: "unknown", error: undefined });
        let receipt: ArchiveCreationReceipt;
        try { receipt = await confirmArchive(item.payload); }
        catch (e) {
          if (!priorUnknown && rejectedArchive(e)) {
            update({ ...item, state: "rejected", error: String(e) });
            continue;
          }
          update({ ...item, state: "unknown", error: String(e) });
          break;
        }
        const links=(receipt.local_match?.mappings??[]).map(v=>{
          const source=receipt.sources.find(s=>s.archive_member_id===v.archive_member_id&&s.version_id===v.content_version_id);
          const index=item.payload.sources.findIndex(s=>s.location_id===source?.location_id&&s.version_id===source?.version_id);
          return {source:item.paths[index]??"登记成员 #"+v.archive_member_id,trackID:v.track_id,linkID:v.track_asset_link_id};
        });
        for(const v of receipt.cue?.mappings??[]){
          for(const linkID of [v.track_asset_link_id,...(v.additional_track_asset_link_ids??[])])links.push({source:"CUE 轨 "+v.number,trackID:v.track_id,linkID});
        }
        // 只统计本次核验的正式回执，不把其他档案的已有音源或整版归属声明当作本次覆盖。
        const count=receipt.local_match?.evidence.known_tracks;
        const target=receipt.cue?receiptTarget(receipt.cue):undefined;
        const targetDiscTracks=target?.tracks?.length;
        const targetDiscNumber=target?.disc.number??undefined;
        // 新回执在确认事务内核验整版总数；旧回执仅在确有完整结构时推导，不以单碟冒充整版。
        const targetTracks=receipt.cue?(receipt.cue.release_track_count??receipt.musicbrainz?.discs.reduce((n,d)=>n+d.tracks.length,0)??(receipt.cue.registration?.created_release?targetDiscTracks:undefined)):typeof count==="number"&&Number.isSafeInteger(count)&&count>=0&&receipt.local_match?.evidence.structure_state!=="over_limit"?count:undefined;
        update({ ...item, state: "success", archiveID: receipt.archive.id, result:{releaseID:receipt.local_match?.release_id??(receipt.cue?receiptTarget(receipt.cue)?.release.id:undefined),mappedTracks:receipt.local_match?.mappings.length??receipt.cue?.mappings?.length??0,reviewedTracks:receipt.local_match?.evidence.tracks.length??receipt.cue?.preview.tracks.filter(t=>t.number>0).length??0,targetTracks,targetDiscTracks,targetDiscNumber,holding:receipt.archive.collection_state,coverage:receipt.local_match?.coverage??receipt.cue?.coverage,coverAdopted:!!receipt.cover,links}, error: undefined });
      }
    } catch (e) { setError(String(e) + "；已保存的请求不得重新生成，请核查后继续同一批次。"); }
    finally { activeBatch = false; running.current = false; if (mounted.current) { setBusy(false); onChanged(); } }
  }
  // 归属是每个待确认档案的独立事实，写入尚未发送的草稿；已冻结请求不可改变。
  function setDraftCoverage(key:string,coverage:string) {
    if(!["unknown","partial","whole"].includes(coverage)||running.current||activeBatch||batch||busy)return false;
    return stageSelection(drafts.map(v=>{
      if(v.payload.request_key!==key)return v;
      const p=v.payload;
      return {...v,payload:{...p,...(p.local_match?{local_match:{...p.local_match,coverage}}:{}),...(p.new_release?{new_release:{...p.new_release,coverage}}:{}),...(p.musicbrainz?{musicbrainz:{...p.musicbrainz,coverage}}:{}),...(p.cue?{cue:{...p.cue,coverage}}:{})}};
    }));
  }
  function startWithFacts(holding?:string) {
    if (running.current || activeBatch || selectionBusy || batch || !drafts.length) return;
    const items:BatchItem[]=drafts.map(v=>({...v,state:"waiting",payload:{...v.payload,...(holding?{holding}:{})}}));
    const recognized=items.filter(v=>v.payload.local_match||v.payload.new_release||v.payload.musicbrainz||v.payload.cue).length;
    const message=recognized?"确认登记 "+items.length+" 份原始收藏，其中 "+recognized+" 项按已审核目标确认发行归属，固定所选 "+items.reduce((n,v)=>n+(v.payload.local_match?.mappings.length??v.payload.new_release?.fixed_sources.length??v.payload.musicbrainz?.mappings.length??(v.payload.cue?cueTrackCount(v.payload.cue):0)),0)+" 条音频关系？":"确认按所列成员创建 "+items.length+" 个独立档案？逐项提交，不自动归属发行版。";
    if (!window.confirm(message)) return;
    void run({items});
  }
  function start() {startWithFacts();}
  function startImport(holding:string){startWithFacts(holding);}
  const unfinished = !!batch?.items.some(v => v.state === "waiting" || v.state === "unknown");
  function removeDraft(i: number) {
    if (busy || batch || running.current || activeBatch) return false;
    const next=drafts.filter((_,j)=>i!==j);
    try { if(next.length) reviewStorage.setItem(draftKey,JSON.stringify(next)); else reviewStorage.removeItem(draftKey);setDrafts(next);setError("");return true; } catch(e){setError(String(e));return false;}
  }
  function clearDrafts(){
    if(busy||batch||running.current||activeBatch)return false;
    try{reviewStorage.removeItem(draftKey);setDrafts([]);setError("");return true;}catch(e){setError(String(e));return false;}
  }
  function resetCompleted() {
    if (busy || unfinished || !batch) return false;
    try {reviewStorage.removeItem(draftKey);reviewStorage.removeItem(batchKey);setBatch(null);setDrafts([]);setError("");return true;} catch(e){setError(String(e));return false;}
  }
  const panel = <div className="mt-4 space-y-2">
    <h3 className="font-medium">多档案审核队列（{batch?.items.length ?? drafts.length}/{maxArchives}）</h3>
    <p className="text-sm text-muted-foreground">逐档案审核并加入队列（最多100个档案、5000个成员）；整批确认后逐项使用原子建档。已成功项不重做，明确拒绝项需重新审核，结果未知时暂停。未确认队列保留在当前标签页；已确认批次离开页面后不再发送新项，当前请求可能已提交。同一标签页恢复，不是后台任务。</p>
    {!batch && drafts.length > 0 && <><Table headers={["档案", "明确成员", "操作"]} rows={drafts.map((v, i) => [v.payload.name, v.paths.join("；"), <Button variant="outline" disabled={busy} onClick={() => { const next = drafts.filter((_, j) => i !== j); try { if (next.length) reviewStorage.setItem(draftKey, JSON.stringify(next)); else reviewStorage.removeItem(draftKey); setDrafts(next); setError(""); } catch (e) { setError(String(e)); } }}>移除队列档案 #{i + 1}</Button>])} /><Button disabled={busy || selectionBusy} onClick={start}>确认整批建档</Button></>}
    {batch && <><Table headers={["档案", "成员数", "结果", "档案 ID", "错误"]} rows={batch.items.map(v => [v.payload.name, v.payload.sources.length, ({ waiting: "待执行", unknown: "结果未知", rejected: "明确拒绝", success: "成功" })[v.state], v.archiveID ?? "—", v.error ?? "—"])} />
    {unfinished ? <Button disabled={busy} onClick={() => void run(readArchiveBatch() ?? batch)}>继续同一建档批次</Button> : <Button disabled={busy} variant="outline" onClick={() => { try { reviewStorage.removeItem(draftKey); reviewStorage.removeItem(batchKey); setBatch(null); setDrafts([]); setError(""); } catch (e) { setError(String(e)); } }}>结束批次并重新审核</Button>}</>}
    <Status error={error} loading={busy} />
  </div>;
  return { stage, stageSelection, panel, locked: busy || !!batch, hasDrafts: drafts.length > 0, full: drafts.length >= maxArchives, reserved: new Set(drafts.flatMap(v => v.payload.sources.map(s => s.original_file_id))), drafts, batch, busy, unfinished, error, start, startImport, setDraftCoverage, resume:()=>{if(batch) void run(readArchiveBatch() ?? batch);}, removeDraft, clearDrafts, resetCompleted };
}
