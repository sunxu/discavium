ALTER TABLE release ADD COLUMN disc_total INTEGER CHECK(disc_total > 0);
ALTER TABLE disc ADD COLUMN track_total INTEGER CHECK(track_total > 0);
ALTER TABLE release ADD COLUMN genres_json TEXT;
ALTER TABLE release ADD COLUMN composers_json TEXT;
ALTER TABLE release ADD COLUMN comment TEXT CHECK(length(trim(comment)) BETWEEN 1 AND 4096);
ALTER TABLE release_track ADD COLUMN genres_json TEXT;
ALTER TABLE release_track ADD COLUMN composers_json TEXT;
ALTER TABLE release_track ADD COLUMN comment TEXT CHECK(length(trim(comment)) BETWEEN 1 AND 4096);

-- 声明总数与登记数量独立；既有创建、编辑及审核录入路径同样受约束。
CREATE TRIGGER release_disc_total_update BEFORE UPDATE OF disc_total ON release
WHEN NEW.disc_total IS NOT NULL AND EXISTS (
    SELECT 1 FROM disc WHERE release_id=NEW.id AND number>NEW.disc_total
)
BEGIN
    SELECT RAISE(ABORT, 'disc number exceeds declared total');
END;
CREATE TRIGGER disc_number_insert BEFORE INSERT ON disc
WHEN NEW.number > (SELECT disc_total FROM release WHERE id=NEW.release_id)
BEGIN
    SELECT RAISE(ABORT, 'disc number exceeds declared total');
END;
CREATE TRIGGER disc_number_update BEFORE UPDATE OF number,release_id ON disc
WHEN NEW.number > (SELECT disc_total FROM release WHERE id=NEW.release_id)
BEGIN
    SELECT RAISE(ABORT, 'disc number exceeds declared total');
END;
CREATE TRIGGER disc_track_total_update BEFORE UPDATE OF track_total ON disc
WHEN NEW.track_total IS NOT NULL AND EXISTS (
    SELECT 1 FROM release_track WHERE disc_id=NEW.id AND number>NEW.track_total
)
BEGIN
    SELECT RAISE(ABORT, 'track number exceeds declared total');
END;
CREATE TRIGGER track_number_insert BEFORE INSERT ON release_track
WHEN NEW.number > (SELECT track_total FROM disc WHERE id=NEW.disc_id)
BEGIN
    SELECT RAISE(ABORT, 'track number exceeds declared total');
END;
CREATE TRIGGER track_number_update BEFORE UPDATE OF number,disc_id ON release_track
WHEN NEW.number > (SELECT track_total FROM disc WHERE id=NEW.disc_id)
BEGIN
    SELECT RAISE(ABORT, 'track number exceeds declared total');
END;

-- 仅为发行资料的有限字段保存历史；当前权威值仍在所属实体。
CREATE TABLE metadata_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER REFERENCES release(id),
    disc_id INTEGER REFERENCES disc(id),
    track_id INTEGER REFERENCES release_track(id),
    field TEXT NOT NULL CHECK(field IN ('declared_total','genres','composers','comment')),
    previous_json TEXT NOT NULL,
    value_json TEXT NOT NULL,
    changed_at TEXT NOT NULL,
    CHECK((release_id IS NOT NULL)+(disc_id IS NOT NULL)+(track_id IS NOT NULL)=1),
    CHECK((field='declared_total' AND track_id IS NULL) OR (field!='declared_total' AND disc_id IS NULL))
);
CREATE INDEX ix_metadata_change_release ON metadata_change(release_id,id);
CREATE INDEX ix_metadata_change_disc ON metadata_change(disc_id,id);
CREATE INDEX ix_metadata_change_track ON metadata_change(track_id,id);
