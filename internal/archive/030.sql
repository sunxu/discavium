-- 明确审核已有发行版的精确外部身份；独立于新发行导入凭据。
CREATE TABLE musicbrainz_release_binding (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    request_key TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    release_id INTEGER NOT NULL REFERENCES release(id),
    external_release_id TEXT NOT NULL CHECK(length(external_release_id)=36),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX musicbrainz_binding_active_release ON musicbrainz_release_binding(release_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX musicbrainz_binding_active_external ON musicbrainz_release_binding(external_release_id) WHERE ended_at IS NULL;
CREATE INDEX musicbrainz_binding_history ON musicbrainz_release_binding(release_id,id);
