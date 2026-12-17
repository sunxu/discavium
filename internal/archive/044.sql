-- 独立证据排除回执：固定请求、事务结果和历史不可更改。
CREATE TABLE collection_evidence_receipt (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 request_key TEXT NOT NULL UNIQUE,
 release_id INTEGER NOT NULL REFERENCES release(id),
 request_json TEXT NOT NULL CHECK(json_valid(request_json)),
 result_json TEXT NOT NULL CHECK(json_valid(result_json)),
 confirmed_at TEXT NOT NULL
);
CREATE TRIGGER collection_evidence_receipt_fixed BEFORE UPDATE ON collection_evidence_receipt
BEGIN SELECT RAISE(ABORT,'collection evidence receipt immutable'); END;
CREATE TRIGGER collection_evidence_receipt_keep BEFORE DELETE ON collection_evidence_receipt
BEGIN SELECT RAISE(ABORT,'collection evidence history'); END;
