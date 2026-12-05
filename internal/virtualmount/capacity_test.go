package virtualmount

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	gofs "github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/fuse"
	"github.com/sunxu/discavium/internal/archive"
)

// 仅验证内存目录索引和 go-fuse inode 注册，不启动 OS 挂载，不读取音频。
func TestVirtualTreeCapacity(t *testing.T) {
	if os.Getenv("DISCAVIUM_TEST_CAPACITY") != "1" {
		t.Skip("显式启用容量基线")
	}
	for _, count := range []int{1000, 10000, 100000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			ctx := context.Background()
			files := make([]archive.VirtualFile, count)
			for i := range files {
				files[i] = archive.VirtualFile{Path: fmt.Sprintf("Album [r%d]/Disc [d%d]/Track [t%d].flac", i/10+1, i/10+1, i+1), TrackID: int64(i + 1), Size: int64(i + 1024)}
			}
			gate := new(Gate)
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			root, err := buildTree(treeFixture{files: files}, gate)
			if err != nil {
				t.Fatal(err)
			}
			buildTime := time.Since(start)
			start = time.Now()
			raw := gofs.NewNodeFS(root, &gofs.Options{})
			inodeTime := time.Since(start)
			runtime.GC()
			runtime.ReadMemStats(&after)
			start = time.Now()
			seen := 0
			var walk func(*node)
			walk = func(n *node) {
				if n.file != nil {
					var attr fuse.AttrOut
					if errno := n.Getattr(ctx, nil, &attr); errno != 0 || attr.Size != uint64(n.file.Size) {
						t.Fatal("目录树属性错误", errno)
					}
					seen++
					return
				}
				h, _, errno := n.OpendirHandle(ctx, 0)
				if errno != 0 {
					t.Fatal(errno)
				}
				d := h.(*dirHandle)
				defer d.Releasedir(ctx, 0)
				for {
					e, errno := d.Readdirent(ctx)
					if errno != 0 {
						t.Fatal(errno)
					}
					if e == nil {
						break
					}
					var out fuse.EntryOut
					child, errno := n.Lookup(ctx, e.Name, &out)
					if errno != 0 || child == nil {
						t.Fatal("目录树查找错误", errno)
					}
					walk(n.children[e.Name])
				}
			}
			walk(root)
			walkTime := time.Since(start)
			if seen != count || gate.Active() != 0 {
				t.Fatal("目录计数或引用异常", seen, gate.Active())
			}
			t.Logf("CAPACITY_TREE_BASELINE tracks=%d releases=%d build_ms=%d inode_ms=%d walk_ms=%d heap_before_bytes=%d heap_indexed_bytes=%d active=%d", count, count/10, buildTime.Milliseconds(), inodeTime.Milliseconds(), walkTime.Milliseconds(), before.HeapAlloc, after.HeapAlloc, gate.Active())
			runtime.KeepAlive(raw)
			runtime.KeepAlive(root)
		})
	}
}
