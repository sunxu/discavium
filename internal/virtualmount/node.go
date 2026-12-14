package virtualmount

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"

	gofs "github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/fuse"
	"github.com/sunxu/discavium/internal/archive"
)

type mountTree struct {
	snapshot Snapshot
	gate     *Gate
	mu       sync.Mutex
	handles  map[*trackHandle]bool
	closed   bool
}

// Each inode describes immutable, in-memory directory or file attributes.
// No lookup/getattr reads SQLite or touches source audio.
type node struct {
	gofs.Inode
	tree     *mountTree
	file     *archive.VirtualFile
	children map[string]*node
	entries  []fuse.DirEntry
	mtimeNS  int64
}

func buildTree(snapshot Snapshot, gate *Gate) (*node, error) {
	tree := &mountTree{snapshot: snapshot, gate: gate, handles: make(map[*trackHandle]bool)}
	root := &node{tree: tree, children: make(map[string]*node)}
	times, timed := snapshot.(interface{ DirectoryMtime(string) (int64, bool) })
	if timed {
		root.mtimeNS, _ = times.DirectoryMtime("")
	}
	for _, file := range snapshot.Files() {
		if !fs.ValidPath(file.Path) || file.Path == "." || strings.Contains(file.Path, "\\") || file.Size <= 0 {
			return nil, archive.ErrReleaseConflict
		}
		parts := strings.Split(file.Path, "/")
		parent := root
		for i, name := range parts {
			child := parent.children[name]
			last := i == len(parts)-1
			if child == nil {
				child = &node{tree: tree}
				if last {
					f := file
					child.file = &f
					child.mtimeNS = f.MtimeNS
				} else {
					child.children = make(map[string]*node)
					if timed {
						child.mtimeNS, _ = times.DirectoryMtime(strings.Join(parts[:i+1], "/"))
					}
				}
				parent.children[name] = child
			} else if last || child.file != nil {
				return nil, archive.ErrReleaseConflict
			}
			parent = child
		}
	}
	root.index()
	return root, nil
}

func (n *node) index() {
	for name, child := range n.children {
		n.entries = append(n.entries, fuse.DirEntry{Name: name, Mode: child.mode()})
		child.index()
	}
	sort.Slice(n.entries, func(i, j int) bool { return n.entries[i].Name < n.entries[j].Name })
}

func (n *node) mode() uint32 {
	if n.file == nil {
		return fuse.S_IFDIR | 0555
	}
	return fuse.S_IFREG | 0444
}

func (n *node) attr(out *fuse.Attr) {
	out.Mode = n.mode()
	if n.mtimeNS > 0 {
		out.Mtime, out.Mtimensec = uint64(n.mtimeNS/1_000_000_000), uint32(n.mtimeNS%1_000_000_000)
	}
	if n.file == nil {
		out.Nlink = 2
		return
	}
	out.Nlink = 1
	out.Size = uint64(n.file.Size)
	out.Blocks = (out.Size + 511) / 512
	out.Blksize = 4096
}

func (n *node) OnAdd(ctx context.Context) {
	for _, entry := range n.entries {
		child := n.children[entry.Name]
		n.AddChild(entry.Name, n.NewPersistentInode(ctx, child, gofs.StableAttr{Mode: child.mode() & syscall.S_IFMT}), false)
	}
}

func (n *node) Lookup(_ context.Context, name string, out *fuse.EntryOut) (*gofs.Inode, syscall.Errno) {
	release, ok := n.tree.gate.Acquire()
	if !ok {
		return nil, syscall.EBUSY
	}
	defer release()
	child := n.children[name]
	if child == nil {
		return nil, syscall.ENOENT
	}
	child.attr(&out.Attr)
	return n.GetChild(name), 0
}

func (n *node) Getattr(_ context.Context, _ gofs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	release, ok := n.tree.gate.Acquire()
	if !ok {
		return syscall.EBUSY
	}
	defer release()
	n.attr(&out.Attr)
	return 0
}

func writable(flags uint32) bool {
	return flags&3 != 0 || flags&uint32(os.O_APPEND|os.O_CREATE|os.O_EXCL|os.O_TRUNC) != 0
}

func (n *node) Open(ctx context.Context, flags uint32) (gofs.FileHandle, uint32, syscall.Errno) {
	if writable(flags) {
		return nil, 0, syscall.EROFS
	}
	if n.file == nil {
		return nil, 0, syscall.EISDIR
	}
	release, ok := n.tree.gate.acquire(gateFile)
	if !ok {
		return nil, 0, syscall.EBUSY
	}
	view, err := n.tree.snapshot.Open(ctx, n.file.Path)
	if err != nil {
		release()
		if errors.Is(err, archive.ErrVirtualResourceLimit) {
			return nil, 0, syscall.EMFILE
		}
		return nil, 0, syscall.EIO
	}
	h := &trackHandle{view: view, tree: n.tree, release: release}
	n.tree.mu.Lock()
	if n.tree.closed {
		n.tree.mu.Unlock()
		h.Release(ctx)
		return nil, 0, syscall.EIO
	}
	n.tree.handles[h] = true
	n.tree.mu.Unlock()
	// Source-change checks must run on actual reads; do not request KEEP_CACHE.
	return h, fuse.FOPEN_DIRECT_IO, 0
}

type trackHandle struct {
	view    *archive.VirtualTrack
	tree    *mountTree
	release func()
	once    sync.Once
}

func (h *trackHandle) Read(_ context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	if off < 0 {
		return nil, syscall.EINVAL
	}
	n, err := h.view.ReadAt(dest, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, syscall.EIO
	}
	return fuse.ReadResultData(dest[:n]), 0
}

func (h *trackHandle) Release(context.Context) syscall.Errno {
	h.once.Do(func() {
		h.view.Close()
		h.release()
		h.tree.mu.Lock()
		delete(h.tree.handles, h)
		h.tree.mu.Unlock()
	})
	return 0
}

func (t *mountTree) closeHandles() {
	t.gate.seal()
	t.mu.Lock()
	t.closed = true
	handles := make([]*trackHandle, 0, len(t.handles))
	for h := range t.handles {
		handles = append(handles, h)
	}
	t.mu.Unlock()
	for _, h := range handles {
		h.Release(context.Background())
	}
}

// Hold the same gate over directory handles, not just ordinary audio files.
func (n *node) OpendirHandle(_ context.Context, flags uint32) (gofs.FileHandle, uint32, syscall.Errno) {
	if writable(flags) {
		return nil, 0, syscall.EROFS
	}
	if n.file != nil {
		return nil, 0, syscall.ENOTDIR
	}
	release, ok := n.tree.gate.acquire(gateDirectory)
	if !ok {
		return nil, 0, syscall.EBUSY
	}
	return &dirHandle{entries: n.entries, gate: n.tree.gate, release: release}, 0, 0
}

type dirHandle struct {
	entries []fuse.DirEntry
	offset  uint64
	gate    *Gate
	release func()
}

func (d *dirHandle) Readdirent(context.Context) (*fuse.DirEntry, syscall.Errno) {
	release, ok := d.gate.Acquire()
	if !ok {
		return nil, syscall.EBUSY
	}
	defer release()
	if d.offset >= uint64(len(d.entries)) {
		return nil, 0
	}
	entry := d.entries[d.offset]
	d.offset++
	entry.Off = d.offset
	return &entry, 0
}

func (d *dirHandle) Seekdir(_ context.Context, off uint64) syscall.Errno {
	release, ok := d.gate.Acquire()
	if !ok {
		return syscall.EBUSY
	}
	defer release()
	if off > uint64(len(d.entries)) {
		return syscall.EINVAL
	}
	d.offset = off
	return 0
}

func (d *dirHandle) Releasedir(context.Context, uint32) { d.release() }

// Explicit read-only methods are required on WinFsp, which does not
// interpret the POSIX "ro" mount option. They also prevent accidental
// successful mutations when a platform bypasses Unix mode checks.
func (n *node) Setattr(context.Context, gofs.FileHandle, *fuse.SetAttrIn, *fuse.AttrOut) syscall.Errno {
	return syscall.EROFS
}
func (n *node) Write(context.Context, gofs.FileHandle, []byte, int64) (uint32, syscall.Errno) {
	return 0, syscall.EROFS
}
func (n *node) Create(context.Context, string, uint32, uint32, *fuse.EntryOut) (*gofs.Inode, gofs.FileHandle, uint32, syscall.Errno) {
	return nil, nil, 0, syscall.EROFS
}
func (n *node) Mkdir(context.Context, string, uint32, *fuse.EntryOut) (*gofs.Inode, syscall.Errno) {
	return nil, syscall.EROFS
}
func (n *node) Mknod(context.Context, string, uint32, uint32, *fuse.EntryOut) (*gofs.Inode, syscall.Errno) {
	return nil, syscall.EROFS
}
func (n *node) Unlink(context.Context, string) syscall.Errno { return syscall.EROFS }
func (n *node) Rmdir(context.Context, string) syscall.Errno  { return syscall.EROFS }
func (n *node) Rename(context.Context, string, gofs.InodeEmbedder, string, uint32) syscall.Errno {
	return syscall.EROFS
}
func (n *node) Link(context.Context, gofs.InodeEmbedder, string, *fuse.EntryOut) (*gofs.Inode, syscall.Errno) {
	return nil, syscall.EROFS
}
func (n *node) Symlink(context.Context, string, string, *fuse.EntryOut) (*gofs.Inode, syscall.Errno) {
	return nil, syscall.EROFS
}
func (n *node) Setxattr(context.Context, string, []byte, uint32) syscall.Errno {
	return syscall.EROFS
}
func (n *node) Removexattr(context.Context, string) syscall.Errno { return syscall.EROFS }
