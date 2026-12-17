-- 同一独立证据可通过明确重新确认拥有新的物理关系。旧关系和回执保持不变。
DROP TRIGGER collection_evidence_review_event_fixed;
DROP TRIGGER collection_evidence_review_event_keep;
DROP INDEX collection_evidence_review_history;
ALTER TABLE collection_evidence_review_event RENAME TO collection_evidence_review_event_prior;
CREATE TABLE collection_evidence_review_event (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 evidence_id INTEGER NOT NULL REFERENCES track_asset_link(id),
 action TEXT NOT NULL CHECK(action IN ('reopen','exclude','recheck','undo')),
 request_key TEXT NOT NULL UNIQUE,
 confirmed_at TEXT NOT NULL
);
INSERT INTO collection_evidence_review_event(id,evidence_id,action,request_key,confirmed_at)
 SELECT id,evidence_id,action,request_key,confirmed_at FROM collection_evidence_review_event_prior;
DROP TABLE collection_evidence_review_event_prior;
CREATE INDEX collection_evidence_review_history ON collection_evidence_review_event(evidence_id,id DESC);
CREATE TRIGGER collection_evidence_review_event_fixed BEFORE UPDATE ON collection_evidence_review_event
BEGIN SELECT RAISE(ABORT,'evidence review event immutable'); END;
CREATE TRIGGER collection_evidence_review_event_keep BEFORE DELETE ON collection_evidence_review_event
BEGIN SELECT RAISE(ABORT,'evidence review history'); END;
CREATE TABLE collection_evidence_recheck (
 event_id INTEGER PRIMARY KEY REFERENCES collection_evidence_review_event(id),
 evidence_id INTEGER NOT NULL REFERENCES track_asset_link(id),
 new_anchor_id INTEGER NOT NULL UNIQUE REFERENCES track_asset_link(id),
 CHECK(new_anchor_id <> evidence_id)
);
CREATE INDEX collection_evidence_recheck_latest ON collection_evidence_recheck(evidence_id,event_id DESC);
CREATE TRIGGER collection_evidence_recheck_fixed BEFORE UPDATE ON collection_evidence_recheck
BEGIN SELECT RAISE(ABORT,'evidence recheck immutable'); END;
CREATE TRIGGER collection_evidence_recheck_keep BEFORE DELETE ON collection_evidence_recheck
BEGIN SELECT RAISE(ABORT,'evidence recheck history'); END;
