// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

type memOptions struct {
	values  map[string]string
	actions []string
}

func (m *memOptions) Option(_ context.Context, key string) (string, bool, error) {
	v, ok := m.values[key]
	return v, ok, nil
}

func (m *memOptions) SetOption(_ context.Context, _, key, value, action string, _ *pyjson.Object) error {
	if m.values == nil {
		m.values = map[string]string{}
	}
	m.values[key] = value
	m.actions = append(m.actions, action)
	return nil
}

func env(vals map[string]string) func(string) string {
	return func(k string) string { return vals[k] }
}

func jwt(payload string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(payload)) + ".sig"
}

const (
	secretAccess  = "access-token-SECRET-0123456789abcdef"
	secretRefresh = "refresh-token-SECRET-0123456789abcdef"
)

func writeCodexLogin(t *testing.T, dir string) {
	t.Helper()
	auth := `{"OPENAI_API_KEY": null, "last_refresh": "2026-11-30T08:00:00Z", "tokens": {"id_token": "` +
		jwt(`{"email":"team@example.com","https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`) +
		`", "access_token": "` + secretAccess + `", "refresh_token": "` + secretRefresh + `", "account_id": "acc-1"}}`
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeClaudeLogin(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	creds := `{"claudeAiOauth": {"accessToken": "` + secretAccess + `", "refreshToken": "` + secretRefresh +
		`", "expiresAt": 1700000000000, "subscriptionType": "max"}}`
	account := `{"oauthAccount": {"emailAddress": "dev@example.com", "organizationName": "Lab"}, "primaryApiKey": "sk-ant-SECRET-key-0123456789"}`
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(creds), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(account), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNormalize(t *testing.T) {
	cases := []struct {
		in   Account
		code string
	}{
		{Account{Harness: "codex", Method: "subscription"}, "MODEL_ACCOUNT_LABEL"},
		{Account{Label: "x", Harness: "shell", Method: "subscription"}, "MODEL_ACCOUNT_HARNESS"},
		{Account{Label: "x", Harness: "cursor", Method: "subscription"}, "MODEL_ACCOUNT_METHOD"},
		{Account{Label: "x", Harness: "codex", Method: "token"}, "MODEL_ACCOUNT_METHOD"},
		{Account{Label: "x", Harness: "codex", Method: "api_key", KeyEnv: "sk-abc 123"}, "MODEL_ACCOUNT_KEY_ENV"},
		{Account{Label: "x", Harness: "codex", Method: "api_key", KeyEnv: "ARK_AGENT_TOKEN"}, "MODEL_ACCOUNT_KEY_ENV"},
		{Account{Label: "x", Harness: "codex", Method: "api_key", KeyEnv: "K", BaseURL: "https://u:p@relay.example/v1"}, "MODEL_ACCOUNT_BASE_URL"},
		{Account{Label: "x", Harness: "codex", Method: "api_key", KeyEnv: "K", BaseURL: "ftp://relay.example"}, "MODEL_ACCOUNT_BASE_URL"},
		{Account{Label: "x", Harness: "codex", Method: "subscription", Proxy: "http://user:pw@proxy.example:1"}, "MODEL_ACCOUNT_PROXY"},
		{Account{Label: "x", Harness: "codex", Method: "subscription", Proxy: "gopher://proxy.example:1"}, "MODEL_ACCOUNT_PROXY"},
	}
	for _, c := range cases {
		_, err := Normalize(c.in)
		e, ok := err.(*Error)
		if !ok || e.Code != c.code {
			t.Errorf("%+v: got %v, want %s", c.in, err, c.code)
		}
	}
	a, err := Normalize(Account{Label: "  Team   Relay ", Harness: "Claude", Method: "api_key", KeyEnv: "RELAY_KEY",
		BaseURL: "https://relay.example/v1/", KeyKind: "bogus", Proxy: "HTTP://proxy.example:8080/",
		Members: []string{"ann", "Ann", " bob ", ""}, ConfigDir: "/tmp/x"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Label != "Team Relay" || a.Harness != "claude" || a.BaseURL != "https://relay.example/v1" || a.KeyKind != KeyKindAPIKey ||
		a.Proxy != "http://proxy.example:8080" || strings.Join(a.Members, ",") != "ann,bob" || a.ConfigDir != "" {
		t.Fatalf("normalized: %+v", a)
	}
	sub, err := Normalize(Account{Label: "s", Harness: "codex", Method: "subscription", KeyEnv: "X", Proxy: "direct"})
	if err != nil || sub.KeyEnv != "" || sub.Proxy != ProxyDirect {
		t.Fatalf("subscription: %+v %v", sub, err)
	}
}

func TestStoreRoundTripAndAudit(t *testing.T) {
	opts := &memOptions{}
	s := &Store{Opts: opts}
	ctx := context.Background()
	d, err := s.Load(ctx)
	if err != nil || len(d.Accounts) != 0 {
		t.Fatalf("empty: %+v %v", d, err)
	}
	a := Account{ID: NewID(), Label: "A", Harness: "codex", Method: "subscription", AllMembers: true, AllProjects: true}
	if _, err := s.Update(ctx, "owner", "model_account.add", nil, func(d *Data) error {
		d.Accounts = append(d.Accounts, a)
		d.Defaults = map[string]map[string]string{"p1": {"codex": a.ID}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d, err = s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := d.Find(a.ID); !ok || got.Label != "A" || d.Default("p1", "codex") != a.ID || d.Default("p2", "codex") != "" {
		t.Fatalf("loaded: %+v", d)
	}
	if strings.Join(opts.actions, ",") != "model_account.add" {
		t.Fatalf("audit actions: %v", opts.actions)
	}
	if !ValidID(a.ID) || ValidID("ma_../x") || ValidID("other") {
		t.Fatal("ids")
	}
}

func TestAllowed(t *testing.T) {
	open := Account{AllMembers: true, AllProjects: true}
	listed := Account{Members: []string{"Ann"}, Projects: []string{"p1"}}
	cases := []struct {
		a             Account
		user, project string
		admin, local  bool
		want          bool
	}{
		{open, "bob", "p9", false, false, true},
		{listed, "ann", "p1", false, false, true},
		{listed, "bob", "p1", false, false, false},
		{listed, "ann", "p2", false, false, false},
		{listed, "boss", "p1", true, false, true},  // admins: every member check
		{listed, "boss", "p2", true, false, false}, // ... but not every project
		{listed, "", "p2", false, true, true},      // local mode
	}
	for i, c := range cases {
		if got := Allowed(c.a, c.user, c.project, c.admin, c.local); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestLaunchSubscription(t *testing.T) {
	root := t.TempDir()
	codex := Account{ID: "ma_aaaaaa", Label: "Team", Harness: "codex", Method: "subscription"}
	if _, err := LaunchFor(root, codex, "", false, env(nil)); err == nil || err.(*Error).Code != "MODEL_ACCOUNT_SIGNED_OUT" {
		t.Fatalf("signed out: %v", err)
	}
	dir, err := EnsureDir(root, codex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
			t.Fatalf("folder mode %v", fi.Mode().Perm())
		}
	}
	writeCodexLogin(t, dir)
	l, err := LaunchFor(root, codex, "", false, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if l.ConfigDir != dir || !l.Subscription || len(l.Args) != 0 || !hasEnv(l.Env, "CODEX_HOME", dir) ||
		!contains(l.Unset, "OPENAI_API_KEY") || contains(l.Unset, "HTTPS_PROXY") {
		t.Fatalf("codex launch: %+v", l)
	}
	if _, err := LaunchFor(root, codex, "", true, env(nil)); err == nil || err.(*Error).Code != "MODEL_ACCOUNT_ISOLATED" {
		t.Fatalf("isolated: %v", err)
	}
	// A proxy for the account's traffic; this machine stays direct.
	l, _ = LaunchFor(root, codex, "http://proxy.example:3128", false, env(nil))
	if !hasEnv(l.Env, "HTTPS_PROXY", "http://proxy.example:3128") || !hasEnv(l.Env, "http_proxy", "http://proxy.example:3128") ||
		!hasEnv(l.Env, "NO_PROXY", NoProxy) || l.Proxy != "http://proxy.example:3128" {
		t.Fatalf("proxy: %+v", l.Env)
	}
	direct := codex
	direct.Proxy = ProxyDirect
	l, _ = LaunchFor(root, direct, "", false, env(nil))
	if !contains(l.Unset, "HTTPS_PROXY") || hasKey(l.Env, "HTTPS_PROXY") {
		t.Fatalf("direct: %+v", l)
	}

	claude := Account{ID: "ma_bbbbbb", Label: "Dev", Harness: "claude", Method: "subscription"}
	cdir, _ := EnsureDir(root, claude.ID)
	writeClaudeLogin(t, cdir)
	l, err = LaunchFor(root, claude, "", false, env(nil))
	if err != nil || !hasEnv(l.Env, "CLAUDE_CONFIG_DIR", cdir) || !contains(l.Unset, "ANTHROPIC_API_KEY") {
		t.Fatalf("claude launch: %+v %v", l, err)
	}
}

func TestLaunchAPIKey(t *testing.T) {
	vals := map[string]string{"RELAY_KEY": "sk-relay-value-123"}
	codex := Account{ID: "ma_cccccc", Label: `Relay "A"`, Harness: "codex", Method: "api_key", KeyEnv: "RELAY_KEY",
		BaseURL: "https://relay.example/v1"}
	l, err := LaunchFor("", codex, "", true, env(vals)) // works under isolation
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(l.Args, " ")
	for _, want := range []string{`model_provider="ark-cccccc"`, `model_providers.ark-cccccc.base_url="https://relay.example/v1"`,
		`model_providers.ark-cccccc.env_key="RELAY_KEY"`, `model_providers.ark-cccccc.name="Relay \"A\""`,
		`model_providers.ark-cccccc.wire_api="responses"`} {
		if !strings.Contains(args, want) {
			t.Fatalf("args %s lack %s", args, want)
		}
	}
	if strings.Contains(args, "sk-relay") || !hasEnv(l.Env, "RELAY_KEY", "sk-relay-value-123") || l.ConfigDir != "" {
		t.Fatalf("key travels in the environment only: %+v", l)
	}
	plain := codex
	plain.BaseURL = ""
	l, _ = LaunchFor("", plain, "", false, env(vals))
	if !strings.Contains(strings.Join(l.Args, " "), DefaultOpenAIBase) {
		t.Fatalf("default base: %v", l.Args)
	}
	if _, err := LaunchFor("", codex, "", false, env(nil)); err == nil || err.(*Error).Code != "MODEL_ACCOUNT_KEY_MISSING" ||
		strings.Contains(err.Error(), "sk-") {
		t.Fatalf("missing key: %v", err)
	}
	claude := Account{ID: "ma_dddddd", Label: "Relay", Harness: "claude", Method: "api_key", KeyEnv: "RELAY_KEY",
		BaseURL: "https://relay.example", KeyKind: KeyKindAuthToken}
	l, err = LaunchFor("", claude, "", false, env(vals))
	if err != nil || !hasEnv(l.Env, "ANTHROPIC_AUTH_TOKEN", "sk-relay-value-123") || !hasEnv(l.Env, "ANTHROPIC_BASE_URL", "https://relay.example") ||
		hasKey(l.Env, "ANTHROPIC_API_KEY") || !contains(l.Unset, "RELAY_KEY") || !contains(l.Unset, "CLAUDE_CODE_OAUTH_TOKEN") {
		t.Fatalf("claude key: %+v %v", l, err)
	}
}

func TestLoginNeverHoldsSecrets(t *testing.T) {
	root := t.TempDir()
	codex := Account{ID: "ma_eeeeee", Label: "Team", Harness: "codex", Method: "subscription"}
	dir, _ := EnsureDir(root, codex.ID)
	writeCodexLogin(t, dir)
	l := LoginOf(root, codex, env(nil))
	out := string(pyjson.Dumps(l.Public(codex))) + string(pyjson.Dumps(codex.Public())) + string(pyjson.Dumps(codex.Option(l, false)))
	if l.Email != "team@example.com" || l.Plan != "plus" || !l.Ready(codex) {
		t.Fatalf("login: %+v", l)
	}
	claude := Account{ID: "ma_ffffff", Label: "Dev", Harness: "claude", Method: "subscription"}
	cdir, _ := EnsureDir(root, claude.ID)
	writeClaudeLogin(t, cdir)
	cl := LoginOf(root, claude, env(nil))
	if cl.Email != "dev@example.com" || cl.Plan != "max" || cl.Organization != "Lab" || !cl.SignedIn() {
		t.Fatalf("claude login: %+v", cl)
	}
	key := Account{ID: "ma_abcdef", Label: "K", Harness: "codex", Method: "api_key", KeyEnv: "RELAY_KEY"}
	kl := LoginOf(root, key, env(map[string]string{"RELAY_KEY": "sk-relay-value-123"}))
	out += string(pyjson.Dumps(cl.Public(claude))) + string(pyjson.Dumps(kl.Public(key))) + string(pyjson.Dumps(key.Option(kl, false)))
	for _, secret := range []string{"SECRET", "sk-relay-value", "eyJ", "acc-1"} {
		if strings.Contains(out, secret) {
			t.Fatalf("%s leaked: %s", secret, out)
		}
	}
	if !strings.Contains(out, `"key_set": true`) || !strings.Contains(out, "RELAY_KEY") {
		t.Fatalf("key state: %s", out)
	}
	// Sign-out removes the sign-in only.
	if err := SignOut(root, claude); err != nil {
		t.Fatal(err)
	}
	if LoginOf(root, claude, env(nil)).SignedIn() {
		t.Fatal("still signed in")
	}
	raw, _ := os.ReadFile(filepath.Join(cdir, ".claude.json"))
	if strings.Contains(string(raw), "oauthAccount") || strings.Contains(string(raw), "SECRET") {
		t.Fatalf("account record kept: %s", raw)
	}
	if err := RemoveDir(root, codex.ID); err != nil || pathExists(dir) {
		t.Fatal("remove dir")
	}
}

func TestOptionReasons(t *testing.T) {
	sub := Account{ID: "ma_111111", Label: "S", Harness: "codex", Method: "subscription"}
	signed := Login{}
	signed.State = "signed_in"
	if o := sub.Option(signed, true); o.Value("ready") != false || o.Value("reason") != "isolated" {
		t.Fatalf("isolated: %s", pyjson.Dumps(o))
	}
	if o := sub.Option(Login{}, false); o.Value("reason") != "signed_out" {
		t.Fatalf("signed out: %s", pyjson.Dumps(o))
	}
	key := Account{ID: "ma_222222", Label: "K", Harness: "codex", Method: "api_key", KeyEnv: "X"}
	if o := key.Option(Login{KeyEnv: "X"}, true); o.Value("reason") != "key_missing" {
		t.Fatalf("key: %s", pyjson.Dumps(o))
	}
}

func TestImportDir(t *testing.T) {
	home := t.TempDir()
	team := filepath.Join(home, ".codex-team")
	if err := os.MkdirAll(team, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	got, err := CheckImportDir("~/.codex-team", home, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(team); got != want {
		t.Fatalf("dir %s", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(team); fi.Mode().Perm() != 0o700 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
	for _, bad := range []string{"relative/dir", filepath.Join(home, "missing"), home, t.TempDir(), "~/.codex"} {
		if _, err := CheckImportDir(bad, home, "codex"); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	// An imported folder is the account's folder; ARK does not own it.
	a := Account{ID: "ma_333333", Label: "Imported", Harness: "codex", Method: "subscription", ConfigDir: got}
	writeCodexLogin(t, got)
	l, err := LaunchFor(t.TempDir(), a, "", false, env(nil))
	if err != nil || l.ConfigDir != got || !hasEnv(l.Env, "CODEX_HOME", got) {
		t.Fatalf("imported launch: %+v %v", l, err)
	}
}

func TestLoginCommand(t *testing.T) {
	a := Account{ID: "ma_444444", Harness: "codex", Method: "subscription"}
	args, envs, unset, err := LoginCommand(a, "/x", "", "http://proxy.example:1")
	if err != nil || strings.Join(args, " ") != "login --device-auth" || !contains(envs, "CODEX_HOME=/x") ||
		!contains(envs, "HTTPS_PROXY=http://proxy.example:1") || !contains(unset, "OPENAI_API_KEY") {
		t.Fatalf("codex login: %v %v %v %v", args, envs, unset, err)
	}
	args, _, _, _ = LoginCommand(a, "/x", LoginBrowser, "")
	if strings.Join(args, " ") != "login" {
		t.Fatalf("browser: %v", args)
	}
	c := Account{ID: "ma_555555", Harness: "claude", Method: "subscription"}
	args, envs, _, _ = LoginCommand(c, "/y", "", "")
	if strings.Join(args, " ") != "/login" || !contains(envs, "CLAUDE_CONFIG_DIR=/y") {
		t.Fatalf("claude login: %v %v", args, envs)
	}
	if _, _, _, err := LoginCommand(Account{Harness: "codex", Method: "api_key"}, "/x", "", ""); err == nil {
		t.Fatal("api key login")
	}
}

func TestQuotaExhausted(t *testing.T) {
	for _, text := range []string{
		"You've hit your usage limit. Upgrade to Pro or try again in 3 hours.",
		"Claude AI usage limit reached|1764000000",
		"stream error: 429 Too Many Requests",
		"insufficient_quota: You exceeded your current quota",
		"Credit balance is too low",
		"rate_limit_error: rate limited",
	} {
		if !QuotaExhausted(text) {
			t.Errorf("not detected: %q", text)
		}
	}
	for _, text := range []string{"", "exit status 1", "could not start process: file not found", "permission denied"} {
		if QuotaExhausted(text) {
			t.Errorf("false positive: %q", text)
		}
	}
}

func TestTomlString(t *testing.T) {
	if got := tomlString("a\"b\\c\nd"); got != `"a\"b\\c\u000Ad"` {
		t.Fatalf("toml: %s", got)
	}
}

func hasEnv(list [][2]string, k, v string) bool {
	for _, kv := range list {
		if kv[0] == k && kv[1] == v {
			return true
		}
	}
	return false
}

func hasKey(list [][2]string, k string) bool {
	for _, kv := range list {
		if kv[0] == k {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestKindAndDefaults(t *testing.T) {
	sub := Account{ID: "ma_aaaaaa", Label: "Folder", Harness: HarnessCodex, Method: MethodSubscription}
	key := Account{ID: "ma_bbbbbb", Harness: HarnessCodex, Method: MethodAPIKey, KeyEnv: "K", BaseURL: "https://relay.example/v1"}
	claude := Account{ID: "ma_cccccc", Harness: HarnessClaude, Method: MethodSubscription}
	signed := Login{LoginInfo: providers.LoginInfo{State: providers.LoginSignedIn, Method: "chatgpt", Email: "a@example.com"}}
	folderKey := Login{LoginInfo: providers.LoginInfo{State: providers.LoginSignedIn, Method: "api_key", BaseURL: "https://r.example"}}
	if Kind(sub, signed) != KindChatGPT || Kind(sub, folderKey) != KindAPIKey || Kind(key, Login{}) != KindAPIKey ||
		Kind(claude, Login{}) != KindClaude || LoginKind(HarnessCodex, "", providers.LoginInfo{}) != "" {
		t.Fatal("kinds")
	}
	if folderKey.BaseURLOf(sub) != "https://r.example" || (Login{BaseURL: key.BaseURL}).BaseURLOf(key) != key.BaseURL {
		t.Fatal("base url")
	}
	opt := sub.Option(folderKey, false)
	if opt.Value("kind") != KindAPIKey || opt.Value("base_url") != "https://r.example" || opt.Value("ready") != true {
		t.Fatalf("option: %s", pyjson.Dumps(opt))
	}
	d := Data{Accounts: []Account{sub, key}, ServerDefaults: map[string]string{HarnessCodex: key.ID},
		Defaults: map[string]map[string]string{"p1": {HarnessCodex: sub.ID}, "p2": {HarnessCodex: AccountServer}}}
	if d.DefaultFor("p1", HarnessCodex) != sub.ID || d.DefaultFor("p2", HarnessCodex) != AccountServer ||
		d.DefaultFor("p3", HarnessCodex) != "" || d.DefaultFor("p3", HarnessClaude) != "" { // no server-wide fallback
		t.Fatal("defaults")
	}
	d.Forget(key.ID)
	d.Forget(sub.ID)
	if d.ServerDefaults != nil || d.Defaults["p1"] != nil || d.Defaults["p2"][HarnessCodex] != AccountServer {
		t.Fatalf("forget: %+v", d)
	}
}
