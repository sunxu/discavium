import type { CoverImage, CoverView } from "./api";
import type { ArchiveSource } from "./archive-batch";

export type ImportCoverSelection = { kind: "directory" | "embedded"; source: ArchiveSource; picture_index?: number; expected_sha256: string };
export type ImportCoverCandidate = {image: CoverImage; sources: ImportCoverSelection[]};
export type ImportCoverCandidates = {candidates: ImportCoverCandidate[]; issues: {source:ArchiveSource;reason:string}[]};
export const sameCoverSource=(a:ArchiveSource,b:ArchiveSource)=>a.location_id===b.location_id&&a.original_file_id===b.original_file_id&&a.version_id===b.version_id;
export const sameCoverSelection=(a:ImportCoverSelection,b:ImportCoverSelection)=>a.kind===b.kind&&sameCoverSource(a.source,b.source)&&a.picture_index===b.picture_index&&a.expected_sha256===b.expected_sha256;
export function importCoverReceiptMatches(selection:ImportCoverSelection|undefined,cover:CoverView|undefined,members:(ArchiveSource&{archive_member_id:number})[],releaseID:number|undefined):boolean {
  if(!selection||!cover)return !selection&&!cover;
  const member=members.find(v=>sameCoverSource(v,selection.source));
  const c=cover.current,e=cover.effective,s=c?.source;
  return !!member&&!!s&&Number.isSafeInteger(releaseID)&&releaseID!>0&&cover.owner_kind==="release"&&cover.owner_id===releaseID&&!cover.inherited&&c.id>0&&c.mode==="selected"&&c.source_kind===selection.kind&&c.image?.sha256===selection.expected_sha256&&c.image.id>0&&e?.id===c.id&&e.image?.id===c.image.id&&e.image?.sha256===c.image.sha256&&s.location_id===selection.source.location_id&&s.archive_member_id===member.archive_member_id&&s.content_version_id===selection.source.version_id&&(s.picture_index??undefined)===selection.picture_index&&(selection.kind==="directory"?s.track_id===null:Number.isSafeInteger(s.track_id)&&s.track_id!>0);
}
