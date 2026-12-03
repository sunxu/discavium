"""真实 FLAC 独立解码、压缩帧比对及 Linux 挂载；只处理合成测试数据。"""
import concurrent.futures, hashlib, json, math, os, pathlib, random, struct, subprocess, sys, tempfile, time, wave, zlib

binary=os.path.abspath(sys.argv[1])
out=pathlib.Path(sys.argv[2]).resolve()
out.mkdir(parents=True,exist_ok=True)
title="Discavium 虚拟标题"
results=[]
def run(*args):
    return subprocess.check_output(args,stderr=subprocess.PIPE)
def sha(b):
    return hashlib.sha256(b).hexdigest()
def png(rgb):
    def chunk(kind,body):
        return struct.pack(">I",len(body))+kind+body+struct.pack(">I",zlib.crc32(kind+body)&0xffffffff)
    return b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">IIBBBBB",2,2,8,2,0,0,0))+chunk(b"IDAT",zlib.compress((b"\0"+bytes(rgb)*2)*2))+chunk(b"IEND",b"")
def metadata(b):
    assert b[:4]==b"fLaC"
    off=4
    blocks=[]
    while True:
        k=b[off];n=int.from_bytes(b[off+1:off+4],"big")
        off+=4;assert off+n<=len(b)
        blocks.append((k&127,b[off:off+n]))
        off+=n
        if k&128:break
    return blocks,off
def inspect(source,generated,cover):
    a,ao=metadata(source);b,bo=metadata(generated)
    assert a[0]==b[0] and a[0][0]==0
    assert [x for x in a if x[0]==3]==[x for x in b if x[0]==3]
    assert [k for k,v in b].count(4)==1 and [k for k,v in b].count(6)==1
    assert not any(k==1 for k,v in b)
    assert source[ao:]==generated[bo:]
    comment=next(v for k,v in b if k==4)
    n=int.from_bytes(comment[:4],"little");off=4+n
    assert int.from_bytes(comment[off:off+4],"little")==1
    off+=4;n=int.from_bytes(comment[off:off+4],"little")
    assert comment[off+4:]==("TITLE="+title).encode() and n==len(comment[off+4:])
    picture=next(v for k,v in b if k==6)
    assert int.from_bytes(picture[:4],"big")==3
    m=int.from_bytes(picture[4:8],"big");assert picture[8:8+m]==b"image/png"
    off=8+m;desc=int.from_bytes(picture[off:off+4],"big");off+=4+desc
    w,h,depth,colors,n=struct.unpack(">IIIII",picture[off:off+20])
    assert (w,h,depth,colors,n)==(2,2,24,0,len(cover)) and picture[off+20:]==cover
    return ao,bo,sha(source[ao:])
def pcm(path):
    return run("flac","-d","-s","-c","--force-raw-format","--endian=little","--sign=signed",str(path))
def make_wave(path,rate,bits):
    width=bits//8;scale=(1<<(bits-1))-1
    body=bytearray()
    for i in range(rate*2):
        for freq in (440,659):
            val=int(scale*.63*math.sin(2*math.pi*freq*i/rate))
            body.extend(val.to_bytes(width,"little",signed=True))
    with wave.open(str(path),"wb") as f:
        f.setnchannels(2);f.setsampwidth(width);f.setframerate(rate);f.writeframes(body)
    return bytes(body)
def mounted(args,root,expected,frame_offset,record):
    log=out/(record["name"]+".mount.log")
    root.mkdir()
    p=None
    with log.open("w") as f:
        try:
            p=subprocess.Popen([binary,"-mount",str(root),"-control",*args],stdin=subprocess.PIPE,stdout=f,stderr=subprocess.STDOUT,text=True)
            track=root/"track.flac"
            for _ in range(150):
                if p.poll() is not None:raise RuntimeError("挂载进程退出 "+str(p.returncode))
                if os.path.ismount(root) and track.is_file():break
                time.sleep(.1)
            else:raise RuntimeError("挂载超时")
            assert list(root.iterdir())==[track]
            assert track.stat().st_size==len(expected)
            rng=random.Random(42)
            ranges=[(0,4),(frame_offset-7,31),(frame_offset,64),(len(expected)-3,100),(len(expected),1)]
            ranges.extend((rng.randrange(len(expected)),rng.randrange(1,32769)) for _ in range(300))
            def check(pair):
                pos,n=pair
                with track.open("rb",buffering=0) as fp:
                    fp.seek(pos)
                    assert fp.read(n)==expected[pos:pos+n]
            with concurrent.futures.ThreadPoolExecutor(max_workers=8) as ex:
                list(ex.map(check,ranges))
            assert track.read_bytes()==expected
            assert sha(pcm(track))==record["pcm_sha256"]
            try:
                with track.open("r+b"):pass
            except OSError:pass
            else:raise RuntimeError("写入打开未拒绝")
            p.stdin.write("stop\n");p.stdin.flush();p.wait(timeout=30)
            assert p.returncode==0 and not os.path.ismount(root)
            record["mount"]="PASS";record["random_reads"]=len(ranges)
        finally:
            if p is not None and p.poll() is None:
                if os.path.ismount(root):
                    subprocess.run(["fusermount3","-u",str(root)],timeout=10,check=False)
                try:p.wait(timeout=5)
                except subprocess.TimeoutExpired:p.kill();p.wait(timeout=5)
            if os.path.ismount(root):
                subprocess.run(["fusermount3","-uz",str(root)],timeout=10,check=False)
with tempfile.TemporaryDirectory(prefix="discavium-flac-") as tmp:
    root=pathlib.Path(tmp)
    old=root/"old.png";old.write_bytes(png((255,0,0)))
    cover=root/"new.png";cover.write_bytes(png((0,100,255)))
    for rate,bits in [(44100,16),(96000,24)]:
        name=f"{rate}-{bits}"
        record={"name":name,"status":"FAIL"}
        results.append(record)
        try:
            wav=root/(name+".wav");source=root/(name+".flac");derived=root/(name+".virtual.flac")
            raw=make_wave(wav,rate,bits)
            run("flac","-s","-f","--seekpoint=1s","--tag=TITLE=Original",f"--picture={old}", "-o",str(source),str(wav))
            before=source.read_bytes()
            args=["-flac-source",str(source),"-flac-cover",str(cover),"-flac-title",title]
            derived.write_bytes(run(binary,*args,"-emit-flac"))
            virtual=derived.read_bytes()
            a,b,frames=inspect(before,virtual,cover.read_bytes())
            assert pcm(source)==raw and pcm(derived)==raw
            record.update({"source_sha256":sha(before),"pcm_sha256":sha(raw),"frames_sha256":frames,"source_size":len(before),"virtual_size":len(virtual),"source_frame_offset":a,"virtual_frame_offset":b,"standalone":"PASS"})
            mounted(args,root/(name+"-mount"),virtual,b,record)
            assert source.read_bytes()==before
            record["source_unchanged"]=True
            record["status"]="PASS"
        except Exception as e:
            record["error"]=repr(e)
            raise
        finally:
            (out/"results.json").write_text(json.dumps(results,indent=2),encoding="utf-8")
            print(json.dumps(record,indent=2),flush=True)
