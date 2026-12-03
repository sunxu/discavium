"""Linux 真实挂载验证。结果只代表本次合成负载，不代表完整产品。"""
import argparse, concurrent.futures, json, os, pathlib, random, subprocess, tempfile, time
p=argparse.ArgumentParser()
p.add_argument("--binary", required=True)
p.add_argument("--flat",action="store_true")
p.add_argument("--output",required=True)
a=p.parse_args()
expected=b"Discavium synthetic read-only fixture: 0123456789abcdefghijklmnopqrstuvwxyz\n"
result={"backend":a.binary,"flat":a.flat,"status":"FAIL","passes":[]}
def resources(pid):
    base=pathlib.Path("/proc")/str(pid)
    s=(base/"status").read_text().splitlines()
    return {**{v.split(":")[0]:v.split(":")[1].strip() for v in s if v.startswith(("VmRSS:","Threads:","VmHWM:"))},"fds":len(list((base/"fd").iterdir()))}
def timed_stat(f):
    start=time.perf_counter_ns()
    assert f.stat().st_size==len(expected),str(f)
    return (time.perf_counter_ns()-start)/1000
with tempfile.TemporaryDirectory(prefix="discavium-fuse-") as tmp:
    root=pathlib.Path(tmp)/"mount"
    root.mkdir()
    log=pathlib.Path(a.output+".mount.log")
    with log.open("w") as out:
        cmd=[os.path.abspath(a.binary),"-mount",str(root)]+(["-flat"] if a.flat else [])
        start=time.perf_counter()
        proc=subprocess.Popen(cmd,stdout=out,stderr=subprocess.STDOUT)
        mounted=False
        try:
            for _ in range(200):
                if proc.poll() is not None: raise RuntimeError("挂载进程提前退出")
                if os.path.ismount(root): mounted=True;break
                time.sleep(.1)
            if not mounted: raise RuntimeError("挂载未就绪")
            result["mount_ms"]=(time.perf_counter()-start)*1000
            result["before"]=resources(proc.pid)
            start=time.perf_counter()
            dirs=[root] if a.flat else sorted(root.iterdir())
            assert len(dirs)==(1 if a.flat else 100)
            files=[]
            for d in dirs: files.extend(d.iterdir())
            assert len(files)==100000 and len(set(files))==100000
            result["enumerate_ms"]=(time.perf_counter()-start)*1000
            for passno in range(2):
                start=time.perf_counter()
                with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
                    lat=sorted(ex.map(timed_stat,files))
                result["passes"].append({"wall_ms":(time.perf_counter()-start)*1000,"p50_us":lat[len(lat)//2],"p95_us":lat[int(len(lat)*.95)],"p99_us":lat[int(len(lat)*.99)],"resources":resources(proc.pid)})
            for f in random.Random(42).sample(files,100):
                with f.open("rb") as fp:
                    fp.seek(7);assert fp.read(13)==expected[7:20]
                    fp.seek(0);assert fp.read()==expected
                    assert fp.read()==b""
            try:
                with files[0].open("r+b"): pass
            except OSError: pass
            else: raise RuntimeError("写入打开未拒绝")
            try:
                (root/"missing").stat()
            except FileNotFoundError: pass
            else: raise RuntimeError("不存在文件返回成功")
            result["status"]="PASS"
        finally:
            if mounted:
                start=time.perf_counter()
                u=subprocess.run(["fusermount3","-u",str(root)],capture_output=True,text=True,timeout=15)
                result["unmount_ms"]=(time.perf_counter()-start)*1000
                result["unmount_returncode"]=u.returncode
                if u.returncode!=0:
                    result["status"]="FAIL"
                    subprocess.run(["fusermount3","-uz",str(root)],timeout=10,check=False)
            try: proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                result["status"]="FAIL";proc.kill();proc.wait(timeout=5)
            pathlib.Path(a.output).write_text(json.dumps(result,indent=2),encoding="utf-8")
print(json.dumps(result,indent=2))
assert result["status"]=="PASS",result
