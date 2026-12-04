-- 明确采用的原始署名文字；Artist 身份仍是用户选择。
ALTER TABLE release_artist_credit ADD COLUMN source_track_id INTEGER REFERENCES release_track(id);
ALTER TABLE release_artist_credit ADD COLUMN source_member_id INTEGER REFERENCES archive_member(id);
ALTER TABLE release_artist_credit ADD COLUMN source_version_id INTEGER REFERENCES content_version(id);
ALTER TABLE release_artist_credit ADD COLUMN source_selections_json TEXT CHECK(
    (source_track_id IS NULL AND source_member_id IS NULL AND source_version_id IS NULL AND source_selections_json IS NULL)
    OR (source_track_id IS NOT NULL AND source_member_id IS NOT NULL AND source_version_id IS NOT NULL AND source_selections_json IS NOT NULL)
);

-- 明确采用的原始署名文字；Artist 身份仍是用户选择。
ALTER TABLE track_artist_credit ADD COLUMN source_track_id INTEGER REFERENCES release_track(id);
ALTER TABLE track_artist_credit ADD COLUMN source_member_id INTEGER REFERENCES archive_member(id);
ALTER TABLE track_artist_credit ADD COLUMN source_version_id INTEGER REFERENCES content_version(id);
ALTER TABLE track_artist_credit ADD COLUMN source_selections_json TEXT CHECK(
    (source_track_id IS NULL AND source_member_id IS NULL AND source_version_id IS NULL AND source_selections_json IS NULL)
    OR (source_track_id IS NOT NULL AND source_member_id IS NOT NULL AND source_version_id IS NOT NULL AND source_selections_json IS NOT NULL)
);
