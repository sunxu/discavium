-- 目录确认可能改变动态来源。以已冻结目录回执绑定独立历史事件。
CREATE TABLE collection_directory_source_event (
 snapshot_id INTEGER NOT NULL REFERENCES artist_directory_snapshot(id),
 artist_id INTEGER NOT NULL REFERENCES artist(id),
 group_id INTEGER NOT NULL REFERENCES release_group(id),
 active INTEGER NOT NULL CHECK(active IN(0,1)),
 PRIMARY KEY(snapshot_id,artist_id,group_id)
);
CREATE INDEX collection_directory_source_event_group ON collection_directory_source_event(group_id,snapshot_id);
CREATE TRIGGER collection_directory_source_event_fixed BEFORE UPDATE ON collection_directory_source_event
BEGIN SELECT RAISE(ABORT,'collection directory source event immutable'); END;
CREATE TRIGGER collection_directory_source_event_keep BEFORE DELETE ON collection_directory_source_event
BEGIN SELECT RAISE(ABORT,'collection directory source event history'); END;
