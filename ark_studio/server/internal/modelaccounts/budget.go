// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Optional local token budget cap on a model account (T-0633): when an account
// has no upstream balance/quota endpoint (or alongside upstream quota), ARK
// compares local token usage (daily or monthly) against LimitTokens and emits
// a unified budget quota snapshot and health summary.

import (
	"math"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// Budget periods.
const (
	BudgetPeriodDaily   = "daily"
	BudgetPeriodMonthly = "monthly"

	defaultBudgetWarnPercent = 20
	maxBudgetTokens          = int64(1_000_000_000_000_000) // 1e15
)

// Budget is an optional local token and/or USD budget cap configured on an account.
type Budget struct {
	Period       string  `json:"period,omitempty"`
	LimitTokens  int64   `json:"limit_tokens,omitempty"`
	WarnPercent  int     `json:"warn_percent,omitempty"`
	USDWarn      float64 `json:"usd_warn,omitempty"`
	USDHardLimit float64 `json:"usd_hard_limit,omitempty"`
}

// BudgetQuota is the live usage-vs-cap snapshot computed from Budget + usage.
type BudgetQuota struct {
	Period           string  `json:"period"`
	UsedTokens       int64   `json:"used_tokens"`
	LimitTokens      int64   `json:"limit_tokens"`
	WarnPercent      int     `json:"warn_percent"`
	RemainingPercent float64 `json:"remaining_percent"`
	USDWarn          float64 `json:"usd_warn,omitempty"`
	USDHardLimit     float64 `json:"usd_hard_limit,omitempty"`
	UsedUSD          float64 `json:"used_usd,omitempty"`
}

// NormalizeBudget validates and normalizes an optional account budget.
// A nil budget or zero limit_tokens + zero USD caps disables the cap (returns nil, nil).
func NormalizeBudget(b *Budget) (*Budget, error) {
	if b == nil {
		return nil, nil
	}
	period := strings.ToLower(strings.TrimSpace(b.Period))
	hasUSD := b.USDWarn > 0 || b.USDHardLimit > 0
	if b.LimitTokens <= 0 && !hasUSD && period == "" {
		return nil, nil
	}
	if b.USDWarn < 0 || b.USDHardLimit < 0 || math.IsNaN(b.USDWarn) || math.IsNaN(b.USDHardLimit) {
		return nil, errf(400, "MODEL_ACCOUNT_BUDGET", "Budget USD limits must be non-negative.")
	}
	if b.USDWarn > 0 && b.USDHardLimit > 0 && b.USDWarn > b.USDHardLimit {
		return nil, errf(400, "MODEL_ACCOUNT_BUDGET", "Budget USD warning cannot exceed USD hard limit.")
	}
	if b.LimitTokens <= 0 && !hasUSD {
		return nil, errf(400, "MODEL_ACCOUNT_BUDGET", "Budget token limit or USD limit must be a positive number.")
	}
	if b.LimitTokens > maxBudgetTokens {
		return nil, errf(400, "MODEL_ACCOUNT_BUDGET", "Budget token limit is too large.")
	}
	if period == "" {
		period = BudgetPeriodMonthly
	}
	if period != BudgetPeriodDaily && period != BudgetPeriodMonthly {
		return nil, errf(400, "MODEL_ACCOUNT_BUDGET", "Budget period must be daily or monthly.")
	}
	warn := b.WarnPercent
	if warn <= 0 {
		warn = defaultBudgetWarnPercent
	}
	if warn < 1 {
		warn = 1
	}
	if warn > 90 {
		warn = 90
	}
	return &Budget{
		Period:       period,
		LimitTokens:  b.LimitTokens,
		WarnPercent:  warn,
		USDWarn:      math.Round(b.USDWarn*1_000_000) / 1_000_000,
		USDHardLimit: math.Round(b.USDHardLimit*1_000_000) / 1_000_000,
	}, nil
}

// Public returns the JSON object of a budget cap (nil when not configured).
func (b *Budget) Public() any {
	if b == nil || (b.LimitTokens <= 0 && b.USDWarn <= 0 && b.USDHardLimit <= 0) {
		return nil
	}
	warn := b.WarnPercent
	if warn <= 0 {
		warn = defaultBudgetWarnPercent
	}
	period := b.Period
	if period == "" {
		period = BudgetPeriodMonthly
	}
	o := pyjson.NewObject("period", period, "limit_tokens", b.LimitTokens, "warn_percent", int64(warn))
	if b.USDWarn > 0 {
		o.Set("usd_warn", b.USDWarn)
	}
	if b.USDHardLimit > 0 {
		o.Set("usd_hard_limit", b.USDHardLimit)
	}
	return o
}

// Public returns the JSON object of a live budget snapshot.
func (b *BudgetQuota) Public() any {
	if b == nil || (b.LimitTokens <= 0 && b.USDWarn <= 0 && b.USDHardLimit <= 0) {
		return nil
	}
	o := pyjson.NewObject(
		"period", b.Period,
		"used_tokens", b.UsedTokens,
		"limit_tokens", b.LimitTokens,
		"warn_percent", int64(b.WarnPercent),
		"remaining_percent", b.RemainingPercent,
	)
	if b.USDWarn > 0 {
		o.Set("usd_warn", b.USDWarn)
	}
	if b.USDHardLimit > 0 {
		o.Set("usd_hard_limit", b.USDHardLimit)
	}
	if b.UsedUSD > 0 {
		o.Set("used_usd", b.UsedUSD)
	}
	return o
}

// ComputeBudgetQuota turns a configured Budget and local daily/monthly/total
// token counts into a BudgetQuota snapshot (nil when b is unconfigured).
func ComputeBudgetQuota(b *Budget, dailyTokens, monthlyTokens, totalTokens int64) *BudgetQuota {
	if b == nil || b.LimitTokens <= 0 {
		return nil
	}
	period := b.Period
	if period == "" {
		period = BudgetPeriodMonthly
	}
	warn := b.WarnPercent
	if warn <= 0 {
		warn = defaultBudgetWarnPercent
	}
	var used int64
	if period == BudgetPeriodDaily {
		used = dailyTokens
	} else {
		used = monthlyTokens
	}
	if used < 0 {
		used = 0
	}
	if used == 0 && totalTokens > 0 && dailyTokens == 0 && monthlyTokens == 0 {
		used = totalTokens
	}
	rem := float64(b.LimitTokens-used) / float64(b.LimitTokens) * 100
	if rem < 0 {
		rem = 0
	}
	if rem > 100 {
		rem = 100
	}
	return &BudgetQuota{
		Period:           period,
		UsedTokens:       used,
		LimitTokens:      b.LimitTokens,
		WarnPercent:      warn,
		RemainingPercent: math.Round(rem*10) / 10,
	}
}
