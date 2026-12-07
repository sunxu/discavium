-- CUE 确认凭据保存固定证据与明确映射，不复制 audio_asset 采样范围。
CREATE TABLE cue_confirmation (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    request_key TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL CHECK(length(request_hash)=64),
    archive_release_link_id INTEGER NOT NULL REFERENCES archive_release_link(id),
    cue_version_id INTEGER NOT NULL REFERENCES content_version(id),
    audio_version_id INTEGER NOT NULL REFERENCES content_version(id),
    receipt_json TEXT NOT NULL,
    confirmed_at TEXT NOT NULL
);
CREATE INDEX ix_cue_confirmation_release_link ON cue_confirmation(archive_release_link_id,id);
CREATE TABLE cue_confirmation_track (
    track_asset_link_id INTEGER PRIMARY KEY REFERENCES track_asset_link(id),
    confirmation_id INTEGER NOT NULL REFERENCES cue_confirmation(id),
    cue_track_number INTEGER NOT NULL CHECK(cue_track_number>0 AND cue_track_number<=99),
    UNIQUE(confirmation_id,cue_track_number)
);

-- 初始 CUE 署名沿用既有历史行；凭据外键及小型原始行证据随恢复保留。
ALTER TABLE release_artist_credit ADD COLUMN cue_request_key TEXT REFERENCES cue_confirmation(request_key);
ALTER TABLE release_artist_credit ADD COLUMN cue_source_json TEXT CHECK(
    (cue_request_key IS NULL AND cue_source_json IS NULL) OR
    (cue_request_key IS NOT NULL AND cue_source_json IS NOT NULL AND json_valid(cue_source_json)
     AND json_extract(cue_source_json,'$.request_key') IS cue_request_key AND source_track_id IS NULL)
);
ALTER TABLE track_artist_credit ADD COLUMN cue_request_key TEXT REFERENCES cue_confirmation(request_key);
ALTER TABLE track_artist_credit ADD COLUMN cue_source_json TEXT CHECK(
    (cue_request_key IS NULL AND cue_source_json IS NULL) OR
    (cue_request_key IS NOT NULL AND cue_source_json IS NOT NULL AND json_valid(cue_source_json)
     AND json_extract(cue_source_json,'$.request_key') IS cue_request_key AND source_track_id IS NULL)
);
