//go:build gofusebackend

package main

import (
 "bufio"
 "context"
 "errors"
 "fmt"
 "log"
 "os"
 "sync"
 "syscall"
 "time"

 "github.com/hanwen/go-fuse/v3/fs"
 "github.com/hanwen/go-fuse/v3/fuse"
)

// 有限 fixture：只跟踪普通文件 Open/Release，不声称覆盖目录、映射或 OS 隐藏句柄。
type sessionGate struct{ mu sync.Mutex; active int; draining bool }
type sessionHandle struct{ gate *sessionGate; once sync.Once }
func(g *sessionGate) acquire()(*sessionHandle,bool){
 g.mu.Lock();defer g.mu.Unlock()
 if g.draining{return nil,false}
 g.active++
 return &sessionHandle{gate:g},true
}
func(h *sessionHandle) Release(context.Context)syscall.Errno{
 h.once.Do(func(){h.gate.mu.Lock();h.gate.active--;h.gate.mu.Unlock()})
 return 0
}
func(g *sessionGate) begin()bool{
 g.mu.Lock();defer g.mu.Unlock()
 if g.active!=0||g.draining{return false}
 g.draining=true;return true
}
func(g *sessionGate) cancel(){g.mu.Lock();g.draining=false;g.mu.Unlock()}

type mountSession struct{ gate *sessionGate; normalUnmount func()error; done chan struct{} }
func newSession(path string,view,unchanged *flacView)(*mountSession,error){
 g:=&sessionGate{}
 ttl:=time.Second
 root:=&flacRoot{view:view,unchanged:unchanged,gate:g}
 stop,wait,err:=startSession(path,root,&fs.Options{MountOptions:fuse.MountOptions{Options:[]string{"ro"}},EntryTimeout:&ttl,AttrTimeout:&ttl})
 if err!=nil{return nil,err}
 s:=&mountSession{gate:g,normalUnmount:stop,done:make(chan struct{})}
 go func(){wait();close(s.done)}()
 return s,nil
}
func(s *mountSession) closeSafely()error{
 if !s.gate.begin(){return syscall.EBUSY}
 if err:=s.normalUnmount();err!=nil{s.gate.cancel();return err}
 select{
 case <-s.done:return nil
 case <-time.After(10*time.Second):return errors.New("卸载后会话未退出，禁止继续挂载")
 }
}
func runRemount(path string,a,b *flacView)error{
 // a/b 已生成，第二个文件直接复用 a 引用，不再计算头部。仅演示同进程引用复用。
 s,err:=newSession(path,a,a);if err!=nil{return err}
 log.Printf("SESSION_READY version=A pid=%d",os.Getpid())
 pending:=false
 scanner:=bufio.NewScanner(os.Stdin)
 for scanner.Scan(){
  switch scanner.Text(){
  case "prepare":
   pending=true;log.Print("PENDING_B")
  case "refresh","fail-next":
   if !pending{log.Print("NO_PENDING");continue}
   if s!=nil{
    if err=s.closeSafely();err!=nil{
     // 已关闭入口但会话未退出不允许恢复接受打开。
     s.gate.mu.Lock();draining:=s.gate.draining;s.gate.mu.Unlock()
     if draining{return err}
     log.Printf("REFRESH_REFUSED error=%v",err);continue
    }
    s=nil;log.Print("SESSION_UNMOUNTED")
   }
   if scanner.Text()=="fail-next"{
    // 确定性故障注入，只验证卸载后失败状态/重试，不冒充真实 OS 挂载错误。
    log.Print("REFRESH_FAILED pending=B injected=true");continue
   }
   s,err=newSession(path,b,a)
   if err!=nil{log.Printf("REFRESH_FAILED pending=B error=%v",err);continue}
   pending=false;log.Printf("SESSION_READY version=B pid=%d reused_unchanged=true",os.Getpid())
  case "stop":
   if s==nil{return nil}
   if err=s.closeSafely();err!=nil{log.Printf("STOP_REFUSED error=%v",err);continue}
   return nil
  default:return fmt.Errorf("未知控制命令 %q",scanner.Text())
  }
 }
 return errors.New("控制输入提前结束")
}
