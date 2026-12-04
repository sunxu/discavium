CREATE TABLE file_verification (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    binding_id INTEGER NOT NULL REFERENCES location_binding(id),
    scan_id INTEGER NOT NULL REFERENCES scan_run(id),
    algorithm TEXT NOT NULL CHECK(algorithm='sha256'),
    digest TEXT NOT NULL CHECK(length(digest)=64),
    byte_length INTEGER NOT NULL CHECK(byte_length>=0),
    observed_at TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK(outcome IN ('baseline','match','conflict'))
);
CREATE INDEX ix_verification_binding ON file_verification(binding_id,id);
