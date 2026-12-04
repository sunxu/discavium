-- 只增加一次批次恢复的时间与新历史引用，不复制管理值。
ALTER TABLE metadata_batch ADD COLUMN restored_at TEXT;
ALTER TABLE metadata_batch_item ADD COLUMN restore_value_id INTEGER REFERENCES metadata_change(id);
ALTER TABLE metadata_batch_item ADD COLUMN restore_mode_id INTEGER REFERENCES metadata_mode_change(id);
