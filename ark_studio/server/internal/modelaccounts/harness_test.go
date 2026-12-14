// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func envOf(l *Launch) map[string]string {
	out := map[string]string{}
	for _, kv := range l.Env {
		out[kv[0]] = kv[1]
	}
	return out
}

func has(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	raw, _ := json.Marshal(v)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEveryHarnessNormalizes(t *testing.T) {
	for _, h := range Harnesses {
		spec, _ := SpecOf(h)
		a, err := Normalize(Account{Label: "x", Harness: h, Method: MethodAPIKey, KeyEnv: "TEAM_KEY", BaseURL: "https://relay.example/v1"})
		if err != nil {
			t.Fatalf("%s api key: %v", h, err)
		}
		if spec.BaseURL != (a.BaseURL != "") {
			t.Fatalf("%s base url kept=%q, harness takes one=%v", h, a.BaseURL, spec.BaseURL)
		}
		_, err = Normalize(Account{Label: "x", Harness: h, Method: MethodSubscription})
		if spec.Subscription != (err == nil) {
			t.Fatalf("%s subscription: %v", h, err)
		}
	}
	// A provider variable of OpenCode is kept; an unknown one becomes the first.
	a, _ := Normalize(Account{Label: "x", Harness: HarnessOpenCode, Method: MethodAPIKey, KeyEnv: "K", KeyKind: "OPENROUTER_API_KEY"})
	b, _ := Normalize(Account{Label: "x", Harness: HarnessOpenCode, Method: MethodAPIKey, KeyEnv: "K", KeyKind: "PATH"})
	if a.KeyTarget() != "OPENROUTER_API_KEY" || b.KeyTarget() != "ANTHROPIC_API_KEY" {
		t.Fatalf("opencode targets: %q %q", a.KeyTarget(), b.KeyTarget())
	}
	// Extra models: cleaned, distinct, in order.
	c, _ := Normalize(Account{Label: "x", Harness: HarnessGemini, Method: MethodAPIKey, KeyEnv: "K",
		Models: []string{" gemini-4-carbon ", "gemini-4-neon", "gemini-4-carbon", "bad id", ""}})
	if strings.Join(c.Models, ",") != "gemini-4-carbon,gemini-4-neon" {
		t.Fatalf("models: %v", c.Models)
	}
}

func TestGeminiSubscriptionLoginAndLaunch(t *testing.T) {
	root := t.TempDir()
	a := Account{ID: "ma_0123456789", Label: "Google", Harness: HarnessGemini, Method: MethodSubscription}
	if LoginOf(root, a, os.Getenv).SignedIn() {
		t.Fatal("empty folder is signed out")
	}
	dir := Dir(root, a.ID)
	writeJSON(t, filepath.Join(dir, ".gemini", "oauth_creds.json"), map[string]any{"access_token": "ya29.SECRET", "refresh_token": "1//SECRET", "expiry_date": 1})
	writeJSON(t, filepath.Join(dir, ".gemini", "google_accounts.json"), map[string]any{"active": "person@example.com", "old": []any{}})
	l := LoginOf(root, a, os.Getenv)
	if !l.SignedIn() || l.Email != "person@example.com" || Kind(a, l) != KindGoogle {
		t.Fatalf("signed in: %+v", l)
	}
	if raw, _ := json.Marshal(l.Public(a)); strings.Contains(string(raw), "SECRET") {
		t.Fatal("a token left the folder")
	}
	launch, err := LaunchFor(root, a, "", false, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	env := envOf(launch)
	if env["GEMINI_CLI_HOME"] != dir || env["GEMINI_CLI_TRUST_WORKSPACE"] != "true" || !has(launch.Unset, "GEMINI_API_KEY") {
		t.Fatalf("launch: %+v", launch)
	}
	if _, err := LaunchFor(root, a, "", true, os.Getenv); err == nil {
		t.Fatal("isolated sessions cannot use a sign-in folder")
	}
	// Login terminal: gemini itself, no browser, the Google sign-in chosen.
	args, lenv, unset, err := LoginCommand(a, dir, "", "")
	if err != nil || len(args) != 0 || !has(lenv, "GEMINI_CLI_HOME="+dir) || !has(lenv, "NO_BROWSER=true") ||
		!has(lenv, "GEMINI_DEFAULT_AUTH_TYPE=oauth-personal") || !has(unset, "GOOGLE_GEMINI_BASE_URL") {
		t.Fatalf("login: %v %v %v %v", args, lenv, unset, err)
	}
	// Sign-out removes the Google login only.
	if err := SignOut(root, a); err != nil || LoginOf(root, a, os.Getenv).SignedIn() {
		t.Fatalf("sign out: %v", err)
	}
}

func TestGeminiPrepareLoginAndKeyHome(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	old := ServerHome
	ServerHome = func() string { return home }
	t.Cleanup(func() { ServerHome = old })
	t.Setenv("GEMINI_CLI_HOME", "")
	writeJSON(t, filepath.Join(home, ".gemini", "settings.json"), map[string]any{
		"model":    map[string]any{"name": "gemini-4-carbon"},
		"security": map[string]any{"auth": map[string]any{"selectedType": "oauth-personal"}}})

	a := Account{ID: "ma_00000000aa", Label: "Relay", Harness: HarnessGemini, Method: MethodAPIKey, KeyEnv: "TEAM_GEMINI",
		BaseURL: "https://relay.example"}
	launch, err := LaunchFor(root, a, "", false, func(k string) string {
		if k == "TEAM_GEMINI" {
			return "sk-value"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	env := envOf(launch)
	if env["GEMINI_API_KEY"] != "sk-value" || env["GOOGLE_GEMINI_BASE_URL"] != "https://relay.example" ||
		env["GEMINI_CLI_HOME"] != Dir(root, a.ID) || !has(launch.Unset, "TEAM_GEMINI") {
		t.Fatalf("api key launch: %+v", launch)
	}
	var settings map[string]any
	raw, _ := os.ReadFile(filepath.Join(Dir(root, a.ID), ".gemini", "settings.json"))
	_ = json.Unmarshal(raw, &settings)
	auth := settings["security"].(map[string]any)["auth"].(map[string]any)
	if auth["selectedType"] != "gemini-api-key" || settings["model"].(map[string]any)["name"] != "gemini-4-carbon" {
		t.Fatalf("key home settings: %s", raw)
	}
	// Isolated: no folder, the key only.
	iso, err := LaunchFor(root, a, "", true, func(string) string { return "sk-value" })
	if err != nil || envOf(iso)["GEMINI_CLI_HOME"] != "" {
		t.Fatalf("isolated api key: %+v %v", iso, err)
	}
	// A new sign-in folder gets the Google login chosen; an existing one is kept.
	sub := Account{ID: "ma_00000000bb", Harness: HarnessGemini, Method: MethodSubscription}
	dir, _ := EnsureDir(root, sub.ID)
	if err := PrepareLogin(sub, dir); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, ".gemini", "settings.json"))
	if !strings.Contains(string(raw), "oauth-personal") {
		t.Fatalf("login settings: %s", raw)
	}
}

func TestImportDirMapsGeminiFolder(t *testing.T) {
	home := t.TempDir()
	acct := filepath.Join(home, "gemini-two")
	_ = os.MkdirAll(filepath.Join(acct, ".gemini"), 0o700)
	_ = os.MkdirAll(filepath.Join(home, ".gemini"), 0o700)
	got, err := CheckImportDir(filepath.Join(acct, ".gemini"), home, HarnessGemini)
	want, _ := filepath.EvalSymlinks(acct)
	if err != nil || got != want {
		t.Fatalf("the .gemini folder maps to its parent: %q %v", got, err)
	}
	if _, err := CheckImportDir(filepath.Join(home, ".gemini"), home, HarnessGemini); err == nil {
		t.Fatal("~/.gemini is the server's own setup")
	}
	_ = os.MkdirAll(filepath.Join(home, ".local", "share", "opencode"), 0o700)
	if _, err := CheckImportDir(filepath.Join(home, ".local", "share", "opencode"), home, HarnessOpenCode); err == nil {
		t.Fatal("OpenCode's own folder is the server's setup")
	}
}

func TestOtherHarnessKeyLaunch(t *testing.T) {
	get := func(k string) string {
		if k == "TEAM_KEY" {
			return "v"
		}
		return ""
	}
	cases := []struct {
		a      Account
		target string
	}{
		{Account{ID: "ma_00000000c1", Label: "c", Harness: HarnessCursor, Method: MethodAPIKey, KeyEnv: "TEAM_KEY"}, "CURSOR_API_KEY"},
		{Account{ID: "ma_00000000c2", Label: "d", Harness: HarnessDSH, Method: MethodAPIKey, KeyEnv: "TEAM_KEY", KeyKind: "TENCENTHUB_API_KEY"}, "TENCENTHUB_API_KEY"},
		{Account{ID: "ma_00000000c3", Label: "o", Harness: HarnessOpenCode, Method: MethodAPIKey, KeyEnv: "TEAM_KEY", KeyKind: "OPENAI_API_KEY"}, "OPENAI_API_KEY"},
	}
	for _, c := range cases {
		l, err := LaunchFor("", c.a, "", true, get)
		if err != nil || envOf(l)[c.target] != "v" || !has(l.Unset, "TEAM_KEY") || len(l.Args) != 0 {
			t.Fatalf("%s: %+v %v", c.a.Harness, l, err)
		}
	}
	// OpenCode sign-in folder: XDG_DATA_HOME, `opencode auth login`.
	root := t.TempDir()
	oc := Account{ID: "ma_00000000c4", Label: "oc", Harness: HarnessOpenCode, Method: MethodSubscription}
	writeJSON(t, filepath.Join(Dir(root, oc.ID), "opencode", "auth.json"), map[string]any{
		"anthropic": map[string]any{"type": "oauth", "refresh": "SECRET"}})
	login := LoginOf(root, oc, os.Getenv)
	if !login.SignedIn() || login.Provider != "anthropic" || Kind(oc, login) != KindOpenCode {
		t.Fatalf("opencode login: %+v", login)
	}
	l, err := LaunchFor(root, oc, "", false, os.Getenv)
	if err != nil || envOf(l)["XDG_DATA_HOME"] != Dir(root, oc.ID) {
		t.Fatalf("opencode launch: %+v %v", l, err)
	}
	args, _, _, _ := LoginCommand(oc, Dir(root, oc.ID), "", "")
	if strings.Join(args, " ") != "auth login" {
		t.Fatalf("opencode login args: %v", args)
	}
}

func TestOpenCodeDBSignInAndSignOut(t *testing.T) {
	root := t.TempDir()
	oc := Account{ID: "ma_00000000c5", Label: "oc-db", Harness: HarnessOpenCode, Method: MethodSubscription}
	ocDir := filepath.Join(Dir(root, oc.ID), "opencode")
	if err := os.MkdirAll(ocDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(ocDir, "auth.json"), map[string]any{
		"anthropic": map[string]any{"type": "api", "key": "SECRET-KEY"},
	})
	dbPath := filepath.Join(ocDir, "opencode.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL;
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
		INSERT INTO credential VALUES ('c1', 'google-ai-plan', 'oauth@example.com', '{"access":"SECRET"}', NULL, NULL, 1, 1, 1);`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	// Ensure -wal and -shm sidecars exist so SignOut cleans all three.
	_ = os.WriteFile(dbPath+"-wal", []byte("wal"), 0o600)
	_ = os.WriteFile(dbPath+"-shm", []byte("shm"), 0o600)

	login := LoginOf(root, oc, os.Getenv)
	if !login.SignedIn() || login.Method != "opencode" || login.Email != "oauth@example.com" ||
		login.Provider != "anthropic, google-ai-plan" || Kind(oc, login) != KindOpenCode {
		t.Fatalf("opencode db login: %+v kind=%q", login, Kind(oc, login))
	}

	// Host OpenCode account must never be wiped by SignOut.
	hostAcct := Account{ID: "ma_00000000c6", Label: "Server sign-in (OpenCode)", Harness: HarnessOpenCode,
		Method: MethodSubscription, Host: true, ConfigDir: Dir(root, oc.ID)}
	if err := SignOut(root, hostAcct); err == nil {
		t.Fatal("expected SignOut to refuse host entry")
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("host SignOut touched opencode.db: %v", err)
	}

	// Non-host account SignOut removes auth.json and opencode.db (+ -wal/-shm).
	if err := SignOut(root, oc); err != nil {
		t.Fatalf("signout: %v", err)
	}
	for _, rel := range []string{"auth.json", "opencode.db", "opencode.db-wal", "opencode.db-shm"} {
		if _, err := os.Stat(filepath.Join(ocDir, rel)); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed after SignOut, stat err=%v", rel, err)
		}
	}
	if after := LoginOf(root, oc, os.Getenv); after.SignedIn() {
		t.Fatalf("expected signed out after SignOut: %+v", after)
	}
}

func TestDiscoverModels(t *testing.T) {
	old := HTTPGet
	t.Cleanup(func() { HTTPGet = old })
	var seen []string
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		seen = append(seen, raw+" proxy="+proxy)
		switch {
		case strings.Contains(raw, "gem.example/v1beta/models"):
			for _, h := range headers {
				if h[0] == "x-goog-api-key" && h[1] != "sk-gem" {
					return 401, nil, nil
				}
			}
			return 200, []byte(`{"models":[{"name":"models/gemini-4-neon","displayName":"Gemini 4 Neon","supportedGenerationMethods":["generateContent"]},` +
				`{"name":"models/text-embedding-9","supportedGenerationMethods":["embedContent"]}]}`), nil
		case strings.Contains(raw, "wrong.example"):
			return 403, []byte(`{"error":{"message":"API key group platform is not gemini (key sk-gem)"}}`), nil
		case strings.Contains(raw, "oai.example/v1/models"):
			return 200, []byte(`{"data":[{"id":"gpt-6"},{"id":"gpt-5.6-sol"}]}`), nil
		}
		return 404, []byte("<html>no</html>"), nil
	}
	env := func(k string) string { return map[string]string{"G": "sk-gem", "O": "sk-oai"}[k] }
	d := Data{Proxy: "http://127.0.0.1:9"}
	gem := Account{ID: "ma_00000000d1", Harness: HarnessGemini, Method: MethodAPIKey, KeyEnv: "G", BaseURL: "https://gem.example"}
	ml := RefreshModels(d, gem, env)
	if ml.Error != "" || len(ml.Models) != 1 || ml.Models[0].ID != "gemini-4-neon" {
		t.Fatalf("gemini list: %+v", ml)
	}
	if !strings.Contains(seen[0], "proxy=http://127.0.0.1:9") {
		t.Fatalf("the account's proxy: %v", seen)
	}
	if got, ok := CachedModels(gem); !ok || len(got.Models) != 1 {
		t.Fatal("kept per account")
	}
	if _, ok := CachedModels(Account{ID: gem.ID, Harness: HarnessGemini, Method: MethodAPIKey, KeyEnv: "G", BaseURL: "https://other.example"}); ok {
		t.Fatal("a changed base URL needs a new list")
	}
	wrong := Account{ID: "ma_00000000d2", Harness: HarnessGemini, Method: MethodAPIKey, KeyEnv: "G", BaseURL: "https://wrong.example"}
	ml = RefreshModels(d, wrong, env)
	if !strings.Contains(ml.Error, "API key group platform is not gemini") || strings.Contains(ml.Error, "sk-gem") {
		t.Fatalf("relay refusal: %q", ml.Error)
	}
	if p := ModelsProblem(ml); p == nil || p.Code != ProblemRelayPlatform || p.Message != "API key group platform is not gemini" {
		t.Fatalf("relay problem: %+v", p)
	}
	oai := Account{ID: "ma_00000000d3", Harness: HarnessCodex, Method: MethodAPIKey, KeyEnv: "O", BaseURL: "https://oai.example/v1", Proxy: ProxyDirect}
	ml = RefreshModels(d, oai, env)
	if len(ml.Models) != 2 || ml.Models[0].ID != "gpt-5.6-sol" {
		t.Fatalf("openai list: %+v", ml)
	}
	pub := ModelsPublic(Account{Models: []string{"gpt-7-preview"}}, ml)
	if pub.Value("replace") != true || len(pub.Value("extra").([]any)) != 1 {
		t.Fatalf("public: %v", pub)
	}
	missing := RefreshModels(d, Account{ID: "ma_00000000d4", Harness: HarnessClaude, Method: MethodAPIKey, KeyEnv: "NONE"}, env)
	if !strings.Contains(missing.Error, "NONE") {
		t.Fatalf("missing key: %+v", missing)
	}
	if ListsModels(Account{Harness: HarnessGemini, Method: MethodSubscription}) || ListsModels(Account{Harness: HarnessCursor, Method: MethodAPIKey}) {
		t.Fatal("only API-key accounts of a harness with a model API")
	}
}

func TestProblemOf(t *testing.T) {
	boxed := "\x1b[31m│ This client is no longer supported for Gemini Code Assist for │\n│ individuals. To continue using Gemini, please migrate to the Antigravity │\n│ suite. │\x1b[0m"
	p := ProblemOf(boxed, "login")
	if p == nil || p.Code != ProblemGoogleRetired || !strings.Contains(p.Message, "no longer supported for Gemini Code Assist for individuals") ||
		!strings.Contains(p.Message, "Antigravity") {
		t.Fatalf("google retired: %+v", p)
	}
	// A Windows terminal moves the cursor instead of writing the line break.
	conpty := "This client is no longer supported for Gemini Code Assist for\x1b[4;2Hindividuals.\x1b[5X"
	if p := ProblemOf(conpty, "login"); p == nil || p.Code != ProblemGoogleRetired {
		t.Fatalf("cursor moves: %+v", p)
	}
	piped := " | This client is no longer supported for Gemini Code Assist for |\r\n | individuals. To continue using Gemini, please migrate to the  |\r\n | Antigravity suite. |"
	if p := ProblemOf(piped, "login"); p == nil || p.Code != ProblemGoogleRetired || strings.Contains(p.Message, "|") {
		t.Fatalf("ascii box: %+v", p)
	}
	if p := ProblemOf("HTTP 403: API key group platform is not gemini", "session"); p == nil || p.Code != ProblemRelayPlatform {
		t.Fatalf("relay: %+v", p)
	}
	if ProblemOf("usage limit reached", "session") != nil || ProblemOf("", "x") != nil {
		t.Fatal("other errors are not account problems")
	}
	NoteProblem("ma_00000000e1", &Problem{Code: ProblemGoogleRetired, At: "2026-01-02T00:00:00Z"})
	if got := Newest(&Problem{Code: "a", At: "2026-01-01T00:00:00Z"}, NotedProblem("ma_00000000e1"), nil); got.Code != ProblemGoogleRetired {
		t.Fatalf("newest: %+v", got)
	}
	NoteProblem("ma_00000000e1", nil)
	if NotedProblem("ma_00000000e1") != nil {
		t.Fatal("forgotten")
	}
}
