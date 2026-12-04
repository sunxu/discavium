-- 恢复使用同一对象既有历史，只新增审计引用；不创建快照或第二套管理值。
ALTER TABLE metadata_change ADD COLUMN restored_from_id INTEGER REFERENCES metadata_change(id);
ALTER TABLE metadata_change ADD COLUMN restore_side TEXT CHECK(
    (restored_from_id IS NULL AND restore_side IS NULL)
    OR (restored_from_id IS NOT NULL AND restore_side IN ('value','baseline') AND restore_side IS NOT NULL)
);
