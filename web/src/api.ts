export async function api<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  const response = await fetch("/api" + path, {
    method,
    credentials: "same-origin",
    headers: method === "GET" ? {} : { "Content-Type": "application/json", "X-Discavium-Write": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) throw new Error(response.status + " " + (await response.text()).trim());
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
