// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

func TestContinueSessionSwitchesAccountOnSamePlatform(t *testing.T) {
	m, report := agyManager(t)
	h := &Hooks{
		ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
			if id == "ma_one" {
				return &modelaccounts.Launch{ID: id, Label: "Account One", Harness: platform, Method: modelaccounts.MethodSubscription,
					Subscription: true, ConfigDir: "/acc/ma_one"}, nil
			}
			if id == "ma_two" {
				return &modelaccounts.Launch{ID: id, Label: "Account Two", Harness: platform, Method: modelaccounts.MethodAPIKey,
					Env: [][2]string{{"GEMINI_API_KEY", "AIzaSecondKey"}}}, nil
			}
			return nil, nil
		},
	}
	s, err := m.Start(h, pyjson.NewObject(
		"platform", PlatformAntigravity,
		"prompt", "hello account one",
		"access_mode", "full_access",
		"model_account", "ma_one",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 finishes", func() bool { return !m.IsActive(s) })
	r1 := readAgyReport(t, report)
	if !contains(r1.Args, "--gemini_dir=/acc/ma_one") {
		t.Fatalf("turn 1 args = %q", r1.Args)
	}
	// Continue on the SAME platform, switching model_account -> ma_two!
	if _, err := m.ContinueSession(h, s.ID, "switch to account two", ContinueOptions{
		Actor:        "alice",
		Platform:     PlatformAntigravity,
		ModelAccount: "ma_two",
	}); err != nil {
		t.Fatalf("ContinueSession account switch: %v", err)
	}
	waitFor(t, "turn 2 finishes", func() bool { return !m.IsActive(s) })
	r2 := readAgyReport(t, report)
	if r2.Key != "AIzaSecondKey" || argAfter(r2.Args, "--conversation") != "" {
		t.Fatalf("expected switched API key account with fresh handoff, got args=%q key=%q", r2.Args, r2.Key)
	}
	if got := strOr(metaOf(m, s, "model_account")); got != "ma_two" {
		t.Fatalf("meta model_account = %q, want ma_two", got)
	}
	if got := strOr(metaOf(m, s, "model_account_label")); got != "Account Two" {
		t.Fatalf("meta model_account_label = %q, want Account Two", got)
	}
}

func TestContinueSessionRecyclesWaitingStreamOnModelChange(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killAll(m) })
	exe, _ := os.Executable()
	argsFile := filepath.Join(t.TempDir(), "claude-args.json")
	t.Setenv("ARK_FAKE_CLAUDE", "1")
	t.Setenv("ARK_FAKE_ARGS_FILE", argsFile)
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "-p", "{prompt}", "--output-format", "stream-json", "--verbose"},
		"prompt_mode", "arg", "followup", false,
		"permission_modes", []any{"read_only", "full_access"},
	)}
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "claude", "prompt", "first turn", "model", "sonnet", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stream waiting between turns", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	// Switch model while the stream process is parked in waiting state!
	if _, err := m.ContinueSession(nil, s.ID, "second turn with opus", ContinueOptions{
		Actor:    "alice",
		Platform: "claude",
		Model:    "opus",
	}); err != nil {
		t.Fatalf("ContinueSession on waiting stream with model override: %v", err)
	}
	waitFor(t, "second turn waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting" && strOr(metaOf(m, s, "model")) == "opus"
	})
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !contains([]string{string(raw)}, `"opus"`) && string(raw) == "" {
		t.Fatalf("unexpected args file: %s", raw)
	}
}
