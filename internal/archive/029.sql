-- 外部采用凭据与已有字段历史同事务提交；管理值仍只存于业务实体。
CREATE TABLE musicbrainz_field_adoption (
    request_key TEXT PRIMARY KEY NOT NULL,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    release_id INTEGER NOT NULL REFERENCES release(id),
    external_release_id TEXT NOT NULL CHECK(length(external_release_id)=36),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
CREATE INDEX musicbrainz_field_adoption_release ON musicbrainz_field_adoption(release_id,confirmed_at,request_key);

ALTER TABLE metadata_change ADD COLUMN musicbrainz_request_key TEXT REFERENCES musicbrainz_field_adoption(request_key);
