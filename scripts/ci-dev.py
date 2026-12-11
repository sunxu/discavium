#!/usr/bin/env python3
"""有限开发 CI：固定路径计划与实际测试事件核验，不接受任意命令。"""
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

SHA = re.compile(r"[0-9a-f]{40}")
MODULE = "github.com/sunxu/discavium/"
# 相关包完整执行；直接调用入口含 HTTP。高风险或未知路径转 L3。
# 仅收录实际批准的低风险开发切片；其他路径不猜测。
QUERY = {
    "internal/archive/release_query.go",
    "internal/archive/release_query_test.go",
    "internal/archive/local_candidates.go",
    "internal/archive/local_candidates_test.go",
    "internal/archive/local_candidate_finite_test.go",
    "internal/archive/collection.go",
    "internal/archive/collection_composite_test.go",
    "internal/archive/collection_test.go",
}
HTTP = {
    "cmd/discavium/release_query_http_test.go",
    "cmd/discavium/release_http.go",
    "cmd/discavium/release_http_test.go",
    "cmd/discavium/collection_http.go",
    "cmd/discavium/tag_preview_http.go",
    "cmd/discavium/cue_http.go",
    "cmd/discavium/cue_http_test.go",
}
WEB = {
    "web/src/main.tsx", "web/src/local-candidates.tsx", "web/src/cue-review.tsx",
    "web/src/collection.tsx", "web/src/common.tsx", "web/src/ui.tsx",
    "web/src/tag-review.tsx", "web/src/named-picker.tsx",
    "web/src/index.css", "web/src/api.ts", "web/tests/business.cjs",
    "web/tests/musicbrainz-import.cjs",
}
REQUIRED = {
    "internal/externalid": ["TestKeyValidity", "TestKeyDistinctIdentity"],
    "internal/discogs": ["TestParseCoreRelease", "TestRejectInvalidCoreRelease"],
    "internal/archive": ["TestMountReleaseSelection", "TestCollectionFacts",
                         "TestReviewedLocalMatchSourceConflict", "TestCompositeCollectionCoverage", "TestReleaseQueryTruth",
                         "TestReviewedMusicBrainzImport", "TestVerificationBatch"],
    "internal/cue": ["TestGapModes", "TestCUEUnicodeEncoding", "TestRejectInvalidCue"],
    "internal/musicbrainz": ["TestSearchCoreFields", "TestLookupCoreFields", "TestSessionCache"],
    "cmd/discavium": ["TestEmbeddedWeb", "TestReleaseManagementHTTP", "TestReleaseQueryHTTP",
                       "TestMusicBrainzLocalAuthorization", "TestVerificationBatchHTTP"],
}
# 独立解析与外部查询可日常验收；正式关系、迁移、源/投影/平台仍需 L3。
CUE = {"internal/cue/document.go", "internal/cue/document_test.go",
       "internal/cue/metadata.go", "internal/cue/metadata_test.go",
       "internal/cue/encoding_test.go", "internal/cue/legacy_encoding_test.go"}
MB = {"internal/musicbrainz/client_test.go", "internal/musicbrainz/service_test.go"}
# CI14–16：仅批准已审阅的纯键与无联网的核心 JSON 解析。客户端生产文件仍 L3。
EXTERNAL_ID = {"internal/externalid/key.go", "internal/externalid/key_test.go"}
DISCOGS_CORE = {"internal/discogs/core.go", "internal/discogs/core_test.go"}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def git(*args):
    return subprocess.check_output(["git", *args]).decode().strip()


# 已审阅的测试文件不改变 UI 消费契约；真实内嵌 Web 测试需要构建但无需 Chromium。
HTTP_TEST_ONLY = {"cmd/discavium/release_query_http_test.go", "cmd/discavium/release_http_test.go",
                  "cmd/discavium/cue_http_test.go"}
EMBED_TEST_ONLY = {"cmd/discavium/web_ui_test.go"}
BUSINESS_MARKERS = [
    "V08_BROWSER_ROOT_PASS",
    "V050_VERIFY_BATCH_BROWSER_PASS",
    "V050_FILE_REVIEW_BROWSER_PASS",
    "V050_COPY_COMPARISON_BROWSER_PASS",
    "V050_CUE_RAW_TRACK_STRUCTURE_PASS",
    "V050_CUE_REM_DISCLOSURE_PASS",
    "V050_CUE_DURATION_DISPLAY_PASS",
    "V050_CUE_EXTERNAL_COMPARISON_BROWSER_PASS",
    "V050_CUE_NEW_ARTIST_BROWSER_PASS",
    "V050_CUE_PERFORMER_BROWSER_PASS",
    "N01_CANDIDATE_EVIDENCE_BROWSER_PASS",
    "N01_UNGROUPED_BROWSER_PASS",
    "V08_BROWSER_ARCHIVE_PASS",
    "V08_BROWSER_CONFIG_PASS",
    "E03_BROWSER_SCAN_PASS",
    "BETA2_SOURCE_REVIEW_BROWSER_PASS",
    "BETA2_ARCHIVE_NAV_BROWSER_PASS",
    "V08_BROWSER_IDENTITY_PASS",
    "V040_RELEASE_QUERY_BROWSER_PASS",
    "N02_LOCAL_CANDIDATE_BROWSER_PASS",
    "BETA2_RELEASE_LAYOUT_BROWSER_PASS",
    "V08_BROWSER_COVER_PREVIEW_PASS",
    "V08_BROWSER_METADATA_SOURCE_PASS",
    "V08_BROWSER_FIXED_SOURCE_PASS",
    "PROJECTION_PREPARATION_BROWSER_PASS",
    "D03_BROWSER_PREVIEW_PASS",
    "V08_BROWSER_BACKUP_PASS",
    "N01_ATOMIC_ARCHIVE_BROWSER_PASS",
    "N01_MULTI_ARCHIVE_BROWSER_PASS",
    "N01_MULTI_ROOT_SCAN_BROWSER_PASS",
    "N01_MULTI_ROOT_RECOVERY_BROWSER_PASS",
    "N01_DIRECTORY_REVIEW_BROWSER_PASS",
    "V070_CANDIDATE_PARTIAL_BROWSER_PASS",
    "V070_UNGROUPED_CUE_BROWSER_PASS",
    "V070_CANDIDATE_CORRECTION_BROWSER_PASS",
    "V070_HUNDRED_ARCHIVE_BATCH_BROWSER_PASS",
    "V070_IMPORT_DRAFT_RECOVERY_BROWSER_PASS",
    "V070_ADDITIONAL_SOURCE_BROWSER_PASS",
    "V070_RECOVERY_SCOPE_BROWSER_PASS",
    "V070_COLLECTION_FOUR_DIMENSIONS_BROWSER_PASS",
    "V070_ARTIST_SORT_HOLDING_BROWSER_PASS",
    "V070_COLLECTION_NAVIGATION_BROWSER_PASS",
    "N01_INCREMENTAL_SCAN_BROWSER_PASS",
    "N02_REVIEWED_LOCAL_MATCH_BROWSER_PASS",
    "N03_IMPORT_BROWSER_BOUNDARY_PASS",
    "N03_QUERY_BROWSER_PASS",
    "C04_BROWSER_ACCEPTANCE_PASS",
    "C03_BROWSER_ACCEPTANCE_PASS",
    "C02_BROWSER_ACCEPTANCE_PASS",
    "C01_BROWSER_ACCEPTANCE_PASS",
    "B04_BROWSER_ACCEPTANCE_PASS",
    "N04_CONFLICT_NAV_BROWSER_PASS",
    "BETA2_SOURCE_BOUNDARY_BROWSER_PASS",
    "BETA2_TEN_TRACK_BROWSER_PASS",
    "BETA2_COMPLETE_EXISTING_BROWSER_PASS",
    "CUE_MULTI_FILE_BROWSER_PASS",
    "CUE_SILENCE_BROWSER_PASS",
    "CUE_HTOA_BROWSER_PASS",
    "CUE_BROWSER_ACCEPTANCE_PASS",
    "N04_RELEASE_BATCH_BROWSER_PASS",
]
# 在途 S2 的已审阅场景；当受测树或基线含该场景时必须实际 PASS，不允许删除绕过。
STAGE_MARKERS = [
    "V040_LOCAL_CANDIDATE_QUERY_BROWSER_PASS",
    "V040_CUE_INSPECT_BROWSER_PASS",
    "V040_CUE_NEW_REGISTRATION_BROWSER_PASS",
    "V040_CUE_RELEASE_QUERY_BROWSER_PASS",
    "V040_CUE_PARTIAL_REGISTRATION_BROWSER_PASS",
    "V040_CUE_MB_CONTEXT_BROWSER_PASS",
    "V040_COLLECTION_QUERY_BROWSER_PASS",
    "V040_COLLECTION_HELD_BROWSER_PASS",
    "V040_CUE_EVIDENCE_PRESENTATION_BROWSER_PASS",
    "V040_COLLECTION_CONFLICT_BROWSER_PASS",
    "V040_CUE_FORMAT_BOUNDARY_BROWSER_PASS",
    "V040_COLLECTION_UNKNOWN_DENOMINATOR_BROWSER_PASS",
]
MB_MARKERS = [
    "N03_INITIAL_BROWSER_PASS",
    "N03_FIELD_BROWSER_PASS",
    "N03_BINDING_BROWSER_PASS",
    "N03_POSITIVE_IMPORT_BROWSER_PASS",
    "N03_POSITIVE_BROWSER_STORE_PASS",
    "WCI02_SAME_TITLE_IMPORT_BROWSER_PASS",
    "WCI02_SAME_TITLE_IMPORT_STORE_PASS",
    "N03_BINDING_BROWSER_STORE_PASS",
]

def classify(changes, discogs_present=False):
    packages = set()
    build_web = False
    browser = "NONE"
    require(bool(changes), "空差异须 L3")
    for status, path in changes:
        require(status in ("A", "M"), "删除、重命名或特殊变更须 L3: " + path)
        if path in EMBED_TEST_ONLY:
            packages.add("cmd/discavium")
            build_web = True
        elif path in QUERY or path in HTTP or path in WEB:
            packages.update(("internal/archive", "cmd/discavium"))
            # 生产查询、收藏和 HTTP 均有界面消费者；共享脚本/组件保守 FULL。
            if path in WEB or (path not in HTTP_TEST_ONLY and not path.endswith("_test.go")):
                build_web, browser = True, "FULL"
        elif path in CUE:
            packages.update(("internal/cue", "internal/archive", "cmd/discavium"))
            if not path.endswith("_test.go"):
                build_web, browser = True, "FULL"
        elif path in EXTERNAL_ID:
            packages.update(("internal/externalid", "internal/musicbrainz", "internal/archive", "cmd/discavium"))
            if discogs_present:
                packages.add("internal/discogs")
            if not path.endswith("_test.go"):
                build_web, browser = True, "FULL"
        elif path in DISCOGS_CORE:
            # #335 已接入 archive 的 CUE 外部结构证据；生产解析变更须覆盖真实消费者。
            # 测试文件仍为独立纯解析，不放开新的联网/持久化路径。
            packages.update(("internal/discogs", "internal/externalid"))
            if not path.endswith("_test.go"):
                packages.update(("internal/archive", "cmd/discavium"))
                build_web, browser = True, "FULL"
        elif path in MB:
            packages.update(("internal/musicbrainz", "internal/archive", "cmd/discavium"))
        elif path in ("README.md", "AGENTS.md") or path.startswith("docs/") and path.endswith(".md"):
            continue
        else:
            raise ValueError("未知或高风险路径须 L3: " + path)
    require(bool(packages), "纯文档使用正式 L0；不以空定向测试计 PASS")
    return sorted(packages), build_web, browser


def plan():
    event = json.load(open(os.environ["GITHUB_EVENT_PATH"], encoding="utf-8"))
    mode = os.environ["GITHUB_EVENT_NAME"]
    checkout = os.environ["GITHUB_SHA"]
    require(SHA.fullmatch(checkout) and git("rev-parse", "HEAD") == checkout, "checkout SHA 不一致")
    if mode == "pull_request":
        pr = event["pull_request"]
        require(pr["base"]["ref"].startswith("integration/"), "非阶段 PR 不允许 L2")
        base, head = pr["base"]["sha"], pr["head"]["sha"]
        require(SHA.fullmatch(base) and SHA.fullmatch(head), "PR SHA 无效")
        require(git("rev-parse", "HEAD^1") == base and git("rev-parse", "HEAD^2") == head, "实际合并父提交不一致")
        level = "L2"
    elif mode == "push":
        require(os.environ["GITHUB_REF"].startswith("refs/heads/dev/"), "非开发分支不允许 L1")
        base, head = event["before"], event["after"]
        require(SHA.fullmatch(base) and base != "0"*40 and head == checkout, "push 基线未知；先建立固定开发分支")
        require(subprocess.call(["git", "merge-base", "--is-ancestor", base, head]) == 0, "非快进推送须 L3")
        level = "L1"
    else:
        raise ValueError("未知事件")
    # PR 比较实际合并树；push 比较确定前后提交；禁用重命名合并。
    raw = subprocess.check_output(["git", "diff", "--no-renames", "--name-status", "-z", base, checkout, "--"])
    values = raw.decode().split("\0")
    require(values[-1] == "" and len(values) % 2 == 1, "差异格式无效")
    changes = list(zip(values[0:-1:2], values[1:-1:2]))
    packages, build_web, browser = classify(changes, Path("internal/discogs/core.go").is_file())
    markers = []
    if browser == "FULL":
        # 基线及受测树都检查，防止移除已有阶段 marker 后误判。
        previous = git("show", base + ":web/tests/business.cjs")
        current = Path("web/tests/business.cjs").read_text(encoding="utf-8")
        markers = BUSINESS_MARKERS + [m for m in STAGE_MARKERS if m in previous or m in current]
    Path(os.environ["RUNNER_TEMP"], "ci-dev-browser.json").write_text(json.dumps(markers), encoding="utf-8")
    print("CI_DEV_SCOPE paths=" + json.dumps(changes, ensure_ascii=False) + " build_web=" +
          str(build_web).lower() + " browser=" + browser + " markers=" + ",".join(markers + (MB_MARKERS if browser == "FULL" else [])))
    expected = []
    for _, path in changes:
        if path.endswith("_test.go"):
            package = str(Path(path).parent)
            names = re.findall(r"^func (Test[A-Z0-9_][A-Za-z0-9_]*)\s*\(", Path(path).read_text(encoding="utf-8"), re.M)
            require(bool(names), "变更测试文件未找到可执行测试: " + path)
            expected.extend((package, name) for name in names)
    Path(os.environ["RUNNER_TEMP"], "ci-dev-expected.json").write_text(json.dumps(expected), encoding="utf-8")
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        print("packages=" + " ".join("./" + p for p in packages), file=out)
        print("build_web=" + str(build_web).lower(), file=out)
        print("browser=" + browser, file=out)
    print("CI_DEV_PLAN level=%s base=%s head=%s checkout=%s tree=%s web=%s packages=%s browser=%s" %
          (level, base, head, checkout, git("rev-parse", "HEAD^{tree}"), str(build_web).lower(), ",".join(packages), browser))


def verify(log, packages, extra=()):
    names = [p.removeprefix("./") for p in packages]
    require(bool(names) and len(set(names)) == len(names), "包计划为空或重复")
    require(all(p in names for p, _ in extra), "变更测试所属包未纳入计划")
    events = [json.loads(line) for line in log if line.strip()]
    for package in packages:
        name = package.removeprefix("./")
        require(name in REQUIRED, "未授权包: " + name)
        key = MODULE + name
        rows = [e for e in events if e.get("Package") == key]
        require(any(e["Action"] == "pass" and not e.get("Test") for e in rows), "包未实际 PASS: " + name)
        ran = {e["Test"] for e in rows if e["Action"] == "run" and e.get("Test")}
        passed = {e["Test"] for e in rows if e["Action"] == "pass" and e.get("Test")}
        require(bool(ran & passed), "无匹配或无实际测试: " + name)
        required = list(REQUIRED[name])
        required += [t for p, t in extra if p == name]
        for test in required:
            require(test in ran and test in passed, "预期测试缺少 RUN/PASS: " + name + "/" + test)
        require(not any(e["Action"] == "fail" for e in rows), "实际测试失败: " + name)
        print("CI_DEV_PACKAGE_PASS package=%s ran=%d passed=%d required=%d" %
              (name, len(ran), len(passed), len(required)))


def verify_markers(log, markers, prefix=""):
    require(bool(markers) and len(set(markers)) == len(markers), "浏览器计划为空或重复")
    for marker in markers:
        pattern = re.compile(prefix + re.escape(marker) + r" ")
        require(sum(bool(pattern.match(line)) for line in log) == 1, "浏览器实际 marker 缺失或重复: " + marker)

def verify_browser(business, musicbrainz, markers):
    require(set(BUSINESS_MARKERS).issubset(markers) and set(markers).issubset(BUSINESS_MARKERS + STAGE_MARKERS), "浏览器计划不完整")
    verify_markers(business, markers)
    verify_markers(musicbrainz, MB_MARKERS, r"^(?:\s+musicbrainz_browser_test\.go:\d+: )?")
    require(sum(line.startswith("--- PASS: TestMusicBrainzPositiveBrowser (") for line in musicbrainz) == 1, "MusicBrainz 实际浏览器测试未通过")
    print("CI_DEV_BROWSER_MARKERS_PASS business=%d musicbrainz=%d" % (len(markers), len(MB_MARKERS)))

def selftest():
    for path, build, browser in (
        ("internal/archive/release_query_test.go", False, "NONE"),
        ("cmd/discavium/release_query_http_test.go", False, "NONE"),
        ("cmd/discavium/web_ui_test.go", True, "NONE"),
        ("internal/archive/release_query.go", True, "FULL"),
        ("internal/archive/local_candidates.go", True, "FULL"),
        ("internal/cue/document.go", True, "FULL"),
        ("cmd/discavium/cue_http.go", True, "FULL"),
        ("web/src/main.tsx", True, "FULL"),
        ("web/tests/business.cjs", True, "FULL"),
        ("web/tests/musicbrainz-import.cjs", True, "FULL"),
    ):
        require(classify([("M", path)])[1:] == (build, browser), "依赖计划: " + path)
    require(classify([("M", "cmd/discavium/release_query_http_test.go"), ("M", "web/src/common.tsx")])[1:] == (True, "FULL"), "混合计划")
    verify_markers(["A_PASS x"], ["A_PASS"])
    for bad in ([], ["A_PASS x", "A_PASS x"], ["echo A_PASS x"]):
        try:
            verify_markers(bad, ["A_PASS"])
        except ValueError:
            continue
        raise ValueError("浏览器 marker 反例误通过")
    print("CI_DEV_DEPENDENCY_GUARD_PASS none=true build_only=true contract_full=true shared_full=true mixed_full=true marker_missing=true marker_duplicate=true")
    for changes in ([], [("D", "docs/STATUS.md")], [("M", "go.mod")],
                    [("M", "internal/archive/035.sql")], [("M", "internal/archive/unknown.go")],
                    [("M", ".github/workflows/ci.yml")], [("M", "README.md")]):
        try:
            classify(changes)
        except ValueError:
            continue
        raise ValueError("高风险误通过: " + str(changes))
    key = MODULE + "internal/cue"
    def rows(*items):
        return [json.dumps({"Package": key, "Action": a, **({"Test": t} if t else {})}) for a, t in items]
    baseline = [(a, t) for t in REQUIRED["internal/cue"] for a in ("run", "pass")]
    verify(rows(*baseline, ("run", "TestGood"), ("pass", "TestGood"), ("pass", "")), ["./internal/cue"], [("internal/cue", "TestGood")])
    for bad in (rows(("pass", "")), rows(*baseline, ("run", "TestGood"), ("skip", "TestGood"), ("pass", "")),
                rows(*baseline, ("run", "TestOther"), ("pass", "TestOther"), ("pass", "")),
                rows(*baseline, ("run", "TestGood"), ("fail", "TestGood"), ("fail", ""))):
        try:
            verify(bad, ["./internal/cue"], [("internal/cue", "TestGood")])
        except ValueError:
            continue
        raise ValueError("漏测或失败误通过")
    print("CI_DEV_GUARD_PASS path=true unknown=true deletion=true no_match=true skip=true failure=true")
    # v0.5 新路径正反例：固定 A/M、消费包、生产 FULL、纯解析 NONE 与真实并集。
    identity = ["cmd/discavium", "internal/archive", "internal/externalid", "internal/musicbrainz"]
    for status in ("A", "M"):
        require(classify([(status, "internal/externalid/key.go")]) == (identity, True, "FULL"), "生产键依赖")
        require(classify([(status, "internal/externalid/key_test.go")]) == (identity, False, "NONE"), "键测试依赖")
        require(classify([(status, "internal/discogs/core_test.go")]) ==
                (["internal/discogs", "internal/externalid"], False, "NONE"), "纯解析测试依赖")
        require(classify([(status, "internal/discogs/core.go"), ("A", "internal/discogs/core_test.go")]) ==
                (["cmd/discavium", "internal/archive", "internal/discogs", "internal/externalid"], True, "FULL"), "核心解析实际消费方")
    both = sorted(identity + ["internal/discogs"])
    require(classify([("M", "internal/externalid/key_test.go")], True) == (both, False, "NONE"), "已有解析消费方")
    for changes in (
        [("M", "internal/externalid/key.go"), ("A", "internal/discogs/core.go"), ("M", "web/src/main.tsx")],
        [("M", "web/src/main.tsx"), ("A", "internal/discogs/core.go"), ("M", "internal/externalid/key_test.go")],
    ):
        require(classify(changes) == (both, True, "FULL"), "混合新路径计划")
    for changes in (
        [("A", "internal/externalid/unknown.go")],
        [("M", "internal/externalid/key.go"), ("A", "internal/discogs/client.go")],
        [("D", "internal/externalid/key.go")], [("R100", "internal/discogs/core.go")],
        [("M", "internal/musicbrainz/client.go")], [("M", "internal/archive/store.go")],
        [("M", "internal/archive/musicbrainz_binding.go")], [("M", "internal/archive/verification.go")],
        [("M", "internal/archive/035.sql")], [("M", "scripts/ci-dev.py")],
        [("M", "cmd/discavium/main.go")], [("A", "internal/virtualmount/unknown.go")],
    ):
        try:
            classify(changes)
        except ValueError:
            continue
        raise ValueError("新路径安全反例误通过: " + str(changes))
    for package in ("internal/externalid", "internal/discogs"):
        rows = [json.dumps({"Package": MODULE + package, "Action": action, "Test": name})
                for name in REQUIRED[package] for action in ("run", "pass")]
        rows.append(json.dumps({"Package": MODULE + package, "Action": "pass"}))
        verify(rows, ["./" + package])
        for bad, pkgs, extras in (
            (rows[2:], ["./" + package], []),
            (rows, ["./" + package], [(package, "TestMissingChanged")]),
            (rows, ["./" + package], [("internal/cue", "TestMissingPackage")]),
            (rows, [], []),
        ):
            try:
                verify(bad, pkgs, extras)
            except ValueError:
                continue
            raise ValueError("新 REQUIRED 或空计划反例误通过")
    print("CI_DEV_V050_GUARD_PASS identity=true parser=true consumers=true mixed_full=true unknown=true risky=true required=true empty=false")
    # 当前主线新增浏览器场景不能因纯展示建设包漏测；仍使用原唯一 marker 守卫。
    business = [m + " actual" for m in BUSINESS_MARKERS]
    mb = [m + " actual" for m in MB_MARKERS] + ["--- PASS: TestMusicBrainzPositiveBrowser (1.0s)"]
    verify_browser(business, mb, BUSINESS_MARKERS)
    for marker in ("V050_CUE_EXTERNAL_COMPARISON_BROWSER_PASS", "V050_CUE_NEW_ARTIST_BROWSER_PASS", "V050_COPY_COMPARISON_BROWSER_PASS"):
        for log in ([line for line in business if not line.startswith(marker + " ")], business + [marker + " duplicate"]):
            try:
                verify_browser(log, mb, BUSINESS_MARKERS)
            except ValueError:
                continue
            raise ValueError("新增场景漏测或重复: " + marker)
    print("CI_DEV_V13_CONSUMER_GUARD_PASS actual_consumers=true browser_union=true missing=true duplicate=true")



def fixture():
    # 实际 Go 退出码为 0 的无匹配和 SKIP 也必须被拒绝。
    with tempfile.TemporaryDirectory() as work:
        root = Path(work)
        (root / "go.mod").write_text("module " + MODULE + "internal/cue\\n\\ngo 1.26.12\\n".replace("\\n", "\n"))
        tests = "package cue\nimport \"testing\"\n"
        tests += "".join("func %s(t *testing.T) {}\n" % name for name in REQUIRED["internal/cue"])
        tests += "func TestSkipFixture(t *testing.T) { t.Skip(\"fixture\") }\n"
        tests += "func TestFailFixture(t *testing.T) { t.Fatal(\"fixture\") }\n"
        (root / "fixture_test.go").write_text(tests)
        positive = subprocess.run(["go", "test", "-mod=readonly", "-count=1", "-json", "-run", "^(" + "|".join(REQUIRED["internal/cue"]) + ")$", "."], cwd=work, capture_output=True, text=True)
        require(positive.returncode == 0, "实际正例失败")
        verify(positive.stdout.splitlines(), ["./internal/cue"])
        for test, code in (("TestDoesNotExist", 0), ("TestSkipFixture", 0), ("TestFailFixture", 1)):
            selected = [test] if test == "TestDoesNotExist" else REQUIRED["internal/cue"] + [test]
            result = subprocess.run(["go", "test", "-mod=readonly", "-count=1", "-json", "-run", "^(" + "|".join(selected) + ")$", "."],
                                    cwd=work, capture_output=True, text=True)
            require(result.returncode == code, "实际 Go 反例退出码异常: " + test)
            try:
                verify(result.stdout.splitlines(), ["./internal/cue"], [("internal/cue", test)])
            except ValueError:
                print("CI_DEV_REAL_GUARD_PASS case=" + test + " go_exit=" + str(code))
            else:
                raise ValueError("实际 Go 反例误通过: " + test)


if __name__ == "__main__":
    try:
        if sys.argv[1:] == ["plan"]:
            plan()
        elif sys.argv[1:] == ["selftest"]:
            selftest()
        elif sys.argv[1:] == ["fixture"]:
            fixture()
        elif len(sys.argv) == 5 and sys.argv[1] == "verify-browser":
            verify_browser(Path(sys.argv[2]).read_text(encoding="utf-8").splitlines(),
                           Path(sys.argv[3]).read_text(encoding="utf-8").splitlines(),
                           json.loads(Path(sys.argv[4]).read_text(encoding="utf-8")))
        elif len(sys.argv) >= 5 and sys.argv[1] == "verify":
            with open(sys.argv[2], encoding="utf-8") as log:
                verify(log, sys.argv[4:], json.loads(Path(sys.argv[3]).read_text(encoding="utf-8")))
        else:
            raise ValueError("未知操作")
    except (ValueError, KeyError, OSError, subprocess.CalledProcessError) as exc:
        print("CI_DEV_BLOCKED: " + str(exc), file=sys.stderr)
        sys.exit(1)
