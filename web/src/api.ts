import { recoveryHeaders } from "./recovery-storage";
export class APIError extends Error {
  constructor(public readonly status: number, message: string) { super(status + " " + message); }
}
export async function api<T>(path: string, method = "GET", body?: unknown, signal?: AbortSignal): Promise<T> {
  const response = await fetch("/api" + path, {
    method, signal,
    credentials: "same-origin",
    headers: method === "GET" ? recoveryHeaders() : { ...recoveryHeaders(), "Content-Type": "application/json", "X-Discavium-Write": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) throw new APIError(response.status, (await response.text()).trim());
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

export type Release = { id: number; title: string; group_id: number | null; edition: string | null; release_date: string | null; label: string | null; catalog_number: string | null };
export type CollectionRelease = Release & { credit_text: string; held_archives: number; related_archives: number; has_active_audio: boolean; cover_image_id?: number };
export type Disc = { id: number; release_id: number; number: number | null; raw_number: string | null };
export type Track = { id: number; disc_id: number; number: number | null; raw_number: string | null; title: string | null };
export type Archive = { id: number; name: string; source_kind: string; collection_state: string };
export type ArchiveCollection = { archive_id: number; source_kind: string; collection_state: string; revision: number };
export type CollectionChange = { id: number; previous_source_kind: string; source_kind: string; previous_state: string; collection_state: string; changed_at: string };
export type CollectionSummary = { archive_counts: { source_kind: string; collection_state: string; archives: number }[]; registered_artists: number; registered_albums: number; registered_releases: number; registered_archives: number; held_associated_releases: number };
export type CollectionAlbum = { kind: "group" | "release"; id: number; title: string; registered_releases: number; held_releases: number; related_archives: number; cover_release_id?: number; cover_image_id?: number; credit_text:string; credit_variants:number; credited_releases:number; first_year:string; last_year:string; dated_releases:number };
export type CollectionArtist = { id: number; name: string; registered_releases: number; profile_name?: string; directory_groups?: number | null; directory_fetched_at?: string | null; dynamic_enabled?: boolean; held_albums?: number; denominator?:number|null; counts?:Record<string,number>; has_goal?:boolean; profile_country?: string; profile_type?:string; profile_disambiguation?:string; source_country?: string; source_type?: string; source_disambiguation?: string };
export type CollectionArtistSummary = CollectionArtist & { registered_albums: number; held_albums: number; related_archives: number };
export type CollectionTrack = Track & { release_id: number; release_title: string; disc_number: number | null; disc_raw_number: string | null; track_credit_text:string; track_credit_mode:string; release_credit_text:string; release_credit_mode:string };
export type ReleaseCollection = { release_id: number; held_archives: number; held_rip_archives: number; held_digital_archives: number; held_unknown_archives: number; declared_whole_rips: number; known_tracks: number; covered_known_tracks: number; verified_complete_rips: number | null };
export type Member = { id: number; original_file_id: number; confirmed_at: string; ended_at: string | null };
export type MemberEvidence = Member & { location_count: number; storage_id:number; relative_path: string; format: string; size: number; observation_state: string };
export type HeldArchiveCoverage = { archive_id: number; archive_name: string; source_kind: string; declared_coverage: string; covered_known_tracks: number };
export type FileEntry = { location_id: number; original_file_id: number; version_id: number; relative_path: string; storage_id: number; size: number; format: string; parse_state: string; observation_state: string };
export type ArchiveLink = { id: number; archive_id: number; release_id: number; coverage: string; confirmed_at: string; ended_at: string | null };

export type ArtistCredit = { artist_id: number; credited_name: string; role: string | null; join_phrase: string };
export type AssetLink = { id: number; track_id: number; asset_id: number; archive_release_link_id: number; archive_member_id: number; content_version_id: number; start_frame: number; end_frame: number; confirmed_at: string; ended_at: string | null; observation_state: string; cue_group_anchor_id?: number };
export type RecordingLink = { external_request_key?: string; id: number; track_id: number; recording_id: number; position: number; confirmed_at: string; ended_at: string | null };

export type TagSource = { archive_member_id: number; content_version_id: number };
export type TagField = { values: string[]; state: string };
export type TagNumber = { raw: TagField; number: number | null; total: number | null };
export type TagTrack = { source: TagSource; observation_state: string; fields: Record<string, TagField>; disc: TagNumber; track: TagNumber; duplicate_position: boolean };
export type TagPreview = { archive_id: number; fields: Record<string, TagField>; tracks: TagTrack[] };
export type ReviewedTagRelease = { request_key: string; release: Omit<Release, "id">; credits: ArtistCredit[]; discs: { disc: Omit<Disc, "id" | "release_id">; tracks: { track: Omit<Track, "id" | "disc_id">; source: TagSource; credits: ArtistCredit[] }[] }[] };
export type TagReceipt = { request_key: string; archive_id: number; release_id: number; confirmed_at: string; sources: (TagSource & { track_id: number })[] };

export type MetadataKind = "release" | "disc" | "track";
export type MetadataFields = { declared_total: number | null; genres: string[] | null; composers: string[] | null; comment: string | null };
export type MetadataRawSource = TagSource & { track_id: number };
export type MetadataRaw = { source: MetadataRawSource; observation_state: string; comments: string[] };
export type MetadataSelection = { position: number; comment: string };
export type MetadataAdoptionSource = MetadataRawSource & { selections: MetadataSelection[] };
export type CUEInitialSource = { request_key: string; cue_version_id: number; cue_sha256: string; cue_path: string; track_number: number; fields: {key: string; value: string; raw: string; line: number}[] };
export type MusicBrainzInitialSource = { release_id: number; request_key: string };
export type MetadataChange = { id: number; field: string; previous: unknown; value: unknown; changed_at: string; source: MetadataAdoptionSource | null; restored_from_id: number | null; restore_side: "value" | "baseline" | null; external_request_key?: string; musicbrainz_initial?: MusicBrainzInitialSource; cue_initial?: CUEInitialSource };
export type CreditHistory = ArtistCredit & { id: number; position: number; confirmed_at: string; ended_at: string | null; source: MetadataAdoptionSource | null; restored_from_id: number | null; cue_initial?: CUEInitialSource; external_request_key?: string };

export type EffectiveField = { field: string; owner_kind: MetadataKind; owner_id: number; owner_field: string; state: string; mode: string; owner_mode: string; managed: unknown; value: unknown; inherited: boolean; origin: string; change_id?: number; source?: MetadataAdoptionSource; credit_evidence?: CreditHistory[]; external_request_key?: string; musicbrainz_initial?: MusicBrainzInitialSource; cue_initial?: CUEInitialSource };
export type EffectiveMetadata = { kind: MetadataKind; id: number; fields: EffectiveField[] };

export type MetadataModeChange = { id: number; field: string; previous_mode: string; mode: string; changed_at: string };

export type CoverSource = TagSource & { location_id: number; track_id: number | null; picture_index: number | null };
export type CoverImage = { id: number; sha256: string; mime: string; width: number; height: number; byte_length: number };
export type CoverChange = { id: number; mode: "default" | "selected" | "cleared"; image: CoverImage | null; source_kind: string | null; source: CoverSource | null; restored_from_id: number | null; selected_from_id?: number; changed_at: string };
export type CoverView = { current: CoverChange; effective: CoverChange; owner_kind: "release" | "track"; owner_id: number; inherited: boolean };
export type PictureObservation = { version_id: number; pictures: { type: number; mime: string; description: string; width: number; height: number; data_length: number }[] };

export async function uploadCover(path: string, file: File): Promise<CoverView> {
  if (file.size === 0 || file.size > 8 * 1024 * 1024) throw new Error("图片必须为 1 字节至 8 MiB");
  const response = await fetch("/api" + path + "/upload", { method: "POST", credentials: "same-origin", headers: { ...recoveryHeaders(), "Content-Type": "application/octet-stream", "X-Discavium-Write": "1" }, body: file });
  if (!response.ok) throw new APIError(response.status, (await response.text()).trim());
  return response.json() as Promise<CoverView>;
}

export type BatchRequest = { track_ids: number[]; field: string; operation: string; value?: unknown };
export type ParentRequest = { kind: "release" | "disc"; parent_id: number; field: string; operation: string; value?: unknown };
export type BatchPreviewItem = { track_id: number; disc_id: number; before: EffectiveField; after: EffectiveField; cover_before?: CoverView; cover_after?: CoverView; number_check?: { conflicts: string[]; declared_total: number | null; occupant_id: number | null } };
export type ParentPreviewItem = { kind: "release" | "disc" | "track"; id: number; before: EffectiveField[]; after: EffectiveField[]; cover_before?: CoverView; cover_after?: CoverView; changed: boolean };
export type BatchPreview = { release_id: number; request: BatchRequest; items: BatchPreviewItem[]; token: string };
export type ParentPreview = { release_id: number; request: ParentRequest; items: ParentPreviewItem[]; token: string; conflicts: string[] };
export type BatchSummary = { id: number; kind: "track" | "parent"; field: string; operation: string; confirmed_at: string; restored_at: string | null };
export type BatchHistoryRefs = { changed: boolean; before_value_id: number | null; after_value_id: number | null; restore_value_id: number | null; before_mode_id: number | null; after_mode_id: number | null; restore_mode_id: number | null; before_cover_id?: number; after_cover_id?: number; restore_cover_id?: number; before_credits?: { active_ids: number[]; revision: number }; after_credits?: { active_ids: number[]; revision: number }; restored_credits?: { active_ids: number[]; revision: number } };
export type BatchReceipt = { release_batch_id?: number; id: number; release_id: number; request_key: string; token: string; request: BatchRequest; confirmed_at: string; restored_at: string | null; items: (BatchHistoryRefs & { track_id: number })[]; parent?: BatchHistoryRefs & { request: ParentRequest; impact: { kind: string; id: number; changed: boolean }[] } };

export type ReleaseBatchRequest = { release_ids: number[]; field: string; operation: string; value?: unknown };
export type ReleaseBatchPreview = { request: ReleaseBatchRequest; items: { release: Release; impact: ParentPreview }[]; object_count: number; changed_count: number; token: string };
export type ReleaseBatchConfirm = { request_key: string; token: string; request: ReleaseBatchRequest };
export type ReleaseBatchReceipt = { id: number; request_key: string; token: string; request: ReleaseBatchRequest; confirmed_at: string; restored_at: string | null; members: BatchReceipt[] };
export type ReleaseBatchSummary = { id: number; field: string; operation: string; release_count: number; confirmed_at: string; restored_at: string | null };
