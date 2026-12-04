-- 派生属性可重建；仅一份当前输出缓存，不保存完整头部、图片或音频。
CREATE TABLE virtual_track_attribute (
    track_id INTEGER PRIMARY KEY REFERENCES release_track(id),
    content_version_id INTEGER NOT NULL REFERENCES content_version(id),
    dependency_hash TEXT NOT NULL CHECK(length(dependency_hash)=64),
    header_size INTEGER NOT NULL CHECK(header_size BETWEEN 42 AND 16777216),
    virtual_size INTEGER NOT NULL CHECK(virtual_size>header_size),
    frame_offset INTEGER NOT NULL CHECK(frame_offset BETWEEN 42 AND 16777216),
    frame_bytes INTEGER NOT NULL CHECK(frame_bytes>0 AND virtual_size-header_size=frame_bytes)
);
