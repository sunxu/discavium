"""Isolated real published v0.2.0-beta.2 -> current source; never production."""
import contextlib
import hashlib
import json
import os
from pathlib import Path
import signal
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
import urllib.request

old, new = map(Path, sys.argv[1:3])
raw = bytes.fromhex("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
second = bytearray(raw[:42] + bytes.fromhex("8100000100") + raw[42:])
second[4] = 0

def cli(binary, *args):
    out = subprocess.run([str(binary), *map(str, args)], check=True, text=True,
                         stdout=subprocess.PIPE, timeout=90).stdout
    return json.loads(out) if out.strip() else None

def sha(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()

@contextlib.contextmanager
def service(binary, data):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    base = f"http://127.0.0.1:{port}"
    with tempfile.TemporaryFile(mode="w+b") as log:
        proc = subprocess.Popen([str(binary), "-data-dir", str(data), "-port", str(port)],
                                stdout=log, stderr=log)
        def api(path, body=None, method=None):
            req = urllib.request.Request(base + "/api" + path,
                data=None if body is None else json.dumps(body).encode(),
                headers={"Content-Type":"application/json", "X-Discavium-Write":"1", "Origin":base},
                method=method or ("GET" if body is None else "POST"))
            try:
                with urllib.request.urlopen(req, timeout=60) as resp:
                    content = resp.read()
                    return json.loads(content) if content else None
            except urllib.error.HTTPError as exc:
                raise RuntimeError(f"{path} {exc.code}: {exc.read().decode()}") from exc
        try:
            for _ in range(100):
                if proc.poll() is not None:
                    raise RuntimeError("service terminated")
                try:
                    if api("/health")["status"] == "ok":
                        break
                except (OSError, RuntimeError):
                    time.sleep(.1)
            else:
                raise RuntimeError("service not ready")
            yield api
        except BaseException:
            log.seek(0)
            print(log.read().decode(errors="replace"), flush=True)
            raise
        finally:
            if proc.poll() is None:
                proc.send_signal(signal.SIGTERM)
                try:
                    proc.wait(15)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
                    raise RuntimeError("service did not stop normally")

def schema(api, expected):
    result = api("/system/diagnostics")
    assert result["database_available"] and result["database"]["schema_version"] == expected, result

def preview(api, ids):
    p = api("/virtual-mount/preview", {"release_ids": ids})
    files = api(f'/virtual-mount/previews/{p["snapshot_id"]}/files')
    assert p["stats"]["ready"] == len(files) and p["stats"]["unavailable"] == 0, p
    return p, files

def table_snapshot(db):
    # Compare actual old business tables and columns; derived attributes are rebuildable.
    excluded = {"schema_migrations", "virtual_track_attribute", "mount_reservation", "sqlite_sequence"}
    with sqlite3.connect(f"file:{db}?mode=ro", uri=True) as conn:
        assert conn.execute("PRAGMA quick_check").fetchone() == ("ok",)
        assert not conn.execute("PRAGMA foreign_key_check").fetchall()
        out = {}
        for (name,) in conn.execute("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name"):
            if name in excluded or name.startswith("sqlite_"):
                continue
            safe = '"' + name.replace('"', '""') + '"'
            cols = tuple(row[1] for row in conn.execute(f"PRAGMA table_info({safe})"))
            rows = sorted(conn.execute(f"SELECT * FROM {safe}").fetchall(), key=repr)
            out[name] = (cols, rows)
        return out

with tempfile.TemporaryDirectory(prefix="discavium-schema31-") as temp:
    root = Path(temp)
    source, data, forward, rollback, recovery = [root / n for n in ("source","old","forward","rollback","recovery")]
    for p in (source, data, forward, rollback, recovery):
        p.mkdir()
    (source/"legacy.flac").write_bytes(raw)
    (source/"A.flac").write_bytes(raw)
    (source/"B.flac").write_bytes(second)
    (source/"album.cue").write_text('FILE "A.flac" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE "B.flac" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n', encoding="utf-8")
    (source/"hidden.cue").write_text('FILE "A.flac" WAVE\nTRACK 01 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\nTRACK 02 AUDIO\nINDEX 01 00:00:02\n', encoding="utf-8")
    original = {p.name:sha(p) for p in source.iterdir()}
    cli(old, "-data-dir", data, "-scan", source)
    archive = cli(old, "-data-dir", data, "-create-archive", "旧版业务夹具")["id"]
    with service(old, data) as api:
        schema(api, 31)
        files = {f["relative_path"]:f for f in api("/files")}
    cli(old, "-data-dir", data, "-archive-id", archive, "-add-files",
        ",".join(str(f["original_file_id"]) for f in files.values()))
    with service(old, data) as api:
        members = {m["original_file_id"]:m["id"] for m in api(f"/archives/{archive}/members")}
        release = api("/releases", {"title":"旧版发行"})["id"]
        disc = api("/discs", {"release_id":release, "number":1})["id"]
        track = api("/release-tracks", {"disc_id":disc, "number":1, "title":"旧版整轨"})["id"]
        ar = api(f"/releases/{release}/archive-links", {"archive_id":archive,"coverage":"partial"})["id"]
        legacy = files["legacy.flac"]
        api(f"/release-tracks/{track}/asset-links", {"archive_release_link_id":ar,"archive_member_id":members[legacy["original_file_id"]],"content_version_id":legacy["version_id"]})
        p, old_files = preview(api,[release])
        assert len(old_files)==1
    old_db = data/"discavium.db"
    old_hash = sha(old_db)
    snapshot = table_snapshot(old_db)
    bk = cli(old, "-data-dir", data, "-backup")
    backup = Path(bk["directory"])
    assert bk["manifest"]["schema_version"]==31
    assert cli(old, "-verify-backup", backup)==bk["manifest"]
    backup_hash = {p.name:sha(p) for p in backup.iterdir() if p.is_file()}
    candidate = Path(cli(old, "-restore-backup", backup, "-restore-parent", forward)["restored_data_dir"])
    fallback = Path(cli(old, "-restore-backup", backup, "-restore-parent", rollback)["restored_data_dir"])
    # 从已校验的旧备份建立第三份独立副本；仅在该副本注入34号迁移的确定性失败。
    failure_parent=root/"failed-migration"
    failure_parent.mkdir()
    failure=Path(cli(old,"-restore-backup",backup,"-restore-parent",failure_parent)["restored_data_dir"])
    failure_db=failure/"discavium.db"
    with sqlite3.connect(failure_db) as conn:
        conn.execute("CREATE TABLE virtual_projection_epoch (sentinel TEXT NOT NULL)")
        conn.execute("INSERT INTO virtual_projection_epoch VALUES ('injected conflict')")
    before_failure=table_snapshot(failure_db)
    with sqlite3.connect(failure_db) as conn:
        old_migrations=conn.execute("SELECT * FROM schema_migrations ORDER BY version").fetchall()
        old_ddl=conn.execute("SELECT type,name,sql FROM sqlite_master ORDER BY type,name").fetchall()
    failed=subprocess.run([str(new),"-data-dir",str(failure),"-create-archive","must not be written"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=60)
    assert failed.returncode!=0 and "virtual_projection_epoch" in failed.stderr and "already exists" in failed.stderr, (failed.returncode,failed.stdout,failed.stderr)
    assert table_snapshot(failure_db)==before_failure
    with sqlite3.connect(failure_db) as conn:
        assert conn.execute("SELECT * FROM schema_migrations ORDER BY version").fetchall()==old_migrations
        assert conn.execute("SELECT max(version),count(*) FROM schema_migrations").fetchone()==(31,31)
        assert conn.execute("SELECT type,name,sql FROM sqlite_master ORDER BY type,name").fetchall()==old_ddl
        assert conn.execute("SELECT count(*) FROM sqlite_master WHERE name IN ('cue_confirmation','cue_confirmation_track','virtual_projection_release')").fetchone()==(0,)
        assert conn.execute("PRAGMA quick_check").fetchone()==("ok",)
        assert not conn.execute("PRAGMA foreign_key_check").fetchall()
        conn.execute("DROP TABLE virtual_projection_epoch")
    assert table_snapshot(failure_db)==snapshot
    with service(old,failure) as api:
        schema(api,31)
        restored, failed_projection=preview(api,[release])
        assert failed_projection==old_files and restored["snapshot_id"]==p["snapshot_id"]
    with service(new,failure) as api:
        schema(api,34)
        retried, retry_projection=preview(api,[release])
        assert retry_projection==old_files and retried["snapshot_id"]==p["snapshot_id"]
    retry_tables=table_snapshot(failure_db)
    for name,value in snapshot.items():
        assert retry_tables[name]==value,name
    print("V030_MIGRATION_FAILURE_ATOMIC_PASS old_schema=31 failed_migration=34 rollback_32_33=true schema_history=true business_unchanged=true old_restart=true retry_34=true projection_equal=true",flush=True)
    with service(new, candidate) as api:
        schema(api, 34)
        upgraded, current = preview(api,[release])
        assert current == old_files and upgraded["snapshot_id"]==p["snapshot_id"], (old_files,current)
    migrated = table_snapshot(candidate/"discavium.db")
    for name, value in snapshot.items():
        assert migrated[name] == value, name
    with service(old, fallback) as api:
        schema(api, 31)
        back, restored_files = preview(api,[release])
        assert restored_files == old_files and back["snapshot_id"]==p["snapshot_id"]
    assert table_snapshot(fallback/"discavium.db")==snapshot
    print(f"V030_RELEASED_SCHEMA_UPGRADE_PASS old_schema=31 new_schema=34 old_business_tables={len(snapshot)} old_projection_equal=true independent_rollback=true", flush=True)
    # Add actual new composite confirmation after migration; verify independent new recovery.
    with service(new, candidate) as api:
        release2 = api("/releases",{"title":"升级后复合"})["id"]
        disc2 = api("/discs",{"release_id":release2,"number":1})["id"]
        tracks = [api("/release-tracks",{"disc_id":disc2,"number":n,"title":f"复合{n}"})["id"] for n in (1,2)]
        def bind(name):
            f=files[name]
            return {"member_id":members[f["original_file_id"]],"location_id":f["location_id"],"version_id":f["version_id"]}
        req={"archive_id":archive,"target_disc_id":disc2,"cue":bind("album.cue"),"audio":bind("A.flac"),"additional_audio":[bind("B.flac")],"mode":0,"encoding":"UTF-8","show_short_htoa":False}
        q=api(f"/archives/{archive}/cue-preview",req)
        assert all(t["confirmable"] for t in q["tracks"]), q
        confirmation={"request_key":"v030-upgrade-composite-0001","preview":req,"token":q["token"],"coverage":"partial","mappings":[{"number":i+1,"track_id":t} for i,t in enumerate(tracks)]}
        receipt=api(f"/archives/{archive}/cue-confirm",confirmation)
        assert len(receipt["mappings"][0]["additional_track_asset_link_ids"])==1
        release3=api("/releases",{"title":"升级后隐藏轨"})["id"]
        disc3=api("/discs",{"release_id":release3,"number":1})["id"]
        track3=api("/release-tracks",{"disc_id":disc3,"number":1,"title":"正式曲目01"})["id"]
        hidden_req={"archive_id":archive,"target_disc_id":disc3,"cue":bind("hidden.cue"),"audio":bind("A.flac"),"mode":0,"encoding":"UTF-8","show_short_htoa":True}
        hp=api(f"/archives/{archive}/cue-preview",hidden_req)
        hidden_confirm={"request_key":"v030-upgrade-hidden-0001","preview":hidden_req,"token":hp["token"],"coverage":"partial","mappings":[{"number":1,"track_id":track3}]}
        hidden_receipt=api(f"/archives/{archive}/cue-confirm",hidden_confirm)
        pp, projections=preview(api,[release,release2,release3])
        assert len(projections)==5,projections
        derived=[f for f in projections if f.get("htoa_confirmation_id")]
        assert len(derived)==1 and derived[0]["track_id"]==track3 and derived[0]["source"]["asset_id"]==0,derived
    new_bk=cli(new,"-data-dir",candidate,"-backup")
    new_backup=Path(new_bk["directory"])
    assert new_bk["manifest"]["schema_version"]==34
    assert cli(new,"-verify-backup",new_backup)==new_bk["manifest"]
    recovered=Path(cli(new,"-restore-backup",new_backup,"-restore-parent",recovery)["restored_data_dir"])
    with service(new,recovered) as api:
        schema(api,34)
        assert api(f"/archives/{archive}/cue-confirm",confirmation)==receipt
        assert api(f"/archives/{archive}/cue-confirm",hidden_confirm)==hidden_receipt
        p2, projections2=preview(api,[release,release2,release3])
        assert projections2==projections and p2["snapshot_id"]==pp["snapshot_id"]
    assert table_snapshot(candidate/"discavium.db")==table_snapshot(recovered/"discavium.db")
    assert sha(old_db)==old_hash
    assert {p.name:sha(p) for p in backup.iterdir() if p.is_file()}==backup_hash
    assert {p.name:sha(p) for p in source.iterdir()}==original
    print("V030_SCHEMA34_RECOVERY_PASS composite_receipt=true htoa_receipt=true old_and_new_projection=true isolated_restore=true original_db_unchanged=true old_backup_unchanged=true sources_unchanged=true", flush=True)
