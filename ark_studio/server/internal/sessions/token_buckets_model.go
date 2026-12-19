// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxTokenModelLen         = 128
	maxTokenModelsPerSession = 32
	tokenModelOverflow       = "other"
)

// sanitizeTokenModel strips control characters (including NUL, which is used
// as an internal map key delimiter) and bounds model string length.
func sanitizeTokenModel(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), maxTokenModelLen))
	runes := 0
	for _, r := range raw {
		if r == 0 || unicode.IsControl(r) {
			continue
		}
		if runes >= maxTokenModelLen {
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimSpace(b.String())
}

// normalizeSessionModel sanitizes raw and caps distinct model keys per session
// so untrusted or noisy stream JSON cannot blow up disk index or bucket maps.
func (c *sessionTokenCache) normalizeSessionModel(raw string) string {
	model := sanitizeTokenModel(raw)
	if model == "" {
		return ""
	}
	if c.seenModels == nil {
		c.seenModels = map[string]struct{}{}
	}
	if _, ok := c.seenModels[model]; ok {
		return model
	}
	if len(c.seenModels) >= maxTokenModelsPerSession {
		return tokenModelOverflow
	}
	c.seenModels[model] = struct{}{}
	return model
}

func projectTokenBucketsByModel(samples []tokenSample, bucketStart time.Time, span time.Duration, count int) map[string][]TokenBucket {
	out := make(map[string][]TokenBucket)
	if len(samples) == 0 || count <= 0 || span <= 0 {
		return out
	}
	bucketEnd := bucketStart.Add(time.Duration(count) * span)
	type modelSamples struct {
		reported []TokenBucket
		estimate []TokenBucket
	}
	hasReported := make([]bool, count)
	perModel := make(map[string]*modelSamples)
	for _, sm := range samples {
		if sm.at.Before(bucketStart) || !sm.at.Before(bucketEnd) {
			continue
		}
		idx := int(sm.at.Sub(bucketStart) / span)
		if idx < 0 || idx >= count {
			continue
		}
		ms := perModel[sm.model]
		if ms == nil {
			ms = &modelSamples{
				reported: make([]TokenBucket, count),
				estimate: make([]TokenBucket, count),
			}
			perModel[sm.model] = ms
		}
		dst := &ms.estimate[idx]
		if sm.reported {
			dst = &ms.reported[idx]
			hasReported[idx] = true
		}
		dst.Input += sm.in
		dst.Output += sm.out
		dst.CacheRead += sm.cacheRead
		dst.Total += sm.total
		dst.Events += sm.events
	}
	for model, ms := range perModel {
		buckets := make([]TokenBucket, count)
		any := false
		for i := 0; i < count; i++ {
			// Match projectTokenBuckets: once a bucket has any reported usage
			// event, byte-estimate fallback samples in that bucket are dropped
			// so per-model totals stay identical to the legacy aggregate total.
			if hasReported[i] {
				buckets[i] = ms.reported[i]
			} else if ms.estimate[i].Events > 0 {
				buckets[i] = ms.estimate[i]
			}
			if buckets[i].Total > 0 || buckets[i].Events > 0 {
				any = true
			}
		}
		if any {
			out[model] = buckets
		}
	}
	return out
}

// SessionTokenBucketsByModelMultiWindow preserves the model observed on each
// usage event. Empty model keys are historical events with no model metadata.
func (m *Manager) SessionTokenBucketsByModelMultiWindow(ids []string, windows []TokenWindowReq) map[string]map[string][][]TokenBucket {
	res := make(map[string]map[string][][]TokenBucket, len(ids))
	if m == nil || len(ids) == 0 || len(windows) == 0 {
		return res
	}
	var earliest time.Time
	for i, w := range windows {
		if i == 0 || w.BucketStart.Before(earliest) {
			earliest = w.BucketStart
		}
	}
	seen := make(map[string]bool, len(ids))
	targets := make([]tokenScanTarget, 0, len(ids))
	m.mu.Lock()
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		s := m.sessions[id]
		if s == nil {
			continue
		}
		if lastT, ok := parseTokenTime(s.Meta.Value("last_activity_at")); ok && lastT.Before(earliest) {
			continue
		}
		st := strOr(s.Meta.Value("status"))
		targets = append(targets, tokenScanTarget{id: id, s: s, platform: strOr(s.Meta.Value("platform")), active: activeStatuses[st]})
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	jobs := make(chan int, len(targets))
	for i := range targets {
		jobs <- i
	}
	close(jobs)
	workers := min(len(targets), min(8, max(2, runtime.NumCPU())))
	if workers == 0 {
		return res
	}
	results := make([]map[string][][]TokenBucket, len(targets))
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := range jobs {
				c := m.tokenBucketCacheFor(targets[i].id)
				c.mu.Lock()
				c.syncStream(targets[i].s, targets[i].platform, targets[i].active)
				byModel := make(map[string][][]TokenBucket)
				for wi, win := range windows {
					for model, buckets := range projectTokenBucketsByModel(c.samples, win.BucketStart, win.Span, win.Count) {
						if byModel[model] == nil {
							byModel[model] = make([][]TokenBucket, len(windows))
						}
						byModel[model][wi] = buckets
					}
				}
				c.mu.Unlock()
				results[i] = byModel
			}
		}()
	}
	wg.Wait()
	for i, tgt := range targets {
		res[tgt.id] = results[i]
	}
	return res
}
