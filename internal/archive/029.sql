-- 字段历史只引用明确采用凭据；管理值仍保存在既有业务实体。
ALTER TABLE metadata_change ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);

-- 手工对应采用的历史范围来自固定确认凭据内明确选择的字段及对应身份。
-- 不把后来建立的同名、同位置或重新绑定身份用于旧凭据。
CREATE VIEW external_mapped_adoption_scope AS
SELECT c.request_key, i.track_id, json_extract(f.value,'$.field') AS field_key,
       (i.ended_at IS NULL AND parent_identity.ended_at IS NULL) AS active
FROM external_confirmation c
JOIN json_each(c.receipt_json,'$.preview.fields') f
JOIN json_each(c.receipt_json,'$.adopted') selected
    ON json_extract(selected.value,'$.field')=json_extract(f.value,'$.field')
JOIN external_identity i ON i.id=json_extract(f.value,'$.mapping_identity_id')
JOIN external_confirmation origin ON origin.request_key=i.request_key
JOIN external_confirmation parent ON parent.id=origin.parent_binding_id
JOIN external_identity parent_identity ON parent_identity.request_key=parent.request_key
JOIN release_track t ON t.id=i.track_id JOIN disc d ON d.id=t.disc_id
WHERE c.namespace='musicbrainz' AND c.operation='adopt'
AND i.namespace=c.namespace AND i.object_type='track' AND i.operation='map'
AND i.track_id=json_extract(f.value,'$.track_id') AND i.external_id=json_extract(f.value,'$.external_track')
AND origin.namespace=c.namespace AND origin.operation='map'
AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
AND parent.id=json_extract(c.receipt_json,'$.preview.binding_id')
AND parent.operation='bind' AND parent.release_id=c.release_id AND parent.external_release_id=c.external_release_id
AND parent_identity.object_type='release' AND parent_identity.release_id=c.release_id
AND d.release_id=c.release_id;

-- 只允许发行标量与精确导入或明确对应曲目标题。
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
        )) OR
        (NEW.field='title' AND EXISTS (
            SELECT 1 FROM external_mapped_adoption_scope scope
            WHERE scope.request_key=c.request_key AND scope.track_id=NEW.track_id
            AND scope.field_key='track_title:'||NEW.track_id
            AND (scope.active=1 OR (NEW.restore_side='value' AND EXISTS (
                SELECT 1 FROM metadata_change history WHERE history.id=NEW.restored_from_id
                AND history.track_id=NEW.track_id AND history.field=NEW.field
                AND history.external_request_key=NEW.external_request_key
            )))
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
        )) OR
        (NEW.field='title' AND EXISTS (
            SELECT 1 FROM external_mapped_adoption_scope scope
            WHERE scope.request_key=c.request_key AND scope.track_id=NEW.track_id
            AND scope.field_key='track_title:'||NEW.track_id
            AND (scope.active=1 OR (NEW.restore_side='value' AND EXISTS (
                SELECT 1 FROM metadata_change history WHERE history.id=NEW.restored_from_id
                AND history.track_id=NEW.track_id AND history.field=NEW.field
                AND history.external_request_key=NEW.external_request_key
            )))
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
        AND (EXISTS (
            SELECT 1 FROM external_identity m JOIN external_confirmation origin ON origin.request_key=m.request_key
            JOIN release_track t ON t.id=m.track_id JOIN disc d ON d.id=t.disc_id
            WHERE m.namespace=c.namespace AND m.object_type='track' AND m.operation='import' AND m.ended_at IS NULL
            AND origin.namespace=c.namespace AND origin.operation='import'
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        ) OR EXISTS (
            SELECT 1 FROM external_mapped_adoption_scope scope
            WHERE scope.request_key=c.request_key AND scope.track_id=NEW.track_id
            AND scope.field_key='track_credits:'||NEW.track_id
            AND (scope.active=1 OR EXISTS (
                SELECT 1 FROM track_artist_credit history WHERE history.id=NEW.restored_from_id
                AND history.track_id=NEW.track_id AND history.artist_id=NEW.artist_id
                AND history.credited_name=NEW.credited_name AND history.join_phrase=NEW.join_phrase AND history.role IS NEW.role
                AND history.external_request_key=NEW.external_request_key
            ))
        ))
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
        AND (EXISTS (
            SELECT 1 FROM external_identity m JOIN external_confirmation origin ON origin.request_key=m.request_key
            JOIN release_track t ON t.id=m.track_id JOIN disc d ON d.id=t.disc_id
            WHERE m.namespace=c.namespace AND m.object_type='track' AND m.operation='import' AND m.ended_at IS NULL
            AND origin.namespace=c.namespace AND origin.operation='import'
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        ) OR EXISTS (
            SELECT 1 FROM external_mapped_adoption_scope scope
            WHERE scope.request_key=c.request_key AND scope.track_id=NEW.track_id
            AND scope.field_key='track_credits:'||NEW.track_id
            AND (scope.active=1 OR EXISTS (
                SELECT 1 FROM track_artist_credit history WHERE history.id=NEW.restored_from_id
                AND history.track_id=NEW.track_id AND history.artist_id=NEW.artist_id
                AND history.credited_name=NEW.credited_name AND history.join_phrase=NEW.join_phrase AND history.role IS NEW.role
                AND history.external_request_key=NEW.external_request_key
            ) OR (
                OLD.external_request_key=NEW.external_request_key AND OLD.track_id=NEW.track_id
                AND OLD.artist_id=NEW.artist_id AND OLD.credited_name=NEW.credited_name
                AND OLD.position=NEW.position AND OLD.join_phrase=NEW.join_phrase
                AND OLD.role IS NEW.role AND OLD.ended_at IS NULL AND NEW.ended_at IS NOT NULL
            ))
        ))
    )
)
BEGIN
    SELECT RAISE(ABORT,'external credit scope mismatch');
END;
