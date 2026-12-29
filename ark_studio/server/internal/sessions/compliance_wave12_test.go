// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestWaitingOnApprovalPhrasesWithoutQuestionMark(t *testing.T) {
	t.Parallel()
	positives := []string{
		"已整理完毕，请审阅上述修改。",
		"计划文档已写好，待你审批。",
		"方案如下，确认后我再开工。",
		"请确认无误后继续执行。",
		"同意后我再改代码。",
		"Summary complete. Awaiting your approval before deploying.",
		"Changes are staged; please review and approve.",
		"Let me know if approved so I can proceed.",
		"The patch is ready for your review.",
	}
	for _, text := range positives {
		if w := WaitingOn(text); w == nil || len(w.Questions) == 0 {
			t.Errorf("expected waiting for %q, got %+v", text, w)
		}
	}
	negatives := []string{
		"```md\nAwaiting your approval\n```",
		"> 请审阅这个旧方案",
		"I mentioned \"please review\" in the commit message and finished.",
		"The PR is still open to review by others; nothing needed from you.",
	}
	for _, text := range negatives {
		if w := WaitingOn(text); w != nil {
			t.Errorf("unexpected waiting for %q: %+v", text, w)
		}
	}
}

func TestComplianceEscalatedAndRecheckPending(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.ComplianceDeliver = func(_ *Session, _ string) error { return nil }
	s := makeTestSession(t, m, "s_escalate", map[string]any{"access_mode": "full_access"})

	// Exhaust the 2 consecutive nudges.
	for i, ts := range []string{"2026-12-28T01:00:00Z", "2026-12-28T01:01:00Z"} {
		m.mu.Lock()
		s.Meta.Set("turn_end", pyjson.NewObject("at", ts, "outcome", "waiting", "inspected_by", "assistant", "violation_kind", "unpushed_review"))
		m.mu.Unlock()
		if !m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, ts, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_review", InspectedBy: "assistant"}) {
			t.Fatalf("expected nudge %d to succeed", i+1)
		}
	}

	// 3rd consecutive violation sets compliance_escalated = true.
	t3 := "2026-12-28T01:02:00Z"
	m.mu.Lock()
	s.Meta.Set("turn_end", pyjson.NewObject("at", t3, "outcome", "waiting", "inspected_by", "assistant", "violation_kind", "unpushed_question"))
	m.mu.Unlock()
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t3, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_question", InspectedBy: "assistant"}) {
		t.Fatal("expected 3rd consecutive violation to stop at cap")
	}
	m.mu.Lock()
	escalated := pyjson.Truthy(objOr(s.Meta.Value("turn_end")).Value("compliance_escalated"))
	m.mu.Unlock()
	if !escalated {
		t.Fatal("expected turn_end.compliance_escalated=true at cap")
	}

	// Human message clears counter and escalation flag.
	m.mu.Lock()
	resetComplianceNudgesLocked(s, "real human message")
	escalated = pyjson.Truthy(objOr(s.Meta.Value("turn_end")).Value("compliance_escalated"))
	m.mu.Unlock()
	if escalated {
		t.Fatal("expected compliance_escalated cleared after real human message")
	}

	// Queued steer sets compliance_recheck_pending; DrainEndedQueues consumes it after steer drains.
	t4 := "2026-12-28T01:03:00Z"
	m.mu.Lock()
	s.Meta.Set("turn_end", pyjson.NewObject("at", t4, "outcome", "waiting", "inspected_by", "assistant", "violation_kind", "unpushed_review"))
	s.Meta.Set("steer_queue", []any{pyjson.NewObject("id", "q1", "status", "queued", "text", "wait")})
	m.mu.Unlock()
	if m.maybeAutoCorrectCompliance(s, TurnInspectInput{SessionID: s.ID}, t4, &TurnInspectResult{Outcome: "waiting", ViolationKind: "unpushed_review", InspectedBy: "assistant"}) {
		t.Fatal("must defer while steer is queued")
	}
	m.mu.Lock()
	pending := pyjson.Truthy(contextStateLocked(s).Value("compliance_recheck_pending"))
	m.mu.Unlock()
	if !pending {
		t.Fatal("expected compliance_recheck_pending=true when skipped for queued steer")
	}

	// Drain steer queue and verify DrainEndedQueues consumes compliance_recheck_pending and nudges once.
	m.mu.Lock()
	s.Meta.Delete("steer_queue")
	m.mu.Unlock()
	m.DrainEndedQueues(24*time.Hour, time.Now())
	m.mu.Lock()
	stillPending := pyjson.Truthy(contextStateLocked(s).Value("compliance_recheck_pending"))
	autoCorr := pyjson.Truthy(objOr(s.Meta.Value("turn_end")).Value("auto_correcting"))
	m.mu.Unlock()
	if stillPending || !autoCorr {
		t.Fatalf("expected recheck consumed and auto_correcting=true, got pending=%v auto_correcting=%v", stillPending, autoCorr)
	}
}

func TestDetectTurnCodeEditsAndComplianceToggle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := &Session{Folder: dir, Meta: pyjson.NewObject()}
	rows := []string{
		string(pyjson.Dumps(pyjson.NewObject("t", "2026-12-28T01:00:00Z", "line", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/repo/old_turn.go"}}]}}`))),
		string(pyjson.Dumps(pyjson.NewObject("t", "2026-12-28T01:01:00Z", "kind", "input", "line", "› fix bug"))),
		string(pyjson.Dumps(pyjson.NewObject("t", "2026-12-28T01:01:05Z", "line", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/repo/docs/plan.md"}}]}}`))),
		string(pyjson.Dumps(pyjson.NewObject("t", "2026-12-28T01:01:06Z", "line", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/repo/server/main.go"}}]}}`))),
		string(pyjson.Dumps(pyjson.NewObject("t", "2026-12-28T01:01:07Z", "line", `{"type":"tool_use","tool_name":"edit_file","parameters":{"path":"/repo/web/app.js"}}`))),
	}
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := DetectTurnCodeEdits(s)
	want := []string{"/repo/server/main.go", "/repo/web/app.js"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectTurnCodeEdits() = %v, want %v", got, want)
	}

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sess := makeTestSession(t, m, "s_20261228102240aaaaaa", nil)
	pub, err := m.SetComplianceAutoCorrect(sess.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if pub.Value("compliance_auto_correct") != false {
		t.Fatalf("expected compliance_auto_correct=false, got %v", pub.Value("compliance_auto_correct"))
	}
	pub2, err := m.SetComplianceAutoCorrect(sess.ID, true)
	if err != nil || pub2.Value("compliance_auto_correct") != true {
		t.Fatalf("expected compliance_auto_correct=true, got %v err=%v", pub2.Value("compliance_auto_correct"), err)
	}
}
