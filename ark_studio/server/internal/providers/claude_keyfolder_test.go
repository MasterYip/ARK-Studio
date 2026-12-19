// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

const claudeFolderSecret = "sk-ant-TOPSECRET-claude-0123456789abcdef"

func writeClaudeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const claudeOAuthCreds = `{"claudeAiOauth":{"accessToken":"at-TOPSECRET-oauth","refreshToken":"rt-x","subscriptionType":"max","expiresAt":4102444800000}}`

func TestClaudeLoginSettingsEnvKey(t *testing.T) {
	cases := []struct {
		name, env, kind string
	}{
		{"auth token", `"ANTHROPIC_AUTH_TOKEN":"` + claudeFolderSecret + `"`, ClaudeKeyAuthToken},
		{"api key", `"ANTHROPIC_API_KEY":"` + claudeFolderSecret + `"`, ClaudeKeyAPIKey},
		// Claude Code: the auth token wins over an API key.
		{"both", `"ANTHROPIC_API_KEY":"other-key","ANTHROPIC_AUTH_TOKEN":"` + claudeFolderSecret + `"`, ClaudeKeyAuthToken},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			// Claude.ai credentials too: the env key still wins.
			writeClaudeFile(t, dir, ".credentials.json", claudeOAuthCreds)
			writeClaudeFile(t, dir, ".claude.json", `{"oauthAccount":{"emailAddress":"a@b.c","organizationName":"Org"}}`)
			writeClaudeFile(t, dir, "settings.json", `{"model":"opus","env":{`+c.env+
				`,"ANTHROPIC_BASE_URL":"https://relay.example.test/"}}`)
			info := ClaudeLogin(dir, filepath.Join(dir, ".claude.json"))
			if info.State != LoginSignedIn || info.Method != "api_key" || !info.APIKey() ||
				info.BaseURL != "https://relay.example.test" || info.Plan != "" || info.Email != "" {
				t.Fatalf("login = %+v", info)
			}
			key, kind, base := ClaudeFolderKey(dir)
			if key != claudeFolderSecret || kind != c.kind || base != "https://relay.example.test" {
				t.Fatalf("folder key: kind=%q base=%q key ok=%v", kind, base, key == claudeFolderSecret)
			}
			if text := string(pyjson.Dumps(info.Public())); strings.Contains(text, "TOPSECRET") || strings.Contains(text, "auth_token") {
				t.Fatalf("public login leaks: %s", text)
			}
		})
	}
}

func TestClaudeLoginOAuthOnlyUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeClaudeFile(t, dir, ".credentials.json", claudeOAuthCreds)
	// A settings.json without a key (only a base URL) changes nothing.
	writeClaudeFile(t, dir, "settings.json", `{"env":{"ANTHROPIC_BASE_URL":"https://relay.example.test","ANTHROPIC_AUTH_TOKEN":"  "}}`)
	info := ClaudeLogin(dir, "")
	if info.Method != "claude_ai" || info.State != LoginSignedIn || info.Plan != "max" || info.BaseURL != "" {
		t.Fatalf("login = %+v", info)
	}
	if key, kind, base := ClaudeFolderKey(dir); key != "" || kind != "" || base != "" {
		t.Fatal("Claude.ai folder has no folder key")
	}
}

func TestClaudeLoginMalformedSettings(t *testing.T) {
	for _, body := range []string{`{not json`, `[]`, `{"env":"x"}`, `{"env":{"ANTHROPIC_AUTH_TOKEN":42}}`, ``} {
		dir := t.TempDir()
		writeClaudeFile(t, dir, ".credentials.json", claudeOAuthCreds)
		writeClaudeFile(t, dir, "settings.json", body)
		if info := ClaudeLogin(dir, ""); info.Method != "claude_ai" || info.State != LoginSignedIn {
			t.Fatalf("%q: login = %+v", body, info)
		}
		if key, _, _ := ClaudeFolderKey(dir); key != "" {
			t.Fatalf("%q: unexpected key", body)
		}
	}
	// No credentials at all: still signed out.
	dir := t.TempDir()
	writeClaudeFile(t, dir, "settings.json", `{"env":{}}`)
	if info := ClaudeLogin(dir, ""); info.State != LoginSignedOut {
		t.Fatalf("login = %+v", info)
	}
}

func TestClaudeFolderKeyBaseURL(t *testing.T) {
	dir := t.TempDir()
	// Official API: no base URL.
	writeClaudeFile(t, dir, "settings.json", `{"env":{"ANTHROPIC_API_KEY":"`+claudeFolderSecret+`"}}`)
	if key, kind, base := ClaudeFolderKey(dir); key == "" || kind != ClaudeKeyAPIKey || base != "" {
		t.Fatalf("kind=%q base=%q", kind, base)
	}
	// An unusable relay URL: no key, so it is never sent to Anthropic instead.
	writeClaudeFile(t, dir, "settings.json", `{"env":{"ANTHROPIC_AUTH_TOKEN":"`+claudeFolderSecret+`","ANTHROPIC_BASE_URL":"https://u:p@relay.example.test"}}`)
	if key, _, _ := ClaudeFolderKey(dir); key != "" {
		t.Fatal("key returned for an unusable relay URL")
	}
	if info := ClaudeLogin(dir, ""); info.Method != "api_key" || info.BaseURL != "https://relay.example.test" {
		t.Fatalf("login = %+v", info)
	}
}
