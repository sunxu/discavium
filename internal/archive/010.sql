-- 扩展既有有限字段历史；保留历史 ID 和原记录，不伪造迁移前的审计。
ALTER TABLE metadata_change RENAME TO metadata_change_v9;
CREATE TABLE metadata_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    release_id INTEGER REFERENCES release(id),
    disc_id INTEGER REFERENCES disc(id),
    track_id INTEGER REFERENCES release_track(id),
    field TEXT NOT NULL CHECK(field IN ('declared_total','genres','composers','comment','title','edition','release_date','label','catalog_number','region','barcode','medium','number','raw_number')),
    previous_json TEXT NOT NULL,
    value_json TEXT NOT NULL,
    changed_at TEXT NOT NULL,
    CHECK((release_id IS NOT NULL)+(disc_id IS NOT NULL)+(track_id IS NOT NULL)=1),
    CHECK((release_id IS NOT NULL AND field IN ('declared_total','genres','composers','comment','title','edition','release_date','label','catalog_number','region','barcode','medium'))
       OR (disc_id IS NOT NULL AND field IN ('declared_total','number','raw_number'))
       OR (track_id IS NOT NULL AND field IN ('genres','composers','comment','title','number','raw_number')))
);
INSERT INTO metadata_change(id,release_id,disc_id,track_id,field,previous_json,value_json,changed_at)
SELECT id,release_id,disc_id,track_id,field,previous_json,value_json,changed_at FROM metadata_change_v9;
DROP TABLE metadata_change_v9;
CREATE INDEX ix_metadata_change_release ON metadata_change(release_id,id);
CREATE INDEX ix_metadata_change_disc ON metadata_change(disc_id,id);
CREATE INDEX ix_metadata_change_track ON metadata_change(track_id,id);
