// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// OpenCode subscription/host quota prober (T-0634 Module 1).
//
// Reads ONLY <dir>/opencode/auth.json (or <dir>/auth.json when dir already ends
// in "opencode", as returned by HostDir(HarnessOpenCode, ServerHome())) and
// dispatches to zero-cost upstream quota/balance helpers in priority order:
//   anthropic (oauth) -> openai (oauth) -> openrouter (api) -> deepseek (api)
//
// Strict privacy guardrail: NEVER opens or queries opencode.db or its
// credential.value column.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const openCodeUnsupportedMessage = "OpenCode quota refresh only supports OpenRouter or DeepSeek API keys " +
	"and Claude or Codex OAuth entries in auth.json; opencode.db credentials are never read."

type openCodeQuotaProber struct{}

func (openCodeQuotaProber) Name() string       { return "opencode" }
func (openCodeQuotaProber) TTL() time.Duration { return QuotaHTTPTTL }

func (openCodeQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	if a.Harness == HarnessOpenCode && a.Subscription() {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	return QuotaCaps{}, false
}

type openCodeAuthEntry struct {
	Type           string `json:"type"`
	Access         string `json:"access"`
	Refresh        string `json:"refresh"`
	Key            string `json:"key"`
	Expires        any    `json:"expires"`
	AccountID      string `json:"accountId"`
	AccountIDSnake string `json:"account_id"`
}

func openCodeAuthJSONPath(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	clean := filepath.Clean(dir)
	if strings.EqualFold(filepath.Base(clean), "opencode") {
		return filepath.Join(clean, "auth.json")
	}
	return filepath.Join(clean, "opencode", "auth.json")
}

func readOpenCodeAuthJSON(dir string) (map[string]openCodeAuthEntry, []string, bool) {
	path := openCodeAuthJSONPath(dir)
	if path == "" {
		return nil, nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 || len(raw) > 512<<10 {
		return nil, nil, false
	}
	var rawMap map[string]json.RawMessage
	if json.Unmarshal(raw, &rawMap) != nil || len(rawMap) == 0 {
		return nil, nil, false
	}
	entries := make(map[string]openCodeAuthEntry, len(rawMap))
	var secrets []string
	for k, v := range rawMap {
		var entry openCodeAuthEntry
		if json.Unmarshal(v, &entry) != nil {
			continue
		}
		normKey := strings.ToLower(strings.TrimSpace(k))
		if normKey == "" {
			continue
		}
		entries[normKey] = entry
		for _, s := range []string{entry.Access, entry.Refresh, entry.Key} {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				secrets = append(secrets, trimmed)
			}
		}
	}
	if len(entries) == 0 {
		return nil, secrets, false
	}
	return entries, secrets, true
}

func openCodeUnsupportedQuota(now time.Time) Quota {
	return Quota{
		Kind:       QuotaKindUnsupported,
		ProbeState: ProbeStateUnsupported,
		At:         now,
		Source:     QuotaSourcePollAPI,
		Error:      openCodeUnsupportedMessage,
	}
}

func (openCodeQuotaProber) Probe(in QuotaProbeInput) Quota {
	now := Now()
	dir := probeDirForAccount(in.Root, in.Acct)
	entries, secrets, ok := readOpenCodeAuthJSON(dir)
	if !ok {
		return openCodeUnsupportedQuota(now)
	}

	priority := []string{"anthropic", "openai", "openrouter", "deepseek"}
	for _, provider := range priority {
		entry, exists := entries[provider]
		if !exists {
			continue
		}
		var (
			matched bool
			q       Quota
		)
		typ := strings.ToLower(strings.TrimSpace(entry.Type))
		switch provider {
		case "anthropic":
			token := strings.TrimSpace(entry.Access)
			if typ == "oauth" && token != "" {
				matched = true
				q = probeClaudeOAuthUsage(in, token, now)
			}
		case "openai":
			token := strings.TrimSpace(entry.Access)
			if typ == "oauth" && token != "" {
				matched = true
				acctID := strings.TrimSpace(entry.AccountID)
				if acctID == "" {
					acctID = strings.TrimSpace(entry.AccountIDSnake)
				}
				if acctID == "" {
					acctID = jwtChatGPTAccountID(token)
				}
				q = probeCodexWhamUsage(in, token, acctID, "", now)
			}
		case "openrouter":
			key := strings.TrimSpace(entry.Key)
			if typ == "api" && key != "" {
				matched = true
				q = probeOpenRouterCredit(in, key, now)
			}
		case "deepseek":
			key := strings.TrimSpace(entry.Key)
			if typ == "api" && key != "" {
				matched = true
				q = probeDeepSeekBalance(in, key, now)
			}
		}
		if !matched || q.ProbeState == ProbeStateUnsupported {
			continue
		}
		if q.Source == "" {
			q.Source = QuotaSourcePollAPI
		}
		if q.Error != "" {
			q.Error = sanitizeQuotaError(q.Error, secrets...)
		}
		if q.Limits != nil {
			plan, _ := q.Limits.Value("plan").(string)
			if strings.TrimSpace(plan) == "" {
				q.Limits.Set("plan", "opencode/"+provider)
			}
		}
		return q
	}

	return openCodeUnsupportedQuota(now)
}
