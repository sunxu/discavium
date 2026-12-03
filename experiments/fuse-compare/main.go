package main

import (
 "flag"
 "fmt"
 "log"
 "io"
 "os"
 "bufio"
 "strconv"
 "strings"
 "sync/atomic"
)

// 合成目录：100 个目录，每目录 1000 文件，所有文件共享固定字节。
// 不包含真实音乐、数据库或产品代码。
const groups = 100
const perGroup = 1000
const data = "Discavium synthetic read-only fixture: 0123456789abcdefghijklmnopqrstuvwxyz\n"

func dirName(i int) string { return fmt.Sprintf("d%03d", i) }
func fileName(i int) string { return fmt.Sprintf("f%06d.bin", i) }
func parseName(s, prefix, suffix string, count int) (int, bool) {
 if !strings.HasPrefix(s,prefix) || !strings.HasSuffix(s,suffix) { return 0,false }
 n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(s,prefix),suffix))
 if err != nil || n < 0 || n >= count { return 0,false }
 if prefix=="d" { return n,s==dirName(n) }
 return n,s==fileName(n)
}

// 仅实验控制：收到一行标准输入后主动卸载，供桌面系统冒烟测试使用。
var controlled bool
var traceVersion bool
var notifyVersion bool
var invalidateOldVersion bool
var publishNotify func()
func stopOnInput(unmount func()) {
 if !controlled { return }
 go func(){
  scanner:=bufio.NewScanner(os.Stdin)
  for scanner.Scan(){
   switch scanner.Text(){
   case "next":
    if nextAudioView==nil{log.Print("VERSION_UNAVAILABLE");continue}
    currentAudioView.Store(nextAudioView)
    if notifyVersion && publishNotify!=nil{publishNotify()}
    log.Print("VERSION_PUBLISHED")
   case "stop":
    unmount();return
   default:log.Print("UNKNOWN_CONTROL")
   }
  }
 }()
}

// 仅实验模式：固定源文件与两个预生成版本；原子引用切换。
var audioView *flacView
var nextAudioView *flacView
var currentAudioView atomic.Pointer[flacView]

func main() {
 path:=flag.String("mount","","挂载目录")
 flat:=flag.Bool("flat",false,"单目录 100000 个文件")
 flag.BoolVar(&controlled,"control",false,"通过标准输入请求卸载")
 flag.BoolVar(&traceVersion,"version-trace",false,"记录版本属性回调")
 flag.BoolVar(&notifyVersion,"version-notify",false,"发布时尝试目录项失效通知")
 flag.BoolVar(&invalidateOldVersion,"version-invalidate-old",false,"发布后拒绝旧节点的属性、打开及读取操作")
 source:=flag.String("flac-source","","实验 FLAC 原件")
 cover:=flag.String("flac-cover","","替换封面 PNG")
 title:=flag.String("flac-title","Discavium 虚拟标题","替换标题")
 nextTitle:=flag.String("flac-next-title","","实验第二版标题，启用版本切换")
 remountTest:=flag.Bool("remount-test",false,"独立重挂载实验")
 emit:=flag.Bool("emit-flac",false,"将测试视图输出到标准输出，不挂载")
 flag.Parse()
 if *source!="" {
  f,err:=os.Open(*source);if err!=nil{log.Fatal(err)}
  defer f.Close()
  st,err:=f.Stat();if err!=nil{log.Fatal(err)}
  picture,err:=os.ReadFile(*cover);if err!=nil{log.Fatal(err)}
  audioView,err=newFLACView(f,st.Size(),*title,picture);if err!=nil{log.Fatal(err)}
  currentAudioView.Store(audioView)
  if *nextTitle!=""{
   nextAudioView,err=newFLACView(f,st.Size(),*nextTitle,picture);if err!=nil{log.Fatal(err)}
  }
  if *emit{
   if _,err=io.Copy(os.Stdout,io.NewSectionReader(audioView,0,audioView.size));err!=nil{log.Fatal(err)}
   return
  }
 } else if *emit {log.Fatal("缺少 FLAC 原件")}
 if *path=="" {log.Fatal("必须指定挂载目录")}
 if *remountTest {
  if audioView==nil||nextAudioView==nil{log.Fatal("缺少两个实验版本")}
  a,b:=audioView,nextAudioView
  nextAudioView=nil // 本模式完全禁用挂载中动态发布。
  if err:=runRemount(*path,a,b);err!=nil{log.Fatal(err)}
  return
 }
 if err:=mount(*path,*flat);err!=nil {log.Fatal(err)}
}
