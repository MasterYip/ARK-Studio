// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestParseRateLimitHeadersAnthropicAndOpenAI(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	// 1. Anthropic headers (RFC3339 + unix reset).
	ah := http.Header{}
	ah.Set("anthropic-ratelimit-requests-limit", "100")
	ah.Set("anthropic-ratelimit-requests-remaining", "25")
	ah.Set("anthropic-ratelimit-requests-reset", "2026-12-14T12:05:00Z")
	ah.Set("anthropic-ratelimit-tokens-limit", "200000")
	ah.Set("anthropic-ratelimit-tokens-remaining", "20000")
	ah.Set("anthropic-ratelimit-tokens-reset", "1797250200")
	ah.Set("anthropic-ratelimit-input-tokens-limit", "100000")
	ah.Set("anthropic-ratelimit-input-tokens-remaining", "50000")
	ah.Set("anthropic-ratelimit-output-tokens-limit", "40000")
	ah.Set("anthropic-ratelimit-output-tokens-remaining", "30000")
	ah.Set("Retry-After", "45")

	limits, retryAfter := ParseRateLimitHeaders(ah, now)
	if limits == nil {
		t.Fatal("expected parsed Anthropic limits")
	}
	if !retryAfter.Equal(now.Add(45 * time.Second)) {
		t.Fatalf("expected retryAfter=+45s, got %v", retryAfter)
	}
	if pyjson.Str(limits.Value("status")) != "allowed_warning" {
		t.Fatalf("expected status=allowed_warning (90%% tokens used), got %q", pyjson.Str(limits.Value("status")))
	}
	wins, _ := limits.Value("windows").([]any)
	if len(wins) != 4 {
		t.Fatalf("expected 4 Anthropic windows, got %d: %s", len(wins), pyjson.Dumps(limits))
	}
	reqWin := wins[0].(*pyjson.Object)
	if reqWin.Value("name") != "requests" || reqWin.Value("used_percent") != 75.0 || reqWin.Value("resets_at") != "2026-12-14T12:05:00Z" {
		t.Fatalf("unexpected requests window: %s", pyjson.Dumps(reqWin))
	}
	tokWin := wins[1].(*pyjson.Object)
	if tokWin.Value("name") != "tokens" || tokWin.Value("used_percent") != 90.0 || tokWin.Value("resets_at") == "" {
		t.Fatalf("unexpected tokens window: %s", pyjson.Dumps(tokWin))
	}

	// 2. OpenAI / OpenRouter / Relay headers with duration strings & retry-after-ms.
	oh := http.Header{}
	oh.Set("x-ratelimit-limit-requests", "500")
	oh.Set("x-ratelimit-remaining-requests", "0")
	oh.Set("x-ratelimit-reset-requests", "1m30s")
	oh.Set("x-ratelimit-limit-tokens", "100000")
	oh.Set("x-ratelimit-remaining-tokens", "75000")
	oh.Set("x-ratelimit-reset-tokens", "250ms")
	oh.Set("retry-after-ms", "15000")

	limits2, retry2 := ParseRateLimitHeaders(oh, now)
	if limits2 == nil {
		t.Fatal("expected parsed OpenAI limits")
	}
	if !retry2.Equal(now.Add(15 * time.Second)) {
		t.Fatalf("expected retry-after-ms=15s, got %v", retry2)
	}
	if pyjson.Str(limits2.Value("status")) != "rejected" {
		t.Fatalf("expected rejected status when remaining-requests=0, got %q", pyjson.Str(limits2.Value("status")))
	}
	wins2, _ := limits2.Value("windows").([]any)
	if len(wins2) != 2 {
		t.Fatalf("expected 2 OpenAI windows, got %d", len(wins2))
	}
	r0 := wins2[0].(*pyjson.Object)
	if r0.Value("used_percent") != 100.0 || r0.Value("resets_at") != now.Add(90*time.Second).Format(time.RFC3339) {
		t.Fatalf("unexpected OpenAI requests window: %s", pyjson.Dumps(r0))
	}
	r1 := wins2[1].(*pyjson.Object)
	if r1.Value("used_percent") != 25.0 || r1.Value("resets_at") != now.Format(time.RFC3339) {
		t.Fatalf("unexpected OpenAI tokens window: %s", pyjson.Dumps(r1))
	}

	// 3. HTTP-date Retry-After.
	dh := http.Header{}
	target := now.Add(2 * time.Minute)
	dh.Set("Retry-After", target.UTC().Format(http.TimeFormat))
	lim3, retry3 := ParseRateLimitHeaders(dh, now)
	if lim3 != nil {
		t.Fatalf("expected nil limits when only Retry-After present, got %s", pyjson.Dumps(lim3))
	}
	if !retry3.Equal(target) {
		t.Fatalf("expected HTTP-date Retry-After=%v, got %v", target, retry3)
	}
}

func TestRecordHeaderQuotaCooldownAndPrecedence(t *testing.T) {
	_, setNow := setupQuotaTestEnv(t)
	now := Now()
	key := QuotaKey(HarnessClaude, "ma_hdr_01")
	t.Cleanup(func() {
		ForgetQuota(key)
		NoteCooldown(key, time.Time{})
	})

	// 1. HTTP 429 with Retry-After notes cooldown, and does NOT get cleared even if header remaining > 0.
	h429 := http.Header{}
	h429.Set("Retry-After", "120")
	h429.Set("anthropic-ratelimit-requests-limit", "100")
	h429.Set("anthropic-ratelimit-requests-remaining", "50")
	RecordHeaderQuota(key, h429, http.StatusTooManyRequests)

	if until := CooldownUntil(key); !until.Equal(now.Add(120 * time.Second)) {
		t.Fatalf("expected cooldown until +120s, got %v", until)
	}
	q, ok := CachedQuota(key)
	if !ok || q.Source != QuotaSourceHeader || q.Kind != QuotaKindWindow || q.Limits == nil {
		t.Fatalf("expected cached header quota, got ok=%v %+v", ok, q)
	}

	// 2. HTTP 429 without Retry-After falls back to DefaultCooldown.
	key2 := QuotaKey(HarnessCodex, "ma_hdr_02")
	t.Cleanup(func() {
		ForgetQuota(key2)
		NoteCooldown(key2, time.Time{})
	})
	RecordHeaderQuota(key2, http.Header{}, http.StatusTooManyRequests)
	if until := CooldownUntil(key2); !until.Equal(now.Add(DefaultCooldown)) {
		t.Fatalf("expected DefaultCooldown fallback, got %v (want %v)", until, now.Add(DefaultCooldown))
	}

	// 3. Must NOT overwrite a credit quota.
	creditKey := QuotaKey(HarnessDSH, "ma_hdr_credit")
	t.Cleanup(func() { ForgetQuota(creditKey) })
	quotaCache.Lock()
	quotaCache.m[creditKey] = Quota{
		Kind:       QuotaKindCredit,
		Credit:     &CreditQuota{Currency: "USD", Remaining: floatPtr(25.0)},
		ProbeState: ProbeStateOK,
		Source:     QuotaSourcePollAPI,
		At:         now,
	}
	quotaCache.Unlock()

	h200 := http.Header{}
	h200.Set("x-ratelimit-limit-requests", "100")
	h200.Set("x-ratelimit-remaining-requests", "80")
	RecordHeaderQuota(creditKey, h200, http.StatusOK)
	qc, _ := CachedQuota(creditKey)
	if qc.Kind != QuotaKindCredit || qc.Credit == nil || *qc.Credit.Remaining != 25.0 {
		t.Fatalf("header quota clobbered credit quota: %+v", qc)
	}

	// 4. Must NOT overwrite a fresh higher-fidelity stream/upstream window within QuotaHTTPTTL.
	streamKey := QuotaKey(HarnessClaude, "ma_hdr_stream")
	t.Cleanup(func() { ForgetQuota(streamKey) })
	quotaCache.Lock()
	quotaCache.m[streamKey] = Quota{
		Kind:       QuotaKindWindow,
		Limits:     pyjson.NewObject("source", "claude", "at", now.Format(time.RFC3339), "windows", []any{pyjson.NewObject("name", "five_hour", "used_percent", 12.0)}),
		ProbeState: ProbeStateOK,
		Source:     QuotaSourceStream,
		At:         now,
	}
	quotaCache.Unlock()

	setNow(now.Add(2 * time.Minute))
	RecordHeaderQuota(streamKey, h200, http.StatusOK)
	qs, _ := CachedQuota(streamKey)
	if qs.Source != QuotaSourceStream {
		t.Fatalf("header quota clobbered fresh stream quota: %+v", qs)
	}

	// 5. Once higher-fidelity entry is older than QuotaHTTPTTL, header quota MAY update it.
	setNow(now.Add(QuotaHTTPTTL + time.Minute))
	RecordHeaderQuota(streamKey, h200, http.StatusOK)
	qs2, _ := CachedQuota(streamKey)
	if qs2.Source != QuotaSourceHeader {
		t.Fatalf("expected header quota to update expired stream entry, got %+v", qs2)
	}
}

func TestModelsDiscoverAndQuotaProbeCaptureHeaders(t *testing.T) {
	tmp, _ := setupQuotaTestEnv(t)
	root := filepath.Join(tmp, "model-accounts")
	oldHTTPGet := HTTPGet
	oldHTTPGetHdr := httpGetWithHeaders
	oldQuotaHdr := quotaHTTPGetWithHeaders
	t.Cleanup(func() {
		HTTPGet = oldHTTPGet
		httpGetWithHeaders = oldHTTPGetHdr
		quotaHTTPGetWithHeaders = oldQuotaHdr
	})

	// 1. models.go discover() passively captures response headers via defaultHTTPGetWithHeaders.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("anthropic-ratelimit-requests-limit", "50")
		w.Header().Set("anthropic-ratelimit-requests-remaining", "10")
		w.Header().Set("anthropic-ratelimit-requests-reset", "2026-12-13T12:10:00Z")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-5","display_name":"Claude Sonnet"}]}`))
	}))
	defer srv.Close()

	acct := Account{
		ID: "ma_hdr_models", Label: "Anthropic Relay", Harness: HarnessClaude,
		Method: MethodAPIKey, KeyEnv: "TEST_ANT_KEY", BaseURL: srv.URL,
	}
	t.Cleanup(func() {
		ForgetQuota(QuotaKey(acct.Harness, acct.ID))
		ForgetModels(acct.ID)
	})
	ml := RefreshModels(Data{}, acct, func(k string) string { return "sk-ant-test-key" })
	if ml.Error != "" || len(ml.Models) != 1 {
		t.Fatalf("expected RefreshModels success, got %+v", ml)
	}
	q, ok := CachedQuota(QuotaKey(acct.Harness, acct.ID))
	if !ok || q.Source != QuotaSourceHeader || q.Limits == nil {
		t.Fatalf("expected passive header quota captured during RefreshModels, got ok=%v %+v", ok, q)
	}
	sum := SummarizeQuota(q, time.Time{})
	if sum.MinRemainingPercent == nil || *sum.MinRemainingPercent != 20.0 {
		t.Fatalf("expected 20%% remaining from captured headers, got %+v", sum)
	}

	// 2. Stubbing var HTTPGet remains 100% compatible.
	calledStub := false
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		calledStub = true
		return 200, []byte(`{"data":[{"id":"stub-model"}]}`), nil
	}
	ml2 := RefreshModels(Data{}, acct, func(k string) string { return "sk-ant-test-key" })
	if !calledStub || len(ml2.Models) != 1 || ml2.Models[0].ID != "stub-model" {
		t.Fatalf("expected stubbed HTTPGet to remain compatible, called=%v ml=%+v", calledStub, ml2)
	}

	// 3. quotaProbeHTTPGet captures 429 Retry-After header from a real HTTP response.
	srv429 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "180")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limited"}`))
	}))
	defer srv429.Close()

	relayAcct := Account{
		ID: "ma_hdr_relay429", Label: "Relay 429", Harness: HarnessCodex,
		Method: MethodAPIKey, KeyEnv: "RELAY_KEY", BaseURL: srv429.URL,
	}
	relayKey := QuotaKey(relayAcct.Harness, relayAcct.ID)
	t.Cleanup(func() {
		ForgetQuota(relayKey)
		NoteCooldown(relayKey, time.Time{})
	})
	q429, ok := RefreshAccountQuota(Data{}, relayAcct, root, func(string) string { return "sk-relay-429" })
	if !ok || q429.ProbeState != ProbeStateRateLimited {
		t.Fatalf("expected rate_limited probe state, got ok=%v %+v", ok, q429)
	}
	if until := CooldownUntil(relayKey); !until.Equal(Now().Add(180 * time.Second)) {
		t.Fatalf("expected cooldown until +180s from 429 Retry-After header, got %v", until)
	}
}

func TestSummarizeQuotaHandlesIntegerPercentagesFromPyjson(t *testing.T) {
	// pyjson.LoadsObject decodes integer JSON numbers as int64 (e.g. after quota_store reload).
	obj, ok := pyjson.LoadsObject(`{"plan":"pro","windows":[{"label":"5h","used_percent":18,"remaining_percent":82}]}`)
	if !ok {
		t.Fatal("failed to parse pyjson limits")
	}
	sum := SummarizeQuota(Quota{Kind: QuotaKindWindow, Limits: obj}, time.Time{})
	if sum.Health != QuotaHealthOK || sum.MinRemainingPercent == nil || *sum.MinRemainingPercent != 82 {
		t.Fatalf("expected ok/82%% from int64 pyjson values, got %+v", sum)
	}
	objUsedOnly, ok := pyjson.LoadsObject(`{"windows":[{"label":"5h","used_percent":76}]}`)
	if !ok {
		t.Fatal("failed to parse used_percent-only limits")
	}
	sum2 := SummarizeQuota(Quota{Kind: QuotaKindWindow, Limits: objUsedOnly}, time.Time{})
	if sum2.Health != QuotaHealthWarn || sum2.MinRemainingPercent == nil || *sum2.MinRemainingPercent != 24 {
		t.Fatalf("expected warn/24%% from int64 used_percent, got %+v", sum2)
	}
}

// T-0740: show_remaining only with a real remaining value; WithRemainingNote
// marks API-type rows without one and leaves other rows untouched.
func TestQuotaSummaryShowRemainingAndNote(t *testing.T) {
	rem := 4.0
	cases := []struct {
		name string
		q    Quota
		cool time.Time
		want bool
	}{
		{"unsupported", Quota{Kind: QuotaKindUnsupported, ProbeState: ProbeStateUnsupported}, time.Time{}, false},
		{"error no data", Quota{ProbeState: ProbeStateError, Error: "HTTP 502"}, time.Time{}, false},
		{"bare cooldown", Quota{}, time.Now().Add(time.Hour), false},
		{"credit", Quota{Kind: QuotaKindCredit, Credit: &CreditQuota{Remaining: &rem}}, time.Time{}, true},
		{"window", Quota{Kind: QuotaKindWindow, Limits: pyjson.NewObject("windows", []any{pyjson.NewObject("used_percent", 30.0)})}, time.Time{}, true},
	}
	for _, c := range cases {
		if got := SummarizeQuota(c.q, c.cool).ShowRemaining; got != c.want {
			t.Fatalf("%s: show_remaining=%v want %v", c.name, got, c.want)
		}
	}
	if WithRemainingNote(nil, false, time.Time{}) != nil {
		t.Fatal("non-API row without summary must stay nil")
	}
	obj, _ := WithRemainingNote(nil, true, time.Time{}).(*pyjson.Object)
	if obj == nil || obj.Value("remaining_note") != RemainingNoteNotReported || obj.Value("show_remaining") != false {
		t.Fatalf("API row without data: %v", obj)
	}
	shown := SummarizeQuota(cases[3].q, time.Time{}).Public()
	if WithRemainingNote(shown, true, time.Time{}).(*pyjson.Object).Value("remaining_note") != nil {
		t.Fatal("API row with credit must not carry a note")
	}
}
