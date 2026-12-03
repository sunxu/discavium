//go:build gofusebackend

package main

import (
 "context"
 "io"
 "log"
 "syscall"

 "github.com/hanwen/go-fuse/v3/fs"
 "github.com/hanwen/go-fuse/v3/fuse"
)

type flacRoot struct{ fs.Inode; view *flacView; unchanged *flacView; gate *sessionGate }
type flacNode struct{ fs.Inode; view *flacView; gate *sessionGate }

// 发布前已进入的回调可完成旧版读取；发布后进入的旧节点回调明确失败。
// 不返回旧节点的大小，避免向 Windows 共享属性缓存写入旧值。
func(n *flacNode) stale(op string)bool{
 if invalidateOldVersion && currentAudioView.Load()!=n.view{
  if traceVersion{log.Printf("STALE_REJECT op=%s size=%d",op,n.view.size)}
  return true
 }
 return false
}

func(n *flacRoot) Getattr(ctx context.Context,h fs.FileHandle,out *fuse.AttrOut)syscall.Errno{
 out.Mode=fuse.S_IFDIR|0555;out.Nlink=2;return 0
}
func(n *flacRoot) Readdir(ctx context.Context)(fs.DirStream,syscall.Errno){
 entries:=[]fuse.DirEntry{{Name:"track.flac",Mode:fuse.S_IFREG}}
 if n.unchanged!=nil{entries=append(entries,fuse.DirEntry{Name:"unchanged.flac",Mode:fuse.S_IFREG})}
 return fs.NewListDirStream(entries),0
}
func(n *flacRoot) Lookup(ctx context.Context,name string,out *fuse.EntryOut)(*fs.Inode,syscall.Errno){
 view:=n.view
 if name=="unchanged.flac"&&n.unchanged!=nil{view=n.unchanged}else if name!="track.flac"{return nil,syscall.ENOENT}
 if nextAudioView!=nil{view=currentAudioView.Load()}
 out.Mode=fuse.S_IFREG|0444;out.Nlink=1;out.Size=uint64(view.size)
 attr:=fs.StableAttr{Mode:fuse.S_IFREG}
 if nextAudioView!=nil{
  // 同一路径发布新 inode，旧打开句柄仍指向不可变版本。
  attr.Ino=2
  if view==nextAudioView{attr.Ino=3}
 }
 if traceVersion{log.Printf("LOOKUP ino=%d size=%d",attr.Ino,view.size)}
 return n.NewInode(ctx,&flacNode{view:view,gate:n.gate},attr),0
}
func(n *flacNode) Getattr(ctx context.Context,h fs.FileHandle,out *fuse.AttrOut)syscall.Errno{
 if n.stale("GETATTR"){return syscall.EIO}
 out.Mode=fuse.S_IFREG|0444;out.Nlink=1;out.Size=uint64(n.view.size)
 if traceVersion{log.Printf("GETATTR size=%d",n.view.size)}
 return 0
}
func(n *flacNode) Open(ctx context.Context,flags uint32)(fs.FileHandle,uint32,syscall.Errno){
 if n.stale("OPEN"){return nil,0,syscall.EIO}
 if flags&3!=0{return nil,0,syscall.EROFS}
 if n.gate!=nil{
  h,ok:=n.gate.acquire()
  if !ok{return nil,0,syscall.EBUSY}
  return h,0,0
 }
 if traceVersion{log.Printf("OPEN size=%d",n.view.size)}
 if nextAudioView!=nil{return nil,fuse.FOPEN_DIRECT_IO,0}
 return nil,0,0
}
func(n *flacNode) Read(ctx context.Context,h fs.FileHandle,dest []byte,off int64)(fuse.ReadResult,syscall.Errno){
 if n.stale("READ"){return nil,syscall.EIO}
 if off<0{return nil,syscall.EINVAL}
 count,err:=n.view.ReadAt(dest,off)
 if err!=nil&&err!=io.EOF{return nil,syscall.EIO}
 return fuse.ReadResultData(dest[:count]),0
}
