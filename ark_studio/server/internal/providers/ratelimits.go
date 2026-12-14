// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Usage limits an agent CLI reports (D-0064): how much of a plan's window
// is used and when it resets, as the CLI last saw it.
//
//   Codex        token_count events carry rate_limits {primary, secondary:
//                {used_percent, window_minutes, resets_at | resets_in_seconds}};
//                Codex writes them to its session files
//                (<CODEX_HOME>/sessions/YYYY/MM/DD/rollout-*.jsonl).
//   Claude Code  stream-json `rate_limit_event` {rate_limit_info: {status,
//                rateLimitType, resetsAt, utilization}}, which ARK keeps in
//                the session's log.
//
// The result is one shape: {source, at, status, windows: [{name,
// used_percent, window_minutes, resets_at}]}; nil when nothing was found.

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const rateLimitTail = 512 * 1024

func numberOf(v any) (float64, bool) {
	f, ok := pytext.FloatValue(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func isoAt(sec float64) string {
	if sec <= 0 {
		return ""
	}
	if sec > 1e12 { // milliseconds
		sec /= 1000
	}
	return time.Unix(int64(sec), 0).UTC().Format(time.RFC3339)
}

// codexWindow is one window of a Codex rate_limits snapshot.
func codexWindow(name string, raw any, observed time.Time) *pyjson.Object {
	w, ok := asObject(raw)
	if !ok {
		return nil
	}
	used, ok := numberOf(w.Value("used_percent"))
	if !ok {
		return nil
	}
	out := pyjson.NewObject("name", name, "used_percent", math.Round(used*10)/10)
	if m, ok := numberOf(w.Value("window_minutes")); ok {
		out.Set("window_minutes", int64(m))
	}
	if r, ok := numberOf(w.Value("resets_at")); ok {
		out.Set("resets_at", isoAt(r))
	} else if r, ok := numberOf(w.Value("resets_in_seconds")); ok && !observed.IsZero() {
		out.Set("resets_at", observed.Add(time.Duration(r)*time.Second).UTC().Format(time.RFC3339))
	}
	return out
}

// CodexRateLimits normalizes a Codex rate_limits object seen at `at`.
func CodexRateLimits(raw any, at string) *pyjson.Object {
	rl, ok := asObject(raw)
	if !ok {
		return nil
	}
	observed, _ := time.Parse(time.RFC3339Nano, at)
	windows := []any{}
	for _, name := range []string{"primary", "secondary"} {
		if w := codexWindow(name, rl.Value(name), observed); w != nil {
			windows = append(windows, w)
		}
	}
	if len(windows) == 0 {
		return nil
	}
	out := pyjson.NewObject("source", "codex", "at", at, "status", "", "windows", windows)
	if plan := cleanField(rl.Value("plan_type"), 40); plan != "" {
		out.Set("plan", plan)
	}
	return out
}

// claudeWindowMinutes maps Claude rateLimitType names to window lengths.
func claudeWindowMinutes(name string) int64 {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "five_hour", "5h":
		return 300
	case "seven_day", "seven_day_sonnet", "seven_day_opus", "seven_day_oauth_apps", "7d", "weekly":
		return 7 * 24 * 60
	case "daily", "24h":
		return 24 * 60
	}
	return 0
}

// ClaudeRateLimit normalizes a Claude Code rate_limit_event seen at `at`.
func ClaudeRateLimit(event *pyjson.Object, at string) *pyjson.Object {
	info, ok := asObject(event.Value("rate_limit_info"))
	if !ok {
		return nil
	}
	name := cleanField(info.Value("rateLimitType"), 40)
	w := pyjson.NewObject("name", name)
	if mins := claudeWindowMinutes(name); mins > 0 {
		w.Set("window_minutes", mins)
	}
	if u, ok := numberOf(info.Value("utilization")); ok {
		if u <= 1 {
			u *= 100
		}
		used := math.Round(math.Max(0, math.Min(100, u))*10) / 10
		rem := math.Round(math.Max(0, math.Min(100, 100-used))*10) / 10
		w.Set("used_percent", used)
		w.Set("remaining_percent", rem)
	}
	if r, ok := numberOf(info.Value("resetsAt")); ok {
		w.Set("resets_at", isoAt(r))
	}
	return pyjson.NewObject("source", "claude", "at", at, "status", cleanField(info.Value("status"), 40),
		"windows", []any{w})
}

func rateLimitWindowKey(w *pyjson.Object) string {
	if w == nil {
		return ""
	}
	name := strings.ToLower(strStrip(w.Value("name")))
	group := strings.ToLower(strStrip(w.Value("group")))
	bucket := strings.ToLower(strStrip(w.Value("bucket")))
	if group != "" && bucket != "" {
		return group + "|" + bucket
	}
	return name
}

// MergeRateLimits merges two rate-limit snapshots of the same source (notably
// Claude Code stream events where five_hour and seven_day arrive separately)
// instead of overwriting one window with another.
func MergeRateLimits(existing, incoming *pyjson.Object) *pyjson.Object {
	if existing == nil && incoming == nil {
		return nil
	}
	if existing == nil {
		return incoming.Copy()
	}
	if incoming == nil {
		return existing.Copy()
	}
	srcOld := strings.ToLower(strStrip(existing.Value("source")))
	srcNew := strings.ToLower(strStrip(incoming.Value("source")))
	atOld := strStrip(existing.Value("at"))
	atNew := strStrip(incoming.Value("at"))
	if srcOld != "" && srcNew != "" && srcOld != srcNew {
		if atNew >= atOld {
			return incoming.Copy()
		}
		return existing.Copy()
	}
	newer, older := incoming, existing
	if atOld > atNew {
		newer, older = existing, incoming
	}
	merged := newer.Copy()
	var order []string
	byKey := map[string]*pyjson.Object{}
	add := func(src *pyjson.Object, overwrite bool) {
		list, _ := src.Value("windows").([]any)
		for _, raw := range list {
			w, ok := raw.(*pyjson.Object)
			if !ok || w == nil {
				continue
			}
			k := rateLimitWindowKey(w)
			if k == "" {
				continue
			}
			if _, exists := byKey[k]; !exists {
				order = append(order, k)
				byKey[k] = w.Copy()
			} else if overwrite {
				byKey[k] = w.Copy()
			}
		}
	}
	// Preserve existing window order, update with newer windows, then append new ones.
	add(older, false)
	add(newer, true)
	windows := make([]any, 0, len(order))
	exhausted := strings.EqualFold(strStrip(newer.Value("status")), "rejected")
	warning := strings.EqualFold(strStrip(newer.Value("status")), "allowed_warning")
	for _, k := range order {
		w := byKey[k]
		windows = append(windows, w)
		if rem, ok := w.Value("remaining_percent").(float64); ok && rem <= 0 {
			exhausted = true
		} else if used, ok := w.Value("used_percent").(float64); ok {
			if used >= 100 {
				exhausted = true
			} else if used >= 80 {
				warning = true
			}
		}
	}
	merged.Set("windows", windows)
	if exhausted {
		merged.Set("status", "rejected")
	} else if warning && strStrip(merged.Value("status")) == "" {
		merged.Set("status", "allowed_warning")
	}
	return merged
}

// rateLimitsIn finds a rate_limits object in a Codex event (top level,
// payload, msg or info).
func rateLimitsIn(obj *pyjson.Object) any {
	for _, o := range []*pyjson.Object{obj, objOrNil(obj.Value("payload")), objOrNil(obj.Value("msg")), objOrNil(obj.Value("info"))} {
		if o == nil {
			continue
		}
		if v := o.Value("rate_limits"); v != nil {
			return v
		}
	}
	return nil
}

func objOrNil(v any) *pyjson.Object {
	o, _ := v.(*pyjson.Object)
	return o
}

// RateLimitsFromEvent reads a usage-limit snapshot from one JSON event of
// either CLI (nil when it has none).
func RateLimitsFromEvent(obj *pyjson.Object, at string) *pyjson.Object {
	if obj == nil {
		return nil
	}
	if strings.EqualFold(pyjson.Str(obj.Value("type")), "rate_limit_event") {
		return ClaudeRateLimit(obj, at)
	}
	if raw := rateLimitsIn(obj); raw != nil {
		if ts, ok := obj.Value("timestamp").(string); ok && ts != "" {
			at = ts
		}
		return CodexRateLimits(raw, at)
	}
	return nil
}

// newestRollout is the most recent Codex session file under dir/sessions
// (folders are named by date).
func newestRollout(dir string) string {
	base := filepath.Join(dir, "sessions")
	path := base
	for depth := 0; depth < 4; depth++ {
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) == 0 {
			return ""
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		if depth == 3 {
			best, bestTime := "", time.Time{}
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
					continue
				}
				if fi, err := e.Info(); err == nil && fi.ModTime().After(bestTime) {
					best, bestTime = filepath.Join(path, e.Name()), fi.ModTime()
				}
			}
			return best
		}
		next := ""
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(path, n)); err == nil && fi.IsDir() {
				next = n
				break
			}
		}
		if next == "" {
			return ""
		}
		path = filepath.Join(path, next)
	}
	return ""
}

// CodexHomeRateLimits is the last usage-limit snapshot in the newest
// session file of a Codex home (nil when there is none).
func CodexHomeRateLimits(dir string) *pyjson.Object {
	path := newestRollout(dir)
	if path == "" {
		return nil
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil {
		return nil
	}
	off := fi.Size() - rateLimitTail
	if off < 0 {
		off = 0
	}
	if _, err := fh.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	raw, err := io.ReadAll(fh)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.Contains(line, "rate_limits") {
			continue
		}
		obj, ok := pyjson.LoadsObject(line)
		if !ok {
			continue
		}
		if out := RateLimitsFromEvent(obj, fi.ModTime().UTC().Format(time.RFC3339)); out != nil {
			return out
		}
	}
	return nil
}
