package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestVerificationBatch(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	for _, name := range []string{"a.log", "b.log"} {
		check(t, os.WriteFile(filepath.Join(root, name), []byte("abc"), 0600))
	}
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	files, err := s.List(ctx, 0, 100)
	check(t, err)
	if len(files) != 2 {
		t.Fatal(files)
	}
	a := VerificationTarget{files[0].ID, files[0].VersionID}
	b := VerificationTarget{files[1].ID, files[1].VersionID}
	for _, targets := range [][]VerificationTarget{nil, {a, a}, {{a.LocationID, 0}}, make([]VerificationTarget, MaxVerificationBatchFiles+1)} {
		if _, err = s.VerifyBatch(ctx, targets); !errors.Is(err, ErrInvalidVerificationBatch) {
			t.Fatal("无效集合未拒绝", err)
		}
	}
	stale := b
	stale.VersionID += 100
	result, err := s.VerifyBatch(ctx, []VerificationTarget{a, stale})
	check(t, err)
	if len(result.Items) != 2 || result.Items[0].State != "baseline" || result.Items[0].Verification == nil || result.Items[1].State != "stale_version" || result.Items[1].Verification != nil || result.ChargedBytes != 4 {
		t.Fatal(result)
	}
	result, err = s.VerifyBatch(ctx, []VerificationTarget{a, b})
	check(t, err)
	if result.Items[0].State != "match" || result.Items[1].State != "baseline" || result.ChargedBytes != 8 {
		t.Fatal(result)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	result, err = s.VerifyBatch(cancelled, []VerificationTarget{a, b})
	check(t, err)
	if result.ChargedBytes != 0 || result.Items[0].State != "not_attempted" || result.Items[1].State != "not_attempted" {
		t.Fatal(result)
	}
	remaining := int64(3)
	if _, err = s.verifyFile(ctx, a.LocationID, a.VersionID, &remaining); !errors.Is(err, ErrVerificationBudget) || remaining != 3 {
		t.Fatal("超预算仍读取", err, remaining)
	}
	s.verifyMu.Lock()
	_, singleErr := s.VerifyFile(ctx, a.LocationID)
	_, batchErr := s.VerifyBatch(ctx, []VerificationTarget{a})
	s.verifyMu.Unlock()
	if !errors.Is(singleErr, ErrVerificationBusy) || !errors.Is(batchErr, ErrVerificationBusy) {
		t.Fatal("并发槽未共享", singleErr, batchErr)
	}
	for i, file := range files {
		h, err := s.Verifications(ctx, file.ID, 0, 100)
		check(t, err)
		if len(h) != 2-i {
			t.Fatal("拒绝或取消产生额外证据", h)
		}
		raw, err := os.ReadFile(filepath.Join(root, file.Path))
		check(t, err)
		if string(raw) != "abc" {
			t.Fatal("原件变化")
		}
	}
	t.Log("V050_VERIFY_BATCH_PASS bounded=true fixed_version=true baseline_match=true cancelled=true budget=true shared_slot=true source_unchanged=true")
}
