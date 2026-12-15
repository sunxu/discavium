"""实际生产服务的首次单动作挂载；使用独立只读保留源与已核验管理冷库。"""
import json
import os
import signal
import socket
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

binary, data, point = sys.argv[1:]
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    port = sock.getsockname()[1]
base = f"http://127.0.0.1:{port}/api"
proc = subprocess.Popen([binary, "-data-dir", data, "-port", str(port)])
mount = "/virtual-mount"

def req(path, body=None, timeout=15):
    headers = {}
    if body is not None:
        headers = {"X-Discavium-Write": "1", "Content-Type": "application/json"}
    payload = None if body is None else json.dumps(body).encode()
    with urllib.request.urlopen(urllib.request.Request(base + path, payload, headers), timeout=timeout) as res:
        raw = res.read()
        return json.loads(raw) if raw else None

try:
    deadline = time.monotonic() + 30
    while True:
        if proc.poll() is not None:
            raise RuntimeError("production service exited")
        try:
            if req("/health", timeout=2)["status"] == "ok":
                break
        except (OSError, ValueError, KeyError):
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError("production service startup timeout")
        time.sleep(.15)
    assert req(mount)["state"] == "idle"
    assert req(mount + "/last-path")["path"] == ""
    cfg, = req(mount + "/configs")
    cfg["settings"]["naming"]["layout"] = "flat"
    started = time.monotonic()
    result = req(mount + "/apply", {"config": cfg, "path": point}, timeout=31*60)
    elapsed = time.monotonic() - started
    status = result["status"]
    assert status["state"] == "mounted" and status["config_id"] == cfg["id"]
    assert status["path"] == point and status["file_count"] == 100000
    assert result["issue_count"] == 0
    assert result["audio_stats"]["recomputed"] == 100000
    assert req(mount + "/last-path")["path"] == point
    seen = []
    count = 0
    for directory, _, names in os.walk(point):
        for name in names:
            assert name.lower().endswith(".flac")
            p = Path(directory) / name
            st = p.stat()
            assert st.st_size > 42 and st.st_mtime_ns > 0
            count += 1
            if len(seen) < 8:
                seen.append(p)
    assert count == 100000
    for sample in seen:
        subprocess.run(["flac", "--silent", "--test", str(sample)], check=True)
    req(mount + "/unmount", {}, timeout=30)
    assert req(mount)["state"] == "idle"
    assert not os.path.ismount(point)
    print(f"V080_COLD_HTTP_APPLY_PASS tracks={count} elapsed_seconds={elapsed:.3f} sampled_flac={len(seen)} actual_mount=true remembered_success=true normal_unmount=true", flush=True)
finally:
    if proc.poll() is None:
        # Production shutdown owns normal unmount; never force or delete mounted roots.
        proc.send_signal(signal.SIGINT)
        proc.wait(timeout=60)
