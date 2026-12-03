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

func startSession(path string,root fs.InodeEmbedder,opts *fs.Options)(func()error,func(),error){
 s,err:=winfsp.Mount(path,root,opts);if err!=nil{return nil,nil,err}
 // WinFsp Unmount 会释放仍打开的句柄；仅在 fixture 的 gate 排空后调用。
 // 此处不是通用的 Windows 安全卸载证明。
 return s.Unmount,s.Wait,nil
}
