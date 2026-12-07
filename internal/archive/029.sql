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
