CREATE TABLE artist (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 4096)
);
CREATE TABLE release_group (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL CHECK(length(trim(title)) BETWEEN 1 AND 4096)
);
CREATE TABLE release (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id INTEGER REFERENCES release_group(id),
    title TEXT NOT NULL CHECK(length(trim(title)) BETWEEN 1 AND 4096),
    edition TEXT CHECK(length(trim(edition)) BETWEEN 1 AND 4096)
);
CREATE INDEX ix_release_group ON release(group_id,id);
CREATE TABLE disc (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER NOT NULL REFERENCES release(id),
    number INTEGER CHECK(number > 0),
    raw_number TEXT CHECK(length(raw_number) BETWEEN 1 AND 4096)
);
CREATE INDEX ix_disc_release ON disc(release_id,id);
CREATE UNIQUE INDEX uq_disc_number ON disc(release_id,number) WHERE number IS NOT NULL;
CREATE TABLE release_track (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    disc_id INTEGER NOT NULL REFERENCES disc(id),
    number INTEGER CHECK(number > 0),
    raw_number TEXT CHECK(length(raw_number) BETWEEN 1 AND 4096),
    title TEXT CHECK(length(trim(title)) BETWEEN 1 AND 4096)
);
CREATE INDEX ix_track_disc ON release_track(disc_id,id);
CREATE UNIQUE INDEX uq_track_number ON release_track(disc_id,number) WHERE number IS NOT NULL;
CREATE TABLE recording (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL CHECK(length(trim(title)) BETWEEN 1 AND 4096)
);
