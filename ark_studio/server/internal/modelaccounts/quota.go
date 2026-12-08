// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Remaining quota of Antigravity accounts (providers/antigravity_usage.go):
// `agy -p /usage --output-format json` in the account's gemini dir (the
// server's own ~/.gemini for its setup).  It makes no model call.  The
// answer is kept per account for QuotaTTL; the settings page reads it in
// the background (EnsureQuota) and asks again on demand (RefreshQuota).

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
	"arkstudio/go/internal/providers"
)

// QuotaTTL is how long a quota answer is shown before it is read again.
const QuotaTTL = 10 * time.Minute

const agyUsageTimeout = 45 * time.Second

// Quota is the last quota answer of an account.
type Quota struct {
	Limits *pyjson.Object // the rate-limit shape; nil when none
	Error  string
	At     time.Time
}

var quotaCache = struct {
	sync.Mutex
	m       map[string]Quota
	pending map[string]bool
}{m: map[string]Quota{}, pending: map[string]bool{}}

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
	return nil, shortText(msg)
}

// QuotaKey is the cache key of an account, or of the server's own setup
// of harness (id "" or AccountServer).
func QuotaKey(harness, id string) string { return CooldownKey(harness, id) }

// CachedQuota is the last answer for key (ok false: never read).
func CachedQuota(key string) (Quota, bool) {
	quotaCache.Lock()
	defer quotaCache.Unlock()
	q, ok := quotaCache.m[key]
	return q, ok
}

// RefreshQuota reads the quota of a gemini dir now and keeps it.
func RefreshQuota(key, dir, proxy string, direct bool) Quota {
	out, msg := AgyUsage(dir, proxy, direct)
	q := Quota{At: Now()}
	if len(out) > 0 {
		q.Limits = providers.AntigravityUsage(out, q.At)
	}
	if q.Limits == nil {
		if msg == "" {
			msg = "agy reported no quota."
		}
		q.Error = msg
	}
	quotaCache.Lock()
	quotaCache.m[key] = q
	quotaCache.Unlock()
	if q.Limits != nil {
		noteQuotaWindows(key, q.Limits)
	}
	return q
}

// noteQuotaWindows starts a cooldown when a window is used up.
func noteQuotaWindows(key string, limits *pyjson.Object) {
	var until time.Time
	windows, _ := limits.Value("windows").([]any)
	for _, raw := range windows {
		w, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		if rem, ok := w.Value("remaining_percent").(float64); !ok || rem > 0 {
			continue
		}
		if t, err := time.Parse(time.RFC3339, pyjson.Str(w.Value("resets_at"))); err == nil && t.After(until) {
			until = t
		}
	}
	if !until.IsZero() && until.After(Now()) {
		NoteCooldown(key, until)
	}
}

// EnsureQuota reads the quota in the background when it is older than
// QuotaTTL (one read per key at a time).
func EnsureQuota(key, dir, proxy string, direct bool) {
	quotaCache.Lock()
	q, ok := quotaCache.m[key]
	if (ok && Now().Sub(q.At) < QuotaTTL) || quotaCache.pending[key] {
		quotaCache.Unlock()
		return
	}
	quotaCache.pending[key] = true
	quotaCache.Unlock()
	go func() {
		defer func() {
			quotaCache.Lock()
			delete(quotaCache.pending, key)
			quotaCache.Unlock()
		}()
		RefreshQuota(key, dir, proxy, direct)
	}()
}

// ForgetQuota drops the answer of key.
func ForgetQuota(key string) {
	quotaCache.Lock()
	delete(quotaCache.m, key)
	quotaCache.Unlock()
}

// HasQuota reports an account whose remaining quota ARK can read: an
// Antigravity sign-in (an API key has no account quota).
func HasQuota(a Account) bool {
	return a.Harness == HarnessAntigravity && a.Subscription()
}

// QuotaPublic is the JSON of a quota answer (nil when never read).
func QuotaPublic(q Quota, ok bool) any {
	if !ok {
		return nil
	}
	var limits any
	if q.Limits != nil {
		limits = q.Limits
	}
	return pyjson.NewObject("limits", limits, "error", q.Error, "at", q.At.UTC().Format(time.RFC3339))
}
