-- 档案来源分类及持有事实独立于发行归属、文件位置和可播放状态。
ALTER TABLE archive ADD COLUMN collection_state TEXT NOT NULL DEFAULT 'unknown'
    CHECK(collection_state IN ('unknown','held','former','lost'));

CREATE TABLE archive_collection_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    archive_id INTEGER NOT NULL REFERENCES archive(id),
    previous_source_kind TEXT NOT NULL CHECK(previous_source_kind IN ('unknown','rip','digital')),
    source_kind TEXT NOT NULL CHECK(source_kind IN ('unknown','rip','digital')),
    previous_state TEXT NOT NULL CHECK(previous_state IN ('unknown','held','former','lost')),
    collection_state TEXT NOT NULL CHECK(collection_state IN ('unknown','held','former','lost')),
    changed_at TEXT NOT NULL
);
CREATE INDEX ix_archive_collection_change ON archive_collection_change(archive_id,id);
