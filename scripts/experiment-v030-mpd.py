"""MPD real FUSE music-directory scan, embedded cover, playback, seek, rescan."""
import contextlib
import hashlib
from pathlib import Path
import socket
import subprocess
import sys
import time

mount, work, cover = map(Path, sys.argv[1:4])
mode, album = sys.argv[4:6]
state = work / "mpd"
state.mkdir(exist_ok=True)
with socket.socket() as probe:
    probe.bind(("127.0.0.1",0))
    port=probe.getsockname()[1]
conf = state / "mpd.conf"
conf.write_text(f'''music_directory "{mount}"
db_file "{state / 'database'}"
state_file "{state / 'state'}"
bind_to_address "127.0.0.1"
port "{port}"
zeroconf_enabled "no"
audio_output {{
  type "null"
  name "acceptance"
  sync "yes"
}}
''')
def quote(value):
    return '"' + str(value).replace('\\','\\\\').replace('"','\\"') + '"'

def fields(lines):
    return dict(line.split(": ",1) for line in lines if ": " in line)

def poll(fn, seconds=15):
    deadline=time.monotonic()+seconds
    while time.monotonic()<deadline:
        result=fn()
        if result:
            return result
        time.sleep(.1)
    raise AssertionError("MPD timeout")

with (state/"log").open("w+b") as log:
    proc=subprocess.Popen(["mpd","--no-daemon","--stderr","--verbose",str(conf)],stdout=log,stderr=log)
    try:
        def connect():
            if proc.poll() is not None:
                raise AssertionError("MPD exited")
            try:
                return socket.create_connection(("127.0.0.1",port),timeout=2)
            except OSError:
                return None
        with poll(connect) as sock, sock.makefile("rb") as reader:
            sock.settimeout(15)
            hello=reader.readline().decode().strip()
            assert hello.startswith("OK MPD "),hello
            print("MPD_PROTOCOL",hello,flush=True)
            def command(text, picture=False):
                sock.sendall((text+"\n").encode())
                lines=[]
                data=bytearray()
                while True:
                    line=reader.readline().decode().rstrip("\r\n")
                    if line=="OK":
                        return (fields(lines),bytes(data)) if picture else lines
                    if not line or line.startswith("ACK "):
                        raise AssertionError(f"{text}: {line}")
                    lines.append(line)
                    if line.startswith("binary: "):
                        n=int(line.split(": ",1)[1])
                        data.extend(reader.read(n))
                        assert reader.read(1)==b"\n"
            def status():
                out=fields(command("status"))
                assert "error" not in out,out
                return out
            entries=[mount]+sorted(mount.rglob("*"))
            identities=[(str(p.relative_to(mount)),p.stat().st_dev,p.stat().st_ino,p.stat().st_ino & 0xffffffff) for p in entries]
            print("MPD_MOUNT_INODES",identities,flush=True)
            print("MPD_INODE_LOW32_UNIQUE",len({(x[1],x[3]) for x in identities})==len(identities),flush=True)
            print("MPD_MOUNT_FILES", sorted(str(p.relative_to(mount)) for p in mount.rglob("*.flac")),flush=True)
            print("MPD_SCAN_JOB",command("update" if mode=="initial" else "rescan"),flush=True)
            def library():
                songs=[]
                for line in command("listallinfo"):
                    if line.startswith("file: "):
                        songs.append({"file":line[6:]})
                    elif songs and ": " in line:
                        key,val=line.split(": ",1)
                        songs[-1][key]=val
                songs.sort(key=lambda song:song["file"])
                return songs
            # status can be idle before the asynchronous update begins.
            try:
                songs=poll(lambda: (s if len(s:=library())==3 and all(v.get("Album")==album for v in s) and "updating_db" not in status() else None),30)
            except AssertionError:
                print("MPD_SCAN_STATUS",status(),library(),flush=True)
                raise
            assert len(songs)==3,songs
            assert all(s.get("Album")==album for s in songs),songs
            assert songs[0].get("Title")=="HTOA",songs
            assert songs[1].get("Title")==songs[2].get("Title")=="管理曲目",songs
            expected=[265188/44100,136416/44100,141414/44100]
            for s,duration in zip(songs,expected):
                assert abs(float(s["duration"])-duration)<.02,s
                # readpicture is actual player extraction of embedded cover, not external file.
                data=bytearray()
                while True:
                    meta,chunk=command("readpicture "+quote(s["file"])+" "+str(len(data)),True)
                    data.extend(chunk)
                    if len(data)==int(meta["size"]):
                        break
                    assert chunk and len(data)<int(meta["size"])
                assert bytes(data)==cover.read_bytes(),(s["file"],len(data))
            if mode=="initial":
                command("clear")
                for s in songs:
                    command("add "+quote(s["file"]))
                command("repeat 0")
                command("random 0")
                command("single 0")
                command("play 0")
                poll(lambda: (s:=status()).get("state")=="play" and s.get("song")=="0" and float(s.get("elapsed","0"))>.1)
                command("seekcur 3")
                poll(lambda: (s:=status()).get("state")=="play" and s.get("song")=="0" and 2.8<=float(s.get("elapsed","0"))<4.5)
                seen=set()
                def finish():
                    s=status()
                    if s.get("state")=="play":
                        seen.add(s.get("song"))
                    return s.get("state")=="stop"
                poll(finish,20)
                assert {"1","2"}<=seen,seen
                command("clear")
                (state/"initial_paths").write_text("\n".join(s["file"] for s in songs))
                print("CUE_MPD_PLAY_PASS files=3 tags=true cover=true duration=true seek=true continuous=true null_output=true",flush=True)
            else:
                previous=(state/"initial_paths").read_text().splitlines()
                assert not set(previous)&{s["file"] for s in songs},(previous,songs)
                print("CUE_MPD_RESCAN_PASS refreshed_paths=true updated_album=true cover=true duration=true old_paths_absent=true",flush=True)
    except BaseException:
        log.seek(0)
        print(log.read().decode(errors="replace"),flush=True)
        raise
    finally:
        proc.terminate()
        try:
            proc.wait(10)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
            raise
