// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// The rules reminder (preamble.go): Antigravity and the Gemini CLI keep the
// session block only in the first message of a new conversation, so a later
// turn repeats the rules alone, with their version, and nothing else.  Claude
// Code (system prompt on every run) and Codex (its first message survives a
// compaction) get none.

const testRulesVersion = "r-1a2b3c4d"

func rulesHooks(version string) *Hooks {
	return &Hooks{
		Project: func() (*pyjson.Object, error) {
			return pyjson.NewObject("id", "prj_1", "name", "Demo"), nil
		},
		CoreRules: func(pid, actor string) string {
			return "CORE RULES (rules " + version + "): they hold for this whole conversation, for every task.\n" +
				"C1. Set that unit's status to review when you hand it over.\n" +
				"Details: GET /api/agent/v1/docs/agents/working-mode.md."
		},
		CoreRulesVersion: func(pid, actor string) string { return version },
	}
}

func TestRulesReminderText(t *testing.T) {
	m := &Manager{}
	s := &Session{ID: "s_abcdef1234", Meta: pyjson.NewObject("access_mode", "read_only")}
	ref := pyjson.NewObject("id", "prj_1", "name", "Demo")
	agy := pyjson.NewObject("id", PlatformAntigravity)
	rem := m.rulesReminder(rulesHooks(testRulesVersion), s, agy, ref, "ann")
	for _, want := range []string{"ARK RULES REMINDER (rules " + testRulesVersion + ")", "prj_1", "Demo", "s_abcdef1234",
		"CORE RULES (rules r-1a2b3c4d)", "C1. Set that unit's status to review"} {
		if !strings.Contains(rem, want) {
			t.Fatalf("reminder lacks %q:\n%s", want, rem)
		}
	}
	// Rules lines only: none of the block's session facts or start section.
	for _, no := range []string{"ARK SESSION", "$ARKT", "Start section", "ARK_WAKE"} {
		if strings.Contains(rem, no) {
			t.Fatalf("reminder carries %q:\n%s", no, rem)
		}
	}
	if got := m.rulesReminder(rulesHooks(testRulesVersion), s, pyjson.NewObject("id", "gemini"), ref, "ann"); !strings.Contains(got, "ARK RULES REMINDER") {
		t.Fatalf("gemini reminder: %q", got)
	}
	if got := m.rulesReminder(rulesHooks(testRulesVersion), s, pyjson.NewObject("id", "dsh"), ref, "ann"); !strings.Contains(got, "ARK RULES REMINDER") {
		t.Fatalf("dsh reminder: %q", got)
	}
	for _, platform := range []string{"claude", "codex", "opencode"} {
		if got := m.rulesReminder(rulesHooks(testRulesVersion), s, pyjson.NewObject("id", platform), ref, "ann"); got != "" {
			t.Fatalf("%s got a reminder: %q", platform, got)
		}
	}
	if got := m.rulesReminder(nil, s, agy, ref, "ann"); got != "" {
		t.Fatalf("without hooks: %q", got)
	}
	// A session can turn it off in its meta.
	off := &Session{ID: "s_abcdef1234", Meta: pyjson.NewObject("rules_reminder", false)}
	if got := m.rulesReminder(rulesHooks(testRulesVersion), off, agy, ref, "ann"); got != "" {
		t.Fatalf("rules_reminder=false still got: %q", got)
	}
	// No version hook: the header still names the project and session.
	h := rulesHooks(testRulesVersion)
	h.CoreRulesVersion = nil
	if got := m.rulesReminder(h, s, agy, ref, "ann"); strings.Contains(got, "rules )") || !strings.Contains(got, "ARK RULES REMINDER, project Demo") {
		t.Fatalf("without a version: %q", got)
	}
}

// (a) A first Antigravity turn gets the session block, not a reminder.
func TestAgyFirstTurnGetsTheBlockOnly(t *testing.T) {
	m, report := agyManager(t)
	s, err := m.Start(rulesHooks(testRulesVersion), pyjson.NewObject("platform", PlatformAntigravity,
		"prompt", "hello there", "access_mode", "read_only"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return !m.IsActive(s) })
	prompt := argAfter(readAgyReport(t, report).Args, "-p")
	if !strings.Contains(prompt, "ARK SESSION") || !strings.Contains(prompt, "CORE RULES (rules "+testRulesVersion+")") {
		t.Fatalf("first turn lacks the block:\n%s", prompt)
	}
	if strings.Contains(prompt, "ARK RULES REMINDER") {
		t.Fatalf("first turn has the block and a reminder:\n%s", prompt)
	}
	if n := strings.Count(prompt, "CORE RULES"); n != 1 {
		t.Fatalf("the core rules appear %d times:\n%s", n, prompt)
	}
}

// (b) A resumed Antigravity print turn gets the reminder with the version.
func TestAgyResumedTurnGetsTheReminder(t *testing.T) {
	m, report := agyManager(t)
	h := rulesHooks(testRulesVersion)
	s, err := m.Start(h, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "hello there",
		"access_mode", "read_only"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return !m.IsActive(s) })
	_ = readAgyReport(t, report)
	if _, err := m.ContinueSession(h, s.ID, "now run a tool", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second turn", func() bool { return !m.IsActive(s) })
	r := readAgyReport(t, report)
	if argAfter(r.Args, "--conversation") == "" {
		t.Fatalf("not a resumed run: %q", r.Args)
	}
	prompt := argAfter(r.Args, "-p")
	if !strings.HasPrefix(prompt, "ARK RULES REMINDER (rules "+testRulesVersion+")") ||
		!strings.Contains(prompt, "CORE RULES (rules "+testRulesVersion+")") ||
		!strings.HasSuffix(prompt, "now run a tool") {
		t.Fatalf("resumed turn:\n%s", prompt)
	}
	if strings.Contains(prompt, "ARK SESSION") || strings.Contains(prompt, "$ARKT") {
		t.Fatalf("the resumed turn got the whole block again:\n%s", prompt)
	}
}

// (c) and (d): Claude Code and Codex keep their own block across a
// compaction, so a resumed turn gets no reminder.
func TestResumedTurnWithoutReminderForClaudeAndCodex(t *testing.T) {
	cases := []struct {
		platform string
		preset   *pyjson.Object
		native   string
	}{
		{"claude", echoPreset("claude", "-p", "{prompt}"), "fake-native-claude-1"},
		{"codex", echoPreset("codex", "exec", "--json", "{prompt}"), "fake-native-codex-1"},
	}
	for _, c := range cases {
		t.Run(c.platform, func(t *testing.T) {
			t.Setenv("ARK_CLAUDE_STREAM", "0")
			t.Setenv("ARK_CODEX_APP_SERVER", "0")
			m, report := echoManager(t, c.preset)
			h := rulesHooks(testRulesVersion)
			s, err := m.Start(h, pyjson.NewObject("platform", c.platform, "prompt", "hello there"), "http://127.0.0.1:1", "alice")
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, "first turn", func() bool { return !m.IsActive(s) })
			first := readReport(t, report)
			m.mu.Lock()
			s.Meta.Set("native_session_id", c.native)
			m.saveLocked(s)
			m.mu.Unlock()
			_ = first
			if _, err := m.ContinueSession(h, s.ID, "next step", ContinueOptions{Actor: "alice", Resume: true}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "resumed turn", func() bool { return !m.IsActive(s) })
			r := readReport(t, report)
			all := strings.Join(r.Args, "\n") + "\n" + r.Stdin
			if strings.Contains(all, "ARK RULES REMINDER") {
				t.Fatalf("a resumed %s turn got the reminder: %q / %q", c.platform, r.Args, r.Stdin)
			}
			// The resumed turn is the plain message; Claude Code still gets the
			// block as its appended system prompt.
			if !strings.Contains(all, "next step") {
				t.Fatalf("the message did not reach the agent: %q / %q", r.Args, r.Stdin)
			}
			if c.platform == "claude" && !strings.Contains(all, "ARK SESSION") {
				t.Fatalf("Claude Code lost its system prompt block: %q", r.Args)
			}
		})
	}
}

// (e) A second prompt on a live ACP process gets the reminder; the first
// one keeps the block alone.
func TestAgyACPSecondPromptGetsTheReminder(t *testing.T) {
	m, _ := agyACPManager(t)
	h := rulesHooks(testRulesVersion)
	s, err := m.Start(h, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "hello there",
		"model", "gemini-4-carbon", "effort", "low", "access_mode", "read_only"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !m.isAntigravityACP(s) {
		t.Fatal("expected an ACP session")
	}
	waitFor(t, "first acp prompt", func() bool {
		return strOr(metaOf(m, s, "native_session_id")) != "" && m.streamTurnState(s) == "waiting" &&
			strings.Contains(assistantText(t, m, s), "acp echo:")
	})
	first := assistantText(t, m, s)
	if !strings.Contains(first, "ARK SESSION") || !strings.Contains(first, "CORE RULES (rules "+testRulesVersion+")") {
		t.Fatalf("first acp prompt lacks the block:\n%s", first)
	}
	if strings.Contains(first, "ARK RULES REMINDER") {
		t.Fatalf("first acp prompt has the block and a reminder:\n%s", first)
	}
	if _, err := m.ContinueSession(h, s.ID, "follow up", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second acp prompt", func() bool {
		return strings.Contains(assistantText(t, m, s), "acp echo: ARK RULES REMINDER")
	})
	second := assistantText(t, m, s)
	if !strings.Contains(second, "ARK RULES REMINDER (rules "+testRulesVersion+")") ||
		!strings.Contains(second, "CORE RULES (rules "+testRulesVersion+")") {
		t.Fatalf("second acp prompt lacks the reminder:\n%s", second)
	}
	if n := strings.Count(second, "ARK RULES REMINDER"); n != 1 {
		t.Fatalf("the reminder appears %d times:\n%s", n, second)
	}
}

// (f) A resumed print-mode prompt whose text matches a CLI flag (e.g. "-p")
// must not corrupt argv[0]/flags when the reminder is prepended.
func TestAgyResumedPromptMatchingFlagDoesNotCorruptArgv(t *testing.T) {
	m, report := agyManager(t)
	h := rulesHooks(testRulesVersion)
	s, err := m.Start(h, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "start", "access_mode", "read_only"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return !m.IsActive(s) })
	m.mu.Lock()
	s.Meta.Set("native_session_id", "conv-flag-collision")
	m.saveLocked(s)
	m.mu.Unlock()

	if _, err := m.ContinueSession(h, s.ID, "-p", ContinueOptions{Actor: "alice", Resume: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed flag turn", func() bool { return !m.IsActive(s) })
	r := readAgyReport(t, report)
	foundFlag := false
	foundPrompt := false
	for _, a := range r.Args {
		if a == "-p" {
			foundFlag = true
		}
		if strings.Contains(a, "ARK RULES REMINDER (rules "+testRulesVersion+")") && strings.HasSuffix(a, "\n\n---\n\n-p") {
			foundPrompt = true
		}
	}
	if !foundFlag || !foundPrompt {
		t.Fatalf("expected intact -p flag and reminder-prefixed prompt, got args: %q", r.Args)
	}
}

// (g) A resumed ACP process (resumeID != "") prepends the reminder on its first prompt too,
// and does not persist the reminder text into s.Meta["antigravity_acp"].
func TestAgyACPResumedProcessGetsReminderOnFirstPrompt(t *testing.T) {
	m, _ := agyACPManager(t)
	h := rulesHooks(testRulesVersion)
	s, err := m.Start(h, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "hello there",
		"model", "gemini-4-carbon", "effort", "low", "access_mode", "read_only"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first acp prompt", func() bool {
		return strOr(metaOf(m, s, "native_session_id")) != "" && m.streamTurnState(s) == "waiting" &&
			strings.Contains(assistantText(t, m, s), "acp echo:")
	})
	m.mu.Lock()
	st := agyACPStateLocked(s)
	hasPersistedReminder := st != nil && st.Has("rules_reminder")
	m.mu.Unlock()
	if hasPersistedReminder {
		t.Fatal("rules_reminder should stay in memory, not serialized into s.Meta[antigravity_acp]")
	}
	killSession(m, s)
	if _, err := m.ContinueSession(h, s.ID, "after restart", ContinueOptions{Actor: "alice", Resume: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed acp prompt", func() bool {
		return strings.Contains(assistantText(t, m, s), "after restart")
	})
	txt := assistantText(t, m, s)
	if !strings.Contains(txt, "ARK RULES REMINDER (rules "+testRulesVersion+")") {
		t.Fatalf("resumed ACP first prompt missing reminder:\n%s", txt)
	}
}

func assistantText(t *testing.T, m *Manager, s *Session) string {
	t.Helper()
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range objects(tr.Value("items")) {
		if it.Value("type") == "message" && strOr(it.Value("role")) == "assistant" {
			out = append(out, strOr(it.Value("text")))
		}
	}
	return strings.Join(out, "\n")
}
