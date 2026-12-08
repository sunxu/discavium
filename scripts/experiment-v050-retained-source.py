#!/usr/bin/env python3
"""仅检查历史合成原件和只读登记观察；不迁移、不打开生产 Store、不生成夹具。"""
import hashlib
import os
from pathlib import Path
import sqlite3
import stat
import struct
import sys
import time

root = Path(sys.argv[1])
kind = sys.argv[2]
source = root / "source"
database = root / "data" / "discavium.db"
start = time.monotonic()
with database.open("rb") as f:
    header = f.read(100)
assert header[:16] == b"SQLite format 3\x00"
application_id = struct.unpack(">I", header[68:72])[0]
assert application_id != 0x44535635, "unexpected new format"
for suffix in ("-wal", "-shm", "-journal"):
    sidecar = Path(str(database) + suffix)
    assert not sidecar.exists() or sidecar.stat().st_size == 0, suffix
db = sqlite3.connect(database.as_uri() + "?mode=ro&immutable=1", uri=True)
try:
    assert db.execute("PRAGMA quick_check").fetchall() == [("ok",)]
    assert db.execute("SELECT max(version),count(*) FROM schema_migrations").fetchone() == (35, 35)
    assert db.execute("SELECT count(*) FROM release_track").fetchone()[0] == 100000
    assert db.execute("SELECT count(*) FROM release").fetchone()[0] == (100000 if kind == "ordinary" else 50000)
    assert db.execute("SELECT count(*) FROM virtual_projection_manifest").fetchone()[0] == 0
    stored_roots = db.execute("SELECT root_path,root_key FROM storage_location").fetchall()
    st = source.stat()
    assert stored_roots == [(str(source), f"{st.st_dev}:{st.st_ino}")], stored_roots
    registered = dict((p, (size, mtime, key)) for p, size, mtime, key in db.execute(
        "SELECT l.relative_path,v.byte_length,v.mtime_ns,v.observed_key FROM file_location l "
        "JOIN location_binding b ON b.location_id=l.id AND b.ended_at IS NULL "
        "JOIN content_version v ON v.id=b.version_id WHERE l.retired_at IS NULL"))
finally:
    db.close()
expected_count = 100000 if kind == "ordinary" else 150000
assert len(registered) == expected_count
assert len(list(source.iterdir())) == expected_count
ordinary = (root / "fixture.flac").read_bytes() if kind == "ordinary" else b""
mixed_a = bytes.fromhex("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
mixed_b = mixed_a[:4] + bytes([0]) + mixed_a[5:42] + bytes([0x81,0,0,1,0]) + mixed_a[42:]
digest = hashlib.sha256()
seen = set()
total = 0
for i in range(100000 if kind == "ordinary" else 50000):
    if kind == "ordinary":
        members = [(f"track-{i:05d}.flac", ordinary)]
    else:
        a, b = f"A-{i:04d}.flac", f"B-{i:04d}.flac"
        cue = (f'FILE "{a}" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\n'
               f'FILE "{b}" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n').encode()
        members = [(a, mixed_a), (b, mixed_b), (f"album-{i:04d}.cue", cue)]
    for name, expected in members:
        path = source / name
        st = path.lstat()
        key = (st.st_dev, st.st_ino)
        assert stat.S_ISREG(st.st_mode) and st.st_nlink == 1 and key not in seen, name
        seen.add(key)
        assert registered.pop(name) == (st.st_size, st.st_mtime_ns, f"{st.st_dev}:{st.st_ino}"), name
        actual = path.read_bytes()
        assert actual == expected, name
        assert path.stat().st_mtime_ns == st.st_mtime_ns
        total += len(actual)
        digest.update(name.encode() + b"\x00" + hashlib.sha256(actual).digest())
assert not registered and len(seen) == expected_count
print(f"V050_RETAINED_SOURCE_PREFLIGHT_PASS kind={kind} files={len(seen)} bytes={total} tracks=100000 schema=35 application_id={application_id} cold_projection=0 physical_observations_match=true original_bytes_match=true aggregate_sha256={digest.hexdigest()} elapsed_ms={int((time.monotonic()-start)*1000)} source_read_only=true new_database_required=true no_originals_generated=true")
