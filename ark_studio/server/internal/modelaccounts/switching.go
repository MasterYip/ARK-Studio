// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Switching between accounts (D-0064).  When a session's account runs out
// of usage (QuotaExhausted), what happens next is a policy per harness,
// with a server-wide default:
//
//	ask     the session shows the other accounts it can continue with (a
//	        fork with that account); nothing changes by itself.  The default.
//	auto    the session continues by itself with the next account of the
//	        ordered list: only accounts the session's owner may use, that
//	        are ready, and not cooling down after their own usage limit.
//	never   no switch and no offer.
//
// NewSessions picks the account of a new session when neither the launch,
// the project nor the server names one: "" (the server's own setup),
// round_robin (the next one in the order each time) or least_used (the
// one with the fewest tokens used).
//
// The order lists account ids and AccountServer (the server's own setup);
// candidates it does not name follow in the order they were added.
// Exclude takes candidates out.
//
// Cooldowns: an account (or the server's own setup, CooldownKey) that hit
// its limit is skipped until the reset time its error names
// (QuotaResetAt), else for DefaultCooldown.  They are kept in memory.

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Switch modes.
const (
	SwitchAsk   = "ask"
	SwitchAuto  = "auto"
	SwitchNever = "never"

	PickRoundRobin = "round_robin"
	PickLeastUsed  = "least_used"

	// DefaultLowQuotaThreshold and MaxLowQuotaThreshold bound optional low-quota
	// avoidance (percentage remaining below which an account is skipped when a
	// healthier usable candidate exists).
	DefaultLowQuotaThreshold = 10
	MaxLowQuotaThreshold     = 50
)

// SwitchPolicy is the switching setting of one harness (or the server-wide
// default: Order and Exclude are per harness only).
type SwitchPolicy struct {
	Mode              string   `json:"mode,omitempty"`
	Order             []string `json:"order,omitempty"`
	Exclude           []string `json:"exclude,omitempty"`
	NewSessions       string   `json:"new_sessions,omitempty"`
	AvoidLowQuota     bool     `json:"avoid_low_quota,omitempty"`
	LowQuotaThreshold int      `json:"low_quota_threshold,omitempty"`
}

// EffectiveLowQuotaThreshold returns the effective low-quota percentage
// threshold for p: DefaultLowQuotaThreshold when unset (<= 0), clamped to
// [1, MaxLowQuotaThreshold].
func EffectiveLowQuotaThreshold(p SwitchPolicy) int {
	if p.LowQuotaThreshold <= 0 {
		return DefaultLowQuotaThreshold
	}
	if p.LowQuotaThreshold > MaxLowQuotaThreshold {
		return MaxLowQuotaThreshold
	}
	return p.LowQuotaThreshold
}

// DefaultCooldown is how long an account that hit its limit is skipped
// when the error names no reset time.
const DefaultCooldown = time.Hour

// maxCooldown bounds a reset time read from an error.
const maxCooldown = 8 * 24 * time.Hour

func validMode(m string) bool {
	return m == "" || m == SwitchAsk || m == SwitchAuto || m == SwitchNever
}

func validPick(p string) bool {
	return p == "" || p == PickRoundRobin || p == PickLeastUsed
}

// CheckSwitchPolicy validates and cleans a policy (Order and Exclude keep
// ids of the form ma_… and AccountServer, once each).
func CheckSwitchPolicy(p SwitchPolicy) (SwitchPolicy, error) {
	p.Mode = strings.ToLower(strings.TrimSpace(p.Mode))
	p.NewSessions = strings.ToLower(strings.TrimSpace(p.NewSessions))
	if !validMode(p.Mode) {
		return p, errf(400, "MODEL_ACCOUNT_SWITCH", "Choose ask, auto or never.")
	}
	if !validPick(p.NewSessions) {
		return p, errf(400, "MODEL_ACCOUNT_SWITCH", "Choose round_robin, least_used or nothing for new sessions.")
	}
	if p.LowQuotaThreshold < 0 || p.LowQuotaThreshold > MaxLowQuotaThreshold {
		return p, errf(400, "MODEL_ACCOUNT_SWITCH", "Low-quota threshold must be between 0 and 50.")
	}
	if !p.AvoidLowQuota && p.LowQuotaThreshold == 0 {
		p.LowQuotaThreshold = 0
	}
	clean := func(in []string) []string {
		seen := map[string]bool{}
		var out []string
		for _, id := range in {
			id = strings.TrimSpace(id)
			if (id != AccountServer && !ValidID(id)) || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
			if len(out) > MaxAccounts {
				break
			}
		}
		return out
	}
	p.Order, p.Exclude = clean(p.Order), clean(p.Exclude)
	return p, nil
}

// SwitchFor is the policy of harness: its own values, the server-wide
// default for what it leaves open, SwitchAsk when neither says.
func (d Data) SwitchFor(harness string) SwitchPolicy {
	own, hasOwn := d.Switching[harness]
	out := own
	if out.Mode == "" {
		out.Mode = d.SwitchDefault.Mode
	}
	if out.Mode == "" {
		out.Mode = SwitchAsk
	}
	if out.NewSessions == "" {
		out.NewSessions = d.SwitchDefault.NewSessions
	}
	if !hasOwn || (!own.AvoidLowQuota && own.LowQuotaThreshold == 0) {
		out.AvoidLowQuota = d.SwitchDefault.AvoidLowQuota
	}
	if out.LowQuotaThreshold <= 0 {
		out.LowQuotaThreshold = d.SwitchDefault.LowQuotaThreshold
	}
	return out
}

// IsLowQuota reports whether the cached quota or active cooldown of
// (harness, id) indicates it is exhausted or below threshold percent remaining.
// Accounts with no quota data (QuotaHealthUnknown and no cooldown) are never
// treated as low-quota so unprobed accounts are not starved.
func IsLowQuota(harness, id string, threshold int) bool {
	if threshold <= 0 {
		threshold = DefaultLowQuotaThreshold
	}
	if threshold > MaxLowQuotaThreshold {
		threshold = MaxLowQuotaThreshold
	}
	key := QuotaKey(harness, id)
	q, ok := CachedQuota(key)
	cool := CooldownUntil(key)
	if !ok && cool.IsZero() {
		return false
	}
	sum := SummarizeQuota(q, cool)
	if sum.Health == QuotaHealthExhausted {
		return true
	}
	if sum.MinRemainingPercent != nil && *sum.MinRemainingPercent < float64(threshold) {
		return true
	}
	if sum.Health == QuotaHealthLow && sum.MinRemainingPercent == nil {
		return true
	}
	return false
}

// PreferHealthyCandidates wraps usable so candidates with healthy quota are
// preferred when avoidLow is enabled. If every usable candidate is low-quota,
// it returns usable directly so launches and failovers degrade gracefully.
func PreferHealthyCandidates(harness string, candidates []string, usable func(string) bool, avoidLow bool, threshold int) func(string) bool {
	if !avoidLow || usable == nil {
		return usable
	}
	effThreshold := threshold
	if effThreshold <= 0 {
		effThreshold = DefaultLowQuotaThreshold
	}
	if effThreshold > MaxLowQuotaThreshold {
		effThreshold = MaxLowQuotaThreshold
	}
	hasHealthy := false
	for _, id := range candidates {
		if usable(id) && !IsLowQuota(harness, id, effThreshold) {
			hasHealthy = true
			break
		}
	}
	if !hasHealthy {
		return usable
	}
	return func(id string) bool {
		return usable(id) && !IsLowQuota(harness, id, effThreshold)
	}
}

// Candidates are the ids a harness may switch to or pick from, in the
// policy's order: the harness's accounts (and AccountServer for a harness
// without a sign-in), without the excluded ones.
func (d Data) Candidates(harness string) []string {
	p := d.SwitchFor(harness)
	excluded := map[string]bool{}
	for _, id := range p.Exclude {
		excluded[id] = true
	}
	var all []string
	if !HostHarness(harness) { // a sign-in harness has its host entry instead
		all = append(all, AccountServer)
	}
	for _, a := range d.Accounts {
		if a.Harness == harness {
			all = append(all, a.ID)
		}
	}
	known := map[string]bool{}
	for _, id := range all {
		known[id] = true
	}
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if known[id] && !seen[id] && !excluded[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range p.Order {
		add(id)
	}
	for _, id := range all {
		add(id)
	}
	return out
}

// NextAfter is the first candidate after current (wrapping around) that
// usable accepts and that is not in tried; "" when none.
func NextAfter(candidates []string, current string, tried []string, usable func(id string) bool) string {
	if current == "" {
		current = AccountServer
	}
	skip := map[string]bool{current: true}
	for _, id := range tried {
		if id == "" {
			id = AccountServer
		}
		skip[id] = true
	}
	start := 0
	for i, id := range candidates {
		if id == current {
			start = i + 1
			break
		}
	}
	for i := 0; i < len(candidates); i++ {
		id := candidates[(start+i)%len(candidates)]
		if !skip[id] && (usable == nil || usable(id)) {
			return id
		}
	}
	return ""
}

// ---------------------------------------------------------------- round robin

var roundRobin = struct {
	sync.Mutex
	last map[string]string
}{last: map[string]string{}}

// PickRoundRobinOf is the candidate after the one picked last for harness
// (usable ones only), and remembers it.
func PickRoundRobinOf(harness string, candidates []string, usable func(id string) bool) string {
	roundRobin.Lock()
	defer roundRobin.Unlock()
	last := roundRobin.last[harness]
	start := 0
	for i, id := range candidates {
		if id == last {
			start = i + 1
			break
		}
	}
	for i := 0; i < len(candidates); i++ {
		id := candidates[(start+i)%len(candidates)]
		if usable == nil || usable(id) {
			roundRobin.last[harness] = id
			return id
		}
	}
	return ""
}

// PickLeastUsedOf is the usable candidate with the fewest tokens used
// (used(id)); ties go to the earlier one.
func PickLeastUsedOf(candidates []string, usable func(id string) bool, used func(id string) int64) string {
	best, bestN := "", int64(-1)
	for _, id := range candidates {
		if usable != nil && !usable(id) {
			continue
		}
		n := used(id)
		if bestN < 0 || n < bestN {
			best, bestN = id, n
		}
	}
	return best
}

// ---------------------------------------------------------------- cooldowns

var cooldowns = struct {
	sync.Mutex
	until map[string]time.Time
}{until: map[string]time.Time{}}

// CooldownKey is the cooldown key of an account id, or of the server's own
// setup of harness ("" or AccountServer).
func CooldownKey(harness, id string) string {
	if id == "" || id == AccountServer {
		return "server:" + harness
	}
	return id
}

// NoteCooldown keeps key out of switching until `until`.
func NoteCooldown(key string, until time.Time) {
	cooldowns.Lock()
	defer cooldowns.Unlock()
	if until.IsZero() {
		delete(cooldowns.until, key)
		return
	}
	cooldowns.until[key] = until.UTC()
}

// CooldownUntil is when key may be used again (zero: now).
func CooldownUntil(key string) time.Time {
	cooldowns.Lock()
	defer cooldowns.Unlock()
	until, ok := cooldowns.until[key]
	if !ok {
		return time.Time{}
	}
	if !until.After(Now()) {
		delete(cooldowns.until, key)
		return time.Time{}
	}
	return until
}

// CoolingDown reports a key that is still cooling down.
func CoolingDown(key string) bool { return !CooldownUntil(key).IsZero() }

var (
	resetEpochRe = regexp.MustCompile(`(?i)(?:limit reached|resets?(?: at)?|reset_?at|resetsAt)\D{0,4}(\d{10,13})\b`)
	resetISORe   = regexp.MustCompile(`(?i)(?:reset|again|until)\D{0,20}(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)`)
	resetInRe    = regexp.MustCompile(`(?i)(?:try again|retry|resets?|available again|reset)\s+in\s+((?:\d+(?:\.\d+)?\s*(?:days?|d|hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b[\s,and]*)+)`)
	retryAfterRe = regexp.MustCompile(`(?i)retry[- ]after(?:-ms)?["':\s]+(\d+)`)
	durPartRe    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(days?|d|hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b`)
)

// QuotaResetAt reads when a usage limit resets from an error text: a Unix
// time ("Claude AI usage limit reached|1767225600"), an ISO time
// ("resets at 2026-12-02T06:00:00Z"), a duration ("try again in 2 days 3
// hours", "retry after 120").  ok is false when it names none.
func QuotaResetAt(text string, now time.Time) (time.Time, bool) {
	clamp := func(t time.Time) (time.Time, bool) {
		if !t.After(now) || t.Sub(now) > maxCooldown {
			return time.Time{}, false
		}
		return t.UTC(), true
	}
	if m := resetEpochRe.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		if n > 1e12 {
			n /= 1000
		}
		if t, ok := clamp(time.Unix(n, 0)); ok {
			return t, true
		}
	}
	if m := resetISORe.FindStringSubmatch(text); m != nil {
		raw := strings.Replace(m[1], " ", "T", 1)
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05", "2006-01-02T15:04"} {
			if t, err := time.Parse(layout, raw); err == nil {
				if t2, ok := clamp(t); ok {
					return t2, true
				}
				break
			}
		}
	}
	if m := resetInRe.FindStringSubmatch(text); m != nil {
		var total time.Duration
		for _, part := range durPartRe.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.ParseFloat(part[1], 64)
			unit := strings.ToLower(part[2])
			switch {
			case strings.HasPrefix(unit, "d"):
				total += time.Duration(n * float64(24*time.Hour))
			case strings.HasPrefix(unit, "h"):
				total += time.Duration(n * float64(time.Hour))
			case strings.HasPrefix(unit, "m"):
				total += time.Duration(n * float64(time.Minute))
			default:
				total += time.Duration(n * float64(time.Second))
			}
		}
		if t, ok := clamp(now.Add(total)); ok {
			return t, true
		}
	}
	if m := retryAfterRe.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		d := time.Duration(n) * time.Second
		if strings.Contains(strings.ToLower(m[0]), "-ms") {
			d = time.Duration(n) * time.Millisecond
		}
		if t, ok := clamp(now.Add(d)); ok {
			return t, true
		}
	}
	return time.Time{}, false
}

// NoteQuotaError starts the cooldown of key after an error text that says
// it ran out of usage; returns until (zero when the text says nothing of
// the kind).
func NoteQuotaError(key, text string) time.Time {
	if !QuotaExhausted(text) {
		return time.Time{}
	}
	now := Now()
	until, ok := QuotaResetAt(text, now)
	if !ok {
		until = now.Add(DefaultCooldown)
	}
	NoteCooldown(key, until)
	return until
}

// ServerLaunch is the launch of the server's own setup of harness: only
// its proxy (ServerProxies); nil when it has none of its own.
func ServerLaunch(d Data, harness string) *Launch {
	proxy := d.ServerProxies[harness]
	if proxy == "" {
		return nil
	}
	direct := proxy == ProxyDirect
	if direct {
		proxy = ""
	}
	unset, env := proxyEnv(proxy, direct)
	return &Launch{Label: "server", Unset: unset, Env: env, Proxy: proxy}
}

// ServerProxy is the proxy of the server's own setup's sessions ("" = the
// server's environment).
func ServerProxy(d Data, harness string) string { return d.ServerProxies[harness] }
