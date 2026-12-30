package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unicode/utf8"
)

// S2 FIX-02/03 补充：中文与空格路径、校验后替换、权限模拟错误。
func TestMountPathExtraIdentityAndErrors(t *testing.T) {
	ctx := t.Context()
	base, err := CanonicalDir(t.TempDir())
	check(t, err)
	data := filepath.Join(base, "management")
	root := filepath.Join(base, "source")
	check(t, os.Mkdir(data, 0700))
	check(t, os.Mkdir(root, 0700))
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	typed := func(e error, reason string) {
		t.Helper()
		var me *MountPathError
		if !errors.As(e, &me) || !errors.Is(e, ErrVirtualMountPath) || me.Reason != reason || me.Message == "" {
			t.Fatalf("expected %s, actual %v", reason, e)
		}
	}

	// 中文与空格目标：身份与既有路径一致，允许建立有效挂载。
	cn := filepath.Join(base, "专辑 副本")
	if runtime.GOOS != "windows" {
		check(t, os.Mkdir(cn, 0700))
	}
	if MountPathIdentity(cn+string(os.PathSeparator)) != cn {
		t.Fatal("中文空格路径尾分隔符身份不一致", cn)
	}
	p1, _, err := s.ReserveVirtualMount(ctx, cn)
	check(t, err)
	check(t, s.CheckReservedVirtualMount(ctx, p1))
	// 已保留路径的重复占用被拒绝；自有路径预检仍可通过。
	_, _, err = s.ReserveVirtualMount(ctx, cn+string(os.PathSeparator))
	typed(err, "conflict")
	check(t, s.PreflightVirtualMountPath(ctx, cn+string(os.PathSeparator), cn))

	// 校验后替换：目标被换成含子目录的目录时报 not_empty；移除后换成
	// 另一个空目录（身份键改变）报 changed。两种结果都要求 singleton=1
	// 保留记录仍存在且路径匹配，否则只能报 conflict。
	// 身份键为 dev:inode；部分文件系统会立即复用被删除目录的 inode，
	// 因此先在原目标仍存在时创建 guard 目录（同盘共存必为不同 inode），
	// 再删除原目标并把 guard 移入，保证身份键必然变化。
	if runtime.GOOS != "windows" {
		check(t, os.Mkdir(filepath.Join(cn, "other"), 0700))
		typed(s.CheckReservedVirtualMount(ctx, p1), "not_empty")
		check(t, os.Remove(filepath.Join(cn, "other")))
		guard := filepath.Join(base, "guard-replaced")
		check(t, os.Mkdir(guard, 0700))
		check(t, os.Remove(cn))
		check(t, os.Rename(guard, cn))
		typed(s.CheckReservedVirtualMount(ctx, p1), "changed")
	}

	// 权限拒绝：目标目录权限全拒时 os.Open 返回 EACCES，映射为 permission；
	// 此时第二次保留同一目标同样在路径检查阶段失败，保留记录不被破坏。
	if runtime.GOOS != "windows" {
		check(t, os.Chmod(cn, 0o000))
		defer os.Chmod(cn, 0o700) //nolint:gosec // 测试恢复权限
		typed(s.CheckReservedVirtualMount(ctx, p1), "permission")
		_, _, err = s.ReserveVirtualMount(ctx, cn)
		typed(err, "permission")
	}

	// 相对路径：无法安全解析，须报 format，且不产生保留。
	_, _, err = s.ReserveVirtualMount(ctx, "relative")
	typed(err, "format")

	// 非法 UTF-8 字节：格式检查在任何文件系统访问前执行，无需目标存在，
	// 直接报 format 且不产生保留。（HTTP JSON 层会将非法字节替换为
	// U+FFFD，因此该场景只能在档案层覆盖。）
	bad := base + string(os.PathSeparator) + "\xff\xfe目标"
	if utf8.ValidString(bad) {
		t.Fatal("夹具路径应当包含非法 UTF-8 字节")
	}
	_, _, err = s.ReserveVirtualMount(ctx, bad)
	typed(err, "format")
	if err := s.PreflightVirtualMountPath(ctx, bad, ""); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatalf("非法 UTF-8 预检应报挂载路径错误，实际 %v", err)
	}
}

func TestVirtualMountReservation(t *testing.T) {
	ctx := context.Background()
	base, err := CanonicalDir(t.TempDir())
	check(t, err)
	data := filepath.Join(base, "management")
	root := filepath.Join(base, "source")
	mount := filepath.Join(base, "mount")
	check(t, os.Mkdir(data, 0700))
	check(t, os.Mkdir(root, 0700))
	if runtime.GOOS != "windows" {
		check(t, os.Mkdir(mount, 0700))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, err = s.Scan(ctx, root, false)
	check(t, err)
	inside := filepath.Join(root, "inside")
	if runtime.GOOS != "windows" {
		check(t, os.Mkdir(inside, 0700))
	}
	if _, _, err = s.ReserveVirtualMount(ctx, inside); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("source overlap accepted", err)
	}
	p, release, err := s.ReserveVirtualMount(ctx, mount)
	check(t, err)
	check(t, s.CheckReservedVirtualMount(ctx, p))
	other, err := Open(ctx, data)
	check(t, err)
	defer other.Close()
	if _, _, err = other.ReserveVirtualMount(ctx, mount); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("second reservation accepted", err)
	}
	if _, err = other.Scan(ctx, base, false); err == nil {
		t.Fatal("overlapping scan accepted")
	}
	if runtime.GOOS == "windows" {
		check(t, os.Mkdir(mount, 0700))
	}
	check(t, os.WriteFile(filepath.Join(mount, "occupied"), []byte("keep"), 0600))
	if _, err = other.Scan(ctx, mount, false); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("reserved path imported", err)
	}
	if err = release(); err == nil {
		t.Fatal("released unconfirmed mountpoint")
	}
	check(t, os.Remove(filepath.Join(mount, "occupied")))
	if runtime.GOOS == "windows" {
		check(t, os.Remove(mount))
	}
	check(t, release())
	_, next, err := other.ReserveVirtualMount(ctx, mount)
	check(t, err)
	check(t, next())
}

func TestVirtualMountTransitionReservation(t *testing.T) {
	ctx := t.Context()
	base, err := CanonicalDir(t.TempDir())
	check(t, err)
	data := filepath.Join(base, "management")
	oldPath, newPath, third := filepath.Join(base, "old"), filepath.Join(base, "new"), filepath.Join(base, "third")
	check(t, os.Mkdir(data, 0700))
	if runtime.GOOS != "windows" {
		for _, p := range []string{oldPath, newPath, third} {
			check(t, os.Mkdir(p, 0700))
		}
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	_, oldRelease, err := s.ReserveVirtualMount(ctx, oldPath)
	check(t, err)
	_, nextRelease, err := s.ReserveVirtualMountTransition(ctx, oldPath, newPath)
	check(t, err)
	check(t, s.CheckReservedVirtualMount(ctx, oldPath))
	if err := s.CheckReservedVirtualMount(ctx, newPath); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("待切换目标可提前启动", err)
	}
	if _, _, err = s.ReserveVirtualMountTransition(ctx, oldPath, third); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("允许第二个切换保留", err)
	}
	if _, _, err = s.ReserveVirtualMount(ctx, third); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("允许第二实际会话", err)
	}
	if runtime.GOOS == "windows" {
		check(t, os.Mkdir(newPath, 0700))
	}
	if _, err = s.Scan(ctx, newPath, false); !errors.Is(err, ErrVirtualMountPath) {
		t.Fatal("拟用根未受扫描保护", err)
	}
	if runtime.GOOS == "windows" {
		check(t, os.Remove(newPath))
	}
	check(t, nextRelease())
	check(t, s.CheckReservedVirtualMount(ctx, oldPath))
	_, nextRelease, err = s.ReserveVirtualMountTransition(ctx, oldPath, newPath)
	check(t, err)
	check(t, oldRelease())
	check(t, s.CheckReservedVirtualMount(ctx, newPath))
	check(t, nextRelease())
	_, release, err := s.ReserveVirtualMount(ctx, third)
	check(t, err)
	check(t, release())
}

func TestMountPathTrailingIdentityAndRecovery(t *testing.T) {
	ctx := t.Context()
	base, err := CanonicalDir(t.TempDir())
	check(t, err)
	data := filepath.Join(base, "management")
	check(t, os.Mkdir(data, 0700))
	target := filepath.Join(base, "mount")
	absent := runtime.GOOS == "windows"
	if !absent {
		check(t, os.Mkdir(target, 0700))
	}
	s, err := Open(ctx, data)
	check(t, err)
	defer s.Close()
	suffix := string(os.PathSeparator)
	typed := func(e error, reason string) {
		t.Helper()
		var me *MountPathError
		if !errors.As(e, &me) || !errors.Is(e, ErrVirtualMountPath) || me.Reason != reason || me.Message == "" {
			t.Fatalf("expected %s, actual %v", reason, e)
		}
	}
	for _, path := range []string{target, target + suffix, target + suffix + suffix} {
		if MountPathIdentity(path) != target {
			t.Fatal("尾分隔符身份不一致", path)
		}
		check(t, s.PreflightVirtualMountPath(ctx, path, ""))
	}
	// 内部 . 或 .. 不因尾部修正而变成另一个安全目录。
	for _, path := range []string{"relative", base + suffix + "." + suffix + "mount" + suffix, base + suffix + ".." + suffix + "mount" + suffix, filepath.VolumeName(base) + suffix} {
		_, _, e := inspectMountPath(path, absent)
		typed(e, "format")
	}
	if runtime.GOOS != "windows" {
		literal := filepath.Join(base, "backslash\\")
		check(t, os.Mkdir(literal, 0700))
		p, _, e := inspectMountPath(literal+"/", false)
		check(t, e)
		if p != literal {
			t.Fatal("POSIX 反斜杠被错误删除")
		}
	}
	p, release, e := s.ReserveVirtualMount(ctx, target+suffix)
	check(t, e)
	if p != target {
		t.Fatal("实际身份不一致")
	}
	check(t, s.CheckReservedVirtualMount(ctx, target+suffix))
	check(t, s.RememberVirtualLibraryMountPath(ctx, p+suffix))
	remembered, e := s.LastVirtualLibraryMountPath(ctx)
	check(t, e)
	if remembered != target {
		t.Fatal(remembered)
	}
	typed(s.PreflightVirtualMountPath(ctx, filepath.Join(base, "other"), ""), func() string {
		if absent {
			return "conflict"
		}
		return "missing"
	}())
	check(t, release())
	missing := filepath.Join(base, "missing", "target")
	_, _, e = inspectMountPath(missing, absent)
	if absent {
		typed(e, "parent_missing")
	} else {
		typed(e, "missing")
	}
	if absent {
		check(t, os.Mkdir(target, 0700))
	}
	occupied := filepath.Join(target, "preserve.txt")
	check(t, os.WriteFile(occupied, []byte("keep"), 0600))
	_, _, e = inspectMountPath(target, absent)
	if absent {
		typed(e, "exists")
	} else {
		typed(e, "not_empty")
	}
	got, e := os.ReadFile(occupied)
	check(t, e)
	if string(got) != "keep" {
		t.Fatal("非空目录内容改变")
	}
	if !absent {
		_, _, e = inspectMountPath(occupied, false)
		typed(e, "not_directory")
		// 拒绝链接路径，不尝试删除或清空链接指向目录。
		link := filepath.Join(base, "alias")
		check(t, os.Symlink(target, link))
		_, _, e = inspectMountPath(link+suffix, false)
		typed(e, "not_directory")
	}
	typed(s.PreflightVirtualMountPath(ctx, data, ""), func() string {
		if absent {
			return "exists"
		}
		return "not_empty"
	}())
}
