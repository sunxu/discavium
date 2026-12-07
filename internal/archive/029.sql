-- 字段历史只引用明确采用凭据；管理值仍保存在既有业务实体。
ALTER TABLE metadata_change ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);

-- 只允许发行标量与同一精确导入身份下的曲目标题；跨发行或未映射曲目拒绝。
CREATE TRIGGER external_adoption_scope_insert BEFORE INSERT ON metadata_change
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation c WHERE c.request_key=NEW.external_request_key AND c.operation='adopt' AND (
        c.release_id=NEW.release_id OR
        (NEW.field='title' AND EXISTS (
            SELECT 1 FROM external_identity i
            JOIN external_confirmation origin ON origin.request_key=i.request_key
            JOIN release_track t ON t.id=i.track_id JOIN disc d ON d.id=t.disc_id
            WHERE i.namespace=c.namespace AND i.object_type='track' AND i.operation='import' AND i.ended_at IS NULL
            AND origin.operation='import' AND origin.namespace=c.namespace
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        ))
    )
)
BEGIN
    SELECT RAISE(ABORT,'external adoption scope mismatch');
END;
CREATE TRIGGER external_adoption_scope_update BEFORE UPDATE ON metadata_change
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation c WHERE c.request_key=NEW.external_request_key AND c.operation='adopt' AND (
        c.release_id=NEW.release_id OR
        (NEW.field='title' AND EXISTS (
            SELECT 1 FROM external_identity i
            JOIN external_confirmation origin ON origin.request_key=i.request_key
            JOIN release_track t ON t.id=i.track_id JOIN disc d ON d.id=t.disc_id
            WHERE i.namespace=c.namespace AND i.object_type='track' AND i.operation='import' AND i.ended_at IS NULL
            AND origin.operation='import' AND origin.namespace=c.namespace
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        ))
    )
)
BEGIN
    SELECT RAISE(ABORT,'external adoption scope mismatch');
END;

-- 有序署名采用仅作用于本发行的已映射 Artist，复用现有署名历史。
ALTER TABLE release_artist_credit ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);
CREATE TRIGGER external_release_credit_scope_insert BEFORE INSERT ON release_artist_credit
WHEN NEW.external_request_key IS NOT NULL AND (
    NEW.source_track_id IS NOT NULL OR NEW.cue_request_key IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM external_confirmation c JOIN external_identity i ON i.namespace=c.namespace
        WHERE c.request_key=NEW.external_request_key AND c.namespace='musicbrainz' AND c.operation='adopt'
        AND c.release_id=NEW.release_id AND i.object_type='artist' AND i.artist_id=NEW.artist_id AND i.ended_at IS NULL
    )
)
BEGIN
    SELECT RAISE(ABORT,'external credit scope mismatch');
END;
CREATE TRIGGER external_release_credit_scope_update BEFORE UPDATE ON release_artist_credit
WHEN NEW.external_request_key IS NOT NULL AND (
    NEW.source_track_id IS NOT NULL OR NEW.cue_request_key IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM external_confirmation c JOIN external_identity i ON i.namespace=c.namespace
        WHERE c.request_key=NEW.external_request_key AND c.namespace='musicbrainz' AND c.operation='adopt'
        AND c.release_id=NEW.release_id AND i.object_type='artist' AND i.artist_id=NEW.artist_id AND i.ended_at IS NULL
    )
)
BEGIN
    SELECT RAISE(ABORT,'external credit scope mismatch');
END;

-- 曲目署名仅允许同一发行导入凭据的活动精确曲目身份及精确 Artist。
ALTER TABLE track_artist_credit ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);
CREATE TRIGGER external_track_credit_scope_insert BEFORE INSERT ON track_artist_credit
WHEN NEW.external_request_key IS NOT NULL AND (
    NEW.source_track_id IS NOT NULL OR NEW.cue_request_key IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM external_confirmation c JOIN external_identity i ON i.namespace=c.namespace
        WHERE c.request_key=NEW.external_request_key AND c.namespace='musicbrainz' AND c.operation='adopt'
        AND i.object_type='artist' AND i.artist_id=NEW.artist_id AND i.ended_at IS NULL
        AND EXISTS (
            SELECT 1 FROM external_identity m JOIN external_confirmation origin ON origin.request_key=m.request_key
            JOIN release_track t ON t.id=m.track_id JOIN disc d ON d.id=t.disc_id
            WHERE m.namespace=c.namespace AND m.object_type='track' AND m.operation='import' AND m.ended_at IS NULL
            AND origin.namespace=c.namespace AND origin.operation='import'
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        )
    )
)
BEGIN
    SELECT RAISE(ABORT,'external credit scope mismatch');
END;
CREATE TRIGGER external_track_credit_scope_update BEFORE UPDATE ON track_artist_credit
WHEN NEW.external_request_key IS NOT NULL AND (
    NEW.source_track_id IS NOT NULL OR NEW.cue_request_key IS NOT NULL OR NOT EXISTS (
        SELECT 1 FROM external_confirmation c JOIN external_identity i ON i.namespace=c.namespace
        WHERE c.request_key=NEW.external_request_key AND c.namespace='musicbrainz' AND c.operation='adopt'
        AND i.object_type='artist' AND i.artist_id=NEW.artist_id AND i.ended_at IS NULL
        AND EXISTS (
            SELECT 1 FROM external_identity m JOIN external_confirmation origin ON origin.request_key=m.request_key
            JOIN release_track t ON t.id=m.track_id JOIN disc d ON d.id=t.disc_id
            WHERE m.namespace=c.namespace AND m.object_type='track' AND m.operation='import' AND m.ended_at IS NULL
            AND origin.namespace=c.namespace AND origin.operation='import'
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        )
    )
)
BEGIN
    SELECT RAISE(ABORT,'external credit scope mismatch');
END;
