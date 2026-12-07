-- 只保存明确审核的参考清单修订，不保存可从现有关联推导的收藏覆盖事实。
CREATE TABLE collection_reference (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER NOT NULL REFERENCES release(id),
    request_key TEXT NOT NULL UNIQUE,
    preview_json TEXT NOT NULL CHECK(length(preview_json) BETWEEN 1 AND 4194304),
    confirmed_at TEXT NOT NULL
);
CREATE INDEX collection_reference_history ON collection_reference(release_id,id);
