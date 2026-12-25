// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyurl"
)

const (
	tokenBucketIndexFile    = "token_buckets.v1.json"
	tokenBucketIndexVersion = 2
	tokenStreamBufSize      = 256 * 1024
	tokenIndexFlushBytes    = 64 * 1024
	tokenIndexFlushInterval = 30 * time.Second
)

// TokenWindowReq describes one bucketed time window for multi-window aggregation.
type TokenWindowReq struct {
	BucketStart time.Time
	Span        time.Duration
	Count       int
}

type diskTokenSample struct {
	T int64  `json:"t"`
	M string `json:"m,omitempty"`
	I int64  `json:"i,omitempty"`
	O int64  `json:"o,omitempty"`
	C int64  `json:"c,omitempty"`
	W int64  `json:"w,omitempty"`
	N int64  `json:"n,omitempty"`
	E int64  `json:"e,omitempty"`
	R bool   `json:"r,omitempty"`
}

type diskClaudeUsage struct {
	I int64 `json:"i,omitempty"`
	O int64 `json:"o,omitempty"`
	C int64 `json:"c,omitempty"`
	N int64 `json:"n,omitempty"`
}

type tokenBucketDiskIndex struct {
	Version       int                         `json:"v"`
	Off           int64                       `json:"off"`
	MaxAtUnix     int64                       `json:"max_at,omitempty"`
	Samples       []diskTokenSample           `json:"samples,omitempty"`
	TaskToTool    map[string]string           `json:"task_to_tool,omitempty"`
	ChildAccum    map[string]int64            `json:"child_accum,omitempty"`
	TaskHigh      map[string]int64            `json:"task_high,omitempty"`
	AgyReported   map[string]map[string]int64 `json:"agy_reported,omitempty"`
	ClaudeMsgHigh map[string]diskClaudeUsage  `json:"claude_msg_high,omitempty"`
	CurrentModel  string                      `json:"current_model,omitempty"`
}

var (
	tokNeedleUsage       = []byte("usage")
	tokNeedleUsageUpper  = []byte("USAGE")
	tokNeedleTokens      = []byte("tokens")
	tokNeedleTokensCap   = []byte("Tokens")
	tokNeedleTokensUpper = []byte("TOKENS")
	tokNeedleArkEvent    = []byte("ark-event")
	tokNeedleAgySub      = []byte("ark_agy_subagent")
	tokNeedleTaskStart   = []byte("task_started")
	tokNeedleTaskProg    = []byte("task_progress")
	tokNeedleTaskNotif   = []byte("task_notification")
	tokNeedleStats       = []byte("stats")
	tokNeedleResult      = []byte("result")
	tokNeedleToolRes     = []byte(`\"tool_use_result\"`)
	tokNeedleTotalTok1   = []byte(`\"totalTokens\"`)
	tokNeedleTotalTok2   = []byte(`\"total_tokens\"`)
	tokNeedleParentNull  = []byte(`\"parent_tool_use_id\":null`)
	tokPrefixItem        = []byte(`{\"type\":\"item.`)
	tokPrefixAssistant   = []byte(`{\"type\":\"assistant\"`)
	tokPrefixUser        = []byte(`{\"type\":\"user\"`)
	tokKeyT              = []byte(`"t"`)
	tokKeyKind           = []byte(`"kind"`)
	tokKeyLine           = []byte(`"line"`)
)

// lineNeedsFullTokenParse returns true when a raw stdout.jsonl line might carry
// explicit token usage telemetry or Claude task_id->tool_use_id correlation.
// Over 95% of stdout lines (plain output, Codex item.* command dumps, Claude
// tool_result payloads without totalTokens, and top-level Claude streaming
// assistant chunks whose totals are billed on the closing result event) skip
// double JSON decoding and take the byte-estimate fast path.
func lineNeedsFullTokenParse(line []byte) bool {
	if bytes.Contains(line, tokNeedleArkEvent) || bytes.Contains(line, tokNeedleAgySub) {
		return true
	}
	// Quick inner-prefix check on the first ~128 bytes of the envelope (where
	// `"line": "{\"type\":..."` begins) to skip huge tool/item payloads even when
	// their code/log text mentions words like "usage" or "tokens".
	head := line
	if len(head) > 160 {
		head = head[:160]
	}
	if bytes.Contains(head, tokPrefixItem) {
		return false
	}
	if bytes.Contains(head, tokPrefixAssistant) && bytes.Contains(line, tokNeedleParentNull) {
		return false
	}
	if bytes.Contains(head, tokPrefixUser) {
		return bytes.Contains(line, tokNeedleToolRes) &&
			(bytes.Contains(line, tokNeedleTotalTok1) || bytes.Contains(line, tokNeedleTotalTok2))
	}
	return bytes.Contains(line, tokNeedleUsage) ||
		bytes.Contains(line, tokNeedleTokens) ||
		bytes.Contains(line, tokNeedleTokensCap) ||
		bytes.Contains(line, tokNeedleTaskStart) ||
		bytes.Contains(line, tokNeedleTaskProg) ||
		bytes.Contains(line, tokNeedleTaskNotif) ||
		(bytes.Contains(line, tokNeedleStats) && bytes.Contains(line, tokNeedleResult)) ||
		bytes.Contains(line, tokNeedleUsageUpper) ||
		bytes.Contains(line, tokNeedleTokensUpper)
}

// extractJSONStringField scans raw JSON bytes for a top-level string field key
// (e.g. `"t"`, `"kind"`, `"line"`). For allowEscapes=false it rejects escaped
// values so caller falls back to full JSON parsing; for allowEscapes=true it
// scans to the closing unescaped quote and returns the raw slice span.
func extractJSONStringField(line, key []byte, allowEscapes bool) ([]byte, bool) {
	pos := 0
	for {
		idx := bytes.Index(line[pos:], key)
		if idx < 0 {
			return nil, false
		}
		abs := pos + idx
		// Ensure key starts a JSON object member (preceded by '{' or ',' ignoring whitespace).
		j := abs - 1
		for j >= 0 && (line[j] == ' ' || line[j] == '\t') {
			j--
		}
		if j < 0 || (line[j] != '{' && line[j] != ',') {
			pos = abs + len(key)
			continue
		}
		k := abs + len(key)
		for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
			k++
		}
		if k >= len(line) || line[k] != ':' {
			pos = abs + len(key)
			continue
		}
		k++
		for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
			k++
		}
		if k >= len(line) || line[k] != '"' {
			return nil, false
		}
		start := k + 1
		for p := start; p < len(line); p++ {
			b := line[p]
			if b == '\\' {
				if !allowEscapes {
					return nil, false
				}
				p++ // skip escaped byte
				continue
			}
			if b == '"' {
				return line[start:p], true
			}
		}
		return nil, false
	}
}

func parse2Digits(b []byte) (int, bool) {
	if len(b) < 2 || b[0] < '0' || b[0] > '9' || b[1] < '0' || b[1] > '9' {
		return 0, false
	}
	return int(b[0]-'0')*10 + int(b[1]-'0'), true
}

func parse4Digits(b []byte) (int, bool) {
	hi, ok1 := parse2Digits(b[:2])
	lo, ok2 := parse2Digits(b[2:4])
	if !ok1 || !ok2 {
		return 0, false
	}
	return hi*100 + lo, true
}

// parseFastISO8601 parses standard RFC3339 / RFC3339Nano timestamps to UTC
// second precision with zero allocations, falling back to parseTokenTime.
func parseFastISO8601(b []byte) (time.Time, bool) {
	if len(b) >= 20 && b[4] == '-' && b[7] == '-' && (b[10] == 'T' || b[10] == 't') && b[13] == ':' && b[16] == ':' {
		yr, okY := parse4Digits(b[0:4])
		mo, okMo := parse2Digits(b[5:7])
		dy, okD := parse2Digits(b[8:10])
		hh, okH := parse2Digits(b[11:13])
		mm, okM := parse2Digits(b[14:16])
		ss, okS := parse2Digits(b[17:19])
		if okY && okMo && okD && okH && okM && okS && mo >= 1 && mo <= 12 && dy >= 1 && dy <= 31 && hh <= 23 && mm <= 59 && ss <= 59 {
			i := 19
			if i < len(b) && b[i] == '.' {
				i++
				for i < len(b) && b[i] >= '0' && b[i] <= '9' {
					i++
				}
			}
			if i < len(b) {
				if (b[i] == 'Z' || b[i] == 'z') && i+1 == len(b) {
					return time.Date(yr, time.Month(mo), dy, hh, mm, ss, 0, time.UTC), true
				}
				if (b[i] == '+' || b[i] == '-') && i+6 == len(b) && b[i+3] == ':' {
					oh, okOH := parse2Digits(b[i+1 : i+3])
					om, okOM := parse2Digits(b[i+4 : i+6])
					if okOH && okOM {
						offSec := oh*3600 + om*60
						if b[i] == '+' {
							offSec = -offSec
						}
						t := time.Date(yr, time.Month(mo), dy, hh, mm, ss, 0, time.UTC)
						return t.Add(time.Duration(offSec) * time.Second), true
					}
				}
			}
		}
	}
	return parseTokenTime(string(b))
}

func (c *sessionTokenCache) fastIngestEstimateLine(lineBytes []byte) bool {
	if kindBytes, ok := extractJSONStringField(lineBytes, tokKeyKind, false); ok {
		if bytes.Equal(kindBytes, []byte("media")) || bytes.Equal(kindBytes, []byte("input")) {
			return true
		}
	}
	tBytes, ok := extractJSONStringField(lineBytes, tokKeyT, false)
	if !ok || len(tBytes) < 19 {
		return false
	}
	at, ok := parseFastISO8601(tBytes)
	if !ok {
		return false
	}
	rawLine, ok := extractJSONStringField(lineBytes, tokKeyLine, true)
	if !ok {
		return false
	}
	trimmed := bytes.TrimSpace(rawLine)
	if len(trimmed) == 0 {
		return true
	}
	est := int64(len(trimmed)) / 4
	if est < 1 {
		est = 1
	}
	inTok := (est * 3) / 4
	outTok := est - inTok
	c.addSample(at, inTok, outTok, 0, est, false)
	return true
}

type rawTokenLogRow struct {
	T    string `json:"t"`
	Kind string `json:"kind"`
	Line string `json:"line"`
}

func (c *sessionTokenCache) ingestRawLine(lineBytes []byte, platform string) {
	trimmed := bytes.TrimSpace(lineBytes)
	if len(trimmed) == 0 {
		return
	}
	if !lineNeedsFullTokenParse(trimmed) {
		if c.fastIngestEstimateLine(trimmed) {
			return
		}
	}
	var row rawTokenLogRow
	payload := trimmed
	if !utf8.Valid(payload) {
		payload = []byte(pyurl.DecodeReplace(payload))
	}
	if err := json.Unmarshal(payload, &row); err == nil && row.T != "" {
		if at, ok := parseFastISO8601([]byte(row.T)); ok {
			c.ingestLine(at, row.Line, row.Kind, platform)
			return
		}
	}
	entry, ok := parseObject(pyurl.DecodeReplace(trimmed))
	if !ok {
		return
	}
	at, ok := parseTokenTime(entry.Value("t"))
	if !ok {
		return
	}
	c.ingestLine(at, strOr(entry.Value("line")), strOr(entry.Value("kind")), platform)
}

func (c *sessionTokenCache) compactSamples() {
	if len(c.samples) == 0 || c.maxAt.IsZero() {
		return
	}
	cutoff := c.maxAt.Add(-tokenSampleRetention)
	fineCutoff := c.maxAt.Add(-tokenFineWindow)
	kept := make([]tokenSample, 0, min(len(c.samples), 1024))
	for _, sm := range c.samples {
		if sm.at.Before(cutoff) {
			continue
		}
		if sm.at.Before(fineCutoff) {
			slot := sm.at.Truncate(tokenCoarseSpan)
			if n := len(kept); n > 0 && kept[n-1].at.Equal(slot) && kept[n-1].reported == sm.reported && kept[n-1].model == sm.model {
				kept[n-1].in += sm.in
				kept[n-1].out += sm.out
				kept[n-1].cacheRead += sm.cacheRead
				kept[n-1].cacheWrite += sm.cacheWrite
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

func (c *sessionTokenCache) loadDiskIndex(folder string, logSize int64) bool {
	if folder == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(folder, tokenBucketIndexFile))
	if err != nil || len(raw) == 0 {
		return false
	}
	var idx tokenBucketDiskIndex
	if err := json.Unmarshal(raw, &idx); err != nil || idx.Version != tokenBucketIndexVersion {
		return false
	}
	if idx.Off <= 0 || idx.Off > logSize {
		return false
	}
	c.reset()
	c.off = idx.Off
	if idx.MaxAtUnix > 0 {
		c.maxAt = time.Unix(idx.MaxAtUnix, 0).UTC()
	}
	if len(idx.Samples) > 0 {
		c.samples = make([]tokenSample, len(idx.Samples))
		for i, ds := range idx.Samples {
			c.samples[i] = tokenSample{
				at:         time.Unix(ds.T, 0).UTC(),
				model:      c.normalizeSessionModel(ds.M),
				in:         ds.I,
				out:        ds.O,
				cacheRead:  ds.C,
				cacheWrite: ds.W,
				total:      ds.N,
				events:     ds.E,
				reported:   ds.R,
			}
		}
	}
	c.currentModel = c.normalizeSessionModel(idx.CurrentModel)
	c.taskToTool = idx.TaskToTool
	c.childAccum = idx.ChildAccum
	c.taskHigh = idx.TaskHigh
	c.agyReported = idx.AgyReported
	if len(idx.ClaudeMsgHigh) > 0 {
		c.claudeMsgHigh = make(map[string]claudeMsgUsage, len(idx.ClaudeMsgHigh))
		for k, v := range idx.ClaudeMsgHigh {
			c.claudeMsgHigh[k] = claudeMsgUsage{in: v.I, out: v.O, cacheRead: v.C, total: v.N}
		}
	}
	c.lastSaved = time.Now()
	return true
}

func (c *sessionTokenCache) saveDiskIndex(folder string) {
	if folder == "" || c.off <= 0 {
		return
	}
	c.compactSamples()
	idx := tokenBucketDiskIndex{
		Version:      tokenBucketIndexVersion,
		Off:          c.off,
		TaskToTool:   c.taskToTool,
		ChildAccum:   c.childAccum,
		TaskHigh:     c.taskHigh,
		AgyReported:  c.agyReported,
		CurrentModel: c.currentModel,
	}
	if !c.maxAt.IsZero() {
		idx.MaxAtUnix = c.maxAt.UTC().Unix()
	}
	if len(c.samples) > 0 {
		idx.Samples = make([]diskTokenSample, len(c.samples))
		for i, sm := range c.samples {
			idx.Samples[i] = diskTokenSample{
				T: sm.at.UTC().Unix(),
				M: sm.model,
				I: sm.in,
				O: sm.out,
				C: sm.cacheRead,
				W: sm.cacheWrite,
				N: sm.total,
				E: sm.events,
				R: sm.reported,
			}
		}
	}
	if len(c.claudeMsgHigh) > 0 {
		idx.ClaudeMsgHigh = make(map[string]diskClaudeUsage, len(c.claudeMsgHigh))
		for k, v := range c.claudeMsgHigh {
			idx.ClaudeMsgHigh[k] = diskClaudeUsage{I: v.in, O: v.out, C: v.cacheRead, N: v.total}
		}
	}
	data, err := json.Marshal(&idx)
	if err != nil {
		return
	}
	dst := filepath.Join(folder, tokenBucketIndexFile)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return
	}
	c.lastSaved = time.Now()
}

// syncStream incrementally scans stdout.jsonl from c.off (or a persisted
// token_buckets.v1.json index) to the last complete newline without any 8MB
// truncation cap and without loading the entire file into memory.
func (c *sessionTokenCache) syncStream(s *Session, platform string, active bool) {
	path := filepath.Join(s.Folder, "stdout.jsonl")
	for attempt := 0; attempt < 2; attempt++ {
		fh, err := os.Open(path)
		if err != nil {
			if c.off > 0 {
				c.reset()
			}
			return
		}
		fi, err := fh.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			_ = fh.Close()
			return
		}
		size := fi.Size()
		if size < c.off {
			_ = fh.Close()
			c.reset()
			continue
		}
		if c.off == 0 && size > 0 {
			c.loadDiskIndex(s.Folder, size)
		}
		if size == c.off {
			_ = fh.Close()
			return
		}
		if _, err := fh.Seek(c.off, io.SeekStart); err != nil {
			_ = fh.Close()
			c.reset()
			continue
		}
		br := bufio.NewReaderSize(fh, tokenStreamBufSize)
		curOff := c.off
		startOff := curOff
		for {
			slice, readErr := br.ReadSlice('\n')
			if readErr == bufio.ErrBufferFull {
				buf := make([]byte, 0, len(slice)*2)
				buf = append(buf, slice...)
				for readErr == bufio.ErrBufferFull {
					slice, readErr = br.ReadSlice('\n')
					buf = append(buf, slice...)
				}
				slice = buf
			}
			if len(slice) > 0 {
				if slice[len(slice)-1] != '\n' {
					// Incomplete trailing line being written concurrently; wait for next sync.
					break
				}
				curOff += int64(len(slice))
				c.ingestRawLine(slice, platform)
			}
			if readErr != nil {
				break
			}
		}
		_ = fh.Close()
		c.off = curOff
		scanned := curOff - startOff
		if scanned > 0 {
			c.compactSamples()
			shouldFlush := scanned >= tokenIndexFlushBytes || !active ||
				c.lastSaved.IsZero() || time.Since(c.lastSaved) >= tokenIndexFlushInterval
			if shouldFlush {
				c.saveDiskIndex(s.Folder)
			}
		}
		return
	}
}

func projectTokenBuckets(samples []tokenSample, bucketStart time.Time, span time.Duration, count int) []TokenBucket {
	out := make([]TokenBucket, count)
	if len(samples) == 0 || count <= 0 || span <= 0 {
		return out
	}
	rep := make([]TokenBucket, count)
	est := make([]TokenBucket, count)
	bucketEnd := bucketStart.Add(time.Duration(count) * span)
	for _, sm := range samples {
		if sm.at.Before(bucketStart) || !sm.at.Before(bucketEnd) {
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
		dst.CacheWrite += sm.cacheWrite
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

type tokenScanTarget struct {
	id       string
	s        *Session
	platform string
	active   bool
}

// SessionTokenBucketsMultiWindow scans each session at most once (in parallel
// across a bounded worker pool) and projects its samples into every requested
// time window, avoiding duplicate locking and redundant log reads.
func (m *Manager) SessionTokenBucketsMultiWindow(ids []string, windows []TokenWindowReq) map[string][][]TokenBucket {
	res := make(map[string][][]TokenBucket, len(ids))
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
		lastRaw := s.Meta.Value("last_activity_at")
		createdRaw := s.Meta.Value("created_at")
		if lastT, ok := parseTokenTime(lastRaw); ok {
			if lastT.Before(earliest) {
				continue
			}
		} else if createdT, ok := parseTokenTime(createdRaw); ok && createdT.Before(earliest) {
			continue
		}
		st := strOr(s.Meta.Value("status"))
		targets = append(targets, tokenScanTarget{
			id:       id,
			s:        s,
			platform: strOr(s.Meta.Value("platform")),
			active:   activeStatuses[st],
		})
	}
	m.mu.Unlock()
	if len(targets) == 0 {
		return res
	}

	results := make([][][]TokenBucket, len(targets))
	workers := min(len(targets), min(8, max(2, runtime.NumCPU())))
	if workers <= 1 {
		for i, tgt := range targets {
			results[i] = m.scanAndProjectWindows(tgt, windows)
		}
	} else {
		jobs := make(chan int, len(targets))
		for i := range targets {
			jobs <- i
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for i := range jobs {
					results[i] = m.scanAndProjectWindows(targets[i], windows)
				}
			}()
		}
		wg.Wait()
	}
	for i, tgt := range targets {
		res[tgt.id] = results[i]
	}
	return res
}

func (m *Manager) scanAndProjectWindows(tgt tokenScanTarget, windows []TokenWindowReq) [][]TokenBucket {
	c := m.tokenBucketCacheFor(tgt.id)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.syncStream(tgt.s, tgt.platform, tgt.active)
	out := make([][]TokenBucket, len(windows))
	for i, w := range windows {
		out[i] = projectTokenBuckets(c.samples, w.BucketStart, w.Span, w.Count)
	}
	return out
}

// SessionTokenBucketsBatch scans all specified sessions in parallel for one
// time window.
func (m *Manager) SessionTokenBucketsBatch(ids []string, bucketStart time.Time, span time.Duration, count int) map[string][]TokenBucket {
	out := make(map[string][]TokenBucket, len(ids))
	if count <= 0 || span <= 0 || len(ids) == 0 {
		return out
	}
	multi := m.SessionTokenBucketsMultiWindow(ids, []TokenWindowReq{{
		BucketStart: bucketStart,
		Span:        span,
		Count:       count,
	}})
	for id, wins := range multi {
		if len(wins) > 0 {
			out[id] = wins[0]
		}
	}
	return out
}

// WarmTokenBucketsAsync builds or loads persisted token_buckets.v1.json indexes
// in the background at server startup for sessions active within lookback.
func (m *Manager) WarmTokenBucketsAsync(lookback time.Duration) {
	if m == nil || lookback <= 0 {
		return
	}
	cutoff := time.Now().UTC().Add(-lookback)
	m.mu.Lock()
	targets := make([]tokenScanTarget, 0, len(m.sessions))
	for id, s := range m.sessions {
		if s == nil {
			continue
		}
		lastRaw := s.Meta.Value("last_activity_at")
		createdRaw := s.Meta.Value("created_at")
		if lastT, ok := parseTokenTime(lastRaw); ok {
			if lastT.Before(cutoff) {
				continue
			}
		} else if createdT, ok := parseTokenTime(createdRaw); ok && createdT.Before(cutoff) {
			continue
		}
		st := strOr(s.Meta.Value("status"))
		targets = append(targets, tokenScanTarget{
			id:       id,
			s:        s,
			platform: strOr(s.Meta.Value("platform")),
			active:   activeStatuses[st],
		})
	}
	m.mu.Unlock()
	if len(targets) == 0 {
		return
	}
	go func() {
		workers := min(len(targets), min(4, max(2, runtime.NumCPU()/2)))
		jobs := make(chan tokenScanTarget, len(targets))
		for _, tgt := range targets {
			jobs <- tgt
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for tgt := range jobs {
					if m.detaching.Load() {
						return
					}
					c := m.tokenBucketCacheFor(tgt.id)
					c.mu.Lock()
					c.syncStream(tgt.s, tgt.platform, tgt.active)
					c.mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}()
}
