-- 父级操作只写父实体；复用同一个批次头、请求键及历史查询/恢复入口。
ALTER TABLE metadata_batch ADD COLUMN batch_kind TEXT NOT NULL DEFAULT 'track' CHECK(batch_kind IN ('track','parent'));
CREATE TABLE metadata_batch_parent (
    batch_id INTEGER PRIMARY KEY REFERENCES metadata_batch(id),
    disc_id INTEGER REFERENCES disc(id),
    before_value_id INTEGER REFERENCES metadata_change(id),
    after_value_id INTEGER REFERENCES metadata_change(id),
    before_mode_id INTEGER REFERENCES metadata_mode_change(id),
    after_mode_id INTEGER REFERENCES metadata_mode_change(id),
    restore_value_id INTEGER REFERENCES metadata_change(id),
    restore_mode_id INTEGER REFERENCES metadata_mode_change(id),
    before_credits_json TEXT,
    after_credits_json TEXT,
    restore_credits_json TEXT,
    before_cover_id INTEGER REFERENCES cover_change(id),
    after_cover_id INTEGER REFERENCES cover_change(id),
    restore_cover_id INTEGER REFERENCES cover_change(id),
    impact_json TEXT NOT NULL
);
