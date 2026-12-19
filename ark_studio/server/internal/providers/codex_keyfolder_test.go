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

func TestCodexFolderKey(t *testing.T) {
	dir := t.TempDir()
	secret := "sk-relay-SECRET0123456789"
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("auth.json", `{"OPENAI_API_KEY":"`+secret+`"}`)
	write("config.toml", "model_provider = \"OpenAI\"\n[model_providers.OpenAI]\nbase_url = \"https://relay.example/v1/\"\n")
	key, base := CodexFolderKey(dir)
	if key != secret || base != "https://relay.example/v1" {
		t.Fatalf("key ok=%v base=%q", key == secret, base)
	}
	if strings.Contains(string(pyjson.Dumps(CodexLogin(dir).Public())), secret) {
		t.Fatal("login public leaks the key")
	}
	// Credentials in the URL are not used.
	write("config.toml", "model_provider = \"r\"\n[model_providers.r]\nbase_url = \"https://u:p@relay.example/v1\"\n")
	if _, base := CodexFolderKey(dir); base != "" {
		t.Fatalf("base with user info = %q", base)
	}
	// OpenAI itself: a key, no relay.
	write("config.toml", "model = \"gpt-5\"\n")
	if key, base := CodexFolderKey(dir); key != secret || base != "" {
		t.Fatalf("openai base = %q", base)
	}
	// A ChatGPT sign-in has no folder key.
	write("auth.json", `{"OPENAI_API_KEY":null,"tokens":{"id_token":"a.b.c","access_token":"x"}}`)
	if key, _ := CodexFolderKey(dir); key != "" {
		t.Fatal("ChatGPT folder returned a key")
	}
}

func TestInstalledVersion(t *testing.T) {
	if got := versionNumber("codex-cli 0.172.0"); got != "0.172.0" {
		t.Fatalf("version = %q", got)
	}
	c := &Catalog{}
	c.cached = pyjson.NewObject("providers", []any{
		pyjson.NewObject("id", "claude", "version", "2.1.0 (Claude Code)"),
		pyjson.NewObject("id", "codex", "version", "codex-cli 0.172.0"),
	})
	if got := c.InstalledVersion("codex"); got != "0.172.0" {
		t.Fatalf("snapshot version = %q", got)
	}
	if got := c.InstalledVersion("not-a-cli"); got != "" {
		t.Fatalf("unknown = %q", got)
	}
	var nilCatalog *Catalog
	if nilCatalog.InstalledVersion("codex") != "" {
		t.Fatal("nil catalog")
	}
}
