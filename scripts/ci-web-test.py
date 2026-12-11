#!/usr/bin/env python3
"""L3-Web 固定最低 HTTP 与真实浏览器验收；不作授权审核。"""
import json
import re
import sys
from pathlib import Path

TESTS = ["TestEmbeddedWeb","TestArchiveMemberHTTP","TestUngroupedPreviewHTTP","TestUngroupedEvidenceHTTP","TestAtomicArchiveHTTP","TestLargeAtomicArchiveHTTP","TestArchiveCandidatesHTTP","TestLocalBackupHTTP","TestCollectionHTTP","TestRecoveryScopeHTTP","TestCoverHTTP","TestCUEHTTP","TestUngroupedCUEHTTP","TestReleaseBatchHTTP","TestMusicBrainzLocalAuthorization","TestReviewedMusicBrainzImportHTTP","TestReleaseManagementHTTP","TestAssociationHTTP","TestNamedIdentitySearchHTTP","TestReleaseQueryHTTP","TestRegisteredScanHTTP","TestAuthorizedRootScanHTTP","TestSystemDiagnosticsPrivacy","TestInvalidRuntimeConfigDoesNotCreateDatabase","TestSystemConfigDraft","TestVerificationBatchHTTP","TestVerifiedCopyComparisonHTTP","TestVirtualMountHTTP","TestMountOperationBudgetAndContention"]
BUSINESS = ["V08_BROWSER_ROOT_PASS","V050_STORAGE_CHECK_BROWSER_PASS","V050_VERIFY_BATCH_BROWSER_PASS","V050_FILE_REVIEW_BROWSER_PASS","V050_COPY_COMPARISON_BROWSER_PASS","N01_CANDIDATE_EVIDENCE_BROWSER_PASS","N01_UNGROUPED_BROWSER_PASS","V08_BROWSER_ARCHIVE_PASS","V08_BROWSER_CONFIG_PASS","E03_BROWSER_SCAN_PASS","BETA2_SOURCE_REVIEW_BROWSER_PASS","BETA2_ARCHIVE_NAV_BROWSER_PASS","V08_BROWSER_IDENTITY_PASS","V040_RELEASE_QUERY_BROWSER_PASS","V050_COLLECTION_IDENTITY_BROWSER_PASS","V050_PENDING_EVIDENCE_BROWSER_PASS","V040_COLLECTION_QUERY_BROWSER_PASS","V040_LOCAL_CANDIDATE_QUERY_BROWSER_PASS","N02_LOCAL_CANDIDATE_BROWSER_PASS","BETA2_RELEASE_LAYOUT_BROWSER_PASS","P301_DETAIL_PRIMARY_BROWSER_PASS","P301_DETAIL_SOURCE_BROWSER_PASS","P301_DETAIL_ORDINARY_FLOW_BROWSER_PASS","P301_DETAIL_CUE_FLOW_BROWSER_PASS","P301_COVER_DRAFT_BROWSER_PASS","P301_DETAIL_RELATED_RETURN_BROWSER_PASS","P301_DETAIL_LARGE_CONTINUITY_BROWSER_PASS","P301_DETAIL_ENTRY_CONTEXT_BROWSER_PASS","P301_DETAIL_SCENARIOS_BROWSER_PASS","P301_EDITION_DETAILS_BROWSER_PASS","P301_DETAIL_PRIMARY_EDIT_BROWSER_PASS","P301_DETAIL_MAINTENANCE_GROUP_BROWSER_PASS","P301_DETAIL_HEADER_NAV_BROWSER_PASS","P301_DETAIL_EDIT_MODAL_BROWSER_PASS","P301_REVIEW_P1_01_BROWSER_PASS","P301_REVIEW_P1_02_BROWSER_PASS","P301_REVIEW_P1_03_BROWSER_PASS","P301_REVIEW_P1_04_BROWSER_PASS","P301_EDITION_RAW_ADOPTION_BROWSER_PASS","V050_RELEASE_SUMMARY_BROWSER_PASS","V08_BROWSER_COVER_PREVIEW_PASS","V040_COLLECTION_HELD_BROWSER_PASS","V050_INDIVIDUAL_COLLECTION_BROWSER_PASS","V050_COLLECTION_REFERENCE_BROWSER_PASS","V050_TRACK_DURATION_BROWSER_PASS","V050_TRACK_EVIDENCE_BROWSER_PASS","V08_BROWSER_METADATA_SOURCE_PASS","V08_BROWSER_FIXED_SOURCE_PASS","V050_REVIEW_RECOVERY_NAV_BROWSER_PASS","PROJECTION_PREPARATION_BROWSER_PASS","D03_BROWSER_PREVIEW_PASS","V050_BACKUP_INVENTORY_BROWSER_PASS","V08_BROWSER_BACKUP_PASS","N01_ATOMIC_ARCHIVE_BROWSER_PASS","N01_MULTI_ARCHIVE_BROWSER_PASS","N01_MULTI_ROOT_SCAN_BROWSER_PASS","V050_STORAGE_CHECK_HTTP_PASS","N01_MULTI_ROOT_RECOVERY_BROWSER_PASS","N01_DIRECTORY_REVIEW_BROWSER_PASS","V070_CANDIDATE_PARTIAL_BROWSER_PASS","V070_UNGROUPED_CUE_BROWSER_PASS","V070_CANDIDATE_CORRECTION_BROWSER_PASS","V070_HUNDRED_ARCHIVE_BATCH_BROWSER_PASS","V070_IMPORT_DRAFT_RECOVERY_BROWSER_PASS","V070_ADDITIONAL_SOURCE_BROWSER_PASS","V070_RECOVERY_SCOPE_BROWSER_PASS","V070_COLLECTION_FOUR_DIMENSIONS_BROWSER_PASS","V070_ARTIST_SORT_HOLDING_BROWSER_PASS","V070_COLLECTION_NAVIGATION_BROWSER_PASS","V070_IMPORT_SCOPE_ENTRY_PASS","V070_COLLECTION_CONTEXT_BROWSER_PASS","V070_IMPORT_CONFIRM_RESULT_PASS","V070_UNGROUPED_LOCAL_BROWSER_PASS","V070_ATOMIC_LOCAL_IMPORT_BROWSER_PASS","V070_ATOMIC_NEW_EDITION_BROWSER_PASS","V070_ATOMIC_CUE_IMPORT_BROWSER_PASS","N01_INCREMENTAL_SCAN_BROWSER_PASS","N02_REVIEWED_LOCAL_MATCH_BROWSER_PASS","V050_EXTERNAL_TECHNICAL_DISCLOSURE_BROWSER_PASS","N03_IMPORT_BROWSER_BOUNDARY_PASS","V050_SAME_TITLE_EXTERNAL_ID_BROWSER_PASS","N03_QUERY_BROWSER_PASS","C04_BROWSER_ACCEPTANCE_PASS","C03_BROWSER_ACCEPTANCE_PASS","C02_BROWSER_ACCEPTANCE_PASS","C01_BROWSER_ACCEPTANCE_PASS","B04_BROWSER_ACCEPTANCE_PASS","N04_CONFLICT_NAV_BROWSER_PASS","BETA2_SOURCE_BOUNDARY_BROWSER_PASS","BETA2_TEN_TRACK_BROWSER_PASS","BETA2_COMPLETE_EXISTING_BROWSER_PASS","V050_CUE_RAW_TRACK_STRUCTURE_PASS","V050_CUE_REM_DISCLOSURE_PASS","V040_CUE_MB_CONTEXT_BROWSER_PASS","V040_CUE_EVIDENCE_PRESENTATION_BROWSER_PASS","V050_CUE_DURATION_DISPLAY_PASS","V050_CUE_CANDIDATE_ORDER_BROWSER_PASS","V050_CUE_ADOPTION_ENTRY_BROWSER_PASS","V050_CUE_MULTI_CANDIDATE_BROWSER_PASS","V050_CUE_EXISTING_ADOPTION_ENTRY_BROWSER_PASS","V050_CUE_EXTERNAL_COMPARISON_BROWSER_PASS","V040_CUE_INSPECT_BROWSER_PASS","V050_CUE_INITIAL_EXTRA_BROWSER_PASS","V050_CUE_NEW_ARTIST_BROWSER_PASS","V050_CUE_PERFORMER_BROWSER_PASS","V040_CUE_NEW_REGISTRATION_BROWSER_PASS","V040_CUE_RELEASE_QUERY_BROWSER_PASS","V040_CUE_PARTIAL_REGISTRATION_BROWSER_PASS","V050_PENDING_UNASSOCIATED_TRACK_BROWSER_PASS","V050_PENDING_CONFLICT_BROWSER_PASS","V040_COLLECTION_CONFLICT_BROWSER_PASS","CUE_MULTI_FILE_BROWSER_PASS","CUE_SILENCE_BROWSER_PASS","CUE_HTOA_BROWSER_PASS","V040_CUE_FORMAT_BOUNDARY_BROWSER_PASS","V040_COLLECTION_UNKNOWN_DENOMINATOR_BROWSER_PASS","V050_COPY_CONFIRMATION_BROWSER_PASS","CUE_BROWSER_ACCEPTANCE_PASS","N04_RELEASE_BATCH_BROWSER_PASS"]
MB = ["N03_INITIAL_BROWSER_PASS","N03_FIELD_BROWSER_PASS","V050_MB_TRACK_TITLE_BROWSER_PASS","V050_MB_RELEASE_CREDITS_BROWSER_PASS","V050_MB_TRACK_CREDITS_BROWSER_PASS","V050_MB_RECORDING_RECOVERY_BROWSER_PASS","V050_EXTERNAL_TRACK_DURATION_BROWSER_PASS","V050_MB_RECORDING_BROWSER_PASS","V050_MB_MAPPED_FIELDS_BROWSER_PASS","V050_MB_TRACK_MAPPING_BROWSER_PASS","V050_MB_BOUND_TRACK_REVIEW_BROWSER_PASS","N03_BINDING_BROWSER_PASS","N03_POSITIVE_IMPORT_BROWSER_PASS","N03_POSITIVE_BROWSER_STORE_PASS","N03_BINDING_BROWSER_STORE_PASS","V050_MB_TRACK_MAPPING_BROWSER_STORE_PASS","V050_MB_RECORDING_BROWSER_STORE_PASS","WCI02_SAME_TITLE_IMPORT_BROWSER_PASS","WCI02_SAME_TITLE_IMPORT_STORE_PASS","V070_ATOMIC_MB_IMPORT_BROWSER_PASS","V070_ATOMIC_MB_BROWSER_STORE_PASS","V070_ATOMIC_CUE_MB_IMPORT_BROWSER_PASS","V070_ATOMIC_CUE_MB_BROWSER_STORE_PASS","CF05_MIXED_CUE_BROWSER_PASS","CF05_CONTINUOUS_CUE_BROWSER_PASS","CF05_CONTINUOUS_CUE_STORE_PASS","CF05_R01_REVIEWED_CUE_BROWSER_PASS"]

def need(ok, message):
    if not ok:
        raise SystemExit(message)

def http(path):
    rows = [json.loads(line) for line in Path(path).read_text().splitlines()]
    need(all(r.get("Package") == "github.com/sunxu/discavium/cmd/discavium" for r in rows), "测试包不一致")
    for test in TESTS:
        actions = [r["Action"] for r in rows if r.get("Test") == test and r.get("Action") in ("run", "pass", "skip", "fail")]
        need(actions == ["run", "pass"], "HTTP/嵌入测试不完整: " + test)
    need(sum(r.get("Action") == "pass" and not r.get("Test") and r.get("Package") == "github.com/sunxu/discavium/cmd/discavium" for r in rows) == 1, "包未通过")
    need(not any(r.get("Action") in ("skip", "fail") for r in rows), "存在跳过或失败")
    print("WCI_LINUX_HTTP_PASS tests=" + str(len(TESTS)))

def verify(path, expected, prefix=""):
    lines = Path(path).read_text().splitlines()
    for marker in expected:
        count = sum(bool(re.match(prefix + re.escape(marker) + r"(?: |$)", line)) for line in lines)
        need(count == 1, "marker 缺失或重复: " + marker + " count=" + str(count))

def business(path):
    verify(path, BUSINESS)
    print("WCI_LINUX_BUSINESS_PASS business=%d" % len(BUSINESS))


def musicbrainz(path):
    verify(path, MB, r"^(?:\s+musicbrainz_browser_test\.go:\d+: )?")
    lines = Path(path).read_text().splitlines()
    need(sum(l.startswith("--- PASS: TestMusicBrainzPositiveBrowser (") for l in lines) == 1, "真实 MB 测试未通过")
    need(not any(re.match(r"^\s*--- (?:FAIL|SKIP):", l) for l in lines), "MB 存在失败或跳过")
    print("WCI_LINUX_MUSICBRAINZ_PASS musicbrainz=%d" % len(MB))


def browser_selftest():
    # 仅检查日志校验器的正反例，不替代真实浏览器验收。
    from tempfile import TemporaryDirectory
    import contextlib
    import io

    with TemporaryDirectory() as tmp:
        path = Path(tmp) / "browser.log"
        for validator, markers, tail in (
            (business, BUSINESS, []),
            (musicbrainz, MB, ["--- PASS: TestMusicBrainzPositiveBrowser (1.00s)"]),
        ):
            cases = [
                (markers + tail, True),
                (markers[1:] + tail, False),
                (markers + markers[:1] + tail, False),
                ([], False),
            ]
            if tail:
                cases += [(markers, False), (markers + tail + tail, False),
                          (markers + tail + ["--- SKIP: TestMusicBrainzPositiveBrowser/required (0.00s)"], False),
                          (markers + tail + ["--- FAIL: TestMusicBrainzPositiveBrowser/required (0.00s)"], False)]
            for rows, expected in cases:
                path.write_text("\n".join(rows) + "\n")
                passed = True
                try:
                    with contextlib.redirect_stdout(io.StringIO()):
                        validator(path)
                except SystemExit:
                    passed = False
                need(passed == expected, "浏览器日志校验器正反例不符")
    print("CI_BROWSER_VALIDATOR_SELFTEST_PASS")


if sys.argv[1:] == ["regex"]:
    print("^(" + "|".join(TESTS) + ")$")
elif len(sys.argv) == 3 and sys.argv[1] == "http":
    http(sys.argv[2])
elif len(sys.argv) == 4 and sys.argv[1] == "browser":
    business(sys.argv[2])
    musicbrainz(sys.argv[3])
    print("WCI_LINUX_BROWSER_PASS business=%d musicbrainz=%d" % (len(BUSINESS), len(MB)))
elif len(sys.argv) == 3 and sys.argv[1] == "business":
    business(sys.argv[2])
elif len(sys.argv) == 3 and sys.argv[1] == "musicbrainz":
    musicbrainz(sys.argv[2])
elif sys.argv[1:] == ["browser-selftest"]:
    browser_selftest()
else:
    raise SystemExit("参数无效")
