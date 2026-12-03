"""同路径版本更新测试；保留旧 inode，观察平台真实缓存和已打开句柄。
不使用真实音乐，不强制刷新系统缓存，不绕过 OS 失败。
"""
import hashlib, json, os, pathlib, platform, random, struct, subprocess, sys, tempfile, time, wave, zlib

binary=os.path.abspath(sys.argv[1])
output=pathlib.Path(sys.argv[2]).resolve()
output.parent.mkdir(parents=True,exist_ok=True)
win=platform.system()=="Windows"
notify="--notify" in sys.argv[3:]
invalidate="--invalidate" in sys.argv[3:]
shrink="--shrink" in sys.argv[3:]
result={"platform":platform.platform(),"status":"FAIL","phase":"prepare","checks":[],"notify":notify,"invalidate":invalidate,"shrink":shrink}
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
    try:
        result["phase"]="mount"
        with log.open("w",encoding="utf-8") as out:
            proc=subprocess.Popen([binary,"-mount",mount,"-control",*args,"-flac-next-title",title2,"-version-trace",*(["-version-notify"] if notify else []),*(["-version-invalidate-old"] if invalidate else [])],stdin=subprocess.PIPE,stdout=out,stderr=subprocess.STDOUT,text=True)
            for _ in range(150):
                if proc.poll() is not None:raise RuntimeError("挂载进程提前退出")
                if track.is_file():break
                time.sleep(.2)
            else:raise RuntimeError("挂载超时")
            result["phase"]="old"
            check("old path size",track.stat().st_size==len(a))
            with track.open("rb",buffering=0) as old:
                check("old initial full read",old.read()==a)
                old.seek(0)
                check("old initial prefix",old.read(64)==a[:64])
                result["phase"]="publish"
                start=time.monotonic()
                proc.stdin.write("next\n");proc.stdin.flush()
                for _ in range(100):
                    if "VERSION_PUBLISHED" in log.read_text(errors="replace"):break
                    if proc.poll() is not None:raise RuntimeError("发布期间进程退出")
                    time.sleep(.05)
                else:raise RuntimeError("未确认版本发布")
                if invalidate:
                    result["phase"]="stale_immediate"
                    check("stale read immediately after publication",stale_read(old,0))
                # WinFsp 本身有 1000 ms 属性缓存；限定 3 s 可见窗口。
                # 等待自然过期，不在测试中清空 OS 缓存。
                result["phase"]="new_lookup"
                while time.monotonic()-start<3:
                    if track.stat().st_size==len(b):break
                    time.sleep(.05)
                result["visibility_ms"]=(time.monotonic()-start)*1000
                check("new path size",track.stat().st_size==len(b))
                result["phase"]="both_open"
                with track.open("rb",buffering=0) as new:
                    check("new full read",new.read()==b)
                    if invalidate:
                        # 旧句柄保持打开，穿越两次 Windows 属性缓存自然过期。
                        # 每次先访问旧属性/内容，再验证新句柄与路径。
                        for iteration in range(3):
                            if iteration:time.sleep(1.2)
                            for pos in (0,min(len(a),len(b))//2):
                                check(f"stale read {iteration}:{pos}",stale_read(old,pos))
                            old_info=handle_info(old)
                            new_info=handle_info(new)
                            result.setdefault("attribute_samples",[]).append({"iteration":iteration,"old":old_info,"new":new_info})
                            check(f"stale attributes safe {iteration}",stale_attr_safe(old_info,len(b)))
                            check(f"new attributes {iteration}",current_size(new_info,len(b)))
                            check(f"new path size {iteration}",track.stat().st_size==len(b))
                            for pos,n in [(0,512),(len(b)//2,4096),(len(b)-7,50)]:
                                new.seek(pos);check(f"new range {iteration}:{pos}",new.read(n)==b[pos:pos+n])
                            check(f"new seek end {iteration}",new.seek(0,os.SEEK_END)==len(b) and new.read(1)==b"")
                            with track.open("rb",buffering=0) as fresh:
                                check(f"fresh attributes {iteration}",current_size(handle_info(fresh),len(b)))
                                check(f"fresh full read {iteration}",fresh.read()==b)
                        new.seek(0);check("new full after stale probes",new.read()==b)
                    else:
                        # 两个句柄交错读取，不以重新打开代替原句柄。
                        for pos,n in [(0,512),(len(a)//2,4096),(len(a)-7,50),(len(b)-15,50)]:
                            old.seek(pos);check("old range "+str(pos),old.read(n)==a[pos:pos+n])
                            new.seek(pos);check("new range "+str(pos),new.read(n)==b[pos:pos+n])
                        # 记录两句柄的 fstat 和 Windows 原生句柄大小。失败时额外采样
                        # 缓存自然过期后的值，但不允许后续采样覆盖初次失败。
                        old_info=handle_info(old);new_info=handle_info(new)
                        result["handle_sizes"]={"old":old_info,"new":new_info}
                        old_ok=all(old_info.get(k)==len(a) for k in (["fstat","native_size"] if win else ["fstat"]))
                        new_ok=all(new_info.get(k)==len(b) for k in (["fstat","native_size"] if win else ["fstat"]))
                        if not (old_ok and new_ok):
                            time.sleep(1.2)
                            result["after_cache_expiry"]={"old":handle_info(old),"new":handle_info(new)}
                        check("old fstat",old_ok)
                        check("new fstat",new_ok)
                        check("old seek end",old.seek(0,os.SEEK_END)==len(a) and old.read(1)==b"")
                        check("new seek end",new.seek(0,os.SEEK_END)==len(b) and new.read(1)==b"")
                        old.seek(0);check("old full after publish",old.read()==a)
                check("reopen new",track.read_bytes()==b)
                check("new PCM",pcm(track)==raw)
            check("source unchanged",source.read_bytes()==before)
            result["phase"]="unmount"
            proc.stdin.write("stop\n");proc.stdin.flush();proc.wait(timeout=30)
            check("unmount exit",proc.returncode==0)
            for _ in range(50):
                if not track.exists():break
                time.sleep(.1)
            check("unmount visibility",not track.exists())
            result["status"]="PASS";result["phase"]="complete"
    except Exception as e:
        result["error"]=repr(e)
    finally:
        if proc is not None and proc.poll() is None:
            try:
                proc.stdin.write("stop\n");proc.stdin.flush();proc.wait(timeout=10)
            except Exception:
                proc.kill();proc.wait(timeout=10)
        output.write_text(json.dumps(result,indent=2),encoding="utf-8")
        print(json.dumps(result,indent=2))
        if log.exists():print(log.read_text(errors="replace")[-12000:])
sys.exit(0 if result["status"]=="PASS" else 1)
