"""仅独立临时库：真实旧版→候选升级/恢复/实际挂载；不接收生产路径。"""
import contextlib
import hashlib
import json
import os
from pathlib import Path
import signal
import shutil
import platform
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
import urllib.request

old, new = [Path(v).resolve(strict=True) for v in sys.argv[1:3]]
assert len(sys.argv)==4, 'usage: python3 script.py OLD_BINARY NEW_BINARY EXPECTED_REVISION'
expected_revision=sys.argv[3]

# 本机隔离服务必须直连，避免环境代理或 macOS 系统代理介入。
local_http = urllib.request.build_opener(urllib.request.ProxyHandler({}))
assert platform.system() in ('Darwin','Linux')
assert shutil.which('flac'), 'flac test tool required'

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
                with local_http.open(req, timeout=60) as resp:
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
                # 如果状态无法确认，保留进程和现场；不得强杀持有挂载的服务。
                try:
                    state=api("/virtual-mount")["state"]
                except Exception as exc:
                    raise RuntimeError(f"挂载状态未知，保留独立服务 PID {proc.pid}, {data}") from exc
                if state!="idle":
                    raise RuntimeError(f"挂载未确认卸载，保留独立服务 PID {proc.pid}, {data}")
                proc.send_signal(signal.SIGINT)
                try:
                    assert proc.wait(15)==0
                except subprocess.TimeoutExpired:
                    raise RuntimeError(f"服务未正常退出，保留 PID {proc.pid}, {data}")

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

# 永远保留本次独立临时目录：即使异常或卸载状态不确定，也不递归删除。
@contextlib.contextmanager
def isolated():
    root=Path(tempfile.mkdtemp(prefix="discavium-v030-site-")).resolve()
    print("V030_ISOLATED_WORKSPACE",root,flush=True)
    yield root

assert cli(old,"-version")["revision"]=="2a79f1e2986c7bc3309eb306e04e0306cb73e512"
version=cli(new,"-version")
assert version["revision"]==expected_revision and not version["modified"] and version["cgo_enabled"]=="0",version
# 若为候选解包目录，则核对原 manifest。Linux源码试验无manifest，仅验证流程。
manifest=new.parent/"manifest.json"
if manifest.is_file():
    m=json.loads(manifest.read_text())
    assert m["revision"]==expected_revision and m["sha256"]==sha(new) and m["bytes"]==new.stat().st_size and m["embedded_web"] and version["embedded_web"],m
    print("V030_CANDIDATE_BINARY_IDENTITY_PASS",version["os"],version["arch"],sha(new),flush=True)
else:
    assert os.environ.get("DISCAVIUM_SITE_SOURCE_EXPERIMENT")=="1","冻结候选缺少manifest，停止"
    print("V030_SOURCE_EXPERIMENT_ONLY",flush=True)

def decode(file):
    return subprocess.run(["flac","-d","-c","--silent","--force-raw-format","--endian=little","--sign=signed",str(file)],check=True,stdout=subprocess.PIPE,timeout=30).stdout

def verify_mount(api, root, ids, projections, expected):
    point=root/"mount"
    point.mkdir()
    status=api("/virtual-mount/mount",{"release_ids":ids,"path":str(point)})
    assert status["state"]=="mounted",status
    try:
        files=sorted(p for p in point.rglob("*.flac") if p.is_file())
        assert {str(p.relative_to(point)) for p in files}=={f["path"] for f in projections},files
        for f in projections:
            path=point/f["path"]
            key=(f["track_id"],bool(f.get("htoa_confirmation_id")))
            assert path.stat().st_size==f["size"],f
            assert decode(path)==expected[key],f
            with path.open("rb") as stream:
                all_bytes=stream.read()
                for offset in (0,1,len(all_bytes)//2,len(all_bytes)-3):
                    stream.seek(offset)
                    assert stream.read(17)==all_bytes[offset:offset+17]
            try:
                fd=os.open(path,os.O_WRONLY)
            except OSError:
                pass
            else:
                os.close(fd)
                raise AssertionError("只读打开保护失败")
    finally:
        status=api("/virtual-mount/unmount",{})
        assert status["state"]=="idle" and not list(point.iterdir()),status
    print("V030_SITE_REAL_MOUNT_PASS",platform.system(),"files=5 independent_pcm=true exact_size=true random_read=true read_only=true normal_unmount=true",flush=True)

with isolated() as root:
    source, data, forward, rollback, recovery = [root / n for n in ("source","old","forward","rollback","recovery")]
    for p in (source, data, forward, rollback, recovery):
        p.mkdir()
    # 两个不同的合法PCM整轨，各1764帧；独立编码，不使用产品自编码作为真值。
    pcm_a=b"".join(((i*17)%65536).to_bytes(2,"little")+((i*31)%65536).to_bytes(2,"little") for i in range(1764))
    pcm_b=bytes(v^0x5a for v in pcm_a)
    for name,pcm in (("legacy",pcm_a),("A",pcm_a),("B",pcm_b)):
        raw_path=root/(name+".raw")
        raw_path.write_bytes(pcm)
        subprocess.run(["flac","--silent","--force-raw-format","--endian=little","--sign=signed","--channels=2","--bps=16","--sample-rate=44100","-o",str(source/(name+".flac")),str(raw_path)],check=True,timeout=30)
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
    # 从已校验的旧备份建立第三份独立副本；仅在该副本注入35号迁移的确定性失败。
    failure_parent=root/"failed-migration"
    failure_parent.mkdir()
    failure=Path(cli(old,"-restore-backup",backup,"-restore-parent",failure_parent)["restored_data_dir"])
    failure_db=failure/"discavium.db"
    with sqlite3.connect(failure_db) as conn:
        conn.execute("CREATE TABLE virtual_projection_manifest (sentinel TEXT NOT NULL)")
        conn.execute("INSERT INTO virtual_projection_manifest VALUES ('injected conflict')")
    before_failure=table_snapshot(failure_db)
    with sqlite3.connect(failure_db) as conn:
        old_migrations=conn.execute("SELECT * FROM schema_migrations ORDER BY version").fetchall()
        old_ddl=conn.execute("SELECT type,name,sql FROM sqlite_master ORDER BY type,name").fetchall()
    failed=subprocess.run([str(new),"-data-dir",str(failure),"-create-archive","must not be written"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,timeout=60)
    assert failed.returncode!=0 and "virtual_projection_manifest" in failed.stderr and "already exists" in failed.stderr, (failed.returncode,failed.stdout,failed.stderr)
    assert table_snapshot(failure_db)==before_failure
    with sqlite3.connect(failure_db) as conn:
        assert conn.execute("SELECT * FROM schema_migrations ORDER BY version").fetchall()==old_migrations
        assert conn.execute("SELECT max(version),count(*) FROM schema_migrations").fetchone()==(31,31)
        assert conn.execute("SELECT type,name,sql FROM sqlite_master ORDER BY type,name").fetchall()==old_ddl
        assert conn.execute("SELECT count(*) FROM sqlite_master WHERE name IN ('cue_confirmation','cue_confirmation_track')").fetchone()==(0,)
        assert conn.execute("PRAGMA quick_check").fetchone()==("ok",)
        assert not conn.execute("PRAGMA foreign_key_check").fetchall()
        conn.execute("DROP TABLE virtual_projection_manifest")
    assert table_snapshot(failure_db)==snapshot
    with service(old,failure) as api:
        schema(api,31)
        restored, failed_projection=preview(api,[release])
        assert failed_projection==old_files and restored["snapshot_id"]==p["snapshot_id"]
    with service(new,failure) as api:
        schema(api,35)
        retried, retry_projection=preview(api,[release])
        assert retry_projection==old_files and retried["snapshot_id"]==p["snapshot_id"]
    retry_tables=table_snapshot(failure_db)
    for name,value in snapshot.items():
        assert retry_tables[name]==value,name
    print("V030_MIGRATION_FAILURE_ATOMIC_PASS old_schema=31 failed_migration=35 rollback_32_33_34=true schema_history=true business_unchanged=true old_restart=true retry_35=true projection_equal=true",flush=True)
    with service(new, candidate) as api:
        schema(api, 35)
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
    print(f"V030_RELEASED_SCHEMA_UPGRADE_PASS old_schema=31 new_schema=35 old_business_tables={len(snapshot)} old_projection_equal=true independent_rollback=true", flush=True)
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
        selection={"release_ids":[release,release2,release3]}
        initial=api("/virtual-mount/preparation",selection)
        assert initial["releases"]==3 and initial["tracks"]==4,initial
        done=api("/virtual-mount/prepare",selection)
        assert done["current_releases"]==3 and done["current_tracks"]==4,done
        assert api("/virtual-mount")["state"]=="idle"
        pp, projections=preview(api,selection["release_ids"])
        print("V030_SITE_VISIBLE_PREPARATION_PASS explicit=true current=true no_publication=true",flush=True)
        assert len(projections)==5,projections
        derived=[f for f in projections if f.get("htoa_confirmation_id")]
        assert len(derived)==1 and derived[0]["track_id"]==track3 and derived[0]["source"]["asset_id"]==0,derived
    new_bk=cli(new,"-data-dir",candidate,"-backup")
    new_backup=Path(new_bk["directory"])
    assert new_bk["manifest"]["schema_version"]==35
    assert cli(new,"-verify-backup",new_backup)==new_bk["manifest"]
    recovered=Path(cli(new,"-restore-backup",new_backup,"-restore-parent",recovery)["restored_data_dir"])
    with service(new,recovered) as api:
        schema(api,35)
        assert api(f"/archives/{archive}/cue-confirm",confirmation)==receipt
        assert api(f"/archives/{archive}/cue-confirm",hidden_confirm)==hidden_receipt
        selection={"release_ids":[release,release2,release3]}
        initial=api("/virtual-mount/preparation",selection)
        assert initial["current_releases"]==0,initial
        done=api("/virtual-mount/prepare",selection)
        assert done["current_releases"]==3 and done["current_tracks"]==4,done
        p2, projections2=preview(api,selection["release_ids"])
        print("V030_SITE_RESTORED_PREPARATION_PASS derived_rebuilt=true business_preserved=true",flush=True)
        assert projections2==projections and p2["snapshot_id"]==pp["snapshot_id"]
        expected={(track,False):pcm_a,(tracks[0],False):pcm_a+pcm_b[:588*4],(tracks[1],False):pcm_b[588*4:],(track3,False):pcm_a[588*4:1176*4],(track3,True):pcm_a[:588*4]}
        verify_mount(api,root,[release,release2,release3],projections2,expected)
    assert table_snapshot(candidate/"discavium.db")==table_snapshot(recovered/"discavium.db")
    assert sha(old_db)==old_hash
    assert {p.name:sha(p) for p in backup.iterdir() if p.is_file()}==backup_hash
    assert {p.name:sha(p) for p in source.iterdir()}==original
    print("V030_SCHEMA35_RECOVERY_PASS composite_receipt=true htoa_receipt=true old_and_new_projection=true isolated_restore=true original_db_unchanged=true old_backup_unchanged=true sources_unchanged=true", flush=True)
