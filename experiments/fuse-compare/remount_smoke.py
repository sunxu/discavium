"""同进程两次挂载与有限忙碌保护实验，不使用真实音乐。"""
import hashlib, json, os, pathlib, platform, random, struct, subprocess, sys, tempfile, time, wave, zlib

binary=os.path.abspath(sys.argv[1])
output=pathlib.Path(sys.argv[2]).resolve()
output.parent.mkdir(parents=True,exist_ok=True)
win=platform.system()=="Windows"
notify="--notify" in sys.argv[3:]
invalidate="--invalidate" in sys.argv[3:]
shrink="--shrink" in sys.argv[3:]
result={"platform":platform.platform(),"status":"FAIL","phase":"prepare","checks":[],"shrink":shrink}
def run(*args):
    return subprocess.check_output(args,stderr=subprocess.PIPE)
def png():
    def chunk(k,b):
        return struct.pack(">I",len(b))+k+b+struct.pack(">I",zlib.crc32(k+b)&0xffffffff)
    return b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">IIBBBBB",2,2,8,2,0,0,0))+chunk(b"IDAT",zlib.compress((b"\0"+b"\x01\x02\x03"*2)*2))+chunk(b"IEND",b"")
def check(name,ok):
    result["checks"].append({"name":name,"pass":bool(ok)})
    if not ok:raise AssertionError(name)
def sha(b):return hashlib.sha256(b).hexdigest()
def handle_info(fp):
    info={}
    try:info["fstat"]=os.fstat(fp.fileno()).st_size
    except OSError as exc:info["fstat_error"]=repr(exc)
    if win:
        import ctypes, msvcrt
        from ctypes import wintypes
        kernel=ctypes.WinDLL("kernel32",use_last_error=True)
        getsize=kernel.GetFileSizeEx
        getsize.argtypes=[wintypes.HANDLE,ctypes.POINTER(ctypes.c_longlong)]
        getsize.restype=wintypes.BOOL
        size=ctypes.c_longlong()
        if getsize(msvcrt.get_osfhandle(fp.fileno()),ctypes.byref(size)):
            info["native_size"]=size.value
        else:info["native_error"]=ctypes.get_last_error()
    return info
def stale_read(fp,pos):
    # 必须在旧、新文件共同的有效区间内明确报错，不接受空字节假 EOF。
    fp.seek(pos)
    try:
        got=fp.read(64)
    except OSError as exc:
        result.setdefault("stale_errors",[]).append({"offset":pos,"error":repr(exc)})
        return True
    result.setdefault("stale_unexpected_reads",[]).append({"offset":pos,"length":len(got),"sha256":sha(got)})
    return False
def current_size(info,size):
    return all(info.get(k)==size for k in (["fstat","native_size"] if win else ["fstat"]))
def stale_attr_safe(info,size):
    # 已失效句柄的 OS 缓存属性可能仍可读；仅允许明确错误或当前版本大小。
    # 不允许成功返回过时大小，且每次探测后都必须重新检查新句柄。
    return all((info.get(k)==size if k in info else err in info) for k,err in ([("fstat","fstat_error"),("native_size","native_error")] if win else [("fstat","fstat_error")]))
def pcm(path):
    return run("flac","-d","-s","-c","--force-raw-format","--endian=little","--sign=signed",str(path))
with tempfile.TemporaryDirectory(prefix="discavium-version-") as tmp:
    root=pathlib.Path(tmp)
    source=root/"source.flac";cover=root/"cover.png";wav=root/"source.wav"
    cover.write_bytes(png())
    rng=random.Random(42)
    raw=rng.randbytes(44100*4*2)
    with wave.open(str(wav),"wb") as f:
        f.setnchannels(2);f.setsampwidth(2);f.setframerate(44100);f.writeframes(raw)
    run("flac","-s","-f","-o",str(source),str(wav))
    before=source.read_bytes()
    title1="Version A"
    # 保持明显的头部长度差异，同时低于 Windows CreateProcess 命令行上限。
    title2="Version B "+"updated-"*2048
    if shrink:title1,title2=title2,title1
    args=["-flac-source",str(source),"-flac-cover",str(cover),"-flac-title",title1]
    a=run(binary,*args,"-emit-flac")
    b=run(binary,"-flac-source",str(source),"-flac-cover",str(cover),"-flac-title",title2,"-emit-flac")
    result.update({"old_size":len(a),"new_size":len(b),"old_sha256":sha(a),"new_sha256":sha(b)})
    check("versions differ",len(a)!=len(b) and a!=b)
    if win:
        import ctypes
        mask=ctypes.windll.kernel32.GetLogicalDrives()
        letter=next(c for c in "ZYXWVUTSRQP" if not mask & (1<<(ord(c)-65)))
        mount=letter+":"
        mnt=pathlib.Path(mount+"\\")
    else:
        mnt=root/"mount";mnt.mkdir();mount=str(mnt)
    track=mnt/"track.flac"
    log=output.with_suffix(".mount.log")
    proc=None
    unchanged=mnt/"unchanged.flac"
    def send(cmd):
        proc.stdin.write(cmd+"\n");proc.stdin.flush()
    def wait_log(mark,offset=0,timeout=20):
        deadline=time.monotonic()+timeout
        while time.monotonic()<deadline:
            if proc.poll() is not None:raise RuntimeError("服务提前退出")
            s=log.read_text(errors="replace")[offset:]
            if mark in s:return s
            time.sleep(.05)
        raise RuntimeError("缺少日志 "+mark)
    def log_offset():return len(log.read_text(errors="replace"))
    def verify(path,expected):
        check("size "+path.name,path.stat().st_size==len(expected))
        with path.open("rb",buffering=0) as fp:
            check("full "+path.name,fp.read()==expected)
            for pos in (0,len(expected)//2,len(expected)-7):
                fp.seek(pos);check("range "+path.name,fp.read(64)==expected[pos:pos+64])
            check("EOF "+path.name,fp.seek(0,os.SEEK_END)==len(expected) and fp.read(1)==b"")
    try:
        result["phase"]="mount A"
        with log.open("w",encoding="utf-8") as out:
            proc=subprocess.Popen([binary,"-mount",mount,"-remount-test",*args,"-flac-next-title",title2],stdin=subprocess.PIPE,stdout=out,stderr=subprocess.STDOUT,text=True)
            wait_log("SESSION_READY version=A")
            verify(track,a);verify(unchanged,a)
            result["phase"]="prepare B"
            send("prepare");wait_log("PENDING_B")
            with track.open("rb",buffering=0) as old:
                check("old initial bytes",old.read()==a)
                verify(track,a);verify(unchanged,a)
                result["phase"]="busy"
                off=log_offset();send("refresh")
                wait_log("REFRESH_REFUSED",off)
                old.seek(0);check("old survives refusal",old.read()==a)
                verify(track,a)
            result["phase"]="unmount and injected failure"
            # OS 可以延迟释放打开记录；重复安全尝试，不允许强制卸载。
            for _ in range(40):
                off=log_offset();send("fail-next")
                deadline=time.monotonic()+20
                while time.monotonic()<deadline:
                    if proc.poll() is not None:raise RuntimeError("服务提前退出")
                    s=log.read_text(errors="replace")[off:]
                    if "REFRESH_REFUSED" in s or "REFRESH_FAILED" in s:break
                    time.sleep(.05)
                else:raise RuntimeError("未收到刷新结果")
                if "REFRESH_FAILED pending=B injected=true" in s:break
                time.sleep(.25)
            else:raise RuntimeError("关闭句柄后仍忙碌")
            check("old mount gone",not track.exists())
            check("unchanged mount gone",not unchanged.exists())
            result["phase"]="retry B"
            off=log_offset();send("refresh");wait_log("SESSION_READY version=B",off)
            check("same process",proc.poll() is None and "pid="+str(proc.pid) in log.read_text(errors="replace")[off:])
            verify(track,b);verify(unchanged,a)
            check("new PCM",pcm(track)==raw)
            check("unchanged PCM",pcm(unchanged)==raw)
            check("source unchanged",source.read_bytes()==before)
            result["phase"]="stop"
            send("stop");proc.wait(timeout=30)
            check("exit",proc.returncode==0)
            check("mount gone",not track.exists())
            result["status"]="PASS";result["phase"]="complete"
    except Exception as exc:result["error"]=repr(exc)
    finally:
        if proc is not None and proc.poll() is None:
            try:send("stop");proc.wait(timeout=15)
            except Exception:
                # 仅隔离的合成测试进程故障清理，不作为安全卸载通过证据。
                proc.kill();proc.wait(timeout=10)
        output.write_text(json.dumps(result,indent=2),encoding="utf-8")
        print(json.dumps(result,indent=2))
        if log.exists():print(log.read_text(errors="replace")[-12000:])
sys.exit(0 if result["status"]=="PASS" else 1)
