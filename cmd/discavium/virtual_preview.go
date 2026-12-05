package main

import (
	"sync"
	"time"

	"github.com/sunxu/discavium/internal/archive"
)

const virtualPreviewRetention = 10 * time.Minute

type virtualPreviewCache struct {
	mu         sync.Mutex
	generation uint64
	snapshot   *archive.VirtualSnapshot
	expires    time.Time
	timer      *time.Timer
}

func (p *virtualPreviewCache) clearLocked() {
	p.generation++
	p.snapshot = nil
	p.expires = time.Time{}
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

func (p *virtualPreviewCache) clear() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clearLocked()
	return p.generation
}

func (p *virtualPreviewCache) store(generation uint64, v *archive.VirtualSnapshot) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation != generation {
		return false
	}
	p.snapshot = v
	p.expires = time.Now().Add(virtualPreviewRetention)
	p.timer = time.AfterFunc(virtualPreviewRetention, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.generation == generation {
			p.clearLocked()
		}
	})
	return true
}

func (p *virtualPreviewCache) get(id string) *archive.VirtualSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.snapshot != nil && !time.Now().Before(p.expires) {
		p.clearLocked()
	}
	if p.snapshot != nil && p.snapshot.ID() == id {
		return p.snapshot
	}
	return nil
}
