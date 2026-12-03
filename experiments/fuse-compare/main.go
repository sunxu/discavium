package main

import (
 "flag"
 "fmt"
 "log"
 "strconv"
 "strings"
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

func main() {
 path:=flag.String("mount","","挂载目录")
 flat:=flag.Bool("flat",false,"单目录 100000 个文件")
 flag.Parse()
 if *path=="" {log.Fatal("必须指定挂载目录")}
 if err:=mount(*path,*flat);err!=nil {log.Fatal(err)}
}
