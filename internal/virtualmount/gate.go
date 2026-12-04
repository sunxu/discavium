package virtualmount

import "sync"

// Gate covers file and directory handles and in-flight operations. A successful
// drain is exclusive with every new acquisition until cancelled or discarded.
type Gate struct {
	mu       sync.Mutex
	active   int
	draining bool
}

func (g *Gate) Acquire() (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining {
		return nil, false
	}
	g.active++
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.active--
			g.mu.Unlock()
		})
	}, true
}

func (g *Gate) drain() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining || g.active != 0 {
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

func (g *Gate) Active() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active
}
