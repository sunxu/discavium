"""桌面系统挂载冒烟测试；不测安装权限、GUI、缓存一致性或完整 FLAC。"""
import json, os, pathlib, platform, subprocess, sys, tempfile, time

binary=os.path.abspath(sys.argv[1])
output=pathlib.Path(sys.argv[2]).resolve()
output.parent.mkdir(parents=True,exist_ok=True)
expected=b"Discavium synthetic read-only fixture: 0123456789abcdefghijklmnopqrstuvwxyz\n"
win=platform.system()=="Windows"
result={"platform":platform.platform(),"binary":binary,"status":"FAIL","phase":"prepare"}
proc=None
with tempfile.TemporaryDirectory(prefix="discavium-smoke-") as tmp:
    # WinFsp 接受空闲盘符或尚不存在的目录；使用当前会话空闲盘符。
    if win:
        import ctypes
        mask=ctypes.windll.kernel32.GetLogicalDrives()
        letter=next(c for c in "ZYXWVUTSRQP" if not mask & (1<<(ord(c)-65)))
        mount=letter+":"
        root=pathlib.Path(mount+"\\")
    else:
        root=pathlib.Path(tmp)/"mount"
        root.mkdir()
        mount=str(root)
    log=output.with_suffix(".mount.log")
    start=time.monotonic()
    try:
        result["phase"]="mount"
        with log.open("w",encoding="utf-8") as out:
            proc=subprocess.Popen([binary,"-mount",mount,"-control"],stdin=subprocess.PIPE,stdout=out,stderr=subprocess.STDOUT,text=True)
            probe=root/"d000"/"f000000.bin"
            for _ in range(150):
                if proc.poll() is not None: raise RuntimeError("挂载进程退出："+str(proc.returncode))
                try:
                    if probe.is_file():break
                except OSError:pass
                time.sleep(.2)
            else:raise RuntimeError("未观察到挂载文件")
            result["mount_ms"]=(time.monotonic()-start)*1000
            result["phase"]="read"
            assert len(list(root.iterdir()))==100
            items=list((root/"d000").iterdir())
            assert len(items)==1000 and len(set(items))==1000
            for i in range(100):
                f=root/("d%03d"%i)/("f%06d.bin"%i)
                assert f.stat().st_size==len(expected)
                with f.open("rb") as fp:
                    fp.seek(7);assert fp.read(13)==expected[7:20]
                    fp.seek(0);assert fp.read()==expected
                    assert fp.read()==b""
            result["phase"]="readonly"
            try:
                with probe.open("r+b"): pass
            except OSError:pass
            else:raise RuntimeError("写入打开未拒绝")
            try:
                (root/"missing").stat()
            except FileNotFoundError:pass
            else:raise RuntimeError("不存在路径返回成功")
            result["phase"]="unmount"
            proc.stdin.write("stop\n");proc.stdin.flush()
            proc.wait(timeout=30)
            if proc.returncode!=0:raise RuntimeError("卸载进程返回错误 "+str(proc.returncode))
            for _ in range(50):
                if not probe.exists():break
                time.sleep(.1)
            else:raise RuntimeError("卸载后测试文件仍可见")
            result["status"]="PASS"
            result["phase"]="complete"
    except Exception as exc:
        result["error"]=repr(exc)
    finally:
        if proc is not None and proc.poll() is None:
            try:
                proc.stdin.write("stop\n");proc.stdin.flush()
                proc.wait(timeout=10)
            except Exception:
                proc.kill();proc.wait(timeout=10)
        output.write_text(json.dumps(result,indent=2),encoding="utf-8")
        print(json.dumps(result,indent=2))
        if log.exists():print(log.read_text(errors="replace")[-12000:])
sys.exit(0 if result["status"]=="PASS" else 1)
