-- v0.5 全新库：有限双来源确认及身份，不迁移旧专用表。
CREATE TABLE external_confirmation (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    request_key TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    namespace TEXT NOT NULL CHECK(namespace IN ('musicbrainz','discogs')),
    operation TEXT NOT NULL CHECK(operation IN ('import','bind','adopt')),
    external_release_id TEXT NOT NULL CHECK(((namespace='musicbrainz' AND length(external_release_id)=36 AND substr(external_release_id,9,1)='-' AND substr(external_release_id,14,1)='-' AND substr(external_release_id,19,1)='-' AND substr(external_release_id,24,1)='-' AND length(replace(external_release_id,'-',''))=32 AND replace(external_release_id,'-','') NOT GLOB '*[^0-9a-f]*' AND external_release_id<>'00000000-0000-0000-0000-000000000000') OR (namespace='discogs' AND CAST(external_release_id AS INTEGER)>0 AND CAST(CAST(external_release_id AS INTEGER) AS TEXT)=external_release_id))),
    release_id INTEGER NOT NULL REFERENCES release(id),
    license TEXT NOT NULL CHECK(license='CC0-1.0'),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL,
    UNIQUE(request_key,namespace,operation),
    UNIQUE(request_key,release_id,external_release_id)
);
CREATE UNIQUE INDEX external_confirmation_import_release ON external_confirmation(namespace,release_id) WHERE operation='import';
CREATE UNIQUE INDEX external_confirmation_import_source ON external_confirmation(namespace,external_release_id) WHERE operation='import';
CREATE INDEX external_confirmation_release ON external_confirmation(namespace,operation,release_id,id);

CREATE TABLE external_identity (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    namespace TEXT NOT NULL CHECK(namespace IN ('musicbrainz','discogs')),
    object_type TEXT NOT NULL CHECK(object_type IN ('artist','release_group','release','track','recording')),
    external_id TEXT NOT NULL CHECK(((namespace='musicbrainz' AND length(external_id)=36 AND substr(external_id,9,1)='-' AND substr(external_id,14,1)='-' AND substr(external_id,19,1)='-' AND substr(external_id,24,1)='-' AND length(replace(external_id,'-',''))=32 AND replace(external_id,'-','') NOT GLOB '*[^0-9a-f]*' AND external_id<>'00000000-0000-0000-0000-000000000000') OR (namespace='discogs' AND CAST(external_id AS INTEGER)>0 AND CAST(CAST(external_id AS INTEGER) AS TEXT)=external_id))),
    artist_id INTEGER REFERENCES artist(id),
    group_id INTEGER REFERENCES release_group(id),
    release_id INTEGER REFERENCES release(id),
    track_id INTEGER REFERENCES release_track(id),
    recording_id INTEGER REFERENCES recording(id),
    request_key TEXT NOT NULL,
    operation TEXT NOT NULL CHECK(operation IN ('import','bind')),
    ended_at TEXT,
    FOREIGN KEY(request_key,namespace,operation) REFERENCES external_confirmation(request_key,namespace,operation),
    FOREIGN KEY(request_key,release_id,external_id) REFERENCES external_confirmation(request_key,release_id,external_release_id),
    CHECK((artist_id IS NOT NULL)+(group_id IS NOT NULL)+(release_id IS NOT NULL)+(track_id IS NOT NULL)+(recording_id IS NOT NULL)=1),
    CHECK((object_type='artist' AND artist_id IS NOT NULL) OR
          (object_type='release_group' AND group_id IS NOT NULL) OR
          (object_type='release' AND release_id IS NOT NULL) OR
          (object_type='track' AND track_id IS NOT NULL) OR
          (object_type='recording' AND recording_id IS NOT NULL)),
    CHECK(namespace='musicbrainz' OR object_type IN ('artist','release')),
    CHECK(operation='import' OR object_type='release'),
    CHECK(ended_at IS NULL OR operation='bind')
);
CREATE UNIQUE INDEX external_identity_active_source ON external_identity(namespace,object_type,external_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX external_identity_active_release ON external_identity(namespace,release_id) WHERE object_type='release' AND ended_at IS NULL;
CREATE UNIQUE INDEX external_identity_binding_receipt ON external_identity(request_key) WHERE operation='bind';
