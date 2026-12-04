-- 仅给实际采用事件增加固定来源，不补造旧历史。
ALTER TABLE metadata_change ADD COLUMN source_track_id INTEGER REFERENCES release_track(id);
ALTER TABLE metadata_change ADD COLUMN source_member_id INTEGER REFERENCES archive_member(id);
ALTER TABLE metadata_change ADD COLUMN source_version_id INTEGER REFERENCES content_version(id);
ALTER TABLE metadata_change ADD COLUMN source_selections_json TEXT CHECK(
    (source_track_id IS NULL AND source_member_id IS NULL AND source_version_id IS NULL AND source_selections_json IS NULL)
    OR (source_track_id IS NOT NULL AND source_member_id IS NOT NULL AND source_version_id IS NOT NULL AND source_selections_json IS NOT NULL)
);
