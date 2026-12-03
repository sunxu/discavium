//go:build gofusebackend

package main

import (
 "github.com/hanwen/go-fuse/v3/fs"
 "github.com/hanwen/go-fuse/v3/winfsp"
)
func platformMount(path string,root fs.InodeEmbedder,opts *fs.Options)error{
 s,err:=winfsp.Mount(path,root,opts);if err!=nil{return err}
 stopOnInput(func(){s.Unmount()})
 s.Wait();return nil
}
