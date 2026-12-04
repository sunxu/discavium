ALTER TABLE cover_change ADD COLUMN source_location_id INTEGER REFERENCES file_location(id);
ALTER TABLE cover_change ADD COLUMN source_member_id INTEGER REFERENCES archive_member(id);
ALTER TABLE cover_change ADD COLUMN source_version_id INTEGER REFERENCES content_version(id);
ALTER TABLE cover_change ADD COLUMN source_track_id INTEGER REFERENCES release_track(id);
ALTER TABLE cover_change ADD COLUMN picture_index INTEGER CHECK(
    (coalesce(source_kind,'') NOT IN ('embedded','directory') AND source_location_id IS NULL AND source_member_id IS NULL AND source_version_id IS NULL AND source_track_id IS NULL AND picture_index IS NULL)
    OR (source_kind='directory' AND source_location_id IS NOT NULL AND source_member_id IS NOT NULL AND source_version_id IS NOT NULL AND source_track_id IS NULL AND picture_index IS NULL)
    OR (source_kind='embedded' AND source_location_id IS NOT NULL AND source_member_id IS NOT NULL AND source_version_id IS NOT NULL AND source_track_id IS NOT NULL AND picture_index IS NOT NULL AND picture_index>=0)
);
