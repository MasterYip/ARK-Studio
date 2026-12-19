// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/sessionstart"
)

const (
	testSwitchCoreRules = "CORE RULES (rules r-test-switch): C2 one request is one task unit; C5 submit review with review_kind approval/acceptance and anchored review_note; P1 plans need approval before work starts."
	testSwitchBaseURL   = "https://ark.example:8443"
	testSwitchAPIBase   = testSwitchBaseURL + "/api/task-agent/v1"
)

func switchConsistencyManager(t *testing.T) (*Manager, string, *Hooks) {
	t.Helper()
	presets := []*pyjson.Object{
		echoPreset("claude", "-p", "{prompt}"),
		echoPreset("codex", "exec", "{prompt}"),
		echoPreset(PlatformAntigravity, "-p", "{prompt}"),
		echoPreset("gemini", "-p", "{prompt}"),
		echoPreset("dsh", "headless", "{prompt}"),
		echoPreset("opencode", "run", "{prompt}"),
	}
	for _, p := range presets {
		p.Set("permission_modes", []any{"read_only", "accept_edits", "full_access"})
	}
	m, report := echoManager(t, presets...)
	// Keep fake processes deterministic one-shot echo probes and do not let a
	// host ARK_URL leak into the built session environment.
	t.Setenv("ARK_URL", "")
	t.Setenv("ARK_CLAUDE_STREAM", "0")
	t.Setenv("ARK_CODEX_APP_SERVER", "0")
	t.Setenv("ARK_ANTIGRAVITY_ACP", "0")
	t.Setenv("ARK_DSH_STREAM", "0")
	m.dshStreamOff.Store(true)
	projDir := t.TempDir()
	h := &Hooks{
		Project: func() (*pyjson.Object, error) {
			return pyjson.NewObject("id", "prj_switch", "name", "SwitchProj", "path", projDir), nil
		},
		CoreRules: func(pid, actor string) string {
			return testSwitchCoreRules + " [project=" + pid + " actor=" + actor + "]"
		},
		CoreRulesVersion: func(string, string) string { return "r-test-switch" },
		StartPoint: func(in StartInput) *sessionstart.Start {
			if in.Resume != nil {
				return &sessionstart.Start{
					Mode: sessionstart.ModeContinue,
					Text: fmt.Sprintf("Start: resume turn %d for task %s.", in.Resume.Turn, in.TaskRef),
				}
			}
			return &sessionstart.Start{
				Mode: sessionstart.ModeContinue,
				Text: "Start: fresh launch.",
			}
		},
		AgentToken: func(actor, sid, access string) (string, string, error) {
			return "arka_testtoken_" + sid, "tok_" + sid, nil
		},
	}
	return m, report, h
}

func fullPayloadFor(t *testing.T, r echoReport, workspace string) string {
	t.Helper()
	parts := []string{strings.Join(r.Args, " "), r.Stdin}
	if block, err := os.ReadFile(filepath.Join(workspace, sessionBlockFileName)); err == nil {
		parts = append(parts, string(block))
	}
	if promptFile, err := os.ReadFile(filepath.Join(workspace, promptFileName)); err == nil {
		parts = append(parts, string(promptFile))
	}
	return strings.Join(parts, "\n")
}

func envMapOf(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			out[k] = v
		}
	}
	return out
}

func TestSwitchMatrixRulesAndContextConsistency(t *testing.T) {
	harnesses := []string{"claude", "codex", PlatformAntigravity, "gemini", "dsh", "opencode"}
	profileHint := map[string]string{
		"claude":            "Provider workflow (Claude Code)",
		"codex":             "Provider workflow (Codex)",
		PlatformAntigravity: "Provider workflow (Antigravity)",
		"gemini":            "Provider workflow (Gemini CLI)",
		"dsh":               "Provider workflow (DeepSeek Harness)",
		"opencode":          "Provider workflow (OpenCode)",
	}

	type switchPair struct{ from, to string }
	var pairs []switchPair
	if testing.Short() {
		// Cover every harness once as source and once as target in -short mode.
		for i, from := range harnesses {
			pairs = append(pairs, switchPair{from, harnesses[(i+1)%len(harnesses)]})
		}
	} else {
		for _, from := range harnesses {
			for _, to := range harnesses {
				if from != to {
					pairs = append(pairs, switchPair{from, to})
				}
			}
		}
	}

	for _, pair := range pairs {
		from, to := pair.from, pair.to
		t.Run(from+"_to_"+to, func(t *testing.T) {
			m, report, h := switchConsistencyManager(t)
			s, err := m.Start(h, pyjson.NewObject(
				"platform", from,
				"prompt", "initial task alpha from "+from,
				"access_mode", "full_access",
				"task_ref", "T-0999",
			), testSwitchBaseURL, "alice")
			if err != nil {
				t.Fatalf("Start(%s): %v", from, err)
			}
			readReport(t, report)
			waitFor(t, "source turn ends", func() bool { return !m.IsActive(s) })
			if err := os.Remove(report); err != nil {
				t.Fatal(err)
			}
			m.SetMeta(s, "native_session_id", "native-id-on-"+from)
			m.appendEvent(s, "stdout", `{"type":"assistant","message":{"content":[{"type":"text","text":"prior finding from `+from+`"}]}}`, "output")

			got, err := m.ContinueSession(h, s.ID, "follow-up step beta on "+to, ContinueOptions{
				Actor:    "alice",
				Platform: to,
			})
			if err != nil {
				t.Fatalf("ContinueSession(%s -> %s): %v", from, to, err)
			}
			r := readReport(t, report)
			waitFor(t, "target turn ends", func() bool { return !m.IsActive(s) })

			// 1. Metadata & state consistency.
			if got.Value("id") != s.ID || strOr(got.Value("platform")) != to {
				t.Fatalf("meta mismatch: id=%v platform=%v", got.Value("id"), got.Value("platform"))
			}
			if strOr(metaOf(m, s, "task_ref")) != "T-0999" || strOr(metaOf(m, s, "access_mode")) != "full_access" {
				t.Fatalf("lost task_ref/access_mode: %v / %v", metaOf(m, s, "task_ref"), metaOf(m, s, "access_mode"))
			}
			if strOr(metaOf(m, s, "native_session_id")) != "" {
				t.Fatalf("stale native_session_id survived switch: %q", metaOf(m, s, "native_session_id"))
			}
			if pyjson.Truthy(metaOf(m, s, "provider_switched")) || pyjson.Truthy(metaOf(m, s, "fresh_handoff")) {
				t.Fatalf("switch flags were not cleared after successful switch")
			}

			// 2. Environment variables parity (checked via buildEnv on switched session).
			projRef := objOr(metaOf(m, s, "project"))
			env := envMapOf(m.buildEnv(h, s, projRef, testSwitchAPIBase, "read-tok-test", s.Workspace(), filepath.Join(s.Workspace(), "artifacts"), "alice"))
			for _, key := range []string{"ARK_SESSION_ID", "ARK_PROJECT", "ARKT", "ARK_AGENT_TOKEN", "ARK_READ_TOKEN", "ARK_URL"} {
				if env[key] == "" {
					t.Errorf("%s -> %s missing env %s", from, to, key)
				}
			}
			if env["ARK_SESSION_ID"] != s.ID || env["ARK_PROJECT"] != "prj_switch" || env["ARK_URL"] != testSwitchBaseURL {
				t.Errorf("wrong ARK env: session=%q project=%q url=%q", env["ARK_SESSION_ID"], env["ARK_PROJECT"], env["ARK_URL"])
			}

			// 3. ARK rules, target provider guidance, handoff re-anchor & history context parity.
			payload := fullPayloadFor(t, r, s.Workspace())
			for _, want := range []string{
				"ARK SESSION (added by ARK, not typed by the person)",
				testSwitchCoreRules,
				profileHint[to],
				"## Session handoff",
				"## ARK rules continuity (harness handoff)",
				"rules r-test-switch",
				`review_kind: "approval"`,
				`review_kind: "acceptance"`,
				"initial task alpha from " + from,
				"prior finding from " + from,
				"follow-up step beta on " + to,
			} {
				if !strings.Contains(payload, want) {
					t.Errorf("%s -> %s payload missing %q", from, to, want)
				}
			}

			// 4. For Claude Code specifically, verify --append-system-prompt(-file) carries rules
			// AND the user prompt itself carries the handoff rules anchor.
			if to == "claude" {
				hasSysPrompt := contains(r.Args, "--append-system-prompt") || contains(r.Args, "--append-system-prompt-file")
				if !hasSysPrompt {
					t.Errorf("claude target missing --append-system-prompt(-file): %v", r.Args)
				}
				userTurn := strings.Join(r.Args, " ") + "\n" + r.Stdin
				if !strings.Contains(userTurn, "## ARK rules continuity (harness handoff)") {
					t.Errorf("claude post-switch user turn missing handoff rules anchor")
				}
			}

			// 5. ARK-TASK.md refreshed with session & project.
			taskMD, err := os.ReadFile(filepath.Join(s.Workspace(), "ARK-TASK.md"))
			if err != nil {
				t.Fatalf("read ARK-TASK.md: %v", err)
			}
			if !strings.Contains(string(taskMD), s.ID) || !strings.Contains(string(taskMD), "full access") {
				t.Errorf("ARK-TASK.md out of sync after switch: %s", string(taskMD))
			}
		})
	}
}

func TestMultiHopSwitchPreservesAllPriorHistoryAndNoDoublePreamble(t *testing.T) {
	m, report, h := switchConsistencyManager(t)
	s, err := m.Start(h, pyjson.NewObject(
		"platform", "claude",
		"prompt", "hop1 claude goal",
		"access_mode", "full_access",
		"project", pyjson.NewObject("id", "prj_hop", "name", "HopProj", "path", t.TempDir()),
	), testSwitchBaseURL, "alice")
	if err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "hop 1 ends", func() bool { return !m.IsActive(s) })
	_ = os.Remove(report)
	m.appendEvent(s, "stdout", `{"type":"assistant","message":{"content":[{"type":"text","text":"hop1 claude finding"}]}}`, "output")

	// Hop 2: claude -> codex
	if _, err := m.ContinueSession(h, s.ID, "hop2 codex follow-up", ContinueOptions{Actor: "alice", Platform: "codex"}); err != nil {
		t.Fatalf("hop 2: %v", err)
	}
	readReport(t, report)
	waitFor(t, "hop 2 ends", func() bool { return !m.IsActive(s) })
	_ = os.Remove(report)
	m.appendEvent(s, "stdout", `{"type":"item.completed","item":{"type":"agent_message","text":"hop2 codex finding"}}`, "output")

	// Hop 3: codex -> dsh
	if _, err := m.ContinueSession(h, s.ID, "hop3 dsh verification", ContinueOptions{Actor: "alice", Platform: "dsh"}); err != nil {
		t.Fatalf("hop 3: %v", err)
	}
	r3 := readReport(t, report)
	waitFor(t, "hop 3 ends", func() bool { return !m.IsActive(s) })
	payload := fullPayloadFor(t, r3, s.Workspace())

	for _, want := range []string{
		"hop1 claude goal",
		"hop1 claude finding",
		"hop2 codex follow-up",
		"hop2 codex finding",
		"hop3 dsh verification",
		testSwitchCoreRules,
		"Provider workflow (DeepSeek Harness)",
	} {
		if !strings.Contains(payload, want) {
			t.Errorf("hop 3 payload missing %q", want)
		}
	}
	if n := strings.Count(payload, "ARK SESSION (added by ARK, not typed by the person)"); n != 1 {
		t.Errorf("expected exactly 1 session preamble in hop 3 payload, got %d", n)
	}
}

func TestCodexFreshAndAccountSwitchKeepsARKRules(t *testing.T) {
	m, report, h := switchConsistencyManager(t)
	h.ModelAccount = func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
		switch id {
		case "ma_1":
			return &modelaccounts.Launch{ID: "ma_1", Label: "Codex 1", Harness: platform, Method: modelaccounts.MethodAPIKey, Env: [][2]string{{"OPENAI_API_KEY", "sk-one"}}}, nil
		case "ma_2":
			return &modelaccounts.Launch{ID: "ma_2", Label: "Codex 2", Harness: platform, Method: modelaccounts.MethodAPIKey, Env: [][2]string{{"OPENAI_API_KEY", "sk-two"}}}, nil
		default:
			return nil, nil
		}
	}
	s, err := m.Start(h, pyjson.NewObject(
		"platform", "codex",
		"prompt", "codex turn 1",
		"access_mode", "full_access",
		"model_account", "ma_1",
		"project", pyjson.NewObject("id", "prj_cdx", "name", "CodexProj", "path", t.TempDir()),
	), testSwitchBaseURL, "alice")
	if err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "turn 1 ends", func() bool { return !m.IsActive(s) })
	_ = os.Remove(report)

	// Same-platform account switch on turn 2 starts a fresh Codex thread -> must still get full preamble & rules!
	if _, err := m.ContinueSession(h, s.ID, "codex turn 2 on ma_2", ContinueOptions{
		Actor:        "alice",
		Platform:     "codex",
		ModelAccount: "ma_2",
	}); err != nil {
		t.Fatalf("account switch continue: %v", err)
	}
	r2 := readReport(t, report)
	waitFor(t, "turn 2 ends", func() bool { return !m.IsActive(s) })
	p2 := fullPayloadFor(t, r2, s.Workspace())
	for _, want := range []string{"ARK SESSION (added by ARK", testSwitchCoreRules, "## ARK rules continuity (harness handoff)", "codex turn 2 on ma_2"} {
		if !strings.Contains(p2, want) {
			t.Errorf("codex account-switch turn missing %q", want)
		}
	}
	_ = os.Remove(report)

	// Same-platform explicit o.Fresh = true on turn 3 -> must also get full preamble & rules!
	if _, err := m.ContinueSession(h, s.ID, "codex turn 3 fresh", ContinueOptions{
		Actor:    "alice",
		Platform: "codex",
		Fresh:    true,
	}); err != nil {
		t.Fatalf("fresh continue: %v", err)
	}
	r3 := readReport(t, report)
	waitFor(t, "turn 3 ends", func() bool { return !m.IsActive(s) })
	p3 := fullPayloadFor(t, r3, s.Workspace())
	for _, want := range []string{"ARK SESSION (added by ARK", testSwitchCoreRules, "## ARK rules continuity (harness handoff)", "codex turn 3 fresh"} {
		if !strings.Contains(p3, want) {
			t.Errorf("codex fresh turn missing %q", want)
		}
	}
}

func TestDSHStreamResumeAndIdleStartDeliverRulesReminder(t *testing.T) {
	m := &Manager{}
	reminder := "ARK RULES REMINDER (rules r-test): follow C5/P1."

	// Case 1: Resumed DSH stream -> rulesFrom must be 0 so first prompt gets reminder.
	sResumed := &Session{ID: "s_dsh_res", Folder: t.TempDir(), Meta: pyjson.NewObject("dsh_stream", true, "stream_input", true)}
	m.dshStreamBegin(sResumed, "continue work", nil, "dsh-sess-123", reminder, nil)
	if sResumed.dsh.rulesFrom != 0 {
		t.Fatalf("resumed DSH rulesFrom = %d, want 0", sResumed.dsh.rulesFrom)
	}
	got := dshStreamWithReminderLocked(sResumed, "continue work", false)
	if !strings.Contains(got, reminder) || !strings.HasSuffix(got, "continue work") {
		t.Fatalf("resumed DSH first prompt missing reminder: %q", got)
	}

	// Case 2: Fresh DSH stream with initial prompt -> rulesFrom is 1 (prompt 0 already has full preamble, prompt 1 gets reminder).
	sFresh := &Session{ID: "s_dsh_fresh", Folder: t.TempDir(), Meta: pyjson.NewObject("dsh_stream", true, "stream_input", true)}
	m.dshStreamBegin(sFresh, "full preamble + prompt", nil, "", reminder, nil)
	if sFresh.dsh.rulesFrom != 1 {
		t.Fatalf("fresh DSH rulesFrom = %d, want 1", sFresh.dsh.rulesFrom)
	}
	p0 := dshStreamWithReminderLocked(sFresh, "full preamble + prompt", false)
	if strings.Contains(p0, reminder) {
		t.Fatalf("fresh DSH turn 0 should not duplicate reminder: %q", p0)
	}
	p1 := dshStreamWithReminderLocked(sFresh, "second turn", false)
	if !strings.Contains(p1, reminder) {
		t.Fatalf("fresh DSH turn 1 missing reminder: %q", p1)
	}

	// Case 3: Idle-started DSH stream (empty initial prompt) -> rulesFrom must be 0.
	sIdle := &Session{ID: "s_dsh_idle", Folder: t.TempDir(), Meta: pyjson.NewObject("dsh_stream", true, "stream_input", true)}
	m.dshStreamBegin(sIdle, "", nil, "", reminder, nil)
	if sIdle.dsh.rulesFrom != 0 {
		t.Fatalf("idle-started DSH rulesFrom = %d, want 0", sIdle.dsh.rulesFrom)
	}
}

func TestCodexAppResumeFallbackInjectsPreamble(t *testing.T) {
	preamble := "ARK SESSION (added by ARK, not typed by the person)\nCORE RULES"
	fb := codexFallbackForResume("thr_old", preamble)
	if fb != preamble {
		t.Fatalf("expected fallback preamble for resume")
	}
	if codexFallbackForResume("", preamble) != "" {
		t.Fatalf("fresh thread should not store resume fallback preamble")
	}
	// When thread/resume fails and falls back to thread/start, preamble is prepended.
	withPreamble := prependFallbackPreamble(true, fb, "user follow-up")
	if !strings.HasPrefix(withPreamble, preamble) || !strings.HasSuffix(withPreamble, "user follow-up") {
		t.Fatalf("fallback did not prepend preamble: %q", withPreamble)
	}
	// When thread/resume succeeded (isFreshStart == false), prompt is untouched.
	if got := prependFallbackPreamble(false, fb, "user follow-up"); got != "user follow-up" {
		t.Fatalf("successful resume should not prepend preamble: %q", got)
	}
	// Never double-prepend if preamble is already present.
	if got := prependFallbackPreamble(true, fb, withPreamble); got != withPreamble {
		t.Fatalf("double-prepended preamble")
	}
}

func TestHandoffIndexParsesAllFiveHarnesses(t *testing.T) {
	folder := t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	claudeLine := `{"type":"assistant","message":{"content":[{"type":"text","text":"claude decision alpha"}]}}` + "\n"
	codexLine := `{"type":"item.completed","item":{"type":"agent_message","text":"codex result beta"}}` + "\n"
	geminiLine := `{"type":"message","role":"assistant","content":"gemini summary gamma"}` + "\n"
	agyLine := `{"event":"result","result":{"response":"antigravity verdict delta"}}` + "\n"
	dshLine := `{"type":"final","sessionId":"dsh-1","text":"dsh conclusion epsilon"}` + "\n"
	filler := `{"type":"user","message":{"content":[{"type":"tool_result","content":"` + strings.Repeat("NOISE_", 4000) + `"}]}}` + "\n"

	content := claudeLine + filler + codexLine + filler + geminiLine + filler + agyLine + filler + dshLine
	preview, err := storedHandoff(folder, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	for label, rec := range map[string]string{
		"claude decision alpha":     claudeLine,
		"codex result beta":         codexLine,
		"gemini summary gamma":      geminiLine,
		"antigravity verdict delta": agyLine,
		"dsh conclusion epsilon":    dshLine,
	} {
		offset := strings.Index(content, rec)
		if !strings.Contains(preview, label) || !strings.Contains(preview, fmt.Sprintf("[%d]", offset)) {
			t.Errorf("handoff preview missing %q at offset %d:\n%s", label, offset, preview)
		}
	}
}
