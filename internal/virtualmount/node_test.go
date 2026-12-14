package virtualmount

import (
	"context"
	"os"
	"syscall"
	"testing"

	gofs "github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/fuse"
	"github.com/sunxu/discavium/internal/archive"
)

type treeFixture struct {
	fixtureSnapshot
	files []archive.VirtualFile
}

func (s treeFixture) Files() []archive.VirtualFile { return s.files }

func TestReadonlyTree(t *testing.T) {
	ctx := context.Background()
	gate := new(Gate)
	root, err := buildTree(treeFixture{files: []archive.VirtualFile{
		{Path: "专辑 [r1]/Disc [d1]/Track [t1].flac", Size: 12345678901},
		{Path: "专辑 [r1]/Disc [d1]/Track [t2].flac", Size: 123},
	}}, gate)
	if err != nil {
		t.Fatal(err)
	}
	_ = gofs.NewNodeFS(root, &gofs.Options{})
	album := root.children["专辑 [r1]"]
	disc := album.children["Disc [d1]"]
	track := disc.children["Track [t1].flac"]
	var attr fuse.AttrOut
	if errno := track.Getattr(ctx, nil, &attr); errno != 0 || attr.Size != 12345678901 || attr.Mode != fuse.S_IFREG|0444 {
		t.Fatalf("file attr: %+v, %v", attr, errno)
	}
	if _, _, errno := track.Open(ctx, uint32(os.O_RDWR)); errno != syscall.EROFS {
		t.Fatal("write open allowed", errno)
	}
	if _, _, errno := track.Open(ctx, uint32(os.O_TRUNC)); errno != syscall.EROFS {
		t.Fatal("truncate allowed", errno)
	}
	if errno := disc.Unlink(ctx, "Track [t1].flac"); errno != syscall.EROFS {
		t.Fatal("unlink allowed", errno)
	}
	if errno := track.Setattr(ctx, nil, nil, nil); errno != syscall.EROFS {
		t.Fatal("setattr allowed", errno)
	}
	h, _, errno := disc.OpendirHandle(ctx, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	d := h.(*dirHandle)
	if got := gate.Activity(); got != (GateActivity{DirectoryHandles: 1}) {
		t.Fatal("目录句柄分类不正确", got)
	}
	if gate.drain() {
		t.Fatal("directory handle did not block drain")
	}
	entry, errno := d.Readdirent(ctx)
	if errno != 0 || entry.Name != "Track [t1].flac" || entry.Off != 1 {
		t.Fatal("directory entry mismatch", entry, errno)
	}
	if errno = d.Seekdir(ctx, 0); errno != 0 {
		t.Fatal(errno)
	}
	entry, errno = d.Readdirent(ctx)
	if errno != 0 || entry.Off != 1 {
		t.Fatal("rewind mismatch")
	}
	d.Releasedir(ctx, 0)
	d.Releasedir(ctx, 0)
	if got := gate.Activity(); got != (GateActivity{}) {
		t.Fatal("目录释放后分类计数不为零", got)
	}
	if !gate.drain() {
		t.Fatal("directory handle leaked")
	}
	if _, _, errno := disc.OpendirHandle(ctx, 0); errno != syscall.EBUSY {
		t.Fatal("draining accepted new directory handle", errno)
	}
}

func TestMountTreeRejectsInvalidPaths(t *testing.T) {
	for _, path := range []string{"../outside", "/absolute", "a\\b", "."} {
		if _, err := buildTree(treeFixture{files: []archive.VirtualFile{{Path: path, Size: 1}}}, new(Gate)); err == nil {
			t.Fatal("invalid path accepted", path)
		}
	}
}

func TestGateActivity(t *testing.T) {
	g := new(Gate)
	op, ok := g.Acquire()
	if !ok {
		t.Fatal("操作获取失败")
	}
	file, ok := g.acquire(gateFile)
	if !ok {
		t.Fatal("文件句柄获取失败")
	}
	dir, ok := g.acquire(gateDirectory)
	if !ok {
		t.Fatal("目录句柄获取失败")
	}
	if got := g.Activity(); got != (GateActivity{Operations: 1, FileHandles: 1, DirectoryHandles: 1}) || g.Active() != 3 || g.drain() {
		t.Fatal("分类或排空保护异常", got)
	}
	op()
	op()
	file()
	if got := g.Activity(); got != (GateActivity{DirectoryHandles: 1}) || g.drain() {
		t.Fatal("目录句柄保护失效", got)
	}
	dir()
	if got := g.Activity(); got != (GateActivity{}) || !g.drain() {
		t.Fatal("释放后无法排空", got)
	}
}

func TestDirectoryDrainRejectsOperations(t *testing.T) {
	ctx := context.Background()
	g := new(Gate)
	root, err := buildTree(treeFixture{files: []archive.VirtualFile{{Path: "album/track.flac", Size: 1}}}, g)
	if err != nil {
		t.Fatal(err)
	}
	h, _, errno := root.OpendirHandle(ctx, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	d := h.(*dirHandle)
	defer d.Releasedir(ctx, 0)
	if g.drain() || !g.drainForUnmount(true) {
		t.Fatal("目录排空策略异常")
	}
	if _, errno := d.Readdirent(ctx); errno != syscall.EBUSY {
		t.Fatal("排空时接受目录读取", errno)
	}
	if errno := d.Seekdir(ctx, 0); errno != syscall.EBUSY {
		t.Fatal("排空时接受目录定位", errno)
	}
	if _, _, errno := root.OpendirHandle(ctx, 0); errno != syscall.EBUSY {
		t.Fatal("排空时接受目录打开", errno)
	}
	g.resume()
	if _, errno := d.Readdirent(ctx); errno != 0 {
		t.Fatal("恢复后目录不可读", errno)
	}
	if errno := d.Seekdir(ctx, 0); errno != 0 {
		t.Fatal("恢复后目录不可定位", errno)
	}
}

// 播放器循环检测可能仅保留低32位；实际生产挂载选项必须保证所有节点无冲突。
func TestMountInodeIdentity(t *testing.T) {
	files := []archive.VirtualFile{
		{Path: "A/Disc/00 - HTOA.flac", Size: 100},
		{Path: "A/Disc/01.flac", Size: 101},
		{Path: "B/Disc/01.flac", Size: 102},
	}
	root, err := buildTree(treeFixture{files: files}, new(Gate))
	if err != nil {
		t.Fatal(err)
	}
	_ = gofs.NewNodeFS(root, virtualMountOptions())
	seen := map[uint32]bool{}
	var walk func(*node)
	walk = func(n *node) {
		ino := n.StableAttr().Ino
		if ino == 0 || ino > 1<<32-1 || seen[uint32(ino)] {
			t.Fatal("不安全的会话 inode", ino)
		}
		seen[uint32(ino)] = true
		for _, child := range n.children {
			walk(child)
		}
	}
	walk(root)
	if root.StableAttr().Ino != 1 || len(seen) != 8 {
		t.Fatal("根或节点身份不符", seen)
	}
	t.Log("MOUNT_INODE_COMPAT_PASS root=1 nodes=8 positive=true low32_unique=true")
}

type timedTreeFixture struct {
	treeFixture
	times map[string]int64
}

func (s timedTreeFixture) DirectoryMtime(path string) (int64, bool) {
	v, ok := s.times[path]
	return v, ok
}

func TestMountTreeStableMtime(t *testing.T) {
	const ns = int64(1760000000123456700)
	v := timedTreeFixture{treeFixture: treeFixture{files: []archive.VirtualFile{
		{Path: "Album/01.flac", Size: 100, MtimeNS: ns},
	}}, times: map[string]int64{"": ns - 200, "Album": ns - 100}}
	root, err := buildTree(v, new(Gate))
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range map[*node]int64{root: ns - 200, root.children["Album"]: ns - 100, root.children["Album"].children["01.flac"]: ns} {
		var attr fuse.Attr
		n.attr(&attr)
		if int64(attr.Mtime)*1_000_000_000+int64(attr.Mtimensec) != want {
			t.Fatal("冻结节点时间不符", attr.Mtime, attr.Mtimensec, want)
		}
	}
}
