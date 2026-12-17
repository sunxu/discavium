-- 艺术家资料的明确逐字段采用与历史，独立于署名身份、目录、范围及收藏事实。
CREATE TABLE artist_profile_receipt (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 artist_id INTEGER NOT NULL REFERENCES artist(id),
 request_key TEXT NOT NULL UNIQUE,
 evidence_key TEXT NOT NULL CHECK(length(evidence_key)=64 AND evidence_key NOT GLOB '*[^0-9a-f]*'),
 request_json TEXT NOT NULL CHECK(json_valid(request_json)),
 result_json TEXT NOT NULL CHECK(json_valid(result_json)),
 source_json TEXT CHECK(source_json IS NULL OR json_valid(source_json)),
 confirmed_at TEXT NOT NULL
);
CREATE INDEX artist_profile_receipt_artist ON artist_profile_receipt(artist_id,id DESC);
CREATE TRIGGER artist_profile_receipt_fixed BEFORE UPDATE ON artist_profile_receipt
BEGIN SELECT RAISE(ABORT,'artist profile receipt immutable'); END;
CREATE TRIGGER artist_profile_receipt_keep BEFORE DELETE ON artist_profile_receipt
BEGIN SELECT RAISE(ABORT,'artist profile history'); END;
