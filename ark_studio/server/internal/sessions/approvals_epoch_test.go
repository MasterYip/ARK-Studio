// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Cross-process approval ID isolation and terminal-collision regression suite
// (T-1013 / T-1014).  Runs in `go-sessions-race` on every G1 (--push) and G2
// (--deploy) preflight to guarantee restarting a long-lived session process can
// never silently deadlock on reused JSON-RPC request IDs.

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestCodexAppApprovalAcrossRestart(t *testing.T) {
	m, _, _ := codexAppManager(t, t.TempDir())
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "codex",
		"prompt", "approve run 1",
		"access_mode", "full_access",
	), "http://127.0.0.1:1", "carol")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "run 1 approval accepted", func() bool {
		return strings.Contains(logText(m, s), "approval: accept") && metaOf(m, s, "turn_state") == "waiting"
	})
	m.mu.Lock()
	epoch1 := strOr(codexStateLocked(s).Value("epoch"))
	id1 := codexApprovalRequestIDLocked(s, 1)
	// Also inject a pre-epoch legacy "cx-1" terminal record (like s_202612250907418da935)
	// to prove legacy meta.json approvals never block restarted processes.
	approvals, _ := s.Meta.Value("approvals").([]any)
	approvals = append(approvals, pyjson.NewObject("id", "cx-1", "status", "allowed", "protocol", codexAppProtocol))
	s.Meta.Set("approvals", approvals)
	m.saveLocked(s)
	m.mu.Unlock()
	if epoch1 == "" || id1 != "cx-"+epoch1+"-1" {
		t.Fatalf("unexpected run 1 codex approval id: epoch=%q id=%q", epoch1, id1)
	}

	// Stop while waiting ends the first codex app-server process; ContinueSession
	// launches a brand-new process whose JSON-RPC server request counter restarts at 1.
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "run 1 stopped", func() bool { return !m.IsActive(s) })
	if _, err := m.ContinueSession(nil, s.ID, "approve run 2", ContinueOptions{Actor: "carol"}); err != nil {
		t.Fatalf("ContinueSession run 2: %v", err)
	}
	waitFor(t, "run 2 approval accepted without deadlock", func() bool {
		return strings.Count(logText(m, s), "approval: accept") >= 2 && metaOf(m, s, "turn_state") == "waiting"
	})
	m.mu.Lock()
	epoch2 := strOr(codexStateLocked(s).Value("epoch"))
	id2 := codexApprovalRequestIDLocked(s, 1)
	rec2 := findApprovalLocked(s, id2)
	m.mu.Unlock()
	if epoch2 == "" || epoch2 == epoch1 {
		t.Fatalf("expected distinct epoch after Continue restart: epoch1=%q epoch2=%q", epoch1, epoch2)
	}
	if rec2 == nil || rec2.Value("status") != "allowed" {
		t.Fatalf("run 2 approval missing or not allowed: id2=%q rec=%v", id2, rec2)
	}

	// Verify serverRequest/resolved resolves an epoch-scoped pending approval and
	// thread/status/changed tracks waitingOnApproval cleanly.
	m.mu.Lock()
	st := codexStateLocked(s)
	codexNoteThreadStatusLocked(st, pyjson.NewObject("status", pyjson.NewObject("type", "active", "activeFlags", []any{"waitingOnApproval"})))
	if strOr(st.Value("waiting_on_approval_at")) == "" {
		m.mu.Unlock()
		t.Fatal("expected waiting_on_approval_at to be set on waitingOnApproval")
	}
	pendingID := codexApprovalRequestIDLocked(s, 99)
	approvals, _ = s.Meta.Value("approvals").([]any)
	approvals = append(approvals, pyjson.NewObject("id", pendingID, "status", "pending", "protocol", codexAppProtocol))
	s.Meta.Set("approvals", approvals)
	m.mu.Unlock()

	m.codexResolveServerRequest(s, pyjson.NewObject("requestId", int64(99)))
	m.mu.Lock()
	resolved := findApprovalLocked(s, pendingID)
	codexNoteThreadStatusLocked(st, pyjson.NewObject("status", pyjson.NewObject("type", "idle", "activeFlags", []any{})))
	cleared := strOr(st.Value("waiting_on_approval_at")) == ""
	m.mu.Unlock()
	if resolved == nil || resolved.Value("status") != "expired" {
		t.Fatalf("expected scoped pending approval to expire on serverRequest/resolved, got %v", resolved)
	}
	if !cleared {
		t.Fatal("expected waiting_on_approval_at to clear when activeFlags no longer includes waitingOnApproval")
	}
}

func TestAntigravityACPApprovalAcrossRestartAndOptions(t *testing.T) {
	m, _ := agyACPManager(t)
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", PlatformAntigravity,
		"prompt", "run 1 perm",
		"access_mode", "read_only",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "run 1 acp turn finishes", func() bool {
		return m.streamTurnState(s) == "waiting"
	})
	m.mu.Lock()
	epoch1 := strOr(agyACPStateLocked(s).Value("epoch"))
	id1 := agyACPApprovalRequestIDLocked(s, 901)
	rec1 := findApprovalLocked(s, id1)
	m.mu.Unlock()
	if epoch1 == "" || id1 != "ag-"+epoch1+"-901" || rec1 == nil || rec1.Value("status") != "denied" {
		t.Fatalf("unexpected run 1 acp approval: epoch=%q id=%q rec=%v", epoch1, id1, rec1)
	}
	if len(objects(rec1.Value("acp_options"))) != 2 {
		t.Fatalf("expected acp_options to be preserved on approval record, got %v", rec1.Value("acp_options"))
	}

	// Stop while waiting ends the ACP process; ContinueSession launches a new
	// process that emits the exact same JSON-RPC request ID (901), which must NOT
	// collide or deadlock.
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "run 1 acp stopped", func() bool { return !m.IsActive(s) })
	if _, err := m.ContinueSession(nil, s.ID, "run 2 perm", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatalf("ContinueSession run 2 acp: %v", err)
	}
	waitFor(t, "run 2 acp turn finishes without deadlock", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		st := agyACPStateLocked(s)
		if st == nil || strOr(st.Value("epoch")) == epoch1 {
			return false
		}
		r := findApprovalLocked(s, agyACPApprovalRequestIDLocked(s, 901))
		return r != nil && r.Value("status") == "denied" && s.Meta.Value("turn_state") == "waiting"
	})

	// Verify antigravityACPApprovalFrame picks custom optionId from preserved acp_options for scope=always.
	customRec := pyjson.NewObject(
		"native_id", "7",
		"acp_options", []any{
			pyjson.NewObject("optionId", "custom_allow_always_id", "kind", "allow_always"),
			pyjson.NewObject("optionId", "custom_allow_once_id", "kind", "allow_once"),
		},
	)
	frame := antigravityACPApprovalFrame(customRec, true, "always")
	outcome := objOr(objOr(frame.Value("result")).Value("outcome"))
	if strOr(outcome.Value("optionId")) != "custom_allow_always_id" {
		t.Fatalf("expected custom allow_always optionId from acp_options, got %v", frame)
	}
}

func TestRegisterPermissionRequestNeverDropsStaleTerminalID(t *testing.T) {
	m := &Manager{}
	s := &Session{
		ID: "s_stale_perm_test",
		Meta: pyjson.NewObject(
			"id", "s_stale_perm_test",
			"turn", int64(1),
			"access_mode", "ask",
			"approvals", []any{
				// Legacy pre-epoch record without run_turn (e.g. historical meta.json cx-0)
				pyjson.NewObject("id", "cx-0", "status", "allowed", "protocol", codexAppProtocol),
				// Terminal demo-approval-1 from run_turn 1
				pyjson.NewObject("id", "demo-approval-1", "status", "allowed", "run_turn", int64(1), "protocol", ApprovalProtocol),
				// Active pending req-1 in current turn
				pyjson.NewObject("id", "req-pending", "status", "pending", "run_turn", int64(1), "protocol", ApprovalProtocol),
			},
		),
	}

	m.mu.Lock()
	// 1. Active pending duplicate in same turn MUST still deduplicate.
	if _, ok := resolveApprovalRequestIDLocked(s, "req-pending"); ok {
		m.mu.Unlock()
		t.Fatal("duplicate pending request_id must be skipped")
	}
	// 2. Terminal duplicate in the SAME run_turn MUST still deduplicate (relay replay).
	if _, ok := resolveApprovalRequestIDLocked(s, "demo-approval-1"); ok {
		m.mu.Unlock()
		t.Fatal("same-turn terminal replay must be skipped")
	}
	// 3. Legacy terminal record missing run_turn MUST NOT drop a new request.
	freshLegacy, ok := resolveApprovalRequestIDLocked(s, "cx-0")
	if !ok || freshLegacy == "" || freshLegacy == "cx-0" {
		m.mu.Unlock()
		t.Fatalf("legacy cx-0 collision must disambiguate, got id=%q ok=%v", freshLegacy, ok)
	}
	// 4. After ContinueSession advances turn -> 2, reused demo-approval-1 MUST NOT drop!
	s.Meta.Set("turn", int64(2))
	freshDemo, ok := resolveApprovalRequestIDLocked(s, "demo-approval-1")
	m.mu.Unlock()
	if !ok || freshDemo == "" || freshDemo == "demo-approval-1" || !strings.HasPrefix(freshDemo, "demo-approval-1-") {
		t.Fatalf("cross-turn demo-approval-1 must disambiguate instead of dropping, got id=%q ok=%v", freshDemo, ok)
	}
}

func TestCodexAppBeginClearsStaleSteerRequest(t *testing.T) {
	s := &Session{
		ID: "s_stale_steer",
		Meta: pyjson.NewObject("steer_queue", []any{
			pyjson.NewObject("id", "st_1", "status", "queued", "steer_request", int64(7)),
			pyjson.NewObject("id", "st_2", "status", "delivered", "steer_request", int64(5)),
		}),
	}
	clearStaleSteerRequestsLocked(s)
	q := objects(s.Meta.Value("steer_queue"))
	if q[0].Has("steer_request") {
		t.Fatal("expected queued entry to have stale steer_request cleared")
	}
	if !q[1].Has("steer_request") {
		t.Fatal("expected delivered entry to remain untouched")
	}
}
