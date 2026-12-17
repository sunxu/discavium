-- Schema 40：全局收藏范围引用及本地艺术家管理；不迁移既有数据库。
CREATE TABLE collection_scope_profile (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL CHECK(length(trim(name))>0),
 type_mask INTEGER NOT NULL CHECK(type_mask BETWEEN 0 AND 63)
);
CREATE UNIQUE INDEX collection_scope_profile_name ON collection_scope_profile(discavium_release_text(name));
CREATE TABLE collection_scope_default (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1),
 profile_id INTEGER NOT NULL REFERENCES collection_scope_profile(id) ON DELETE RESTRICT
);
INSERT INTO collection_scope_profile(name,type_mask) VALUES('正式录音室专辑',1);
INSERT INTO collection_scope_default(singleton,profile_id) VALUES(1,last_insert_rowid());

CREATE TABLE artist_management (
 artist_id INTEGER PRIMARY KEY REFERENCES artist(id) ON DELETE CASCADE,
 profile_id INTEGER NOT NULL REFERENCES collection_scope_profile(id) ON DELETE RESTRICT,
 dynamic_enabled INTEGER NOT NULL DEFAULT 0 CHECK(dynamic_enabled IN (0,1))
);
CREATE INDEX artist_management_profile ON artist_management(profile_id);
CREATE TRIGGER artist_management_initial_profile AFTER INSERT ON artist
BEGIN
 INSERT INTO artist_management(artist_id,profile_id)
 VALUES(NEW.id,(SELECT profile_id FROM collection_scope_default WHERE singleton=1));
END;

-- 完整确认的目录快照与具体版、档案、持有关系完全分离。
CREATE TABLE artist_directory_snapshot (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 artist_id INTEGER NOT NULL REFERENCES artist(id),
 source_mbid TEXT NOT NULL,
 source_json TEXT NOT NULL CHECK(json_valid(source_json) AND coalesce(json_extract(source_json,'$.artist_id'),'')=source_mbid),
 source_hash TEXT NOT NULL CHECK(length(source_hash)=64 AND source_hash NOT GLOB '*[^0-9a-f]*'),
 evidence_key TEXT NOT NULL CHECK(length(evidence_key)=64 AND evidence_key NOT GLOB '*[^0-9a-f]*'),
 fetched_at TEXT NOT NULL,
 confirmed_at TEXT NOT NULL,
 license TEXT NOT NULL CHECK(license='CC0-1.0'),
 UNIQUE(artist_id,id),
 UNIQUE(artist_id,evidence_key)
);
CREATE INDEX artist_directory_latest ON artist_directory_snapshot(artist_id,id);
CREATE TRIGGER artist_directory_snapshot_fixed BEFORE UPDATE ON artist_directory_snapshot
BEGIN SELECT RAISE(ABORT,'artist directory receipt immutable'); END;
CREATE TRIGGER artist_directory_snapshot_keep BEFORE DELETE ON artist_directory_snapshot
BEGIN SELECT RAISE(ABORT,'artist directory receipt history'); END;

CREATE TABLE artist_catalog_group (
 artist_id INTEGER NOT NULL REFERENCES artist(id),
 group_id INTEGER NOT NULL REFERENCES release_group(id),
 observed_snapshot_id INTEGER NOT NULL,
 source_json TEXT NOT NULL CHECK(json_valid(source_json)),
 suspected_missing INTEGER NOT NULL DEFAULT 0 CHECK(suspected_missing IN (0,1)),
 PRIMARY KEY(artist_id,group_id),
 FOREIGN KEY(artist_id,observed_snapshot_id) REFERENCES artist_directory_snapshot(artist_id,id)
);

-- 插入新艺术家或发行组时尚无生效署名/发行关系，后续实际关联写入仍由原触发器保护。
-- 目录专用外部身份只确认资料，不影响已有音轨投影；保留其他历史操作的保守失效。
DROP TRIGGER virtual_projection_artist_insert;
DROP TRIGGER virtual_projection_release_group_insert;
DROP TRIGGER virtual_projection_external_identity_insert;
CREATE TRIGGER virtual_projection_external_identity_insert AFTER INSERT ON external_identity
BEGIN
    UPDATE virtual_projection_epoch SET generation=generation+1 WHERE singleton=1 AND NEW.operation NOT IN ('bind','catalog');
    INSERT INTO virtual_projection_release(release_id,generation)
        SELECT NEW.release_id,1 WHERE NEW.operation='bind'
        ON CONFLICT(release_id) DO UPDATE SET generation=generation+1;
END;
