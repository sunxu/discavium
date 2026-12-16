-- Schema 41：收藏意愿、范围变更回执与独立目录证据；仅全新管理库初始化。
ALTER TABLE artist_management ADD COLUMN paused INTEGER NOT NULL DEFAULT 0 CHECK(paused IN(0,1));
ALTER TABLE artist_catalog_group ADD COLUMN official_evidence_at TEXT;
CREATE INDEX artist_catalog_group_by_group ON artist_catalog_group(group_id,artist_id);
CREATE TABLE artist_scope_exception (
 artist_id INTEGER NOT NULL REFERENCES artist(id),
 group_id INTEGER NOT NULL REFERENCES release_group(id),
 PRIMARY KEY(artist_id,group_id)
);
CREATE TABLE collection_manual_target (
 target_key TEXT PRIMARY KEY,
 group_id INTEGER REFERENCES release_group(id),
 release_id INTEGER REFERENCES release(id),
 active INTEGER NOT NULL CHECK(active IN(0,1)),
 CHECK((group_id IS NOT NULL AND release_id IS NULL AND target_key='g:'||group_id)
 OR (release_id IS NOT NULL AND group_id IS NULL AND target_key='r:'||release_id))
);
CREATE TABLE collection_intent_receipt (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 request_key TEXT NOT NULL UNIQUE,
 evidence_key TEXT NOT NULL CHECK(length(evidence_key)=64 AND evidence_key NOT GLOB '*[^0-9a-f]*'),
 operation TEXT NOT NULL CHECK(operation IN('scope','manual')),
 request_json TEXT NOT NULL CHECK(json_valid(request_json)),
 result_json TEXT NOT NULL CHECK(json_valid(result_json)),
 confirmed_at TEXT NOT NULL
);
CREATE TRIGGER collection_intent_receipt_fixed BEFORE UPDATE ON collection_intent_receipt
BEGIN SELECT RAISE(ABORT,'collection intent receipt immutable'); END;
CREATE TRIGGER collection_intent_receipt_keep BEFORE DELETE ON collection_intent_receipt
BEGIN SELECT RAISE(ABORT,'collection intent receipt history'); END;
