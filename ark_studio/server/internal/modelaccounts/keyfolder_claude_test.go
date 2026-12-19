// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

const claudeRelayBase = "https://claude-relay.example.test"

// claudeKeyFolderEnv is a Claude Code folder with Claude.ai credentials and
// a settings.json env key (envName) behind claudeRelayBase.
func claudeKeyFolderEnv(t *testing.T, envName string) (Account, string) {
	t.Helper()
	a, _, _ := keyFolderEnv(t) // test environment and cleanup only
	dir := filepath.Join(filepath.Dir(a.ConfigDir), "claude-"+strings.ToLower(envName))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(".credentials.json", `{"claudeAiOauth":{"accessToken":"at-oauth","refreshToken":"rt","subscriptionType":"max"}}`)
	if envName != "" {
		writeFile("settings.json", `{"env":{"`+envName+`":"`+keyFolderSecret+`","ANTHROPIC_BASE_URL":"`+claudeRelayBase+`/"}}`)
	}
	id := map[string]string{"ANTHROPIC_AUTH_TOKEN": "ma_cltok001", "ANTHROPIC_API_KEY": "ma_clkey001"}[envName]
	if id == "" {
		id = "ma_cloau001"
	}
	return Account{ID: id, Label: "Claude relay",
		Harness: HarnessClaude, Method: MethodSubscription, ConfigDir: dir}, dir
}

func claudeModelsVia(t *testing.T, a Account) ([]string, [][2]string) {
	t.Helper()
	var urls []string
	var hdrs [][2]string
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		urls = append(urls, raw)
		hdrs = append(hdrs, headers...)
		return 200, []byte(`{"data":[{"id":"claude-opus-5-5","display_name":"Claude Opus 5.5"},{"id":"claude-sonnet-5-5"}]}`), nil
	}
	ml := RefreshModels(Data{}, a, nil)
	if ml.Error != "" || strings.Join(modelIDs(ml), ",") != "claude-opus-5-5,claude-sonnet-5-5" {
		t.Fatalf("models = %+v", ml)
	}
	assertNoSecret(t, "models", ModelsPublic(a, ml))
	return urls, hdrs
}

func header(hdrs [][2]string, name string) string {
	for _, h := range hdrs {
		if strings.EqualFold(h[0], name) {
			return h[1]
		}
	}
	return ""
}

func TestClaudeKeyFolderAuthToken(t *testing.T) {
	a, dir := claudeKeyFolderEnv(t, "ANTHROPIC_AUTH_TOKEN")
	if !IsKeyFolder(a) || KeyFolderBaseURL(a) != claudeRelayBase || !ListsModels(a) {
		t.Fatalf("not a key folder: %v %q", IsKeyFolder(a), KeyFolderBaseURL(a))
	}
	l := LoginOf(Root(), a, nil)
	if Kind(a, l) != KindAPIKey || l.BaseURLOf(a) != claudeRelayBase {
		t.Fatalf("kind=%q base=%q", Kind(a, l), l.BaseURLOf(a))
	}
	urls, hdrs := claudeModelsVia(t, a)
	if len(urls) != 1 || urls[0] != claudeRelayBase+"/v1/models?limit=1000" {
		t.Fatalf("urls = %v", urls)
	}
	if header(hdrs, "Authorization") != "Bearer "+keyFolderSecret || header(hdrs, "x-api-key") != "" ||
		header(hdrs, "anthropic-version") == "" {
		t.Fatal("auth token not sent as Bearer with anthropic-version")
	}
	// The relay probe chain, not the Claude.ai usage probe.
	if p, _, ok := matchQuotaProber(a); !ok || p.Name() != "custom_relay" {
		t.Fatalf("prober = %v", p)
	}
	rec := &recordedGet{}
	QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		rec.add(raw, headers)
		return 404, nil, nil
	}
	q, ok := RefreshAccountQuota(Data{}, a, Root(), nil)
	if !ok || q.ProbeState != ProbeStateUnsupported {
		t.Fatalf("quota = %+v", q)
	}
	for _, u := range rec.list() {
		if strings.Contains(u, "anthropic.com") || !strings.HasPrefix(u, claudeRelayBase+"/") {
			t.Fatalf("probed %s", u)
		}
	}
	pub := LoginOf(Root(), a, nil).Public(a)
	if pub.Value("kind") != KindAPIKey || pub.Value("base_url") != claudeRelayBase {
		t.Fatalf("public = %s", pyjson.Dumps(pub))
	}
	assertNoSecret(t, "login/quota", pub, a.Public(), q.Error, QuotaPublicFor(a, q, true, nil, q.At))
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeKeyFolderAPIKey(t *testing.T) {
	a, _ := claudeKeyFolderEnv(t, "ANTHROPIC_API_KEY")
	if !IsKeyFolder(a) {
		t.Fatal("not a key folder")
	}
	_, hdrs := claudeModelsVia(t, a)
	if header(hdrs, "x-api-key") != keyFolderSecret || header(hdrs, "Authorization") != "" {
		t.Fatal("API key not sent as x-api-key")
	}
}

func TestClaudeAIFolderUnchanged(t *testing.T) {
	a, dir := claudeKeyFolderEnv(t, "")
	// A malformed settings.json is harmless.
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"env": {`), 0o600); err != nil {
		t.Fatal(err)
	}
	if IsKeyFolder(a) || ListsModels(a) {
		t.Fatal("a Claude.ai folder is not a key folder")
	}
	if k := Kind(a, LoginOf(Root(), a, nil)); k != KindClaude {
		t.Fatalf("kind = %q", k)
	}
	if p, _, ok := matchQuotaProber(a); !ok || p.Name() != "claude_oauth" {
		t.Fatalf("prober = %v", p)
	}
}

func TestClaudeKeyFolderErrorsHideKey(t *testing.T) {
	a, dir := claudeKeyFolderEnv(t, "ANTHROPIC_AUTH_TOKEN")
	HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 401, []byte(`{"error":{"message":"bad token ` + keyFolderSecret + `"}}`), nil
	}
	ml := RefreshModels(Data{}, a, nil)
	if ml.Error == "" {
		t.Fatal("expected an error")
	}
	assertNoSecret(t, "model error", ml.Error, ModelsPublic(a, ml))
	// The cache follows settings.json: removing the key ends the key folder.
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"env":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if IsKeyFolder(a) {
		t.Fatal("key folder survived removing the settings.json key")
	}
}
