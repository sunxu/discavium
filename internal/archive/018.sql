-- 仅批次幂等凭据及既有字段/模式历史引用，不复制当前值或全库快照。
CREATE TABLE metadata_batch (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER NOT NULL REFERENCES release(id),
    request_key TEXT NOT NULL UNIQUE CHECK(length(request_key) BETWEEN 16 AND 128),
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    preview_token TEXT NOT NULL CHECK(length(preview_token)=64),
    request_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
CREATE INDEX ix_metadata_batch_release ON metadata_batch(release_id,id);
CREATE TABLE metadata_batch_item (
    batch_id INTEGER NOT NULL REFERENCES metadata_batch(id),
    track_id INTEGER NOT NULL REFERENCES release_track(id),
    before_value_id INTEGER REFERENCES metadata_change(id),
    after_value_id INTEGER REFERENCES metadata_change(id),
    before_mode_id INTEGER REFERENCES metadata_mode_change(id),
    after_mode_id INTEGER REFERENCES metadata_mode_change(id),
    PRIMARY KEY(batch_id,track_id)
);
