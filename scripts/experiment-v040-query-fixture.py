# 仅核查历史普通冷镜像；不修补观察、关系、代际或投影。
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import sys

root = Path("/mnt/discavium-capacity-fixture")
db = sqlite3.connect((root/"data/discavium.db").as_uri()+"?mode=ro", uri=True)
assert db.execute("PRAGMA quick_check").fetchall() == [("ok",)]
assert not db.execute("PRAGMA foreign_key_check").fetchall()
assert db.execute("SELECT count(*),max(version) FROM schema_migrations").fetchone() == (35,35)
for table in ("release","disc","release_track","original_file","content_version","file_location","archive_release_link","track_asset_link"):
    assert db.execute("SELECT count(*) FROM "+table).fetchone()[0]==100000,table
assert db.execute("SELECT count(*) FROM virtual_projection_manifest").fetchone()[0]==0
assert db.execute("SELECT count(*) FROM archive WHERE collection_state='unknown'").fetchone()[0]==1
assert db.execute("SELECT count(*) FROM archive_release_link WHERE ended_at IS NULL").fetchone()[0]==100000
assert db.execute("SELECT count(*) FROM release WHERE group_id IS NOT NULL").fetchone()[0]==0
ids=json.loads((root/"release_ids.json").read_text())
assert ids==list(range(1,100001))
assert all(title==f"C3 Album {i-1:05d}" for i,title in db.execute("SELECT id,title FROM release ORDER BY id"))
expected=hashlib.sha256((root/"fixture.flac").read_bytes()).hexdigest()
source=root/"source"
assert source.is_dir() and not source.is_symlink()
root_path, root_key = db.execute("SELECT root_path,root_key FROM storage_location").fetchone()
st = source.stat()
assert root_path == str(source) and root_key == f"{st.st_dev}:{st.st_ino}"
assert len(list(source.iterdir()))==100000
h=hashlib.sha256()
n=0
for name,size,mtime,key in db.execute("""SELECT l.relative_path,v.byte_length,v.mtime_ns,v.observed_key FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL JOIN content_version v ON v.id=b.version_id WHERE l.retired_at IS NULL ORDER BY l.id"""):
    p=source/name
    assert p.parent==source and not p.is_symlink()
    st=p.stat()
    assert st.st_size==size and st.st_mtime_ns==mtime and f"{st.st_dev}:{st.st_ino}"==key
    digest=hashlib.sha256(p.read_bytes()).hexdigest()
    assert digest==expected
    h.update(f"{name}:{size}:{mtime}:{key}:{digest}\n".encode())
    n+=1
assert n==100000
# 完整业务事实只读前后用 SQLite 逻辑 dump 的哈希比较，不受 WAL/页布局影响。
business=hashlib.sha256()
for line in db.iterdump():
    business.update(line.encode()+b"\n")
db.close()
print("V040_RETAINED_QUERY_FIXTURE_PASS releases=100000 tracks=100000 sources=100000 fixed_identity=true source_digest="+h.hexdigest()+" db_digest="+business.hexdigest(),flush=True)
