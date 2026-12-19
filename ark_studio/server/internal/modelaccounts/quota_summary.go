// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Quota health summaries, unified JSON DTO builders, and Account.Option()
// quota/budget badge attachment (T-0631 / T-0632 / T-0633).

import (
	"fmt"
	"math"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func quotaNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}

// SummarizeQuota computes a compact health badge for a Quota + cooldown state.
func SummarizeQuota(q Quota, cooldownUntil time.Time) QuotaSummary {
	now := Now()
	cooling := !cooldownUntil.IsZero() && cooldownUntil.After(now)
	var sum QuotaSummary
	sum.Health = QuotaHealthUnknown

	if q.Limits != nil {
		windows, _ := q.Limits.Value("windows").([]any)
		minRem := math.Inf(1)
		rejected := strings.EqualFold(pyjson.Str(q.Limits.Value("status")), "rejected")
		groupMin := map[string]float64{}
		for _, raw := range windows {
			w, ok := raw.(*pyjson.Object)
			if !ok || w == nil {
				continue
			}
			var rem float64
			has := false
			if r, ok := quotaNumber(w.Value("remaining_percent")); ok {
				rem, has = r, true
			} else if u, ok := quotaNumber(w.Value("used_percent")); ok {
				rem, has = math.Max(0, math.Min(100, 100-u)), true
			}
			if !has {
				continue
			}
			if rem < minRem {
				minRem = rem
			}
			g := strings.TrimSpace(pyjson.Str(w.Value("group")))
			if prev, exists := groupMin[g]; !exists || rem < prev {
				groupMin[g] = rem
			}
		}
		if len(groupMin) > 1 {
			maxGroupRem := math.Inf(-1)
			minGroupRem := math.Inf(1)
			for _, gRem := range groupMin {
				if gRem > maxGroupRem {
					maxGroupRem = gRem
				}
				if gRem < minGroupRem {
					minGroupRem = gRem
				}
			}
			if maxGroupRem <= 0 {
				r := 0.0
				sum.MinRemainingPercent = &r
				sum.ShortLabel = "0%"
				sum.Health = QuotaHealthExhausted
			} else if minGroupRem <= 0 {
				// Partial multi-group exhaustion (e.g. Antigravity Claude/GPT 0% while Gemini 86%):
				// keep the account usable with a non-blocking warn badge instead of exhausted.
				r := math.Round(maxGroupRem*10) / 10
				sum.MinRemainingPercent = &r
				sum.ShortLabel = fmt.Sprintf("%.0f%%", math.Round(r))
				if r < 10 {
					sum.Health = QuotaHealthLow
				} else {
					sum.Health = QuotaHealthWarn
				}
			} else {
				r := math.Round(minRem*10) / 10
				sum.MinRemainingPercent = &r
				sum.ShortLabel = fmt.Sprintf("%.0f%%", math.Round(r))
				switch {
				case cooling:
					sum.Health = QuotaHealthExhausted
				case r < 10:
					sum.Health = QuotaHealthLow
				case r <= 30:
					sum.Health = QuotaHealthWarn
				default:
					sum.Health = QuotaHealthOK
				}
			}
		} else if !math.IsInf(minRem, 1) {
			r := math.Round(minRem*10) / 10
			sum.MinRemainingPercent = &r
			sum.ShortLabel = fmt.Sprintf("%.0f%%", math.Round(r))
			switch {
			case cooling || rejected || r <= 0:
				sum.Health = QuotaHealthExhausted
			case r < 10:
				sum.Health = QuotaHealthLow
			case r <= 30:
				sum.Health = QuotaHealthWarn
			default:
				sum.Health = QuotaHealthOK
			}
		} else if rejected {
			sum.Health = QuotaHealthExhausted
			sum.ShortLabel = "0%"
		}
	} else if q.Credit != nil {
		c := q.Credit
		if c.Unlimited {
			sum.Health = QuotaHealthOK
			sum.ShortLabel = "∞"
		} else if c.Remaining != nil {
			rem := math.Max(0, *c.Remaining)
			sum.ShortLabel = formatCreditShort(c.Currency, rem)
			if c.Total != nil && *c.Total > 0 {
				pct := math.Round(math.Max(0, math.Min(100, rem/(*c.Total)*100))*10) / 10
				sum.MinRemainingPercent = &pct
				switch {
				case cooling || pct <= 0:
					sum.Health = QuotaHealthExhausted
				case pct < 10:
					sum.Health = QuotaHealthLow
				case pct <= 30:
					sum.Health = QuotaHealthWarn
				default:
					sum.Health = QuotaHealthOK
				}
			} else {
				switch {
				case cooling || rem <= 0:
					sum.Health = QuotaHealthExhausted
				case rem < 1:
					sum.Health = QuotaHealthLow
				case rem < 5:
					sum.Health = QuotaHealthWarn
				default:
					sum.Health = QuotaHealthOK
				}
			}
		}
	} else if q.Budget != nil && q.Budget.LimitTokens > 0 {
		pct := q.Budget.RemainingPercent
		sum.MinRemainingPercent = &pct
		sum.ShortLabel = fmt.Sprintf("%.0f%%", math.Round(pct))
		warnPct := float64(q.Budget.WarnPercent)
		if warnPct <= 0 {
			warnPct = defaultBudgetWarnPercent
		}
		switch {
		case cooling || pct <= 0:
			sum.Health = QuotaHealthExhausted
		case pct < 10:
			sum.Health = QuotaHealthLow
		case pct <= warnPct:
			sum.Health = QuotaHealthWarn
		default:
			sum.Health = QuotaHealthOK
		}
	}

	if cooling {
		sum.Health = QuotaHealthExhausted
	}
	// T-0740: a remaining value is shown only when one of the branches above
	// derived it from real data; a bare cooldown or an empty answer shows none.
	sum.ShowRemaining = sum.ShortLabel != "" || sum.MinRemainingPercent != nil
	return sum
}

// RemainingNoteNotReported marks an API-type account whose relay/provider
// reports no remaining quota (T-0740): clients show no remaining bar, and the
// account details carry one "this relay doesn't report quota" line.
const RemainingNoteNotReported = "not_reported"

// WithRemainingNote returns the account-row quota summary with the T-0740
// display decision: for an API-type account (method api_key, or a key folder)
// that has no real remaining value it sets remaining_note=not_reported, building
// a summary (cooldown-aware) when there was none. Non-API rows pass through.
func WithRemainingNote(summary any, apiType bool, cooldownUntil time.Time) any {
	if !apiType {
		return summary
	}
	obj, _ := summary.(*pyjson.Object)
	if obj == nil {
		obj = SummarizeQuota(Quota{}, cooldownUntil).Public()
	}
	if show, _ := obj.Value("show_remaining").(bool); !show {
		obj.Set("remaining_note", RemainingNoteNotReported)
	}
	return obj
}

func formatCreditShort(currency string, amount float64) string {
	sym := "$"
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", "USD":
		sym = "$"
	case "CNY", "RMB":
		sym = "¥"
	case "EUR":
		sym = "€"
	default:
		return fmt.Sprintf("%.2f %s", amount, strings.ToUpper(strings.TrimSpace(currency)))
	}
	if amount >= 100 {
		return fmt.Sprintf("%s%.0f", sym, amount)
	}
	return fmt.Sprintf("%s%.2f", sym, amount)
}

func inferQuotaKind(q Quota) string {
	if q.Kind != "" {
		return q.Kind
	}
	if q.Limits != nil {
		return QuotaKindWindow
	}
	if q.Credit != nil {
		return QuotaKindCredit
	}
	if q.Budget != nil {
		return QuotaKindBudget
	}
	if q.ProbeState == ProbeStateUnsupported {
		return QuotaKindUnsupported
	}
	return ""
}

// QuotaPublic is the backward-compatible + unified JSON of a quota answer (nil when never read).
func QuotaPublic(q Quota, ok bool) any {
	if !ok {
		return nil
	}
	return quotaObject(q, nil, QuotaCaps{}, time.Time{})
}

// QuotaPublicFor builds the unified quota DTO for account a, merging cached upstream/stream
// quota, optional local budget snapshot, capabilities, and cooldown-aware summary.
func QuotaPublicFor(a Account, q Quota, ok bool, budget *BudgetQuota, cooldownUntil time.Time) *pyjson.Object {
	caps := QuotaCapabilities(a)
	if !ok {
		if budget == nil {
			return nil
		}
		q = Quota{
			Kind:       QuotaKindBudget,
			Budget:     budget,
			ProbeState: ProbeStateOK,
			Source:     QuotaSourceLocalBudget,
			At:         Now(),
		}
	} else if budget != nil {
		q.Budget = budget
		if q.Limits == nil && q.Credit == nil && q.Kind != QuotaKindUnsupported {
			q.Kind = QuotaKindBudget
			if q.Source == "" {
				q.Source = QuotaSourceLocalBudget
			}
			if q.ProbeState == "" {
				q.ProbeState = ProbeStateOK
			}
		}
	}
	return quotaObject(q, &caps, caps, cooldownUntil)
}

func quotaObject(q Quota, capsPtr *QuotaCaps, caps QuotaCaps, cooldownUntil time.Time) *pyjson.Object {
	var limits any
	if q.Limits != nil {
		limits = q.Limits
	}
	src := q.Source
	if src == "" {
		src = QuotaSourcePollCLI
	}
	state := q.ProbeState
	if state == "" {
		if q.Error != "" {
			state = ProbeStateError
		} else if q.Stale {
			state = ProbeStateStale
		} else {
			state = ProbeStateOK
		}
	}
	atStr := ""
	if !q.At.IsZero() {
		atStr = q.At.UTC().Format(time.RFC3339)
	}
	sum := SummarizeQuota(q, cooldownUntil)
	out := pyjson.NewObject(
		"kind", inferQuotaKind(q),
		"limits", limits,
		"credit", q.Credit.Public(),
		"budget", q.Budget.Public(),
		"probe_state", state,
		"error", q.Error,
		"at", atStr,
		"checked_at", atStr,
		"source", src,
		"summary", sum.Public(),
	)
	if capsPtr != nil {
		out.Set("capabilities", caps.Public())
	}
	return out
}

// attachOptionQuota adds compact, redacted quota_summary and cooldown_until
// to an Account.Option() object returned in /api/agent-sessions/presets.
func attachOptionQuota(out *pyjson.Object, a Account) {
	key := QuotaKey(a.Harness, a.ID)
	cool := CooldownUntil(key)
	coolStr := ""
	if !cool.IsZero() {
		coolStr = cool.UTC().Format(time.RFC3339)
	}
	out.Set("cooldown_until", coolStr)
	q, ok := CachedQuota(key)
	if ok || !cool.IsZero() {
		sum := SummarizeQuota(q, cool)
		if sum.Health != QuotaHealthUnknown || sum.ShortLabel != "" {
			out.Set("quota_summary", sum.Public())
		}
	}
}

// AttachOptionBudget enriches an Account.Option() object with local budget
// summary when no upstream quota summary was already present.
func AttachOptionBudget(out *pyjson.Object, a Account, daily, monthly, total int64) {
	if out == nil || a.Budget == nil || a.Budget.LimitTokens <= 0 {
		return
	}
	bq := ComputeBudgetQuota(a.Budget, daily, monthly, total)
	if bq == nil {
		return
	}
	key := QuotaKey(a.Harness, a.ID)
	cool := CooldownUntil(key)
	q, ok := CachedQuota(key)
	if !ok || (q.Limits == nil && q.Credit == nil) {
		q.Kind = QuotaKindBudget
		q.Budget = bq
		sum := SummarizeQuota(q, cool)
		out.Set("quota_summary", sum.Public())
	}
}
