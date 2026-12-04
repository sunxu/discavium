-- 原图内容全库按 SHA-256 共享；封面选择仅归属于具体发行版或曲目。
CREATE TABLE cover_image (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sha256 TEXT NOT NULL UNIQUE CHECK(length(sha256)=64),
    mime TEXT NOT NULL CHECK(mime IN ('image/jpeg','image/png')),
    width INTEGER NOT NULL CHECK(width>0),
    height INTEGER NOT NULL CHECK(height>0 AND width*height<=40000000),
    byte_length INTEGER NOT NULL CHECK(byte_length BETWEEN 1 AND 8388608),
    body BLOB NOT NULL CHECK(length(body)=byte_length)
);
CREATE TABLE cover_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER REFERENCES release(id),
    track_id INTEGER REFERENCES release_track(id),
    mode TEXT NOT NULL CHECK(mode IN ('selected','cleared','default')),
    image_id INTEGER REFERENCES cover_image(id),
    source_kind TEXT CHECK(source_kind IN ('upload','embedded','directory')),
    restored_from_id INTEGER REFERENCES cover_change(id),
    changed_at TEXT NOT NULL,
    CHECK((release_id IS NOT NULL)+(track_id IS NOT NULL)=1),
    CHECK((mode='selected' AND image_id IS NOT NULL AND source_kind IS NOT NULL)
       OR (mode!='selected' AND image_id IS NULL AND source_kind IS NULL))
);
CREATE INDEX ix_cover_release ON cover_change(release_id,id);
CREATE INDEX ix_cover_track ON cover_change(track_id,id);
