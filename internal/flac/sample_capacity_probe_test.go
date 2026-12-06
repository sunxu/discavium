package flac

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/sunxu/discavium/internal/cue"
)

func TestSampleViewCapacityProbe(t *testing.T) {
	const total=44100*300
	format:=frameFormat{44100,16}
	var stream [34]byte
	binary.BigEndian.PutUint16(stream[:],4096)
	binary.BigEndian.PutUint16(stream[2:],4096)
	binary.BigEndian.PutUint64(stream[10:],uint64(format.rate)<<44|1<<41|15<<36|total)
	b:=append([]byte("fLaC"),0x80,0,0,34)
	b=append(b,stream[:]...)
	for at:=int64(0);at<total;{
		n:=int(min(int64(4096),total-at))
		b=append(b,encodeSilence(at,n,format)...)
		at+=int64(n)
	}
	src:=&measuredFrameSource{ReaderAt:bytes.NewReader(b)}
	start:=time.Now()
	idx,e:=BuildFrameIndex(t.Context(),src,int64(len(b)),8<<20)
	if e!=nil{t.Fatal(e)}
	t.Logf("CUE_CAPACITY_INDEX_PASS source_bytes=%d samples=%d frames=%d index_bytes=%d cold_ms=%.3f",len(b),idx.TotalSamples(),idx.FrameCount(),idx.RetainedBytes(),float64(time.Since(start).Microseconds())/1000)
	type attr struct{start,end,size,header int64}
	for _,count:=range []int{1000,10000,100000}{
		runtime.GC()
		var before,after runtime.MemStats
		runtime.ReadMemStats(&before)
		src.bytes.Store(0)
		attrs:=make([]attr,count)
		times:=make([]int64,count)
		maxPlan:=int64(0)
		start:=time.Now()
		for j:=range attrs{
			k:=j%(len(idx.frames)-640)
			a,z:=idx.frames[k].sample,idx.frames[k+640].sample
			t0:=time.Now()
			v,e:=NewSampleView(t.Context(),[]IndexedSource{{Index:idx,Reader:src}},[]cue.Span{{Source:0,Start:a,End:z}},[]string{fmt.Sprintf("TITLE=Track %d",j)},nil,8<<20)
			if e!=nil||v.ReusedSamples()!=z-a||len(v.runs)!=1{t.Fatal(j,e)}
			times[j]=time.Since(t0).Nanoseconds()
			attrs[j]=attr{a,z,v.Size(),v.HeaderSize()}
			maxPlan=max(maxPlan,v.RetainedBytes())
		}
		elapsed:=time.Since(start)
		runtime.GC()
		runtime.ReadMemStats(&after)
		if src.bytes.Load()!=0{t.Fatal("对齐暖计划不应读取源音频")}
		sort.Slice(times,func(i,j int)bool{return times[i]<times[j]})
		var rss []string
		if p,e:=os.ReadFile("/proc/self/status");e==nil{for _,line:=range strings.Split(string(p),"\n"){if strings.HasPrefix(line,"VmRSS:")||strings.HasPrefix(line,"VmHWM:"){rss=append(rss,strings.TrimSpace(line))}}}
		t.Logf("CUE_CAPACITY_ATTR_PASS count=%d warm_total_ms=%.3f p50_us=%.3f p95_us=%.3f source_read=%d attr_bytes=%d max_plan_bytes=%d heap_delta=%d total_alloc=%d rss=%v",count,float64(elapsed.Microseconds())/1000,float64(times[count/2])/1000,float64(times[count*95/100])/1000,src.bytes.Load(),uintptr(count)*unsafe.Sizeof(attr{}),maxPlan,int64(after.HeapAlloc)-int64(before.HeapAlloc),after.TotalAlloc-before.TotalAlloc,rss)
		runtime.KeepAlive(attrs)
		runtime.KeepAlive(times)
	}
}
