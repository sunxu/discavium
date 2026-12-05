package virtualmount

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

type fixtureSnapshot struct {
	id  string
	err error
}

func (s fixtureSnapshot) ID() string                     { return s.id }
func (s fixtureSnapshot) Validate(context.Context) error { return s.err }
func (s fixtureSnapshot) Files() []archive.VirtualFile   { return nil }
func (s fixtureSnapshot) Issues() []archive.VirtualIssue { return nil }

func (s fixtureSnapshot) FilesPage(int64, int) []archive.VirtualFile {
	return []archive.VirtualFile{}
}

func (s fixtureSnapshot) IssuesPage(int64, int) []archive.VirtualIssue {
	return []archive.VirtualIssue{}
}

func (s fixtureSnapshot) Stats() archive.VirtualSnapshotStats {
	return archive.VirtualSnapshotStats{}
}

func (s fixtureSnapshot) Open(context.Context, string) (*archive.VirtualTrack, error) {
	return nil, errors.New("fixture")
}

type fixtureSession struct {
	done          chan struct{}
	stopErr       error
	delay         bool
	stops         int
	directoryByOS bool
}

func (s *fixtureSession) Done() <-chan struct{}    { return s.done }
func (s *fixtureSession) directoryDrainByOS() bool { return s.directoryByOS }
func (s *fixtureSession) Unmount(context.Context) error {
	s.stops++
	if s.stopErr != nil {
		return s.stopErr
	}
	if !s.delay {
		close(s.done)
	}
	return nil
}

type fixtureBackend struct {
	session *fixtureSession
	gate    *Gate
	err     error
	starts  int
}

func (b *fixtureBackend) Start(_ context.Context, _ string, _ Snapshot, gate *Gate) (Session, error) {
	b.starts++
	if b.err != nil {
		return nil, b.err
	}
	b.session, b.gate = &fixtureSession{done: make(chan struct{})}, gate
	return b.session, nil
}

func TestSessionPublication(t *testing.T) {
	ctx := context.Background()
	desired := fixtureSnapshot{id: "old"}
	b := new(fixtureBackend)
	reserved := false
	m := New(func(context.Context, []int64) (Snapshot, error) { return desired, nil }, func(_ context.Context, path string) (string, func() error, error) {
		if reserved {
			t.Fatal("double reservation")
		}
		reserved = true
		return path, func() error { reserved = false; return nil }, nil
	}, b)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(m.Mount(ctx, "fixture", []int64{1}))
	old := b.session
	desired.id = "new"
	must(m.CheckPending(ctx))
	if s := m.Status(); !s.Pending || s.Published != "old" {
		t.Fatalf("pending status: %+v", s)
	}
	release, ok := b.gate.Acquire()
	if !ok {
		t.Fatal("open denied")
	}
	if err := m.Refresh(ctx); !errors.Is(err, ErrBusy) || old.stops != 0 || m.Status().Published != "old" {
		t.Fatal("busy refresh disturbed old session", err)
	}
	release()
	release()
	old.stopErr = errors.New("normal unmount refused")
	if err := m.Refresh(ctx); err == nil || m.Status().Published != "old" || b.starts != 1 {
		t.Fatal("failed unmount did not retain publication")
	}
	release, ok = b.gate.Acquire()
	if !ok {
		t.Fatal("old session remained drained")
	}
	release()
	old.stopErr = nil
	b.err = errors.New("new mount refused")
	if err := m.Refresh(ctx); err == nil {
		t.Fatal("mount failure not reported")
	}
	if s := m.Status(); s.State != "unmounted" || s.Published != "" || !s.Pending || !reserved {
		t.Fatalf("incorrect failed publication: %+v", s)
	}
	b.err = nil
	must(m.Refresh(ctx))
	if s := m.Status(); s.Published != "new" || s.Pending {
		t.Fatalf("retry: %+v", s)
	}
	must(m.Refresh(ctx))
	if b.starts != 3 {
		t.Fatal("unchanged refresh unnecessarily restarted session")
	}
	must(m.Unmount(ctx))
	if reserved || m.Status().State != "idle" {
		t.Fatal("reservation retained after confirmed unmount")
	}
}

func TestSessionUncertain(t *testing.T) {
	ctx := context.Background()
	desired := fixtureSnapshot{id: "old"}
	b := new(fixtureBackend)
	m := New(func(context.Context, []int64) (Snapshot, error) { return desired, nil }, func(_ context.Context, path string) (string, func() error, error) {
		return path, func() error { return nil }, nil
	}, b)
	if err := m.Mount(ctx, "fixture", []int64{1}); err != nil {
		t.Fatal(err)
	}
	desired.id = "new"
	b.session.delay = true
	c, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if err := m.Refresh(c); !errors.Is(err, ErrUncertain) {
		t.Fatal("unconfirmed stop accepted", err)
	}
	if s := m.Status(); s.State != "uncertain" || s.Published != "" || !s.Pending {
		t.Fatalf("uncertain state: %+v", s)
	}
	if err := m.Refresh(ctx); err == nil || b.starts != 1 {
		t.Fatal("started a second session before confirmed stop")
	}
	if _, ok := b.gate.Acquire(); ok {
		t.Fatal("unconfirmed drain reopened")
	}
	close(b.session.done)
	if err := m.Refresh(ctx); err != nil || m.Status().Published != "new" {
		t.Fatal("retry after confirmed stop failed", err)
	}
	if err := m.Unmount(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryDrainByOS(t *testing.T) {
	ctx := context.Background()
	desired := fixtureSnapshot{id: "old"}
	b := new(fixtureBackend)
	reserved := false
	m := New(func(context.Context, []int64) (Snapshot, error) { return desired, nil }, func(_ context.Context, path string) (string, func() error, error) {
		reserved = true
		return path, func() error { reserved = false; return nil }, nil
	}, b)
	if err := m.Mount(ctx, "fixture", []int64{1}); err != nil {
		t.Fatal(err)
	}
	old, oldGate := b.session, b.gate
	old.directoryByOS = true
	dir, ok := oldGate.acquire(gateDirectory)
	if !ok {
		t.Fatal("目录获取失败")
	}
	defer dir()
	desired.id = "new"
	for _, kind := range []gateKind{gateOperation, gateFile} {
		release, ok := oldGate.acquire(kind)
		if !ok {
			t.Fatal("活动获取失败", kind)
		}
		err := m.Refresh(ctx)
		release()
		if !errors.Is(err, ErrBusy) || old.stops != 0 || m.Status().Published != "old" {
			t.Fatal("音频或临时操作未阻止系统卸载", kind, err)
		}
	}
	old.stopErr = ErrBusy
	if err := m.Refresh(ctx); !errors.Is(err, ErrBusy) || old.stops != 1 || m.Status().Published != "old" || !reserved || b.starts != 1 {
		t.Fatal("系统拒绝后未保留旧会话", err)
	}
	if a := oldGate.Activity(); a != (GateActivity{DirectoryHandles: 1}) {
		t.Fatal("系统拒绝后目录计数被修改", a)
	}
	release, ok := oldGate.Acquire()
	if !ok {
		t.Fatal("系统拒绝后旧会话未恢复访问")
	}
	release()
	old.stopErr = nil
	if err := m.Refresh(ctx); err != nil || m.Status().Published != "new" || b.starts != 2 || !reserved {
		t.Fatal("系统确认卸载后未发布新会话", err)
	}
	if _, ok := oldGate.Acquire(); ok {
		t.Fatal("已停止旧会话仍接受请求")
	}
	dir()
	if oldGate.Active() != 0 || b.gate.Active() != 0 {
		t.Fatal("旧会话延迟释放影响新会话")
	}
	if err := m.Unmount(ctx); err != nil || reserved || m.Status().State != "idle" {
		t.Fatal("正常卸载未释放保留", err)
	}
}

func TestPublishedPageIdentity(t *testing.T) {
	ctx := context.Background()
	desired := fixtureSnapshot{id: "old"}
	b := new(fixtureBackend)
	m := New(func(context.Context, []int64) (Snapshot, error) { return desired, nil }, func(_ context.Context, path string) (string, func() error, error) {
		return path, func() error { return nil }, nil
	}, b)
	if err := m.Mount(ctx, "fixture", []int64{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FilesPage("old", 0, 50); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, statusErr := m.TryStatus()
	_, pageErr := m.FilesPage("old", 0, 50)
	m.mu.Unlock()
	if !errors.Is(statusErr, ErrBusy) || !errors.Is(pageErr, ErrBusy) {
		t.Fatal("准备期间查询不应阻塞", statusErr, pageErr)
	}
	desired.id = "new"
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FilesPage("old", 0, 50); !errors.Is(err, ErrState) {
		t.Fatal("旧分页游标混入新快照", err)
	}
	if _, err := m.IssuesPage("new", 0, 50); err != nil {
		t.Fatal(err)
	}
	if err := m.Unmount(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FilesPage("new", 0, 50); !errors.Is(err, ErrState) {
		t.Fatal("卸载后仍提供已发布内容", err)
	}
}

func TestMountLifecycleCancellationAndDirtyGeneration(t *testing.T) {
	ctx := context.Background()
	desired := fixtureSnapshot{id: "old"}
	b := new(fixtureBackend)
	var m *Manager
	var duringPrepare func()
	m = New(func(ctx context.Context, _ []int64) (Snapshot, error) {
		if duringPrepare != nil {
			duringPrepare()
		}
		return desired, nil
	}, func(_ context.Context, path string) (string, func() error, error) {
		return path, func() error { return nil }, nil
	}, b)
	if err := m.Mount(ctx, "fixture", []int64{1}); err != nil {
		t.Fatal(err)
	}
	old := b.session
	summary, err := m.TryStatus()
	if err != nil || summary.ReleaseCount != 1 || summary.ReleaseIDs != nil || len(m.Status().ReleaseIDs) != 1 {
		t.Fatal("状态摘要泄露或丢失内部选择", summary, err)
	}
	m.MarkDirty()
	if !m.Status().CheckNeeded {
		t.Fatal("管理写入未标记")
	}
	// 准备期间写入完成，不应等待 Manager 的长时间锁，也不应被清除。
	duringPrepare = func() {
		done := make(chan struct{})
		go func() {
			m.MarkDirty()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("管理写入标记被挂载准备阻塞")
		}
	}
	if err := m.CheckPending(ctx); err != nil || !m.Status().CheckNeeded {
		t.Fatal("准备期间管理写入丢失", err)
	}
	duringPrepare = nil
	if err := m.CheckPending(ctx); err != nil || m.Status().CheckNeeded {
		t.Fatal("无新写入的完整检查未清除标记", err)
	}
	// 即使准备函数返回成功，取消后也不得卸载旧会话。
	canceled, cancel := context.WithCancel(ctx)
	duringPrepare = cancel
	desired.id = "new"
	if err := m.Refresh(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal("刷新取消未传播", err)
	}
	duringPrepare = nil
	if m.Status().Published != "old" || old.stops != 0 || b.starts != 1 {
		t.Fatal("取消刷新破坏旧发布")
	}
	m.mu.Lock()
	err = m.Refresh(ctx)
	m.mu.Unlock()
	if !errors.Is(err, ErrBusy) {
		t.Fatal("并发刷新未立即拒绝", err)
	}
	if err := m.Unmount(canceled); !errors.Is(err, context.Canceled) || old.stops != 0 {
		t.Fatal("已取消请求仍执行卸载", err)
	}
	if err := m.Refresh(ctx); err != nil || m.Status().Published != "new" {
		t.Fatal("取消后正常重试失败", err)
	}
	if err := m.Unmount(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCanceledMountDoesNotReserve(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := new(fixtureBackend)
	reservations := 0
	m := New(func(context.Context, []int64) (Snapshot, error) {
		cancel()
		return fixtureSnapshot{id: "candidate"}, nil
	}, func(_ context.Context, path string) (string, func() error, error) {
		reservations++
		return path, func() error { return nil }, nil
	}, b)
	if err := m.Mount(ctx, "fixture", []int64{1}); !errors.Is(err, context.Canceled) {
		t.Fatal("取消未传播", err)
	}
	if reservations != 0 || b.starts != 0 || m.Status().State != "idle" {
		t.Fatal("取消的首挂载占用路径或启动会话")
	}
}
