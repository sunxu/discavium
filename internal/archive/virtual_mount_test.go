package archive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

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
