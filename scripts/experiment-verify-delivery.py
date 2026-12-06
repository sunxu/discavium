"""独立核验下载的候选ZIP；不执行包内程序，不解压任意路径，不发布。"""
import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import stat
import struct
import subprocess
import tempfile
import zipfile

def sha(b):
    return hashlib.sha256(b).hexdigest()

def architecture(binary, os_name, arch):
    if os_name=="linux":
        assert binary[:6]==b"\x7fELF\x02\x01" and struct.unpack_from("<H",binary,18)[0]==62 and arch=="amd64"
    elif os_name=="darwin":
        assert binary[:4]==bytes.fromhex("cffaedfe") and struct.unpack_from("<I",binary,4)[0]==0x0100000c and arch=="arm64"
    elif os_name=="windows":
        assert binary[:2]==b"MZ"
        off=struct.unpack_from("<I",binary,60)[0]
        assert binary[off:off+4]==b"PE\0\0" and struct.unpack_from("<H",binary,off+4)[0]==0x8664 and arch=="amd64"
    else:
        raise AssertionError(os_name)

def verify(path, os_name, arch, args, expected_hash):
    assert path.is_file()
    assert path.stat().st_size<=100*1024*1024, "包大小越界"
    outer=sha(path.read_bytes())
    if expected_hash:
        assert outer==expected_hash,(path,outer)
    with zipfile.ZipFile(path) as z:
        infos=z.infolist()
        assert 0<len(infos)<=10000
        seen=set()
        paths=set()
        size=0
        for i in infos:
            n=i.filename
            p=PurePosixPath(n)
            assert n and not p.is_absolute() and not any(c in n for c in ("\\",":","\0"))
            assert all(part not in ("",".","..") for part in n.rstrip("/").split("/")),n
            assert n.casefold().rstrip("/") not in seen,n
            seen.add(n.casefold().rstrip("/"))
            mode=(i.external_attr>>16)&0xffff
            assert stat.S_IFMT(mode) in (0,stat.S_IFREG,stat.S_IFDIR),n
            assert not i.flag_bits&1
            size+=i.file_size
            assert i.file_size<=100*1024*1024 and size<=200*1024*1024
            if not i.is_dir(): paths.add(n)
        assert z.testzip() is None
        # 接受根级候选artifact或一个外层版本目录；内部结构必须统一。
        if "manifest.json" in paths:
            prefix=""
        else:
            candidates=[n for n in paths if n.count("/")==1 and n.endswith("/manifest.json")]
            assert len(candidates)==1,candidates
            prefix=candidates[0].split("/")[0]+"/"
        assert all(n.startswith(prefix) for n in paths)
        paths={n[len(prefix):] for n in paths}
        read=lambda n:z.read(prefix+n)
        manifest=json.loads(read("manifest.json"))
        filename="discavium.exe" if os_name=="windows" else "discavium"
        assert manifest["filename"]==filename
        assert manifest["revision"]==args.revision and manifest["modified"] is False
        assert manifest["os"]==os_name and manifest["arch"]==arch and manifest["go_version"]==args.go_version
        assert manifest["cgo_enabled"]=="0" and manifest["embedded_web"] is True
        binary=read(filename)
        assert len(binary)==manifest["bytes"] and sha(binary)==manifest["sha256"]
        architecture(binary,os_name,arch)
        package_license, source_license=read("LICENSE"),args.license.read_bytes()
        if package_license!=source_license:
            assert os_name=="windows" and package_license==source_license.replace(b"\n",b"\r\n"),(os_name,sha(package_license),sha(source_license))
            print("DELIVERY_LICENSE_CRLF_ONLY",os_name,"package_sha256="+sha(package_license),"source_sha256="+sha(source_license),flush=True)
        else:
            print("DELIVERY_LICENSE_EXACT",os_name,"sha256="+sha(package_license),flush=True)
        assert read("THIRD_PARTY_NOTICES.md").strip() and read("INSTALL_UPGRADE.md").strip()
        with tempfile.TemporaryDirectory(prefix="discavium-package-verify-") as temp:
            exe=Path(temp)/filename
            exe.write_bytes(binary)
            build=subprocess.check_output(["go","version","-m",str(exe)],text=True)
        assert build.splitlines()[0].split()[-1]==args.go_version,build[:300]
        settings={}
        modules=set()
        for line in build.splitlines()[1:]:
            parts=line.strip().split()
            if not parts: continue
            assert parts[0]!="=>",line
            if parts[0]=="dep":
                modules.add(tuple(parts[1:3]))
            elif parts[0]=="build" and len(parts)>1:
                key,_,value=parts[1].partition("=")
                settings[key]=value
        assert settings["GOOS"]==os_name and settings["GOARCH"]==arch and settings["CGO_ENABLED"]=="0"
        assert settings["vcs.revision"]==args.revision and settings["vcs.modified"]=="false"
        index=json.loads(read("third-party-licenses/manifest.json"))
        assert index["go_version"]==args.go_version
        assert {(m["name"],m["version"]) for m in index["go_modules"]}==modules
        listed=set()
        for item in index["files"]:
            file=item["file"]
            assert file not in listed,file
            listed.add(file)
            assert sha(read("third-party-licenses/"+file))==item["sha256"],file
        assert {"third-party-licenses/"+n for n in listed}|{"third-party-licenses/manifest.json"}=={n for n in paths if n.startswith("third-party-licenses/")}
        assert "web-bundle-license.json" in listed
        def has_license(directory):
            return any(n.startswith(directory+"/") and "/" not in n[len(directory)+1:] and re.match(r"^(licen[cs]e|copying)(?:$|[._ -])",n.rsplit("/",1)[-1],re.I) for n in listed)
        assert has_license("go/stdlib")
        for m in index["go_modules"]:
            assert m["directory"]=="go/"+m["name"]+"@"+m["version"] and has_license(m["directory"]),m
        packages=index["web_packages"]
        lock=json.loads(args.lock.read_text())["packages"]
        for package in packages:
            directory=package["directory"]
            assert directory.startswith("web/node_modules/")
            meta=lock[directory[4:]]
            assert (meta["version"],meta["license"])==(package["version"],package["license"])
            assert has_license(directory),package
        bundle=json.loads(read("third-party-licenses/web-bundle-license.json"))
        assert bundle and all(any(p["name"]==b["name"] and p["version"]==b["version"] for p in packages) for b in bundle)
        assert all("web/"+k in {p["directory"] for p in packages} for k,v in lock.items() if k and not v.get("dev"))
        assert {filename,"manifest.json","INSTALL_UPGRADE.md","LICENSE","THIRD_PARTY_NOTICES.md"}|{n for n in paths if n.startswith("third-party-licenses/")}==paths
        print("DELIVERY_DOWNLOADED_ZIP_PASS",os_name,arch,"revision="+args.revision,"bytes="+str(path.stat().st_size),"sha256="+outer,"go_modules="+str(len(modules)),"web_packages="+str(len(packages)),"notice_files="+str(len(listed)),"architecture=true crc=true safe_paths=true manifest=true dependency_index=true notice_hashes=true embedded_web_manifest=true",flush=True)

parser=argparse.ArgumentParser()
parser.add_argument("--revision",required=True)
parser.add_argument("--go-version",required=True)
parser.add_argument("--license",type=Path,required=True)
parser.add_argument("--lock",type=Path,required=True)
parser.add_argument("--sums",type=Path)
parser.add_argument("zips",type=Path,nargs=3)
args=parser.parse_args()
assert re.fullmatch("[0-9a-f]{40}",args.revision)
sums={}
if args.sums:
    for line in args.sums.read_text().splitlines():
        digest,name=line.split()
        assert re.fullmatch("[0-9a-f]{64}",digest) and name not in sums
        sums[name]=digest
    assert set(sums)=={p.name for p in args.zips}
seen=set()
for p in args.zips:
    targets=[(o,a) for o,a in (("darwin","arm64"),("linux","amd64"),("windows","amd64")) if o+"-"+a in p.name]
    assert len(targets)==1 and targets[0] not in seen,p
    seen.add(targets[0])
    verify(p,*targets[0],args,sums.get(p.name))
print("DELIVERY_THREE_PLATFORM_BYTES_PASS revision="+args.revision+" platforms=3 no_execution=true",flush=True)
