package archive

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// 只在明确授权两个独立根后执行；不猜测用户的音乐库路径。
func TestLocalMultiRootAcceptance(t *testing.T) {
	raw := os.Getenv("DISCAVIUM_ACCEPT_ROOTS")
	if raw == "" {
		t.Skip("未明确提供两个真实样本根")
	}
	acceptMultiRoots(t, filepath.SplitList(raw))
}

func TestMultiRootAcceptanceFixture(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(a, "track.flac"), tagFixture(t, []string{"TITLE=fixture"}), 0600))
	check(t, os.WriteFile(filepath.Join(b, "notes.log"), []byte("fixture"), 0600))
	acceptMultiRoots(t, []string{a, b})
}

func acceptMultiRoots(t *testing.T, paths []string) {
	t.Helper()
	if len(paths) != 2 {
		t.Fatal("须明确指定两个独立样本根")
	}
	ctx := context.Background()
	temp, err := CanonicalDir(os.TempDir())
	check(t, err)
	roots := make([]string, 2)
	for i, p := range paths {
		roots[i], err = CanonicalDir(p)
		check(t, err)
		// 不在授权根内创建管理目录，也不接纳整个临时父目录。
		// 临时样本根可以位于临时父目录的不同子目录。
		inside, err := filepath.Rel(strings.ToLower(roots[i]), strings.ToLower(temp))
		if err == nil && (inside == "." || inside != ".." && !strings.HasPrefix(inside, ".."+string(filepath.Separator))) {
			t.Fatal("临时目录位于样本范围内")
		}
	}
	if Overlap(roots[0], roots[1]) {
		t.Fatal("样本根重叠")
	}
	before := make([]map[string][32]byte, 2)
	count := 0
	var bytes int64
	volumes := make(map[string]bool)
	for i, root := range roots {
		key, err := directoryKey(root)
		check(t, err)
		volumes[deviceKey(key)] = true
		var size int64
		before[i], size, err = sampleSnapshotBounded(root, sampleFiles-count, sampleBytes-bytes)
		check(t, err)
		count += len(before[i])
		bytes += size
		if len(before[i]) == 0 || count > sampleFiles || bytes > sampleBytes {
			t.Fatal("双根合计须非空且不超过既有 200 文件/4 GiB 限制")
		}
	}
	data, err := CanonicalDir(t.TempDir())
	check(t, err)
	for _, root := range roots {
		if Overlap(root, data) {
			t.Fatal("管理目录与样本根重叠")
		}
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer func() { s.Close() }()
	scans := make([]ScanResult, 2)
	for i, root := range roots {
		scans[i], err = s.Scan(ctx, root, true)
		check(t, err)
		if scans[i].State != "complete" || scans[i].NewObservations != len(before[i]) || scans[i].ParseErrors != 0 {
			t.Fatal("双根首次扫描异常", scans[i])
		}
	}
	if scans[0].StorageID == scans[1].StorageID {
		t.Fatal("独立存储身份合并")
	}
	files, err := s.List(ctx, 0, 500)
	check(t, err)
	if len(files) != count {
		t.Fatal("双根登记计数异常")
	}
	ids := make(map[int64]int64)
	originals := make(map[int64]bool)
	for _, f := range files {
		if originals[f.OriginalFileID] {
			t.Fatal("独立观察自动合并")
		}
		originals[f.OriginalFileID] = true
		if f.StorageID == scans[0].StorageID {
			if _, ok := before[0][f.Path]; !ok {
				t.Fatal("第一根登记路径异常")
			}
		} else if f.StorageID == scans[1].StorageID {
			if _, ok := before[1][f.Path]; !ok {
				t.Fatal("第二根登记路径异常")
			}
		} else {
			t.Fatal("登记越过明确授权根")
		}
		ids[f.StorageID] = f.OriginalFileID
	}
	g, err := s.CreateGroup(ctx, "双根临时验收档案")
	check(t, err)
	members := []int64{ids[scans[0].StorageID], ids[scans[1].StorageID]}
	check(t, s.AddMembers(ctx, g.ID, members))
	check(t, s.AddMembers(ctx, g.ID, members))
	for i, scan := range scans {
		result, err := s.ScanRegistered(ctx, scan.StorageID, false)
		check(t, err)
		if result.State != "complete" || result.NewObservations != 0 || result.Unchanged != len(before[i]) {
			t.Fatal("双根重新扫描非幂等", result)
		}
	}
	check(t, s.Close())
	s, err = Open(ctx, data)
	check(t, err)
	afterFiles, err := s.List(ctx, 0, 500)
	check(t, err)
	afterMembers, err := s.Members(ctx, g.ID, 0, 100)
	check(t, err)
	if !reflect.DeepEqual(files, afterFiles) || len(afterMembers) != 2 {
		t.Fatal("双根重启身份或成员变化")
	}
	var afterBytes int64
	afterCount := 0
	for i, root := range roots {
		after, size, err := sampleSnapshotBounded(root, sampleFiles-afterCount, sampleBytes-afterBytes)
		check(t, err)
		afterBytes += size
		afterCount += len(after)
		if !reflect.DeepEqual(before[i], after) {
			t.Fatal("原件路径或字节变化")
		}
	}
	if afterBytes != bytes {
		t.Fatal("原件总字节变化")
	}
	t.Logf("MULTI_ROOT_ACCEPTANCE_PASS roots=2 observed_devices=%d files=%d bytes=%d repeat_scans=true group_members=2 restart=true source_sha256_unchanged=true", len(volumes), count, bytes)
}
