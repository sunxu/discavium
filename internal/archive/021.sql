-- 只保存原有封面历史的引用；批次不复制图片 BLOB。
ALTER TABLE cover_change ADD COLUMN selected_from_id INTEGER REFERENCES cover_change(id) CHECK(selected_from_id IS NULL OR (track_id IS NOT NULL AND mode='selected'));
ALTER TABLE metadata_batch_item ADD COLUMN before_cover_id INTEGER REFERENCES cover_change(id);
ALTER TABLE metadata_batch_item ADD COLUMN after_cover_id INTEGER REFERENCES cover_change(id);
ALTER TABLE metadata_batch_item ADD COLUMN restore_cover_id INTEGER REFERENCES cover_change(id);
