export class APIError extends Error {
  constructor(public readonly status: number, message: string) { super(status + " " + message); }
}
export async function api<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  const response = await fetch("/api" + path, {
    method,
    credentials: "same-origin",
    headers: method === "GET" ? {} : { "Content-Type": "application/json", "X-Discavium-Write": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) throw new APIError(response.status, (await response.text()).trim());
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

export type Release = { id: number; title: string; group_id: number | null; edition: string | null; release_date: string | null; label: string | null; catalog_number: string | null };
export type Disc = { id: number; release_id: number; number: number | null; raw_number: string | null };
export type Track = { id: number; disc_id: number; number: number | null; raw_number: string | null; title: string | null };
export type Archive = { id: number; name: string; source_kind: string };
export type Member = { id: number; original_file_id: number; confirmed_at: string; ended_at: string | null };
export type FileEntry = { location_id: number; original_file_id: number; version_id: number; relative_path: string; storage_id: number; size: number; format: string; parse_state: string; observation_state: string };
export type ArchiveLink = { id: number; archive_id: number; release_id: number; coverage: string; confirmed_at: string; ended_at: string | null };

export type ArtistCredit = { artist_id: number; credited_name: string; role: string | null; join_phrase: string };
export type AssetLink = { id: number; track_id: number; asset_id: number; archive_release_link_id: number; archive_member_id: number; content_version_id: number; start_frame: number; end_frame: number; confirmed_at: string; ended_at: string | null; observation_state: string };
export type RecordingLink = { id: number; track_id: number; recording_id: number; position: number; confirmed_at: string; ended_at: string | null };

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
export type MetadataChange = { id: number; field: string; previous: unknown; value: unknown; changed_at: string; source: MetadataAdoptionSource | null; restored_from_id: number | null; restore_side: "value" | "baseline" | null };
export type CreditHistory = ArtistCredit & { id: number; position: number; confirmed_at: string; ended_at: string | null; source: MetadataAdoptionSource | null; restored_from_id: number | null };

export type EffectiveField = { field: string; owner_kind: MetadataKind; owner_id: number; owner_field: string; state: string; mode: string; owner_mode: string; managed: unknown; value: unknown; inherited: boolean; origin: string; change_id?: number; source?: MetadataAdoptionSource; credit_evidence?: CreditHistory[] };
export type EffectiveMetadata = { kind: MetadataKind; id: number; fields: EffectiveField[] };

export type MetadataModeChange = { id: number; field: string; previous_mode: string; mode: string; changed_at: string };
