package virtualmount

import (
	"github.com/hanwen/go-fuse/v3/fs"
	"github.com/hanwen/go-fuse/v3/winfsp"
)

func mountPlatform(path string, root fs.InodeEmbedder, options *fs.Options) (func(), func() error, error) {
	server, err := winfsp.Mount(path, root, options)
	if err != nil {
		return nil, nil, err
	}
	// WinFsp's adapter releases remaining handles on stop. The controller
	// first drains the gate tracking file AND directory handles.
	return server.Wait, server.Unmount, nil
}
