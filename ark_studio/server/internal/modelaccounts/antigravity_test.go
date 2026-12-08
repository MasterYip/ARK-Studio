// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAntigravityLaunch(t *testing.T) {
	root := t.TempDir()
	env := map[string]string{"MY_GEMINI_KEY": "AIzaTestOnly"}
	getenv := func(k string) string { return env[k] }

	// A Google sign-in folder: refused until it holds the token file.
	sub := Account{ID: "ma_a9e000001", Label: "Personal", Harness: HarnessAntigravity, Method: MethodSubscription}
	l := &Launch{Harness: sub.Harness, Method: sub.Method, Subscription: true}
	if err := AntigravityLaunch(l, root, sub, getenv); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("signed out: %v", err)
	}
	dir := Dir(root, sub.ID)
	if err := os.MkdirAll(filepath.Join(dir, "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "antigravity-cli", "antigravity-oauth-token"), []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}
	l = &Launch{Harness: sub.Harness, Method: sub.Method, Subscription: true}
	if err := AntigravityLaunch(l, root, sub, getenv); err != nil {
		t.Fatal(err)
	}
	if l.ConfigDir != dir || len(l.Env) != 1 || l.Env[0] != [2]string{"AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "1"} ||
		!contains(l.Unset, "GEMINI_API_KEY") {
		t.Fatalf("sign-in launch: %+v", l)
	}
	if !AntigravityLoginOf(dir).SignedIn() || AntigravityLoginOf("").SignedIn() {
		t.Fatal("login state")
	}

	// An API-key account: the key under GEMINI_API_KEY, no folder.
	key := Account{ID: "ma_a9e000002", Label: "Key", Harness: HarnessAntigravity, Method: MethodAPIKey, KeyEnv: "MY_GEMINI_KEY"}
	l = &Launch{Harness: key.Harness, Method: key.Method}
	if err := AntigravityLaunch(l, root, key, getenv); err != nil {
		t.Fatal(err)
	}
	if l.ConfigDir != "" || len(l.Env) != 1 || l.Env[0] != [2]string{"GEMINI_API_KEY", "AIzaTestOnly"} ||
		!contains(l.Unset, "MY_GEMINI_KEY") || !contains(l.Unset, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE") {
		t.Fatalf("key launch: %+v", l)
	}
	delete(env, "MY_GEMINI_KEY")
	if err := AntigravityLaunch(&Launch{}, root, key, getenv); err == nil || !strings.Contains(err.Error(), "MY_GEMINI_KEY") {
		t.Fatalf("missing key: %v", err)
	}
}

func TestAntigravityLoginCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ma_a9e000001")
	args, env, unset := AntigravityLoginCommand(dir, true)
	if strings.Join(args, " ") != "acp --login --gemini_dir="+filepath.Clean(dir) {
		t.Fatalf("args %q", args)
	}
	if !contains(env, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1") || !contains(unset, "GEMINI_API_KEY") {
		t.Fatalf("env %q unset %q", env, unset)
	}
	if got := AntigravitySignInFiles; len(got) != 1 || got[0] != "antigravity-cli/antigravity-oauth-token" {
		t.Fatalf("sign-in files %q", got)
	}
}

func TestAntigravityRegistered(t *testing.T) {
	if !Supports(HarnessAntigravity) || ProgramOf(HarnessAntigravity) != "agy" || ProgramOf(HarnessCodex) != "codex" {
		t.Fatal("antigravity is a harness with accounts, run as agy")
	}
	root := t.TempDir()
	getenv := func(k string) string { return map[string]string{"TEAM_GEMINI": "AIzaTestOnly"}[k] }

	// A Google sign-in folder through LaunchFor: --gemini_dir (no *_HOME
	// variable), file token storage, the proxy.
	sub, err := Normalize(Account{ID: "ma_a9e000003", Label: "Google", Harness: HarnessAntigravity, Method: MethodSubscription})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LaunchFor(root, sub, "", false, getenv); err == nil {
		t.Fatal("a folder without a sign-in launches")
	}
	dir := Dir(root, sub.ID)
	writeJSON(t, filepath.Join(dir, "antigravity-cli", "antigravity-oauth-token"), map[string]any{"t": 1})
	l, err := LaunchFor(root, sub, "http://127.0.0.1:7890", false, getenv)
	if err != nil {
		t.Fatal(err)
	}
	env := envOf(l)
	if l.ConfigDir != dir || env["AGY_CLI_FORCE_FILE_TOKEN_STORAGE"] != "1" || env["HTTPS_PROXY"] != "http://127.0.0.1:7890" || env[""] != "" {
		t.Fatalf("sign-in launch: %+v", l)
	}
	if lo := LoginOf(root, sub, getenv); !lo.Ready(sub) || Kind(sub, lo) != KindGoogle {
		t.Fatalf("login: %+v", lo)
	}
	if _, err := LaunchFor(root, sub, "", true, getenv); err == nil {
		t.Fatal("an isolated session gets the sign-in folder")
	}
	if err := SignOut(root, sub); err != nil || LoginOf(root, sub, getenv).SignedIn() {
		t.Fatalf("sign out: %v", err)
	}

	// The login terminal: agy acp --login with the folder as an argument.
	args, lenv, unset, err := LoginCommand(sub, dir, "", "http://127.0.0.1:7890")
	if err != nil || strings.Join(args, " ") != "acp --login --gemini_dir="+filepath.Clean(dir) ||
		!has(lenv, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1") || !has(lenv, "HTTPS_PROXY=http://127.0.0.1:7890") ||
		!has(unset, "GEMINI_API_KEY") {
		t.Fatalf("login: %q %q %q %v", args, lenv, unset, err)
	}
	for _, kv := range lenv {
		if strings.HasPrefix(kv, "=") {
			t.Fatalf("empty variable name in %q", lenv)
		}
	}

	// An API-key account: GEMINI_API_KEY + optional GOOGLE_GEMINI_BASE_URL; models from agy.
	key, err := Normalize(Account{ID: "ma_a9e000004", Label: "Key", Harness: HarnessAntigravity, Method: MethodAPIKey,
		KeyEnv: "TEAM_GEMINI", BaseURL: "https://relay.example"})
	if err != nil || key.BaseURL != "https://relay.example" {
		t.Fatalf("key account: %+v %v", key, err)
	}
	l, err = LaunchFor(root, key, "", false, getenv)
	if err != nil || envOf(l)["GEMINI_API_KEY"] != "AIzaTestOnly" || envOf(l)["GOOGLE_GEMINI_BASE_URL"] != "https://relay.example" || l.ConfigDir != "" {
		t.Fatalf("key launch: %+v %v", l, err)
	}
	old := AgyModels
	defer func() { AgyModels = old }()
	var gotKey string
	AgyModels = func(k, proxy string, direct bool) ([]ListedModel, string) {
		gotKey = k
		return []ListedModel{{ID: "gemini-3.8-flash-high", Label: "Gemini 3.8 Flash (High)"}}, ""
	}
	if !ListsModels(key) || ListsModels(sub) {
		t.Fatal("only the key account lists models")
	}
	ml := RefreshModels(Data{}, key, getenv)
	if ml.Error != "" || len(ml.Models) != 1 || ml.Models[0].ID != "gemini-3.8-flash-high" || gotKey != "AIzaTestOnly" {
		t.Fatalf("models: %+v key=%q", ml, gotKey)
	}
	ForgetModels(key.ID)
}
