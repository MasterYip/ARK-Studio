// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestHostHarnesses(t *testing.T) {
	for _, h := range []string{HarnessCodex, HarnessClaude, HarnessGemini, HarnessOpenCode, HarnessAntigravity} {
		if !HostHarness(h) {
			t.Fatalf("%s signs in", h)
		}
	}
	for _, h := range []string{HarnessDSH, HarnessCursor, "echo"} {
		if HostHarness(h) {
			t.Fatalf("%s has no sign-in", h)
		}
	}
	if got := HostDir(HarnessClaude, "/home/u"); got != "/home/u/.claude" {
		t.Fatalf("claude dir: %q", got)
	}
	if e := ErrNoAccount(HarnessCodex); e.Code != "MODEL_ACCOUNT_REQUIRED" || e.Status != 409 {
		t.Fatalf("refusal: %+v", e)
	}
}

func TestEnsureHostAccountsIdempotent(t *testing.T) {
	home := t.TempDir()
	present := func(h string) bool { return h != HarnessGemini } // no Gemini sign-in on this server
	d := Data{
		ServerDefaults: map[string]string{HarnessCodex: "ma_aaaaaaaaaa"},
		ServerProxies:  map[string]string{HarnessClaude: "http://127.0.0.1:7890"},
		Defaults:       map[string]map[string]string{"p1": {HarnessCodex: AccountServer, HarnessDSH: AccountServer}},
		Switching:      map[string]SwitchPolicy{HarnessCodex: {Mode: SwitchAuto, Order: []string{"ma_aaaaaaaaaa", AccountServer}}},
	}
	added, changed := d.EnsureHostAccounts(nil, home, present, false)
	if !changed || len(added) != 4 {
		t.Fatalf("added %d (changed %v)", len(added), changed)
	}
	codex, ok := d.HostAccountOf(HarnessCodex)
	if !ok || !codex.Host || codex.Method != MethodSubscription || codex.EffectiveScope() != ScopeServer ||
		!codex.AllMembers || !codex.AllProjects || codex.ConfigDir != filepath.Join(home, ".codex") || !ValidID(codex.ID) {
		t.Fatalf("codex entry: %+v", codex)
	}
	if c, _ := d.HostAccountOf(HarnessClaude); c.Proxy != "http://127.0.0.1:7890" {
		t.Fatalf("the proxy of the server's own setup moves to the entry: %+v", c)
	}
	if _, ok := d.HostAccountOf(HarnessGemini); ok {
		t.Fatal("no entry without a sign-in")
	}
	if d.Defaults["p1"][HarnessCodex] != codex.ID || d.Defaults["p1"][HarnessDSH] != AccountServer {
		t.Fatalf("project defaults: %+v", d.Defaults)
	}
	if o := d.Switching[HarnessCodex].Order; len(o) != 2 || o[1] != codex.ID {
		t.Fatalf("switching order: %+v", o)
	}
	before, _ := json.Marshal(d)
	if added, changed := d.EnsureHostAccounts(nil, home, present, false); changed || len(added) != 0 {
		t.Fatalf("second run changed: %d %v", len(added), changed)
	}
	after, _ := json.Marshal(d)
	if string(before) != string(after) {
		t.Fatalf("not idempotent:\n%s\n%s", before, after)
	}
	// A deleted entry stays deleted; force brings it back.
	kept := d.Accounts[:0]
	for _, a := range d.Accounts {
		if a.ID != codex.ID {
			kept = append(kept, a)
		}
	}
	d.Accounts = kept
	d.Forget(codex.ID)
	if added, _ := d.EnsureHostAccounts(nil, home, present, false); len(added) != 0 {
		t.Fatal("a deleted host entry came back")
	}
	if added, _ := d.EnsureHostAccounts([]string{HarnessCodex}, home, present, true); len(added) != 1 || added[0].ID == codex.ID {
		t.Fatalf("force: %+v", added)
	}
	// Gemini signs in later: its entry appears then.
	if added, _ := d.EnsureHostAccounts(nil, home, nil, false); len(added) != 1 || added[0].Harness != HarnessGemini {
		t.Fatalf("late gemini: %+v", added)
	}
	if old := d.DropServerDefaults(); old[HarnessCodex] != "ma_aaaaaaaaaa" || d.ServerDefaults != nil {
		t.Fatalf("server defaults: %+v / %+v", old, d.ServerDefaults)
	}
}

func TestHostPresent(t *testing.T) {
	home := t.TempDir()
	none := func(string) string { return "" }
	if HostPresent(HarnessCodex, home, none) {
		t.Fatal("no ~/.codex")
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !HostPresent(HarnessCodex, home, none) {
		t.Fatal("~/.codex")
	}
	key := func(k string) string {
		if k == "ANTHROPIC_API_KEY" {
			return "sk-x"
		}
		return ""
	}
	if !HostPresent(HarnessClaude, home, key) || HostPresent(HarnessDSH, home, key) {
		t.Fatal("key variable / key-only harness")
	}
}

func TestHostLaunchIsTheServersOwnSetup(t *testing.T) {
	home := t.TempDir()
	old := ServerHome
	ServerHome = func() string { return home }
	defer func() { ServerHome = old }()
	a := NewHostAccount(HarnessClaude, home)
	env := func(k string) string {
		if k == "ANTHROPIC_API_KEY" {
			return "sk-x"
		}
		return ""
	}
	login := LoginOf("", a, env)
	if !login.Ready(a) {
		t.Fatal("a key variable of the server makes it ready")
	}
	if LoginOf("", a, func(string) string { return "" }).Ready(a) {
		t.Fatal("nothing signed in")
	}
	for _, isolated := range []bool{false, true} {
		l, err := LaunchFor("", a, EffectiveProxy(Data{Proxy: "http://p:1"}, a), isolated, env)
		if err != nil {
			t.Fatal(err)
		}
		if l.ID != a.ID || l.ConfigDir != "" || len(l.Unset) != 0 || len(l.Env) != 0 || l.Proxy != "" {
			t.Fatalf("host launch adds nothing: %+v", l)
		}
	}
	a.Proxy = "http://127.0.0.1:7890"
	if l, _ := LaunchFor("", a, EffectiveProxy(Data{}, a), false, env); l.Proxy != a.Proxy {
		t.Fatalf("own proxy: %+v", l)
	}
}

func TestResolveDefaultHasNoServerLevel(t *testing.T) {
	host := Account{ID: "ma_0000000001", Label: "Server sign-in", Harness: HarnessCodex, Method: MethodSubscription, Host: true,
		Scope: ScopeServer, AllMembers: true, AllProjects: true}
	mine := Account{ID: "ma_0000000002", Label: "Mine", Harness: HarnessCodex, Method: MethodAPIKey, Scope: ScopePersonal, OwnerUserID: "usr_me"}
	d := Data{Accounts: []Account{host, mine}, ServerDefaults: map[string]string{HarnessCodex: host.ID}}
	if id := d.ResolveDefault("usr_other", "p1", HarnessCodex); id != "" {
		t.Fatalf("no personal, no project default: %q", id)
	}
	if id := d.ResolveDefault("usr_me", "p1", HarnessCodex); id != mine.ID {
		t.Fatalf("personal: %q", id)
	}
	d.Defaults = map[string]map[string]string{"p1": {HarnessCodex: host.ID}}
	if id := d.ResolveDefault("usr_other", "p1", HarnessCodex); id != host.ID {
		t.Fatalf("a server account as the project default: %q", id)
	}
	if id := d.ResolveDefault("usr_me", "p1", HarnessCodex); id != host.ID {
		t.Fatalf("an own account that is not the default does not beat the project's: %q", id)
	}
	d.PersonalDefaults = map[string]map[string]string{"usr_me": {HarnessCodex: mine.ID}}
	if id := d.ResolveDefault("usr_me", "p1", HarnessCodex); id != mine.ID {
		t.Fatalf("personal default beats project: %q", id)
	}
	if id := d.ResolveDefault("usr_other", "p2", HarnessCodex); id != "" {
		t.Fatalf("other project: %q", id)
	}
	if c := d.Candidates(HarnessCodex); len(c) != 2 || c[0] == AccountServer || c[1] == AccountServer {
		t.Fatalf("sign-in harness candidates are account ids: %v", c)
	}
	if c := d.Candidates(HarnessDSH); len(c) != 1 || c[0] != AccountServer {
		t.Fatalf("dsh keeps the server's own setup: %v", c)
	}
}

func TestToPersonal(t *testing.T) {
	relay := Account{ID: "ma_52496a8917", Label: "RP_Relay", Harness: HarnessCodex, Method: MethodSubscription,
		ConfigDir: "/home/user/.codex-accounts/relay", Scope: ScopeServer, AllMembers: true, AllProjects: true}
	keyed := Account{ID: "ma_aaaaaaaaaa", Label: "Env", Harness: HarnessClaude, Method: MethodAPIKey, KeyEnv: "RELAY_KEY", AllMembers: true}
	mine := Account{ID: "ma_bbbbbbbbbb", Label: "Mine", Harness: HarnessClaude, Method: MethodAPIKey, Scope: ScopePersonal, OwnerUserID: "usr_me"}
	d := Data{
		Accounts:       []Account{relay, keyed, mine},
		ServerDefaults: map[string]string{HarnessCodex: relay.ID, HarnessClaude: keyed.ID},
		Defaults:       map[string]map[string]string{"p1": {HarnessCodex: relay.ID}, "p2": {HarnessCodex: AccountServer}},
		Switching:      map[string]SwitchPolicy{HarnessCodex: {Mode: SwitchAuto, Order: []string{relay.ID, AccountServer}}},
	}
	if _, err := d.ToPersonal(relay.ID, ""); err == nil {
		t.Fatal("owner required")
	}
	if _, err := d.ToPersonal("ma_cccccccccc", "usr_me"); err == nil || err.(*Error).Status != 404 {
		t.Fatalf("missing: %v", err)
	}
	if _, err := d.ToPersonal(keyed.ID, "usr_me"); err == nil || err.(*Error).Code != "MODEL_ACCOUNT_KEY_ENV_PERSONAL" {
		t.Fatalf("server variable: %v", err)
	}
	if _, err := d.ToPersonal(mine.ID, "usr_me"); err == nil || err.(*Error).Code != "MODEL_ACCOUNT_ALREADY_PERSONAL" {
		t.Fatalf("already personal: %v", err)
	}
	a, err := d.ToPersonal(relay.ID, "usr_me")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != relay.ID || a.ConfigDir != relay.ConfigDir || a.Method != MethodSubscription || a.EffectiveScope() != ScopePersonal ||
		a.OwnerUserID != "usr_me" || a.AllMembers || !a.AllProjects {
		t.Fatalf("converted: %+v", a)
	}
	got, _ := d.Find(relay.ID)
	if got.OwnerUserID != "usr_me" {
		t.Fatalf("stored: %+v", got)
	}
	if d.ServerDefaults[HarnessCodex] != "" || d.ServerDefaults[HarnessClaude] != keyed.ID {
		t.Fatalf("server defaults: %+v", d.ServerDefaults)
	}
	if _, ok := d.Defaults["p1"]; ok || d.Defaults["p2"][HarnessCodex] != AccountServer {
		t.Fatalf("project defaults: %+v", d.Defaults)
	}
	if d.PersonalDefault("usr_me", HarnessCodex) != relay.ID {
		t.Fatalf("personal default: %+v", d.PersonalDefaults)
	}
	if o := d.Switching[HarnessCodex].Order; len(o) != 2 || o[0] != relay.ID {
		t.Fatalf("switching order kept: %+v", o)
	}
	// Only the owner may use it now; their default resolves to it.
	if !AllowedFor(got, "usr_me", "me", "p1", false, false) || AllowedFor(got, "usr_a", "a", "p1", true, false) {
		t.Fatal("owner only")
	}
	if id := d.ResolveDefault("usr_me", "p1", HarnessCodex); id != relay.ID {
		t.Fatalf("owner default: %q", id)
	}
	if id := d.ResolveDefault("usr_a", "p1", HarnessCodex); id != "" {
		t.Fatalf("others have no default: %q", id)
	}
	// An existing personal default of the owner is kept.
	d2 := Data{Accounts: []Account{relay, mine}, PersonalDefaults: map[string]map[string]string{"usr_me": {HarnessCodex: "ma_dddddddddd"}}}
	if _, err := d2.ToPersonal(relay.ID, "usr_me"); err != nil || d2.PersonalDefault("usr_me", HarnessCodex) != "ma_dddddddddd" {
		t.Fatalf("kept default: %+v %v", d2.PersonalDefaults, err)
	}
}

func TestToPersonalHostEntries(t *testing.T) {
	home := t.TempDir()
	d := Data{Accounts: []Account{{ID: "ma_52496a8917", Label: "RP_Relay", Harness: HarnessCodex, Method: MethodSubscription,
		ConfigDir: "/x/relay", AllProjects: true}}}
	d.EnsureHostAccounts(nil, home, nil, false)
	// RP_Relay first: it stays the owner's Codex default.
	if _, err := d.ToPersonal("ma_52496a8917", "usr_me"); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{HarnessClaude, HarnessCodex, HarnessGemini, HarnessOpenCode, HarnessAntigravity} {
		host, _ := d.HostAccountOf(h)
		a, err := d.ToPersonal(host.ID, "usr_me")
		if err != nil {
			t.Fatalf("%s: %v", h, err)
		}
		if !a.Host || a.ConfigDir != host.ConfigDir || a.ID != host.ID || a.EffectiveScope() != ScopePersonal || a.OwnerUserID != "usr_me" {
			t.Fatalf("%s: %+v", h, a)
		}
		want := host.ID
		if h == HarnessCodex {
			want = "ma_52496a8917"
		}
		if got := d.ResolveDefault("usr_me", "", h); got != want {
			t.Fatalf("%s default %q, want %q", h, got, want)
		}
		if got := d.ResolveDefault("usr_other", "", h); got != "" {
			t.Fatalf("%s other: %q", h, got)
		}
	}
	// Ensuring again adds nothing back (the entries exist, now personal).
	if added, changed := d.EnsureHostAccounts(nil, home, nil, false); changed || len(added) != 0 {
		t.Fatalf("ensure after move: %+v %v", added, changed)
	}
}
