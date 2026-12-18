package virtualmount

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/fuse"
	"github.com/sunxu/discavium/internal/archive"
)

type PlatformBackend struct {
	store *archive.Store
}

func NewPlatformBackend(store *archive.Store) *PlatformBackend {
	return &PlatformBackend{store: store}
}

func NewManager(store *archive.Store) *Manager {
	m := New(func(ctx context.Context, ids []int64) (Snapshot, error) {
		return store.PrepareMountSnapshot(ctx, ids)
	}, store.ReserveVirtualMount, NewPlatformBackend(store))
	m.reserveTransition = store.ReserveVirtualMountTransition
	m.pathPreflight = store.PreflightVirtualMountPath
	return m
}

type platformSession struct {
	stop func() error
	done chan struct{}
}

func (s *platformSession) Done() <-chan struct{} { return s.done }

// macOS 后端直接调用非强制 syscall.Unmount；其它平台保留严格目录栅栏。
func (s *platformSession) directoryDrainByOS() bool { return runtime.GOOS == "darwin" }

func (s *platformSession) Unmount(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	result := make(chan error, 1)
	// Never force or cancel a platform unmount mid-operation. A timeout
	// leaves the controller uncertain until the serving session actually stops.
	go func() { result <- s.stop() }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return errors.Join(ErrUncertain, ctx.Err())
	}
}

func (b *PlatformBackend) Start(ctx context.Context, path string, snapshot Snapshot, gate *Gate) (Session, error) {
	root, err := buildTree(snapshot, gate)
	if err != nil {
		return nil, err
	}
	if err = b.store.CheckReservedVirtualMount(ctx, path); err != nil {
		return nil, errors.Join(ErrUncertain, err)
	}
	options := virtualMountOptions()
	wait, stop, err := mountPlatform(path, root, options)
	if err != nil {
		root.tree.closeHandles()
		if checkErr := b.store.CheckReservedVirtualMount(context.Background(), path); checkErr != nil {
			return nil, errors.Join(ErrUncertain, err, checkErr)
		}
		return nil, err
	}
	s := &platformSession{stop: stop, done: make(chan struct{})}
	go func() {
		wait()
		root.tree.closeHandles()
		close(s.done)
	}()
	return s, nil
}

// 只读快照在单次挂载内的节点数量远小于32位。根使用1，其余从2顺序分配。
// 避免旧播放器把高位自动 inode 截为32位后误判目录递归；不改变快照身份。
func virtualMountOptions() *fs.Options {
	ttl := time.Second
	return &fs.Options{
		MountOptions:      fuse.MountOptions{Name: "discavium", FsName: "Discavium", Options: []string{"ro"}},
		EntryTimeout:      &ttl,
		AttrTimeout:       &ttl,
		RootStableAttr:    &fs.StableAttr{Ino: 1},
		FirstAutomaticIno: 2,
	}
}
