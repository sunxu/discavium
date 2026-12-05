-- 仅记录经审核导入产生的身份，不代表外部与内部实体一般性一一对应。
CREATE TABLE musicbrainz_import (
    request_key TEXT PRIMARY KEY NOT NULL,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    external_release_id TEXT NOT NULL UNIQUE,
    release_id INTEGER NOT NULL UNIQUE REFERENCES release(id),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
CREATE TABLE musicbrainz_created_identity (
    namespace TEXT NOT NULL CHECK(namespace='musicbrainz'),
    object_type TEXT NOT NULL CHECK(object_type IN ('artist','release_group','release','track','recording')),
    external_id TEXT NOT NULL CHECK(length(external_id)=36),
    artist_id INTEGER REFERENCES artist(id),
    group_id INTEGER REFERENCES release_group(id),
    release_id INTEGER REFERENCES release(id),
    track_id INTEGER REFERENCES release_track(id),
    recording_id INTEGER REFERENCES recording(id),
    import_key TEXT NOT NULL REFERENCES musicbrainz_import(request_key),
    PRIMARY KEY(namespace,object_type,external_id),
    CHECK((artist_id IS NOT NULL)+(group_id IS NOT NULL)+(release_id IS NOT NULL)+(track_id IS NOT NULL)+(recording_id IS NOT NULL)=1),
    CHECK((object_type='artist' AND artist_id IS NOT NULL) OR
          (object_type='release_group' AND group_id IS NOT NULL) OR
          (object_type='release' AND release_id IS NOT NULL) OR
          (object_type='track' AND track_id IS NOT NULL) OR
          (object_type='recording' AND recording_id IS NOT NULL))
);
