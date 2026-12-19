// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// API-key credit/balance probers (T-0632):
//   - OpenRouter official (/api/v1/key + /api/v1/credits)
//   - DeepSeek official (/user/balance)
//   - Custom relay safe GET probe chain:
//       1. {origin}/api/usage/token (New-API)
//       2. {origin}/v1/dashboard/billing/subscription + /usage (One-API)
//       3. {origin}/v1/credits (generic)

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// ------------------------------------------------------------ 4a. OpenRouter Credit API

type openRouterQuotaProber struct{}

func (openRouterQuotaProber) Name() string       { return "openrouter" }
func (openRouterQuotaProber) TTL() time.Duration { return QuotaHTTPTTL }
func (openRouterQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	if a.Subscription() {
		return QuotaCaps{}, false
	}
	_, host := baseOriginAndHost(a.BaseURL)
	if host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai") {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	if a.BaseURL == "" && (strings.EqualFold(a.KeyKind, "OPENROUTER_API_KEY") || strings.EqualFold(a.KeyEnv, "OPENROUTER_API_KEY")) {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	return QuotaCaps{}, false
}

func (openRouterQuotaProber) Probe(in QuotaProbeInput) Quota {
	now := Now()
	apiKey, err := ResolveAPIKey(in.Acct, in.Getenv)
	if err != nil {
		return Quota{
			Kind:       QuotaKindCredit,
			At:         now,
			Source:     QuotaSourcePollAPI,
			ProbeState: ProbeStateAuthError,
			Error:      sanitizeQuotaError(err.Error()),
		}
	}
	return probeOpenRouterCredit(in, apiKey, now)
}

func probeOpenRouterCredit(in QuotaProbeInput, apiKey string, now time.Time) Quota {
	q := Quota{Kind: QuotaKindCredit, At: now, Source: QuotaSourcePollAPI}
	if apiKey == "" {
		q.ProbeState = ProbeStateAuthError
		q.Error = "API key is not configured."
		return q
	}
	headers := [][2]string{{"Authorization", "Bearer " + apiKey}, {"Accept", "application/json"}}
	status, body, err := quotaProbeHTTPGet(in.Key, openRouterKeyURL, headers, in.Proxy, in.Direct)
	if err != nil {
		q.ProbeState = ProbeStateError
		q.Error = sanitizeQuotaError(err.Error(), apiKey)
		return q
	}
	if status == 401 || status == 403 {
		q.ProbeState = ProbeStateAuthError
		q.Error = fmt.Sprintf("HTTP %d", status)
		return q
	}
	if status == 429 {
		q.ProbeState = ProbeStateRateLimited
		q.Error = "HTTP 429"
		return q
	}
	if status < 200 || status >= 300 {
		q.ProbeState = ProbeStateError
		q.Error = sanitizeQuotaError(httpErrorText(status, body), apiKey)
		return q
	}
	var doc struct {
		Data struct {
			Limit          *float64 `json:"limit"`
			LimitRemaining *float64 `json:"limit_remaining"`
			Usage          *float64 `json:"usage"`
			IsFreeTier     bool     `json:"is_free_tier"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &doc) != nil {
		q.ProbeState = ProbeStateError
		q.Error = "Unexpected OpenRouter response."
		return q
	}
	credit := &CreditQuota{Currency: "USD"}
	if doc.Data.Limit != nil {
		credit.Total = floatPtr(*doc.Data.Limit)
	}
	if doc.Data.LimitRemaining != nil {
		credit.Remaining = floatPtr(math.Max(0, *doc.Data.LimitRemaining))
	}
	if doc.Data.Usage != nil {
		credit.Used = floatPtr(math.Max(0, *doc.Data.Usage))
	}
	if credit.Remaining == nil && credit.Total != nil && credit.Used != nil {
		credit.Remaining = floatPtr(math.Max(0, *credit.Total-*credit.Used))
	}
	// If key has no per-key cap, query account-level credits endpoint.
	if credit.Remaining == nil && credit.Total == nil {
		if st2, b2, err2 := quotaProbeHTTPGet(in.Key, openRouterCredsURL, headers, in.Proxy, in.Direct); err2 == nil && st2 >= 200 && st2 < 300 {
			var cdoc struct {
				Data struct {
					TotalCredits *float64 `json:"total_credits"`
					TotalUsage   *float64 `json:"total_usage"`
				} `json:"data"`
			}
			if json.Unmarshal(b2, &cdoc) == nil && cdoc.Data.TotalCredits != nil {
				tot := math.Max(0, *cdoc.Data.TotalCredits)
				used := 0.0
				if cdoc.Data.TotalUsage != nil {
					used = math.Max(0, *cdoc.Data.TotalUsage)
				}
				credit.Total = floatPtr(tot)
				credit.Used = floatPtr(used)
				credit.Remaining = floatPtr(math.Max(0, tot-used))
			}
		}
	}
	if credit.Remaining == nil && credit.Total == nil && credit.Used == nil {
		credit.Unlimited = !doc.Data.IsFreeTier
	}
	q.Credit = credit
	q.ProbeState = ProbeStateOK
	return q
}

// ------------------------------------------------------------ 4b. DeepSeek Official Balance API

type deepseekQuotaProber struct{}

func (deepseekQuotaProber) Name() string       { return "deepseek" }
func (deepseekQuotaProber) TTL() time.Duration { return QuotaHTTPTTL }
func (deepseekQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	if a.Subscription() {
		return QuotaCaps{}, false
	}
	_, host := baseOriginAndHost(a.BaseURL)
	if host == "api.deepseek.com" {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	if a.BaseURL == "" && (strings.EqualFold(a.KeyTarget(), "DEEPSEEK_API_KEY") ||
		strings.EqualFold(a.KeyKind, "DEEPSEEK_API_KEY") || strings.EqualFold(a.KeyEnv, "DEEPSEEK_API_KEY")) {
		return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
	}
	return QuotaCaps{}, false
}

func (deepseekQuotaProber) Probe(in QuotaProbeInput) Quota {
	now := Now()
	apiKey, err := ResolveAPIKey(in.Acct, in.Getenv)
	if err != nil {
		return Quota{
			Kind:       QuotaKindCredit,
			At:         now,
			Source:     QuotaSourcePollAPI,
			ProbeState: ProbeStateAuthError,
			Error:      sanitizeQuotaError(err.Error()),
		}
	}
	return probeDeepSeekBalance(in, apiKey, now)
}

func probeDeepSeekBalance(in QuotaProbeInput, apiKey string, now time.Time) Quota {
	q := Quota{Kind: QuotaKindCredit, At: now, Source: QuotaSourcePollAPI}
	if apiKey == "" {
		q.ProbeState = ProbeStateAuthError
		q.Error = "API key is not configured."
		return q
	}
	headers := [][2]string{{"Authorization", "Bearer " + apiKey}, {"Accept", "application/json"}}
	status, body, err := quotaProbeHTTPGet(in.Key, deepseekBalanceURL, headers, in.Proxy, in.Direct)
	if err != nil {
		q.ProbeState = ProbeStateError
		q.Error = sanitizeQuotaError(err.Error(), apiKey)
		return q
	}
	if status == 401 || status == 403 {
		q.ProbeState = ProbeStateAuthError
		q.Error = fmt.Sprintf("HTTP %d", status)
		return q
	}
	if status == 429 {
		q.ProbeState = ProbeStateRateLimited
		q.Error = "HTTP 429"
		return q
	}
	if status < 200 || status >= 300 {
		q.ProbeState = ProbeStateError
		q.Error = sanitizeQuotaError(httpErrorText(status, body), apiKey)
		return q
	}
	var doc struct {
		IsAvailable  bool `json:"is_available"`
		BalanceInfos []struct {
			Currency     string `json:"currency"`
			TotalBalance string `json:"total_balance"`
		} `json:"balance_infos"`
	}
	if json.Unmarshal(body, &doc) != nil {
		q.ProbeState = ProbeStateError
		q.Error = "Unexpected DeepSeek balance response."
		return q
	}
	currency := "USD"
	var bal float64
	found := false
	for _, info := range doc.BalanceInfos {
		v, ok := parseJSONFloat(info.TotalBalance)
		if !ok {
			continue
		}
		if !found || (bal <= 0 && v > 0) {
			currency = strings.ToUpper(strings.TrimSpace(info.Currency))
			if currency == "" {
				currency = "USD"
			}
			bal = math.Max(0, v)
			found = true
		}
	}
	if !found && !doc.IsAvailable {
		bal = 0
		found = true
	}
	if !found {
		q.ProbeState = ProbeStateError
		q.Error = "DeepSeek reported no balance info."
		return q
	}
	q.Credit = &CreditQuota{Currency: currency, Remaining: floatPtr(bal)}
	q.ProbeState = ProbeStateOK
	return q
}

// ------------------------------------------------------------ 5. Custom Relay Safe Probe Chain

type customRelayQuotaProber struct{}

func (customRelayQuotaProber) Name() string       { return "custom_relay" }
func (customRelayQuotaProber) TTL() time.Duration { return QuotaHTTPTTL }
func (customRelayQuotaProber) Capabilities(a Account) (QuotaCaps, bool) {
	// relayAccount: an API-key account, or a key folder with its relay.
	ra, _, ok := relayAccount(a)
	if !ok || strings.TrimSpace(ra.BaseURL) == "" {
		return QuotaCaps{}, false
	}
	origin, host := baseOriginAndHost(ra.BaseURL)
	if origin == "" || host == "" || isOfficialNonQuotaHost(host) {
		return QuotaCaps{}, false
	}
	return QuotaCaps{CanRefresh: true, Mode: "upstream"}, true
}

func (customRelayQuotaProber) Probe(in QuotaProbeInput) Quota {
	now := Now()
	q := Quota{Kind: QuotaKindCredit, At: now, Source: QuotaSourcePollAPI}
	ra, kf, ok := relayAccount(in.Acct)
	origin, host := baseOriginAndHost(ra.BaseURL)
	if !ok || origin == "" || isOfficialNonQuotaHost(host) {
		q.Kind = QuotaKindUnsupported
		q.ProbeState = ProbeStateUnsupported
		return q
	}
	apiKey, err := relayKey(in.Acct, kf, in.Getenv)
	if err != nil {
		q.ProbeState = ProbeStateAuthError
		q.Error = sanitizeQuotaError(err.Error())
		return q
	}
	if apiKey == "" {
		q.ProbeState = ProbeStateAuthError
		q.Error = "API key is not configured."
		return q
	}
	headers := [][2]string{{"Authorization", "Bearer " + apiKey}, {"Accept", "application/json"}}

	// Step 1: New-API GET {origin}/api/usage/token
	st1, b1, err1 := quotaProbeHTTPGet(in.Key, origin+"/api/usage/token", headers, in.Proxy, in.Direct)
	if err1 == nil {
		if st1 == 401 || st1 == 403 {
			q.ProbeState = ProbeStateAuthError
			q.Error = fmt.Sprintf("HTTP %d", st1)
			return q
		}
		if st1 == 429 {
			q.ProbeState = ProbeStateRateLimited
			q.Error = "HTTP 429"
			return q
		}
		if st1 >= 200 && st1 < 300 {
			if c := parseNewAPITokenUsage(b1); c != nil {
				q.Credit = c
				q.ProbeState = ProbeStateOK
				return q
			}
		}
	}

	// Step 2: One-API GET {origin}/v1/dashboard/billing/subscription (+ usage)
	st2, b2, err2 := quotaProbeHTTPGet(in.Key, origin+"/v1/dashboard/billing/subscription", headers, in.Proxy, in.Direct)
	if err2 == nil {
		if st2 == 401 || st2 == 403 {
			q.ProbeState = ProbeStateAuthError
			q.Error = fmt.Sprintf("HTTP %d", st2)
			return q
		}
		if st2 == 429 {
			q.ProbeState = ProbeStateRateLimited
			q.Error = "HTTP 429"
			return q
		}
		if st2 >= 200 && st2 < 300 {
			if c := parseOneAPIBilling(in.Key, origin, b2, headers, in.Proxy, in.Direct, now); c != nil {
				q.Credit = c
				q.ProbeState = ProbeStateOK
				return q
			}
		}
	}

	// Step 3: Generic GET {origin}/v1/credits
	st3, b3, err3 := quotaProbeHTTPGet(in.Key, origin+"/v1/credits", headers, in.Proxy, in.Direct)
	if err3 == nil {
		if st3 == 401 || st3 == 403 {
			q.ProbeState = ProbeStateAuthError
			q.Error = fmt.Sprintf("HTTP %d", st3)
			return q
		}
		if st3 == 429 {
			q.ProbeState = ProbeStateRateLimited
			q.Error = "HTTP 429"
			return q
		}
		if st3 >= 200 && st3 < 300 {
			if c := parseGenericCredits(b3); c != nil {
				q.Credit = c
				q.ProbeState = ProbeStateOK
				return q
			}
		}
	}

	if err1 != nil && err2 != nil && err3 != nil {
		q.ProbeState = ProbeStateError
		q.Error = sanitizeQuotaError(err1.Error(), apiKey)
		return q
	}
	if st1 >= 500 || st2 >= 500 || st3 >= 500 {
		q.ProbeState = ProbeStateError
		q.Error = fmt.Sprintf("HTTP %d", maxStatus(st1, st2, st3))
		return q
	}
	q.Kind = QuotaKindUnsupported
	q.ProbeState = ProbeStateUnsupported
	return q
}

func maxStatus(vals ...int) int {
	best := 0
	for _, v := range vals {
		if v > best {
			best = v
		}
	}
	return best
}

func httpErrorText(status int, body []byte) string {
	if msg := relayMessage(body); msg != "" {
		return fmt.Sprintf("HTTP %d: %s", status, msg)
	}
	return fmt.Sprintf("HTTP %d", status)
}

func parseNewAPITokenUsage(body []byte) *CreditQuota {
	var raw map[string]any
	if json.Unmarshal(body, &raw) != nil {
		return nil
	}
	data, _ := raw["data"].(map[string]any)
	if data == nil {
		data = raw
	}
	granted, hasGranted := parseJSONFloat(data["total_granted"])
	used, hasUsed := parseJSONFloat(data["total_used"])
	avail, hasAvail := parseJSONFloat(data["total_available"])
	unlim, _ := data["unlimited_quota"].(bool)
	if !hasGranted && !hasUsed && !hasAvail && !unlim {
		return nil
	}
	c := &CreditQuota{Currency: "USD", Unlimited: unlim}
	if hasGranted {
		c.Total = floatPtr(math.Max(0, granted))
	}
	if hasUsed {
		c.Used = floatPtr(math.Max(0, used))
	}
	if hasAvail {
		c.Remaining = floatPtr(math.Max(0, avail))
	} else if hasGranted && hasUsed {
		c.Remaining = floatPtr(math.Max(0, granted-used))
	}
	if exp, ok := parseJSONFloat(data["expires_at"]); ok && exp > 0 {
		if exp > 1e12 {
			exp /= 1000
		}
		c.ExpiresAt = time.Unix(int64(exp), 0).UTC().Format(time.RFC3339)
	}
	return c
}

func parseOneAPIBilling(key, origin string, subBody []byte, headers [][2]string, proxy string, direct bool, now time.Time) *CreditQuota {
	var sub map[string]any
	if json.Unmarshal(subBody, &sub) != nil {
		return nil
	}
	limit, hasLimit := parseJSONFloat(sub["hard_limit_usd"])
	if !hasLimit {
		limit, hasLimit = parseJSONFloat(sub["system_hard_limit_usd"])
	}
	if !hasLimit {
		return nil
	}
	c := &CreditQuota{Currency: "USD", Total: floatPtr(math.Max(0, limit))}
	if exp, ok := parseJSONFloat(sub["access_until"]); ok && exp > 0 {
		c.ExpiresAt = time.Unix(int64(exp), 0).UTC().Format(time.RFC3339)
	}
	start := now.AddDate(0, -3, 0).Format("2006-01-02")
	end := now.AddDate(0, 0, 1).Format("2006-01-02")
	u := origin + "/v1/dashboard/billing/usage?start_date=" + start + "&end_date=" + end
	if st, ub, err := quotaProbeHTTPGet(key, u, headers, proxy, direct); err == nil && st >= 200 && st < 300 {
		var udoc map[string]any
		if json.Unmarshal(ub, &udoc) == nil {
			if cents, ok := parseJSONFloat(udoc["total_usage"]); ok && cents >= 0 {
				usedUSD := cents / 100.0
				c.Used = floatPtr(usedUSD)
				c.Remaining = floatPtr(math.Max(0, limit-usedUSD))
			}
		}
	}
	if c.Remaining == nil {
		c.Remaining = floatPtr(math.Max(0, limit))
	}
	return c
}

func parseGenericCredits(body []byte) *CreditQuota {
	var raw map[string]any
	if json.Unmarshal(body, &raw) != nil {
		return nil
	}
	data, _ := raw["data"].(map[string]any)
	if data == nil {
		data = raw
	}
	total, hasTotal := parseJSONFloat(data["total_credits"])
	used, hasUsed := parseJSONFloat(data["total_usage"])
	rem, hasRem := parseJSONFloat(data["remaining_credits"])
	if !hasRem {
		rem, hasRem = parseJSONFloat(data["balance"])
	}
	if !hasRem {
		rem, hasRem = parseJSONFloat(data["credits"])
	}
	if !hasTotal && !hasUsed && !hasRem {
		return nil
	}
	currency := "USD"
	if cur, ok := data["currency"].(string); ok && strings.TrimSpace(cur) != "" {
		currency = strings.ToUpper(strings.TrimSpace(cur))
	}
	c := &CreditQuota{Currency: currency}
	if hasTotal {
		c.Total = floatPtr(math.Max(0, total))
	}
	if hasUsed {
		c.Used = floatPtr(math.Max(0, used))
	}
	if hasRem {
		c.Remaining = floatPtr(math.Max(0, rem))
	} else if hasTotal && hasUsed {
		c.Remaining = floatPtr(math.Max(0, total-used))
	}
	return c
}
