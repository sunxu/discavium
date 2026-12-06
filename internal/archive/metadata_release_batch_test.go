package archive

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestCrossReleaseMetadataBatch(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	check(t, err)
	defer s.Close()
	a, err := s.CreateRelease(ctx, Release{Title: "Same title", Label: mbTestPtr("Old A")})
	check(t, err)
	b, err := s.CreateRelease(ctx, Release{Title: "Same title", Label: mbTestPtr("Old B")})
	check(t, err)
	untouched, err := s.CreateRelease(ctx, Release{Title: "Same title", Label: mbTestPtr("Other")})
	check(t, err)
	disc, err := s.CreateDisc(ctx, Disc{ReleaseID: a.ID, Number: mbTestPtr(int64(1))})
	check(t, err)
	track, err := s.CreateReleaseTrack(ctx, ReleaseTrack{DiscID: disc.ID, Number: mbTestPtr(int64(1)), Title: mbTestPtr("Track")})
	check(t, err)
	request := ReleaseBatchRequest{ReleaseIDs: []int64{b.ID, a.ID}, Field: "label", Operation: "set", Value: json.RawMessage(`"Unified label"`)}
	p, err := s.PreviewReleaseBatch(ctx, request)
	check(t, err)
	if p.ObjectCount != 4 || p.ChangedCount != 4 || len(p.Items) != 2 || p.Items[0].Release.ID != a.ID || len(p.Token) != 64 {
		t.Fatal(p)
	}
	assertLabel := func(store *Store, id int64, want string) {
		t.Helper()
		r, err := store.Release(ctx, id)
		check(t, err)
		if r.Label == nil || *r.Label != want {
			t.Fatal(r, want)
		}
	}
	assertLabel(s, a.ID, "Old A")
	assertLabel(s, b.ID, "Old B")
	input := ReleaseBatchConfirm{RequestKey: "release-batch-stale-key", Token: p.Token, Request: request}
	b.Label = mbTestPtr("Changed")
	check(t, s.UpdateRelease(ctx, b))
	b.Label = mbTestPtr("Old B")
	check(t, s.UpdateRelease(ctx, b))
	if _, err := s.ConfirmReleaseBatch(ctx, input); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("旧审核令牌被接受", err)
	}
	assertLabel(s, a.ID, "Old A")
	p, err = s.PreviewReleaseBatch(ctx, request)
	check(t, err)
	input.RequestKey, input.Token = "release-batch-accepted-key", p.Token
	receipt, err := s.ConfirmReleaseBatch(ctx, input)
	check(t, err)
	if len(receipt.Members) != 2 {
		t.Fatal(receipt)
	}
	for _, member := range receipt.Members {
		if member.Parent == nil || member.ReleaseBatchID == nil || *member.ReleaseBatchID != receipt.ID {
			t.Fatal(member)
		}
		if _, err := s.RestoreMetadataBatch(ctx, member.ReleaseID, member.ID); !errors.Is(err, ErrReleaseConflict) {
			t.Fatal("允许部分恢复", err)
		}
	}
	assertLabel(s, a.ID, "Unified label")
	assertLabel(s, b.ID, "Unified label")
	assertLabel(s, untouched.ID, "Other")
	effective, err := s.EffectiveMetadata(ctx, "track", track.ID)
	check(t, err)
	found := false
	for _, field := range effective.Fields {
		if field.Field == "label" && string(field.Value) == `"Unified label"` && field.Inherited && field.OwnerID == a.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("继承没有沿用单发行投影", effective)
	}
	again, err := s.ConfirmReleaseBatch(ctx, input)
	check(t, err)
	if !reflect.DeepEqual(receipt, again) {
		t.Fatal("确认重放不一致")
	}
	restored, err := s.RestoreReleaseBatch(ctx, receipt.ID)
	check(t, err)
	if restored.RestoredAt == nil || restored.Members[0].RestoredAt == nil || restored.Members[1].RestoredAt == nil {
		t.Fatal(restored)
	}
	assertLabel(s, a.ID, "Old A")
	assertLabel(s, b.ID, "Old B")
	replayed, err := s.RestoreReleaseBatch(ctx, receipt.ID)
	check(t, err)
	if !reflect.DeepEqual(restored, replayed) {
		t.Fatal("恢复重放不一致")
	}
	p, err = s.PreviewReleaseBatch(ctx, request)
	check(t, err)
	input.RequestKey, input.Token = "release-batch-conflict-key", p.Token
	second, err := s.ConfirmReleaseBatch(ctx, input)
	check(t, err)
	b.Label = mbTestPtr("Later manual")
	check(t, s.UpdateRelease(ctx, b))
	if _, err := s.RestoreReleaseBatch(ctx, second.ID); !errors.Is(err, ErrReleaseConflict) {
		t.Fatal("恢复覆盖后改", err)
	}
	assertLabel(s, a.ID, "Unified label")
	assertLabel(s, b.ID, "Later manual")
	current, err := s.ReleaseBatchReceipt(ctx, second.ID)
	check(t, err)
	if current.RestoredAt != nil || current.Members[0].RestoredAt != nil {
		t.Fatal("失败恢复留下部分结果", current)
	}
	replayed, err = s.ConfirmReleaseBatch(ctx, input)
	check(t, err)
	assertLabel(s, b.ID, "Later manual")
	if !reflect.DeepEqual(replayed, current) {
		t.Fatal("重放改变后来修改")
	}
	for _, bad := range []ReleaseBatchRequest{
		{ReleaseIDs: []int64{a.ID, a.ID}, Field: "label", Operation: "set", Value: request.Value},
		{ReleaseIDs: []int64{a.ID}, Field: "title", Operation: "set", Value: request.Value},
		{ReleaseIDs: []int64{a.ID}, Field: "release_date", Operation: "set", Value: json.RawMessage(`"2020-99"`)},
		{ReleaseIDs: make([]int64, MaxReleaseBatchReleases+1), Field: "label", Operation: "set", Value: request.Value},
	} {
		if _, err := s.PreviewReleaseBatch(ctx, bad); !errors.Is(err, ErrInvalidReleaseData) {
			t.Fatal("无效集合通过", bad, err)
		}
	}
	backup, _, err := s.CreateBackup(ctx)
	check(t, err)
	dir, err := RestoreBackup(ctx, backup, t.TempDir())
	check(t, err)
	rs, err := Open(ctx, dir)
	check(t, err)
	defer rs.Close()
	saved, err := rs.ReleaseBatchReceipt(ctx, receipt.ID)
	check(t, err)
	if !reflect.DeepEqual(saved, restored) {
		t.Fatal("恢复丢失集合凭据", saved)
	}
	assertLabel(rs, untouched.ID, "Other")
	t.Log("N04_RELEASE_BATCH_CORE_PASS explicit_set=true read_only=true stale_rejected=true atomic_confirm=true atomic_restore=true later_manual_protected=true child_restore_rejected=true inherited=true replay=true backup=true")
}
