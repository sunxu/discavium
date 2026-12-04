package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRejectLinkedManagementFile(t *testing.T) {
	// 在同一临时目录的独立子目录中构造硬链接，验证拒绝发生在 SQLite 写入之前。
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		t.Run("db"+suffix, func(t *testing.T) {
			parent := t.TempDir()
			data := filepath.Join(parent, "data")
			check(t, os.Mkdir(data, 0700))
			original := filepath.Join(parent, "original")
			check(t, os.WriteFile(original, []byte("original bytes"), 0600))
			if err := os.Link(original, filepath.Join(data, "discavium.db"+suffix)); err != nil {
				t.Skipf("测试环境不支持硬链接: %v", err)
			}
			if s, err := Open(context.Background(), data); err == nil {
				s.Close()
				t.Fatal("接受了硬链接管理文件")
			}
			got, err := os.ReadFile(original)
			check(t, err)
			if string(got) != "original bytes" {
				t.Fatal("原件被修改")
			}
		})
	}
}

func TestSkipSymlink(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	root, data := filepath.Join(parent, "music"), filepath.Join(parent, "data")
	check(t, os.Mkdir(root, 0700))
	check(t, os.Mkdir(data, 0700))
	check(t, os.WriteFile(filepath.Join(root, "track.log"), []byte("original"), 0600))
	if err := os.Symlink(data, filepath.Join(root, "link")); err != nil {
		t.Skipf("测试环境不允许创建符号链接: %v", err)
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	r, err := s.Scan(ctx, root, false)
	check(t, err)
	if r.Observed != 1 || r.Skipped != 1 {
		t.Fatal("扫描跟随了链接", r)
	}
}
