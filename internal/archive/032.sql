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
