//go:build gofusebackend

package main

import (
 "bytes"
 "context"
 "syscall"
 "testing"

 "github.com/hanwen/go-fuse/v3/fuse"
)

func TestStaleNodeReject(t *testing.T){
 raw:=testSource(t)
 a,err:=newFLACView(bytes.NewReader(raw),int64(len(raw)),"A",testPicture(t));if err!=nil{t.Fatal(err)}
 b,err:=newFLACView(bytes.NewReader(raw),int64(len(raw)),"longer B",testPicture(t));if err!=nil{t.Fatal(err)}
 saved:=currentAudioView.Load()
 oldFlag:=invalidateOldVersion
 t.Cleanup(func(){currentAudioView.Store(saved);invalidateOldVersion=oldFlag})
 invalidateOldVersion=true
 currentAudioView.Store(a)
 old:=&flacNode{view:a}
 newNode:=&flacNode{view:b}
 ctx:=context.Background()
 var attr fuse.AttrOut
 if old.Getattr(ctx,nil,&attr)!=0||attr.Size!=uint64(a.size){t.Fatal("old initial attr")}
 if _,e:=old.Read(ctx,nil,make([]byte,4),0);e!=0{t.Fatal("old initial read",e)}
 currentAudioView.Store(b)
 if old.Getattr(ctx,nil,&attr)!=syscall.EIO{t.Fatal("stale attr accepted")}
 if _,_,e:=old.Open(ctx,0);e!=syscall.EIO{t.Fatal("stale open accepted")}
 if _,e:=old.Read(ctx,nil,make([]byte,4),0);e!=syscall.EIO{t.Fatal("stale read accepted")}
 if newNode.Getattr(ctx,nil,&attr)!=0||attr.Size!=uint64(b.size){t.Fatal("new attr incorrect")}
 if _,e:=newNode.Read(ctx,nil,make([]byte,4),0);e!=0{t.Fatal("new read failed",e)}
}
