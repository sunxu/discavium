package ape

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"testing"
	"time"
)

// TestC5000ProductionBudget 复用 S0 固定 360 秒合成 PCM 参考，不需要私有音频。
// 仅在专项性能环境显式提供同一参考/编码文件及采样位置；CI 快速测试另行执行。
func TestC5000ProductionBudget(t *testing.T) {
	encoded, ref, pos := os.Getenv("APE_BUDGET_SOURCE"), os.Getenv("APE_BUDGET_REFERENCE"), os.Getenv("APE_BUDGET_POSITIONS")
	if encoded == "" || ref == "" || pos == "" {
		t.Skip("专项长样本性能测试需明确提供固定参考")
	}
	ctx := t.Context()
	reference, err := os.Open(ref)
	if err != nil {
		t.Fatal(err)
	}
	defer reference.Close()
	h := sha256.New()
	if _, err = io.Copy(h, io.NewSectionReader(reference, 44, 15876000*4)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != "2130a444ddc1d8111a2f9fd21865dba9e99fd6bb8608d421911417c9c437eb5c" {
		t.Fatal("固定 PCM 摘要不符")
	}
	p, err := os.ReadFile(pos)
	if err != nil {
		t.Fatal(err)
	}
	var starts []int64
	if err = json.Unmarshal(p, &starts); err != nil || len(starts) != 46 {
		t.Fatal("固定样本位置不符", err)
	}
	f, d := openFixture(t, encoded)
	if d.Format().Samples != 15876000 || d.Format().FrameSamples != 1179648 {
		t.Fatal(d.Format())
	}
	const count int64 = 16384
	check := func(dec *Decoder, start int64, cached bool) (float64, error) {
		now := time.Now()
		got := make([]byte, count*4)
		if cached {
			view, e := NewWave(dec, 0, dec.Format().Samples)
			if e != nil {
				return 0, e
			}
			n, e := view.ReadAtContext(ctx, got, 44+start*4)
			if e != nil || n != len(got) {
				return 0, fmt.Errorf("缓存读取失败 %d %v", n, e)
			}
		} else {
			bpf := dec.Format().FrameSamples
			for done := int64(0); done < count; {
				i := start + done
				idx, off := i/bpf, i%bpf
				frame, e := dec.ReadFrame(ctx, idx)
				if e != nil {
					return 0, e
				}
				n := min(count-done, int64(len(frame))/4-off)
				if n <= 0 {
					return 0, ErrInvalid
				}
				copy(got[done*4:], frame[off*4:(off+n)*4])
				done += n
			}
		}
		ms := float64(time.Since(now).Microseconds()) / 1000
		want := make([]byte, len(got))
		n, e := reference.ReadAt(want, 44+start*4)
		if e != nil || n != len(want) || !bytes.Equal(got, want) {
			return 0, fmt.Errorf("PCM 不符 sample=%d", start)
		}
		return ms, nil
	}
	stats := func(name string, values []float64) {
		v := append([]float64(nil), values...)
		sort.Float64s(v)
		t.Logf("%s n=%d first_ms=%.3f p50_ms=%.3f p95_ms=%.3f max_ms=%.3f", name, len(v), values[0], v[(len(v)+1)/2-1], v[(95*len(v)+99)/100-1], v[len(v)-1])
	}
	b := d.Format().FrameSamples
	if os.Getenv("APE_BUDGET_RESOURCE_ONLY") != "1" {
		var uncached []float64
		for _, start := range starts {
			ms, e := check(d, start, false)
			if e != nil {
				t.Fatal(e)
			}
			uncached = append(uncached, ms)
		}
		stats("uncached", uncached)
		t.Logf("uncached physical_read_bytes=%d cache_bytes=%d", d.ReadBytes(), d.cacheBytes)
		d.Close()
		f.Close()
		f, d = openFixture(t, encoded)
		var cacheReads []float64
		for i := 0; i < 4; i++ {
			for _, start := range []int64{b*9 + 200, b*2 + 200, b*6 + 200} {
				ms, e := check(d, start, true)
				if e != nil {
					t.Fatal(e)
				}
				cacheReads = append(cacheReads, ms)
			}
		}
		stats("cached_all", cacheReads)
		stats("cached_warm", cacheReads[3:])
		t.Logf("cache physical_read_bytes=%d cache_bytes=%d", d.ReadBytes(), d.cacheBytes)
		d.Close()
		f.Close()
	} else {
		d.Close()
		f.Close()
	}
	// 两个真实子进程并发，独立源句柄。所有 PCM 仍与固定参考比对。
	f1, d1 := openFixture(t, encoded)
	f2, d2 := openFixture(t, encoded)
	var wg sync.WaitGroup
	var pair [2][]float64
	errors := make(chan error, 2)
	for i, dec := range []*Decoder{d1, d2} {
		wg.Add(1)
		go func(i int, dec *Decoder) {
			defer wg.Done()
			positions := [][]int64{{b + 100, b*7 + 100, b*3 + 100}, {b*10 + 100, 100, b*12 + 100}}
			for _, p := range positions[i] {
				ms, e := check(dec, p, false)
				if e != nil {
					errors <- e
					return
				}
				pair[i] = append(pair[i], ms)
			}
		}(i, dec)
	}
	wg.Wait()
	close(errors)
	for e := range errors {
		t.Fatal(e)
	}
	stats("concurrent", append(pair[0], pair[1]...))
	d1.Close()
	d2.Close()
	f1.Close()
	f2.Close()
	// Context cancellation is tested separately on actual worker.
}
