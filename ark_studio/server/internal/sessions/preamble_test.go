// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessionstart"
)

// A launched agent is told to use its own session token ($ARKT) and to
// ignore other tokens; pasted personal tokens are taken out of messages.
func TestSessionPreambleAndPastedTokens(t *testing.T) {
	m := &Manager{}
	s := &Session{ID: "s_abcdef1234", Meta: pyjson.NewObject("access_mode", "full_access")}
	ref := pyjson.NewObject("id", "prj_1", "name", "Demo")
	h := &Hooks{CoreRules: func(pid, actor string) string { return "CORE RULES (rules v1) for " + pid + "/" + actor }}
	env := []string{"ARKT=arka_secretsecretsecret", "ARK_WAKE=ark"}
	out := m.sessionPreamble(h, s, pyjson.NewObject("id", "claude"), ref, env, "ann", nil)
	for _, want := range []string{"s_abcdef1234", "prj_1", "In an ARK-launched session use $ARKT", "write scope",
		"ignore other tokens", "X-ARK-Session: $ARK_SESSION_ID", "~/.ark/tokens", "start no watcher", "CORE RULES (rules v1) for prj_1/ann"} {
		if !strings.Contains(out, want) {
			t.Fatalf("preamble lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "arka_secret") {
		t.Fatal("the token value is in the preamble")
	}
	s.Meta.Set("access_mode", "read_only")
	if out := m.sessionPreamble(h, s, pyjson.NewObject("id", "claude"), ref, nil, "ann", nil); strings.Contains(out, "$ARKT") ||
		!strings.Contains(out, "ARK_READ_TOKEN") {
		t.Fatalf("no token: %s", out)
	}
	if m.sessionPreamble(h, s, pyjson.NewObject("id", "echo", "demo", true), ref, env, "ann", nil) != "" {
		t.Fatal("demo preset")
	}
	if m.sessionPreamble(nil, s, pyjson.NewObject("id", "claude"), ref, env, "ann", nil) != "" {
		t.Fatal("no hooks")
	}
	msg := WithoutPastedTokens("token: arka_AbCdEfGhIjKlMnOpQrSt12 and more")
	if strings.Contains(msg, "arka_AbC") || !strings.Contains(msg, PastedTokenNote) {
		t.Fatalf("pasted token kept: %s", msg)
	}
	if WithoutPastedTokens("no token here") != "no token here" {
		t.Fatal("changed a plain message")
	}
}

// The start goes last in the block, and the block says so.
func TestSessionPreambleStart(t *testing.T) {
	m := &Manager{}
	s := &Session{ID: "s_abcdef1234", Meta: pyjson.NewObject("access_mode", "full_access")}
	h := &Hooks{CoreRules: func(string, string) string { return "CORE RULES" }}
	st := &sessionstart.Start{Mode: sessionstart.ModeContinue, Text: "Start: continue T-0042 \"x\" (status active)."}
	out := m.sessionPreamble(h, s, pyjson.NewObject("id", "claude"), pyjson.NewObject("id", "prj_1"), []string{"ARKT=x"}, "ann", st)
	if !strings.HasSuffix(out, st.Text) || !strings.Contains(out, "do not ask for a pasted prompt") ||
		strings.Index(out, "CORE RULES") > strings.Index(out, "Start: continue") {
		t.Fatalf("start section:\n%s", out)
	}
	c := startChoice(pyjson.NewObject("id", "plan-idea", "title", "Plan", "text", "TASK: plan arka_AbCdEfGhIjKlMnOpQrSt12"))
	if c == nil || c.ID != "plan-idea" || strings.Contains(c.Text, "arka_AbC") {
		t.Fatalf("choice %+v", c)
	}
	if startChoice(pyjson.NewObject("title", "x")) != nil || startChoice("x") != nil {
		t.Fatal("a choice without an id")
	}
}

func TestProviderProfileGuidanceAutoCompose(t *testing.T) {
	m := &Manager{}
	h := &Hooks{CoreRules: func(string, string) string { return "CORE RULES" }}
	ref := pyjson.NewObject("id", "prj_1", "name", "Demo")
	env := []string{"ARKT=arka_secretsecretsecret", "ARK_WAKE=ark"}

	cases := []struct {
		platform string
		model    string
		wants    []string
	}{
		{
			platform: PlatformAntigravity,
			model:    "gemini-4-neon-high",
			wants:    []string{"Provider workflow (Antigravity)", "invoke_subagent", "run_command", "schedule", "Gemini on Antigravity", "ark_session_spawn", "GET /api/agent/v1/providers", "POST /api/agent/v1/sessions"},
		},
		{
			platform: PlatformAntigravity,
			model:    "claude-sonnet-4-5",
			wants:    []string{"Provider workflow (Antigravity)", "invoke_subagent", "ark_session_spawn", "POST /api/agent/v1/sessions"},
		},
		{
			platform: "gemini",
			model:    "gemini-2.5-pro",
			wants:    []string{"Provider workflow (Gemini CLI)", "codebase_investigator", "is_background: true", "ark_session_spawn", "POST /api/agent/v1/sessions"},
		},
		{
			platform: "claude",
			model:    "claude-opus-4-6",
			wants:    []string{"Provider workflow (Claude Code)", "Agent/Task", "run_in_background: true", "ark_session_spawn", "POST /api/agent/v1/sessions"},
		},
		{
			platform: "codex",
			model:    "gpt-5-codex",
			wants:    []string{"Provider workflow (Codex)", "spawn_agent", "ark_session_spawn", "POST /api/agent/v1/sessions"},
		},
		{
			platform: "dsh",
			model:    "deepseek-reasoner",
			wants:    []string{"Provider workflow (DeepSeek Harness)", "subagent", "POST /api/agent-sessions", "ark_session_spawn", "POST /api/agent/v1/sessions"},
		},
		{
			platform: "opencode",
			model:    "default",
			wants:    []string{"Provider workflow (OpenCode)", "ark_session_spawn", "GET /api/agent/v1/providers", "POST /api/agent/v1/sessions"},
		},
	}
	for _, tc := range cases {
		s := &Session{ID: "s_prov1", Meta: pyjson.NewObject("access_mode", "full_access", "platform", tc.platform, "model", tc.model)}
		st := &sessionstart.Start{Mode: sessionstart.ModeContinue, Text: "Start: continue T-0001."}
		out := m.sessionPreamble(h, s, pyjson.NewObject("id", tc.platform), ref, env, "ann", st)
		for _, want := range tc.wants {
			if !strings.Contains(out, want) {
				t.Errorf("%s/%s preamble missing %q:\n%s", tc.platform, tc.model, want, out)
			}
		}
		if !strings.Contains(out, "Task ownership & peer sessions") || !strings.Contains(out, "/api/agent/v1/sessions/<id>/message") {
			t.Errorf("%s preamble missing task ownership & peer session guidance:\n%s", tc.platform, out)
		}
		if !strings.HasSuffix(out, st.Text) {
			t.Errorf("%s preamble must keep Start text last", tc.platform)
		}
	}
	// Non-Gemini model on Antigravity should not include the Gemini model note.
	sClaudeAgy := &Session{ID: "s_prov2", Meta: pyjson.NewObject("access_mode", "full_access", "platform", PlatformAntigravity, "model", "claude-sonnet")}
	outClaudeAgy := m.sessionPreamble(h, sClaudeAgy, pyjson.NewObject("id", PlatformAntigravity), ref, env, "ann", nil)
	if strings.Contains(outClaudeAgy, "Gemini on Antigravity") {
		t.Errorf("non-Gemini Antigravity session should not include Gemini model note:\n%s", outClaudeAgy)
	}
	// Unknown non-empty platform receives generic parallelization guidance; empty platform adds none.
	if got := providerProfileGuidance("custom-cli", "", "read_only"); len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "Provider workflow:") {
		t.Errorf("unknown platform got %v, want generic fallback guidance", got)
	}
	if got := providerProfileGuidance("", "", "read_only"); len(got) != 0 {
		t.Errorf("empty platform got %v, want empty", got)
	}
}
