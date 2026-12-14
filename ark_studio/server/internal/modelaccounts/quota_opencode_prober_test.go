// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestOpenCodeProberCapabilities(t *testing.T) {
	sub := Account{ID: "ma_oc_sub", Harness: HarnessOpenCode, Method: MethodSubscription}
	host := Account{ID: "ma_oc_host", Harness: HarnessOpenCode, Method: MethodSubscription, Host: true}
	apiOR := Account{
		ID: "ma_oc_or", Harness: HarnessOpenCode, Method: MethodAPIKey,
		KeyKind: "OPENROUTER_API_KEY", BaseURL: "https://openrouter.ai/api/v1",
	}
	apiDS := Account{
		ID: "ma_oc_ds", Harness: HarnessOpenCode, Method: MethodAPIKey,
		KeyKind: "DEEPSEEK_API_KEY",
	}
	apiAnthropic := Account{
		ID: "ma_oc_ant", Harness: HarnessOpenCode, Method: MethodAPIKey,
		KeyKind: "ANTHROPIC_API_KEY",
	}

	p, caps, ok := matchQuotaProber(sub)
	if !ok || p.Name() != "opencode" || !caps.CanRefresh || caps.Mode != "upstream" {
		t.Fatalf("expected openCodeQuotaProber for subscription, got ok=%v p=%v caps=%+v", ok, p, caps)
	}
	p, caps, ok = matchQuotaProber(host)
	if !ok || p.Name() != "opencode" || !caps.CanRefresh || caps.Mode != "upstream" {
		t.Fatalf("expected openCodeQuotaProber for host account, got ok=%v p=%v caps=%+v", ok, p, caps)
	}
	// Must NOT steal OpenCode API-key accounts.
	if p, _, ok := matchQuotaProber(apiOR); !ok || p.Name() != "openrouter" {
		t.Fatalf("expected openrouter prober for OpenCode OpenRouter API key, got ok=%v p=%v", ok, p)
	}
	if p, _, ok := matchQuotaProber(apiDS); !ok || p.Name() != "deepseek" {
		t.Fatalf("expected deepseek prober for OpenCode DeepSeek API key, got ok=%v p=%v", ok, p)
	}
	if p, _, ok := matchQuotaProber(apiAnthropic); ok && p.Name() == "opencode" {
		t.Fatalf("openCodeQuotaProber must not match OpenCode API-key account, got %v", p.Name())
	}
}

func TestOpenCodeProberPathNormalization(t *testing.T) {
	tmp, _ := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")

	// Case 1: Managed AccountDir (<root>/<id>) -> reads <dir>/opencode/auth.json.
	managed := Account{ID: "ma_0c00d101", Label: "OC Managed", Harness: HarnessOpenCode, Method: MethodSubscription}
	dir, err := EnsureDir(root, managed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "opencode"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode", "auth.json"),
		[]byte(`{"deepseek":{"type":"api","key":"sk-ds-managed"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Case 2: HostDir ending in /opencode -> reads <dir>/auth.json directly.
	hostDir := filepath.Join(tmp, "host-home", ".local", "share", "opencode")
	if err := os.MkdirAll(hostDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostDir, "auth.json"),
		[]byte(`{"deepseek":{"type":"api","key":"sk-ds-host"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	hostAcct := Account{
		ID: "ma_0c00a001", Label: "OC Host", Harness: HarnessOpenCode,
		Method: MethodSubscription, Host: true, ConfigDir: hostDir,
	}

	var gotAuth []string
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		for _, h := range headers {
			if strings.EqualFold(h[0], "Authorization") {
				gotAuth = append(gotAuth, h[1])
			}
		}
		if raw == deepseekBalanceURL {
			return 200, []byte(`{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"11.25"}]}`), nil
		}
		return 404, nil, nil
	}

	q1, ok1 := RefreshAccountQuota(Data{}, managed, root, nil)
	if !ok1 || q1.ProbeState != ProbeStateOK || q1.Kind != QuotaKindCredit || q1.Credit == nil || *q1.Credit.Remaining != 11.25 {
		t.Fatalf("managed OpenCode probe failed: ok=%v %+v", ok1, q1)
	}
	q2, ok2 := RefreshAccountQuota(Data{}, hostAcct, root, nil)
	if !ok2 || q2.ProbeState != ProbeStateOK || q2.Kind != QuotaKindCredit || q2.Credit == nil || *q2.Credit.Remaining != 11.25 {
		t.Fatalf("host OpenCode probe failed: ok=%v %+v", ok2, q2)
	}
	if len(gotAuth) != 2 || gotAuth[0] != "Bearer sk-ds-managed" || gotAuth[1] != "Bearer sk-ds-host" {
		t.Fatalf("expected both managed and host auth.json tokens to be sent, got %v", gotAuth)
	}
}

func TestOpenCodeProberDispatchAllProvidersAndPriority(t *testing.T) {
	tmp, _ := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")

	writeAuth := func(id, content string) Account {
		acct := Account{ID: id, Label: id, Harness: HarnessOpenCode, Method: MethodSubscription}
		dir, err := EnsureDir(root, id)
		if err != nil {
			t.Fatal(err)
		}
		ocDir := filepath.Join(dir, "opencode")
		if err := os.MkdirAll(ocDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ocDir, "auth.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return acct
	}

	// 1. OpenRouter (with /credits fallback) + fallthrough past unsupported raw anthropic API key.
	orAcct := writeAuth("ma_0c000101", `{
		"anthropic": {"type": "api", "key": "sk-ant-raw-unsupported"},
		"openrouter": {"type": "api", "key": "sk-or-oc-secret"}
	}`)
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		switch raw {
		case openRouterKeyURL:
			return 200, []byte(`{"data":{"limit":null,"limit_remaining":null,"usage":2.0,"is_free_tier":false}}`), nil
		case openRouterCredsURL:
			return 200, []byte(`{"data":{"total_credits":30.0,"total_usage":10.5}}`), nil
		}
		return 404, nil, nil
	}
	qOR, ok := RefreshAccountQuota(Data{}, orAcct, root, nil)
	if !ok || qOR.ProbeState != ProbeStateOK || qOR.Kind != QuotaKindCredit || qOR.Credit == nil || *qOR.Credit.Remaining != 19.5 {
		t.Fatalf("openrouter dispatch failed: ok=%v %+v credit=%+v", ok, qOR, qOR.Credit)
	}

	// 2. DeepSeek balance.
	dsAcct := writeAuth("ma_0c000102", `{"deepseek":{"type":"api","key":"sk-ds-oc-secret"}}`)
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		if raw == deepseekBalanceURL {
			return 200, []byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"88.40"}]}`), nil
		}
		return 404, nil, nil
	}
	qDS, ok := RefreshAccountQuota(Data{}, dsAcct, root, nil)
	if !ok || qDS.ProbeState != ProbeStateOK || qDS.Kind != QuotaKindCredit || qDS.Credit == nil || qDS.Credit.Currency != "CNY" || *qDS.Credit.Remaining != 88.4 {
		t.Fatalf("deepseek dispatch failed: ok=%v %+v", ok, qDS)
	}

	// 3. Anthropic OAuth wins priority over OpenAI/OpenRouter/DeepSeek and sets plan="opencode/anthropic".
	antAcct := writeAuth("ma_0c000103", `{
		"deepseek": {"type": "api", "key": "sk-ds-lower-priority"},
		"anthropic": {"type": "oauth", "access": "sk-ant-oat01-oc-secret"}
	}`)
	var gotURL, gotBeta string
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		gotURL = raw
		for _, h := range headers {
			if strings.EqualFold(h[0], "anthropic-beta") {
				gotBeta = h[1]
			}
		}
		return 200, []byte(`{"five_hour":{"utilization":35.0,"resets_at":"2026-12-13T17:00:00Z"}}`), nil
	}
	qAnt, ok := RefreshAccountQuota(Data{}, antAcct, root, nil)
	if !ok || qAnt.ProbeState != ProbeStateOK || qAnt.Kind != QuotaKindWindow || qAnt.Limits == nil {
		t.Fatalf("anthropic oauth dispatch failed: ok=%v %+v", ok, qAnt)
	}
	if gotURL != claudeOAuthUsageURL || gotBeta != "oauth-2025-04-20" {
		t.Fatalf("unexpected anthropic request: url=%q beta=%q", gotURL, gotBeta)
	}
	if plan := pyjson.Str(qAnt.Limits.Value("plan")); plan != "opencode/anthropic" {
		t.Fatalf("expected plan=opencode/anthropic, got %q", plan)
	}

	// 4. OpenAI OAuth sends ChatGPT-Account-Id (from accountId or JWT) and sets plan when empty.
	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"acct_jwt_1"}}`))
	oaiAcct := writeAuth("ma_0c000104", `{
		"openai": {"type": "oauth", "access": "hdr.`+jwtPayload+`.sig"}
	}`)
	var gotAcctHdr string
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		gotURL = raw
		for _, h := range headers {
			if strings.EqualFold(h[0], "ChatGPT-Account-Id") {
				gotAcctHdr = h[1]
			}
		}
		return 200, []byte(`{"rate_limit":{"allowed":true,"limit_reached":false,"primary_window":{"used_percent":40,"limit_window_seconds":18000,"reset_after_seconds":3600}}}`), nil
	}
	qOAI, ok := RefreshAccountQuota(Data{}, oaiAcct, root, nil)
	if !ok || qOAI.ProbeState != ProbeStateOK || qOAI.Kind != QuotaKindWindow || qOAI.Limits == nil {
		t.Fatalf("openai oauth dispatch failed: ok=%v %+v", ok, qOAI)
	}
	if gotURL != codexWhamUsageURL || gotAcctHdr != "acct_jwt_1" {
		t.Fatalf("unexpected openai request: url=%q acctHdr=%q", gotURL, gotAcctHdr)
	}
	if plan := pyjson.Str(qOAI.Limits.Value("plan")); plan != "opencode/openai" {
		t.Fatalf("expected fallback plan=opencode/openai, got %q", plan)
	}
}

func TestOpenCodeProberPrivacyGuardrailAndUnsupported(t *testing.T) {
	tmp, _ := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")

	// Account 1: ONLY opencode.db exists with a credential table containing a sentinel secret.
	dbAcct := Account{ID: "ma_0c00db01", Label: "OC DB Only", Harness: HarnessOpenCode, Method: MethodSubscription}
	dir, err := EnsureDir(root, dbAcct.ID)
	if err != nil {
		t.Fatal(err)
	}
	ocDir := filepath.Join(dir, "opencode")
	if err := os.MkdirAll(ocDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinelSecret := "sk-SENTINEL-OPENCODE-DB-SECRET-NEVER-READ"
	dbPath := filepath.Join(ocDir, "opencode.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE credential (
			id TEXT PRIMARY KEY,
			integration_id TEXT,
			label TEXT NOT NULL,
			value TEXT NOT NULL,
			connector_id TEXT,
			method_id TEXT,
			active INTEGER,
			time_created INTEGER NOT NULL,
			time_updated INTEGER NOT NULL
		);
		INSERT INTO credential VALUES ('c1', 'openrouter', 'api_key', '{"type":"api","key":"` + sentinelSecret + `"}', NULL, 'api', 1, 1, 1);
	`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	// Account 2: auth.json with ONLY unsupported providers + raw anthropic/openai API keys.
	unsupAcct := Account{ID: "ma_0c00db02", Label: "OC Unsup", Harness: HarnessOpenCode, Method: MethodSubscription}
	uDir, err := EnsureDir(root, unsupAcct.ID)
	if err != nil {
		t.Fatal(err)
	}
	uOCDir := filepath.Join(uDir, "opencode")
	if err := os.MkdirAll(uOCDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authSecret := "sk-ant-RAW-UNSUPPORTED-SECRET-999"
	if err := os.WriteFile(filepath.Join(uOCDir, "auth.json"), []byte(`{
		"google": {"type": "oauth", "access": "ya29.GOOGLE_SECRET_TOKEN"},
		"groq": {"type": "api", "key": "gsk_GROQ_SECRET"},
		"opencode-zen": {"type": "api", "key": "zen_SECRET"},
		"anthropic": {"type": "api", "key": "`+authSecret+`"},
		"openai": {"type": "api", "key": "sk-proj-RAW_OPENAI_SECRET"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls int32
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		atomic.AddInt32(&calls, 1)
		return 200, nil, nil
	}

	for _, tc := range []struct {
		name string
		acct Account
	}{
		{"db_only", dbAcct},
		{"unsupported_providers", unsupAcct},
	} {
		q, ok := RefreshAccountQuota(Data{}, tc.acct, root, nil)
		if !ok {
			t.Fatalf("%s: expected prober match", tc.name)
		}
		if q.Kind != QuotaKindUnsupported || q.ProbeState != ProbeStateUnsupported {
			t.Fatalf("%s: expected unsupported quota, got %+v", tc.name, q)
		}
		if q.Error == "" {
			t.Fatalf("%s: expected clear non-empty explanation error", tc.name)
		}
		for _, secret := range []string{sentinelSecret, authSecret, "ya29.GOOGLE_SECRET_TOKEN", "gsk_GROQ_SECRET", "sk-proj-RAW_OPENAI_SECRET"} {
			if strings.Contains(q.Error, secret) {
				t.Fatalf("%s: secret leaked in Quota.Error: %q", tc.name, q.Error)
			}
		}
		if got := q.NextAfter.Sub(q.At); got != 24*time.Hour {
			t.Fatalf("%s: expected 24h unsupported cache TTL, got %v", tc.name, got)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("expected 0 outbound HTTP calls for db-only and unsupported providers, got %d", got)
	}
	// Ensure persisted quota store never contains any sentinel secret.
	rawStore, _ := os.ReadFile(filepath.Join(tmp, quotaStoreFilename))
	if strings.Contains(string(rawStore), sentinelSecret) || strings.Contains(string(rawStore), authSecret) {
		t.Fatalf("secret leaked into persisted quota store")
	}
}
