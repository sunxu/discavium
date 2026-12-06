package coreprobe

import "sort"

// 与隔离原型相同的紧凑区间映射；仅保留本探针所需的 Frame 字段。
type Frame struct {
	Sample int64
}

type compactInterior struct {
	first, end int
	changes    [6]int
}

func compactRange(frames []Frame, first, end int, start int64) compactInterior {
	c := compactInterior{first: first, end: end}
	for i, threshold := range []int64{128, 2048, 65536, 2097152, 67108864, 2147483648} {
		c.changes[i] = first + sort.Search(end-first, func(j int) bool { return frames[first+j].Sample-start >= threshold })
	}
	return c
}
func (c compactInterior) bytesBefore(prefix []int64, k int) int64 {
	v := prefix[k] - prefix[c.first] + 10*int64(k-c.first)
	for _, p := range c.changes {
		if k > p {
			v += int64(k - p)
		}
	}
	return v
}

func sampleNumberLength(at int64) int {
	n := 1
	for _, t := range []int64{128, 2048, 65536, 2097152, 67108864, 2147483648} {
		if at < t {
			break
		}
		n++
	}
	return n
}
