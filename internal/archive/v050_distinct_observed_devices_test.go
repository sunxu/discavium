package archive

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// 真实不同文件系统的观察键正例；不声称物理设备或独立故障域已验证。
func TestV050DistinctObservedDevices(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_DISTINCT_OBSERVED_DEVICES") != "1" {
		t.Skip("明确启用不同文件系统隔离验收")
	}
	ctx := t.Context()
	a := t.TempDir()
	other, err := os.MkdirTemp("/dev/shm", "discavium-v050-evidence-")
	check(t, err)
	defer os.RemoveAll(other)
	b := filepath.Join(other, "source")
	check(t, os.Mkdir(b, 0700))
	for _, root := range []string{a, b} {
		check(t, os.WriteFile(filepath.Join(root, "copy.log"), []byte("retained evidence"), 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	for _, root := range []string{a, b} {
		_, err = s.Scan(ctx, root, false)
		check(t, err)
	}
	rows, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	left, err := s.VerifyFile(ctx, rows[0].ID)
	check(t, err)
	right, err := s.VerifyFile(ctx, rows[1].ID)
	check(t, err)
	p, err := s.CompareVerifiedCopies(ctx, left.ID, right.ID)
	check(t, err)
	if !p.Confirmable || !p.DomainDeclarationAllowed || p.DeviceObservation != "distinct_observed_devices" || p.IndependentFaultDomain != "unknown" || p.CurrentHealth != "not_verified" || p.Bytes != "equal_at_verification" {
		t.Fatal("不同观察设备不证明物理独立", p)
	}
	in := ReviewedCopyConfirmation{RequestKey: "distinct-observed-devices-test", LeftID: left.ID, RightID: right.ID, Token: p.Token, Confirmed: true, DomainNote: "合成验收人工声明字段；不证明实际物理故障域"}
	epoch := readProjectionTestEpoch(t, s.db, 0)
	out, err := s.ConfirmVerifiedCopies(ctx, in)
	check(t, err)
	if out.DomainNote != in.DomainNote || out.Preview.IndependentFaultDomain != "unknown" || out.Preview.CurrentHealth != "not_verified" {
		t.Fatal(out)
	}
	replay, err := s.ConfirmVerifiedCopies(ctx, in)
	check(t, err)
	if !reflect.DeepEqual(out, replay) || readProjectionTestEpoch(t, s.db, 0) != epoch {
		t.Fatal("重放或纯证据影响投影")
	}
	if err := os.Rename(b, b+"-hidden"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := os.Stat(b + "-hidden"); err == nil {
			check(t, os.Rename(b+"-hidden", b))
		}
	}()
	availability, err := s.CheckAvailability(ctx, right.LocationID)
	check(t, err)
	if availability.CheckReason != "root_path_not_visible" || availability.CurrentCheck == "missing_at_check" || availability.VersionID != right.VersionID {
		t.Fatal("根不可见不能判定丢失", availability)
	}
	check(t, os.Mkdir(b, 0700))
	if _, err := s.ScanRegistered(ctx, rows[1].StorageID, false); err == nil {
		t.Fatal("替换根被接受")
	}
	stale, err := s.CopyConfirmationStatus(ctx, out.ID)
	check(t, err)
	if stale.State != "registration_stale" || !reflect.DeepEqual(stale.Confirmation, out) {
		t.Fatal("历史确认不应覆盖或复活", stale)
	}
	check(t, os.Remove(b))
	check(t, os.Rename(b+"-hidden", b))
	backup, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	external := filepath.Join(other, "external-backup")
	check(t, os.Mkdir(external, 0700))
	for _, name := range []string{"manifest.json", "discavium.db"} {
		data, err := os.ReadFile(filepath.Join(backup, name))
		check(t, err)
		check(t, os.WriteFile(filepath.Join(external, name), data, 0600))
	}
	verified, err := VerifyBackup(ctx, external)
	check(t, err)
	if verified != manifest {
		t.Fatal("复制备份清单不一致", verified)
	}
	restoredDir, err := RestoreBackup(ctx, external, t.TempDir())
	check(t, err)
	restored, err := Open(ctx, restoredDir)
	check(t, err)
	defer restored.Close()
	state, err := restored.CopyConfirmationStatus(ctx, out.ID)
	check(t, err)
	if !reflect.DeepEqual(state, stale) {
		t.Fatal("异文件系统备份恢复丢失历史", state)
	}
	if err := s.EndCopyConfirmation(ctx, out.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.ConfirmVerifiedCopies(ctx, in)
	check(t, err)
	ended, err := s.CopyConfirmationStatus(ctx, out.ID)
	check(t, err)
	if ended.State != "ended" {
		t.Fatal("历史复活", ended)
	}
	bad := in
	bad.RequestKey = "distinct-device-stale-test"
	if _, err := s.ConfirmVerifiedCopies(ctx, bad); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("陈旧证据仍可确认", err)
	}
	for _, root := range []string{a, b} {
		data, err := os.ReadFile(filepath.Join(root, "copy.log"))
		check(t, err)
		if string(data) != "retained evidence" {
			t.Fatal("原件变化")
		}
	}
	t.Log("V050_DISTINCT_OBSERVED_DEVICES_PASS actual_distinct_observations=true domain_note_only=true health_unknown=true root_unavailable_distinct=true replaced_root_rejected=true stale=true replay=true external_backup_restore=true source_unchanged=true physical_fault_domain=NOT_RUN")
}
