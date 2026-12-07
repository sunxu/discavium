"""Actual FFplay on WinFsp mounted CUE files, SDL dummy audio. Not an audio-device or GUI test."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys

mount, work, cover = map(Path,sys.argv[1:4])
mode, album = sys.argv[4:6]
env=dict(os.environ,SDL_AUDIODRIVER="dummy",SDL_VIDEODRIVER="dummy")
def run(args, binary=False):
    proc=subprocess.run(args,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=35)
    if proc.returncode:
        raise RuntimeError(f"{args[0]} rc={proc.returncode}: {proc.stderr.decode(errors='replace')}")
    return proc.stdout if binary else proc.stdout.decode("utf-8",errors="replace")
def raise_error(err):
    raise err
paths=sorted(Path(root)/name for root,dirs,files in os.walk(mount,onerror=raise_error) for name in files if name.lower().endswith(".flac"))
assert len(paths)==3,paths
expected=[265188/44100,136416/44100,141414/44100]
for i,(path,duration) in enumerate(zip(paths,expected)):
    meta=json.loads(run(["ffprobe","-v","error","-show_streams","-show_format","-of","json",str(path)]))
    tags={k.lower():v for k,v in meta["format"].get("tags",{}).items()}
    assert tags.get("album")==album and tags.get("title")==("HTOA" if i==0 else "管理曲目"),tags
    assert abs(float(meta["format"]["duration"])-duration)<.02,meta["format"]
    audio=[s for s in meta["streams"] if s.get("codec_type")=="audio"]
    picture=[s for s in meta["streams"] if s.get("disposition",{}).get("attached_pic")==1]
    assert len(audio)==len(picture)==1 and audio[0]["codec_name"]=="flac" and audio[0]["sample_rate"]=="44100" and audio[0]["channels"]==2,meta["streams"]
    img=run(["ffmpeg","-v","error","-i",str(path),"-map","0:v:0","-c","copy","-f","image2pipe","pipe:1"],True)
    assert img==cover.read_bytes(),(path,len(img))
def play(path,duration,start=0):
    args=["ffplay","-hide_banner","-loglevel","info","-stats","-nodisp","-autoexit","-vn"]
    if start:
        args+=["-ss",str(start)]
    args+=["-i",str(path)]
    p=subprocess.run(args,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=25)
    out=p.stderr.decode("utf-8",errors="replace")
    clocks=[float(n) for n in re.findall(r"(?:^|[\r\n])\s*(-?\d+\.\d+)\s+(?:M-A|A-V|M-V):",out)]
    assert p.returncode==0 and "Audio: flac" in out and not re.search(r"Error while decoding|Invalid data found|Failed to open|SDL_OpenAudio|audio open failed",out,re.I),(p.returncode,out[-6000:])
    assert clocks and max(clocks)>=duration-.4,(start,duration,clocks[-10:],out[-3000:])
    if start:
        first=next((x for x in clocks if x>=0),None)
        assert first is not None and start-.3<=first<=start+1,(start,clocks[:10])
    print("FFPLAY_CLOCK",path.name,"start",start,"last",max(clocks),"duration",duration,flush=True)
if mode=="initial":
    for p,d in zip(paths,expected):
        play(p,d)
    play(paths[0],expected[0],3)
    (work/"ffplay-initial-paths.json").write_text(json.dumps([str(p.relative_to(mount)) for p in paths]))
    print("CUE_WINDOWS_FFPLAY_PASS files=3 metadata=true cover=true duration=true full_playback=true seek=true dummy_audio=true",flush=True)
else:
    prev=json.loads((work/"ffplay-initial-paths.json").read_text())
    assert not set(prev)&{str(p.relative_to(mount)) for p in paths}
    print("CUE_WINDOWS_FFPLAY_REFRESH_PASS paths=true metadata=true cover=true duration=true old_paths_absent=true",flush=True)
