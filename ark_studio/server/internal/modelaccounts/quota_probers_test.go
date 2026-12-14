// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func setupQuotaTestEnv(t *testing.T) (string, func(time.Time)) {
	t.Helper()
	tmp := t.TempDir()
	oldRoot := Root
	oldNow := Now
	oldHTTP := QuotaHTTPGet
	oldAgy := AgyUsage
	cur := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	Root = func() string { return filepath.Join(tmp, "model-accounts") }
	Now = func() time.Time { return cur }
	ResetQuotaCache()
	t.Cleanup(func() {
		Root = oldRoot
		Now = oldNow
		QuotaHTTPGet = oldHTTP
		AgyUsage = oldAgy
		ResetQuotaCache()
	})
	return tmp, func(next time.Time) { cur = next }
}

func TestQuotaProberClaudeOAuthAndGracefulDegradation(t *testing.T) {
	tmp, setNow := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")
	acct := Account{ID: "ma_c1a0de01", Label: "Claude Pro", Harness: HarnessClaude, Method: MethodSubscription}
	dir, err := EnsureDir(root, acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	secretToken := "sk-ant-oat01-SUPERSECRETTOKEN123456"
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"),
		[]byte(`{"claudeAiOauth":{"accessToken":"`+secretToken+`","subscriptionType":"max"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotBeta, gotAuth, gotURL string
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		gotURL = raw
		for _, h := range headers {
			if strings.EqualFold(h[0], "anthropic-beta") {
				gotBeta = h[1]
			}
			if strings.EqualFold(h[0], "authorization") {
				gotAuth = h[1]
			}
		}
		return 200, []byte(`{"five_hour":{"utilization":28.0,"resets_at":"2026-12-13T17:00:00Z"},"seven_day":{"utilization":55.0,"resets_at":"2026-12-18T00:00:00Z"}}`), nil
	}

	if !HasQuota(acct) {
		t.Fatal("expected Claude subscription to support active quota refresh")
	}
	q, ok := RefreshAccountQuota(Data{}, acct, root, nil)
	if !ok || q.ProbeState != ProbeStateOK || q.Kind != QuotaKindWindow || q.Source != QuotaSourcePollAPI {
		t.Fatalf("unexpected claude quota: ok=%v %+v", ok, q)
	}
	if gotURL != claudeOAuthUsageURL || gotBeta != "oauth-2025-04-20" || gotAuth != "Bearer "+secretToken {
		t.Fatalf("unexpected request: url=%s beta=%s auth_set=%v", gotURL, gotBeta, gotAuth != "")
	}
	sum := SummarizeQuota(q, time.Time{})
	if sum.Health != QuotaHealthOK || sum.MinRemainingPercent == nil || *sum.MinRemainingPercent != 45.0 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// Advance past debounce and simulate 429 containing leaked secret -> must preserve previous limits and redact secret!
	setNow(Now().Add(time.Minute))
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 429, []byte(`{"error":"rate limited for ` + secretToken + `"}`), nil
	}
	q2, _ := RefreshAccountQuota(Data{}, acct, root, nil)
	if q2.ProbeState != ProbeStateRateLimited || q2.Limits == nil || !q2.Stale {
		t.Fatalf("expected 429 to degrade gracefully keeping previous limits: %+v", q2)
	}
	if strings.Contains(q2.Error, secretToken) {
		t.Fatalf("secret leaked in error: %s", q2.Error)
	}
	// Backoff must be 5m after 1st failure.
	if got := q2.NextAfter.Sub(q2.At); got != 5*time.Minute {
		t.Fatalf("expected 5m backoff on 1st 429, got %v", got)
	}
}

func TestQuotaProberCodexWhamAndRolloutFallback(t *testing.T) {
	tmp, setNow := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")
	acct := Account{ID: "ma_c0de0001", Label: "Codex Team", Harness: HarnessCodex, Method: MethodSubscription}
	dir, err := EnsureDir(root, acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"u@example.com","https://api.openai.com/auth":{"chatgpt_account_id":"acct_999"}}`))
	if err := os.WriteFile(filepath.Join(dir, "auth.json"),
		[]byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"tok_codex_secret","id_token":"h.`+payload+`.s"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Also write a rollout file for fallback verification.
	day := filepath.Join(dir, "sessions", "2026", "12", "13")
	if err := os.MkdirAll(day, 0o700); err != nil {
		t.Fatal(err)
	}
	rolloutLine := `{"timestamp":"2026-12-13T11:30:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":20,"window_minutes":300}}}}`
	if err := os.WriteFile(filepath.Join(day, "rollout-1.jsonl"), []byte(rolloutLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotAcctHdr string
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		for _, h := range headers {
			if strings.EqualFold(h[0], "ChatGPT-Account-Id") {
				gotAcctHdr = h[1]
			}
		}
		return 200, []byte(`{"plan_type":"plus","rate_limit":{"allowed":true,"limit_reached":false,"primary_window":{"used_percent":92,"limit_window_seconds":18000,"reset_after_seconds":1800}}}`), nil
	}
	q, ok := RefreshAccountQuota(Data{}, acct, root, nil)
	if !ok || q.ProbeState != ProbeStateOK || gotAcctHdr != "acct_999" {
		t.Fatalf("unexpected codex wham probe: ok=%v hdr=%q %+v", ok, gotAcctHdr, q)
	}
	sum := SummarizeQuota(q, time.Time{})
	if sum.Health != QuotaHealthLow || sum.ShortLabel != "8%" {
		t.Fatalf("expected low health (8%%), got %+v", sum)
	}

	// Simulate 403 Cloudflare block on a fresh key -> must fall back to rollout-*.jsonl!
	ForgetQuota(QuotaKey(acct.Harness, acct.ID))
	setNow(Now().Add(2 * time.Minute))
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 403, []byte(`<html>Cloudflare</html>`), nil
	}
	q2, _ := RefreshAccountQuota(Data{}, acct, root, nil)
	if q2.ProbeState != ProbeStateAuthError || q2.Limits == nil || q2.Source != QuotaSourceRollout {
		t.Fatalf("expected rollout fallback on 403, got %+v", q2)
	}
}

func TestQuotaProberOpenRouterAndDeepSeekAndAUD04(t *testing.T) {
	tmp, _ := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")

	// OpenRouter: /api/v1/key with null limit falls back to /api/v1/credits.
	orAcct := Account{ID: "ma_or0001", Label: "OpenRouter", Harness: HarnessCodex, Method: MethodAPIKey,
		KeyEnv: "OPENROUTER_KEY", BaseURL: "https://openrouter.ai/api/v1"}
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		switch raw {
		case openRouterKeyURL:
			return 200, []byte(`{"data":{"limit":null,"limit_remaining":null,"usage":12.5,"is_free_tier":false}}`), nil
		case openRouterCredsURL:
			return 200, []byte(`{"data":{"total_credits":50.0,"total_usage":37.6}}`), nil
		}
		return 404, nil, nil
	}
	q, ok := RefreshAccountQuota(Data{}, orAcct, root, func(k string) string {
		if k == "OPENROUTER_KEY" {
			return "sk-or-v1-secretkey"
		}
		return ""
	})
	if !ok || q.Kind != QuotaKindCredit || q.Credit == nil || q.Credit.Remaining == nil || *q.Credit.Remaining != 12.4 {
		t.Fatalf("unexpected openrouter quota: %+v credit=%+v", q, q.Credit)
	}
	sum := SummarizeQuota(q, time.Time{})
	if sum.Health != QuotaHealthWarn || sum.ShortLabel != "$12.40" {
		t.Fatalf("expected warn ($12.40 / 24.8%%), got %+v", sum)
	}

	// DeepSeek official balance.
	dsAcct := Account{ID: "ma_ds0001", Label: "DeepSeek", Harness: HarnessDSH, Method: MethodAPIKey, KeyEnv: "DEEPSEEK_API_KEY"}
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		if raw == deepseekBalanceURL {
			return 200, []byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.50"}]}`), nil
		}
		return 404, nil, nil
	}
	qds, ok := RefreshAccountQuota(Data{}, dsAcct, root, func(k string) string { return "sk-ds-secret" })
	if !ok || qds.Kind != QuotaKindCredit || qds.Credit == nil || qds.Credit.Currency != "CNY" || *qds.Credit.Remaining != 42.5 {
		t.Fatalf("unexpected deepseek quota: %+v", qds)
	}

	// Strict AUD-04: personal account MUST NEVER consult server getenv even if KeyEnv is set!
	envCalled := false
	personalDS := Account{ID: "ma_ds0002", Label: "Personal DS", Harness: HarnessDSH, Method: MethodAPIKey,
		Scope: ScopePersonal, OwnerUserID: "usr_1", KeyEnv: "DEEPSEEK_API_KEY"}
	qp, _ := RefreshAccountQuota(Data{}, personalDS, root, func(k string) string {
		envCalled = true
		return "sk-leaked-server-key"
	})
	if envCalled {
		t.Fatal("AUD-04 violation: personal account consulted server getenv!")
	}
	if qp.ProbeState != ProbeStateAuthError {
		t.Fatalf("expected auth_error for personal account without sealed key, got %+v", qp)
	}
}

func TestQuotaProberCustomRelayChainAnd24hUnsupportedCache(t *testing.T) {
	tmp, setNow := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")
	relay := Account{ID: "ma_rel001", Label: "NewAPI Relay", Harness: HarnessClaude, Method: MethodAPIKey,
		KeyEnv: "RELAY_KEY", BaseURL: "https://relay.example.com/v1"}

	// 1. New-API /api/usage/token succeeds immediately.
	var seen []string
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		seen = append(seen, raw)
		if raw == "https://relay.example.com/api/usage/token" {
			return 200, []byte(`{"code":true,"data":{"total_granted":100.0,"total_used":25.0,"total_available":75.0}}`), nil
		}
		return 404, nil, nil
	}
	q1, ok := RefreshAccountQuota(Data{}, relay, root, func(string) string { return "sk-relay-1" })
	if !ok || q1.Credit == nil || *q1.Credit.Remaining != 75.0 || len(seen) != 1 {
		t.Fatalf("new-api probe failed: %+v seen=%v", q1, seen)
	}

	// 2. One-API fallback when /api/usage/token is 404.
	ForgetQuota(QuotaKey(relay.Harness, relay.ID))
	seen = nil
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		seen = append(seen, raw)
		switch {
		case raw == "https://relay.example.com/v1/dashboard/billing/subscription":
			return 200, []byte(`{"hard_limit_usd":20.0,"access_until":1893456000}`), nil
		case strings.HasPrefix(raw, "https://relay.example.com/v1/dashboard/billing/usage?"):
			return 200, []byte(`{"total_usage":500}`), nil // 500 cents = $5.00
		}
		return 404, nil, nil
	}
	q2, _ := RefreshAccountQuota(Data{}, relay, root, func(string) string { return "sk-relay-1" })
	if q2.ProbeState != ProbeStateOK || q2.Credit == nil || *q2.Credit.Remaining != 15.0 {
		t.Fatalf("one-api probe failed: %+v credit=%+v", q2, q2.Credit)
	}

	// 3. Unsupported relay (all 404) -> cached for 24h; background EnsureAccountQuota does NOT spam!
	ForgetQuota(QuotaKey(relay.Harness, relay.ID))
	var calls int32
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		atomic.AddInt32(&calls, 1)
		return 404, []byte(`not found`), nil
	}
	q3, _ := RefreshAccountQuota(Data{}, relay, root, func(string) string { return "sk-relay-1" })
	if q3.Kind != QuotaKindUnsupported || q3.ProbeState != ProbeStateUnsupported {
		t.Fatalf("expected unsupported verdict, got %+v", q3)
	}
	if got := q3.NextAfter.Sub(q3.At); got != 24*time.Hour {
		t.Fatalf("expected 24h unsupported cache, got %v", got)
	}
	callsAfterFirst := atomic.LoadInt32(&calls)
	setNow(Now().Add(2 * time.Hour))
	EnsureAccountQuota(Data{}, relay, root, func(string) string { return "sk-relay-1" })
	time.Sleep(30 * time.Millisecond)
	if atomic.LoadInt32(&calls) != callsAfterFirst {
		t.Fatalf("unsupported relay was re-probed before 24h expiry! calls=%d vs %d", atomic.LoadInt32(&calls), callsAfterFirst)
	}
}

func TestQuotaPersistenceRedactionSingleflightAndDebounce(t *testing.T) {
	tmp, setNow := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")
	acct := Account{ID: "ma_sf0001", Label: "DS", Harness: HarnessDSH, Method: MethodAPIKey, KeyEnv: "DEEPSEEK_API_KEY"}

	var calls int32
	gate := make(chan struct{})
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		atomic.AddInt32(&calls, 1)
		<-gate
		return 200, []byte(`{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"19.50"}]}`), nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RefreshAccountQuota(Data{}, acct, root, func(string) string { return "sk-super-secret-xyz" })
		}()
	}
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("singleflight failed: expected 1 HTTP call, got %d", calls)
	}

	// Manual refresh within 30s must be debounced.
	setNow(Now().Add(10 * time.Second))
	RefreshAccountQuota(Data{}, acct, root, func(string) string { return "sk-super-secret-xyz" })
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("30s debounce failed: expected still 1 call, got %d", calls)
	}

	// Verify persisted file exists with mode 0600 and zero secret leakage.
	storeFile := filepath.Join(tmp, quotaStoreFilename)
	fi, err := os.Stat(storeFile)
	if err != nil {
		t.Fatalf("expected persisted quota file at %s: %v", storeFile, err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected mode 0600 on quota store, got %o", fi.Mode().Perm())
	}
	raw, _ := os.ReadFile(storeFile)
	if strings.Contains(string(raw), "sk-super-secret-xyz") {
		t.Fatal("secret leaked into persisted quota cache!")
	}

	// Simulate server restart: reset in-memory cache and reload -> entry is marked stale!
	ResetQuotaCache()
	reloaded, ok := CachedQuota(QuotaKey(acct.Harness, acct.ID))
	if !ok || !reloaded.Stale || reloaded.ProbeState != ProbeStateStale || reloaded.Credit == nil || *reloaded.Credit.Remaining != 19.5 {
		t.Fatalf("expected reloaded stale quota after restart, got ok=%v %+v", ok, reloaded)
	}
}

func TestQuotaHTTPBlocksCrossHostRedirectAndStripsAuth(t *testing.T) {
	var leakedAuth string
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakedAuth = r.Header.Get("Authorization")
		w.WriteHeader(200)
	}))
	defer evil.Close()

	// Replace loopback host with 127.0.0.1 vs localhost or different port -> guaranteed different Host!
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
	}))
	defer redir.Close()

	_, _, err := defaultQuotaHTTPGet(redir.URL+"/api/usage/token",
		[][2]string{{"Authorization", "Bearer sk-never-leak"}}, "", true)
	if err == nil {
		t.Fatal("expected cross-host redirect to be blocked")
	}
	if leakedAuth != "" {
		t.Fatalf("Authorization header leaked across redirect: %q", leakedAuth)
	}
}

func TestLocalBudgetCapAndAccountOptionSummary(t *testing.T) {
	setupQuotaTestEnv(t)
	acct := Account{
		ID: "ma_bud001", Label: "Budget Account", Harness: HarnessCodex, Method: MethodAPIKey,
		KeyEnv: "OPENAI_API_KEY", Budget: &Budget{Period: "daily", LimitTokens: 1_000_000, WarnPercent: 20},
	}
	norm, err := Normalize(acct)
	if err != nil || norm.Budget == nil || norm.Budget.Period != BudgetPeriodDaily {
		t.Fatalf("normalize budget failed: %v %+v", err, norm.Budget)
	}
	caps := QuotaCapabilities(norm)
	if caps.CanRefresh || caps.Mode != "budget_only" {
		t.Fatalf("expected budget_only caps, got %+v", caps)
	}
	bq := ComputeBudgetQuota(norm.Budget, 920_000, 2_000_000, 2_000_000)
	if bq == nil || bq.RemainingPercent != 8.0 {
		t.Fatalf("expected 8.0%% remaining, got %+v", bq)
	}
	qo := QuotaPublicFor(norm, Quota{}, false, bq, time.Time{})
	sumObj := qo.Value("summary").(*pyjson.Object)
	if sumObj.Value("health") != QuotaHealthLow || sumObj.Value("short_label") != "8%" {
		t.Fatalf("unexpected budget summary: %s", pyjson.Dumps(qo))
	}

	opt := norm.Option(Login{KeyEnv: "OPENAI_API_KEY", KeySet: true}, false)
	AttachOptionBudget(opt, norm, 920_000, 2_000_000, 2_000_000)
	optSum, ok := opt.Value("quota_summary").(*pyjson.Object)
	if !ok || optSum.Value("health") != QuotaHealthLow || optSum.Value("short_label") != "8%" {
		t.Fatalf("expected quota_summary on Account.Option(): %s", pyjson.Dumps(opt))
	}
}

func TestQuotaHTTPBlocksLinkLocalAndMetadataSSRF(t *testing.T) {
	blocked := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://[fe80::1]/metadata",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
	}
	for _, raw := range blocked {
		if _, _, err := defaultQuotaHTTPGet(raw, nil, "", true); err == nil {
			t.Errorf("defaultQuotaHTTPGet(%q) succeeded, want blocked error", raw)
		}
		if _, _, err := HTTPGet(raw, nil, "", true); err == nil {
			t.Errorf("HTTPGet(%q) succeeded, want blocked error", raw)
		}
	}
}
