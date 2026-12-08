-- 字段历史只引用明确采用凭据；管理值仍保存在既有业务实体。
ALTER TABLE metadata_change ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);

-- 只允许发行标量与同一精确身份下的曲目标题；手工对应以采用凭据固定选择及身份历史。
CREATE TRIGGER external_adoption_scope_insert BEFORE INSERT ON metadata_change
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation c WHERE c.request_key=NEW.external_request_key AND c.operation='adopt' AND (
        c.release_id=NEW.release_id OR
        (NEW.field='title' AND EXISTS (
            SELECT 1 FROM external_identity i
            JOIN external_confirmation origin ON origin.request_key=i.request_key
            JOIN release_track t ON t.id=i.track_id JOIN disc d ON d.id=t.disc_id
            WHERE i.namespace=c.namespace AND i.object_type='track' AND (
                i.operation='import' AND i.ended_at IS NULL AND origin.operation='import'
                OR (i.operation='map' AND origin.operation='map' AND origin.id<c.id
                    AND origin.parent_binding_id=json_extract(c.receipt_json,'$.preview.binding_id')
                    AND EXISTS (
                        SELECT 1 FROM json_each(c.receipt_json,'$.preview.fields') f
                        JOIN json_each(c.receipt_json,'$.adopted') a
                          ON json_extract(a.value,'$.field')=json_extract(f.value,'$.field')
                        WHERE json_extract(f.value,'$.field')='track_title:'||NEW.track_id
                        AND json_extract(f.value,'$.track_id')=NEW.track_id
                        AND json_extract(f.value,'$.mapping_identity_id')=i.id
                        AND json_extract(f.value,'$.external_track')=i.external_id
                        AND json_extract(f.value,'$.selectable')=1
                    ))
            )
            AND origin.namespace=c.namespace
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
            WHERE i.namespace=c.namespace AND i.object_type='track' AND (
                i.operation='import' AND i.ended_at IS NULL AND origin.operation='import'
                OR (i.operation='map' AND origin.operation='map' AND origin.id<c.id
                    AND origin.parent_binding_id=json_extract(c.receipt_json,'$.preview.binding_id')
                    AND EXISTS (
                        SELECT 1 FROM json_each(c.receipt_json,'$.preview.fields') f
                        JOIN json_each(c.receipt_json,'$.adopted') a
                          ON json_extract(a.value,'$.field')=json_extract(f.value,'$.field')
                        WHERE json_extract(f.value,'$.field')='track_title:'||NEW.track_id
                        AND json_extract(f.value,'$.track_id')=NEW.track_id
                        AND json_extract(f.value,'$.mapping_identity_id')=i.id
                        AND json_extract(f.value,'$.external_track')=i.external_id
                        AND json_extract(f.value,'$.selectable')=1
                    ))
            )
            AND origin.namespace=c.namespace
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

-- 曲目署名仅允许同一发行的精确曲目身份及精确 Artist；历史恢复不要求对应仍活动。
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
            WHERE m.namespace=c.namespace AND m.object_type='track' AND (
                m.operation='import' AND m.ended_at IS NULL AND origin.operation='import'
                OR (m.operation='map' AND origin.operation='map' AND origin.id<c.id
                    AND origin.parent_binding_id=json_extract(c.receipt_json,'$.preview.binding_id')
                    AND EXISTS (
                        SELECT 1 FROM json_each(c.receipt_json,'$.preview.fields') f
                        JOIN json_each(c.receipt_json,'$.adopted') a
                          ON json_extract(a.value,'$.field')=json_extract(f.value,'$.field')
                        WHERE json_extract(f.value,'$.field')='track_credits:'||NEW.track_id
                        AND json_extract(f.value,'$.track_id')=NEW.track_id
                        AND json_extract(f.value,'$.mapping_identity_id')=m.id
                        AND json_extract(f.value,'$.external_track')=m.external_id
                        AND json_extract(f.value,'$.selectable')=1
                    ))
            )
            AND origin.namespace=c.namespace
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
            WHERE m.namespace=c.namespace AND m.object_type='track' AND (
                m.operation='import' AND m.ended_at IS NULL AND origin.operation='import'
                OR (m.operation='map' AND origin.operation='map' AND origin.id<c.id
                    AND origin.parent_binding_id=json_extract(c.receipt_json,'$.preview.binding_id')
                    AND EXISTS (
                        SELECT 1 FROM json_each(c.receipt_json,'$.preview.fields') f
                        JOIN json_each(c.receipt_json,'$.adopted') a
                          ON json_extract(a.value,'$.field')=json_extract(f.value,'$.field')
                        WHERE json_extract(f.value,'$.field')='track_credits:'||NEW.track_id
                        AND json_extract(f.value,'$.track_id')=NEW.track_id
                        AND json_extract(f.value,'$.mapping_identity_id')=m.id
                        AND json_extract(f.value,'$.external_track')=m.external_id
                        AND json_extract(f.value,'$.selectable')=1
                    ))
            )
            AND origin.namespace=c.namespace
            AND origin.release_id=c.release_id AND origin.external_release_id=c.external_release_id
            AND t.id=NEW.track_id AND d.release_id=c.release_id
        )
    )
)
BEGIN
    SELECT RAISE(ABORT,'external credit scope mismatch');
END;
