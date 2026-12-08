// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestCodexLoginReadsOnlyDisplayClaims(t *testing.T) {
	dir := t.TempDir()
	if got := CodexLogin(dir); got.State != LoginSignedOut {
		t.Fatalf("empty: %+v", got)
	}
	payload := base64.RawURLEncoding.EncodeToString([]byte(
		`{"email":"a@example.com","https://api.openai.com/auth":{"chatgpt_plan_type":"pro"}}`))
	auth := `{"tokens":{"id_token":"h.` + payload + `.s","access_token":"SECRET-access-0123456789abcdefghij","refresh_token":"SECRET-r"},"last_refresh":"2026-11-29T10:00:00Z"}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
	got := CodexLogin(dir)
	if got.State != LoginSignedIn || got.Method != "chatgpt" || got.Email != "a@example.com" || got.Plan != "pro" ||
		got.RefreshedAt != "2026-11-29T10:00:00Z" {
		t.Fatalf("login: %+v", got)
	}
	if s := string(pyjson.Dumps(got.Public())); strings.Contains(s, "SECRET") {
		t.Fatalf("secret leaked: %s", s)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"OPENAI_API_KEY":"sk-SECRET-0123456789abcdefghijkl"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := CodexLogin(dir); got.State != LoginSignedIn || got.Method != "api_key" || got.Email != "" {
		t.Fatalf("stored key: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := CodexLogin(dir); got.State != LoginUnreadable {
		t.Fatalf("broken: %+v", got)
	}
}

func TestClaudeLogin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"),
		[]byte(`{"claudeAiOauth":{"accessToken":"SECRET-a","expiresAt":1000,"subscriptionType":"pro"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ClaudeLogin(dir, filepath.Join(dir, ".claude.json"))
	if got.State != LoginExpired || got.Plan != "pro" {
		t.Fatalf("expired access token without refresh: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"),
		[]byte(`{"claudeAiOauth":{"accessToken":"SECRET-a","refreshToken":"SECRET-r","expiresAt":1000}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"b@example.com"}}`), 0o600)
	got = ClaudeLogin(dir, filepath.Join(dir, ".claude.json"))
	if got.State != LoginSignedIn || got.Email != "b@example.com" || strings.Contains(string(pyjson.Dumps(got.Public())), "SECRET") {
		t.Fatalf("login: %+v", got)
	}
	home := t.TempDir()
	if ClaudeAccountFile(filepath.Join(home, ".claude"), home) != filepath.Join(home, ".claude.json") ||
		ClaudeAccountFile(dir, home) != filepath.Join(dir, ".claude.json") {
		t.Fatal("account file")
	}
}

func TestRateLimits(t *testing.T) {
	home := t.TempDir()
	day := filepath.Join(home, "sessions", "2026", "11", "30")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(home, "sessions", "2026", "11", "29"), 0o755)
	lines := `{"timestamp":"2026-11-30T09:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":10,"window_minutes":300,"resets_in_seconds":600}}}}
{"timestamp":"2026-11-30T09:30:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":42.25,"window_minutes":300,"resets_at":1764500000},"secondary":{"used_percent":7,"window_minutes":10080}}}}
{"timestamp":"2026-11-30T09:31:00Z","type":"response_item","payload":{"type":"message"}}
`
	if err := os.WriteFile(filepath.Join(day, "rollout-x.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	rl := CodexHomeRateLimits(home)
	if rl == nil {
		t.Fatal("no limits")
	}
	windows := rl.Value("windows").([]any)
	first := windows[0].(*pyjson.Object)
	if rl.Value("at") != "2026-11-30T09:30:00Z" || len(windows) != 2 || first.Value("used_percent") != 42.3 ||
		first.Value("window_minutes") != int64(300) || first.Value("resets_at") == "" {
		t.Fatalf("codex limits: %s", pyjson.Dumps(rl))
	}
	if CodexHomeRateLimits(t.TempDir()) != nil {
		t.Fatal("empty home")
	}
	ev, _ := pyjson.LoadsObject(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","rateLimitType":"five_hour","resetsAt":1764500000,"utilization":0.91}}`)
	c := RateLimitsFromEvent(ev, "2026-11-30T10:00:00Z")
	cw := c.Value("windows").([]any)[0].(*pyjson.Object)
	if c.Value("source") != "claude" || c.Value("status") != "allowed_warning" || cw.Value("used_percent") != 91.0 ||
		cw.Value("name") != "five_hour" {
		t.Fatalf("claude limits: %s", pyjson.Dumps(c))
	}
	other, _ := pyjson.LoadsObject(`{"type":"turn.completed","usage":{"input_tokens":1}}`)
	if RateLimitsFromEvent(other, "") != nil {
		t.Fatal("no limits in a usage event")
	}
}

// `codex login status`: auth_mode decides; without it a stored key wins.
// A relay in config.toml is named with its base URL, never its key.
func TestCodexLoginModeAndRelay(t *testing.T) {
	dir := t.TempDir()
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"a@example.com"}`))
	tokens := `{"id_token":"h.` + payload + `.s","access_token":"SECRET-a"}`
	cases := []struct{ auth, method, email string }{
		{`{"OPENAI_API_KEY":"sk-SECRET-0123456789abcdefghij","tokens":null}`, "api_key", ""},
		{`{"auth_mode":"apikey","OPENAI_API_KEY":"sk-SECRET-0123456789abcdefghij","tokens":` + tokens + `}`, "api_key", ""},
		{`{"OPENAI_API_KEY":"sk-SECRET-0123456789abcdefghij","tokens":` + tokens + `}`, "api_key", ""},
		{`{"auth_mode":"chatgpt","OPENAI_API_KEY":"sk-SECRET-0123456789abcdefghij","tokens":` + tokens + `}`, "chatgpt", "a@example.com"},
		{`{"OPENAI_API_KEY":null,"tokens":` + tokens + `}`, "chatgpt", "a@example.com"},
	}
	for i, c := range cases {
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(c.auth), 0o600); err != nil {
			t.Fatal(err)
		}
		got := CodexLogin(dir)
		if got.State != LoginSignedIn || got.Method != c.method || got.Email != c.email || got.APIKey() != (c.method == "api_key") {
			t.Errorf("case %d: %+v", i, got)
		}
	}
	if got := CodexLogin(dir); got.Provider != "" || got.BaseURL != "" {
		t.Fatalf("no config.toml: %+v", got)
	}
	toml := "model_provider = \"relay\"\n[model_providers.relay]\nbase_url = \"https://user:SECRET@relay.example/v1/?k=SECRET#x\"\nenv_key = \"RELAY_KEY\"\n"
	_ = os.WriteFile(filepath.Join(dir, "config.toml"), []byte(toml), 0o600)
	got := CodexLogin(dir)
	if got.Provider != "relay" || got.BaseURL != "https://relay.example/v1" || strings.Contains(string(pyjson.Dumps(got.Public())), "SECRET") {
		t.Fatalf("relay: %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "config.toml"), []byte("model_provider = \"openai\"\n"), 0o600)
	if got := CodexLogin(dir); got.Provider != "" {
		t.Fatalf("openai is not a relay: %+v", got)
	}
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	if DefaultConfigDir("codex", home) != "~/.codex" || DefaultConfigDir("echo", home) != "" {
		t.Fatal("default folder")
	}
}

func TestGeminiAndOpenCodeLogin(t *testing.T) {
	dir := t.TempDir()
	if got := GeminiLogin(dir); got.State != LoginSignedOut {
		t.Fatalf("empty: %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "google_accounts.json"), []byte(`{"active":"person@example.com","old":[]}`), 0o600)
	if got := GeminiLogin(dir); got.State != LoginSignedOut || got.Email != "" {
		t.Fatalf("an e-mail without a login: %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "oauth_creds.json"), []byte(`{"access_token":"ya29.SECRET","expiry_date":1000}`), 0o600)
	if got := GeminiLogin(dir); got.State != LoginExpired || got.Email != "person@example.com" {
		t.Fatalf("expired without refresh token: %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "oauth_creds.json"), []byte(`{"access_token":"ya29.SECRET","refresh_token":"1//SECRET","expiry_date":1000}`), 0o600)
	got := GeminiLogin(dir)
	if got.State != LoginSignedIn || got.Method != "google" || strings.Contains(string(pyjson.Dumps(got.Public())), "SECRET") {
		t.Fatalf("signed in: %+v", got)
	}
	keyDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(keyDir, ".env"), []byte("GEMINI_API_KEY=abc"), 0o600)
	if got := GeminiLogin(keyDir); got.State != LoginSignedIn || !got.APIKey() {
		t.Fatalf(".env key: %+v", got)
	}
	data := t.TempDir()
	_ = os.MkdirAll(filepath.Join(data, "opencode"), 0o700)
	_ = os.WriteFile(filepath.Join(data, "opencode", "auth.json"), []byte(`{"openai":{"type":"api","key":"SECRET"},"deepseek":{"type":"api","key":"SECRET"}}`), 0o600)
	got = OpenCodeLogin(data)
	if got.State != LoginSignedIn || got.Method != "api_key" || got.Provider != "deepseek, openai" {
		t.Fatalf("opencode keys: %+v", got)
	}
}
