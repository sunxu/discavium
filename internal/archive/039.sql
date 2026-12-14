-- 仅供 Schema 39 独立新空库初始化；不开放既有库迁移。
-- 首选是按真实发行组维护的可空管理事实，与音频资产、投影缓存分离。
CREATE TABLE release_preference_change (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id INTEGER NOT NULL REFERENCES release_group(id),
    previous_release_id INTEGER REFERENCES release(id),
    release_id INTEGER REFERENCES release(id),
    reason TEXT NOT NULL CHECK(reason IN ('user','regroup')),
    confirmed_at TEXT NOT NULL,
    CHECK(previous_release_id IS NOT release_id)
);
CREATE INDEX ix_release_preference_group ON release_preference_change(group_id,id DESC);

CREATE TRIGGER release_preference_insert_guard
BEFORE INSERT ON release_preference_change
BEGIN
    SELECT CASE WHEN NEW.previous_release_id IS NOT (
        SELECT release_id FROM release_preference_change
        WHERE group_id=NEW.group_id ORDER BY id DESC LIMIT 1
    ) THEN RAISE(ABORT,'stale release preference') END;
    SELECT CASE WHEN NEW.release_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM release WHERE id=NEW.release_id AND group_id=NEW.group_id
    ) THEN RAISE(ABORT,'release preference group mismatch') END;
END;

-- 改正归组时仅解除旧组偏好，保留历史，不转移到新组。
CREATE TRIGGER release_preference_regroup
AFTER UPDATE OF group_id ON release
WHEN OLD.group_id IS NOT NULL AND OLD.group_id IS NOT NEW.group_id
BEGIN
    INSERT INTO release_preference_change(group_id,previous_release_id,release_id,reason,confirmed_at)
    SELECT OLD.group_id,OLD.id,NULL,'regroup',strftime('%Y-%m-%dT%H:%M:%fZ','now')
    WHERE OLD.id IS (
        SELECT release_id FROM release_preference_change
        WHERE group_id=OLD.group_id ORDER BY id DESC LIMIT 1
    );
END;

-- 配置与共享音频派生完全分离；仅保留当前配置和真实碰撞参与者。
CREATE TABLE virtual_library_config (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(length(name)>0),
    name_key TEXT NOT NULL UNIQUE CHECK(length(name_key)>0),
    revision INTEGER NOT NULL CHECK(revision>0),
    settings_json TEXT NOT NULL CHECK(json_valid(settings_json))
);

CREATE TABLE virtual_library_name_reservation (
    config_id INTEGER NOT NULL REFERENCES virtual_library_config(id) ON DELETE CASCADE,
    namespace TEXT NOT NULL CHECK(length(namespace)=64),
    kind INTEGER NOT NULL CHECK(kind IN (1,2,3)),
    release_id INTEGER NOT NULL REFERENCES release(id),
    disc_id INTEGER NOT NULL CHECK(disc_id>=0),
    track_id INTEGER NOT NULL CHECK(track_id>=0),
    hidden_id INTEGER NOT NULL CHECK(hidden_id>=0),
    base_path TEXT NOT NULL,
    assigned_path TEXT NOT NULL,
    CHECK((kind=1 AND disc_id=0 AND track_id=0 AND hidden_id=0)
       OR (kind=2 AND disc_id>0 AND track_id=0 AND hidden_id=0)
       OR (kind=3 AND disc_id>0 AND ((track_id>0 AND hidden_id=0) OR (track_id=0 AND hidden_id>0)))),
    PRIMARY KEY(config_id,kind,release_id,disc_id,track_id,hidden_id)
);

CREATE TABLE virtual_library_last_mount (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    path TEXT NOT NULL CHECK(length(path)>0)
);

-- 初始空库只有一个合法默认配置，不自动登记、扫描或挂载。
INSERT INTO virtual_library_config(name,name_key,revision,settings_json)
 VALUES('完整收藏','完整收藏',1,'{"strategy":"all","unset":"all","availability":"available","artist_id":0,"album_kind":"","album_id":0,"release_id":0,"holding":"","naming":{"release_template":"{album_artist.name|\"未知艺术家\"}/{release.title}","disc_template":"Disc {disc.number:02}","track_template":"{track.number:02|\"未知轨号\"} - {track.title|\"未知曲目\"}","layout":"multi"}}');

-- 仅在独立新库中允许切换过程同时保留旧根与拟用根。
-- slot 2 是临时安全栅栏，不表示第二个实际挂载会话。
DROP TABLE virtual_mount_reservation;
CREATE TABLE virtual_mount_reservation (
    singleton INTEGER PRIMARY KEY CHECK(singleton IN (1,2)),
    path TEXT NOT NULL UNIQUE,
    token TEXT NOT NULL UNIQUE,
    base_key TEXT NOT NULL,
    absent INTEGER NOT NULL CHECK(absent IN (0,1))
);

-- 文件时间是共享逻辑音频身份的当前依赖证据，不是挂载时间或原件时间。
-- 不随配置、筛选、命名变化清空；备份隔离恢复保留。
CREATE TABLE virtual_library_file_stamp (
    track_id INTEGER NOT NULL REFERENCES release_track(id),
    hidden_id INTEGER NOT NULL CHECK(hidden_id>=0),
    dependency TEXT NOT NULL CHECK(length(dependency)=64),
    mtime_ns INTEGER NOT NULL CHECK(mtime_ns>0),
    PRIMARY KEY(track_id,hidden_id)
);
-- 每配置当前目录的直接成员摘要及时间；不是历史树或全量路径分配。
CREATE TABLE virtual_library_directory_stamp (
    config_id INTEGER NOT NULL REFERENCES virtual_library_config(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    membership TEXT NOT NULL CHECK(length(membership)=64),
    mtime_ns INTEGER NOT NULL CHECK(mtime_ns>0),
    PRIMARY KEY(config_id,path)
);
