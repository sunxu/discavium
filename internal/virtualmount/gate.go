package virtualmount

import "sync"

type gateKind uint8

const (
	gateOperation gateKind = iota
	gateFile
	gateDirectory
)

// GateActivity 是同一锁内的分类快照，不包含路径或文件名。
type GateActivity struct {
	Operations       int `json:"operations"`
	FileHandles      int `json:"file_handles"`
	DirectoryHandles int `json:"directory_handles"`
}

func (a GateActivity) total() int {
	return a.Operations + a.FileHandles + a.DirectoryHandles
}

// Gate covers file and directory handles and in-flight operations. A successful
// drain is exclusive with every new acquisition until cancelled or discarded.
type Gate struct {
	mu       sync.Mutex
	counts   [3]int
	draining bool
}

func (g *Gate) Acquire() (func(), bool) {
	return g.acquire(gateOperation)
}

func (g *Gate) acquire(kind gateKind) (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining {
		return nil, false
	}
	g.counts[kind]++
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.counts[kind]--
			g.mu.Unlock()
		})
	}, true
}

func (g *Gate) activityLocked() GateActivity {
	return GateActivity{
		Operations:       g.counts[gateOperation],
		FileHandles:      g.counts[gateFile],
		DirectoryHandles: g.counts[gateDirectory],
	}
}

func (g *Gate) drain() bool {
	return g.drainForUnmount(false)
}

// 仅由明确支持系统目录占用判定的会话启用；不减少或清零任何计数。
func (g *Gate) drainForUnmount(directoryByOS bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.activityLocked()
	if g.draining || a.Operations != 0 || a.FileHandles != 0 || (!directoryByOS && a.DirectoryHandles != 0) {
		return false
	}
	g.draining = true
	return true
}

func (g *Gate) seal() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.draining = true
}

func (g *Gate) resume() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.draining = false
}

func (g *Gate) Activity() GateActivity {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.activityLocked()
}

func (g *Gate) Active() int {
	return g.Activity().total()
}
