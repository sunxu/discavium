-- 保留原确认 ID、物理关系及历史。组内顺序只计真实物理区间；声明静音仍由收据表达。
CREATE TABLE cue_confirmation_track_v33 (
    track_asset_link_id INTEGER PRIMARY KEY REFERENCES track_asset_link(id),
    confirmation_id INTEGER NOT NULL REFERENCES cue_confirmation(id),
    cue_track_number INTEGER NOT NULL CHECK(cue_track_number>0 AND cue_track_number<=99),
    physical_position INTEGER NOT NULL DEFAULT 0 CHECK(physical_position>=0 AND physical_position<200),
    UNIQUE(confirmation_id,cue_track_number,physical_position)
);
INSERT INTO cue_confirmation_track_v33(track_asset_link_id,confirmation_id,cue_track_number,physical_position)
    SELECT track_asset_link_id,confirmation_id,cue_track_number,0 FROM cue_confirmation_track;
DROP TABLE cue_confirmation_track;
ALTER TABLE cue_confirmation_track_v33 RENAME TO cue_confirmation_track;
