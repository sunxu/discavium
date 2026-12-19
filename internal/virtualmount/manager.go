package virtualmount

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/sunxu/discavium/internal/archive"
)

var (
	ErrBusy      = errors.New("挂载正在使用，拒绝卸载或刷新")
	ErrState     = errors.New("当前挂载状态不允许此操作")
	ErrUncertain = errors.New("挂载状态未确认，禁止启动新会话")
)

// Snapshot is immutable; Validate checks whether a prepared candidate is
// still eligible for publication against current management data.
type Snapshot interface {
	ID() string
	Validate(context.Context) error
	Files() []archive.VirtualFile
	Issues() []archive.VirtualIssue
	FilesPage(after int64, limit int) []archive.VirtualFile
	IssuesPage(after int64, limit int) []archive.VirtualIssue
	Stats() archive.VirtualSnapshotStats
	Open(context.Context, string) (*archive.VirtualTrack, error)
}

type Prepare func(context.Context, []int64) (Snapshot, error)

// Reserve must exclusively protect the mount path against scanning and other
// mount sessions, until release succeeds after confirmed unmount.
type Reserve func(context.Context, string) (canonical string, release func() error, err error)

// Backend.Start must return a ready session, or an error. If cleanup of a
// partial start is unconfirmed it MUST also return the session for tracking.
type Backend interface {
	Start(context.Context, string, Snapshot, *Gate) (Session, error)
}

// Unmount must use normal, non-forced unmount. On failure, return ErrUncertain
// if the old session cannot be confirmed intact. Done closes only once the
// serving session has actually stopped; never on mere initiation of unmount.
type Session interface {
	Unmount(context.Context) error
	Done() <-chan struct{}
}

type Status struct {
	State        string  `json:"state"`
	ConfigID     int64   `json:"config_id,omitempty"`
	Path         string  `json:"path"`
	ReleaseIDs   []int64 `json:"-"`
	ReleaseCount int     `json:"release_count"`
	ReleaseLimit int     `json:"release_limit"`
	Published    string  `json:"published_snapshot"`
	Pending      bool    `json:"pending"`
	Active       int     `json:"active"`
	LastError    string  `json:"last_error,omitempty"`
	CheckNeeded  bool    `json:"check_needed"`
	Closing      bool    `json:"closing"`
	FileCount    int     `json:"file_count"`
	IssueCount   int     `json:"issue_count"`
}

type Manager struct {
	mu      sync.Mutex
	prepare Prepare
	reserve Reserve
	backend Backend
	status  Status
	release func() error
	session Session
	gate    *Gate
	// Retained only until replacement succeeds or the configuration is cleared.
	previous          Snapshot
	closing           bool
	reserveTransition ReserveTransition
	pathPreflight     func(context.Context, string, string) error
	nextRelease       func() error
	// 管理写入完成后只递增代数，不等待耗时挂载操作。
	dirtyGeneration   atomic.Uint64
	checkedGeneration uint64
}

func New(prepare Prepare, reserve Reserve, backend Backend) *Manager {
	return &Manager{prepare: prepare, reserve: reserve, backend: backend, status: Status{State: "idle"}}
}

func stopped(s Session) bool {
	select {
	case <-s.Done():
		return true
	default:
		return false
	}
}

func (m *Manager) reconcile() {
	if m.session != nil && stopped(m.session) {
		m.session, m.gate = nil, nil
		m.status.State, m.status.Published, m.status.Pending = "unmounted", "", true
	}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked(true)
}

// TryStatus 供管理 HTTP 查询使用，准备或刷新期间不阻塞普通请求。
func (m *Manager) TryStatus() (Status, error) {
	if !m.mu.TryLock() {
		return Status{}, ErrBusy
	}
	defer m.mu.Unlock()
	return m.statusLocked(false), nil
}

func (m *Manager) statusLocked(includeIDs bool) Status {
	m.reconcile()
	out := m.status
	out.ReleaseCount = len(m.status.ReleaseIDs)
	if includeIDs {
		out.ReleaseIDs = slices.Clone(out.ReleaseIDs)
	} else {
		out.ReleaseIDs = nil
	}
	out.CheckNeeded = m.checkNeededLocked()
	out.ReleaseLimit = archive.MaxVirtualSnapshotReleases
	out.Closing = m.closing
	if out.State == "mounted" && m.previous != nil {
		stats := m.previous.Stats()
		out.FileCount, out.IssueCount = stats.Ready, stats.Unavailable
	}
	if m.gate != nil {
		out.Active = m.gate.Active()
	}
	return out
}

// 分页绑定已发布快照 ID；刷新期间立即拒绝，不等待长时间准备。
func (m *Manager) FilesPage(snapshotID string, after int64, limit int) ([]archive.VirtualFile, error) {
	if !m.mu.TryLock() {
		return nil, ErrBusy
	}
	defer m.mu.Unlock()
	m.reconcile()
	if m.status.State != "mounted" || m.previous == nil || m.status.Published != snapshotID {
		return nil, ErrState
	}
	return m.previous.FilesPage(after, limit), nil
}

func (m *Manager) IssuesPage(snapshotID string, after int64, limit int) ([]archive.VirtualIssue, error) {
	if !m.mu.TryLock() {
		return nil, ErrBusy
	}
	defer m.mu.Unlock()
	m.reconcile()
	if m.status.State != "mounted" || m.previous == nil || m.status.Published != snapshotID {
		return nil, ErrState
	}
	return m.previous.IssuesPage(after, limit), nil
}

func (m *Manager) fail(err error) error {
	m.status.LastError = err.Error()
	return err
}

func (m *Manager) Mount(ctx context.Context, path string, releases []int64) error {
	path = archive.MountPathIdentity(path)
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.reconcile()
	if m.closing || m.status.State != "idle" {
		return ErrState
	}
	if m.pathPreflight != nil {
		if err := m.pathPreflight(ctx, path, ""); err != nil {
			return m.fail(err)
		}
	}
	generation := m.dirtyGeneration.Load()
	candidate, err := m.prepare(ctx, slices.Clone(releases))
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	canonical, release, err := m.reserve(ctx, path)
	if err != nil {
		return err
	}
	m.release = release
	m.status = Status{State: "unmounted", Path: canonical, ReleaseIDs: slices.Clone(releases), Pending: true}
	if err := m.start(ctx, candidate); err != nil {
		return err
	}
	m.checkedGeneration = generation
	return nil
}

// Refresh also retries after an unsuccessful mount or external unmount.
// It always prepares current data, rather than blindly publishing a stale
// candidate. A busy or failed normal unmount preserves the old publication.
func (m *Manager) Refresh(ctx context.Context) error {
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.reconcile()
	if m.closing || m.status.ConfigID != 0 || (m.status.State != "mounted" && m.status.State != "unmounted") {
		return ErrState
	}
	m.status.Pending = true
	generation := m.dirtyGeneration.Load()
	candidate, err := m.prepare(ctx, slices.Clone(m.status.ReleaseIDs))
	if err != nil {
		return m.fail(err)
	}
	if err = candidate.Validate(ctx); err != nil {
		return m.fail(err)
	}
	if err := ctx.Err(); err != nil {
		return m.fail(err)
	}
	if m.session != nil && candidate.ID() == m.status.Published {
		m.checkedGeneration = generation
		m.status.Pending, m.status.LastError, m.status.CheckNeeded = false, "", false
		return nil
	}
	if err = m.stop(ctx); err != nil {
		return m.fail(err)
	}
	if err := m.start(ctx, candidate); err != nil {
		return err
	}
	m.checkedGeneration = generation
	return nil
}

// CheckPending compares current prepared output without publishing it.
// Called explicitly by management status/preview; no background polling.
func (m *Manager) CheckPending(ctx context.Context) error {
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.reconcile()
	if m.closing || m.status.ConfigID != 0 || m.status.State != "mounted" {
		return ErrState
	}
	generation := m.dirtyGeneration.Load()
	candidate, err := m.prepare(ctx, slices.Clone(m.status.ReleaseIDs))
	if err != nil {
		m.status.Pending = true
		return m.fail(err)
	}
	if err := ctx.Err(); err != nil {
		m.status.Pending = true
		return m.fail(err)
	}
	m.checkedGeneration = generation
	m.status.Pending = candidate.ID() != m.status.Published
	m.status.CheckNeeded = false
	m.status.LastError = ""
	return nil
}

func (m *Manager) start(ctx context.Context, candidate Snapshot) error {
	if err := candidate.Validate(ctx); err != nil {
		return m.fail(err)
	}
	if err := ctx.Err(); err != nil {
		return m.fail(err)
	}
	gate := new(Gate)
	session, err := m.backend.Start(ctx, m.status.Path, candidate, gate)
	if err != nil || session == nil {
		if err == nil {
			err = ErrUncertain
		}
		if session != nil && !stopped(session) {
			gate.seal()
			m.session, m.gate = session, gate
			m.status.State = "uncertain"
			err = errors.Join(err, ErrUncertain)
		}
		if errors.Is(err, ErrUncertain) {
			m.status.State = "uncertain"
		}
		return m.fail(err)
	}
	if stopped(session) {
		return m.fail(ErrUncertain)
	}
	m.session, m.gate, m.previous = session, gate, candidate
	m.status.State, m.status.Published, m.status.Pending, m.status.LastError, m.status.CheckNeeded = "mounted", candidate.ID(), false, "", false
	return nil
}

func (m *Manager) stop(ctx context.Context) error {
	if m.session == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.status.State == "uncertain" {
		return ErrUncertain
	}
	// FSKit 可能在真实目录 FD 关闭后保留目录引用。只有明确声明
	// 由正常系统卸载判定目录占用的会话，才允许带目录引用尝试排空。
	directoryByOS := false
	if policy, ok := m.session.(interface{ directoryDrainByOS() bool }); ok {
		directoryByOS = policy.directoryDrainByOS()
	}
	if !m.gate.drainForUnmount(directoryByOS) {
		return ErrBusy
	}
	if err := m.session.Unmount(ctx); err != nil {
		if stopped(m.session) {
			m.reconcile()
		} else if errors.Is(err, ErrUncertain) {
			m.status.State, m.status.Published = "uncertain", ""
		} else {
			m.gate.resume()
		}
		return err
	}
	select {
	case <-m.session.Done():
		m.reconcile()
		return nil
	case <-ctx.Done():
		m.status.State, m.status.Published = "uncertain", ""
		return errors.Join(ErrUncertain, ctx.Err())
	}
}

func (m *Manager) Unmount(ctx context.Context) error {
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.reconcile()
	if m.status.State == "idle" {
		return nil
	}
	if err := m.stop(ctx); err != nil {
		return m.fail(err)
	}
	if err := m.clearTransitionReservation(); err != nil {
		return m.fail(err)
	}
	if err := m.release(); err != nil {
		return m.fail(err)
	}
	m.release, m.previous = nil, nil
	m.status = Status{State: "idle"}
	return nil
}

// MarkDirty is conservative: it does not claim that an edit changed the
// published output. CheckPending explicitly compares the actual dependencies.
func (m *Manager) MarkDirty() {
	m.dirtyGeneration.Add(1)
}

// 只确认开始准备时的代数；准备/验证中完成的管理写入仍要求再次检查。
func (m *Manager) checkNeededLocked() bool {
	return m.status.State != "idle" && (m.status.CheckNeeded || m.dirtyGeneration.Load() != m.checkedGeneration)
}

func (m *Manager) BeginShutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closing = true
}

// Diagnostics 不包含路径、虚拟文件名、快照 ID 或原始错误；忙碌时不等待长准备操作。
type Diagnostics struct {
	Available         bool                          `json:"available"`
	State             string                        `json:"state"`
	Active            int                           `json:"active"`
	Activity          GateActivity                  `json:"activity"`
	Closing           bool                          `json:"closing"`
	Pending           bool                          `json:"pending"`
	HasError          bool                          `json:"has_error"`
	RetainedResources *archive.VirtualResourceStats `json:"retained_snapshot_resources"`
}

func (m *Manager) Diagnostics() Diagnostics {
	if !m.mu.TryLock() {
		return Diagnostics{State: "operation_in_progress"}
	}
	defer m.mu.Unlock()
	m.reconcile()
	out := Diagnostics{Available: true, State: m.status.State, Closing: m.closing, Pending: m.status.Pending || m.checkNeededLocked(), HasError: m.status.LastError != ""}
	if m.gate != nil {
		out.Activity = m.gate.Activity()
		out.Active = out.Activity.total()
	}
	if snapshot, ok := m.previous.(interface {
		ResourceStats() archive.VirtualResourceStats
	}); ok {
		stats := snapshot.ResourceStats()
		out.RetainedResources = &stats
	}
	return out
}
