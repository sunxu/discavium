ALTER TABLE release ADD COLUMN release_date TEXT;
ALTER TABLE release ADD COLUMN label TEXT CHECK(length(trim(label)) BETWEEN 1 AND 4096);
ALTER TABLE release ADD COLUMN catalog_number TEXT CHECK(length(trim(catalog_number)) BETWEEN 1 AND 4096);

CREATE TABLE tag_import (
    request_key TEXT PRIMARY KEY NOT NULL,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    archive_id INTEGER NOT NULL REFERENCES archive(id),
    release_id INTEGER NOT NULL UNIQUE REFERENCES release(id),
    confirmed_at TEXT NOT NULL
);
CREATE TABLE tag_import_source (
    track_id INTEGER PRIMARY KEY REFERENCES release_track(id),
    request_key TEXT NOT NULL REFERENCES tag_import(request_key),
    archive_member_id INTEGER NOT NULL REFERENCES archive_member(id),
    content_version_id INTEGER NOT NULL REFERENCES content_version(id),
    UNIQUE(request_key,archive_member_id)
);
