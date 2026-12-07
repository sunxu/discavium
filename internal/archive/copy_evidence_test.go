package archive

import (
	"errors"
	"os"
	"path/filepath"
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
	// 相同 stat 的修改不会由只读对照冒充重新验证；冲突后的记录必须失去当前资格。
	info, err := os.Stat(c)
	check(t, err)
	check(t, os.WriteFile(c, []byte("two"), 0600))
	check(t, os.Chtimes(c, info.ModTime(), info.ModTime()))
	conflict, err := s.VerifyFile(ctx, locations["c.log"])
	if !errors.Is(err, ErrContentConflict) {
		t.Fatal("未观察到字节冲突", err)
	}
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
