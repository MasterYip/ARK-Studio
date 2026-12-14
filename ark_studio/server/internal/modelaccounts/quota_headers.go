// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Passive HTTP response header quota capture (T-0634 Module 3).
//
// Parses Anthropic (`anthropic-ratelimit-*`) and OpenAI/OpenRouter/relay
// (`x-ratelimit-*`) rate-limit headers plus `Retry-After` / `retry-after-ms`
// from existing zero-cost HTTP calls (model discovery, quota probes) without
// issuing any extra upstream requests.

import (
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// QuotaSourceHeader marks a quota snapshot passively captured from HTTP response headers.
const QuotaSourceHeader = "header"

type headerWindowSpec struct {
	name      string
	limitHdr  string
	remainHdr string
	resetHdr  string
}

var anthropicHeaderSpecs = []headerWindowSpec{
	{
		name:      "requests",
		limitHdr:  "anthropic-ratelimit-requests-limit",
		remainHdr: "anthropic-ratelimit-requests-remaining",
		resetHdr:  "anthropic-ratelimit-requests-reset",
	},
	{
		name:      "tokens",
		limitHdr:  "anthropic-ratelimit-tokens-limit",
		remainHdr: "anthropic-ratelimit-tokens-remaining",
		resetHdr:  "anthropic-ratelimit-tokens-reset",
	},
	{
		name:      "input_tokens",
		limitHdr:  "anthropic-ratelimit-input-tokens-limit",
		remainHdr: "anthropic-ratelimit-input-tokens-remaining",
		resetHdr:  "anthropic-ratelimit-input-tokens-reset",
	},
	{
		name:      "output_tokens",
		limitHdr:  "anthropic-ratelimit-output-tokens-limit",
		remainHdr: "anthropic-ratelimit-output-tokens-remaining",
		resetHdr:  "anthropic-ratelimit-output-tokens-reset",
	},
}

var openAIHeaderSpecs = []headerWindowSpec{
	{
		name:      "requests",
		limitHdr:  "x-ratelimit-limit-requests",
		remainHdr: "x-ratelimit-remaining-requests",
		resetHdr:  "x-ratelimit-reset-requests",
	},
	{
		name:      "tokens",
		limitHdr:  "x-ratelimit-limit-tokens",
		remainHdr: "x-ratelimit-remaining-tokens",
		resetHdr:  "x-ratelimit-reset-tokens",
	},
	{
		name:      "requests",
		limitHdr:  "x-ratelimit-limit",
		remainHdr: "x-ratelimit-remaining",
		resetHdr:  "x-ratelimit-reset",
	},
}

var headerDayDurRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)d(.*)$`)

func parseHeaderFloat(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseHeaderDuration(raw string) (time.Duration, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, false
	}
	var total time.Duration
	if m := headerDayDurRe.FindStringSubmatch(s); m != nil {
		days, err := strconv.ParseFloat(m[1], 64)
		if err != nil || math.IsNaN(days) || math.IsInf(days, 0) || days < 0 {
			return 0, false
		}
		total += time.Duration(days * float64(24*time.Hour))
		s = strings.TrimSpace(m[2])
		if s == "" {
			return total, total > 0
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, false
	}
	total += d
	return total, total > 0
}

func parseHeaderRetryAfter(h http.Header, now time.Time) time.Time {
	if h == nil {
		return time.Time{}
	}
	clamp := func(t time.Time) time.Time {
		if !t.After(now) || t.Sub(now) > maxCooldown {
			return time.Time{}
		}
		return t.UTC()
	}
	if ms, ok := parseHeaderFloat(h.Get("retry-after-ms")); ok && ms > 0 {
		if t := clamp(now.Add(time.Duration(ms * float64(time.Millisecond)))); !t.IsZero() {
			return t
		}
	}
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return time.Time{}
	}
	if sec, ok := parseHeaderFloat(raw); ok && sec > 0 {
		return clamp(now.Add(time.Duration(sec * float64(time.Second))))
	}
	if parsed, err := http.ParseTime(raw); err == nil {
		return clamp(parsed)
	}
	return time.Time{}
}

func parseHeaderReset(raw string, now time.Time) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil && t.Year() > 1971 {
			return t.UTC().Format(time.RFC3339)
		}
	}
	if v, ok := parseHeaderFloat(s); ok && v > 0 {
		switch {
		case v >= 1e12:
			return time.UnixMilli(int64(v)).UTC().Format(time.RFC3339)
		case v >= 1e9:
			return time.Unix(int64(v), 0).UTC().Format(time.RFC3339)
		default:
			return now.Add(time.Duration(v * float64(time.Second))).UTC().Format(time.RFC3339)
		}
	}
	if d, ok := parseHeaderDuration(s); ok {
		return now.Add(d).UTC().Format(time.RFC3339)
	}
	if t, err := http.ParseTime(s); err == nil && t.Year() > 1971 {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

func roundPercent1(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return math.Round(v*10) / 10
}

// ParseRateLimitHeaders extracts unified rate-limit windows and Retry-After
// deadline from Anthropic and OpenAI/OpenRouter/relay HTTP response headers.
func ParseRateLimitHeaders(h http.Header, now time.Time) (limits *pyjson.Object, retryAfter time.Time) {
	if h == nil {
		return nil, time.Time{}
	}
	if now.IsZero() {
		now = Now()
	}
	retryAfter = parseHeaderRetryAfter(h, now)

	windows := []any{}
	seen := map[string]bool{}
	exhausted := false
	warning := false

	addSpecs := func(specs []headerWindowSpec) {
		for _, spec := range specs {
			if seen[spec.name] {
				continue
			}
			limit, okL := parseHeaderFloat(h.Get(spec.limitHdr))
			rem, okR := parseHeaderFloat(h.Get(spec.remainHdr))
			if !okL || !okR || limit <= 0 || rem < 0 {
				continue
			}
			if rem > limit {
				rem = limit
			}
			usedPct := roundPercent1(100.0 * (limit - rem) / limit)
			remPct := roundPercent1(100.0 - usedPct)
			w := pyjson.NewObject(
				"name", spec.name,
				"used_percent", usedPct,
				"remaining_percent", remPct,
				"limit", limit,
				"remaining", rem,
			)
			if reset := parseHeaderReset(h.Get(spec.resetHdr), now); reset != "" {
				w.Set("resets_at", reset)
			}
			if rem <= 0 || usedPct >= 100 {
				exhausted = true
			} else if remPct < 15 || usedPct >= 80 {
				warning = true
			}
			windows = append(windows, w)
			seen[spec.name] = true
		}
	}

	addSpecs(anthropicHeaderSpecs)
	addSpecs(openAIHeaderSpecs)

	if len(windows) == 0 {
		return nil, retryAfter
	}
	status := "allowed"
	if exhausted {
		status = "rejected"
	} else if warning {
		status = "allowed_warning"
	}
	limits = pyjson.NewObject(
		"source", QuotaSourceHeader,
		"at", now.UTC().Format(time.RFC3339),
		"status", status,
		"windows", windows,
	)
	return limits, retryAfter
}

func isHigherFidelityQuota(prev Quota, now time.Time) bool {
	if prev.Kind == QuotaKindCredit && prev.Credit != nil {
		return true
	}
	if prev.Limits == nil || prev.Stale || prev.At.IsZero() {
		return false
	}
	switch prev.Source {
	case QuotaSourcePollAPI, QuotaSourcePollCLI, QuotaSourceStream, QuotaSourceRollout, "upstream", "cli":
		return now.Sub(prev.At) < QuotaHTTPTTL
	}
	return false
}

// RecordHeaderQuota passively records rate-limit headers and 429 cooldowns
// observed on an HTTP response for account key, never overwriting a fresher
// higher-fidelity subscription window or credit quota.
func RecordHeaderQuota(key string, h http.Header, status int) {
	if key == "" {
		return
	}
	now := Now()
	limits, retryAfter := ParseRateLimitHeaders(h, now)
	if status == http.StatusTooManyRequests {
		until := retryAfter
		if until.IsZero() || !until.After(now) {
			until = now.Add(DefaultCooldown)
		}
		NoteCooldown(key, until)
	}
	if limits == nil {
		return
	}
	copied := limits.Copy()
	copied.Set("delivery", QuotaSourceHeader)

	quotaCache.Lock()
	loadPersistedQuotasLocked()
	if prev, had := quotaCache.m[key]; had {
		if isHigherFidelityQuota(prev, now) || (prev.Limits != nil && prev.At.After(now)) {
			quotaCache.Unlock()
			return
		}
	}
	quotaCache.m[key] = Quota{
		Kind:       QuotaKindWindow,
		Limits:     copied,
		ProbeState: ProbeStateOK,
		At:         now,
		Source:     QuotaSourceHeader,
	}
	path, raw := snapshotPersistedQuotasLocked()
	quotaCache.Unlock()

	writePersistedQuotas(path, raw)
	if status != http.StatusTooManyRequests {
		noteQuotaWindows(key, copied)
	}
}
