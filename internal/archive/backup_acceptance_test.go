package archive

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// 复用现有真实样本业务夹具；只比较恢复前后实际虚拟字节，不再编码音频。
func acceptSampleBackup(t *testing.T, ctx context.Context, s *Store, receipt TagImportReceipt, metadata *sampleMetadataCheck, files []Entry) {
	t.Helper()
	// 仅在验收临时库模拟明确人工持有，不断言真实专辑的来源类型。
	old, err := s.ArchiveCollection(ctx, receipt.ArchiveID)
	check(t, err)
	holding, err := s.SetArchiveCollection(ctx, receipt.ArchiveID, CollectionUpdate{SourceKind: "unknown", CollectionState: "held", ExpectedRevision: &old.Revision})
	check(t, err)
	history, err := s.CollectionChanges(ctx, receipt.ArchiveID, 0, 100)
	check(t, err)
	collection, err := s.ReleaseCollection(ctx, receipt.ReleaseID)
	check(t, err)
	if len(history) != 1 || collection.HeldArchives != 1 || holding.SourceKind != "unknown" {
		t.Fatal("验收收藏事实不完整")
	}
	snap, err := s.PrepareVirtualSnapshot(ctx, []int64{receipt.ReleaseID})
	check(t, err)
	if snap.Stats().Ready != len(receipt.Sources) || len(snap.Issues()) != 0 {
		t.Fatal("备份前固定来源不完整")
	}
	digests := func(snap *VirtualSnapshot) map[string][32]byte {
		t.Helper()
		out := make(map[string][32]byte)
		for _, f := range snap.Files() {
			v, err := snap.Open(ctx, f.Path)
			check(t, err)
			h := sha256.New()
			n, err := io.Copy(h, io.NewSectionReader(v, 0, v.Size()))
			closeErr := v.Close()
			check(t, err)
			check(t, closeErr)
			if n != f.Size {
				t.Fatal("虚拟字节长度不符")
			}
			var sum [32]byte
			copy(sum[:], h.Sum(nil))
			out[f.Path] = sum
		}
		if snap.ResourceStats().ActiveHandles != 0 {
			t.Fatal("验收句柄未归还")
		}
		return out
	}
	before := digests(snap)
	links, err := s.ArchiveReleaseLinks(ctx, receipt.ReleaseID, 0, 100)
	check(t, err)
	dir, manifest, err := s.CreateBackup(ctx)
	check(t, err)
	verified, err := VerifyBackup(ctx, dir)
	check(t, err)
	if manifest != verified {
		t.Fatal("备份清单不一致")
	}
	parent := t.TempDir()
	target, err := RestoreBackup(ctx, dir, parent)
	check(t, err)
	restored, err := Open(ctx, target)
	check(t, err)
	defer restored.Close()
	gotFiles, err := restored.List(ctx, 0, 500)
	check(t, err)
	if !reflect.DeepEqual(files, gotFiles) {
		t.Fatal("恢复原件身份变化")
	}
	gotReceipt, err := restored.TagImportReceipt(ctx, receipt.ReleaseID)
	check(t, err)
	if !reflect.DeepEqual(receipt, gotReceipt) {
		t.Fatal("恢复录入来源凭据变化")
	}
	gotLinks, err := restored.ArchiveReleaseLinks(ctx, receipt.ReleaseID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(links, gotLinks) {
		t.Fatal("恢复档案关联历史变化")
	}
	for _, source := range receipt.Sources {
		a, err := s.TrackAssetLinks(ctx, source.TrackID, 0, 100)
		check(t, err)
		b, err := restored.TrackAssetLinks(ctx, source.TrackID, 0, 100)
		check(t, err)
		if !reflect.DeepEqual(a, b) {
			t.Fatal("恢复固定音频关联历史变化")
		}
	}
	metadata.verify(t, ctx, restored)
	restoredHolding, err := restored.ArchiveCollection(ctx, receipt.ArchiveID)
	check(t, err)
	restoredHistory, err := restored.CollectionChanges(ctx, receipt.ArchiveID, 0, 100)
	check(t, err)
	restoredCollection, err := restored.ReleaseCollection(ctx, receipt.ReleaseID)
	check(t, err)
	if restoredHolding != holding || !reflect.DeepEqual(history, restoredHistory) || !reflect.DeepEqual(collection, restoredCollection) {
		t.Fatal("恢复收藏事实、历史或统计变化")
	}
	rebuilt, err := restored.PrepareVirtualSnapshot(ctx, []int64{receipt.ReleaseID})
	check(t, err)
	if rebuilt.Stats().Recomputed != len(receipt.Sources) || rebuilt.ID() != snap.ID() || !reflect.DeepEqual(rebuilt.Files(), snap.Files()) || !reflect.DeepEqual(before, digests(rebuilt)) {
		t.Fatal("恢复后虚拟曲库重建或实际字节不符")
	}
	warm, err := restored.PrepareVirtualSnapshot(ctx, []int64{receipt.ReleaseID})
	check(t, err)
	if warm.Stats().Reused != len(receipt.Sources) {
		t.Fatal("恢复后精确属性不能复用")
	}
	original, err := s.PrepareVirtualSnapshot(ctx, []int64{receipt.ReleaseID})
	check(t, err)
	if original.ID() != snap.ID() || original.Stats().Reused != len(receipt.Sources) {
		t.Fatal("原管理库派生属性被恢复操作改变")
	}
	verified, err = VerifyBackup(ctx, dir)
	check(t, err)
	if verified != manifest {
		t.Fatal("恢复修改备份")
	}
}

func TestBackupVirtualRebuild(t *testing.T) {
	ctx := context.Background()
	root, data := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(root, "track.flac"), tagFixture(t, []string{"TITLE=fixture", "ALBUM=fixture album", "TRACKNUMBER=1", "DISCNUMBER=1"}), 0600))
	check(t, os.WriteFile(filepath.Join(root, "cover.png"), coverFixture(t, "png"), 0600))
	before, size, err := sampleSnapshot(root)
	check(t, err)
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 500)
	check(t, err)
	group, err := s.CreateGroup(ctx, "fixture archive")
	check(t, err)
	for _, f := range files {
		check(t, s.AddMember(ctx, group.ID, f.OriginalFileID))
	}
	members, err := s.Members(ctx, group.ID, 0, 500)
	check(t, err)
	release := acceptSampleRelease(t, ctx, s, group.ID, files, members)
	metadata := acceptSampleMetadata(t, ctx, s, root, release.receipt, files, members)
	ar, err := s.ConfirmArchiveRelease(ctx, group.ID, release.receipt.ReleaseID, "partial")
	check(t, err)
	for _, source := range release.receipt.Sources {
		_, err = s.ConfirmTrackAsset(ctx, source.TrackID, ar, source.MemberID, source.VersionID)
		check(t, err)
	}
	acceptSampleBackup(t, ctx, s, release.receipt, metadata, files)
	after, afterSize, err := sampleSnapshot(root)
	check(t, err)
	if size != afterSize || !reflect.DeepEqual(before, after) {
		t.Fatal("备份恢复修改原件")
	}
	t.Log("BACKUP_VIRTUAL_REBUILD_PASS manifest=true schema=true history=true collection_history=true cover_bytes=true links=true virtual_rebuilt=true source_sha256_unchanged=true")
}
