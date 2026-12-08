// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

// TokenBucket is one time slice of token activity for a session.
type TokenBucket struct {
	Input     int64
	Output    int64
	CacheRead int64
	Total     int64
	Events    int64
}

const (
	tokenBucketCacheMax  = 256
	tokenBucketCacheIdle = 20 * time.Minute
	maxInitialTokenScan  = 8 * 1024 * 1024 // cap first read on very large historical logs
	maxTokenSamples      = 16384
	tokenSampleRetention = 31 * 24 * time.Hour
	tokenFineWindow      = 2 * time.Hour
	tokenCoarseSpan      = 5 * time.Minute
)

type tokenSample struct {
	at        time.Time
	in        int64
	out       int64
	cacheRead int64
	total     int64
	events    int64
	reported  bool // true = explicit usage / sub-agent usage delta; false = byte-estimate fallback
}

type claudeMsgUsage struct {
	in        int64
	out       int64
	cacheRead int64
	total     int64
}

type sessionTokenCache struct {
	mu            sync.Mutex
	off           int64
	usedAt        time.Time
	maxAt         time.Time
	samples       []tokenSample
	taskToTool    map[string]string
	childAccum    map[string]int64
	taskHigh      map[string]int64
	agyReported   map[string]map[string]int64
	claudeMsgHigh map[string]claudeMsgUsage
}

type tokenBucketCaches struct {
	mu sync.Mutex
	m  map[string]*sessionTokenCache
}

func (m *Manager) tokenBucketCacheFor(id string) *sessionTokenCache {
	m.tokBuckets.mu.Lock()
	defer m.tokBuckets.mu.Unlock()
	if m.tokBuckets.m == nil {
		m.tokBuckets.m = map[string]*sessionTokenCache{}
	}
	now := time.Now()
	c := m.tokBuckets.m[id]
	if c == nil {
		if len(m.tokBuckets.m) >= tokenBucketCacheMax {
			var oldest string
			for k, v := range m.tokBuckets.m {
				if now.Sub(v.usedAt) > tokenBucketCacheIdle || oldest == "" || v.usedAt.Before(m.tokBuckets.m[oldest].usedAt) {
					oldest = k
				}
			}
			delete(m.tokBuckets.m, oldest)
		}
		c = &sessionTokenCache{}
		m.tokBuckets.m[id] = c
	}
	c.usedAt = now
	return c
}

func (c *sessionTokenCache) reset() {
	c.off = 0
	c.maxAt = time.Time{}
	c.samples = nil
	c.taskToTool = nil
	c.childAccum = nil
	c.taskHigh = nil
	c.agyReported = nil
	c.claudeMsgHigh = nil
}

func (c *sessionTokenCache) advanceTaskHigh(key string, val int64) int64 {
	if key == "" || val <= 0 {
		return 0
	}
	if c.taskHigh == nil {
		c.taskHigh = map[string]int64{}
	}
	prev := c.taskHigh[key]
	if val <= prev {
		return 0
	}
	c.taskHigh[key] = val
	return val - prev
}

func (c *sessionTokenCache) resolveTaskKey(taskID, toolUseID string) string {
	if taskID != "" && toolUseID != "" {
		if c.taskToTool == nil {
			c.taskToTool = map[string]string{}
		}
		c.taskToTool[taskID] = toolUseID
		return "tool:" + toolUseID
	}
	if toolUseID != "" {
		return "tool:" + toolUseID
	}
	if taskID != "" {
		if mapped := c.taskToTool[taskID]; mapped != "" {
			return "tool:" + mapped
		}
		return "task:" + taskID
	}
	return ""
}

func (c *sessionTokenCache) agyDelta(conversation string, u *pyjson.Object) *pyjson.Object {
	cur := map[string]int64{}
	for _, k := range u.Keys() {
		if n, ok := pyIntValue(u.Value(k)); ok && n >= 0 {
			cur[k] = n
		}
	}
	prev := c.agyReported[conversation]
	if conversation != "" {
		if c.agyReported == nil {
			c.agyReported = map[string]map[string]int64{}
		}
		c.agyReported[conversation] = cur
	}
	grew := prev != nil && cur["total_tokens"] > prev["total_tokens"]
	for k, n := range prev {
		if cur[k] < n {
			grew = false
		}
	}
	if !grew {
		return agyUsage(u)
	}
	out := pyjson.NewObject()
	for _, k := range u.Keys() {
		if n, ok := cur[k]; ok {
			out.Set(k, n-prev[k])
		}
	}
	return agyUsage(out)
}

func (c *sessionTokenCache) addSample(at time.Time, in, out, cacheRead, total int64, reported bool) {
	if total <= 0 && in+out <= 0 {
		return
	}
	if total == 0 {
		total = in + out
	}
	sec := at.UTC().Truncate(time.Second)
	if sec.After(c.maxAt) {
		c.maxAt = sec
	}
	// Coalesce consecutive samples in the same second with the same reported flag.
	if n := len(c.samples); n > 0 {
		last := &c.samples[n-1]
		if last.at.Equal(sec) && last.reported == reported {
			last.in += in
			last.out += out
			last.cacheRead += cacheRead
			last.total += total
			last.events++
			return
		}
	}
	c.samples = append(c.samples, tokenSample{
		at:        sec,
		in:        in,
		out:       out,
		cacheRead: cacheRead,
		total:     total,
		events:    1,
		reported:  reported,
	})
	if len(c.samples) > maxTokenSamples && !c.maxAt.IsZero() {
		cutoff := c.maxAt.Add(-tokenSampleRetention)
		fineCutoff := c.maxAt.Add(-tokenFineWindow)
		kept := make([]tokenSample, 0, len(c.samples)/2+64)
		for _, sm := range c.samples {
			if sm.at.Before(cutoff) {
				continue
			}
			if sm.at.Before(fineCutoff) {
				slot := sm.at.Truncate(tokenCoarseSpan)
				if n := len(kept); n > 0 && kept[n-1].at.Equal(slot) && kept[n-1].reported == sm.reported {
					kept[n-1].in += sm.in
					kept[n-1].out += sm.out
					kept[n-1].cacheRead += sm.cacheRead
					kept[n-1].total += sm.total
					kept[n-1].events += sm.events
					continue
				}
				sm.at = slot
			}
			kept = append(kept, sm)
		}
		c.samples = kept
	}
}

func (c *sessionTokenCache) addUsageObj(at time.Time, u *pyjson.Object) bool {
	if u == nil || u.Len() == 0 {
		return false
	}
	inTok, _ := pyIntValue(u.Value("input_tokens"))
	outTok, _ := pyIntValue(u.Value("output_tokens"))
	cacheReadTok, _ := pyIntValue(u.Value("cache_read_input_tokens"))
	cacheTok := cacheReadTok
	if cacheTok == 0 {
		cacheTok, _ = pyIntValue(u.Value("cached_input_tokens"))
	}
	cacheCreateTok, _ := pyIntValue(u.Value("cache_creation_input_tokens"))
	totTok, _ := pyIntValue(u.Value("total_tokens"))
	if totTok == 0 {
		totTok = inTok + outTok + cacheReadTok + cacheCreateTok
	}
	if totTok <= 0 {
		return false
	}
	if inTok == 0 && outTok == 0 && cacheTok == 0 && cacheCreateTok == 0 && totTok > 0 {
		inTok = (totTok * 3) / 4
		outTok = totTok - inTok
	}
	c.addSample(at, inTok, outTok, cacheTok, totTok, true)
	return true
}

func (c *sessionTokenCache) addDeltaTotal(at time.Time, delta int64) bool {
	if delta <= 0 {
		return false
	}
	inTok := (delta * 3) / 4
	outTok := delta - inTok
	c.addSample(at, inTok, outTok, 0, delta, true)
	return true
}

func (c *sessionTokenCache) ingestLine(at time.Time, line, kind, platform string) {
	if kind == "media" {
		return
	}
	text := pytext.Strip(cleanLine(line))
	if text == "" {
		return
	}
	// 1. Explicit [[ark-event]] usage records.
	if explicit, ok := parseArkEvent(text); ok {
		etype := pytext.Lower(strOr(or(explicit.Value("type"), explicit.Value("event"))))
		if usageTypes[etype] {
			if n := usageNumbers(explicit); c.addUsageObj(at, n) {
				return
			}
		}
	}
	// 2. Structured JSON lines across Claude Code, Codex, Gemini, Antigravity, and generic adapters.
	if obj, ok := jsonLineObject(text); ok {
		ev := pytext.Lower(pytext.Strip(strOr(obj.Value("event"))))
		etype := pytext.Lower(pytext.Strip(strOr(obj.Value("type"))))
		plat := pytext.Lower(platform)

		// Antigravity events.
		// Allow ark_agy_subagent regardless of current session platform so
		// sessions that switched providers mid-session still count Antigravity
		// sub-agent telemetry.
		if ev == "result" || ev == "ark_agy_subagent" || (plat == PlatformAntigravity && ev != "") {
			switch ev {
			case "result":
				if res, ok := obj.Value("result").(*pyjson.Object); ok && res != nil {
					if u, ok := res.Value("usage").(*pyjson.Object); ok && u != nil {
						if n := c.agyDelta(strOr(res.Value("conversation_id")), u); c.addUsageObj(at, n) {
							return
						}
					}
				}
			case "ark_agy_subagent":
				inTok, _ := pyIntValue(obj.Value("input_tokens"))
				outTok, _ := pyIntValue(obj.Value("output_tokens"))
				cacheTok, _ := pyIntValue(obj.Value("cache_read_tokens"))
				if cacheTok == 0 {
					cacheTok, _ = pyIntValue(obj.Value("cache_read_input_tokens"))
				}
				totTok, _ := pyIntValue(obj.Value("total_tokens"))
				if totTok <= 0 && (inTok > 0 || outTok > 0 || cacheTok > 0) {
					totTok = inTok + outTok + cacheTok
				}
				if totTok > 0 {
					key := "agy:" + firstNonEmpty(strOr(obj.Value("conversation_id")), strOr(obj.Value("id")), strOr(obj.Value("tool_use_id")), strOr(obj.Value("call_id")))
					if delta := c.advanceTaskHigh(key, totTok); delta > 0 {
						hasComponents := inTok > 0 || outTok > 0 || cacheTok > 0
						if hasComponents {
							dIn := c.advanceTaskHigh(key+":in", inTok)
							dOut := c.advanceTaskHigh(key+":out", outTok)
							dCache := c.advanceTaskHigh(key+":cache", cacheTok)
							if dIn+dOut <= delta && (dIn > 0 || dOut > 0 || dCache > 0) {
								c.addSample(at, dIn, dOut, dCache, delta, true)
							} else {
								c.addDeltaTotal(at, delta)
							}
						} else {
							c.addDeltaTotal(at, delta)
						}
					}
					return
				}
			}
		}

		// Claude Code sub-agent messages (parent_tool_use_id).
		if parent := strOr(obj.Value("parent_tool_use_id")); parent != "" {
			if etype == "assistant" {
				if msg, ok := obj.Value("message").(*pyjson.Object); ok && msg != nil {
					if u, ok := msg.Value("usage").(*pyjson.Object); ok && u != nil {
						inTok, _ := pyIntValue(u.Value("input_tokens"))
						outTok, _ := pyIntValue(u.Value("output_tokens"))
						cacheReadTok, _ := pyIntValue(u.Value("cache_read_input_tokens"))
						cacheCreateTok, _ := pyIntValue(u.Value("cache_creation_input_tokens"))
						tot := claudeUsageTotal(u)
						if tot > 0 {
							dIn, dOut, dCache, dTot := inTok, outTok, cacheReadTok, tot
							if msgID := strOr(msg.Value("id")); msgID != "" {
								if c.claudeMsgHigh == nil {
									c.claudeMsgHigh = map[string]claudeMsgUsage{}
								}
								mkey := parent + "\x00" + msgID
								prev := c.claudeMsgHigh[mkey]
								if tot <= prev.total && inTok <= prev.in && outTok <= prev.out && cacheReadTok <= prev.cacheRead {
									return
								}
								dIn = max(0, inTok-prev.in)
								dOut = max(0, outTok-prev.out)
								dCache = max(0, cacheReadTok-prev.cacheRead)
								dTot = max(0, tot-prev.total)
								c.claudeMsgHigh[mkey] = claudeMsgUsage{
									in:        max(prev.in, inTok),
									out:       max(prev.out, outTok),
									cacheRead: max(prev.cacheRead, cacheReadTok),
									total:     max(prev.total, tot),
								}
							}
							if dTot > 0 {
								if c.childAccum == nil {
									c.childAccum = map[string]int64{}
								}
								c.childAccum[parent] += dTot
								key := c.resolveTaskKey("", parent)
								if delta := c.advanceTaskHigh(key, c.childAccum[parent]); delta > 0 {
									if delta == dTot && dIn+dOut <= delta && (dIn > 0 || dOut > 0 || dCache > 0 || cacheCreateTok > 0) {
										c.addSample(at, dIn, dOut, dCache, delta, true)
									} else {
										c.addDeltaTotal(at, delta)
									}
								}
							}
							return
						}
					}
				}
			}
			// Non-usage sub-agent progress falls through to lightweight byte estimate below.
		}

		// Claude Code system task events (task_started / task_progress / task_notification).
		if etype == "system" {
			sub := pytext.Lower(strOr(obj.Value("subtype")))
			taskID := firstString(obj, "task_id", "task-id", "shell_id", "agent_id")
			toolUseID := firstString(obj, "tool_use_id", "tool-use-id")
			key := c.resolveTaskKey(taskID, toolUseID)
			if sub == "task_progress" || sub == "task_notification" {
				if u, ok := obj.Value("usage").(*pyjson.Object); ok && u != nil {
					if n := claudeUsageTotal(u); n > 0 {
						if delta := c.advanceTaskHigh(key, n); c.addDeltaTotal(at, delta) {
							return
						}
						return
					}
				}
			}
		}

		// Claude Code tool_use_result carrying sub-agent totalTokens.
		if etype == "user" {
			if meta, ok := obj.Value("tool_use_result").(*pyjson.Object); ok && meta != nil {
				n, okN := pyIntValue(meta.Value("totalTokens"))
				if !okN || n <= 0 {
					n, okN = pyIntValue(meta.Value("total_tokens"))
				}
				if okN && n > 0 {
					toolUseID := ""
					if msg, ok := obj.Value("message").(*pyjson.Object); ok && msg != nil {
						for _, blk := range blocks(msg.Value("content")) {
							if id := strOr(blk.Value("tool_use_id")); id != "" {
								toolUseID = id
								break
							}
						}
					}
					taskID := firstString(meta, "task_id", "agentId", "agent_id")
					key := c.resolveTaskKey(taskID, toolUseID)
					if delta := c.advanceTaskHigh(key, n); c.addDeltaTotal(at, delta) {
						return
					}
					return
				}
			}
		}

		// Gemini result stats.
		if etype == "result" {
			if stats, ok := obj.Value("stats").(*pyjson.Object); ok && stats != nil {
				if n := geminiUsage(stats); c.addUsageObj(at, n) {
					return
				}
			}
		}

		// DSH status step_end usage.
		if etype == "status" && pytext.Lower(pytext.Strip(strOr(obj.Value("phase")))) == "step_end" {
			if u, ok := obj.Value("usage").(*pyjson.Object); ok && u != nil {
				if n := dshUsage(u); c.addUsageObj(at, n) {
					return
				}
			}
		}

		// Claude result, Codex turn.completed, generic usage records, and OpenAI choices with usage.
		if etype == "result" || etype == "turn.completed" || usageTypes[etype] || (etype == "" && obj.Has("usage")) {
			if n := usageNumbers(obj); c.addUsageObj(at, n) {
				return
			}
		}
		if choices, ok := obj.Value("choices").([]any); ok && len(choices) > 0 {
			if n := usageNumbers(obj); c.addUsageObj(at, n) {
				return
			}
		}
	}

	// 3. Fallback byte-estimate delta so active in-flight turns populate live buckets
	// before their closing usage event arrives.
	if kind == "input" {
		return
	}
	est := int64(len(text)) / 4
	if est < 1 {
		est = 1
	}
	inTok := (est * 3) / 4
	outTok := est - inTok
	c.addSample(at, inTok, outTok, 0, est, false)
}

func readTokenLogTail(s *Session, off int64) ([]byte, int64, bool) {
	path := filepath.Join(s.Folder, "stdout.jsonl")
	s.logMu.Lock()
	defer s.logMu.Unlock()
	fh, err := os.Open(path)
	if err != nil {
		return nil, off, off == 0
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, off, off == 0
	}
	size := fi.Size()
	if size < off {
		return nil, 0, false
	}
	if size == off {
		return nil, off, true
	}
	skipFirst := false
	start := off
	if start == 0 && size > maxInitialTokenScan {
		start = size - maxInitialTokenScan
		skipFirst = true
	}
	if _, err := fh.Seek(start, io.SeekStart); err != nil {
		return nil, off, false
	}
	raw, err := io.ReadAll(fh)
	if err != nil {
		return nil, off, false
	}
	end := bytes.LastIndexByte(raw, '\n')
	if end < 0 {
		return nil, off, true
	}
	raw = raw[:end+1]
	newOff := start + int64(len(raw))
	if skipFirst {
		if nl := bytes.IndexByte(raw, '\n'); nl >= 0 {
			raw = raw[nl+1:]
		} else {
			raw = nil
		}
	}
	return raw, newOff, true
}

func parseTokenTime(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05-07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (c *sessionTokenCache) sync(s *Session, platform string) {
	for attempt := 0; attempt < 2; attempt++ {
		raw, newOff, ok := readTokenLogTail(s, c.off)
		if !ok {
			c.reset()
			continue
		}
		if len(raw) > 0 {
			for _, lineBytes := range bytes.SplitAfter(raw, []byte{'\n'}) {
				if len(lineBytes) == 0 {
					continue
				}
				entry, ok := parseObject(pyurl.DecodeReplace(lineBytes))
				if !ok {
					continue
				}
				at, ok := parseTokenTime(entry.Value("t"))
				if !ok {
					continue
				}
				c.ingestLine(at, strOr(entry.Value("line")), strOr(entry.Value("kind")), platform)
			}
		}
		c.off = newOff
		return
	}
}

// SessionTokenBuckets returns `count` consecutive token buckets starting at
// `bucketStart`, each of width `span`, derived incrementally from the session's
// timestamped stdout.jsonl usage & sub-agent token deltas (with byte-estimate
// fallback on buckets that have activity but no reported usage yet).
func (m *Manager) SessionTokenBuckets(id string, bucketStart time.Time, span time.Duration, count int) []TokenBucket {
	if count <= 0 || span <= 0 {
		return nil
	}
	out := make([]TokenBucket, count)
	if m == nil || id == "" {
		return out
	}
	m.mu.Lock()
	s := m.sessions[id]
	var lastRaw, createdRaw any
	var platform string
	if s != nil {
		lastRaw = s.Meta.Value("last_activity_at")
		createdRaw = s.Meta.Value("created_at")
		platform = strOr(s.Meta.Value("platform"))
	}
	m.mu.Unlock()
	if s == nil {
		return out
	}
	// Fast skip: if session's last activity is strictly before bucketStart, zero I/O.
	if lastT, ok := parseTokenTime(lastRaw); ok {
		if lastT.Before(bucketStart) {
			return out
		}
	} else if createdT, ok := parseTokenTime(createdRaw); ok && createdT.Before(bucketStart) {
		return out
	}

	c := m.tokenBucketCacheFor(id)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sync(s, platform)

	rep := make([]TokenBucket, count)
	est := make([]TokenBucket, count)
	for _, sm := range c.samples {
		if sm.at.Before(bucketStart) {
			continue
		}
		idx := int(sm.at.Sub(bucketStart) / span)
		if idx < 0 || idx >= count {
			continue
		}
		dst := &est[idx]
		if sm.reported {
			dst = &rep[idx]
		}
		dst.Input += sm.in
		dst.Output += sm.out
		dst.CacheRead += sm.cacheRead
		dst.Total += sm.total
		dst.Events += sm.events
	}
	for i := 0; i < count; i++ {
		if rep[i].Events > 0 {
			out[i] = rep[i]
		} else if est[i].Events > 0 {
			out[i] = est[i]
		}
	}
	return out
}
