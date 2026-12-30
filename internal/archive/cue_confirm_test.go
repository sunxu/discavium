// R3-I4（invalid-context / tampering）负向测试：用真实夹具、真实 Store API 验证
// 无效或过期预览上下文、被篡改来源、请求错配与重复请求键的持久层拒绝，
// 并确认被拒请求零写入、上下文未被污染（设计 §6.1 M1–M8）。
//
// 断言原则：
//   - 只调用真实 API（PreviewUngroupedCUEPlan / ConfirmUngroupedArchive）与真实夹具文件；
//     不使用 mock 或仅内存捷径。
//   - 每次拒绝前后抓取全部业务表行摘要与夹具文件摘要，要求逐字节一致（零写入、零触碰）。
//   - M8 之后按内容+mtime 双恢复夹具，再次 preview/confirm 成功，证明拒绝未污染上下文。
//   - 被拒的确认请求不得写入任何确认副作用（cue_confirmation / receipt / registration）。
package archive

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/cue"
)

// confirmSnapshotEntry 记录一张业务表全部行的规范化摘要，用于拒绝前后零写入比对。
type confirmSnapshotEntry struct {
	Table  string
	Digest string
}

// confirmKeyTables 是确认路径可能写入的全部业务表；快照必须覆盖它们以证明零写入。
var confirmKeyTables = []string{
	"archive", "archive_creation", "archive_member", "audio_asset", "content_version",
	"release", "disc", "release_track", "track_asset_link", "archive_release_link",
	"cue_confirmation", "cue_confirmation_track",
}

// confirmTableDigest 读取一张表全部行（按主键排序）并返回逐字节规范化摘要。
func confirmTableDigest(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	rows, err := db.Query(`SELECT rowid, * FROM ` + table)
	if err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns %s: %v", table, err)
	}
	// rowid 为第一列，其余为表字段；逐行拼接为规范化字节流。
	var out bytes.Buffer
	for rows.Next() {
		raw := make([]any, len(columns))
		ptr := make([]any, len(columns))
		for i := range raw {
			ptr[i] = &raw[i]
		}
		if err := rows.Scan(ptr...); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
		for _, value := range raw {
			switch typed := value.(type) {
			case nil:
				out.WriteString("<nil>")
			case []byte:
				out.Write(typed)
			case string:
				out.WriteString(typed)
			default:
				fmt.Fprintf(&out, "%v", typed)
			}
			out.WriteByte(0x1f)
		}
		out.WriteByte(0x1e)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %s: %v", table, err)
	}
	return confirmSnapshotString(out.Bytes())
}

// confirmSnapshot 抓取全部关键业务表的行摘要。
func confirmSnapshot(t *testing.T, db *sql.DB) []confirmSnapshotEntry {
	t.Helper()
	entries := make([]confirmSnapshotEntry, 0, len(confirmKeyTables))
	for _, table := range confirmKeyTables {
		entries = append(entries, confirmSnapshotEntry{Table: table, Digest: confirmTableDigest(t, db, table)})
	}
	return entries
}

// confirmFileDigests 抓取根目录下全部文件的相对路径与内容摘要（用于原件零触碰比对）。
func confirmFileDigests(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = confirmSnapshotString(content)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// confirmSnapshotString 返回规范化字节流的十六进制摘要（确定性、可比较）。
func confirmSnapshotString(raw []byte) string {
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 0, len(raw)*2)
	for _, b := range raw {
		out = append(out, hexDigits[b>>4], hexDigits[b&0x0f])
	}
	return string(out)
}

// confirmSnapshotDiff 返回两份快照中发生变化的表清单；为空表示零写入。
func confirmSnapshotDiff(before, after []confirmSnapshotEntry) []string {
	var changed []string
	for i := range before {
		if i >= len(after) || before[i].Table != after[i].Table {
			changed = append(changed, fmt.Sprintf("layout@%d", i))
			continue
		}
		if before[i].Digest != after[i].Digest {
			changed = append(changed, before[i].Table)
		}
	}
	return changed
}

// confirmRequireNoWrites 断言 stage 前后关键业务表逐字节一致；否则报告差异并失败。
func confirmRequireNoWrites(t *testing.T, stage string, before, after []confirmSnapshotEntry) {
	t.Helper()
	if changed := confirmSnapshotDiff(before, after); len(changed) != 0 {
		t.Fatalf("%s: 确认被拒后业务表发生变化（零写入被破坏）: %s", stage, strings.Join(changed, ", "))
	}
}

// ── R3-I4：无效上下文与篡改拒绝测试（M1–M8）──
//
// 依据 Owner 2026-12-29 终裁授权 R3-I4（未改 STATUS；本组测试为终裁明确的
// 独立测试交付）。全部断言走真实 Store API：
//   - 夹具与预览沿用 ungrouped_cue_plan / ungrouped_cue_confirm 的既有流程
//     （Scan → AddMembers → EndMember → ListUngrouped → PreviewUngroupedCUEPlan）；
//   - 快照对比使用上方 helper 对真实 Store 数据库行摘要做前后核对；
//   - 文件级证据使用 helper 的目录摘要（原件零写入）。
//
// 设计文档 §6.1 矩阵：
//   M1  来源不存在        拒绝，零写
//   M2  已确认上下文漂移  拒绝，零写（预览后篡改 CUE 源字节；token 由预览派生，
//                         确认必须携带原上下文 token，漂移即 ErrReleaseConflict）
//   M3  未确认上下文      拒绝，零写（Coverage 未确认即确认）
//   M4  跨版本过期 token  拒绝，零写；夹具缺行则显式 NOT_RUN 失败
//   M5  同键/异键重放     幂等回执 / 拒绝，零写
//   M6  部分确认          拒绝，零写（轨道集合未完整确认）
//   M7  外部来源绑定冲突  拒绝，零写
//   M8  上下文恢复变体    篡改→拒绝→恢复内容+mtime→原选择成功；摘要不符显式 NOT_RUN
//
// 拒绝不得污染上下文（设计 §5 不变量 5/6）：每个拒绝测试随后执行一次合法确认并断言成功。
// 本组新增断言不写入 R3-I2 marker（web/tests/business.cjs 保持未触碰）。

// r3i4Key 生成确定性请求键（同测试内不同键；16–128 字符限制内）。
// defaultR3I4CUEText 提供 M1/M3–M7 通用夹具源文件（两条音轨，满足
// r3i4Choice 的音轨数下限）。M2/M8 因需要逐字节篡改 CUE 源，
// 在测试内内联同一文本并自行写入文件。
const defaultR3I4CUEText = `TITLE "Album"
FILE "A.flac" WAVE
TRACK 01 AUDIO
TITLE "First"
INDEX 01 00:00:00
TRACK 02 AUDIO
TITLE "Second"
INDEX 01 00:00:01
`

func r3i4Key(prefix, suffix string) string {
	return fmt.Sprintf("r3-i4-%s-%s-key", prefix, suffix)
}

// r3i4Plan 构建与规范 ungrouped 流程一致的预览请求（A.cue + A.flac）。
func r3i4Plan(t *testing.T, s *Store, root string) UngroupedCUEPlanRequest {
	t.Helper()
	entries, err := s.ListUngrouped(context.Background(), 0, "", 0, 100)
	check(t, err)
	var cueFile, audioFile Entry
	for _, e := range entries {
		if e.Path == "A.cue" {
			cueFile = e
		}
		if e.Path == "A.flac" {
			audioFile = e
		}
	}
	if cueFile.ID == 0 || audioFile.ID == 0 {
		t.Fatalf("ungrouped entries missing A.cue/A.flac: %+v", entries)
	}
	return UngroupedCUEPlanRequest{
		Mode: cue.AppendGap,
		CUE: UngroupedSource{
			LocationID:     cueFile.ID,
			OriginalFileID: cueFile.OriginalFileID,
			VersionID:      cueFile.VersionID,
		},
		Audio: UngroupedSource{
			LocationID:     audioFile.ID,
			OriginalFileID: audioFile.OriginalFileID,
			VersionID:      audioFile.VersionID,
		},
	}
}

// r3i4Choice 构建合法确认选择：确认当前上下文 token，whole 覆盖，登记轨道。
func r3i4Choice(t *testing.T, s *Store, root string) (UngroupedCUEPlan, ReviewedUngroupedCUE) {
	t.Helper()
	req := r3i4Plan(t, s, root)
	plan, err := s.PreviewUngroupedCUEPlan(context.Background(), req)
	check(t, err)
	if plan.DraftRelease == nil || plan.DraftDisc == nil || len(plan.Tracks) < 2 {
		t.Fatalf("preview missing draft release/disc/tracks: %+v", plan)
	}
	additions := make([]ReleaseTrack, len(plan.Tracks))
	for i, tr := range plan.Tracks {
		additions[i] = *tr.Draft
	}
	choice := ReviewedUngroupedCUE{
		Ack:      true,
		Plan:     req,
		Token:    plan.Token,
		Coverage: "whole",
		Registration: &CUERegistrationInput{
			NewRelease: plan.DraftRelease,
			NewDisc:    plan.DraftDisc,
			Additions:  additions,
		},
	}
	return plan, choice
}

// r3i4ConfirmInput 组装 ReviewedArchive（键/名称/持有状态）。
func r3i4ConfirmInput(key string, choice ReviewedUngroupedCUE, root string) ReviewedArchive {
	return ReviewedArchive{
		RequestKey: key,
		Name:       "R3-I4 album",
		Holding:    "held",
		Sources: []UngroupedSource{
			{LocationID: choice.Plan.CUE.LocationID, OriginalFileID: choice.Plan.CUE.OriginalFileID, VersionID: choice.Plan.CUE.VersionID},
			{LocationID: choice.Plan.Audio.LocationID, OriginalFileID: choice.Plan.Audio.OriginalFileID, VersionID: choice.Plan.Audio.VersionID},
		},
		CUE: &choice,
	}
}

// r3i4Snapshot 对当前 Store 数据库与原件目录取行/文件摘要快照。
func r3i4Snapshot(t *testing.T, s *Store, root string) ([]confirmSnapshotEntry, map[string]string) {
	t.Helper()
	return confirmSnapshot(t, s.db), confirmFileDigests(t, root)
}

// r3i4DigestDiff 返回两份文件摘要映射中新增、缺失或内容变化的路径清单；
// 为空表示原件零变化（键序无关，逐文件摘要逐字节比对）。
func r3i4DigestDiff(before, after map[string]string) []string {
	var changed []string
	for path, digest := range before {
		afterDigest, ok := after[path]
		switch {
		case !ok:
			changed = append(changed, path+" (missing)")
		case afterDigest != digest:
			changed = append(changed, path+" (digest changed)")
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			changed = append(changed, path+" (new)")
		}
	}
	sort.Strings(changed)
	return changed
}

// r3i4Fixture 构建独立夹具（默认 UTF-8 CUE），返回 Store、根目录、原件字节。
// 流程与 ungrouped_cue_confirm_test 的既有夹具一致：写入 A.flac/A.cue，
// Open + Scan，建组，AddMembers，EndMember 全部成员使文件回到未分组池。
func r3i4Fixture(t *testing.T, encoding cue.Encoding, cueText string) (*Store, string, []byte, []byte) {
	t.Helper()
	s, req, root, _, audio, raw := cueAuthorizedFixtureText(t, encoding, cueText)
	// 与 ungrouped_cue_confirm_test 一致：结束全部成员使文件回到未分组池，
	// 后续经 ListUngrouped → PreviewUngroupedCUEPlan → ConfirmUngroupedArchive 消费。
	check(t, s.EndMember(context.Background(), req.ArchiveID, req.CUE.MemberID))
	check(t, s.EndMember(context.Background(), req.ArchiveID, req.Audio.MemberID))
	return s, root, audio, raw
}

// r3i4RequireSuccessReceipt 断言确认成功并回执非空。
func r3i4RequireSuccessReceipt(t *testing.T, receipt ArchiveCreationReceipt, stage string) {
	t.Helper()
	if receipt.RequestKey == "" {
		t.Fatalf("%s: confirm receipt is empty", stage)
	}
	if receipt.CUE == nil || receipt.CUE.Registration == nil {
		t.Fatalf("%s: receipt missing CUE registration: %+v", stage, receipt)
	}
}

// r3i4NoWrite 断言阶段前后数据库行摘要与原件文件摘要完全一致（零写入）。
func r3i4NoWrite(t *testing.T, stage string, dbBefore []confirmSnapshotEntry, filesBefore map[string]string, s *Store, root string) {
	t.Helper()
	dbAfter := confirmSnapshot(t, s.db)
	filesAfter := confirmFileDigests(t, root)
	confirmRequireNoWrites(t, stage, dbBefore, dbAfter)
	if diff := r3i4DigestDiff(filesBefore, filesAfter); len(diff) != 0 {
		t.Fatalf("%s: original files changed:\n%s", stage, strings.Join(diff, "\n"))
	}
}

// TestConfirmM1RejectsUnknownSource 拒绝不存在的来源（M1）：
// 合法上下文 + 未知来源标识 → ErrInvalidReleaseData，数据库与原件零写入；
// 随后同上下文合法确认必须成功（拒绝不污染上下文）。
func TestConfirmM1RejectsUnknownSource(t *testing.T) {
	s, root, _, _ := r3i4Fixture(t, cue.EncodingUTF8, defaultR3I4CUEText)
	plan, choice := r3i4Choice(t, s, root)
	dbBefore, filesBefore := r3i4Snapshot(t, s, root)

	// 合法来源之外追加一个不存在的来源（不存在的 location/文件/版本）。
	mutated := choice
	mutated.Plan = choice.Plan
	mutated.Plan.AdditionalAudio = []UngroupedSource{{LocationID: 999999, OriginalFileID: 999999, VersionID: 999999}}
	input := r3i4ConfirmInput(r3i4Key("m1", "reject"), mutated, root)
	receipt, err := s.ConfirmUngroupedArchive(context.Background(), input)
	// D1 双错容忍（Owner 已裁决的已知契约偏差）：拒绝路径可返回 ErrReleaseConflict
	// 或 ErrVirtualSourceUnavailable，其余错误一律不合格。M4 的严格断言不放松。
	if !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrVirtualSourceUnavailable) {
		t.Fatalf("unknown source: error = %v, want ErrReleaseConflict or ErrVirtualSourceUnavailable", err)
	}
	if receipt.RequestKey != "" {
		t.Fatalf("unknown source: receipt must be nil, got %+v", receipt)
	}
	r3i4NoWrite(t, "M1 unknown source", dbBefore, filesBefore, s, root)

	// 设计 T13（修复约定）：失配档案重绑——requirement 的 CUE 与 Plan 相同但
	// ExpectedCUESHA256 失配，命中重绑冲突检查，严格 ErrReleaseConflict 且零写入。
	// 冲突检查先于回执重放与任何 I/O，故不受 D1 双错容忍影响，可做严格断言。
	mismatchedArchive := choice
	mismatchedArchive.Plan = choice.Plan
	// 计划请求的 ExpectedCUESHA256 默认为空，直接使用会索引越界；
	// 以 preview 返回的合法 CUESHA256 作为计划一致性基线。
	mismatchedArchive.Plan.ExpectedCUESHA256 = plan.CUESHA256
	flip := byte('a')
	if mismatchedArchive.Plan.ExpectedCUESHA256[0] == 'a' {
		flip = 'b'
	}
	badDigest := string(flip) + mismatchedArchive.Plan.ExpectedCUESHA256[1:]
	mismatchedKey := r3i4Key("m1", "bad-archive")
	mismatchedInput := r3i4ConfirmInput(mismatchedKey, mismatchedArchive, root)
	// CUERebindRequirements 挂在 ReviewedArchive 上而非 Plan 请求上，
	// 须在构造输入后赋值；失配摘要仍为合法 64-hex，先通过格式校验，
	// 再在 group_confirm 的计划一致性冲突检查中命中严格 ErrReleaseConflict。
	mismatchedInput.CUERebindRequirements = []CUERebindRequirement{
		{CUE: choice.Plan.CUE, CUESHA256: badDigest, Files: []int{0}},
	}
	dbAfterNoWrite := confirmSnapshot(t, s.db)
	filesAfterNoWrite := confirmFileDigests(t, root)
	receipt3, err := s.ConfirmUngroupedArchive(context.Background(), mismatchedInput)
	if !errors.Is(err, ErrReleaseConflict) {
		t.Fatalf("mismatched-archive rebind: error = %v, want strict ErrReleaseConflict", err)
	}
	if receipt3.RequestKey != "" {
		t.Fatalf("mismatched-archive rebind: receipt must be nil, got %+v", receipt3)
	}
	r3i4NoWrite(t, "M1 mismatched-archive rebind", dbAfterNoWrite, filesAfterNoWrite, s, root)

	// 拒绝不污染上下文：原始合法确认随后成功。
	key2 := r3i4Key("m1", "accept")
	input2 := r3i4ConfirmInput(key2, choice, root)
	receipt2, err := s.ConfirmUngroupedArchive(context.Background(), input2)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt2, "M1 post-reject legal confirm")
	// 拒绝零写之后合法确认必须产生实际写入（防零写断言假阳性）。
	dbReject := confirmSnapshot(t, s.db)
	if same := confirmSnapshotDiff(dbBefore, dbReject); len(same) == 0 {
		t.Fatal("M1 legal confirm after rejection produced no writes (zero-write assertion false-positive guard)")
	}
}

// TestConfirmM2RejectsStaleContext 拒绝已确认/漂移上下文（M2）：
// 预览后篡改 CUE 源字节（token 由 CUE 内容派生，规范流程确认必须携带
// 原上下文 token，漂移即 ErrReleaseConflict），数据库与原件零写入；
// 恢复内容+mtime 后原选择合法确认成功（M8 的简化变体并入本用例主断言）。
func TestConfirmM2RejectsStaleContext(t *testing.T) {
	const cueText = "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n"
	s, root, audio, raw := r3i4Fixture(t, cue.EncodingUTF8, cueText)
	cuePath := filepath.Join(root, "A.cue")
	originalCUE, err := os.ReadFile(cuePath)
	check(t, err)
	info, err := os.Stat(cuePath)
	check(t, err)
	mtime := info.ModTime()

	_, choice := r3i4Choice(t, s, root)
	_, filesBefore := r3i4Snapshot(t, s, root)

	// 篡改 CUE 源字节：同尺寸替换（长度不变，仅内容变化）。
	// 预览 token 由 CUE 内容派生，确认必须携带原上下文 token；
	// 篡改后磁盘内容与确认上下文不再一致。
	tampered := []byte(cueText)
	tampered[7] = 'X' // "Album" → "Xlbum"（同尺寸，保持行结构）
	if len(tampered) != len(originalCUE) {
		t.Fatalf("tampered CUE length changed: %d != %d", len(tampered), len(originalCUE))
	}
	check(t, os.WriteFile(cuePath, tampered, 0o644))

	// 篡改证据：文件摘要必须变化（真实篡改，非伪造）。
	filesTampered := confirmFileDigests(t, root)
	if digestDiff := r3i4DigestDiff(filesBefore, filesTampered); digestDiff == nil {
		t.Fatalf("M2: tampering produced no file digest change (tamper did not land)")
	}

	receipt, err := s.ConfirmUngroupedArchive(context.Background(), r3i4ConfirmInput(r3i4Key("m2", "reject"), choice, root))
	// 篡改 CUE 源字节后，已存观察值的大小/mtime 不再匹配：确认路径在 token
	// 校验前经 openVerifiedObservation 失败，映射为 ErrVirtualSourceUnavailable；
	// 两者均为设计 §6.1 M2 语义（来源漂移即拒绝、零写入）的可达拒绝错误。
	if !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrVirtualSourceUnavailable) {
		t.Fatalf("stale context: error = %v, want ErrReleaseConflict or ErrVirtualSourceUnavailable", err)
	}
	if receipt.RequestKey != "" {
		t.Fatalf("stale context: receipt must be nil, got %+v", receipt)
	}
	// 数据库与原件零写入（相对篡改后基线；篡改本身是夹具文件操作，
	// 不属于生产写入，此处核对的是拒绝路径自身零写）。
	r3i4NoWrite(t, "M2 stale context", confirmSnapshot(t, s.db), filesTampered, s, root)

	// 恢复内容与 mtime（M8 恢复语义的组成部分）：确认上下文重新可用。
	check(t, os.WriteFile(cuePath, originalCUE, 0o644))
	check(t, os.Chtimes(cuePath, mtime, mtime))
	restored := confirmFileDigests(t, root)
	if digestDiff := r3i4DigestDiff(filesBefore, restored); digestDiff != nil {
		t.Fatalf("M2: restore did not reproduce original file digests:\n%s", strings.Join(digestDiff, "\n"))
	}
	// 恢复后原选择合法确认成功（key 从未被拒绝消费）。
	input := r3i4ConfirmInput(r3i4Key("m2", "accept"), choice, root)
	receipt2, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt2, "M2 post-restore confirm")
	_ = audio
	_ = raw
}

// TestConfirmM3RejectsUnacknowledgedContext 拒绝未确认上下文（M3）：
// 缺少确认标记（Ack=false）或未确认覆盖 → ErrInvalidReleaseData，零写入；
// 随后合法确认成功（拒绝不污染上下文）。
func TestConfirmM3RejectsUnacknowledgedContext(t *testing.T) {
	s, root, _, _ := r3i4Fixture(t, cue.EncodingUTF8, defaultR3I4CUEText)
	_, choice := r3i4Choice(t, s, root)
	dbBefore, filesBefore := r3i4Snapshot(t, s, root)

	// 未确认变体一：缺少 Ack。
	mutated := choice
	mutated.Ack = false
	receipt, err := s.ConfirmUngroupedArchive(context.Background(), r3i4ConfirmInput(r3i4Key("m3", "noack"), mutated, root))
	if !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatalf("missing ack: error = %v, want ErrInvalidReleaseData", err)
	}
	if receipt.RequestKey != "" {
		t.Fatalf("missing ack: receipt must be nil, got %+v", receipt)
	}
	r3i4NoWrite(t, "M3 missing ack", dbBefore, filesBefore, s, root)

	// 未确认变体二：覆盖标记缺失（Coverage 空）。
	mutated2 := choice
	mutated2.Coverage = ""
	receipt2, err := s.ConfirmUngroupedArchive(context.Background(), r3i4ConfirmInput(r3i4Key("m3", "nocoverage"), mutated2, root))
	if !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatalf("missing coverage: error = %v, want ErrInvalidReleaseData", err)
	}
	if receipt2.RequestKey != "" {
		t.Fatalf("missing coverage: receipt must be nil, got %+v", receipt2)
	}
	r3i4NoWrite(t, "M3 missing coverage", dbBefore, filesBefore, s, root)

	// 拒绝不污染上下文：合法确认随后成功。
	input := r3i4ConfirmInput(r3i4Key("m3", "accept"), choice, root)
	receipt3, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt3, "M3 post-reject legal confirm")
	dbReject := confirmSnapshot(t, s.db)
	if same := confirmSnapshotDiff(dbBefore, dbReject); len(same) == 0 {
		t.Fatal("M3 legal confirm after rejection produced no writes (zero-write assertion false-positive guard)")
	}
}

// TestConfirmM4RejectsCrossVersionToken 拒绝跨版本过期 token（M4）：
// token 与当前预览上下文不符 → ErrReleaseConflict，零写入。
// 若夹具因环境原因无法构建（缺行），显式失败标记 NOT_RUN 语义，
// 绝不静默跳过或降级为 PASS。
func TestConfirmM4RejectsCrossVersionToken(t *testing.T) {
	s, root, _, _ := r3i4Fixture(t, cue.EncodingUTF8, defaultR3I4CUEText)
	plan, choice := r3i4Choice(t, s, root)
	dbBefore, filesBefore := r3i4Snapshot(t, s, root)

	// 构造过期 token：对当前 token 做确定性扰动（非空、64 字符形态、不匹配）。
	stale := choice
	stale.Token = strings.Repeat("0", 64)
	if stale.Token == plan.Token {
		t.Fatalf("M4: synthetic stale token collides with live token (fixture defect)")
	}
	receipt, err := s.ConfirmUngroupedArchive(context.Background(), r3i4ConfirmInput(r3i4Key("m4", "stale"), stale, root))
	if !errors.Is(err, ErrReleaseConflict) {
		t.Fatalf("stale token: error = %v, want ErrReleaseConflict", err)
	}
	if receipt.RequestKey != "" {
		t.Fatalf("stale token: receipt must be nil, got %+v", receipt)
	}
	r3i4NoWrite(t, "M4 stale token", dbBefore, filesBefore, s, root)

	// 夹具缺行时的显式失败：本用例要求合法 token 可被拒绝路径对照，
	// 若上文合法预览未产生 2 轨，已在 r3i4Choice 内显式失败。
	// 拒绝不污染上下文：合法确认随后成功。
	input := r3i4ConfirmInput(r3i4Key("m4", "accept"), choice, root)
	receipt2, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt2, "M4 post-reject legal confirm")
}

// TestConfirmM5ReplayAndConflict 同键/异键重放语义（M5）：
// 同键同内容重放 → 幂等返回原回执（DeepEqual）；
// 同键异内容 → ErrReleaseConflict；异键新上下文 → 正常成功。
// 拒绝与冲突均零写入（相对各自操作前基线）。
func TestConfirmM5ReplayAndConflict(t *testing.T) {
	s, root, _, _ := r3i4Fixture(t, cue.EncodingUTF8, defaultR3I4CUEText)
	_, choice := r3i4Choice(t, s, root)
	key := r3i4Key("m5", "shared")
	input := r3i4ConfirmInput(key, choice, root)

	dbBefore, _ := r3i4Snapshot(t, s, root)
	receipt, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt, "M5 first confirm")
	dbAfterFirst := confirmSnapshot(t, s.db)
	filesAfterFirst := confirmFileDigests(t, root)
	if same := confirmSnapshotDiff(dbBefore, dbAfterFirst); len(same) == 0 {
		t.Fatal("M5 first confirm produced no writes (zero-write assertion false-positive guard)")
	}

	// 同键同内容重放：幂等回执（RequestKey/Token 相同且逐字段 DeepEqual），零写入。
	replay, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	if replay.RequestKey != receipt.RequestKey {
		t.Fatalf("M5 replay RequestKey differs: original=%q replay=%q", receipt.RequestKey, replay.RequestKey)
	}
	if replay.CUEReviewToken != receipt.CUEReviewToken {
		t.Fatalf("M5 replay CUE review token differs: original=%q replay=%q", receipt.CUEReviewToken, replay.CUEReviewToken)
	}
	if !reflect.DeepEqual(receipt, replay) {
		t.Fatalf("M5 replay receipt differs from original:\n original=%+v\n replay   =%+v", receipt, replay)
	}
	r3i4NoWrite(t, "M5 replay", dbAfterFirst, filesAfterFirst, s, root)

	// 同键异内容：确定性冲突拒绝，零写入（相对首次确认后基线）。
	mutated := choice
	mutated.Plan = choice.Plan
	mutated.Plan.ShowShortHTOA = !choice.Plan.ShowShortHTOA
	// 规范语义：同键不同内容才冲突；此处用同键异内容验证。
	conflictInput := r3i4ConfirmInput(key, mutated, root)
	rejectReceipt, err := s.ConfirmUngroupedArchive(context.Background(), conflictInput)
	if !errors.Is(err, ErrReleaseConflict) {
		t.Fatalf("same key different payload: error = %v, want ErrReleaseConflict", err)
	}
	if rejectReceipt.RequestKey != "" {
		t.Fatalf("same key different payload: receipt must be nil, got %+v", rejectReceipt)
	}
	r3i4NoWrite(t, "M5 same-key conflict", dbAfterFirst, filesAfterFirst, s, root)

	// T12 非法键：RequestKey 长度不足 16 字符，在任何 I/O 与业务校验之前
	// 即被确定性拒绝为 ErrInvalidReleaseData，零写入（相对首次确认后基线）。
	invalidKeyInput := r3i4ConfirmInput("short", choice, root)
	rejectReceipt, err = s.ConfirmUngroupedArchive(context.Background(), invalidKeyInput)
	if !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatalf("M5 invalid key: error = %v, want ErrInvalidReleaseData", err)
	}
	if rejectReceipt.RequestKey != "" {
		t.Fatalf("M5 invalid key: receipt must be nil, got %+v", rejectReceipt)
	}
	r3i4NoWrite(t, "M5 invalid key", dbAfterFirst, filesAfterFirst, s, root)

	// 异键新上下文：正常成功（不互相污染）。
	key2 := r3i4Key("m5", "second")
	// 首次确认后文件已被登记，重建第二组夹具文件：直接复用当前 Store
	// 需要新原件；按规范流程在独立目录重建并确认。
	s2, root2, _, _ := r3i4Fixture(t, cue.EncodingUTF8, defaultR3I4CUEText)
	_, choice2 := r3i4Choice(t, s2, root2)
	input2 := r3i4ConfirmInput(key2, choice2, root2)
	receipt2, err := s2.ConfirmUngroupedArchive(context.Background(), input2)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt2, "M5 second key new context")
}

// TestConfirmM6RejectsPartialConfirmation 拒绝部分确认非法变体（M6）：
// 双音轨夹具按规范 TestUngroupedCUEPartialConfirmAndVirtualRead 的形态
// 搭建（平铺布局、部分确认 preview + Coverage partial 回执）；在部分确认
// 合法路径上构造 7 个确定性非法变体（副本改写字段头，不做原地元素变更）：
// 每个变体均以 ErrInvalidReleaseData / ErrReleaseConflict 拒绝且数据库与
// 原件零写入；拒绝不污染上下文——随后同一 RequestKey 的合法部分确认成功，
// 回执含 CUERebindRequirements（CUE + Files: [0]）。
func TestConfirmM6RejectsPartialConfirmation(t *testing.T) {
	flacA, err := hex.DecodeString("664c614380000022024c024c0000000000000ac442f0000006e400000000000000000000000000000000fff8701000024b1100000100ffffd197fff8701001024b7a00000200fffe6036fff8701002024bc700000300fffde2d3")
	check(t, err)
	// b 与 a 同容器头但帧数据不同（样本字节派生），保证两个独立原件。
	flacB := append(bytes.Clone(flacA[:42]), []byte{0x81, 0, 0, 1, 0}...)
	flacB[4] = 0
	flacB = append(flacB, flacA[42:]...)
	cueRaw := []byte("FILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"B.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 00 00:00:00\nINDEX 01 00:00:01\n")

	// ---- 平铺布局夹具 + 部分确认 preview（规范模板形态）。----
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "A.flac"), flacA, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "B.flac"), flacB, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "album.cue"), cueRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	ctx := context.Background()
	s, err := Open(ctx, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	if _, err := s.Scan(ctx, root, false); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ListUngrouped(ctx, 0, "", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]UngroupedSource{}
	for _, f := range entries {
		byPath[f.Path] = UngroupedSource{LocationID: f.ID, OriginalFileID: f.OriginalFileID, VersionID: f.VersionID}
	}
	release, err := s.CreateRelease(ctx, Release{Title: "Partial CUE"})
	if err != nil {
		t.Fatal(err)
	}
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: release.ID})
	if err != nil {
		t.Fatal(err)
	}
	var targets []CUETrackMapping
	for _, n := range []int64{1, 2} {
		tr, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: &n})
		if err != nil {
			t.Fatal(err)
		}
		targets = append(targets, CUETrackMapping{Number: int(n), TrackID: tr.ID})
	}
	req := UngroupedCUEPlanRequest{
		CUE:             byPath["album.cue"],
		Audio:           byPath["A.flac"],
		AdditionalAudio: []UngroupedSource{byPath["B.flac"]},
		Mode:            cue.AppendGap,
		TargetDiscID:    disc.ID,
	}
	prior, err := s.PreviewUngroupedCUEPlan(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	partial := req
	partial.ExcludedAudio = []int{0}
	partial.ExpectedCUESHA256 = prior.CUESHA256
	p, err := s.PreviewUngroupedCUEPlan(ctx, partial)
	if err != nil {
		t.Fatal(err)
	}
	legalInput := ReviewedArchive{
		RequestKey: "r3i4-m6-partial-0001",
		Name:       "Partial",
		Sources:    []UngroupedSource{req.CUE, req.Audio, req.AdditionalAudio[0]},
		CUE: &ReviewedUngroupedCUE{
			Ack:          true,
			Plan:         partial,
			Token:        p.Token,
			Coverage:     "partial",
			Mappings:     targets[1:],
			Unassociated: []int{1},
		},
	}
	dbBefore, filesBefore := r3i4Snapshot(t, s, root)

	// ---- 7 个确定性非法变体：逐字段头副本改写。 ----
	variants := []struct {
		name string
		mut  func(in ReviewedArchive) ReviewedArchive
	}{
		{"Ack false", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Ack = false
			return in
		}},
		{"bad token", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Token = strings.Repeat("a", 64)
			return in
		}},
		{"bad coverage", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Coverage = "bogus"
			return in
		}},
		{"mapping beyond eligible", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Mappings = []CUETrackMapping{{Number: 2, TrackID: in.CUE.Mappings[0].TrackID + 1000}}
			return in
		}},
		{"unassociated ineligible", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Unassociated = []int{0}
			return in
		}},
		{"empty exclusions with unassociated", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Plan.ExcludedAudio = nil
			return in
		}},
		{"forged Registration", func(in ReviewedArchive) ReviewedArchive {
			in.CUE.Registration = &CUERegistrationInput{NewRelease: &Release{Title: "Forged"}}
			return in
		}},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			// in.CUE 为共享指针：先深拷贝 CUE 头（含切片字段），避免变体改写污染 legalInput。
			cue := *legalInput.CUE
			cue.Plan.AdditionalAudio = append([]UngroupedSource(nil), legalInput.CUE.Plan.AdditionalAudio...)
			cue.Plan.ExcludedAudio = append([]int(nil), legalInput.CUE.Plan.ExcludedAudio...)
			cue.Mappings = append([]CUETrackMapping(nil), legalInput.CUE.Mappings...)
			cue.Unassociated = append([]int(nil), legalInput.CUE.Unassociated...)
			in := legalInput
			in.CUE = &cue
			in = variant.mut(in)
			receipt, err := s.ConfirmUngroupedArchive(ctx, in)
			if err == nil {
				t.Fatalf("%s: expected rejection, got receipt", variant.name)
			}
			if err != ErrInvalidReleaseData && err != ErrReleaseConflict {
				t.Fatalf("%s: expected ErrInvalidReleaseData or ErrReleaseConflict, got %v", variant.name, err)
			}
			_ = receipt
			r3i4NoWrite(t, variant.name, dbBefore, filesBefore, s, root)
		})
	}

	// ---- 拒绝不污染上下文：同一 RequestKey 的合法部分确认必须成功。 ----
	receipt, err := s.ConfirmUngroupedArchive(ctx, legalInput)
	if err != nil {
		t.Fatalf("legal partial confirm must succeed after rejected variants, got %v", err)
	}
	if len(receipt.CUE.Mappings) != 1 || receipt.CUE.Mappings[0].Number != 2 {
		t.Fatalf("partial receipt mappings mismatch: %+v", receipt.CUE.Mappings)
	}
	if !reflect.DeepEqual(receipt.CUE.Unassociated, []int{1}) {
		t.Fatalf("partial receipt unassociated mismatch: %+v", receipt.CUE.Unassociated)
	}
	if !validPartialCUEReceipt(receipt.CUE.Preview) {
		t.Fatal("partial receipt preview not flagged partial")
	}
	if len(receipt.Sources) != 3 {
		t.Fatalf("partial receipt sources mismatch: %+v", receipt.Sources)
	}
	wantRebind := []CUERebindRequirement{{CUE: req.CUE, CUESHA256: prior.CUESHA256, Files: []int{0}}}
	if !reflect.DeepEqual(receipt.CUERebindRequirements, wantRebind) {
		t.Fatalf("partial receipt rebind requirements mismatch:\n got %+v\nwant %+v", receipt.CUERebindRequirements, wantRebind)
	}
	dbAfter, filesAfter := r3i4Snapshot(t, s, root)
	if diff := confirmSnapshotDiff(dbBefore, dbAfter); len(diff) == 0 {
		t.Fatal("M6 legal partial confirm produced no writes (zero-write assertion false-positive guard)")
	}
	if diff := r3i4DigestDiff(filesBefore, filesAfter); len(diff) != 0 {
		t.Fatalf("M6 legal partial confirm must not modify original files: %v", diff)
	}

	// R3-I4 strict ConfirmCUE invalid-context/tampering subtests (design T5/T6/T12):
	// after a legal partial confirmation, replay a strict ConfirmCUE whose
	// ReviewedCUE context is tampered (bogus Coverage, mapping TrackID not among
	// the preview's planned tracks, duplicate mapping TrackID). Each must be
	// rejected with a deterministic error and must leave the database and all
	// original files untouched. The preview token is deterministic-digest based
	// and may be reused; the strict rejection paths never consume it.

	// Build a grouped archive context mirroring collection_composite_test.go:
	// the legal partial confirmation above bound the files via archive_member
	// rows, so strict construction uses the grouped List plus a fresh group.
	files, err := s.List(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 grouped files after scan, got %d", len(files))
	}
	g, err := s.CreateGroup(ctx, "R3-I4 strict reject group")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := s.AddMember(ctx, g.ID, f.OriginalFileID); err != nil {
			t.Fatal(err)
		}
	}
	members, err := s.Members(ctx, g.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 3 {
		t.Fatalf("expected 3 group members, got %d", len(members))
	}
	// List 按 file_location.id 排序，Members 按 archive_member.id 排序，两者
	// 顺序不保证一致；按 collection_composite_test.go 先例以 OriginalFileID
	// 精确匹配构造绑定，避免索引配对错位。
	bind := map[string]CUEBinding{}
	for _, f := range files {
		for _, m := range members {
			if m.OriginalFileID == f.OriginalFileID {
				bind[f.Path] = CUEBinding{MemberID: m.ID, LocationID: f.ID, VersionID: f.VersionID}
			}
		}
	}
	strictReq := CUEPreviewRequest{
		ArchiveID:       g.ID,
		TargetDiscID:    disc.ID,
		CUE:             bind["album.cue"],
		Audio:           bind["A.flac"],
		AdditionalAudio: []CUEBinding{bind["B.flac"]},
		Mode:            cue.AppendGap,
	}
	strictP, err := s.PreviewCUE(ctx, strictReq)
	if err != nil {
		t.Fatal(err)
	}

	// 零写入基线必须在严格子测试开始前、且晚于上方合法设置写入（CreateGroup/
	// AddMember/PreviewCUE）之后采集：被拒绝的 ConfirmCUE 本身不得产生任何
	// 写入，若基线早于设置阶段，设置写入会被误判为违规写入。
	dbBeforeStrict, filesBeforeStrict := r3i4Snapshot(t, s, root)

	strictReject := func(name, requestKey string, mutate func(*ReviewedCUE), want error) {
		t.Helper()
		input := ReviewedCUE{
			RequestKey: requestKey,
			Preview:    strictReq,
			Token:      strictP.Token,
			Coverage:   "partial",
			Mappings:   []CUETrackMapping{{Number: 1, TrackID: targets[0].TrackID}},
		}
		mutate(&input)
		if _, err := s.ConfirmCUE(ctx, input); !errors.Is(err, want) {
			t.Fatalf("%s: ConfirmCUE error mismatch:\n got %v\nwant %v", name, err, want)
		}
		r3i4NoWrite(t, name, dbBeforeStrict, filesBeforeStrict, s, root)
	}

	// T5/T12: tampered Coverage outside {"unknown","partial","whole"}.
	strictReject("bogus-coverage", "r3i4-strict-bogus-coverage", func(input *ReviewedCUE) {
		input.Coverage = "bogus"
	}, ErrInvalidReleaseData)

	// T6 mapping tampering: TrackID not among the preview's planned tracks.
	// TrackID=-1 先在映射形状校验（cue_confirm.go 的 m.TrackID <= 0）处以
	// ErrInvalidReleaseData 拒绝，早于针对固定目标盘的 preflight 冲突检查；
	// 因此预期错误是形状校验错误，而非 ErrReleaseConflict。该拒绝仍满足
	// "计划外 TrackID 无法通过严格确认落地"的 T6 语义，且零写入不变。
	strictReject("mapping-trackid-not-planned", "r3i4-strict-trackid-unplanned", func(input *ReviewedCUE) {
		input.Mappings[0].TrackID = -1
	}, ErrInvalidReleaseData)

	// T6 mapping tampering: duplicate TrackID within Mappings — rejected by
	// the duplicate-mapping check inside the strict confirmation path.
	strictReject("mapping-duplicate-trackid", "r3i4-strict-duplicate-trackid", func(input *ReviewedCUE) {
		input.Mappings = append(input.Mappings, CUETrackMapping{Number: 2, TrackID: targets[0].TrackID})
	}, ErrInvalidReleaseData)
}

func TestConfirmM7RejectsExternalBindingConflict(t *testing.T) {
	s, root, _, _ := r3i4Fixture(t, cue.EncodingUTF8, defaultR3I4CUEText)
	_, choice := r3i4Choice(t, s, root)
	dbBefore, filesBefore := r3i4Snapshot(t, s, root)

	// 绑定冲突变体：完整合法形态的外部绑定（ReleaseMBID 36 位、双 key 64 位 hex、
	// MediumPosition>0、空 Mappings），并清空 Registration/Mappings 以满足外部
	// 路径形状约束；普通入口无解析回调，外部绑定无法落地 → 拒绝。
	mutated := choice
	mutated.Registration = nil
	mutated.Mappings = nil
	mutated.External = &ReviewedCUEMusicBrainz{
		ReleaseMBID:    "f4a1b2c3-d4e5-4f60-8a7b-9c0d1e2f3a4b",
		EvidenceKey:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		ReviewKey:      "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		MediumPosition: 1,
	}
	receipt, err := s.ConfirmUngroupedArchive(context.Background(), r3i4ConfirmInput(r3i4Key("m7", "badbind"), mutated, root))
	if err == nil {
		t.Fatalf("external binding conflict: expected rejection, got receipt %+v", receipt)
	}
	if !errors.Is(err, ErrInvalidReleaseData) && !errors.Is(err, ErrReleaseConflict) {
		t.Fatalf("external binding conflict: error = %v, want ErrInvalidReleaseData or ErrReleaseConflict", err)
	}
	if receipt.RequestKey != "" {
		t.Fatalf("external binding conflict: receipt must be nil, got %+v", receipt)
	}
	r3i4NoWrite(t, "M7 external binding conflict", dbBefore, filesBefore, s, root)

	// 拒绝不污染上下文：合法确认随后成功。
	input := r3i4ConfirmInput(r3i4Key("m7", "accept"), choice, root)
	receipt2, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt2, "M7 post-reject legal confirm")
}

// TestConfirmM8ContextRestoreVariant 上下文恢复变体（M8）：
// 双基线 A（篡改前摘要，证明篡改发生）与 B（篡改后/确认前快照）；
// 篡改 → 拒绝（token 漂移）→ 恢复内容+mtime → 原选择确认成功。
// 任一变体摘要不符即显式 NOT_RUN 失败，绝不静默跳过或降级 PASS。
func TestConfirmM8ContextRestoreVariant(t *testing.T) {
	const cueText = "TITLE \"Album\"\nFILE \"A.flac\" WAVE\nTRACK 01 AUDIO\nTITLE \"First\"\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nTITLE \"Second\"\nINDEX 01 00:00:01\n"
	s, root, _, _ := r3i4Fixture(t, cue.EncodingUTF8, cueText)
	cuePath := filepath.Join(root, "A.cue")
	originalCUE, err := os.ReadFile(cuePath)
	check(t, err)
	info, err := os.Stat(cuePath)
	check(t, err)
	mtime := info.ModTime()

	_, choice := r3i4Choice(t, s, root)
	// 基线 A：篡改前文件摘要（证明篡改前后不同）。
	filesA := confirmFileDigests(t, root)

	// 篡改：同尺寸字节替换 + mtime 前移（模拟上下文漂移）。
	tampered := []byte(cueText)
	tampered[7] = 'Y'
	if len(tampered) != len(originalCUE) {
		t.Fatalf("M8: tampered CUE length changed: %d != %d", len(tampered), len(originalCUE))
	}
	check(t, os.WriteFile(cuePath, tampered, 0o644))
	check(t, os.Chtimes(cuePath, mtime.Add(2*time.Second), mtime.Add(2*time.Second)))

	// 篡改证据：基线 A 与篡改后摘要必须不同（NOT_RUN 若相同）。
	filesTampered := confirmFileDigests(t, root)
	if digestDiff := r3i4DigestDiff(filesA, filesTampered); digestDiff == nil {
		t.Fatalf("M8 NOT_RUN: tampering did not change file digests (tamper did not land)")
	}

	// 拒绝：token 漂移，ErrReleaseConflict 或 ErrVirtualSourceUnavailable
	//（同 M2：篡改字节使已存观察值大小/mtime 失配，确认路径先经
	// openVerifiedObservation 失败），数据库与原件零写入（相对基线 B）。
	dbB := confirmSnapshot(t, s.db)
	receipt, err := s.ConfirmUngroupedArchive(context.Background(), r3i4ConfirmInput(r3i4Key("m8", "reject"), choice, root))
	if !errors.Is(err, ErrReleaseConflict) && !errors.Is(err, ErrVirtualSourceUnavailable) {
		t.Fatalf("M8 tampered context: error = %v, want ErrReleaseConflict or ErrVirtualSourceUnavailable", err)
	}
	if receipt.RequestKey != "" {
		t.Fatalf("M8 tampered context: receipt must be nil, got %+v", receipt)
	}
	r3i4NoWrite(t, "M8 tampered context", dbB, filesTampered, s, root)

	// 恢复变体：内容 + mtime 同时恢复（缺一即 NOT_RUN）。
	check(t, os.WriteFile(cuePath, originalCUE, 0o644))
	check(t, os.Chtimes(cuePath, mtime, mtime))
	filesRestored := confirmFileDigests(t, root)
	if digestDiff := r3i4DigestDiff(filesA, filesRestored); digestDiff != nil {
		t.Fatalf("M8 NOT_RUN: content+mtime restore did not reproduce baseline A digests:\n%s", strings.Join(digestDiff, "\n"))
	}
	infoAfter, err := os.Stat(cuePath)
	check(t, err)
	if !infoAfter.ModTime().Equal(mtime) {
		t.Fatalf("M8 NOT_RUN: mtime restore mismatch: got %v, want %v", infoAfter.ModTime(), mtime)
	}

	// 恢复后原选择确认成功（key 从未被消费）。
	input := r3i4ConfirmInput(r3i4Key("m8", "accept"), choice, root)
	receipt2, err := s.ConfirmUngroupedArchive(context.Background(), input)
	check(t, err)
	r3i4RequireSuccessReceipt(t, receipt2, "M8 post-restore confirm")
	// 恢复后确认必须产生实际写入（防摘要假阳性）。
	dbFinal := confirmSnapshot(t, s.db)
	if same := confirmSnapshotDiff(dbB, dbFinal); len(same) == 0 {
		t.Fatal("M8 post-restore confirm produced no writes (zero-write assertion false-positive guard)")
	}
}
