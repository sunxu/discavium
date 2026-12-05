package virtualmount

import (
	"errors"
	"syscall"

	"github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/fskit"
)

func mountPlatform(path string, root fs.InodeEmbedder, options *fs.Options) (func(), func() error, error) {
	server, err := fskit.Mount(path, root, options)
	if err != nil {
		return nil, nil, err
	}
	// Upstream Server.Unmount closes communication and may force-unmount.
	// Use the previously verified normal FSKit unmount path instead.
	return server.Wait, func() error {
		err := syscall.Unmount(path, 0)
		if errors.Is(err, syscall.EBUSY) {
			return ErrBusy
		}
		return err
	}, nil
}
