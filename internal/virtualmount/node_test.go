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
