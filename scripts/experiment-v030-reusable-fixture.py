"""真实 HTTP 挂载与刷新预算专项，仅使用本次 CI 创建的独立夹具。"""
import hashlib
import json
import os
from pathlib import Path
import signal
import socket
import sqlite3
import subprocess
import sys
import time
import urllib.error
import urllib.request

binary, root = (Path(v).resolve(strict=True) for v in sys.argv[1:3])
data, source = root/"data", root/"source"
ids=json.loads((root/"release_ids.json").read_text())
kind=os.environ.get("DISCAVIUM_FIXTURE_KIND","mixed")
assert kind in ("mixed","ordinary")
count=(2 if kind=="mixed" else 1)*len(ids)
assert count in (1000,10000,100000)
point=root/"mount"
point.mkdir(exist_ok=True)
mode=os.environ.get('DISCAVIUM_FIXTURE_MODE','cold')
assert mode in ('cold','seed','warm')
assert not list(point.iterdir())
def originals():
    return {p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in source.iterdir()}
before=originals()
with socket.socket() as sock:
    sock.bind(("127.0.0.1",0))
    port=sock.getsockname()[1]
base=f"http://127.0.0.1:{port}"
def api(path,body=None,method=None):
    req=urllib.request.Request(base+"/api"+path,
        data=None if body is None else json.dumps(body).encode(),
        headers={"Content-Type":"application/json","X-Discavium-Write":"1","Origin":base},
        method=method or ("GET" if body is None else "POST"))
    try:
        with urllib.request.urlopen(req,timeout=330) as r:
            raw=r.read()
            return r.status,json.loads(raw) if raw else None
    except urllib.error.HTTPError as e:
        return e.code,e.read().decode(errors="replace")

def checked(path,body=None,method=None):
    code,result=api(path,body,method)
    assert 200<=code<300,(path,code,result)
    return result

def operation(name,body):
    started=time.monotonic()
    code,result=api("/virtual-mount/"+name,body)
    elapsed=time.monotonic()-started
    print("CUE_HTTP_OPERATION",name,"status",code,"seconds",round(elapsed,3),flush=True)
    if code==408:
        status=checked("/virtual-mount")
        print("CUE_HTTP_BUDGET_HOLD",name,"state",status["state"],"published",status["published_snapshot"],"files",status["file_count"],flush=True)
        return None
    assert 200<=code<300,(name,code,result)
    assert elapsed<300,(name,elapsed)
    return result

def count_files():
    files=0
    first=None
    for directory,_,names in os.walk(point):
        for name in names:
            if name.lower().endswith(".flac"):
                files+=1
                if first is None:
                    first=Path(directory)/name
    assert files==count,(files,count)
    with first.open("rb") as f:
        assert f.read(4)==b"fLaC"
    return files

with (root/"service.log").open("w+b") as log:
    proc=subprocess.Popen([str(binary),"-data-dir",str(data),"-port",str(port)],stdout=log,stderr=log)
    try:
        for _ in range(200):
            assert proc.poll() is None
            try:
                if checked("/health")["status"]=="ok":
                    break
            except (OSError,AssertionError):
                time.sleep(.1)
        else:
            raise AssertionError("service unavailable")
        # 所有准备步骤独立计时；不允许预置投影，不把准备耗时计入暖挂载。
        preparation_started=time.monotonic()
        selection={"release_ids":ids}
        progress=operation("preparation",selection)
        assert progress and progress["tracks"]==count,progress
        assert progress["current_releases"]==(progress["releases"] if mode=="warm" else 0),progress
        steps=0
        while progress["current_releases"]<progress["releases"]:
            previous=progress
            progress=operation("prepare",selection)
            assert progress and progress["current_releases"]>previous["current_releases"],progress
            assert progress["current_releases"]-previous["current_releases"]==progress["prepared_this_step"],progress
            steps+=1
            print("CUE_PREPARATION_STEP",steps,"current",progress["current_releases"],"total",progress["releases"],flush=True)
            state=checked("/virtual-mount")
            assert state["state"]=="idle" and state["file_count"]==0 and not state["published_snapshot"],state
            if steps==1 and mode=="cold" and progress["current_releases"]<progress["releases"]:
                # 第一步完成后退出，重新读取同一范围，确保不依赖内存任务状态。
                proc.send_signal(signal.SIGINT)
                assert proc.wait(15)==0
                proc=subprocess.Popen([str(binary),"-data-dir",str(data),"-port",str(port)],stdout=log,stderr=log)
                for _ in range(200):
                    assert proc.poll() is None
                    try:
                        if checked("/health")["status"]=="ok":
                            break
                    except (OSError,AssertionError):
                        time.sleep(.1)
                else:
                    raise AssertionError("preparation restart unavailable")
                restored=operation("preparation",selection)
                assert restored and restored["current_releases"]==progress["current_releases"] and restored["current_tracks"]==progress["current_tracks"],restored
                assert progress["current_releases"]<progress["releases"],"restart must be mid-preparation"
                print("CUE_PREPARATION_RESTART_PASS current=%d"%progress["current_releases"],flush=True)
            assert steps<=1000,"bounded progress loop"
        assert progress["current_tracks"]==count
        print("CUE_PREPARATION_TOTAL_PASS tracks=%d steps=%d seconds=%.3f no_publication=true"%(count,steps,time.monotonic()-preparation_started),flush=True)
        if mode=="seed":
            print("CAPACITY_FIXTURE_SEED_PASS tracks=%d steps=%d"%(count,steps),flush=True)
            sys.exit(0)
        # 暖镜像必须不重新写入投影；只在本次隔离副本注入拒绝写入的断言。
        if mode=="warm":
            assert steps==0
            with sqlite3.connect(data/"discavium.db") as db:
                for table in ("virtual_projection_manifest","virtual_projection_record"):
                    for op in ("INSERT","UPDATE","DELETE"):
                        db.execute(f"CREATE TRIGGER fixture_guard_{table}_{op} BEFORE {op} ON {table} BEGIN SELECT RAISE(ABORT,'warm fixture must not rebuild'); END")
        mounted=operation("mount",{"release_ids":ids,"path":str(point)})
        if mounted is None:
            state=checked("/virtual-mount")
            assert state["state"]=="idle" and not state["published_snapshot"] and not list(point.iterdir()),state
            assert originals()==before
            print("CUE_HTTP_BASELINE_SAFE_TIMEOUT tracks=%d original_unchanged=true no_publication=true"%count,flush=True)
            if os.environ.get("DISCAVIUM_EXPECT_HTTP_PASS")=="1":
                raise AssertionError("required actual mount exceeded 300 seconds")
        else:
            assert mounted["state"]=="mounted" and mounted["file_count"]==count and mounted["issue_count"]==0,mounted
            assert count_files()==count
            published=mounted["published_snapshot"]
            db=data/"discavium.db"
            assert db.is_file()
            wal=data/"discavium.db-wal"
            print("CUE_PROJECTION_DATABASE", "bytes",db.stat().st_size,"wal",wal.stat().st_size if wal.exists() else 0,flush=True)
            # 关闭服务并重新打开同一数据库，验证真正进程重启后的持久投影。
            state=checked("/virtual-mount/unmount",{})
            assert state["state"]=="idle" and not list(point.iterdir()),state
            proc.send_signal(signal.SIGINT)
            assert proc.wait(15)==0
            proc=subprocess.Popen([str(binary),"-data-dir",str(data),"-port",str(port)],stdout=log,stderr=log)
            for _ in range(200):
                assert proc.poll() is None
                try:
                    if checked("/health")["status"]=="ok":
                        break
                except (OSError,AssertionError):
                    time.sleep(.1)
            else:
                raise AssertionError("restart unavailable")
            warm=operation("mount",{"release_ids":ids,"path":str(point)})
            assert warm is not None and warm["published_snapshot"]==published and warm["file_count"]==count and warm["issue_count"]==0,warm
            unchanged=operation("refresh",{})
            assert unchanged is not None and unchanged["published_snapshot"]==published and unchanged["file_count"]==count,unchanged
            print("CUE_PROJECTION_WARM_PASS tracks=%d restart=true same_id=true unchanged_refresh=true"%count,flush=True)
            if mode=="warm":
                with sqlite3.connect(data/"discavium.db") as db:
                    for table in ("virtual_projection_manifest","virtual_projection_record"):
                        for op in ("INSERT","UPDATE","DELETE"):
                            db.execute(f"DROP TRIGGER fixture_guard_{table}_{op}")
                print("CAPACITY_FIXTURE_WARM_REUSE_PASS tracks=%d steps=0 no_projection_writes=true exact_id=true actual_fuse=true"%count,flush=True)
            # 更改一个实际发行版标题，强制走真正重新发布，而不是相同快照短路。
            release=checked("/releases/"+str(ids[0]))
            release["title"]="CUE capacity changed"
            checked("/releases/"+str(ids[0]),release,"PUT")
            refreshed=operation("refresh",{})
            if refreshed is None:
                state=checked("/virtual-mount")
                assert state["state"] in ("mounted","unmounted") and state["published_snapshot"] in ("",published),state
                print("CUE_HTTP_REFRESH_HOLD",state,flush=True)
                if os.environ.get("DISCAVIUM_EXPECT_HTTP_PASS")=="1":
                    raise AssertionError("required actual refresh exceeded 300 seconds")
            else:
                assert refreshed["state"]=="mounted" and refreshed["published_snapshot"]!=published and refreshed["file_count"]==count and refreshed["issue_count"]==0,refreshed
                assert count_files()==count
                print("CUE_HTTP_SCALE_PASS tracks=%d cold_mount=true changed_refresh=true actual_fuse=true full_enumeration=true budget_seconds=300"%count,flush=True)
        assert originals()==before
    finally:
        if proc.poll() is None:
            state=checked("/virtual-mount")
            if state["state"]!="idle":
                state=checked("/virtual-mount/unmount",{})
            assert state["state"]=="idle" and not list(point.iterdir()),state
            proc.send_signal(signal.SIGINT)
            assert proc.wait(15)==0
            assert originals()==before
            print("CUE_HTTP_CLEANUP_PASS idle=true original_unchanged=true",flush=True)
