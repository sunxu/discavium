-- 已排除证据可以单独重新进入待核查；不恢复已结束的音频关联。
CREATE TABLE collection_evidence_review_event (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 evidence_id INTEGER NOT NULL REFERENCES track_asset_link(id),
 action TEXT NOT NULL CHECK(action IN ('reopen','exclude')),
 request_key TEXT NOT NULL UNIQUE,
 confirmed_at TEXT NOT NULL
);
CREATE INDEX collection_evidence_review_history ON collection_evidence_review_event(evidence_id,id DESC);
CREATE TRIGGER collection_evidence_review_event_fixed BEFORE UPDATE ON collection_evidence_review_event
BEGIN SELECT RAISE(ABORT,'evidence review event immutable'); END;
CREATE TRIGGER collection_evidence_review_event_keep BEFORE DELETE ON collection_evidence_review_event
BEGIN SELECT RAISE(ABORT,'evidence review history'); END;
