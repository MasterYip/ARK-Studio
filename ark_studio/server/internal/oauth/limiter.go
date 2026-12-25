// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package oauth

import (
	"sync"
	"time"
)

// Limiter enforces per-key sliding-window rate limits and concurrent in-flight caps.
// Used by /api/mcp, /api/oauth/*, and anonymous /api/public/share/* endpoints.
type Limiter struct {
	mu            sync.Mutex
	maxPerWindow  int
	window        time.Duration
	maxConcurrent int
	hits          map[string][]time.Time
	inflight      map[string]int
}

// NewLimiter creates a rate + concurrency limiter. Zero disables a dimension.
func NewLimiter(maxPerWindow int, window time.Duration, maxConcurrent int) *Limiter {
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{
		maxPerWindow:  maxPerWindow,
		window:        window,
		maxConcurrent: maxConcurrent,
		hits:          map[string][]time.Time{},
		inflight:      map[string]int{},
	}
}

// Allow checks and records one request against the sliding-window rate limit.
func (l *Limiter) Allow(key string) bool {
	if l == nil || l.maxPerWindow <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-l.window)
	l.mu.Lock()
	defer l.mu.Unlock()
	prev := l.hits[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.maxPerWindow {
		l.hits[key] = kept
		return false
	}
	kept = append(kept, now)
	l.hits[key] = kept
	// Opportunistic sweep when map grows large.
	if len(l.hits) > 1024 {
		for k, v := range l.hits {
			if len(v) == 0 || !v[len(v)-1].After(cutoff) {
				delete(l.hits, k)
			}
		}
	}
	return true
}

// Acquire reserves a concurrent slot for key and returns a release function.
func (l *Limiter) Acquire(key string) (func(), bool) {
	if l == nil || l.maxConcurrent <= 0 {
		return func() {}, true
	}
	l.mu.Lock()
	cur := l.inflight[key]
	if cur >= l.maxConcurrent {
		l.mu.Unlock()
		return nil, false
	}
	l.inflight[key] = cur + 1
	l.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			if l.inflight[key] <= 1 {
				delete(l.inflight, key)
			} else {
				l.inflight[key]--
			}
			l.mu.Unlock()
		})
	}, true
}
