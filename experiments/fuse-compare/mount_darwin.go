//go:build gofusebackend

package main

import (
 "github.com/hanwen/go-fuse/v3/fs"
 "syscall"
 "github.com/hanwen/go-fuse/v3/fskit"
)
func platformMount(path string,root fs.InodeEmbedder,opts *fs.Options)error{
 s,err:=fskit.Mount(path,root,opts);if err!=nil{return err}
 stopOnInput(func(){s.Unmount()})
 s.Wait();return nil
}

func startSession(path string,root fs.InodeEmbedder,opts *fs.Options)(func()error,func(),error){
 s,err:=fskit.Mount(path,root,opts);if err!=nil{return nil,nil,err}
 // 不调用上游 Unmount（先关闭通道，失败后强制卸载）。
 return func()error{return syscall.Unmount(path,0)},s.Wait,nil
}
