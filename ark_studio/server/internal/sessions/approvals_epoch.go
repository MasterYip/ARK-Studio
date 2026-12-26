// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Cross-process approval request ID isolation and terminal-collision fallback
// (T-1013 / T-1014):
//
// Long-lived JSON-RPC backends (`codex app-server`, `agy acp`, and all Generic
// ACP `acp:*` engines) restart their server-initiated request ID counter at 0
// or 1 whenever `ContinueSession` spawns a fresh process after an idle close or
// stop, while historical terminal records remain in `meta.approvals`.  Scoping
// each protocol's `request_id` with a per-process `epoch` prevents collisions
// by construction (and preserves replay deduplication across server detach/
// resume of the SAME process), while `resolveApprovalRequestIDLocked` provides
// a universal safety net so demo/custom adapters or legacy pre-epoch records
// can never silently drop a new process's approval request and deadlock.

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/rnd"
)

func newApprovalEpoch() string { return rnd.Hex("sessions", 4) }

func scopedApprovalRequestID(st *pyjson.Object, prefix string, id any) string {
	raw := pyjson.Str(id)
	if st != nil {
		if epoch := strOr(st.Value("epoch")); epoch != "" {
			return prefix + "-" + epoch + "-" + raw
		}
	}
	return prefix + "-" + raw
}

func codexApprovalRequestIDLocked(s *Session, id any) string {
	return scopedApprovalRequestID(codexStateLocked(s), "cx", id)
}

func (m *Manager) codexApprovalRequestID(s *Session, id any) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return codexApprovalRequestIDLocked(s, id)
}

func agyACPApprovalRequestIDLocked(s *Session, id any) string {
	return scopedApprovalRequestID(agyACPStateLocked(s), "ag", id)
}

func (m *Manager) agyACPApprovalRequestID(s *Session, id any) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return agyACPApprovalRequestIDLocked(s, id)
}

// findCodexApprovalLocked locates a Codex approval by its current epoch-scoped
// ID first, falling back to an in-flight legacy `cx-<id>` record during rolling
// upgrades (never matching historical terminal records from prior runs).
func findCodexApprovalLocked(s *Session, id any) *pyjson.Object {
	if r := findApprovalLocked(s, codexApprovalRequestIDLocked(s, id)); r != nil {
		return r
	}
	if r := findApprovalLocked(s, "cx-"+pyjson.Str(id)); r != nil && r.Value("status") == "pending" {
		return r
	}
	return nil
}

// resolveApprovalRequestIDLocked enforces idempotent deduplication within the
// SAME process run while guaranteeing a fresh process run can never be silently
// dropped by a historical terminal record sharing the same short ID (e.g.
// `demo-approval-1`, `req-1`, or legacy pre-epoch `cx-0` / `ag-1`).
func resolveApprovalRequestIDLocked(s *Session, requestID string) (string, bool) {
	if requestID == "" {
		return "ap_" + rnd.Hex("sessions", 6), true
	}
	existing := findApprovalLocked(s, requestID)
	if existing == nil {
		return requestID, true
	}
	if existing.Value("status") == "pending" {
		return "", false
	}
	currentTurn := intOr(s.Meta.Value("turn"), 0)
	if existing.Has("run_turn") && intOr(existing.Value("run_turn"), -1) == currentTurn {
		return "", false
	}
	for i := 0; i < 8; i++ {
		candidate := requestID + "-" + rnd.Hex("sessions", 3)
		if findApprovalLocked(s, candidate) == nil {
			return candidate, true
		}
	}
	return requestID + "-" + rnd.Hex("sessions", 6), true
}

// clearStaleSteerRequestsLocked strips leftover in-flight RPC markers from
// queued steer entries when a brand-new Codex process starts (e.g. after a
// crash/restart with KeepQueue=true) so codexDrain will not skip them forever.
func clearStaleSteerRequestsLocked(s *Session) {
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("status") == "queued" && e.Has("steer_request") {
			e.Delete("steer_request")
		}
	}
}

// codexNoteThreadStatusLocked tracks Codex `thread/status/changed`
// `waitingOnApproval` flags on `meta.codex_app` for observability.
func codexNoteThreadStatusLocked(st *pyjson.Object, p *pyjson.Object) {
	if st == nil || p == nil {
		return
	}
	flags := stringsOfAny(objOr(p.Value("status")).Value("activeFlags"))
	waiting := false
	for _, f := range flags {
		if f == "waitingOnApproval" {
			waiting = true
			break
		}
	}
	if waiting {
		if strOr(st.Value("waiting_on_approval_at")) == "" {
			st.Set("waiting_on_approval_at", NowISO())
		}
	} else {
		st.Delete("waiting_on_approval_at")
	}
}

func (m *Manager) codexHandleThreadStatus(st, p *pyjson.Object) {
	m.mu.Lock()
	codexNoteThreadStatusLocked(st, p)
	m.mu.Unlock()
}

func (m *Manager) codexResolveServerRequest(s *Session, p *pyjson.Object) {
	m.mu.Lock()
	if r := findCodexApprovalLocked(s, p.Value("requestId")); r != nil && r.Value("status") == "pending" {
		r.Set("status", "expired").Set("message", "Codex no longer waits for this decision").Set("decided_at", NowISO()).Set("decided_by", "adapter")
		m.saveLocked(s)
	}
	m.mu.Unlock()
}
