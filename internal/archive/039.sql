-- 仅供 Schema 39 独立新空库初始化；不开放既有库迁移。
-- 首选是按真实发行组维护的可空管理事实，与音频资产、投影缓存分离。
CREATE TABLE release_preference_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id INTEGER NOT NULL REFERENCES release_group(id),
    previous_release_id INTEGER REFERENCES release(id),
    release_id INTEGER REFERENCES release(id),
    reason TEXT NOT NULL CHECK(reason IN ('user','regroup')),
    confirmed_at TEXT NOT NULL,
    CHECK(previous_release_id IS NOT release_id)
);
CREATE INDEX ix_release_preference_group ON release_preference_change(group_id,id DESC);

CREATE TRIGGER release_preference_insert_guard
BEFORE INSERT ON release_preference_change
BEGIN
    SELECT CASE WHEN NEW.previous_release_id IS NOT (
        SELECT release_id FROM release_preference_change
        WHERE group_id=NEW.group_id ORDER BY id DESC LIMIT 1
    ) THEN RAISE(ABORT,'stale release preference') END;
    SELECT CASE WHEN NEW.release_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM release WHERE id=NEW.release_id AND group_id=NEW.group_id
    ) THEN RAISE(ABORT,'release preference group mismatch') END;
END;

-- 改正归组时仅解除旧组偏好，保留历史，不转移到新组。
CREATE TRIGGER release_preference_regroup
AFTER UPDATE OF group_id ON release
WHEN OLD.group_id IS NOT NULL AND OLD.group_id IS NOT NEW.group_id
BEGIN
    INSERT INTO release_preference_change(group_id,previous_release_id,release_id,reason,confirmed_at)
    SELECT OLD.group_id,OLD.id,NULL,'regroup',strftime('%Y-%m-%dT%H:%M:%fZ','now')
    WHERE OLD.id IS (
        SELECT release_id FROM release_preference_change
        WHERE group_id=OLD.group_id ORDER BY id DESC LIMIT 1
    );
END;
