// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
)

// isQuotaOrRateLimitError reports whether text indicates an upstream quota or
// rate-limit failure (HTTP 429, RESOURCE_EXHAUSTED, quota exceeded, etc.).
func isQuotaOrRateLimitError(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if modelaccounts.QuotaExhausted(text) {
		return true
	}
	low := strings.ToLower(text)
	return strings.Contains(low, "resource_exhausted") || strings.Contains(low, "resource exhausted")
}

// noteLiveQuotaCooldown immediately places the session's active model account
// in cooldown when a live stream event or stderr error indicates a quota/rate-limit
// failure, without waiting for post-turn cleanup.
func noteLiveQuotaCooldown(platform, acctID, text string, fallbackUntil time.Time) bool {
	if !accountPlatform(platform) || !isQuotaOrRateLimitError(text) {
		return false
	}
	key := modelaccounts.CooldownKey(platform, acctID)
	now := modelaccounts.Now()
	until, ok := modelaccounts.QuotaResetAt(text, now)
	if !ok {
		if !fallbackUntil.IsZero() && fallbackUntil.After(now) {
			until = fallbackUntil.UTC()
		} else {
			until = now.Add(modelaccounts.DefaultCooldown)
		}
	}
	modelaccounts.NoteCooldown(key, until)
	return true
}

// invalidateSessionUsageCache drops the cached reportedUsage entry for session id
// so the next AccountUsage() call picks up freshly arrived stats without extra
// disk I/O during stdout streaming.
func invalidateSessionUsageCache(id string) {
	if id == "" {
		return
	}
	usageCache.Lock()
	delete(usageCache.m, id)
	usageCache.Unlock()
}

func geminiResultQuotaText(obj *pyjson.Object, reason string) string {
	parts := make([]string, 0, 4)
	if e, ok := obj.Value("error").(*pyjson.Object); ok && e != nil {
		if t := strings.TrimSpace(strOr(e.Value("type"))); t != "" {
			parts = append(parts, t)
		}
		if s := strings.TrimSpace(strOr(e.Value("status"))); s != "" {
			parts = append(parts, s)
		}
		if code, ok := pyIntValue(e.Value("code")); ok && code > 0 {
			parts = append(parts, strconv.FormatInt(code, 10))
		}
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		parts = append(parts, reason)
	}
	return strings.Join(parts, " ")
}

func parseStreamTimestamp(v any) time.Time {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return time.Time{}
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			if n > 1e12 {
				return time.UnixMilli(n).UTC()
			}
			return time.Unix(n, 0).UTC()
		}
	case float64:
		if x > 0 {
			if x > 1e12 {
				return time.UnixMilli(int64(x)).UTC()
			}
			return time.Unix(int64(x), 0).UTC()
		}
	case int64:
		if x > 0 {
			if x > 1e12 {
				return time.UnixMilli(x).UTC()
			}
			return time.Unix(x, 0).UTC()
		}
	}
	return time.Time{}
}

func openCodeStepFinishErrorText(obj *pyjson.Object) string {
	parts := make([]string, 0, 4)
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	add(opencodeErrorText(obj.Value("error")))
	add(strOr(obj.Value("reason")))
	add(strOr(obj.Value("message")))
	if part, ok := obj.Value("part").(*pyjson.Object); ok && part != nil {
		add(opencodeErrorText(part.Value("error")))
		add(strOr(part.Value("reason")))
		add(strOr(part.Value("message")))
	}
	return strings.Join(parts, " ")
}

// observeStreamRateLimits passively updates modelaccounts' live quota cache and
// cooldown table whenever a running session emits a rate-limit event (Claude
// `rate_limit_event`, Codex `token_count` / `account/rateLimits/updated`) or a
// live Gemini/OpenCode/Claude quota or rate-limit error (`result`, `step_finish`,
// `error`, `retry`).
func (m *Manager) observeStreamRateLimits(s *Session, line string) bool {
	if s == nil {
		return false
	}
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	hasRateLimit := strings.Contains(trimmed, "rate_limit")
	hasQuotaEvt := hasRateLimit ||
		strings.Contains(trimmed, `"result"`) ||
		strings.Contains(trimmed, `"step_finish"`) ||
		strings.Contains(trimmed, `"error"`) ||
		strings.Contains(trimmed, `"retry"`)
	if !hasQuotaEvt {
		return false
	}
	obj, ok := jsonLineObject(trimmed)
	if !ok {
		return false
	}

	m.mu.Lock()
	platform := strOr(s.Meta.Value("platform"))
	acctID := strOr(s.Meta.Value("model_account"))
	m.mu.Unlock()
	if !accountPlatform(platform) {
		return false
	}

	if hasRateLimit {
		if limits := providers.RateLimitsFromEvent(obj, time.Now().UTC().Format(time.RFC3339)); limits != nil {
			key := modelaccounts.QuotaKey(platform, acctID)
			return modelaccounts.RecordStreamQuota(key, limits, "stream")
		}
	}

	switch strings.ToLower(strOr(obj.Value("type"))) {
	case "result":
		// Gemini result error or Claude result is_error.
		if outcome, reason := geminiResultOutcome(obj); outcome == "error" {
			return noteLiveQuotaCooldown(platform, acctID, geminiResultQuotaText(obj, reason), time.Time{})
		}
		if pyjson.Truthy(obj.Value("is_error")) && !pyjson.Truthy(obj.Value("parent_tool_use_id")) {
			if msg := strOr(obj.Value("result")); msg != "" {
				return noteLiveQuotaCooldown(platform, acctID, msg, time.Time{})
			}
		}
	case "step_finish":
		if part, ok := obj.Value("part").(*pyjson.Object); ok && part != nil && part.Has("tokens") {
			invalidateSessionUsageCache(s.ID)
		}
		if msg := openCodeStepFinishErrorText(obj); msg != "" {
			return noteLiveQuotaCooldown(platform, acctID, msg, time.Time{})
		}
	case "error":
		msg := opencodeErrorText(obj.Value("error"))
		if msg == "" {
			msg = strOr(obj.Value("message"))
		}
		if msg != "" {
			return noteLiveQuotaCooldown(platform, acctID, msg, time.Time{})
		}
	case "retry":
		msg := opencodeErrorText(obj.Value("error"))
		if msg == "" {
			msg = strOr(obj.Value("message"))
		}
		if msg != "" {
			return noteLiveQuotaCooldown(platform, acctID, msg, parseStreamTimestamp(obj.Value("nextRetryAt")))
		}
	}
	return false
}
