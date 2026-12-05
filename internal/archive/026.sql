CREATE TABLE archive_creation (
    request_key TEXT PRIMARY KEY NOT NULL,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    archive_id INTEGER NOT NULL UNIQUE REFERENCES archive(id),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
