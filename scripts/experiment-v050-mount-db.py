#!/usr/bin/env python3
"""只检查新版实际登记与冷暖投影；不修补任何观察或身份。"""
import hashlib
import json
from pathlib import Path
import sqlite3
import sys
root=Path("/mnt/discavium-v050-mount-data")
source=Path("/mnt/discavium-capacity-fixture/source")
kind,state=sys.argv[1:3]
assert kind in ("ordinary","mixed") and state in ("cold","warm")
count=100000
releases=count if kind=="ordinary" else count//2
files=count if kind=="ordinary" else 150000
db=sqlite3.connect(root/"discavium.db")
try:
    assert db.execute("PRAGMA application_id").fetchone()[0]==0x44535635
    assert db.execute("SELECT max(version),count(*) FROM schema_migrations").fetchone()==(37,37)
    assert db.execute("PRAGMA quick_check").fetchall()==[("ok",)]
    assert not db.execute("PRAGMA foreign_key_check").fetchall()
    for table,n in (("release",releases),("disc",releases),("release_track",count),("original_file",files),("content_version",files),("file_location",files),("archive_release_link",releases)):
        assert db.execute("SELECT count(*) FROM "+table).fetchone()[0]==n,table
    assert db.execute("SELECT count(*) FROM track_asset_link WHERE ended_at IS NULL").fetchone()[0]>=count
    if kind=="mixed":
        assert db.execute("SELECT count(*) FROM cue_confirmation").fetchone()[0]==releases
    assert json.loads((root/"release_ids.json").read_text())==list(range(1,releases+1))
    st=source.stat()
    assert db.execute("SELECT root_path,root_key FROM storage_location").fetchall()==[(str(source),f"{st.st_dev}:{st.st_ino}")]
    seen=set()
    for name,size,mtime,key in db.execute("SELECT l.relative_path,v.byte_length,v.mtime_ns,v.observed_key FROM file_location l JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL JOIN content_version v ON v.id=b.version_id WHERE l.retired_at IS NULL"):
        path=source/name
        assert path.parent==source and not path.is_symlink()
        st=path.stat()
        assert (st.st_size,st.st_mtime_ns,f"{st.st_dev}:{st.st_ino}")== (size,mtime,key)
        assert key not in seen
        seen.add(key)
    assert len(seen)==files
    for table,n in (("virtual_projection_manifest",releases),("virtual_projection_record",count)):
        assert db.execute("SELECT count(*) FROM "+table).fetchone()[0]==(n if state=="warm" else 0),table
    if state=="warm":
        assert not db.execute("SELECT name FROM sqlite_master WHERE type='trigger' AND name LIKE 'fixture_guard_%'").fetchall()
    db.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    digest=hashlib.sha256()
    for line in db.iterdump():
        digest.update(line.encode()+b"\n")
    print(f"V050_RETAINED_MOUNT_DB_PASS kind={kind} state={state} schema=37 releases={releases} tracks={count} files={files} fixed_identity=true logical_sha256={digest.hexdigest()}")
finally:
    db.close()
