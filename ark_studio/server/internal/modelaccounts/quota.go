// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Unified provider quota cache, singleflight prober orchestration, anti-rate-limit
// backoff, summary computation, and local budget fallback (T-0631 / T-0632 / T-0633).
//
// Policy A:
//   - On-demand cached probing (HTTP API TTL 8m, CLI agy TTL 12m)
//   - Passive real-time stream snapshots (Claude rate_limit_event, Codex token_count)
//   - Manual refresh with 30s debounce + in-flight singleflight + max 4 concurrent probes
//   - 429/5xx exponential backoff (5m -> 15m -> 30m -> 60m)
//   - 404/405 unsupported cached 24h so custom relays are never spammed
//   - Persistent redacted snapshots in <ARK_PRIVATE_DIR>/model-accounts-quota.json (0600)

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/procx"
	"arkstudio/go/internal/providers"
)

// Quota TTLs and anti-rate-limit constants.
const (
	QuotaTTL            = 10 * time.Minute // legacy alias
	QuotaHTTPTTL        = 8 * time.Minute
	QuotaCLITTL         = 12 * time.Minute
	QuotaUnsupportedTTL = 24 * time.Hour
	QuotaManualDebounce = 30 * time.Second

	agyUsageTimeout = 45 * time.Second
)

// Unified quota schema enums.
const (
	QuotaKindWindow      = "window"
	QuotaKindCredit      = "credit"
	QuotaKindBudget      = "budget"
	QuotaKindUnsupported = "unsupported"

	ProbeStateOK          = "ok"
	ProbeStateStale       = "stale"
	ProbeStateRateLimited = "rate_limited"
	ProbeStateAuthError   = "auth_error"
	ProbeStateUnsupported = "unsupported"
	ProbeStateError       = "error"

	QuotaSourcePollCLI     = "poll_cli"
	QuotaSourcePollAPI     = "poll_api"
	QuotaSourceStream      = "stream"
	QuotaSourceRollout     = "rollout"
	QuotaSourceLocalBudget = "local_budget"

	QuotaHealthOK        = "ok"
	QuotaHealthWarn      = "warn"
	QuotaHealthLow       = "low"
	QuotaHealthExhausted = "exhausted"
	QuotaHealthUnknown   = "unknown"
)

var quotaBackoffSchedule = []time.Duration{
	5 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
	60 * time.Minute,
}

// CreditQuota is the remaining balance/credit of an API-key provider or relay.
type CreditQuota struct {
	Currency  string   `json:"currency,omitempty"`
	Remaining *float64 `json:"remaining,omitempty"`
	Total     *float64 `json:"total,omitempty"`
	Used      *float64 `json:"used,omitempty"`
	Unlimited bool     `json:"unlimited,omitempty"`
	ExpiresAt string   `json:"expires_at,omitempty"`
}

// Public returns the JSON representation of CreditQuota.
func (c *CreditQuota) Public() any {
	if c == nil {
		return nil
	}
	out := pyjson.NewObject("currency", c.Currency, "unlimited", c.Unlimited, "expires_at", c.ExpiresAt)
	if c.Remaining != nil {
		out.Set("remaining", *c.Remaining)
	}
	if c.Total != nil {
		out.Set("total", *c.Total)
	}
	if c.Used != nil {
		out.Set("used", *c.Used)
	}
	return out
}

// QuotaCaps describes whether and how an account's quota can be observed.
type QuotaCaps struct {
	CanRefresh bool   `json:"can_refresh"`
	Mode       string `json:"mode"` // "upstream" | "passive" | "budget_only"
}

// Public returns the JSON representation of QuotaCaps.
func (c QuotaCaps) Public() *pyjson.Object {
	mode := c.Mode
	if mode == "" {
		mode = "passive"
	}
	return pyjson.NewObject("can_refresh", c.CanRefresh, "mode", mode)
}

// QuotaSummary is the compact, redacted quota badge exposed on account rows and presets.
type QuotaSummary struct {
	Health              string   `json:"health"`
	ShortLabel          string   `json:"short_label"`
	MinRemainingPercent *float64 `json:"min_remaining_percent,omitempty"`
	// ShowRemaining (T-0740): ARK knows a real remaining value (upstream windows,
	// a credit balance, or a local budget cap). False: clients show no remaining bar.
	ShowRemaining bool `json:"show_remaining"`
}

// Public returns the JSON representation of QuotaSummary.
func (s QuotaSummary) Public() *pyjson.Object {
	health := s.Health
	if health == "" {
		health = QuotaHealthUnknown
	}
	out := pyjson.NewObject("health", health, "short_label", s.ShortLabel, "show_remaining", s.ShowRemaining)
	if s.MinRemainingPercent != nil {
		out.Set("min_remaining_percent", *s.MinRemainingPercent)
	}
	return out
}

// Quota is the last quota answer of an account (active poll, passive stream, or local budget).
type Quota struct {
	Kind       string
	Limits     *pyjson.Object // backward-compatible rate-limit shape; nil when none
	Credit     *CreditQuota
	Budget     *BudgetQuota
	ProbeState string
	Error      string
	At         time.Time
	Source     string // "poll_cli" | "poll_api" | "stream" | "rollout" | "local_budget"
	NextAfter  time.Time
	Failures   int
	Stale      bool
}

type quotaFlight struct {
	done chan struct{}
	res  Quota
}

var quotaProbeSem = make(chan struct{}, 4)

var quotaCache = struct {
	sync.Mutex
	m          map[string]Quota
	inflight   map[string]*quotaFlight
	loadedPath string
}{
	m:        map[string]Quota{},
	inflight: map[string]*quotaFlight{},
}

// ResetQuotaCache clears in-memory quota state (for tests).
func ResetQuotaCache() {
	quotaCache.Lock()
	quotaCache.m = map[string]Quota{}
	quotaCache.inflight = map[string]*quotaFlight{}
	quotaCache.loadedPath = ""
	quotaCache.Unlock()
}

// AgyUsage runs `agy -p /usage` with the gemini dir (""= the server's own)
// and the proxy (tests replace it).
var AgyUsage = func(dir, proxy string, direct bool) ([]byte, string) {
	program := providers.ResolveProgram("agy")
	if program == "" {
		return nil, "agy is not installed on the server."
	}
	ctx, cancel := context.WithTimeout(context.Background(), agyUsageTimeout)
	defer cancel()
	args := append([]string(nil), providers.AntigravityUsageArgs...)
	if dir != "" {
		args = append(args, "--gemini_dir="+filepath.Clean(dir))
	}
	cmd := exec.CommandContext(ctx, program, args...)
	procx.HideWindow(cmd)
	tmp, err := os.MkdirTemp("", "ark-agy-usage-")
	if err == nil {
		defer os.RemoveAll(tmp)
		cmd.Dir = tmp
	}
	unset, extra := proxyEnv(proxy, direct)
	drop := map[string]bool{"GEMINI_API_KEY": true, "GOOGLE_API_KEY": true}
	for _, k := range unset {
		drop[k] = true
	}
	for _, kv := range extra {
		drop[kv[0]] = true
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			env = append(env, kv)
		}
	}
	for _, kv := range extra {
		env = append(env, kv[0]+"="+kv[1])
	}
	cmd.Env = append(env, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if stdout.Len() > 0 && bytes.Contains(stdout.Bytes(), []byte(`"groups"`)) {
		return stdout.Bytes(), ""
	}
	msg := strings.TrimSpace(stderr.String())
	if msg == "" {
		msg = strings.TrimSpace(stdout.String())
	}
	if runErr != nil && msg == "" {
		msg = runErr.Error()
	}
	if msg == "" {
		msg = "agy reported no quota."
	}
	return nil, sanitizeQuotaError(msg)
}

// QuotaKey is the cache key of an account, or of the server's own setup
// of harness (id "" or AccountServer).
func QuotaKey(harness, id string) string { return CooldownKey(harness, id) }

// QuotaCapabilities reports whether and how ARK can monitor an account's quota.
func QuotaCapabilities(a Account) QuotaCaps {
	if _, caps, ok := matchQuotaProber(a); ok {
		return caps
	}
	if a.Budget != nil && a.Budget.LimitTokens > 0 {
		return QuotaCaps{CanRefresh: false, Mode: "budget_only"}
	}
	return QuotaCaps{CanRefresh: false, Mode: "passive"}
}

// HasQuota reports whether ARK can actively refresh the remaining quota of a.
func HasQuota(a Account) bool {
	return QuotaCapabilities(a).CanRefresh
}

// CachedQuota is the last answer for key (ok false: never read).
func CachedQuota(key string) (Quota, bool) {
	quotaCache.Lock()
	defer quotaCache.Unlock()
	loadPersistedQuotasLocked()
	q, ok := quotaCache.m[key]
	return q, ok
}

// RefreshQuota reads the Antigravity quota of a gemini dir now and keeps it.
// Retained for backward compatibility with direct Antigravity callers/tests.
func RefreshQuota(key, dir, proxy string, direct bool) Quota {
	a := Account{
		ID:        key,
		Harness:   HarnessAntigravity,
		Method:    MethodSubscription,
		ConfigDir: dir,
	}
	if dir == "" {
		a.Host = true
	}
	return runQuotaProbe(agyQuotaProber{}, QuotaProbeInput{
		Acct:   a,
		Key:    key,
		Proxy:  proxy,
		Direct: direct,
	}, true)
}

// RefreshAccountQuota probes an account's upstream quota with singleflight,
// concurrency cap (max 4), 30s manual debounce, backoff, and AUD-04 enforcement.
func RefreshAccountQuota(d Data, a Account, root string, getenv func(string) string) (Quota, bool) {
	prober, _, ok := matchQuotaProber(a)
	if !ok {
		return Quota{}, false
	}
	// AUD-04 defense in depth: personal accounts NEVER consult server env vars.
	if a.EffectiveScope() == ScopePersonal {
		getenv = func(string) string { return "" }
	}
	key := QuotaKey(a.Harness, a.ID)
	dropForeignQuota(a, key)
	q := runQuotaProbe(prober, QuotaProbeInput{
		Data:   d,
		Acct:   a,
		Key:    key,
		Root:   root,
		Proxy:  EffectiveProxy(d, a),
		Direct: a.Proxy == ProxyDirect,
		Getenv: getenv,
	}, true)
	return q, true
}

// EnsureAccountQuota triggers a non-blocking background probe when an account's
// cached quota is missing, stale, or past TTL and not in backoff / unsupported cache.
func EnsureAccountQuota(d Data, a Account, root string, getenv func(string) string) {
	prober, _, ok := matchQuotaProber(a)
	if !ok {
		return
	}
	if a.EffectiveScope() == ScopePersonal {
		getenv = func(string) string { return "" }
	}
	key := QuotaKey(a.Harness, a.ID)
	dropForeignQuota(a, key)
	now := Now()
	quotaCache.Lock()
	loadPersistedQuotasLocked()
	prev, had := quotaCache.m[key]
	if _, busy := quotaCache.inflight[key]; busy {
		quotaCache.Unlock()
		return
	}
	if had {
		if !prev.NextAfter.IsZero() && now.Before(prev.NextAfter) {
			quotaCache.Unlock()
			return
		}
		if !prev.Stale && !prev.At.IsZero() && now.Sub(prev.At) < prober.TTL() {
			quotaCache.Unlock()
			return
		}
	}
	quotaCache.Unlock()

	go runQuotaProbe(prober, QuotaProbeInput{
		Data:   d,
		Acct:   a,
		Key:    key,
		Root:   root,
		Proxy:  EffectiveProxy(d, a),
		Direct: a.Proxy == ProxyDirect,
		Getenv: getenv,
	}, false)
}

// EnsureQuota reads Antigravity quota in the background when older than TTL.
func EnsureQuota(key, dir, proxy string, direct bool) {
	a := Account{
		ID:        key,
		Harness:   HarnessAntigravity,
		Method:    MethodSubscription,
		ConfigDir: dir,
	}
	if dir == "" {
		a.Host = true
	}
	now := Now()
	quotaCache.Lock()
	loadPersistedQuotasLocked()
	prev, had := quotaCache.m[key]
	if _, busy := quotaCache.inflight[key]; busy {
		quotaCache.Unlock()
		return
	}
	if had && !prev.Stale && now.Sub(prev.At) < QuotaCLITTL {
		quotaCache.Unlock()
		return
	}
	quotaCache.Unlock()
	go runQuotaProbe(agyQuotaProber{}, QuotaProbeInput{
		Acct:   a,
		Key:    key,
		Proxy:  proxy,
		Direct: direct,
	}, false)
}

func runQuotaProbe(prober QuotaProber, in QuotaProbeInput, manual bool) Quota {
	now := Now()
	quotaCache.Lock()
	loadPersistedQuotasLocked()
	prev, had := quotaCache.m[in.Key]
	// Manual refresh debounce (30s): avoid upstream spam while allowing immediate refresh of stale/disk entries.
	if manual && had && !prev.Stale && !prev.At.IsZero() && now.Sub(prev.At) < QuotaManualDebounce &&
		prev.ProbeState == ProbeStateOK {
		quotaCache.Unlock()
		return prev
	}
	if !manual && had {
		if !prev.NextAfter.IsZero() && now.Before(prev.NextAfter) {
			quotaCache.Unlock()
			return prev
		}
		if !prev.Stale && !prev.At.IsZero() && now.Sub(prev.At) < prober.TTL() {
			quotaCache.Unlock()
			return prev
		}
	}
	if f, busy := quotaCache.inflight[in.Key]; busy {
		quotaCache.Unlock()
		<-f.done
		return f.res
	}
	flight := &quotaFlight{done: make(chan struct{})}
	quotaCache.inflight[in.Key] = flight
	in.Prev = prev
	in.HasPrv = had
	quotaCache.Unlock()

	completed := false
	defer func() {
		if !completed {
			quotaCache.Lock()
			if quotaCache.inflight[in.Key] == flight {
				delete(quotaCache.inflight, in.Key)
			}
			quotaCache.Unlock()
			close(flight.done)
		}
	}()

	res := func() Quota {
		quotaProbeSem <- struct{}{}
		defer func() { <-quotaProbeSem }()
		return prober.Probe(in)
	}()

	resAt := res.At
	if resAt.IsZero() {
		resAt = Now()
		res.At = resAt
	}
	switch res.ProbeState {
	case ProbeStateOK:
		res.Failures = 0
		res.NextAfter = resAt.Add(prober.TTL())
		res.Stale = false
	case ProbeStateUnsupported:
		res.Kind = QuotaKindUnsupported
		res.Failures = 0
		res.NextAfter = resAt.Add(QuotaUnsupportedTTL)
		res.Stale = false
	case ProbeStateRateLimited, ProbeStateError:
		failures := 1
		if had {
			failures = prev.Failures + 1
		}
		res.Failures = failures
		idx := failures - 1
		if idx >= len(quotaBackoffSchedule) {
			idx = len(quotaBackoffSchedule) - 1
		}
		res.NextAfter = resAt.Add(quotaBackoffSchedule[idx])
	case ProbeStateAuthError:
		res.Failures = 1
		res.NextAfter = resAt.Add(quotaBackoffSchedule[0])
	}

	quotaCache.Lock()
	quotaCache.m[in.Key] = res
	flight.res = res
	delete(quotaCache.inflight, in.Key)
	path, raw := snapshotPersistedQuotasLocked()
	quotaCache.Unlock()
	completed = true
	close(flight.done)

	writePersistedQuotas(path, raw)
	if res.Limits != nil {
		noteQuotaWindows(in.Key, res.Limits)
	}
	return res
}

// noteQuotaWindows starts an account-wide cooldown only when every independent
// model group is exhausted (remaining <= 0 or used >= 100; or status ==
// "rejected" on a single-group account). When at least one model group still
// has remaining quota, any stale cooldown is cleared so healthy groups stay
// usable (T-0651).
func noteQuotaWindows(key string, limits *pyjson.Object) {
	rejected := strings.EqualFold(pyjson.Str(limits.Value("status")), "rejected")
	windows, _ := limits.Value("windows").([]any)
	type groupState struct {
		exhausted            bool
		latestExhaustedReset time.Time
		latestReset          time.Time
	}
	groups := map[string]*groupState{}
	for _, raw := range windows {
		w, ok := raw.(*pyjson.Object)
		if !ok || w == nil {
			continue
		}
		g := strings.TrimSpace(pyjson.Str(w.Value("group")))
		st := groups[g]
		if st == nil {
			st = &groupState{}
			groups[g] = st
		}
		winExhausted := false
		if rem, ok := w.Value("remaining_percent").(float64); ok && rem <= 0 {
			winExhausted = true
		}
		if used, ok := w.Value("used_percent").(float64); ok && used >= 100 {
			winExhausted = true
		}
		var resetAt time.Time
		if rawReset := strings.TrimSpace(pyjson.Str(w.Value("resets_at"))); rawReset != "" {
			if t, err := time.Parse(time.RFC3339Nano, rawReset); err == nil {
				resetAt = t
			}
		}
		if !resetAt.IsZero() && resetAt.After(st.latestReset) {
			st.latestReset = resetAt
		}
		if winExhausted {
			st.exhausted = true
			if !resetAt.IsZero() && resetAt.After(st.latestExhaustedReset) {
				st.latestExhaustedReset = resetAt
			}
		}
	}
	if len(groups) == 0 {
		return
	}
	var until time.Time
	accountExhausted := false
	if len(groups) > 1 {
		allExhausted := true
		for _, st := range groups {
			if !st.exhausted {
				allExhausted = false
				break
			}
			t := st.latestExhaustedReset
			if !t.IsZero() && (until.IsZero() || t.Before(until)) {
				until = t
			}
		}
		accountExhausted = allExhausted
	} else {
		for _, st := range groups {
			if st.exhausted || rejected {
				accountExhausted = true
				until = st.latestExhaustedReset
				if until.IsZero() && rejected {
					until = st.latestReset
				}
			}
		}
	}
	if !accountExhausted {
		NoteCooldown(key, time.Time{})
		return
	}
	if !until.IsZero() && until.After(Now()) {
		NoteCooldown(key, until)
	}
}

// ForgetQuota drops the answer of key from memory and persistent cache.
func ForgetQuota(key string) {
	quotaCache.Lock()
	loadPersistedQuotasLocked()
	delete(quotaCache.m, key)
	path, raw := snapshotPersistedQuotasLocked()
	quotaCache.Unlock()
	writePersistedQuotas(path, raw)
}

// RecordStreamQuota passively caches a rate-limit snapshot observed on a live
// Claude/Codex session stream without making any extra probe request, merging
// multiple windows of the same provider (e.g., Claude five_hour + seven_day)
// and immediately noting cooldowns when a window hits 0% remaining or rejected status.
func RecordStreamQuota(key string, limits *pyjson.Object, source string) bool {
	if key == "" || limits == nil {
		return false
	}
	if source == "" {
		source = QuotaSourceStream
	}
	obsAt := Now()
	if rawAt := pyjson.Str(limits.Value("at")); rawAt != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, rawAt); err == nil {
			obsAt = parsed
		}
	}
	copied := limits.Copy()
	copied.Set("live_stream", source == QuotaSourceStream)
	copied.Set("delivery", source)

	quotaCache.Lock()
	loadPersistedQuotasLocked()
	prev, had := quotaCache.m[key]
	if had && prev.Limits != nil && prev.At.After(obsAt) {
		quotaCache.Unlock()
		return false
	}
	merged := copied
	if had && prev.Limits != nil {
		merged = providers.MergeRateLimits(prev.Limits, copied)
		merged.Set("live_stream", source == QuotaSourceStream)
		merged.Set("delivery", source)
	}
	quotaCache.m[key] = Quota{
		Kind:       QuotaKindWindow,
		Limits:     merged,
		ProbeState: ProbeStateOK,
		At:         obsAt,
		Source:     source,
	}
	path, raw := snapshotPersistedQuotasLocked()
	quotaCache.Unlock()

	writePersistedQuotas(path, raw)
	noteQuotaWindows(key, merged)
	return true
}

// NewestQuotaLimits merges an existing disk/log rate_limits snapshot with any
// fresher passively-observed live stream or active probe snapshot cached for key.
func NewestQuotaLimits(existing *pyjson.Object, key string) *pyjson.Object {
	q, ok := CachedQuota(key)
	if !ok || q.Limits == nil {
		return existing
	}
	if existing == nil {
		return q.Limits
	}
	return providers.MergeRateLimits(existing, q.Limits)
}
