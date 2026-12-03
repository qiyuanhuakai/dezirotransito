package main

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"time"
)

type progressKey struct{}
type copyMeter struct {
	mu                              sync.Mutex
	total, completed, active, limit int64
	written                         int64 // includes discarded partial work for throughput
	ready                           bool
	last                            time.Time
	lastBytes                       int64
	speed                           float64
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
func (m *copyMeter) add(n int64) {
	if m == nil || n <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active += n
	m.written += n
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
	return byteProgress{m.total, m.completed + min(m.active, m.limit), m.speed, m.ready}
}
func (m *copyMeter) prepare(ctx context.Context, items []transferItem) []int64 {
	sizes := make([]int64, len(items))
	var total int64
	for i, item := range items {
		if ctx.Err() != nil {
			break
		}
		if item.Status == "copied" || item.Status == "skipped" {
			continue
		}
		_ = filepath.WalkDir(item.Source, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !copyable(info, path) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if info.Mode().IsRegular() {
				sizes[i] += info.Size()
			}
			return nil
		})
		total += sizes[i]
	}
	m.mu.Lock()
	m.total, m.ready, m.last = total, true, time.Now()
	m.mu.Unlock()
	return sizes
}
func (m *copyMeter) begin(size int64) { m.mu.Lock(); m.limit, m.active = size, 0; m.mu.Unlock() }
func (m *copyMeter) finish(status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch status {
	case "copied":
		m.completed += m.limit
	case "skipped":
		m.total -= m.limit
	default:
		m.completed += min(m.active, m.limit)
	}
	m.active, m.limit = 0, 0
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
