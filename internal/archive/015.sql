-- 仅记录署名历史恢复引用；原有有序关系仍是唯一管理值。
ALTER TABLE release_artist_credit ADD COLUMN restored_from_id INTEGER REFERENCES release_artist_credit(id);
ALTER TABLE track_artist_credit ADD COLUMN restored_from_id INTEGER REFERENCES track_artist_credit(id);
