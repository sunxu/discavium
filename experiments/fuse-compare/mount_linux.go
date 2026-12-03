//go:build gofusebackend

package main

import (
 "github.com/hanwen/go-fuse/v3/fs"
 "os/exec"
 
)
func platformMount(path string,root fs.InodeEmbedder,opts *fs.Options)error{
 s,err:=fs.Mount(path,root,opts);if err!=nil{return err}
 stopOnInput(func(){s.Unmount()})
 s.Wait();return nil
}

func startSession(path string,root fs.InodeEmbedder,opts *fs.Options)(func()error,func(),error){
 s,err:=fs.Mount(path,root,opts);if err!=nil{return nil,nil,err}
 return func()error{return exec.Command("fusermount3","-u",path).Run()},s.Wait,nil
}
