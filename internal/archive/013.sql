-- 仅记录投影状态及状态变化；管理值仍保存在原实体列和署名关系。
CREATE TABLE metadata_mode_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER REFERENCES release(id),
    disc_id INTEGER REFERENCES disc(id),
    track_id INTEGER REFERENCES release_track(id),
    field TEXT NOT NULL,
    previous_mode TEXT NOT NULL CHECK(previous_mode IN ('default','cleared','inherit')),
    mode TEXT NOT NULL CHECK(mode IN ('default','cleared','inherit')),
    changed_at TEXT NOT NULL,
    CHECK(previous_mode != mode),
    CHECK((release_id IS NOT NULL)+(disc_id IS NOT NULL)+(track_id IS NOT NULL)=1),
    CHECK((release_id IS NOT NULL AND field IN ('title','edition','release_date','label','catalog_number','region','barcode','medium','declared_total','genres','composers','comment','credits'))
       OR (disc_id IS NOT NULL AND field IN ('number','raw_number','declared_total'))
       OR (track_id IS NOT NULL AND field IN ('title','number','raw_number','genres','composers','comment','credits'))),
    CHECK((mode!='inherit' AND previous_mode!='inherit') OR (track_id IS NOT NULL AND field IN ('genres','composers','credits')))
);
CREATE INDEX ix_metadata_mode_release ON metadata_mode_change(release_id,field,id);
CREATE INDEX ix_metadata_mode_disc ON metadata_mode_change(disc_id,field,id);
CREATE INDEX ix_metadata_mode_track ON metadata_mode_change(track_id,field,id);
