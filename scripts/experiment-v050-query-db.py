#!/usr/bin/env python3
"""仅验证新建隔离库，保留逻辑事实哈希；绝不打开旧管理库。"""
import hashlib
import json
import sqlite3
from pathlib import Path
root = Path("/mnt/discavium-v050-query-data")
db = sqlite3.connect(root / "discavium.db")
try:
    assert db.execute("PRAGMA application_id").fetchone()[0] == 0x44535635
    assert db.execute("SELECT max(version),count(*) FROM schema_migrations").fetchone() == (37,37)
    assert db.execute("PRAGMA quick_check").fetchall() == [("ok",)]
    assert not db.execute("PRAGMA foreign_key_check").fetchall()
    for table in ("release","disc","release_track","original_file","content_version","file_location","archive_release_link","track_asset_link"):
        assert db.execute("SELECT count(*) FROM "+table).fetchone()[0] == 100000, table
    assert db.execute("SELECT count(*) FROM archive WHERE collection_state='unknown'").fetchone()[0] == 1
    assert db.execute("SELECT count(*) FROM archive_release_link WHERE ended_at IS NULL").fetchone()[0] == 100000
    assert db.execute("SELECT count(*) FROM track_asset_link WHERE ended_at IS NULL").fetchone()[0] == 100000
    assert db.execute("SELECT count(*) FROM virtual_projection_manifest").fetchone()[0] == 0
    assert json.loads((root/"release_ids.json").read_text()) == list(range(1,100001))
    assert all(title == f"C3 Album {i-1:05d}" for i,title in db.execute("SELECT id,title FROM release ORDER BY id"))
    source = Path("/mnt/discavium-capacity-fixture/source")
    st = source.stat()
    assert db.execute("SELECT root_path,root_key FROM storage_location").fetchall() == [(str(source),f"{st.st_dev}:{st.st_ino}")]
    seen = set()
    for name,size,mtime,key in db.execute("SELECT l.relative_path,v.byte_length,v.mtime_ns,v.observed_key FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL JOIN content_version v ON v.id=b.version_id WHERE l.retired_at IS NULL"):
        path = source/name
        assert path.parent==source and not path.is_symlink()
        st = path.stat()
        assert st.st_size==size and st.st_mtime_ns==mtime and f"{st.st_dev}:{st.st_ino}"==key
        assert key not in seen
        seen.add(key)
    assert len(seen)==100000
    digest=hashlib.sha256()
    for line in db.iterdump():
        digest.update(line.encode()+b"\n")
    db.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    print("V050_QUERY_NEW_DB_PASS schema=37 releases=100000 tracks=100000 sources=100000 actual_identity=true projection=0 logical_sha256="+digest.hexdigest())
finally:
    db.close()
