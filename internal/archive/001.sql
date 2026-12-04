CREATE TABLE storage_location (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    root_path TEXT NOT NULL UNIQUE,
    root_key TEXT NOT NULL UNIQUE,
    scan_state TEXT NOT NULL DEFAULT 'never',
    last_scan_at TEXT
);
CREATE TABLE original_file (
    id INTEGER PRIMARY KEY AUTOINCREMENT
);
CREATE TABLE content_version (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    original_file_id INTEGER NOT NULL REFERENCES original_file(id),
    byte_length INTEGER NOT NULL CHECK(byte_length >= 0),
    mtime_ns INTEGER NOT NULL,
    observed_key TEXT NOT NULL,
    format TEXT NOT NULL,
    parse_state TEXT NOT NULL,
    metadata_json TEXT,
    parse_error TEXT,
    UNIQUE(original_file_id,id)
);
CREATE TABLE file_location (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    storage_id INTEGER NOT NULL REFERENCES storage_location(id),
    relative_path TEXT NOT NULL,
    path_key TEXT NOT NULL,
    retired_at TEXT
);
CREATE UNIQUE INDEX uq_location_active_path ON file_location(storage_id,path_key) WHERE retired_at IS NULL;
CREATE TABLE scan_run (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    storage_id INTEGER NOT NULL REFERENCES storage_location(id),
    started_at TEXT NOT NULL,
    finished_at TEXT,
    state TEXT NOT NULL,
    error TEXT
);
CREATE TABLE location_binding (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    location_id INTEGER NOT NULL REFERENCES file_location(id),
    original_file_id INTEGER NOT NULL REFERENCES original_file(id),
    version_id INTEGER NOT NULL,
    ended_at TEXT,
    last_seen_scan INTEGER NOT NULL REFERENCES scan_run(id),
    observation_state TEXT NOT NULL,
    FOREIGN KEY(original_file_id,version_id) REFERENCES content_version(original_file_id,id)
);
CREATE UNIQUE INDEX uq_location_current_binding ON location_binding(location_id) WHERE ended_at IS NULL;
CREATE INDEX ix_binding_version ON location_binding(version_id);
CREATE INDEX ix_version_file ON content_version(original_file_id);
CREATE UNIQUE INDEX uq_running_scan ON scan_run(storage_id) WHERE state='running';
CREATE TABLE archive (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(length(trim(name)) > 0),
    source_kind TEXT NOT NULL DEFAULT 'unknown',
    created_at TEXT NOT NULL
);
CREATE TABLE archive_member (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    archive_id INTEGER NOT NULL REFERENCES archive(id),
    original_file_id INTEGER NOT NULL REFERENCES original_file(id),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX uq_active_archive_member ON archive_member(archive_id,original_file_id) WHERE ended_at IS NULL;
CREATE INDEX ix_archive_member_file ON archive_member(original_file_id);
