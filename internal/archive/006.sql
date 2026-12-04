CREATE TABLE release_group_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER NOT NULL REFERENCES release(id),
    previous_group_id INTEGER REFERENCES release_group(id),
    new_group_id INTEGER REFERENCES release_group(id),
    confirmed_at TEXT NOT NULL,
    CHECK(previous_group_id IS NOT new_group_id)
);
CREATE INDEX ix_release_group_change ON release_group_change(release_id,id);

CREATE TABLE release_artist_credit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER NOT NULL REFERENCES release(id),
    artist_id INTEGER NOT NULL REFERENCES artist(id),
    position INTEGER NOT NULL CHECK(position > 0),
    credited_name TEXT NOT NULL CHECK(length(trim(credited_name)) BETWEEN 1 AND 4096),
    role TEXT CHECK(length(trim(role)) BETWEEN 1 AND 4096),
    join_phrase TEXT NOT NULL CHECK(length(join_phrase) <= 4096),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX uq_release_artist_credit_position ON release_artist_credit(release_id,position) WHERE ended_at IS NULL;

CREATE TABLE track_artist_credit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    track_id INTEGER NOT NULL REFERENCES release_track(id),
    artist_id INTEGER NOT NULL REFERENCES artist(id),
    position INTEGER NOT NULL CHECK(position > 0),
    credited_name TEXT NOT NULL CHECK(length(trim(credited_name)) BETWEEN 1 AND 4096),
    role TEXT CHECK(length(trim(role)) BETWEEN 1 AND 4096),
    join_phrase TEXT NOT NULL CHECK(length(join_phrase) <= 4096),
    confirmed_at TEXT NOT NULL,
    ended_at TEXT
);
CREATE UNIQUE INDEX uq_track_artist_credit_position ON track_artist_credit(track_id,position) WHERE ended_at IS NULL;
