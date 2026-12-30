package virtualmount

import (
	"context"
	"errors"

	"github.com/sunxu/discavium/internal/archive"
)

// ReserveTransition 先保护拟用根，但只允许在旧根正常释放后启动新会话。
type ReserveTransition func(ctx context.Context, oldPath, path string) (canonical string, release func() error, err error)
type ConfiguredPrepare func(context.Context, Snapshot) (Snapshot, error)

func (m *Manager) clearTransitionReservation() error {
	if m.nextRelease == nil {
		return nil
	}
	if err := m.nextRelease(); err != nil {
		return err
	}
	m.nextRelease = nil
	return nil
}

// ApplyConfigured 是挂载、刷新、更换配置/路径的同一个主操作。
// prepare 在实际管理锁内保存合法草稿并准备当前数据；不改变旧快照。
// 返回成功只表示实际会话可用，最近成功路径由控制器据此记录。
func (m *Manager) ApplyConfigured(ctx context.Context, path string, configID int64, prepare ConfiguredPrepare) error {
	return m.applyConfigured(ctx, path, configID, nil, prepare)
}

// ApplyConfiguredWithDraft 在同一管理锁内保存合法草稿、预检路径，再执行耗时准备。
// 路径预检失败仍保留合法草稿和旧实际挂载，不清空或强卸。
func (m *Manager) ApplyConfiguredWithDraft(ctx context.Context, path string, configID int64, save func(context.Context) error, prepare ConfiguredPrepare) error {
	if save == nil {
		return archive.ErrInvalidReleaseData
	}
	return m.applyConfigured(ctx, path, configID, save, prepare)
}

func (m *Manager) applyConfigured(ctx context.Context, path string, configID int64, save func(context.Context) error, prepare ConfiguredPrepare) error {
	path = archive.MountPathIdentity(path)
	if path == "" || configID <= 0 || prepare == nil {
		return archive.ErrInvalidReleaseData
	}
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.reconcile()
	if m.closing || (m.status.State != "idle" && m.status.State != "mounted" && m.status.State != "unmounted") {
		return ErrState
	}
	if err := m.clearTransitionReservation(); err != nil {
		return m.fail(err)
	}
	if m.status.State != "idle" {
		m.status.Pending = true
	}
	if save != nil {
		if err := save(ctx); err != nil {
			return m.fail(err)
		}
	}
	if m.pathPreflight != nil && (m.session == nil || path != m.status.Path) {
		if err := m.pathPreflight(ctx, path, m.status.Path); err != nil {
			return m.fail(err)
		}
	}
	generation := m.dirtyGeneration.Load()
	candidate, err := prepare(ctx, m.previous)
	if err != nil {
		return m.fail(err)
	}
	if candidate == nil || candidate.Stats().Ready == 0 {
		return m.fail(archive.ErrInvalidReleaseData)
	}
	releases, ok := candidate.(interface{ ReleaseIDs() []int64 })
	if !ok {
		return m.fail(archive.ErrInvalidReleaseData)
	}
	if err = candidate.Validate(ctx); err != nil {
		return m.fail(err)
	}
	if err = ctx.Err(); err != nil {
		return m.fail(err)
	}
	// 同一实际配置、同一根和完全一致的输出不卸载、不重启会话。
	if m.session != nil && m.status.ConfigID == configID && m.status.Path == path && m.status.Published == candidate.ID() {
		m.checkedGeneration = generation
		m.status.Pending, m.status.LastError, m.status.CheckNeeded = false, "", false
		return nil
	}
	if m.status.State == "idle" {
		canonical, release, err := m.reserve(ctx, path)
		if err != nil {
			return m.fail(err)
		}
		m.release = release
		m.status = Status{State: "unmounted", Path: canonical, ConfigID: configID, ReleaseIDs: releases.ReleaseIDs(), Pending: true}
	} else {
		canonical := m.status.Path
		changedPath := path != canonical
		if changedPath {
			if m.reserveTransition == nil {
				return m.fail(ErrState)
			}
			var release func() error
			canonical, release, err = m.reserveTransition(ctx, m.status.Path, path)
			if err != nil {
				return m.fail(err)
			}
			m.nextRelease = release
		}
		// 保留新根后再核对当前候选及取消状态。失败释放拟用根，不碰旧会话。
		if err = candidate.Validate(ctx); err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return m.fail(errors.Join(err, m.clearTransitionReservation()))
		}
		if err = m.stop(ctx); err != nil {
			return m.fail(errors.Join(err, m.clearTransitionReservation()))
		}
		if changedPath {
			if err = m.release(); err != nil {
				return m.fail(errors.Join(err, m.clearTransitionReservation()))
			}
			m.release, m.nextRelease = m.nextRelease, nil
		}
		m.status = Status{State: "unmounted", Path: canonical, ConfigID: configID, ReleaseIDs: releases.ReleaseIDs(), Pending: true}
	}
	if err = m.start(ctx, candidate); err != nil {
		return err
	}
	m.checkedGeneration = generation
	return nil
}

// WithPublishedSnapshot 在实际管理锁内取已发布快照，用于只读草稿预览。
// 不把失败后保留的恢复候选误当实际挂载，也不改变会话状态。
func (m *Manager) WithPublishedSnapshot(ctx context.Context, use func(Snapshot) error) error {
	if use == nil {
		return archive.ErrInvalidReleaseData
	}
	if !m.mu.TryLock() {
		return ErrBusy
	}
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.reconcile()
	if m.closing {
		return ErrState
	}
	if m.status.State == "mounted" {
		return use(m.previous)
	}
	return use(nil)
}
