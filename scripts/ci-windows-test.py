#!/usr/bin/env python3
"""Windows 主测试集合及真实 Go 事件；不改变测试参数或产品行为。"""
import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path

MODULE = "github.com/sunxu/discavium"
ARCHIVE = MODULE + "/internal/archive"
FLAC = MODULE + "/internal/flac"
# 现有八个含测试的包是防止意外丢失的下限，不是 Native 的包选择列表。
EXISTING = {MODULE + "/" + s for s in (
    "cmd/discavium", "internal/archive", "internal/cue", "internal/discogs",
    "internal/externalid", "internal/flac", "internal/musicbrainz", "internal/virtualmount",
)}
ARCHIVE_REQUIRED = {
    "TestRealFLAC",
    "TestCUEMultiplePhysicalFiles/composite_independent_pcm",
    "TestCUEDeclaredSilence/independent_pcm",
}
FLAC_REQUIRED = {"TestFrameIndexIndependentFLAC", "TestSampleViewIndependentFLAC", "TestViewIndependentFLAC"}
# C1 实际耗时下的有限 CUE/虚拟投影组，精确顶层测试；其余及未来新增默认归 Archive。
ARCHIVE_MOVED = {
    "TestCUECompositeCapacity",
    "TestCUECompositeSourceLifecycle",
    "TestCUECompositeRelationModel",
    "TestCUECompositeResourceLeases",
    "TestCUEConfirmRanges",
    "TestCUEConfirmStaleBytes",
    "TestCUEExternalTrackEvidence",
    "TestCUEInitialExtraMetadata",
    "TestCUEInitialFieldEvidence",
    "TestCUEInitialFieldAmbiguity",
    "TestCUEInitialPerformerEvidence",
    "TestCUEAtomicNewArtistDrafts",
    "TestCUEInspectWithoutTarget",
    "TestCUEInspectCandidateBoundaries",
    "TestCUEInspectAmbiguousCandidates",
    "TestCUEPreviewAuthorizedSource",
    "TestCUERegistrationProposal",
    "TestCUERegistrationProposalAmbiguous",
    "TestCUERegistrationNewAtomic",
    "TestCUERegistrationPartialComposite",
    "TestProjectionGenerationCoverage",
    "TestVirtualAttributeCache",
    "TestVirtualPathComponents",
    "TestVirtualPathWindowsDeviceNames",
    "TestVirtualConfigAndPreparationGate",
    "TestVirtualCUESourceCache",
    "TestCUEVirtualSnapshot",
    "TestVirtualHTOAProjection",
    "TestVirtualFrameIndexResources",
    "TestVirtualMountReservation",
    "TestProjectionSiteRecovery",
    "TestProjectionColdBatchBounds",
    "TestProjectionPublicationGuard",
    "TestProjectionPreparationStep",
    "TestVirtualSnapshotPagesUseTrackIDCursor",
    "TestVirtualSnapshotPagesAtCapacity",
    "TestVirtualTrackSource",
}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def command(*args):
    return subprocess.check_output(args, encoding="utf-8").strip()


def package_map(raw):
    decoder = json.JSONDecoder()
    out = {}
    while raw.strip():
        entry, end = decoder.raw_decode(raw.lstrip())
        raw = raw.lstrip()[end:]
        name = entry.get("ImportPath", "")
        require(re.fullmatch(r"github\.com/sunxu/discavium(?:/[A-Za-z0-9_.-]+)*", name), "unexpected package: " + name)
        require(name not in out and not entry.get("Error") and not entry.get("Incomplete"), "invalid or duplicate package: " + name)
        out[name] = bool(entry.get("TestGoFiles") or entry.get("XTestGoFiles"))
    require(ARCHIVE in out and len(out) > 1, "archive or native set missing")
    require(all(out.get(p) is True for p in EXISTING), "existing test package missing or has no tests")
    return out


def select(packages, role):
    require(role in ("all", "archive", "native"), "unknown role")
    a = {ARCHIVE}
    n = set(packages) - a
    require(a.isdisjoint(n) and a | n == set(packages) and n, "invalid partition")
    return sorted({"all": set(packages), "archive": a, "native": n}[role])


def validate(packages, chosen, events, required):
    starts, ends, runs, results = {}, {}, {}, {}
    def add(table, key, value):
        require(key not in table, "duplicate event: " + str(key))
        table[key] = value
    for e in events:
        p, action, test = e.get("Package"), e.get("Action"), e.get("Test")
        if action in ("build-fail", "fail"):
            raise RuntimeError("actual failure: " + str(e))
        if action not in ("start", "run", "pass", "skip"):
            continue
        require(p in chosen, "event outside command packages: " + str(p))
        if test:
            if action == "run":
                add(runs, (p, test), action)
            elif action in ("pass", "skip"):
                add(results, (p, test), action)
        elif action == "start":
            add(starts, p, action)
        elif action in ("pass", "skip"):
            add(ends, p, action)
    require(set(starts) == set(chosen) == set(ends), "package start/end incomplete")
    require(set(runs) == set(results), "test run/result incomplete")
    for p in chosen:
        require(ends[p] == ("pass" if packages[p] else "skip"), "package result disagrees with test files: " + p)
        if packages[p]:
            require(any(pkg == p for pkg, _ in runs), "no actual tests: " + p)
    for pair in required:
        require(runs.get(pair) == "run" and results.get(pair) == "pass", "required test missing/skipped: " + str(pair))
    return results


def archive_partition(names, moved, required):
    require(len(names) == len(set(names)) and names, "invalid archive inventory")
    universe = set(names)
    require(moved and moved < universe, "moved group missing or entire inventory")
    require(required <= universe and moved.isdisjoint(required), "required archive tests relocated or absent")
    return sorted(universe - moved), sorted(moved)


def list_archive():
    raw = command("go", "test", "-mod=readonly", "-list", ".*", ARCHIVE)
    names = []
    for line in raw.splitlines():
        line = line.strip()
        if re.fullmatch(r"(?:Test|Fuzz|Example)[A-Za-z0-9_]*", line):
            names.append(line)
        elif re.fullmatch(r"Benchmark[A-Za-z0-9_]*", line):
            continue
        elif line.startswith("ok") and ARCHIVE in line:
            continue
        elif line:
            raise RuntimeError("unexpected archive list output: " + line)
    return names


def assert_top_level(results, expected):
    actual = {t for (p, t) in results if p == ARCHIVE and "/" not in t}
    require(actual == set(expected), "archive top-level coverage mismatch: " + str(sorted(actual ^ set(expected))))


def selftest():
    raw = "\r\n".join(json.dumps({"ImportPath": p, "TestGoFiles": ["a_test.go"]}) for p in sorted(EXISTING))
    extra = MODULE + "/internal/archive_extra"
    pkgs = package_map(raw + "\r\n" + json.dumps({"ImportPath": extra}))
    require(extra in select(pkgs, "native") and ARCHIVE not in select(pkgs, "native"), "exact exclusion")
    require(select(pkgs, "archive") == [ARCHIVE], "archive role")
    events = [{"Package": ARCHIVE, "Action": a, **({"Test": "TestX"} if t else {})}
              for a, t in (("start", False), ("run", True), ("pass", True), ("pass", False))]
    need = {(ARCHIVE, "TestX")}
    validate(pkgs, [ARCHIVE], events, need)
    validate(pkgs, [extra], [{"Package": extra, "Action": "start"}, {"Package": extra, "Action": "skip"}], set())
    failures = [
        lambda: package_map(""),
        lambda: package_map(raw + raw),
        lambda: package_map(raw.replace(ARCHIVE, ARCHIVE + "_lost")),
        lambda: package_map(raw.replace('"a_test.go"', 'null').replace(' [null]', ' []')),
        lambda: package_map(raw + json.dumps({"ImportPath": "unexpected"})),
        lambda: select(pkgs, "wrong"),
        lambda: validate(pkgs, [ARCHIVE], events[:-1], need),
        lambda: validate(pkgs, [ARCHIVE], events + [events[1]], need),
        lambda: validate(pkgs, [ARCHIVE], [dict(e, Action="skip") if e.get("Test") and e["Action"] == "pass" else e for e in events], need),
        lambda: validate(pkgs, [ARCHIVE], events + [{"Package": extra, "Action": "start"}], need),
        lambda: validate(pkgs, [ARCHIVE], events + [{"Package": ARCHIVE, "Action": "fail"}], need),
        lambda: validate(pkgs, [extra], [{"Package": extra, "Action": "start"}, {"Package": extra, "Action": "pass"}], set()),
    ]
    for case in failures:
        try:
            case()
        except (RuntimeError, ValueError):
            continue
        raise RuntimeError("negative case accepted")
    print(f"CI_WINDOWS_EVENT_GUARD_PASS negative={len(failures)} exact_partition=true no_test_files=true")
    core, moved = archive_partition(["TestA", "TestB", "TestNew"], {"TestB"}, {"TestA"})
    require(core == ["TestA", "TestNew"] and moved == ["TestB"], "default placement")
    assert_top_level({(ARCHIVE, "TestA"): "pass", (ARCHIVE, "TestA/sub"): "pass"}, ["TestA"])
    negatives = [
        lambda: archive_partition(["TestA", "TestA"], {"TestA"}, set()),
        lambda: archive_partition(["TestA", "TestB"], {"TestMissing"}, set()),
        lambda: archive_partition(["TestA", "TestB"], {"TestB"}, {"TestB"}),
        lambda: archive_partition(["TestA", "TestB"], {"TestA", "TestB"}, set()),
        lambda: assert_top_level({(ARCHIVE, "TestA"): "pass"}, ["TestA", "TestB"]),
        lambda: assert_top_level({(ARCHIVE, "TestA"): "pass", (ARCHIVE, "TestB"): "pass"}, ["TestA"]),
    ]
    for case in negatives:
        try:
            case()
        except RuntimeError:
            continue
        raise RuntimeError("archive shard negative accepted")
    print(f"CI_WINDOWS_ARCHIVE_SHARD_GUARD_PASS negative={len(negatives)} default_new=true")


def main(role):
    moved_only = role == "archive-moved"
    balanced = role in ("archive-core", "native-balanced", "archive-moved")
    role = {"archive-core": "archive", "native-balanced": "native", "archive-moved": "archive"}.get(role, role)
    require(os.environ.get("CI_FULL_NATIVE") == "true", "Windows requires full native coverage")
    sha, tree = command("git", "rev-parse", "HEAD"), command("git", "rev-parse", "HEAD^{tree}")
    require(sha == os.environ["GITHUB_SHA"] == os.environ["CI_TESTED_SHA"], "wrong checkout")
    require(tree == os.environ["CI_TESTED_TREE"], "wrong tree")
    require(not command("git", "status", "--porcelain", "--untracked-files=all"), "dirty tree")
    env = json.loads(command("go", "env", "-json", "GOOS", "GOARCH", "CGO_ENABLED", "GOVERSION", "GOTOOLCHAIN"))
    require(env == {"GOOS": "windows", "GOARCH": "amd64", "CGO_ENABLED": "0", "GOVERSION": "go1.26.11", "GOTOOLCHAIN": "local"}, "unexpected Go environment: " + str(env))
    require("flac 1.3.4" in command("flac", "--version"), "fixed FLAC not ready")
    packages = package_map(command("go", "list", "-mod=readonly", "-json", "./..."))
    chosen = select(packages, role)
    digest = hashlib.sha256(("\n".join(sorted(packages)) + "\n").encode()).hexdigest()
    common = os.environ["CI_COMMON_TESTS"].split()
    require(len(common) == len(set(common)) == 15, "invalid common test list")
    required = set()
    if ARCHIVE in chosen and not moved_only:
        required |= {(ARCHIVE, t) for t in ARCHIVE_REQUIRED | set(common)}
    if FLAC in chosen:
        required |= {(FLAC, t) for t in FLAC_REQUIRED}
    if balanced:
        names = list_archive()
        core, moved = archive_partition(names, ARCHIVE_MOVED, set(common) | {t.split("/")[0] for t in ARCHIVE_REQUIRED})
        print("CI_WINDOWS_ARCHIVE_PARTITION " + json.dumps({"role": "archive-moved" if moved_only else role, "checkout": sha, "tree": tree, "run": os.environ["GITHUB_RUN_ID"], "attempt": os.environ["GITHUB_RUN_ATTEMPT"], "all": sorted(names), "core": core, "moved": moved}, sort_keys=True), flush=True)
    print("CI_WINDOWS_SPLIT_PLAN " + json.dumps({
        "role": "archive-moved" if moved_only else role, "checkout": sha, "tree": tree, "run": os.environ["GITHUB_RUN_ID"],
        "attempt": os.environ["GITHUB_RUN_ATTEMPT"], "event": os.environ["GITHUB_EVENT_NAME"],
        "repo": os.environ["GITHUB_REPOSITORY"], "workflow": command("git", "rev-parse", "HEAD:.github/workflows/ci.yml"),
        "go": env, "module_lock": [command("git", "rev-parse", "HEAD:" + p) for p in ("go.mod", "go.sum")],
        "package_sha256": digest, "all": sorted(packages), "selected": chosen,
    }, sort_keys=True), flush=True)
    if moved_only:
        results = run_tests(packages, chosen, required, moved)
        assert_top_level(results, moved)
        print(f"CI_WINDOWS_ARCHIVE_MOVED_PASS top={len(moved)} results={len(results)}")
    elif balanced and role == "archive":
        results = run_tests(packages, chosen, required, core)
        assert_top_level(results, core)
    else:
        results = run_tests(packages, chosen, required)
    if balanced and role == "native":
        extra = run_tests(packages, [ARCHIVE], set(), moved)
        assert_top_level(extra, moved)
        require(not set(results) & set(extra), "duplicate test result")
        results.update(extra)
        print(f"CI_WINDOWS_ARCHIVE_MOVED_PASS top={len(moved)} results={len(extra)}")
    if ARCHIVE in chosen and not moved_only:
        print("CI_NATIVE_COMMON_LOGIC_PASS count=15")
    marker = "ARCHIVE_MOVED" if moved_only else role.upper()
    print(f"CI_WINDOWS_{marker}_TEST_PASS packages={len(chosen)} tests={len(results)} skips={sum(v == 'skip' for v in results.values())} required={len(required)}")


def run_tests(packages, chosen, required, names=None):
    args = ["go", "test", "-mod=readonly", "-count=1", "-v", "-json"]
    if names is not None:
        require(names and chosen == [ARCHIVE], "invalid scoped command")
        args += ["-run", "^(" + "|".join(re.escape(n) for n in names) + ")$"]
    args += chosen
    events = []
    with subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT) as proc:
        for raw in proc.stdout:
            line = raw.decode("utf-8", errors="replace").rstrip("\r\n")
            try:
                e = json.loads(line)
            except ValueError:
                print(line, flush=True)
                continue
            if e.get("Output"):
                print(e["Output"], end="", flush=True)
            if e.get("Action") in ("start", "run", "pass", "skip", "fail", "build-fail"):
                events.append(e)
                print("CI_WINDOWS_GO_EVENT " + json.dumps({k: e[k] for k in ("Action", "Package", "Test") if k in e}, sort_keys=True), flush=True)
        rc = proc.wait()
    print(f"CI_WINDOWS_GO_EXIT packages={len(chosen)} scoped={names is not None} exit={rc}", flush=True)
    require(rc == 0, "Go test failed")
    return validate(packages, chosen, events, required)


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8", errors="backslashreplace")
    if len(sys.argv) == 2 and sys.argv[1] == "selftest":
        selftest()
    else:
        require(len(sys.argv) == 2, "role required")
        main(sys.argv[1])
