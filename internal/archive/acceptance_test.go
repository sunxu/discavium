package archive

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	sampleFiles = 200
	sampleBytes = int64(4 << 30)
)

// 使用明确授权的小型真实目录。默认 CI 不读取用户文件。
// 不跟随符号链接；全文件前后哈希仅用于有限验收，不改变默认扫描策略。
func sampleSnapshot(root string) (map[string][32]byte, int64, error) {
	return sampleSnapshotBounded(root, sampleFiles, sampleBytes)
}

func sampleSnapshotBounded(root string, maxFiles int, maxBytes int64) (map[string][32]byte, int64, error) {
	out := make(map[string][32]byte)
	var total int64
	err := filepath.WalkDir(root, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if de.IsDir() || de.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if len(out) >= maxFiles || info.Size() > maxBytes-total {
			return errors.New("样本超出 200 文件或 4 GiB 上限")
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		before, err := f.Stat()
		if err != nil || !os.SameFile(info, before) || before.Size() != info.Size() || !before.ModTime().Equal(info.ModTime()) {
			return errors.New("样本在读取前变化")
		}
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(f, info.Size()+1))
		if err != nil || n != info.Size() {
			return errors.New("样本读取失败或长度变化")
		}
		after, err := f.Stat()
		if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
			return errors.New("样本在读取中变化")
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		var digest [32]byte
		copy(digest[:], h.Sum(nil))
		out[filepath.ToSlash(rel)] = digest
		total += n
		return nil
	})
	return out, total, err
}

func TestLocalArchiveAcceptance(t *testing.T) {
	localArchiveAcceptance(t, false, false, false, false)
}

func TestLocalReleaseAcceptance(t *testing.T) {
	localArchiveAcceptance(t, true, false, false, false)
}

func TestLocalMetadataAcceptance(t *testing.T) {
	localArchiveAcceptance(t, true, true, false, false)
}

func TestLocalVirtualTrackAcceptance(t *testing.T) {
	localArchiveAcceptance(t, true, true, true, false)
}

func TestLocalBackupAcceptance(t *testing.T) {
	localArchiveAcceptance(t, true, true, true, true)
}

func localArchiveAcceptance(t *testing.T, withRelease, withMetadata, withVirtual, withBackup bool) {
	t.Helper()
	path := os.Getenv("DISCAVIUM_ACCEPT_ROOT")
	if path == "" {
		t.Skip("未明确提供真实曲库样本目录")
	}
	ctx := context.Background()
	root, err := CanonicalDir(path)
	check(t, err)
	// 先验证临时目录的父路径，避免在样本内创建临时管理目录。
	tempParent, err := CanonicalDir(os.TempDir())
	check(t, err)
	rel, err := filepath.Rel(strings.ToLower(root), strings.ToLower(tempParent))
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("系统临时目录位于样本范围内")
	}
	data := t.TempDir()
	data, err = CanonicalDir(data)
	check(t, err)
	if Overlap(root, data) {
		t.Fatal("样本根与管理目录重叠")
	}
	before, size, err := sampleSnapshot(root)
	check(t, err)
	if len(before) == 0 {
		t.Fatal("样本没有普通文件")
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	first, err := s.Scan(ctx, root, true)
	check(t, err)
	files, err := s.List(ctx, 0, 500)
	check(t, err)
	if first.State != "complete" || first.ParseErrors != 0 || first.NewObservations != len(before) || len(files) != len(before) {
		t.Fatalf("首次登记不满足样本条件: %+v, entries=%d", first, len(files))
	}
	flacs, pictures := 0, 0
	for _, f := range files {
		if _, ok := before[f.Path]; !ok {
			t.Fatal("登记路径与样本范围不符")
		}
		if f.Format != "flac" {
			continue
		}
		v, err := s.VersionDetail(ctx, f.VersionID)
		check(t, err)
		if v.Metadata == nil || v.Metadata.SampleRate == 0 || v.Metadata.FrameOffset <= 0 || v.Metadata.FrameOffset+v.Metadata.FrameBytes != f.Size {
			t.Fatal("FLAC 规格或帧区间无效")
		}
		p, err := s.Pictures(ctx, f.ID)
		check(t, err)
		flacs++
		pictures += len(p.Pictures)
	}
	if flacs == 0 {
		t.Fatal("样本至少需要一个分轨 FLAC")
	}
	group, err := s.CreateGroup(ctx, "验收临时档案")
	check(t, err)
	ids := make([]int64, 0, len(files))
	for _, f := range files {
		ids = append(ids, f.OriginalFileID)
	}
	check(t, s.AddMembers(ctx, group.ID, ids))
	check(t, s.AddMembers(ctx, group.ID, ids))
	members, err := s.Members(ctx, group.ID, 0, 500)
	check(t, err)
	if len(members) != len(files) {
		t.Fatal("批量确认重复或缺失")
	}
	second, err := s.ScanRegistered(ctx, first.StorageID, false)
	check(t, err)
	third, err := s.ScanRegistered(ctx, first.StorageID, true)
	check(t, err)
	if second.NewObservations != 0 || second.Unchanged != len(files) || third.NewObservations != 0 || third.Unchanged != len(files) {
		t.Fatalf("重复扫描不幂等: %+v %+v", second, third)
	}
	var releaseCheck *sampleReleaseCheck
	if withRelease {
		releaseCheck = acceptSampleRelease(t, ctx, s, group.ID, files, members)
	}
	var metadataCheck *sampleMetadataCheck
	if withMetadata {
		metadataCheck = acceptSampleMetadata(t, ctx, s, root, releaseCheck.receipt, files, members)
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	defer s.Close()
	reopened, err := s.List(ctx, 0, 500)
	check(t, err)
	if !reflect.DeepEqual(files, reopened) {
		t.Fatal("重启后文件身份或版本变化")
	}
	if releaseCheck != nil {
		releaseCheck.verify(t, ctx, s)
	}
	if metadataCheck != nil {
		metadataCheck.verify(t, ctx, s)
	}
	var virtualCheck *sampleVirtualCheck
	if withVirtual {
		virtualCheck = acceptSampleVirtual(t, ctx, s, root, releaseCheck.receipt, metadataCheck, files)
	}
	if withBackup {
		acceptSampleBackup(t, ctx, s, releaseCheck.receipt, metadataCheck, files)
	}
	after, afterSize, err := sampleSnapshot(root)
	check(t, err)
	if size != afterSize || !reflect.DeepEqual(before, after) {
		t.Fatal("样本路径或字节变化")
	}
	if withBackup {
		t.Logf("LOCAL_BACKUP_ACCEPTANCE_PASS files=%d bytes=%d tracks=%d manifest=true schema=true history=true collection_history=true cover_bytes=true links=true virtual_rebuilt=true source_sha256_unchanged=true", len(files), size, len(releaseCheck.receipt.Sources))
	}
	if virtualCheck != nil {
		t.Logf("LOCAL_VIRTUAL_SNAPSHOT_ACCEPTANCE_PASS tracks=%d cold_ms=%d warm_ms=%d frame_source_read_ms=%d frame_virtual_read_ms=%d attributes_reused=true shared_cover=true handles_released=true", virtualCheck.tracks, virtualCheck.cold.Milliseconds(), virtualCheck.warm.Milliseconds(), virtualCheck.originalRead.Milliseconds(), virtualCheck.virtualRead.Milliseconds())
		t.Logf("LOCAL_VIRTUAL_TRACK_ACCEPTANCE_PASS tracks=%d source_bytes=%d virtual_bytes=%d independent_decode=%t frames_equal=true streaminfo_equal=true cover_bytes=true effective_tags=true source_sha256_unchanged=true", virtualCheck.tracks, virtualCheck.sourceBytes, virtualCheck.virtualBytes, virtualCheck.independentDecode)
	}
	if metadataCheck != nil {
		t.Logf("LOCAL_METADATA_ACCEPTANCE_PASS files=%d bytes=%d flac=%d selected_tracks=%d discs=%d embedded=%t directory=%t raw_provenance=true inheritance=true suppression=true cover_bytes=true batch_restore=true parent_restore=true stale_rejected=true idempotent=true restart=true source_sha256_unchanged=true", len(files), size, flacs, len(releaseCheck.receipt.Sources), releaseCheck.discs, metadataCheck.embedded, metadataCheck.directory)
	} else if releaseCheck != nil {
		t.Logf("LOCAL_RELEASE_ACCEPTANCE_PASS files=%d bytes=%d flac=%d selected_tracks=%d discs=%d idempotent=true restart=true history=true source_sha256_unchanged=true", len(files), size, flacs, len(releaseCheck.receipt.Sources), releaseCheck.discs)
	} else {
		t.Logf("LOCAL_ARCHIVE_ACCEPTANCE_PASS files=%d bytes=%d flac=%d pictures=%d repeat_scans=2 source_sha256_unchanged=true", len(files), size, flacs, pictures)
	}
}
