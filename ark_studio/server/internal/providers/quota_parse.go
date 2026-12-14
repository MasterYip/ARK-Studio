// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

// Active quota probe response parsers for Claude Code OAuth
// (https://api.anthropic.com/api/oauth/usage) and Codex ChatGPT OAuth
// (https://chatgpt.com/backend-api/wham/usage).  Both produce the unified
// rate-limit shape of ratelimits.go:
//   {source, at, status, plan?, windows: [{name, window_minutes?, used_percent, remaining_percent, resets_at?}]}

import (
	"math"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func parseISOOrEpoch(v any) string {
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return ""
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if t, err := time.Parse(layout, s); err == nil && t.Year() > 1971 {
				return t.UTC().Format(time.RFC3339)
			}
		}
		return ""
	}
	if n, ok := numberOf(v); ok && n > 0 {
		return isoAt(n)
	}
	return ""
}

// ParseClaudeOAuthUsage parses GET https://api.anthropic.com/api/oauth/usage
// into the unified rate-limit object (nil when no usable windows exist).
func ParseClaudeOAuthUsage(body []byte, at time.Time) *pyjson.Object {
	doc, ok := pyjson.LoadsObject(string(body))
	if !ok || doc == nil {
		return nil
	}
	knownOrder := []string{"five_hour", "seven_day", "seven_day_sonnet", "seven_day_opus", "seven_day_oauth_apps"}
	seen := map[string]bool{}
	windows := []any{}
	exhausted := false
	warning := false

	appendWin := func(name string, raw any) {
		obj, ok := asObject(raw)
		if !ok || obj == nil {
			return
		}
		u, ok := numberOf(obj.Value("utilization"))
		if !ok {
			return
		}
		used := round1(clampPercent(u))
		rem := round1(clampPercent(100 - used))
		w := pyjson.NewObject("name", cleanField(name, 40), "used_percent", used, "remaining_percent", rem)
		if mins := claudeWindowMinutes(name); mins > 0 {
			w.Set("window_minutes", mins)
		}
		if resets := parseISOOrEpoch(obj.Value("resets_at")); resets != "" {
			w.Set("resets_at", resets)
		} else if resets := parseISOOrEpoch(obj.Value("resetsAt")); resets != "" {
			w.Set("resets_at", resets)
		}
		if rem <= 0 {
			exhausted = true
		} else if rem < 15 {
			warning = true
		}
		windows = append(windows, w)
		seen[name] = true
	}

	for _, name := range knownOrder {
		if raw, exists := doc.Get(name); exists && raw != nil {
			appendWin(name, raw)
		}
	}
	for _, k := range doc.Keys() {
		if seen[k] || k == "extra_usage" {
			continue
		}
		appendWin(k, doc.Value(k))
	}
	if len(windows) == 0 {
		return nil
	}
	status := "allowed"
	if exhausted {
		status = "rejected"
	} else if warning {
		status = "allowed_warning"
	}
	return pyjson.NewObject("source", "claude", "at", at.UTC().Format(time.RFC3339), "status", status, "windows", windows)
}

func codexWhamWindow(name string, raw any, at time.Time) (*pyjson.Object, bool) {
	obj, ok := asObject(raw)
	if !ok || obj == nil {
		return nil, false
	}
	used, ok := numberOf(obj.Value("used_percent"))
	if !ok {
		return nil, false
	}
	used = round1(clampPercent(used))
	rem := round1(clampPercent(100 - used))
	w := pyjson.NewObject("name", name, "used_percent", used, "remaining_percent", rem)
	if sec, ok := numberOf(obj.Value("limit_window_seconds")); ok && sec > 0 {
		w.Set("window_minutes", int64(math.Round(sec/60)))
	} else if mins, ok := numberOf(obj.Value("window_minutes")); ok && mins > 0 {
		w.Set("window_minutes", int64(mins))
	}
	if resets := parseISOOrEpoch(obj.Value("reset_at")); resets != "" {
		w.Set("resets_at", resets)
	} else if resets := parseISOOrEpoch(obj.Value("resets_at")); resets != "" {
		w.Set("resets_at", resets)
	} else if after, ok := numberOf(obj.Value("reset_after_seconds")); ok && after > 0 {
		w.Set("resets_at", at.Add(time.Duration(after)*time.Second).UTC().Format(time.RFC3339))
	} else if after, ok := numberOf(obj.Value("resets_in_seconds")); ok && after > 0 {
		w.Set("resets_at", at.Add(time.Duration(after)*time.Second).UTC().Format(time.RFC3339))
	}
	return w, rem <= 0
}

// ParseCodexWhamUsage parses GET https://chatgpt.com/backend-api/wham/usage
// into the unified rate-limit object (nil when no usable windows exist).
func ParseCodexWhamUsage(body []byte, at time.Time) *pyjson.Object {
	doc, ok := pyjson.LoadsObject(string(body))
	if !ok || doc == nil {
		return nil
	}
	atStr := at.UTC().Format(time.RFC3339)
	rl, _ := asObject(doc.Value("rate_limit"))
	if rl == nil {
		if alt, ok := asObject(doc.Value("rate_limits")); ok && alt != nil {
			if parsed := CodexRateLimits(alt, atStr); parsed != nil {
				return parsed
			}
		}
		return nil
	}
	windows := []any{}
	exhausted := false
	if v, ok := rl.Value("limit_reached").(bool); ok && v {
		exhausted = true
	}
	if v, ok := rl.Value("allowed").(bool); ok && !v {
		exhausted = true
	}
	for _, spec := range [][2]string{{"primary", "primary_window"}, {"secondary", "secondary_window"}} {
		raw := rl.Value(spec[1])
		if raw == nil {
			raw = rl.Value(spec[0])
		}
		if w, hit := codexWhamWindow(spec[0], raw, at); w != nil {
			windows = append(windows, w)
			if hit {
				exhausted = true
			}
		}
	}
	if len(windows) == 0 {
		return nil
	}
	status := "allowed"
	if exhausted {
		status = "rejected"
	}
	out := pyjson.NewObject("source", "codex", "at", atStr, "status", status, "windows", windows)
	if plan := cleanField(doc.Value("plan_type"), 40); plan != "" {
		out.Set("plan", plan)
	}
	return out
}
