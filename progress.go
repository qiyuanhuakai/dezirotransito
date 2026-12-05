package main

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type progressKey struct{}
type copyMeter struct {
	mu                       sync.Mutex
	total, completed, active int64
	written                  int64 // includes discarded partial work for throughput
	pending                  int
	last                     time.Time
	lastBytes                int64
	speed                    float64
}
type byteProgress struct {
	Total, Done int64
	Speed       float64
	Ready       bool
}

func meterFrom(ctx context.Context) *copyMeter {
	m, _ := ctx.Value(progressKey{}).(*copyMeter)
	return m
}

type itemProgressKey struct{}
type itemProgress struct {
	meter      *copyMeter
	size, done int64
	enumerated bool
}

func progressFrom(ctx context.Context) *itemProgress {
	p, _ := ctx.Value(itemProgressKey{}).(*itemProgress)
	return p
}
func (p *itemProgress) add(n int64) {
	if p == nil || n <= 0 {
		return
	}
	m := p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	delta := min(n, p.size-p.done)
	p.done += delta
	m.active += delta
	m.written += n
}

// Credit only the remaining bytes after a backend has reported partial I/O.
func (p *itemProgress) completeData() {
	if p != nil {
		p.add(p.size - p.done)
	}
}
func (m *copyMeter) sample(now time.Time) byteProgress {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last.IsZero() {
		m.last = now
	}
	if elapsed := now.Sub(m.last).Seconds(); elapsed >= 0.2 {
		m.speed = float64(m.written-m.lastBytes) / elapsed
		m.last, m.lastBytes = now, m.written
	}
	return byteProgress{m.total, m.completed + m.active, m.speed, m.pending == 0}
}

// Count bytes as the scheduler discovers files. Directory moves that can be
// renamed never need a size walk.
func (m *copyMeter) start(items int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending, m.last = items, time.Now()
}
func (p *itemProgress) include(size int64) {
	if p == nil {
		return
	}
	m := p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	p.size += size
	m.total += size
}
func (p *itemProgress) endEnumeration() {
	if p == nil {
		return
	}
	m := p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	if !p.enumerated {
		m.pending--
		p.enumerated = true
	}
}
func (p *itemProgress) finish(status string) {
	m := p.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active -= p.done
	switch status {
	case "copied", "moved", "retained":
		m.completed += p.size
	case "skipped":
		m.total -= p.size
	}
}
func byteLabel(n float64) string {
	for _, unit := range []string{"B", "KiB", "MiB", "GiB", "TiB"} {
		if n < 1024 || unit == "TiB" {
			if unit == "B" {
				return fmt.Sprintf("%.0f B", n)
			}
			return fmt.Sprintf("%.1f %s", n, unit)
		}
		n /= 1024
	}
	return ""
}
