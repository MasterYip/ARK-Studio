// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func makeTestSession(t *testing.T, m *Manager, id string, extra map[string]any) *Session {
	t.Helper()
	meta := pyjson.NewObject(
		"id", id,
		"title", "Test Session",
		"status", "stopped",
		"actor", "alice",
		"project", pyjson.NewObject("id", "prj_test", "name", "Test"),
	)
	for k, v := range extra {
		meta.Set(k, v)
	}
	s := &Session{ID: id, Folder: filepath.Join(m.Root, id), Meta: meta, m: m}
	m.mu.Lock()
	m.sessions[id] = s
	m.order = append(m.order, id)
	m.mu.Unlock()
	return s
}

func TestTurnInspectDetectsImplicitQuestionWithoutQuestionMark(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var notified atomic.Int32
	m.OnChange = func(_ *Session, ev SessionEvent) {
		if ev == EventTurnEnded {
			notified.Add(1)
		}
	}
	var calls atomic.Int32
	m.TurnInspector = func(_ context.Context, in TurnInspectInput) (*TurnInspectResult, error) {
		calls.Add(1)
		return &TurnInspectResult{
			Outcome:   "waiting",
			Reason:    "请确认是否采用方案 A 继续部署",
			Questions: []string{"请确认采用方案 A 还是方案 B 后我再继续部署"},
		}, nil
	}

	s := makeTestSession(t, m, "s_implicit", nil)
	answer := "调研已经整理完毕，请确认采用方案 A 还是方案 B，我再继续部署（详见 D-0042）。"
	m.mu.Lock()
	setTurnEndDoneLocked(s, answer)
	// Regex fallback misses an implicit imperative request without a question mark.
	if got := strOr(objOr(s.Meta.Value("turn_end")).Value("outcome")); got != "done" {
		m.mu.Unlock()
		t.Fatalf("expected initial regex fallback done, got %q", got)
	}
	m.mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		te := objOr(s.Meta.Value("turn_end"))
		return strOr(te.Value("inspected_by")) == "assistant"
	})

	m.mu.Lock()
	te := objOr(s.Meta.Value("turn_end"))
	outcome := strOr(te.Value("outcome"))
	qs := stringsOf(te.Value("questions"))
	ds := stringsOf(te.Value("decisions"))
	m.mu.Unlock()

	if outcome != "waiting" {
		t.Fatalf("expected assistant verdict waiting, got %q", outcome)
	}
	if len(qs) != 1 || qs[0] != "请确认采用方案 A 还是方案 B 后我再继续部署" {
		t.Fatalf("unexpected questions: %v", qs)
	}
	if len(ds) != 1 || ds[0] != "D-0042" {
		t.Fatalf("expected merged decision D-0042, got %v", ds)
	}
	if notified.Load() < 1 {
		t.Fatalf("expected finish change notification after outcome upgrade")
	}

	// PatrolTurnEnds must be idempotent once inspected_by == "assistant".
	if n := m.PatrolTurnEnds(24*time.Hour, time.Now()); n != 0 {
		t.Fatalf("expected 0 patrol schedules for already-inspected session, got %d", n)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 inspector call, got %d", calls.Load())
	}
}

func TestTurnInspectClearsRhetoricalQuestionFalsePositive(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.TurnInspector = func(_ context.Context, _ TurnInspectInput) (*TurnInspectResult, error) {
		return &TurnInspectResult{Outcome: "done", Reason: "任务已完成，结尾仅为礼貌寒暄"}, nil
	}

	s := makeTestSession(t, m, "s_rhetorical", nil)
	answer := "全部测试已通过并已部署。如还有其他需要欢迎随时告诉我？"
	m.mu.Lock()
	setTurnEndDoneLocked(s, answer)
	// Regex fallback triggers on the trailing "？".
	if got := strOr(objOr(s.Meta.Value("turn_end")).Value("outcome")); got != "waiting" {
		m.mu.Unlock()
		t.Fatalf("expected initial regex fallback waiting, got %q", got)
	}
	m.mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return strOr(objOr(s.Meta.Value("turn_end")).Value("inspected_by")) == "assistant"
	})

	m.mu.Lock()
	te := objOr(s.Meta.Value("turn_end"))
	outcome := strOr(te.Value("outcome"))
	qs := stringsOf(te.Value("questions"))
	m.mu.Unlock()
	if outcome != "done" || len(qs) != 0 {
		t.Fatalf("expected false positive cleared to done with no questions, got outcome=%q qs=%v", outcome, qs)
	}
}

func TestTurnInspectFallbackWhenErrorOrNilAndSkipsSubagent(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	m.TurnInspector = func(_ context.Context, _ TurnInspectInput) (*TurnInspectResult, error) {
		calls.Add(1)
		return nil, errors.New("upstream 503")
	}

	// Main session: fails inspector -> keeps regex fallback & sets cooldown.
	s := makeTestSession(t, m, "s_fallback", nil)
	answer := "Build passed.\n\nShould I publish v2.3.5?"
	m.mu.Lock()
	setTurnEndDoneLocked(s, answer)
	m.mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		return calls.Load() == 1
	})
	// Wait briefly for goroutine cleanup to record cooldown.
	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.inspecting) == 0 && len(m.inspectCooldown) == 1
	})

	m.mu.Lock()
	te := objOr(s.Meta.Value("turn_end"))
	outcome := strOr(te.Value("outcome"))
	by := strOr(te.Value("inspected_by"))
	qs := stringsOf(te.Value("questions"))
	m.mu.Unlock()
	if outcome != "waiting" || by != "regex_fallback" || len(qs) != 1 {
		t.Fatalf("expected regex fallback preserved, got outcome=%q by=%q qs=%v", outcome, by, qs)
	}

	// Sub-agent (parent_id set, no fork relation): must never invoke TurnInspector.
	child := makeTestSession(t, m, "s_child", map[string]any{"parent_id": "s_fallback"})
	m.mu.Lock()
	setTurnEndDoneLocked(child, "Done checking sub-module. Any questions?")
	m.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("sub-agent should not trigger TurnInspector; calls=%d", calls.Load())
	}
}

func TestTurnInspectDiscardsStaleResultWhenNewTurnStarts(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	m.TurnInspector = func(_ context.Context, _ TurnInspectInput) (*TurnInspectResult, error) {
		close(entered)
		<-release
		return &TurnInspectResult{Outcome: "waiting", Reason: "stale question", Questions: []string{"stale?"}}, nil
	}

	s := makeTestSession(t, m, "s_stale", nil)
	m.mu.Lock()
	setTurnEndDoneLocked(s, "First turn finished cleanly.")
	m.mu.Unlock()

	<-entered
	// Simulate a new turn starting and clearing turn_end before the inspector finishes.
	m.mu.Lock()
	s.Meta.Delete("turn_end")
	s.Meta.Set("status", "running")
	m.mu.Unlock()

	close(release)
	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.inspecting) == 0
	})

	m.mu.Lock()
	te := s.Meta.Value("turn_end")
	m.mu.Unlock()
	if te != nil {
		t.Fatalf("expected stale inspector result to be discarded, got %v", te)
	}
}

func TestManuallyStoppedSessionsExcludedFromPatrolAndRecheck(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	m.TurnInspector = func(_ context.Context, in TurnInspectInput) (*TurnInspectResult, error) {
		calls.Add(1)
		return &TurnInspectResult{
			Outcome:   "waiting",
			Reason:    "need confirmation",
			Questions: []string{"Proceed with release?"},
		}, nil
	}

	now := time.Now().UTC()
	recentAt := now.Add(-2 * time.Minute).Format(time.RFC3339Nano)

	// 1. Manually stopped (user_ended=true, closed=false) must be skipped by
	// scheduleTurnInspectLocked, PatrolTurnEnds, RecheckWaiting, Finishes,
	// Visible, Candidates, and expose user_ended + manually_stopped in Public.
	stopped := makeTestSession(t, m, "s_userstopped", map[string]any{
		"platform":   "claude",
		"status":     "stopped",
		"user_ended": true,
		"project":    pyjson.NewObject("id", "prj_test"),
		"turn_end":   pyjson.NewObject("at", recentAt, "outcome", "done", "reason", "", "inspected_by", "regex_fallback"),
	})
	if err := os.MkdirAll(stopped.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.appendEvent(stopped, "stdout", `{"type":"result","result":"Should I proceed with release?"}`, "")

	if !m.IsManuallyStopped(stopped) || !m.NudgeExcluded(stopped) {
		t.Fatalf("expected user_ended session to be manually stopped & nudge excluded")
	}
	m.mu.Lock()
	if m.scheduleTurnInspectLocked(stopped, "Should I proceed?", recentAt, WaitingOn("Should I proceed?")) {
		m.mu.Unlock()
		t.Fatalf("scheduleTurnInspectLocked must skip user_ended session")
	}
	m.mu.Unlock()

	if n := m.PatrolTurnEnds(time.Hour, now); n != 0 {
		t.Fatalf("PatrolTurnEnds must skip user_ended session, scheduled=%d", n)
	}
	if ch := m.RecheckWaiting(time.Hour, now); ch != 0 {
		t.Fatalf("RecheckWaiting must skip user_ended session, changed=%d", ch)
	}
	if calls.Load() != 0 {
		t.Fatalf("TurnInspector must not be called for manually stopped session, calls=%d", calls.Load())
	}

	pub := m.Public(stopped, false)
	if !pyjson.Truthy(pub.Value("user_ended")) || !pyjson.Truthy(pub.Value("manually_stopped")) {
		t.Fatalf("Public must expose user_ended and manually_stopped, got %v", pub)
	}
	for _, f := range m.Finishes() {
		if f.ID == stopped.ID && !f.Closed {
			t.Fatalf("Finish.Closed must be true for user_ended session")
		}
	}
	for _, c := range m.Candidates("prj_test") {
		if c.ID == stopped.ID && !c.Closed {
			t.Fatalf("Candidate.Closed must be true for user_ended session")
		}
	}

	// 2. Normal finished standby session (exit_code=0, !closed, !user_ended)
	// is NOT manually stopped and IS inspected once by PatrolTurnEnds.
	standby := makeTestSession(t, m, "s_standbydone", map[string]any{
		"platform":  "claude",
		"status":    "stopped",
		"exit_code": int64(0),
		"project":   pyjson.NewObject("id", "prj_test"),
		"turn_end":  pyjson.NewObject("at", recentAt, "outcome", "done", "reason", "", "inspected_by", "regex_fallback"),
	})
	if err := os.MkdirAll(standby.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.appendEvent(standby, "stdout", `{"type":"result","result":"All done. Proceed with release?"}`, "")

	if m.IsManuallyStopped(standby) {
		t.Fatalf("normal exit_code=0 session must not be marked manually stopped")
	}
	pubStandby := m.Public(standby, false)
	if pyjson.Truthy(pubStandby.Value("user_ended")) || pyjson.Truthy(pubStandby.Value("manually_stopped")) {
		t.Fatalf("normal standby session must not expose user_ended/manually_stopped, got %v", pubStandby)
	}
	if n := m.PatrolTurnEnds(time.Hour, now); n != 1 {
		t.Fatalf("expected PatrolTurnEnds to schedule standby session once, got %d", n)
	}
	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return strOr(objOr(standby.Meta.Value("turn_end")).Value("inspected_by")) == "assistant"
	})
}

func TestTurnInspectDiscardsResultWhenManuallyStoppedMidFlight(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	m.TurnInspector = func(_ context.Context, _ TurnInspectInput) (*TurnInspectResult, error) {
		close(entered)
		<-release
		return &TurnInspectResult{Outcome: "waiting", Reason: "need input", Questions: []string{"Continue?"}}, nil
	}

	var events atomic.Int32
	m.OnChange = func(_ *Session, ev SessionEvent) {
		if ev == EventTurnEnded {
			events.Add(1)
		}
	}

	s := makeTestSession(t, m, "s_stop_inflight", nil)
	m.mu.Lock()
	setTurnEndDoneLocked(s, "Finished step 1.")
	m.mu.Unlock()

	<-entered
	m.mu.Lock()
	s.Meta.Set("user_ended", true)
	m.mu.Unlock()

	close(release)
	waitUntil(t, 2*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.inspecting) == 0
	})

	m.mu.Lock()
	by := strOr(objOr(s.Meta.Value("turn_end")).Value("inspected_by"))
	outcome := strOr(objOr(s.Meta.Value("turn_end")).Value("outcome"))
	m.mu.Unlock()
	if by == "assistant" || outcome == "waiting" || events.Load() != 0 {
		t.Fatalf("mid-flight manual stop must discard inspector write-back: outcome=%q by=%q events=%d", outcome, by, events.Load())
	}
}
