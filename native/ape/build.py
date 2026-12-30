#!/usr/bin/env python3
"""固定 SDK 的原生构建入口；音频夹具编码组件只用于测试。"""
import argparse
import hashlib
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import zipfile

SHA256 = "b733abc63555d5ae1cc70075a07d2ab1bd6527a6093c820382f82dd6a9dbd10c"
SDK_NAME = "MAC_1361_SDK.zip"
SOURCE = Path(__file__).resolve().parent


def run(*args, **kwargs):
    subprocess.run([str(a) for a in args], check=True, **kwargs)


def verify_linkage(helper):
    """实际二进制动态依赖闭包；拒绝额外 libMAC 或需手工安装的 C++ 运行时。"""
    system = platform.system()
    if system == "Linux":
        report = subprocess.check_output(["ldd", str(helper)], text=True, encoding="utf-8")
        if "not found" in report:
            raise RuntimeError("Linux 解码组件存在缺失动态依赖")
        for name in re.findall(r"^\s*(\S+)", report, re.MULTILINE):
            if name.startswith("linux-vdso") or name.startswith("/lib"):
                continue
            if not re.fullmatch(r"lib(?:stdc\+\+|gcc_s|c|m|pthread|dl|rt)\.so(?:\.[0-9]+)*", name):
                raise RuntimeError("解码组件出现未批准 Linux 动态依赖: " + name)
    elif system == "Darwin":
        report = subprocess.check_output(["otool", "-L", str(helper)], text=True, encoding="utf-8")
        for line in report.splitlines()[1:]:
            path = line.strip().split(" (compatibility", 1)[0]
            if not path.startswith(("/usr/lib/", "/System/Library/")):
                raise RuntimeError("解码组件依赖非系统 macOS 库: " + path)
    elif system == "Windows":
        vswhere = Path(os.environ["ProgramFiles(x86)"]) / "Microsoft Visual Studio/Installer/vswhere.exe"
        vs = subprocess.check_output([str(vswhere), "-latest", "-products", "*", "-requires",
                                      "Microsoft.VisualStudio.Component.VC.Tools.x86.x64", "-property", "installationPath"],
                                     text=True, encoding="utf-8").strip()
        tools = sorted(Path(vs).glob("VC/Tools/MSVC/*/bin/Hostx64/x64/dumpbin.exe"))
        if not tools:
            raise RuntimeError("缺少 MSVC 二进制依赖检查工具")
        report = subprocess.check_output([str(tools[-1]), "/DEPENDENTS", str(helper)], text=True, encoding="utf-8", errors="replace")
        names = re.findall(r"^\s+([A-Za-z0-9_.-]+\.dll)\s*$", report, re.MULTILINE | re.IGNORECASE)
        if not names:
            raise RuntimeError("未取得 Windows 原生动态依赖")
        for name in names:
            if re.match(r"(?:vcruntime|msvcp|concrt|macdll|libmac)", name, re.IGNORECASE) or not (Path(os.environ["SystemRoot"]) / "System32" / name).is_file():
                raise RuntimeError("解码组件依赖额外 Windows DLL: " + name)
    else:
        raise RuntimeError("未批准的原生平台")
    print(report, flush=True)
    print("APE_SDK_LINKAGE_PASS", system, platform.machine(), flush=True)


def main():
    # Windows runner 的重定向管道默认代码页可能无法输出中文 Go 验收日志。
    sys.stdout.reconfigure(encoding="utf-8", errors="strict")
    sys.stderr.reconfigure(encoding="utf-8", errors="strict")
    p = argparse.ArgumentParser()
    p.add_argument("--work", required=True, type=Path)
    p.add_argument("--sdk", type=Path, help="使用同摘要的本地 SDK ZIP；默认仓库内固定官方原件")
    p.add_argument("--test", action="store_true", help="真实组件及合成 PCM 正反例")
    opts = p.parse_args()
    work = opts.work.resolve()
    work.mkdir(parents=True, exist_ok=False)
    archive = opts.sdk.resolve() if opts.sdk else SOURCE / SDK_NAME
    if archive.stat().st_size != 1791766:
        raise RuntimeError("SDK ZIP 字节数不匹配")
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
    verify_linkage(helper)
    print("APE_SDK_BUILD_PASS", platform.system(), platform.machine(), SHA256, digest, flush=True)
    if opts.test:
        env = dict(os.environ, CGO_ENABLED="0", APE_TEST_HELPER=str(helper), APE_TEST_ENCODER=str(encoder))
        result = subprocess.run(["go", "test", "-mod=readonly", "-count=1", "-v", "./internal/ape", "./internal/archive", "-run", "^TestReal(SDK|MultiFormatAPEScan|RawAPEProductionPath|PCMCUECompositeView)"], cwd=SOURCE.parent.parent, env=env, capture_output=True, text=True, encoding="utf-8")
        print(result.stdout, end="", flush=True)
        print(result.stderr, end="", flush=True)
        if result.returncode or "--- PASS: TestRealSDKWave (" not in result.stdout or "--- PASS: TestRealSDKProtection (" not in result.stdout or "--- PASS: TestRealMultiFormatAPEScan (" not in result.stdout or "--- PASS: TestRealRawAPEProductionPath (" not in result.stdout or "--- PASS: TestRealPCMCUECompositeView (" not in result.stdout:
            raise RuntimeError("实际 SDK 验收失败或关键测试缺失")
        # 固定生产入口依赖主程序同目录与构建时组件摘要；专用测试二进制放在相同安装目录，
        # 不用环境变量替换生产解码器。
        product_test = build / "bin" / ("archive-pcm-product-test" + suffix)
        run("go", "-C", SOURCE.parent.parent, "test", "-c", "-mod=readonly",
            "-ldflags=-X github.com/sunxu/discavium/internal/ape.installedHelperSHA256=" + digest,
            "-o", product_test, "./internal/archive")
        result = subprocess.run([str(product_test), "-test.v", "-test.count=1", "-test.run", "^TestRealPCMCUEProductionPath$"],
                                env=env, capture_output=True, text=True, encoding="utf-8")
        print(result.stdout, end="", flush=True)
        print(result.stderr, end="", flush=True)
        if result.returncode or "--- PASS: TestRealPCMCUEProductionPath (" not in result.stdout:
            raise RuntimeError("实际生产 PCM CUE 确认及输出验收失败")
        print("APE_SDK_NATIVE_TEST_PASS", platform.system(), platform.machine(), flush=True)
    if os.environ.get("GITHUB_ENV"):
        with open(os.environ["GITHUB_ENV"], "a", encoding="utf-8") as env:
            env.write(f"APE_PACKAGE_HELPER={helper}\nAPE_PACKAGE_ENCODER={encoder}\nAPE_HELPER_SHA256={digest}\n")


if __name__ == "__main__":
    main()
