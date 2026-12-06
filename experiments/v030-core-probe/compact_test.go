package coreprobe

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
)

// 不生成大音频：模拟合法帧大小/采样范围，检查 64 位偏移和编号长度断点。
func TestCompactLargeOffset(t *testing.T) {
	const count = 150000
	frames := make([]Frame, count)
	prefix := make([]int64, count+1)
	for i := range frames {
		frames[i].Sample = int64(i)*16384
		prefix[i+1] = prefix[i]+int64(30000+i%13)
	}
	first, end := 13, count
	start := frames[first].Sample-17
	c := compactRange(frames, first, end, start)
	expected := make([]int64, end-first+1)
	for k:=first; k<end; k++ {
		expected[k-first+1] = expected[k-first] + prefix[k+1]-prefix[k]+int64(9+sampleNumberLength(frames[k].Sample-start))
		if actual:=c.bytesBefore(prefix,k+1);actual!=expected[k-first+1] {
			t.Fatalf("offset %d %d %d",k,actual,expected[k-first+1])
		}
	}
	size:=c.bytesBefore(prefix,end)
	if size<=1<<32 { t.Fatal("missing large case") }
	r:=rand.New(rand.NewSource(5))
	for j:=0;j<10000;j++ {
		off:=r.Int63n(size)
		k:=first+sort.Search(end-first,func(i int)bool{return c.bytesBefore(prefix,first+i+1)>off})
		if expected[k-first]>off||expected[k-first+1]<=off{t.Fatal("seek mismatch")}
	}
	t.Logf("CORE_PROBE_OFFSET_PASS go=%s platform=%s/%s logical_bytes=%d frames=%d seek_checks=10000",runtime.Version(),runtime.GOOS,runtime.GOARCH,size,end-first)
}

// 核查正式 Go 的根目录约束和观察器拒绝；不宣称是产品真实版本绑定。
func TestRootSourceObservation(t *testing.T) {
	dir:=t.TempDir()
	outside:=t.TempDir()
	p:=filepath.Join(dir,"source.flac")
	if e:=os.WriteFile(p,[]byte("fixed-source"),0600);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(filepath.Join(outside,"outside.flac"),[]byte("outside"),0600);e!=nil{t.Fatal(e)}
	root,e:=os.OpenRoot(dir);if e!=nil{t.Fatal(e)};defer root.Close()
	f,e:=root.Open("source.flac");if e!=nil{t.Fatal(e)}
	old,e:=f.Stat();if e!=nil{f.Close();t.Fatal(e)}
	current,e:=root.Stat("source.flac");if e!=nil||!os.SameFile(old,current){f.Close();t.Fatal("identity")}
	if e=f.Close();e!=nil{t.Fatal(e)}
	for _,path:=range []string{filepath.Join("..",filepath.Base(outside),"outside.flac"),filepath.Join(outside,"outside.flac")}{
		if escaped,e:=root.Open(path);e==nil{escaped.Close();t.Fatalf("escaped root: %s",path)}
	}
	if e=os.Rename(p,filepath.Join(dir,"old.flac"));e!=nil{t.Fatal(e)}
	if e=os.WriteFile(p,[]byte("fixed-source"),0600);e!=nil{t.Fatal(e)}
	now,e:=root.Stat("source.flac");if e!=nil||os.SameFile(now,old){t.Fatal("replacement missed")}
	// 链接能力依赖平台权限；明确区分未执行与通过。
	symlink:="SKIP_PERMISSION"
	if e=os.Symlink(filepath.Join(outside,"outside.flac"),filepath.Join(dir,"escape.flac"));e==nil{
		if escaped,e:=root.Open("escape.flac");e==nil{escaped.Close();t.Fatal("escaped symlink")}
		symlink="PASS"
	}else{t.Logf("symlink unavailable: %v",e)}
	t.Log(fmt.Sprintf("CORE_PROBE_ROOT_PASS go=%s platform=%s/%s parent_escape=true absolute_escape=true replacement=true symlink=%s",runtime.Version(),runtime.GOOS,runtime.GOARCH,symlink))
}
