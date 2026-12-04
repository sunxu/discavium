package virtualmount

import (
	"os/exec"

	"github.com/hanwen/go-fuse/v3/fs"
)

func mountPlatform(path string, root fs.InodeEmbedder, options *fs.Options) (func(), func() error, error) {
	unmount, err := exec.LookPath("fusermount3")
	if err != nil {
		return nil, nil, err
	}
	server, err := fs.Mount(path, root, options)
	if err != nil {
		return nil, nil, err
	}
	return server.Wait, func() error { return exec.Command(unmount, "-u", path).Run() }, nil
}
