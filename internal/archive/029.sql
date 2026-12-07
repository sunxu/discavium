-- 字段历史只引用明确采用凭据；管理值仍保存在既有业务实体。
ALTER TABLE metadata_change ADD COLUMN external_request_key TEXT REFERENCES external_confirmation(request_key);

-- 当前采用对象仍为发行标量字段；扩展碟轨采用时须审核目标范围。
CREATE TRIGGER external_adoption_scope_insert BEFORE INSERT ON metadata_change
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation WHERE request_key=NEW.external_request_key AND operation='adopt' AND release_id=NEW.release_id
)
BEGIN
    SELECT RAISE(ABORT,'external adoption scope mismatch');
END;
CREATE TRIGGER external_adoption_scope_update BEFORE UPDATE ON metadata_change
WHEN NEW.external_request_key IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM external_confirmation WHERE request_key=NEW.external_request_key AND operation='adopt' AND release_id=NEW.release_id
)
BEGIN
    SELECT RAISE(ABORT,'external adoption scope mismatch');
END;
