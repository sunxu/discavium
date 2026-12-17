-- v0.5 全新库：有限双来源确认及身份，不迁移旧专用表。
CREATE TABLE external_confirmation (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    request_key TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    namespace TEXT NOT NULL CHECK(namespace IN ('musicbrainz','discogs')),
    operation TEXT NOT NULL CHECK(operation IN ('import','bind','adopt','map','recording')),
    external_release_id TEXT NOT NULL CHECK(((namespace='musicbrainz' AND length(external_release_id)=36 AND substr(external_release_id,9,1)='-' AND substr(external_release_id,14,1)='-' AND substr(external_release_id,19,1)='-' AND substr(external_release_id,24,1)='-' AND length(replace(external_release_id,'-',''))=32 AND replace(external_release_id,'-','') NOT GLOB '*[^0-9a-f]*' AND external_release_id<>'00000000-0000-0000-0000-000000000000') OR (namespace='discogs' AND CAST(external_release_id AS INTEGER)>0 AND CAST(CAST(external_release_id AS INTEGER) AS TEXT)=external_release_id))),
    release_id INTEGER NOT NULL REFERENCES release(id),
    license TEXT NOT NULL CHECK(license='CC0-1.0'),
    parent_binding_id INTEGER REFERENCES external_confirmation(id),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL,
    CHECK((operation='map' AND namespace='musicbrainz' AND parent_binding_id IS NOT NULL) OR (operation='recording' AND namespace='musicbrainz') OR (operation NOT IN ('map','recording') AND parent_binding_id IS NULL)),
    UNIQUE(request_key,namespace,operation),
    UNIQUE(request_key,release_id,external_release_id)
);
CREATE UNIQUE INDEX external_confirmation_import_release ON external_confirmation(namespace,release_id) WHERE operation='import';
CREATE UNIQUE INDEX external_confirmation_import_source ON external_confirmation(namespace,external_release_id) WHERE operation='import';
CREATE INDEX external_confirmation_release ON external_confirmation(namespace,operation,release_id,id);

-- 艺术家/发行组目录身份凭据独立于具体发行确认，不创建虚构的发行版。
CREATE TABLE catalog_identity_receipt (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    object_type TEXT NOT NULL CHECK(object_type IN ('artist','release_group')),
    external_id TEXT NOT NULL,
    artist_id INTEGER REFERENCES artist(id),
    group_id INTEGER REFERENCES release_group(id),
    source_json TEXT NOT NULL CHECK(json_valid(source_json) AND coalesce(json_extract(source_json,'$.id'),'')=external_id),
    source_hash TEXT NOT NULL CHECK(length(source_hash)=64 AND source_hash NOT GLOB '*[^0-9a-f]*'),
    fetched_at TEXT NOT NULL,
    confirmed_at TEXT NOT NULL,
    license TEXT NOT NULL CHECK(license='CC0-1.0'),
    CHECK((object_type='artist' AND artist_id IS NOT NULL AND group_id IS NULL)
       OR (object_type='release_group' AND group_id IS NOT NULL AND artist_id IS NULL))
);

CREATE INDEX catalog_identity_receipt_artist ON catalog_identity_receipt(artist_id,id);
CREATE INDEX catalog_identity_receipt_group ON catalog_identity_receipt(group_id,id);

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
    request_key TEXT,
    catalog_receipt_id INTEGER REFERENCES catalog_identity_receipt(id),
    operation TEXT NOT NULL CHECK(operation IN ('import','bind','map','recording','catalog')),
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
    CHECK((operation='catalog' AND namespace='musicbrainz' AND object_type IN ('artist','release_group')) OR operation='import' OR (operation='bind' AND object_type='release') OR (operation='map' AND namespace='musicbrainz' AND object_type='track') OR (operation='recording' AND namespace='musicbrainz' AND object_type='recording')),
    CHECK(ended_at IS NULL OR operation IN ('bind','map')),
    CHECK((operation='catalog' AND catalog_receipt_id IS NOT NULL AND request_key IS NULL)
       OR (operation<>'catalog' AND catalog_receipt_id IS NULL AND request_key IS NOT NULL))
);
CREATE TRIGGER catalog_identity_scope BEFORE INSERT ON external_identity
WHEN NEW.operation='catalog' AND NOT EXISTS (
    SELECT 1 FROM catalog_identity_receipt c WHERE c.id=NEW.catalog_receipt_id
       AND c.object_type=NEW.object_type AND c.external_id=NEW.external_id
       AND c.artist_id IS NEW.artist_id AND c.group_id IS NEW.group_id
)
BEGIN SELECT RAISE(ABORT,'catalog identity scope mismatch'); END;
CREATE TRIGGER catalog_identity_fixed BEFORE UPDATE ON external_identity
WHEN OLD.operation='catalog' OR NEW.operation='catalog'
BEGIN SELECT RAISE(ABORT,'catalog identity immutable'); END;
CREATE TRIGGER catalog_identity_keep BEFORE DELETE ON external_identity
WHEN OLD.operation='catalog'
BEGIN SELECT RAISE(ABORT,'catalog identity history'); END;
CREATE TRIGGER catalog_receipt_fixed BEFORE UPDATE ON catalog_identity_receipt
BEGIN SELECT RAISE(ABORT,'catalog receipt immutable'); END;
CREATE TRIGGER catalog_receipt_keep BEFORE DELETE ON catalog_identity_receipt
BEGIN SELECT RAISE(ABORT,'catalog receipt history'); END;

CREATE UNIQUE INDEX external_identity_active_source ON external_identity(namespace,object_type,external_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX external_identity_active_release ON external_identity(namespace,release_id) WHERE object_type='release' AND ended_at IS NULL;
CREATE UNIQUE INDEX external_identity_binding_receipt ON external_identity(request_key) WHERE operation='bind';

-- 同一本地曲目最多一个活动的手工外部 Track 对应；导入身份仍沿用原边界。
CREATE UNIQUE INDEX external_identity_active_mapped_track ON external_identity(namespace,track_id) WHERE operation='map' AND ended_at IS NULL;
CREATE INDEX external_confirmation_parent_binding ON external_confirmation(parent_binding_id,id) WHERE operation='map';

-- 对应凭据必须归属活动的同一发行绑定。跨发行与已解除绑定不产生新凭据。
CREATE TRIGGER external_track_map_confirmation_scope BEFORE INSERT ON external_confirmation
WHEN NEW.operation='map' AND NOT EXISTS (
    SELECT 1 FROM external_confirmation p JOIN external_identity i ON i.request_key=p.request_key
    WHERE p.id=NEW.parent_binding_id AND p.operation='bind' AND p.namespace=NEW.namespace
    AND p.release_id=NEW.release_id AND p.external_release_id=NEW.external_release_id
    AND i.object_type='release' AND i.release_id=p.release_id AND i.ended_at IS NULL
)
BEGIN
    SELECT RAISE(ABORT,'track mapping parent mismatch');
END;
CREATE TRIGGER external_track_map_confirmation_fixed BEFORE UPDATE OF namespace,operation,request_key,request_hash,release_id,external_release_id,parent_binding_id ON external_confirmation
WHEN OLD.operation='map' OR NEW.operation='map'
BEGIN
    SELECT RAISE(ABORT,'track mapping confirmation immutable');
END;
CREATE TRIGGER external_track_map_identity_scope BEFORE INSERT ON external_identity
WHEN NEW.operation='map' AND (
    NEW.ended_at IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM external_confirmation c
        JOIN external_confirmation p ON p.id=c.parent_binding_id
        JOIN external_identity i ON i.request_key=p.request_key
        JOIN release_track t ON t.id=NEW.track_id JOIN disc d ON d.id=t.disc_id
        WHERE c.request_key=NEW.request_key AND c.operation='map' AND c.namespace=NEW.namespace
        AND p.operation='bind' AND p.release_id=c.release_id AND p.external_release_id=c.external_release_id
        AND i.object_type='release' AND i.release_id=p.release_id AND i.ended_at IS NULL
        AND d.release_id=c.release_id
        AND NOT EXISTS (SELECT 1 FROM external_identity old WHERE old.namespace=NEW.namespace AND old.object_type='track' AND old.track_id=NEW.track_id AND old.ended_at IS NULL)
    )
)
BEGIN
    SELECT RAISE(ABORT,'track mapping identity scope mismatch');
END;
CREATE TRIGGER external_track_map_identity_fixed BEFORE UPDATE OF namespace,object_type,external_id,artist_id,group_id,release_id,track_id,recording_id,request_key,operation ON external_identity
WHEN OLD.operation='map' OR NEW.operation='map'
BEGIN
    SELECT RAISE(ABORT,'track mapping identity immutable');
END;
CREATE TRIGGER external_track_map_no_reactivate BEFORE UPDATE OF ended_at ON external_identity
WHEN OLD.operation='map' AND OLD.ended_at IS NOT NULL AND NEW.ended_at IS NOT OLD.ended_at
BEGIN
    SELECT RAISE(ABORT,'track mapping history immutable');
END;
-- 与发行解除同一事务结束派生的活动对应；不删除资料、来源或历史。
CREATE TRIGGER external_track_map_end_with_binding AFTER UPDATE OF ended_at ON external_identity
WHEN OLD.operation='bind' AND OLD.object_type='release' AND OLD.ended_at IS NULL AND NEW.ended_at IS NOT NULL
BEGIN
    UPDATE external_identity SET ended_at=NEW.ended_at WHERE operation='map' AND ended_at IS NULL
    AND request_key IN (SELECT c.request_key FROM external_confirmation c JOIN external_confirmation p ON p.id=c.parent_binding_id
        WHERE c.operation='map' AND p.request_key=OLD.request_key);
END;

-- 明确录音确认不推导音频或收藏；关系来源独立保留，发行解绑不自动撤销录音。
ALTER TABLE track_recording_link ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);
CREATE TRIGGER external_recording_confirmation_scope BEFORE INSERT ON external_confirmation
WHEN NEW.operation='recording' AND NOT EXISTS (
    SELECT 1 FROM external_identity i JOIN external_confirmation p ON p.request_key=i.request_key
    WHERE i.namespace='musicbrainz' AND i.object_type='release' AND i.release_id=NEW.release_id
    AND i.external_id=NEW.external_release_id AND i.ended_at IS NULL
    AND ((NEW.parent_binding_id IS NULL AND p.operation='import')
        OR (p.id=NEW.parent_binding_id AND p.operation='bind'))
)
BEGIN
    SELECT RAISE(ABORT,'recording confirmation scope mismatch');
END;
CREATE TRIGGER external_recording_identity_scope BEFORE INSERT ON external_identity
WHEN NEW.operation='recording' AND NOT EXISTS (
    SELECT 1 FROM external_confirmation c, json_each(c.receipt_json,'$.applied') a
    WHERE c.request_key=NEW.request_key AND c.operation='recording'
    AND json_extract(a.value,'$.recording_id')=NEW.recording_id
    AND json_extract(a.value,'$.recording_mbid')=NEW.external_id
    AND json_extract(a.value,'$.created')=1
)
BEGIN
    SELECT RAISE(ABORT,'recording identity scope mismatch');
END;
CREATE TRIGGER external_recording_confirmation_fixed BEFORE UPDATE OF namespace,operation,request_key,request_hash,release_id,external_release_id,parent_binding_id ON external_confirmation
WHEN OLD.operation='recording' OR NEW.operation='recording'
BEGIN
    SELECT RAISE(ABORT,'recording confirmation immutable');
END;
CREATE TRIGGER external_recording_identity_fixed BEFORE UPDATE OF namespace,operation,object_type,external_id,artist_id,group_id,release_id,track_id,recording_id,request_key ON external_identity
WHEN OLD.operation='recording' OR NEW.operation='recording'
BEGIN
    SELECT RAISE(ABORT,'recording identity immutable');
END;
CREATE TRIGGER external_recording_link_scope_insert BEFORE INSERT ON track_recording_link
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation c
    JOIN json_each(c.receipt_json,'$.applied') a
    JOIN json_each(c.receipt_json,'$.preview.candidates') v
    JOIN external_identity i ON i.namespace=c.namespace AND i.object_type='recording'
    JOIN external_identity t ON t.namespace=c.namespace AND t.object_type='track'
    JOIN external_confirmation origin ON origin.request_key=t.request_key
    JOIN release_track rt ON rt.id=t.track_id JOIN disc d ON d.id=rt.disc_id
    WHERE c.request_key=NEW.external_request_key AND c.operation='recording'
    AND json_extract(a.value,'$.track_id')=NEW.track_id
    AND json_extract(a.value,'$.recording_id')=NEW.recording_id
    AND json_extract(v.value,'$.track_id')=NEW.track_id
    AND json_extract(v.value,'$.selectable')=1
    AND json_extract(v.value,'$.source.id')=i.external_id
    AND json_extract(a.value,'$.recording_mbid')=i.external_id
    AND i.recording_id=NEW.recording_id AND i.ended_at IS NULL
    AND t.track_id=NEW.track_id AND t.external_id=json_extract(v.value,'$.track_mbid')
    AND t.ended_at IS NULL AND origin.id<c.id AND origin.release_id=c.release_id
    AND origin.external_release_id=c.external_release_id AND d.release_id=c.release_id
    AND ((c.parent_binding_id IS NULL AND origin.operation='import' AND t.operation='import')
      OR (origin.operation='map' AND t.operation='map' AND origin.parent_binding_id=c.parent_binding_id
          AND t.id=json_extract(v.value,'$.mapping_identity_id')))
    AND NEW.position=1
)
BEGIN
    SELECT RAISE(ABORT,'recording link scope mismatch');
END;
CREATE TRIGGER external_recording_link_scope_update BEFORE UPDATE OF external_request_key ON track_recording_link
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation c
    JOIN json_each(c.receipt_json,'$.applied') a
    JOIN json_each(c.receipt_json,'$.preview.candidates') v
    JOIN external_identity i ON i.namespace=c.namespace AND i.object_type='recording'
    JOIN external_identity t ON t.namespace=c.namespace AND t.object_type='track'
    JOIN external_confirmation origin ON origin.request_key=t.request_key
    JOIN release_track rt ON rt.id=t.track_id JOIN disc d ON d.id=rt.disc_id
    WHERE c.request_key=NEW.external_request_key AND c.operation='recording'
    AND json_extract(a.value,'$.track_id')=NEW.track_id
    AND json_extract(a.value,'$.recording_id')=NEW.recording_id
    AND json_extract(v.value,'$.track_id')=NEW.track_id
    AND json_extract(v.value,'$.selectable')=1
    AND json_extract(v.value,'$.source.id')=i.external_id
    AND json_extract(a.value,'$.recording_mbid')=i.external_id
    AND i.recording_id=NEW.recording_id AND i.ended_at IS NULL
    AND t.track_id=NEW.track_id AND t.external_id=json_extract(v.value,'$.track_mbid')
    AND t.ended_at IS NULL AND origin.id<c.id AND origin.release_id=c.release_id
    AND origin.external_release_id=c.external_release_id AND d.release_id=c.release_id
    AND ((c.parent_binding_id IS NULL AND origin.operation='import' AND t.operation='import')
      OR (origin.operation='map' AND t.operation='map' AND origin.parent_binding_id=c.parent_binding_id
          AND t.id=json_extract(v.value,'$.mapping_identity_id')))
    AND NEW.position=1
)
BEGIN
    SELECT RAISE(ABORT,'recording link scope mismatch');
END;
CREATE TRIGGER external_recording_link_fixed BEFORE UPDATE OF track_id,recording_id,position,external_request_key ON track_recording_link
WHEN OLD.external_request_key IS NOT NULL AND (
    NEW.track_id IS NOT OLD.track_id OR NEW.recording_id IS NOT OLD.recording_id
    OR NEW.position IS NOT OLD.position OR NEW.external_request_key IS NOT OLD.external_request_key
)
BEGIN
    SELECT RAISE(ABORT,'recording link provenance immutable');
END;

-- 一个确认请求对每条曲目只产生一次独立录音关系，历史不可复活。
CREATE UNIQUE INDEX track_recording_external_receipt ON track_recording_link(external_request_key,track_id) WHERE external_request_key IS NOT NULL;
CREATE TRIGGER external_recording_link_no_reactivate BEFORE UPDATE OF ended_at ON track_recording_link
WHEN OLD.external_request_key IS NOT NULL AND OLD.ended_at IS NOT NULL AND NEW.ended_at IS NOT OLD.ended_at
BEGIN
    SELECT RAISE(ABORT,'ended recording link immutable');
END;
