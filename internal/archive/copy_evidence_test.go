package archive

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestVerifiedCopyComparison(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	a, b, c, d := filepath.Join(root, "a.log"), filepath.Join(root, "b.log"), filepath.Join(root, "c.log"), filepath.Join(root, "d.log")
	check(t, os.WriteFile(a, []byte("one"), 0600))
	check(t, os.Link(a, b))
	check(t, os.WriteFile(c, []byte("one"), 0600))
	check(t, os.WriteFile(d, []byte("two"), 0600))
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	scan, err := s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 4 {
		t.Fatal("夹具登记数", files)
	}
	ids := map[string]int64{}
	locations := map[string]int64{}
	for _, file := range files {
		v, err := s.VerifyFile(ctx, file.ID)
		check(t, err)
		ids[file.Path], locations[file.Path] = v.ID, file.ID
	}
	before := readProjectionTestEpoch(t, s.db, 0)
	// 一次明确查询仅返回当前同字节位置，不重复列出同一位置的历史。
	latest, err := s.VerifyFile(ctx, locations["c.log"])
	check(t, err)
	firstPage, err := s.ListVerifiedCopyCandidates(ctx, ids["a.log"], 0, 1)
	check(t, err)
	if len(firstPage) != 1 || firstPage[0].RelativePath != "b.log" || !firstPage[0].SameObservedKey {
		t.Fatal("硬链接证据未正确区分", firstPage)
	}
	secondPage, err := s.ListVerifiedCopyCandidates(ctx, ids["a.log"], firstPage[0].LocationID, 1)
	check(t, err)
	if len(secondPage) != 1 || secondPage[0].RelativePath != "c.log" || secondPage[0].SameObservedKey || secondPage[0].ID != latest.ID {
		t.Fatal("不同文件及最新证据未正确返回", secondPage)
	}
	lastPage, err := s.ListVerifiedCopyCandidates(ctx, ids["a.log"], secondPage[0].LocationID, 1)
	check(t, err)
	if len(lastPage) != 0 {
		t.Fatal("同位置、不同字节或历史重复", lastPage)
	}
	if readProjectionTestEpoch(t, s.db, 0) != before {
		t.Fatal("只读候选查询影响投影")
	}
	if _, err := s.ListVerifiedCopyCandidates(ctx, ids["a.log"], 0, 501); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("超限未拒绝", err)
	}
	for _, tc := range []struct {
		left, right, bytes, identity string
	}{
		{"a.log", "b.log", "equal_at_verification", "same_observed_key"},
		{"a.log", "c.log", "equal_at_verification", "distinct_observed_keys"},
		{"a.log", "d.log", "different", "distinct_observed_keys"},
	} {
		p, err := s.CompareVerifiedCopies(ctx, ids[tc.left], ids[tc.right])
		check(t, err)
		if p.Bytes != tc.bytes || p.IdentityObservation != tc.identity || p.DeviceObservation != "same_observed_device" || p.IndependentFaultDomain != "unknown" || p.CurrentHealth != "not_verified" || !p.Left.CurrentRegistration || !p.Right.CurrentRegistration {
			t.Fatal("字节、身份、故障域混淆", p)
		}
	}
	v, err := s.VerifyFile(ctx, locations["a.log"])
	check(t, err)
	if _, err := s.CompareVerifiedCopies(ctx, ids["a.log"], v.ID); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("同位置历史不能冒充副本", err)
	}
	// 人工确认只保存两份实际固定证据；同设备不同文件可以记录，但不能声明独立故障域。
	preview, err := s.CompareVerifiedCopies(ctx, ids["a.log"], ids["c.log"])
	check(t, err)
	if !preview.Confirmable || preview.DomainDeclarationAllowed || len(preview.Token) != 64 {
		t.Fatal("同设备不同文件确认资格错误", preview)
	}
	in := ReviewedCopyConfirmation{RequestKey: "copy-confirmation-1", LeftID: preview.Left.ID, RightID: preview.Right.ID, Token: preview.Token, Confirmed: true}
	declared := in
	declared.DomainNote = "不同故障域"
	if _, err = s.ConfirmVerifiedCopies(ctx, declared); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("同设备可声明独立故障域", err)
	}
	alias, err := s.CompareVerifiedCopies(ctx, ids["a.log"], ids["b.log"])
	check(t, err)
	if alias.Confirmable {
		t.Fatal("硬链接被当不同文件", alias)
	}
	invalid := in
	invalid.RightID, invalid.Token = alias.Right.ID, alias.Token
	if _, err = s.ConfirmVerifiedCopies(ctx, invalid); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("硬链接确认通过", err)
	}
	invalid = in
	invalid.Confirmed = false
	if _, err = s.ConfirmVerifiedCopies(ctx, invalid); !errors.Is(err, ErrInvalidReleaseData) {
		t.Fatal("未明确确认可写入", err)
	}
	if rows, err := s.CopyConfirmations(ctx, 0, 10); err != nil || len(rows) != 0 {
		t.Fatal("拒绝操作产生记录", rows, err)
	}
	factsBefore := readProjectionTestEpoch(t, s.db, 0)
	receipt, err := s.ConfirmVerifiedCopies(ctx, in)
	check(t, err)
	if receipt.ID <= 0 || receipt.DomainNote != "" || receipt.Preview.CurrentHealth != "not_verified" || receipt.Preview.IndependentFaultDomain != "unknown" {
		t.Fatal("保存事实混淆", receipt)
	}
	replayed, err := s.ConfirmVerifiedCopies(ctx, in)
	check(t, err)
	if !reflect.DeepEqual(replayed, receipt) {
		t.Fatal("同键重放不同", replayed)
	}
	rev, err := s.CompareVerifiedCopies(ctx, ids["c.log"], ids["a.log"])
	check(t, err)
	reverse := ReviewedCopyConfirmation{RequestKey: "copy-confirmation-2", LeftID: rev.Left.ID, RightID: rev.Right.ID, Token: rev.Token, Confirmed: true}
	if _, err = s.ConfirmVerifiedCopies(ctx, reverse); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("反向重复记录", err)
	}
	current, err := s.CopyConfirmationStatus(ctx, receipt.ID)
	check(t, err)
	if current.State != "registration_matches" || !reflect.DeepEqual(current.Confirmation, receipt) {
		t.Fatal("确认状态错误", current)
	}
	if readProjectionTestEpoch(t, s.db, 0) != factsBefore {
		t.Fatal("副本确认导致虚拟投影失效")
	}
	for _, table := range []string{"archive", "archive_release_link", "track_asset_link"} {
		var count int
		check(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		if count != 0 {
			t.Fatal("副本确认推导业务关系", table, count)
		}
	}
	otherPreview, err := s.CompareVerifiedCopies(ctx, v.ID, ids["c.log"])
	check(t, err)
	if !otherPreview.Confirmable {
		t.Fatal("第二组确认前证据无效", otherPreview)
	}
	// 相同 stat 的修改不会由只读对照冒充重新验证；冲突后的记录必须失去当前资格。
	info, err := os.Stat(c)
	check(t, err)
	check(t, os.WriteFile(c, []byte("two"), 0600))
	check(t, os.Chtimes(c, info.ModTime(), info.ModTime()))
	conflict, err := s.VerifyFile(ctx, locations["c.log"])
	if !errors.Is(err, ErrContentConflict) {
		t.Fatal("未观察到字节冲突", err)
	}
	remaining, err := s.ListVerifiedCopyCandidates(ctx, ids["a.log"], 0, 10)
	check(t, err)
	if len(remaining) != 1 || remaining[0].RelativePath != "b.log" {
		t.Fatal("冲突证据仍列为当前候选", remaining)
	}
	if _, err := s.ListVerifiedCopyCandidates(ctx, ids["c.log"], 0, 10); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧起点未拒绝", err)
	}
	t.Log("V050_COPY_CANDIDATES_PASS equal_bytes=true paged=true alias_distinct=true latest_only=true conflict_excluded=true read_only=true")
	p, err := s.CompareVerifiedCopies(ctx, ids["a.log"], conflict.ID)
	check(t, err)
	if p.Bytes != "unknown" || p.Right.CurrentRegistration || p.IdentityObservation != "unknown" || p.CurrentHealth != "not_verified" {
		t.Fatal("冲突仍被视为健康副本", p)
	}
	p, err = s.CompareVerifiedCopies(ctx, ids["a.log"], ids["c.log"])
	check(t, err)
	if p.Bytes != "equal_at_verification" || p.Right.CurrentRegistration || p.IndependentFaultDomain != "unknown" {
		t.Fatal("旧字节证据丢失或冒充当前", p)
	}
	stale, err := s.CopyConfirmationStatus(ctx, receipt.ID)
	check(t, err)
	if stale.State != "registration_stale" || !reflect.DeepEqual(stale.Confirmation, receipt) {
		t.Fatal("冲突后未失效或丢历史", stale)
	}
	// 不同证据对：先保留两条匹配的实际校验，冲突后旧审核不得确认。
	staleRequest := ReviewedCopyConfirmation{RequestKey: "copy-confirmation-3", LeftID: v.ID, RightID: ids["c.log"], Token: otherPreview.Token, Confirmed: true}
	if _, err = s.ConfirmVerifiedCopies(ctx, staleRequest); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧审核通过", err)
	}
	check(t, s.EndCopyConfirmation(ctx, receipt.ID))
	ended, err := s.CopyConfirmationStatus(ctx, receipt.ID)
	check(t, err)
	if ended.State != "ended" || ended.Confirmation.EndedAt == nil {
		t.Fatal("撤销状态错误", ended)
	}
	replayed, err = s.ConfirmVerifiedCopies(ctx, in)
	check(t, err)
	if !reflect.DeepEqual(replayed, receipt) {
		t.Fatal("撤销后的确认凭据不同", replayed)
	}
	again, err := s.CopyConfirmationStatus(ctx, receipt.ID)
	check(t, err)
	if !reflect.DeepEqual(ended, again) {
		t.Fatal("历史重放复活确认", again)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE copy_confirmation SET ended_at=NULL WHERE id=?", receipt.ID); err == nil {
		t.Fatal("SQL 层允许复活")
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, dir)
	check(t, err)
	defer restored.Close()
	saved, err := restored.CopyConfirmationStatus(ctx, receipt.ID)
	check(t, err)
	if !reflect.DeepEqual(saved, ended) {
		t.Fatal("备份丢失副本确认历史", saved)
	}
	t.Log("V050_COPY_CONFIRMATION_PASS explicit=true same_device_not_independent=true alias_rejected=true stale=true replay=true ended=true backup=true no_derived_links=true")
	check(t, os.Remove(b))
	_, err = s.ScanRegistered(ctx, scan.StorageID, false)
	check(t, err)
	p, err = s.CompareVerifiedCopies(ctx, ids["a.log"], ids["b.log"])
	check(t, err)
	if p.Right.CurrentRegistration || p.IdentityObservation != "unknown" || p.Bytes != "equal_at_verification" {
		t.Fatal("缺失后错误确认副本", p)
	}
	// 对照本身不写确认、归属或投影。上述真实扫描/冲突可合法改变代际，
	// 因此只比较最后一次只读对照前后的实际代际。
	last := readProjectionTestEpoch(t, s.db, 0)
	_, err = s.CompareVerifiedCopies(ctx, ids["a.log"], ids["d.log"])
	check(t, err)
	if readProjectionTestEpoch(t, s.db, 0) != last {
		t.Fatal("只读对照修改投影代际", before, last)
	}
	for name, expected := range map[string]string{"a.log": "one", "c.log": "two", "d.log": "two"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		check(t, err)
		if string(data) != expected {
			t.Fatal("对照修改原件", name)
		}
	}
	t.Log("V050_COPY_COMPARISON_PASS equal_bytes=true alias_key=true distinct_key=true conflict=true stale=true domain_unknown=true no_write=true")
}
