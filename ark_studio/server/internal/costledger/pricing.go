// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Package costledger maintains ARK Studio's per-project, per-unit, per-session,
// per-account, and per-model USD cost ledger alongside synchronous pre-turn
// hard budget policies and Needs-You override workflows (T-0761).
package costledger

import (
	"math"
	"sort"
	"strings"
)

// PricingSource classifies how an event's USD cost was obtained.
const (
	SourceReported  = "reported"  // native total_cost_usd reported by the harness/API
	SourceEstimated = "estimated" // estimated from token counts + model pricing table
	SourceUnpriced  = "unpriced"  // model did not match any known/custom rate
)

// ModelPrice holds USD rates per 1,000,000 tokens for a model or prefix.
type ModelPrice struct {
	Model          string  `json:"model"`
	InputPerM      float64 `json:"input_per_m"`
	OutputPerM     float64 `json:"output_per_m"`
	CacheReadPerM  float64 `json:"cache_read_per_m"`
	CacheWritePerM float64 `json:"cache_write_per_m"`
	Custom         bool    `json:"custom,omitempty"`
}

// DefaultPricing returns the built-in model USD rate catalog (per 1M tokens).
// Rates include standard cache_read discounts (~90% off input for Claude / ~50-75%
// off for OpenAI & Gemini) and cache_write premiums where applicable.
func DefaultPricing() []ModelPrice {
	return []ModelPrice{
		// Anthropic Claude
		{Model: "claude-opus-4", InputPerM: 15.00, OutputPerM: 75.00, CacheReadPerM: 1.50, CacheWritePerM: 18.75},
		{Model: "claude-sonnet-4", InputPerM: 3.00, OutputPerM: 15.00, CacheReadPerM: 0.30, CacheWritePerM: 3.75},
		{Model: "claude-haiku-4", InputPerM: 0.80, OutputPerM: 4.00, CacheReadPerM: 0.08, CacheWritePerM: 1.00},
		{Model: "claude-3-7-sonnet", InputPerM: 3.00, OutputPerM: 15.00, CacheReadPerM: 0.30, CacheWritePerM: 3.75},
		{Model: "claude-3-5-sonnet", InputPerM: 3.00, OutputPerM: 15.00, CacheReadPerM: 0.30, CacheWritePerM: 3.75},
		{Model: "claude-3-5-haiku", InputPerM: 0.80, OutputPerM: 4.00, CacheReadPerM: 0.08, CacheWritePerM: 1.00},
		{Model: "claude-3-opus", InputPerM: 15.00, OutputPerM: 75.00, CacheReadPerM: 1.50, CacheWritePerM: 18.75},
		// OpenAI / Codex
		{Model: "gpt-5-codex", InputPerM: 1.25, OutputPerM: 10.00, CacheReadPerM: 0.125, CacheWritePerM: 1.25},
		{Model: "gpt-5-mini", InputPerM: 0.25, OutputPerM: 2.00, CacheReadPerM: 0.025, CacheWritePerM: 0.25},
		{Model: "gpt-5", InputPerM: 1.25, OutputPerM: 10.00, CacheReadPerM: 0.125, CacheWritePerM: 1.25},
		{Model: "o3-mini", InputPerM: 1.10, OutputPerM: 4.40, CacheReadPerM: 0.55, CacheWritePerM: 1.10},
		{Model: "o3", InputPerM: 2.00, OutputPerM: 8.00, CacheReadPerM: 0.50, CacheWritePerM: 2.00},
		{Model: "o4-mini", InputPerM: 1.10, OutputPerM: 4.40, CacheReadPerM: 0.275, CacheWritePerM: 1.10},
		{Model: "gpt-4.1-mini", InputPerM: 0.40, OutputPerM: 1.60, CacheReadPerM: 0.10, CacheWritePerM: 0.40},
		{Model: "gpt-4.1-nano", InputPerM: 0.10, OutputPerM: 0.40, CacheReadPerM: 0.025, CacheWritePerM: 0.10},
		{Model: "gpt-4.1", InputPerM: 2.00, OutputPerM: 8.00, CacheReadPerM: 0.50, CacheWritePerM: 2.00},
		{Model: "gpt-4o-mini", InputPerM: 0.15, OutputPerM: 0.60, CacheReadPerM: 0.075, CacheWritePerM: 0.15},
		{Model: "gpt-4o", InputPerM: 2.50, OutputPerM: 10.00, CacheReadPerM: 1.25, CacheWritePerM: 2.50},
		{Model: "codex-mini", InputPerM: 1.50, OutputPerM: 6.00, CacheReadPerM: 0.375, CacheWritePerM: 1.50},
		// Google Gemini
		{Model: "gemini-2.5-pro", InputPerM: 1.25, OutputPerM: 10.00, CacheReadPerM: 0.3125, CacheWritePerM: 1.25},
		{Model: "gemini-2.5-flash", InputPerM: 0.30, OutputPerM: 2.50, CacheReadPerM: 0.075, CacheWritePerM: 0.30},
		{Model: "gemini-2.0-flash", InputPerM: 0.10, OutputPerM: 0.40, CacheReadPerM: 0.025, CacheWritePerM: 0.10},
		// DeepSeek
		{Model: "deepseek-reasoner", InputPerM: 0.55, OutputPerM: 2.19, CacheReadPerM: 0.14, CacheWritePerM: 0.55},
		{Model: "deepseek-chat", InputPerM: 0.27, OutputPerM: 1.10, CacheReadPerM: 0.07, CacheWritePerM: 0.27},
	}
}

// NormalizeModelKey canonicalizes a model identifier for lookup.
func NormalizeModelKey(model string) string {
	s := strings.ToLower(strings.TrimSpace(model))
	// Strip optional provider prefix like "anthropic/" or "openai/" or "models/".
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	return s
}

// ResolvePrice finds the best matching ModelPrice for model:
// 1. Exact custom override match
// 2. Longest-prefix custom override match
// 3. Exact built-in match
// 4. Longest-prefix built-in match
func ResolvePrice(model string, overrides map[string]ModelPrice) (ModelPrice, bool) {
	key := NormalizeModelKey(model)
	if key == "" {
		return ModelPrice{}, false
	}
	if len(overrides) > 0 {
		if p, ok := overrides[key]; ok {
			p.Custom = true
			return p, true
		}
		var best ModelPrice
		bestLen := 0
		for k, p := range overrides {
			nk := NormalizeModelKey(k)
			if nk != "" && strings.HasPrefix(key, nk) && len(nk) > bestLen {
				best = p
				best.Custom = true
				bestLen = len(nk)
			}
		}
		if bestLen > 0 {
			return best, true
		}
	}
	defaults := DefaultPricing()
	var best ModelPrice
	bestLen := 0
	for _, p := range defaults {
		nk := NormalizeModelKey(p.Model)
		if key == nk {
			return p, true
		}
		if strings.HasPrefix(key, nk) && len(nk) > bestLen {
			best = p
			bestLen = len(nk)
		}
	}
	if bestLen > 0 {
		return best, true
	}
	return ModelPrice{}, false
}

// EstimateCost calculates the USD cost of a token usage event and classifies it
// as "reported" (harness reported native USD), "estimated" (matched rate table),
// or "unpriced" (unknown model with no native USD).
func EstimateCost(model string, inTok, outTok, cacheReadTok, cacheWriteTok int64, nativeCostUSD *float64, overrides map[string]ModelPrice) (costUSD float64, source string, matchedModel string) {
	if nativeCostUSD != nil && !math.IsNaN(*nativeCostUSD) && !math.IsInf(*nativeCostUSD, 0) && *nativeCostUSD >= 0 {
		return RoundUSD(*nativeCostUSD), SourceReported, NormalizeModelKey(model)
	}
	price, ok := ResolvePrice(model, overrides)
	if !ok {
		return 0, SourceUnpriced, ""
	}
	if inTok < 0 {
		inTok = 0
	}
	if outTok < 0 {
		outTok = 0
	}
	if cacheReadTok < 0 {
		cacheReadTok = 0
	}
	if cacheWriteTok < 0 {
		cacheWriteTok = 0
	}
	usd := (float64(inTok)*price.InputPerM +
		float64(outTok)*price.OutputPerM +
		float64(cacheReadTok)*price.CacheReadPerM +
		float64(cacheWriteTok)*price.CacheWritePerM) / 1_000_000.0
	return RoundUSD(usd), SourceEstimated, price.Model
}

// RoundUSD rounds a USD amount to 6 decimal places (micro-dollar precision).
func RoundUSD(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return math.Round(v*1_000_000) / 1_000_000
}

// MergedPricing returns the sorted catalog combining DefaultPricing and custom overrides.
func MergedPricing(overrides map[string]ModelPrice) []ModelPrice {
	byKey := map[string]ModelPrice{}
	for _, p := range DefaultPricing() {
		byKey[NormalizeModelKey(p.Model)] = p
	}
	for k, p := range overrides {
		nk := NormalizeModelKey(k)
		if nk == "" {
			nk = NormalizeModelKey(p.Model)
		}
		if nk == "" {
			continue
		}
		p.Model = nk
		p.Custom = true
		byKey[nk] = p
	}
	out := make([]ModelPrice, 0, len(byKey))
	for _, p := range byKey {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
	return out
}
