-- 可重建的发行版级投影。只保存当前一份完整记录；派生写入不触发业务代际。
-- HTOA 与正式轨共用记录，但没有独立业务身份，分页游标由最终快照分配。
CREATE TABLE virtual_projection_manifest (
    release_id INTEGER PRIMARY KEY REFERENCES release(id) ON DELETE CASCADE,
    global_generation INTEGER NOT NULL CHECK(typeof(global_generation)='integer' AND global_generation>0),
    release_generation INTEGER NOT NULL CHECK(typeof(release_generation)='integer' AND release_generation>=0),
    format_version INTEGER NOT NULL CHECK(format_version>0),
    output_version INTEGER NOT NULL CHECK(output_version>0),
    naming TEXT NOT NULL CHECK(naming IN ('number-title','title-only')),
    track_count INTEGER NOT NULL CHECK(track_count BETWEEN 0 AND 100000)
);
CREATE TABLE virtual_projection_record (
    release_id INTEGER NOT NULL REFERENCES virtual_projection_manifest(release_id) ON DELETE CASCADE,
    track_id INTEGER NOT NULL CHECK(track_id>0),
    payload BLOB NOT NULL CHECK(typeof(payload)='blob' AND length(payload) BETWEEN 1 AND 2101248),
    digest BLOB NOT NULL CHECK(typeof(digest)='blob' AND length(digest)=32),
    PRIMARY KEY(release_id,track_id)
) WITHOUT ROWID;
