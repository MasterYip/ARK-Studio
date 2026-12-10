// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"time"

	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
)

// observeStreamRateLimits passively updates modelaccounts' live quota cache and
// cooldown table whenever a running Claude or Codex session emits a rate-limit
// event (Claude `rate_limit_event`, Codex `token_count` / `account/rateLimits/updated`).
func (m *Manager) observeStreamRateLimits(s *Session, line string) bool {
	if s == nil || !strings.Contains(line, "rate_limit") {
		return false
	}
	obj, ok := jsonLineObject(line)
	if !ok {
		return false
	}
	limits := providers.RateLimitsFromEvent(obj, time.Now().UTC().Format(time.RFC3339))
	if limits == nil {
		return false
	}
	m.mu.Lock()
	platform := strOr(s.Meta.Value("platform"))
	acctID := strOr(s.Meta.Value("model_account"))
	m.mu.Unlock()
	if !accountPlatform(platform) {
		return false
	}
	key := modelaccounts.QuotaKey(platform, acctID)
	return modelaccounts.RecordStreamQuota(key, limits, "stream")
}
