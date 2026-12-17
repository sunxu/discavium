-- 未归版证据独立于具体发行版关系和收藏事实。
CREATE TABLE collection_group_candidate (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 group_id INTEGER NOT NULL REFERENCES release_group(id),
 archive_id INTEGER NOT NULL REFERENCES archive(id),
 UNIQUE(group_id,archive_id)
);
CREATE TABLE collection_group_candidate_event (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 candidate_id INTEGER NOT NULL REFERENCES collection_group_candidate(id),
 action TEXT NOT NULL CHECK(action IN ('register','exclude','reopen','resolve')),
 link_id INTEGER REFERENCES archive_release_link(id),
 request_key TEXT NOT NULL UNIQUE,
 evidence_key TEXT NOT NULL CHECK(length(evidence_key)=64),
 preview_json TEXT NOT NULL CHECK(json_valid(preview_json)),
 result_json TEXT NOT NULL CHECK(json_valid(result_json)),
 confirmed_at TEXT NOT NULL
);
CREATE INDEX collection_group_candidate_event_history ON collection_group_candidate_event(candidate_id,id DESC);
CREATE TRIGGER collection_group_candidate_fixed BEFORE UPDATE ON collection_group_candidate
BEGIN SELECT RAISE(ABORT,'candidate immutable'); END;
CREATE TRIGGER collection_group_candidate_keep BEFORE DELETE ON collection_group_candidate
BEGIN SELECT RAISE(ABORT,'candidate history'); END;
CREATE TRIGGER collection_group_event_fixed BEFORE UPDATE ON collection_group_candidate_event
BEGIN SELECT RAISE(ABORT,'candidate event immutable'); END;
CREATE TRIGGER collection_group_event_keep BEFORE DELETE ON collection_group_candidate_event
BEGIN SELECT RAISE(ABORT,'candidate event history'); END;
CREATE VIEW collection_group_candidate_current AS
 SELECT c.id,c.group_id,c.archive_id,e.id AS event_id,e.action,e.link_id,e.confirmed_at,
 CASE WHEN e.action='exclude' THEN 'rejected'
      WHEN e.action='resolve' AND EXISTS(
        SELECT 1 FROM archive_release_link ar JOIN release r ON r.id=ar.release_id
        WHERE ar.id=e.link_id AND ar.archive_id=c.archive_id AND ar.ended_at IS NULL AND r.group_id=c.group_id
      ) THEN 'resolved'
      ELSE 'pending' END AS state
 FROM collection_group_candidate c JOIN collection_group_candidate_event e
 ON e.id=(SELECT max(x.id) FROM collection_group_candidate_event x WHERE x.candidate_id=c.id);
