CREATE TABLE storage_rebind (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    storage_id INTEGER NOT NULL REFERENCES storage_location(id),
    previous_root_path TEXT NOT NULL,
    new_root_path TEXT NOT NULL,
    root_key TEXT NOT NULL,
    confirmed_at TEXT NOT NULL,
    CHECK(previous_root_path<>new_root_path)
);
CREATE INDEX ix_storage_rebind_storage ON storage_rebind(storage_id,id);
