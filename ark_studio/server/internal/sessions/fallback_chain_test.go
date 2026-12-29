// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestFallbackChainParsePolicyAndDefaults(t *testing.T) {
	t.Parallel()
	// Disabled by default: nil policy.
	if got := ParseFallbackChainPolicy(nil, nil); got != nil {
		t.Fatalf("expected nil policy when official_plugins is nil, got %+v", got)
	}
	if got := ParseFallbackChainPolicy(pyjson.NewObject("fallback-chain", false), nil); got != nil {
		t.Fatalf("expected nil policy when disabled, got %+v", got)
	}
	// Enabled but empty / shell-only chain -> nil.
	off := pyjson.NewObject("fallback-chain", true)
	cfgShell := pyjson.NewObject("fallback-chain", pyjson.NewObject("chain", `[{"platform":"shell"}]`))
	if got := ParseFallbackChainPolicy(off, cfgShell); got != nil {
		t.Fatalf("expected nil policy for shell-only chain, got %+v", got)
	}
	// Valid chain drops shell, clamps max_switches_per_hour, preserves apply_all and triggers.
	cfg := pyjson.NewObject("fallback-chain", pyjson.NewObject(
		"apply_all", true,
		"trigger_quota", true,
		"trigger_error", true,
		"max_switches_per_hour", int64(99),
		"resume_prompt", "Resume safely.",
		"chain", `[{"platform":"shell"},{"platform":"codex","model":"gpt-6.3-astra","effort":"high","model_account":"ma_123456","access_mode":"plan"},{"platform":"claude","model":"claude-opus-5-5"}]`,
	))
	p := ParseFallbackChainPolicy(off, cfg)
	if p == nil || !p.Enabled || !p.ApplyAll || p.MaxSwitchesPerHour != fallbackChainHardMax || len(p.Chain) != 2 {
		t.Fatalf("unexpected parsed policy: %+v", p)
	}
	if p.Chain[0].Platform != "codex" || p.Chain[0].ModelAccount != "ma_123456" || p.Chain[0].AccessMode != "plan" {
		t.Fatalf("unexpected first step: %+v", p.Chain[0])
	}
	if p.ResumePrompt != "Resume safely." {
		t.Fatalf("unexpected resume prompt: %q", p.ResumePrompt)
	}
	// Both triggers off -> nil.
	cfgNone := pyjson.NewObject("fallback-chain", pyjson.NewObject(
		"trigger_quota", false,
		"trigger_error", false,
		"chain", `[{"platform":"codex"}]`,
	))
	if got := ParseFallbackChainPolicy(off, cfgNone); got != nil {
		t.Fatalf("expected nil when both triggers disabled, got %+v", got)
	}
}

func TestFallbackChainClampAndTriggerGuards(t *testing.T) {
	t.Parallel()
	m := &Manager{}
	preset := pyjson.NewObject("permission_modes", []any{"read_only", "plan", "full_access"})
	// Never escalate plan -> full_access.
	if got := m.clampFallbackAccess("plan", "full_access", preset); got != "plan" {
		t.Fatalf("plan -> full_access must clamp to plan, got %q", got)
	}
	// Allow downgrade full_access -> plan.
	if got := m.clampFallbackAccess("full_access", "plan", preset); got != "plan" {
		t.Fatalf("full_access -> plan should stay plan, got %q", got)
	}
	// Unknown requested mode stays at current.
	if got := m.clampFallbackAccess("plan", "root", preset); got != "plan" {
		t.Fatalf("unknown requested mode must clamp to current, got %q", got)
	}
	// Unsupported current mode falls down to highest allowed <= current rank.
	narrow := pyjson.NewObject("permission_modes", []any{"read_only", "ask"})
	if got := m.clampFallbackAccess("plan", "", narrow); got != "read_only" {
		t.Fatalf("plan on [read_only, ask] must clamp down to read_only, got %q", got)
	}
	// turnErrorTextLocked ignores ok/stopped/cancelled.
	for _, out := range []string{"ok", "stopped", "cancelled"} {
		meta := pyjson.NewObject("status", "errored", "error", "boom", "turn_end", pyjson.NewObject("outcome", out))
		if got := turnErrorTextLocked(meta); got != "" {
			t.Fatalf("outcome=%s must not trigger error fallback, got %q", out, got)
		}
	}
	if got := turnErrorTextLocked(pyjson.NewObject("turn_end", pyjson.NewObject("outcome", "error", "reason", "upstream 503"))); got != "upstream 503" {
		t.Fatalf("expected upstream 503, got %q", got)
	}
	// Hourly rate limiter counts only switches inside past 1 hour.
	now := time.Now().UTC()
	hist := []any{
		pyjson.NewObject("at", now.Add(-2*time.Hour).Format(time.RFC3339)),
		pyjson.NewObject("at", now.Add(-20*time.Minute).Format(time.RFC3339)),
		pyjson.NewObject("at", now.Add(-5*time.Minute).Format(time.RFC3339)),
	}
	if n := recentFallbackCount(hist, now); n != 2 {
		t.Fatalf("recentFallbackCount = %d, want 2", n)
	}
}

func TestFallbackChainModeAndExecutionGuards(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	echoPreset := pyjson.NewObject("id", "echo", "label", "Echo", "command", []any{"/bin/true"},
		"permission_modes", []any{"read_only", "plan", "full_access"})
	m := &Manager{sessions: map[string]*Session{}}
	m.Presets = []*pyjson.Object{echoPreset}
	s := &Session{
		ID:     "s_20261229123456abcdef",
		Folder: dir,
		Meta: pyjson.NewObject(
			"id", "s_20261229123456abcdef",
			"actor", "alice",
			"platform", "echo",
			"model", "m1",
			"access_mode", "plan",
			"status", "errored",
			"error", "boom 503",
			"turn_end", pyjson.NewObject("outcome", "error", "reason", "boom 503"),
		),
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	if _, err := m.SetFallbackChainMode(s.ID, "bogus"); err == nil {
		t.Fatal("expected error for invalid fallback_chain_mode")
	}
	pub, err := m.SetFallbackChainMode(s.ID, "off")
	if err != nil || pub.Value("fallback_chain_mode") != "off" {
		t.Fatalf("SetFallbackChainMode(off) failed: %v %v", pub, err)
	}
	// apply_all=true but session override="off" -> must not handle.
	var checkedUsable bool
	m.TurnHooks = func(*Session) *Hooks {
		return &Hooks{
			FallbackChainPolicy: func(string) *FallbackChainPolicy {
				return &FallbackChainPolicy{
					Enabled: true, ApplyAll: true, TriggerQuota: true, TriggerError: true,
					MaxSwitchesPerHour: 3, ResumePrompt: "continue",
					Chain: []FallbackChainStep{{Platform: "echo", Model: "m2", ModelAccount: "ma_blocked", AccessMode: "full_access"}},
				}
			},
			FallbackAccountUsable: func(actor, platform, accountID string) (bool, string) {
				checkedUsable = true
				return false, ""
			},
		}
	}
	if handled := m.tryFallbackChainAfterTurn(s); handled {
		t.Fatal("session with fallback_chain_mode='off' must not be handled even when apply_all=true")
	}
	// Override="on": triggers, skips unusable account & shell, clamps cleanly, records exhaustion.
	if _, err := m.SetFallbackChainMode(s.ID, "on"); err != nil {
		t.Fatal(err)
	}
	if handled := m.tryFallbackChainAfterTurn(s); !handled {
		t.Fatal("expected fallback chain to handle opted-in errored session")
	}
	if !checkedUsable {
		t.Fatal("expected FallbackAccountUsable check to run before switching")
	}
	// Stopped session must never trigger fallback.
	s.stopRequested = true
	if handled := m.tryFallbackChainAfterTurn(s); handled {
		t.Fatal("stopRequested session must not trigger fallback")
	}
}

func TestFallbackChainManualStopRaceDoesNotContinue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	echoPreset := pyjson.NewObject("id", "echo", "label", "Echo", "command", []any{"/bin/true"},
		"permission_modes", []any{"read_only", "plan", "edit", "full_access"})
	m := &Manager{sessions: map[string]*Session{}, Presets: []*pyjson.Object{echoPreset}}
	s := &Session{
		ID:     "s_20261229123456fedcba",
		Folder: dir,
		Meta: pyjson.NewObject(
			"id", "s_20261229123456fedcba",
			"actor", "alice",
			"platform", "echo",
			"model", "m1",
			"access_mode", "edit",
			"status", "errored",
			"error", "network timeout",
			"turn", int64(1),
			"turn_end", pyjson.NewObject("outcome", "error", "reason", "network timeout"),
			"fallback_chain_mode", "on",
		),
	}
	m.sessions[s.ID] = s
	var checkedUsable bool
	m.TurnHooks = func(*Session) *Hooks {
		return &Hooks{
			FallbackChainPolicy: func(string) *FallbackChainPolicy {
				return &FallbackChainPolicy{
					Enabled: true, TriggerQuota: true, TriggerError: true,
					MaxSwitchesPerHour: 3, ResumePrompt: "continue",
					Chain: []FallbackChainStep{{Platform: "echo", Model: "m2", ModelAccount: "ma_ok", AccessMode: "edit"}},
				}
			},
			FallbackAccountUsable: func(actor, platform, accountID string) (bool, string) {
				checkedUsable = true
				// Simulate a human clicking Stop concurrently while fallback evaluates candidates.
				if _, err := m.RequestStop(s.ID); err != nil {
					t.Errorf("RequestStop failed: %v", err)
				}
				return true, "ok"
			},
		}
	}
	if handled := m.tryFallbackChainAfterTurn(s); !handled {
		t.Fatal("expected fallback chain to observe and own stopping")
	}
	if !checkedUsable {
		t.Fatal("expected FallbackAccountUsable to run and trigger concurrent manual stop")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !s.stopRequested {
		t.Fatal("manual RequestStop flag was cleared by fallback chain")
	}
	if s.stopGen != 1 {
		t.Fatalf("expected stopGen=1 after manual stop, got %d", s.stopGen)
	}
	if len(anyList(s.Meta.Value("fallback_switches"))) != 0 {
		t.Fatalf("manual stop must prevent any fallback switch record, got %v", s.Meta.Value("fallback_switches"))
	}
}

func TestFallbackChainContinueSessionAtomicStopGenGuard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	echoPreset := pyjson.NewObject("id", "echo", "label", "Echo", "command", []any{"/bin/true"},
		"permission_modes", []any{"read_only", "plan", "edit", "full_access"})
	m := &Manager{sessions: map[string]*Session{}, Presets: []*pyjson.Object{echoPreset}}
	s := &Session{
		ID:     "s_20261229123456aaaaaa",
		Folder: dir,
		Meta: pyjson.NewObject(
			"id", "s_20261229123456aaaaaa",
			"actor", "alice",
			"platform", "echo",
			"model", "m1",
			"access_mode", "edit",
			"status", "errored",
			"turn", int64(1),
		),
	}
	m.sessions[s.ID] = s
	staleGen := uint64(0)
	// Simulate manual RequestStop happening in the TOCTOU gap before ContinueSession locks m.mu.
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ContinueSession(nil, s.ID, "continue", ContinueOptions{
		Actor: "alice", Fresh: true, AccountSwitch: true, ExpectedStopGen: &staleGen,
	}); err == nil {
		t.Fatal("expected ContinueSession to refuse stale ExpectedStopGen after manual stop")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !s.stopRequested || s.stopGen != 1 {
		t.Fatalf("manual stop state mutated: stopRequested=%v stopGen=%d", s.stopRequested, s.stopGen)
	}
	if got := intOr(s.Meta.Value("turn"), 0); got != 1 {
		t.Fatalf("turn must stay 1, got %d", got)
	}
	if got := strOr(s.Meta.Value("status")); got == "starting" || got == "running" {
		t.Fatalf("status must not transition to %q after manual stop", got)
	}
	// Also refuse even if stopGen matches when stopRequested is already true.
	curGen := s.stopGen
	m.mu.Unlock()
	if _, err := m.ContinueSession(nil, s.ID, "continue", ContinueOptions{
		Actor: "alice", Fresh: true, AccountSwitch: true, ExpectedStopGen: &curGen,
	}); err == nil {
		t.Fatal("expected ContinueSession to refuse when stopRequested=true even with matching gen")
	}
	m.mu.Lock()
	// Also verify the locked helper directly against closed sessions.
	s.stopRequested = false
	s.Meta.Set("closed", true)
	if err := checkContinueStopGuardLocked(s, ContinueOptions{ExpectedStopGen: &curGen}); err == nil {
		t.Fatal("expected closed session refused by checkContinueStopGuardLocked")
	}
	// Verify full ContinueSession refuses closed and user_ended sessions with zero side effects
	// (no autoTitle, no transcript input line, no media/handoff write, flags preserved).
	for _, flag := range []string{"closed", "user_ended"} {
		s2Dir := t.TempDir()
		s2 := &Session{
			ID:     "s_20261229123456bbbbbb",
			Folder: s2Dir,
			Meta: pyjson.NewObject(
				"id", "s_20261229123456bbbbbb",
				"actor", "alice",
				"title", "Original Title",
				"platform", "echo",
				"model", "m1",
				"access_mode", "edit",
				"status", "stopped",
				"turn", int64(1),
				"pending_notes", []any{pyjson.NewObject("id", "n1", "body", "keep me queued")},
				flag, true,
			),
		}
		m.sessions[s2.ID] = s2
		g := uint64(0)
		m.mu.Unlock()
		_, err := m.ContinueSession(nil, s2.ID, "should never appear", ContinueOptions{
			Actor: "alice", Fresh: true, AccountSwitch: true, ExpectedStopGen: &g,
			Context: []any{pyjson.NewObject("kind", "media", "label", "secret.png", "path", "/tmp/secret.png")},
		})
		m.mu.Lock()
		if err == nil {
			t.Fatalf("expected ContinueSession to refuse %s session", flag)
		}
		if !pyjson.Truthy(s2.Meta.Value(flag)) {
			t.Fatalf("%s flag was cleared by rejected ContinueSession", flag)
		}
		if s2.Meta.Value("title") != "Original Title" || intOr(s2.Meta.Value("turn"), 0) != 1 {
			t.Fatalf("meta mutated on rejected %s ContinueSession: %s", flag, pyjson.Dumps(s2.Meta))
		}
		if len(objects(s2.Meta.Value("pending_notes"))) != 1 {
			t.Fatalf("pending_notes consumed on rejected %s ContinueSession: %v", flag, s2.Meta.Value("pending_notes"))
		}
		if entries, _ := os.ReadDir(s2Dir); len(entries) != 0 {
			t.Fatalf("expected zero transcript/media files written on rejected %s ContinueSession, got %v", flag, entries)
		}
	}
	// Simulate manual RequestStop happening between entry guard and commit guard
	// (during Preset/startAccount lookup): pending_notes must remain untouched.
	s3Dir := t.TempDir()
	s3 := &Session{
		ID:     "s_20261229123456cccccc",
		Folder: s3Dir,
		Meta: pyjson.NewObject(
			"id", "s_20261229123456cccccc",
			"actor", "alice",
			"title", "Race Title",
			"platform", "echo",
			"model", "m1",
			"access_mode", "edit",
			"status", "errored",
			"turn", int64(1),
			"pending_notes", []any{pyjson.NewObject("id", "n2", "body", "must survive race")},
		),
	}
	m.sessions[s3.ID] = s3
	g3 := uint64(0)
	stoppedOnce := false
	raceHooks := &Hooks{
		AgentConfig: func(string) (*pyjson.Object, error) {
			// Invoked inside ContinueSession after entry guard, before commit guard.
			if !stoppedOnce {
				stoppedOnce = true
				if _, err := m.RequestStop(s3.ID); err != nil {
					t.Errorf("concurrent RequestStop failed: %v", err)
				}
			}
			return pyjson.NewObject(), nil
		},
	}
	m.mu.Unlock()
	_, raceErr := m.ContinueSession(raceHooks, s3.ID, "race fallback", ContinueOptions{
		Actor: "alice", Fresh: true, AccountSwitch: true, ExpectedStopGen: &g3,
	})
	m.mu.Lock()
	if raceErr == nil {
		t.Fatal("expected ContinueSession to reject when manual stop fires during mid-flight AgentConfig")
	}
	if !s3.stopRequested || s3.stopGen != 1 {
		t.Fatalf("manual stop state lost during race: stopRequested=%v stopGen=%d", s3.stopRequested, s3.stopGen)
	}
	if len(objects(s3.Meta.Value("pending_notes"))) != 1 {
		t.Fatalf("pending_notes lost during mid-flight manual stop race: %v", s3.Meta.Value("pending_notes"))
	}
	if entries, _ := os.ReadDir(s3Dir); len(entries) != 0 {
		t.Fatalf("expected zero transcript/media files written during race refusal, got %v", entries)
	}
}
