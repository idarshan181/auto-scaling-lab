// Package window is the app's rolling 60 s request window.
package window

import (
	"math"
	"sync"
	"time"
)

const span = 60 * time.Second

// Window counts requests in the half-open interval (now-60s, now]: a request exactly 60 s
// old has already dropped out.
type Window struct {
	mu       sync.Mutex
	capacity int
	times    []time.Time
}

// New returns an empty window that admits at most capacity requests per 60 s.
func New(capacity int) *Window { return &Window{capacity: capacity} }

// prune drops timestamps older than the window. Caller holds mu.
func (w *Window) prune(now time.Time) {
	i := 0
	for i < len(w.times) && !w.times[i].After(now.Add(-span)) {
		i++
	}
	w.times = w.times[i:]
}

// Allow records the request and returns true when there is room.
func (w *Window) Allow(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prune(now)
	if len(w.times) >= w.capacity {
		return false
	}
	w.times = append(w.times, now)
	return true
}

// Snapshot returns Count and Utilization from one lock hold, so they always agree.
func (w *Window) Snapshot(now time.Time) (count int, util float64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prune(now)
	count = len(w.times)
	return count, math.Round(float64(count)/float64(w.capacity)*10000) / 100
}
