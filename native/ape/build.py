#!/usr/bin/env python3
"""固定 SDK 的原生构建入口；音频夹具编码组件只用于测试。"""
import argparse
import hashlib
import os
from pathlib import Path
import platform
import subprocess
import urllib.request
import zipfile

SHA256 = "b733abc63555d5ae1cc70075a07d2ab1bd6527a6093c820382f82dd6a9dbd10c"
URL = "https://www.monkeysaudio.com/files/MAC_1361_SDK.zip"
SOURCE = Path(__file__).resolve().parent


def run(*args, **kwargs):
    subprocess.run([str(a) for a in args], check=True, **kwargs)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--work", required=True, type=Path)
    p.add_argument("--sdk", type=Path, help="使用同摘要的本地 SDK ZIP；否则获取固定官方 URL")
    p.add_argument("--test", action="store_true", help="真实组件及合成 PCM 正反例")
    opts = p.parse_args()
    work = opts.work.resolve()
    work.mkdir(parents=True, exist_ok=False)
    archive = opts.sdk.resolve() if opts.sdk else work / "MAC_1361_SDK.zip"
    if not opts.sdk:
        with urllib.request.urlopen(URL, timeout=30) as response, archive.open("xb") as out:
            data = response.read(2 << 20)
            if len(data) != 1791766 or response.read(1):
                raise RuntimeError("SDK ZIP 字节数不匹配")
            out.write(data)
    if hashlib.file_digest(archive.open("rb"), "sha256").hexdigest() != SHA256:
        raise RuntimeError("SDK ZIP SHA-256 不匹配")
    sdk = work / "sdk"
    with zipfile.ZipFile(archive) as z:
        if z.testzip() is not None or any(Path(n).is_absolute() or ".." in Path(n).parts for n in z.namelist()):
            raise RuntimeError("SDK ZIP 损坏或路径无效")
        z.extractall(sdk)
    if (sdk / "License.txt").read_bytes() != (SOURCE / "SDK-LICENSE.txt").read_bytes():
        raise RuntimeError("SDK 原许可不一致")
    build = work / "build"
    cmd = ["cmake", "-S", SOURCE, "-B", build, "-DMAC_SDK=" + str(sdk), "-DCMAKE_BUILD_TYPE=Release"]
    if platform.system() == "Windows":
        cmd += ["-A", "x64"]
    run(*cmd)
    run("cmake", "--build", build, "--config", "Release", "--target", "discavium-ape", "discavium-ape-fixture", "--parallel", "4")
    suffix = ".exe" if platform.system() == "Windows" else ""
    helper = build / "bin" / ("discavium-ape" + suffix)
    encoder = build / "bin" / ("discavium-ape-fixture" + suffix)
    if not helper.is_file() or not encoder.is_file():
        raise RuntimeError("原生组件缺失")
    digest = hashlib.file_digest(helper.open("rb"), "sha256").hexdigest()
    print("APE_SDK_BUILD_PASS", platform.system(), platform.machine(), SHA256, digest, flush=True)
    if opts.test:
        env = dict(os.environ, CGO_ENABLED="0", APE_TEST_HELPER=str(helper), APE_TEST_ENCODER=str(encoder))
        result = subprocess.run(["go", "test", "-mod=readonly", "-count=1", "-v", "./internal/ape", "-run", "^TestRealSDK"], cwd=SOURCE.parent.parent, env=env, capture_output=True, text=True, encoding="utf-8")
        print(result.stdout, end="", flush=True)
        print(result.stderr, end="", flush=True)
        if result.returncode or "--- PASS: TestRealSDKWave (" not in result.stdout or "--- PASS: TestRealSDKProtection (" not in result.stdout:
            raise RuntimeError("实际 SDK 验收失败或关键测试缺失")
        print("APE_SDK_NATIVE_TEST_PASS", platform.system(), platform.machine(), flush=True)
    if os.environ.get("GITHUB_ENV"):
        with open(os.environ["GITHUB_ENV"], "a", encoding="utf-8") as env:
            env.write(f"APE_PACKAGE_HELPER={helper}\nAPE_HELPER_SHA256={digest}\n")


if __name__ == "__main__":
    main()
