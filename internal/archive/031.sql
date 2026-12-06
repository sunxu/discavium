-- 跨发行明确集合，仅编组既有父级批次，不复制字段历史。
CREATE TABLE metadata_release_batch (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    request_key TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    preview_token TEXT NOT NULL CHECK(length(preview_token)=64),
    request_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL,
    restored_at TEXT
);
CREATE TABLE metadata_release_batch_member (
    release_batch_id INTEGER NOT NULL REFERENCES metadata_release_batch(id),
    batch_id INTEGER NOT NULL UNIQUE REFERENCES metadata_batch(id),
    PRIMARY KEY(release_batch_id,batch_id)
);
