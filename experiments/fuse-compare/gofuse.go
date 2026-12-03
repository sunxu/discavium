//go:build gofusebackend

package main

import (
 "context"
 "log"
 "syscall"
 "time"

 "github.com/hanwen/go-fuse/v3/fs"
 "github.com/hanwen/go-fuse/v3/fuse"
)

type directory struct{
 fs.Inode
 root,flat bool
}
type file struct{fs.Inode}
func(n *directory) Getattr(ctx context.Context,h fs.FileHandle,out *fuse.AttrOut)syscall.Errno{
 out.Mode=fuse.S_IFDIR|0555;out.Nlink=2;return 0
}
func(n *directory) count()(int,bool){
 if n.root&&!n.flat{return groups,true}
 if n.flat{return groups*perGroup,false}
 return perGroup,false
}
func(n *directory) Readdir(ctx context.Context)(fs.DirStream,syscall.Errno){
 count,dirs:=n.count()
 entries:=make([]fuse.DirEntry,0,count)
 for i:=0;i<count;i++{
  if dirs{entries=append(entries,fuse.DirEntry{Name:dirName(i),Mode:fuse.S_IFDIR})}else{entries=append(entries,fuse.DirEntry{Name:fileName(i),Mode:fuse.S_IFREG})}
 }
 return fs.NewListDirStream(entries),0
}
func(n *directory) Lookup(ctx context.Context,name string,out *fuse.EntryOut)(*fs.Inode,syscall.Errno){
 count,dirs:=n.count()
 if dirs{
  if _,ok:=parseName(name,"d","",count);!ok{return nil,syscall.ENOENT}
  out.Mode=fuse.S_IFDIR|0555;out.Nlink=2
  return n.NewInode(ctx,&directory{},fs.StableAttr{Mode:fuse.S_IFDIR}),0
 }
 if _,ok:=parseName(name,"f",".bin",count);!ok{return nil,syscall.ENOENT}
 out.Mode=fuse.S_IFREG|0444;out.Nlink=1;out.Size=uint64(len(data))
 return n.NewInode(ctx,&file{},fs.StableAttr{Mode:fuse.S_IFREG}),0
}
func(n *file) Getattr(ctx context.Context,h fs.FileHandle,out *fuse.AttrOut)syscall.Errno{
 out.Mode=fuse.S_IFREG|0444;out.Nlink=1;out.Size=uint64(len(data));return 0
}
func(n *file) Open(ctx context.Context,flags uint32)(fs.FileHandle,uint32,syscall.Errno){
 if flags&3!=0{return nil,0,syscall.EROFS};return nil,0,0
}
func(n *file) Read(ctx context.Context,h fs.FileHandle,dest []byte,off int64)(fuse.ReadResult,syscall.Errno){
 if off<0{return nil,syscall.EINVAL}
 if off>=int64(len(data)){return fuse.ReadResultData(nil),0}
 end:=min(int64(len(data)),off+int64(len(dest)))
 return fuse.ReadResultData([]byte(data[off:end])),0
}
func mount(path string,flat bool)error{
 ttl:=time.Second
 var root fs.InodeEmbedder=&directory{root:true,flat:flat}
 if audioView!=nil{
  r:=&flacRoot{view:audioView}
  root=r
  publishNotify=func(){log.Printf("VERSION_NOTIFY status=%v",r.NotifyEntry("track.flac"))}
  // 版本实验先验证最保守的零属性/目录 TTL，不作为生产缓存策略。
  if nextAudioView!=nil{ttl=0}
 }
 return platformMount(path,root,&fs.Options{
  MountOptions:fuse.MountOptions{Options:[]string{"ro"}},
  EntryTimeout:&ttl,AttrTimeout:&ttl,
 })
}
