// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// Messages queued while a turn runs ("waiting for the next turn") start the
// next turn by themselves when that turn ends.  A stream session takes them
// from stdin (stream_input.go); a session that runs one process per turn
// (Codex, Gemini, one-shot Claude) gets the first queued message as its next
// turn here, the others stay queued, in order, for the turns after it.
//
// Not after the person stopped the turn (the queue waits for them), nor after
// a failed turn (a broken setup would use up the queue one failure at a
// time); "Send now" still works in both cases.

// firstQueuedLocked is the first message that waits for the next turn.
func firstQueuedLocked(s *Session) *pyjson.Object {
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("status") == "queued" {
			return e
		}
	}
	return nil
}

// queuedNextLocked reports whether a turn that just ended should start the
// next one from the queue (caller holds m.mu).
func queuedNextLocked(s *Session) bool {
	return firstQueuedLocked(s) != nil && !pyjson.Truthy(s.Meta.Value("closed")) &&
		!pyjson.Truthy(s.Meta.Value("user_ended")) && !isBudgetPausedMeta(s.Meta)
}

// runQueuedTurn sends the first queued message as the next turn of a
// session that is not running.  One at a time per session.  Reports whether a
// turn was started.
func (m *Manager) runQueuedTurn(s *Session) bool {
	if m.detaching.Load() {
		return false
	}
	m.mu.Lock()
	if m.draining == nil {
		m.draining = map[string]bool{}
	}
	if m.draining[s.ID] || m.isActiveLocked(s) || !queuedNextLocked(s) {
		m.mu.Unlock()
		return false
	}
	m.draining[s.ID] = true
	id := strOr(firstQueuedLocked(s).Value("id"))
	m.mu.Unlock()
	started := false
	defer func() {
		m.mu.Lock()
		delete(m.draining, s.ID)
		// If the turn we just started finished before draining cleared, kick
		// the next queued message so it is never stranded.
		more := started && !m.detaching.Load() && !m.isActiveLocked(s) && queuedNextLocked(s) &&
			strOr(s.Meta.Value("status")) != "errored"
		m.mu.Unlock()
		if more {
			go m.runQueuedTurn(s)
		}
	}()
	var h *Hooks
	if m.TurnHooks != nil {
		h = m.TurnHooks(s)
	}
	// SendSteerNow puts the message back in the queue (with its error) when
	// the turn cannot start.
	_, err := m.SendSteerNow(h, s.ID, id, "")
	started = err == nil
	return started
}

// DrainEndedQueues starts the next turn of sessions whose turn ended
// cleanly while messages waited for it, but no server saw the end (it came
// while the server restarted) or the server was older than the queue drain.
// Only turns that ended after the message was queued and within `within`
// count.  Returns how many sessions were started.
func (m *Manager) DrainEndedQueues(within time.Duration, now time.Time) int {
	started := 0
	for _, s := range m.all() {
		m.mu.Lock()
		due := !m.isActiveLocked(s) && strOr(s.Meta.Value("status")) == "stopped" && queuedNextLocked(s)
		if due {
			te, _ := s.Meta.Value("turn_end").(*pyjson.Object)
			outcome, at := "", ""
			if te != nil {
				outcome, at = strOr(te.Value("outcome")), strOr(te.Value("at"))
			}
			end, err := time.Parse(time.RFC3339Nano, at)
			queued, qerr := time.Parse(time.RFC3339Nano, strOr(firstQueuedLocked(s).Value("created_at")))
			due = (outcome == "done" || outcome == "waiting") && err == nil && now.Sub(end) <= within &&
				(qerr != nil || !queued.After(end))
		}
		m.mu.Unlock()
		if due && m.runQueuedTurn(s) {
			started++
			continue
		}
		if !due {
			m.consumeComplianceRecheck(s)
		}
	}
	return started
}
