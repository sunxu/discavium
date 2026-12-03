//go:build cgobackend

package main

import (
 "fmt"
 "strings"

 "github.com/winfsp/cgofuse/fuse"
)

type synthetic struct {
 fuse.FileSystemBase
 flat bool
}

// 返回 1（目录）、2（文件）或 0（不存在）。
func (s *synthetic) kind(path string) int {
 if path=="/" { return 1 }
 parts:=strings.Split(strings.TrimPrefix(path,"/"),"/")
 if s.flat {
  if len(parts)==1 { if _,ok:=parseName(parts[0],"f",".bin",groups*perGroup);ok{return 2} }
  return 0
 }
 if len(parts)>2{return 0}
 if _,ok:=parseName(parts[0],"d","",groups);!ok{return 0}
 if len(parts)==1{return 1}
 if _,ok:=parseName(parts[1],"f",".bin",perGroup);ok{return 2}
 return 0
}
func (s *synthetic) Getattr(path string, st *fuse.Stat_t, fh uint64) int {
 switch s.kind(path){
 case 1:st.Mode=fuse.S_IFDIR|0555;st.Nlink=2
 case 2:st.Mode=fuse.S_IFREG|0444;st.Nlink=1;st.Size=int64(len(data))
 default:return -fuse.ENOENT
 }
 return 0
}
func (s *synthetic) Opendir(path string)(int,uint64){
 if s.kind(path)!=1{return -fuse.ENOTDIR,0};return 0,0
}
func (s *synthetic) Releasedir(path string,fh uint64)int{return 0}
func (s *synthetic) Readdir(path string, fill func(string,*fuse.Stat_t,int64)bool, ofst int64,fh uint64) int {
 if s.kind(path)!=1{return -fuse.ENOTDIR}
 dirs:=path=="/"&&!s.flat
 count:=perGroup
 if dirs{count=groups}else if s.flat{count=groups*perGroup}
 // 支持带偏移的目录读取；填充器返回 false 时停止。
 if ofst<0{return -fuse.EINVAL}
 for i:=ofst;i<int64(count+2);i++{
  var n string
  switch i {case 0:n=".";case 1:n="..";default:if dirs{n=dirName(int(i)-2)}else{n=fileName(int(i)-2)}}
  if !fill(n,nil,i+1){break}
 }
 return 0
}
func (s *synthetic) Open(path string, flags int)(int,uint64){
 if s.kind(path)!=2{return -fuse.ENOENT,0}
 if flags&3!=0{return -fuse.EROFS,0}
 return 0,0
}
func (s *synthetic) Read(path string, buf []byte, off int64,fh uint64)int{
 if s.kind(path)!=2{return -fuse.ENOENT}
 if off<0{return -fuse.EINVAL};if off>=int64(len(data)){return 0}
 return copy(buf,data[off:])
}
func (s *synthetic) Release(path string,fh uint64)int{return 0}
func mount(path string,flat bool)error{
 h:=fuse.NewFileSystemHost(&synthetic{flat:flat})
 stopOnInput(func(){h.Unmount()})
 if !h.Mount(path,[]string{"-o","ro"}){return fmt.Errorf("挂载或运行失败")}
 return nil
}
