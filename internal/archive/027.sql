CREATE TABLE local_match_confirmation (
    request_key TEXT PRIMARY KEY NOT NULL,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    archive_release_link_id INTEGER NOT NULL REFERENCES archive_release_link(id),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
CREATE INDEX idx_local_match_link ON local_match_confirmation(archive_release_link_id);
