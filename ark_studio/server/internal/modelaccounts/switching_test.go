// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestSwitchPolicyAndCandidates(t *testing.T) {
	if _, err := CheckSwitchPolicy(SwitchPolicy{Mode: "sometimes"}); err == nil {
		t.Fatal("unknown mode")
	}
	if _, err := CheckSwitchPolicy(SwitchPolicy{NewSessions: "random"}); err == nil {
		t.Fatal("unknown pick")
	}
	p, err := CheckSwitchPolicy(SwitchPolicy{Mode: " AUTO ", Order: []string{"ma_bbbbbb", "bad id", "server", "ma_bbbbbb"}})
	if err != nil || p.Mode != SwitchAuto || strings.Join(p.Order, ",") != "ma_bbbbbb,server" {
		t.Fatalf("clean: %+v %v", p, err)
	}
	d := Data{Accounts: []Account{{ID: "ma_aaaaaa", Harness: "codex"}, {ID: "ma_bbbbbb", Harness: "codex"},
		{ID: "ma_cccccc", Harness: "codex"}, {ID: "ma_dddddd", Harness: "claude"}}}
	if got := d.SwitchFor("codex"); got.Mode != SwitchAsk || got.NewSessions != "" {
		t.Fatalf("default ask: %+v", got)
	}
	d.SwitchDefault = SwitchPolicy{Mode: SwitchNever, NewSessions: PickLeastUsed}
	d.Switching = map[string]SwitchPolicy{"codex": {Mode: SwitchAuto, Order: []string{"ma_cccccc", "ma_dddddd"}, Exclude: []string{"ma_aaaaaa"}}}
	if got := d.SwitchFor("codex"); got.Mode != SwitchAuto || got.NewSessions != PickLeastUsed {
		t.Fatalf("own mode, inherited pick: %+v", got)
	}
	if got := d.SwitchFor("claude"); got.Mode != SwitchNever {
		t.Fatalf("server-wide default: %+v", got)
	}
	// The order first (another harness's id ignored), the rest as added, excluded ones out.
	if got := strings.Join(d.Candidates("codex"), ","); got != "ma_cccccc,server,ma_bbbbbb" {
		t.Fatalf("candidates: %s", got)
	}
	c := d.Candidates("codex")
	if got := NextAfter(c, "ma_cccccc", nil, nil); got != "server" {
		t.Fatalf("next: %s", got)
	}
	if got := NextAfter(c, "ma_bbbbbb", nil, nil); got != "ma_cccccc" {
		t.Fatalf("wraps: %s", got)
	}
	if got := NextAfter(c, "", []string{"ma_bbbbbb"}, nil); got != "ma_cccccc" {
		t.Fatalf("server is current, tried skipped: %s", got)
	}
	if got := NextAfter(c, "ma_cccccc", nil, func(id string) bool { return id == "ma_bbbbbb" }); got != "ma_bbbbbb" {
		t.Fatalf("usable only: %s", got)
	}
	if got := NextAfter(c, "ma_cccccc", []string{"ma_bbbbbb", ""}, nil); got != "" {
		t.Fatalf("all tried: %s", got)
	}
	d.Forget("ma_cccccc")
	if got := d.Switching["codex"]; len(got.Order) != 1 || got.Order[0] != "ma_dddddd" {
		t.Fatalf("forget drops it from the order: %+v", got)
	}
}

func TestPicks(t *testing.T) {
	c := []string{"server", "ma_aaaaaa", "ma_bbbbbb"}
	usable := func(id string) bool { return id != "ma_aaaaaa" }
	var got []string
	for i := 0; i < 3; i++ {
		got = append(got, PickRoundRobinOf("test-rr", c, usable))
	}
	if strings.Join(got, ",") != "server,ma_bbbbbb,server" {
		t.Fatalf("round robin: %v", got)
	}
	used := map[string]int64{"server": 50, "ma_aaaaaa": 1, "ma_bbbbbb": 10}
	if got := PickLeastUsedOf(c, usable, func(id string) int64 { return used[id] }); got != "ma_bbbbbb" {
		t.Fatalf("least used: %s", got)
	}
}

func TestQuotaResetAt(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"Claude AI usage limit reached|1796121600":                          time.Unix(1796121600, 0),
		"You have hit your usage limit. Try again in 2 days 3 hours 10 min": now.Add(51*time.Hour + 10*time.Minute),
		"rate limited; retry after 90":                                      now.Add(90 * time.Second),
		"quota exceeded, resets at 2026-12-02T06:00:00Z":                    time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC),
	}
	for text, want := range cases {
		got, ok := QuotaResetAt(text, now)
		if !ok || !got.Equal(want) {
			t.Errorf("%q: %v %v, want %v", text, got, ok, want)
		}
	}
	if _, ok := QuotaResetAt("usage limit reached", now); ok {
		t.Error("no time named")
	}
	if _, ok := QuotaResetAt("try again in 400 days", now); ok {
		t.Error("too far")
	}
}

func TestCooldowns(t *testing.T) {
	old := Now
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	Now = func() time.Time { return now }
	defer func() { Now = old }()
	key := CooldownKey("codex", "")
	if key != "server:codex" || CooldownKey("codex", "ma_aaaaaa") != "ma_aaaaaa" {
		t.Fatal("keys")
	}
	if !NoteQuotaError(key, "all good").IsZero() || CoolingDown(key) {
		t.Fatal("not a quota error")
	}
	until := NoteQuotaError(key, "usage limit reached")
	if !until.Equal(now.Add(DefaultCooldown)) || !CoolingDown(key) {
		t.Fatalf("default cooldown: %v", until)
	}
	now = now.Add(2 * time.Hour)
	if CoolingDown(key) {
		t.Fatal("over")
	}
}

func TestServerLaunch(t *testing.T) {
	d := Data{ServerProxies: map[string]string{"codex": "http://proxy.example:1", "claude": ProxyDirect}}
	if l := ServerLaunch(d, "gemini"); l != nil {
		t.Fatal("no proxy of its own")
	}
	l := ServerLaunch(d, "codex")
	if l == nil || l.ID != "" || l.Proxy != "http://proxy.example:1" || len(l.Env) == 0 {
		t.Fatalf("proxy: %+v", l)
	}
	l = ServerLaunch(d, "claude")
	if l == nil || len(l.Env) != 0 || len(l.Unset) == 0 {
		t.Fatalf("direct: %+v", l)
	}
}

func TestRefreshQuota(t *testing.T) {
	old := AgyUsage
	defer func() { AgyUsage = old }()
	var gotDir string
	AgyUsage = func(dir, proxy string, direct bool) ([]byte, string) {
		gotDir = dir
		return []byte(`{"status":"SUCCESS","num_turns":0,"command":{"name":"usage","data":{"groups":[` +
			`{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0,"reset_time":"2099-01-01T00:00:00Z"}]}]}}}`), ""
	}
	q := RefreshQuota("ma_quota01", "/acct", "", false)
	if gotDir != "/acct" || q.Limits == nil || q.Error != "" {
		t.Fatalf("quota: %+v", q)
	}
	if _, ok := CachedQuota("ma_quota01"); !ok {
		t.Fatal("cached")
	}
	w := q.Limits.Value("windows").([]any)[0].(*pyjson.Object)
	if w.Value("remaining_percent") != 0.0 || q.Limits.Value("status") != "rejected" {
		t.Fatalf("window: %s", pyjson.Dumps(q.Limits))
	}
	if CooldownUntil("ma_quota01").Year() != 2099 {
		t.Fatal("a used-up window cools the account down until its reset")
	}
	NoteCooldown("ma_quota01", time.Time{})
	AgyUsage = func(dir, proxy string, direct bool) ([]byte, string) { return nil, "not signed in" }
	if q := RefreshQuota("ma_quota02", "", "", false); q.Limits != nil || q.Error != "not signed in" {
		t.Fatalf("error: %+v", q)
	}
}
