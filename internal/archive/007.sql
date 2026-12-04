CREATE TABLE archive_release_link (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    archive_id INTEGER NOT NULL REFERENCES archive(id),
    release_id INTEGER NOT NULL REFERENCES release(id),
    coverage TEXT NOT NULL CHECK(coverage IN ('unknown','partial','whole')),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX uq_archive_release_active ON archive_release_link(archive_id,release_id) WHERE ended_at IS NULL;
CREATE INDEX ix_archive_release_release ON archive_release_link(release_id,id);

CREATE TABLE audio_asset (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    content_version_id INTEGER NOT NULL REFERENCES content_version(id),
    start_frame INTEGER NOT NULL CHECK(start_frame >= 0),
    end_frame INTEGER NOT NULL CHECK(end_frame > start_frame),
    UNIQUE(content_version_id,start_frame,end_frame)
);
CREATE TABLE track_asset_link (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    track_id INTEGER NOT NULL REFERENCES release_track(id),
    asset_id INTEGER NOT NULL REFERENCES audio_asset(id),
    archive_release_link_id INTEGER NOT NULL REFERENCES archive_release_link(id),
    archive_member_id INTEGER NOT NULL REFERENCES archive_member(id),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX uq_track_asset_active ON track_asset_link(track_id,asset_id,archive_release_link_id,archive_member_id) WHERE ended_at IS NULL;
CREATE INDEX ix_track_asset_track ON track_asset_link(track_id,id);
CREATE TABLE track_recording_link (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    track_id INTEGER NOT NULL REFERENCES release_track(id),
    recording_id INTEGER NOT NULL REFERENCES recording(id),
    position INTEGER NOT NULL CHECK(position > 0),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX uq_track_recording_position ON track_recording_link(track_id,position) WHERE ended_at IS NULL;
CREATE INDEX ix_track_recording_track ON track_recording_link(track_id,id);
