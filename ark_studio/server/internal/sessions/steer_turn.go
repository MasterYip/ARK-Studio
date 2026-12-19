// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"regexp"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/rnd"
)

// What ARK does around a person's steer into a running Claude Code
// stream-json turn (T-0733, D-0600; uptake detection: steer_uptake.go):
//
//   - marker: a person's steer written mid-turn starts with steerMarker
//     (with the steer's tag), so the model tells it from ARK's own messages
//     (ARK UPDATE, notices) and confirms it with "done: steer <tag>".
//   - resend (T-0741, D-0619; steer_confirm.go): when a turn ends cleanly,
//     the person's steers of that turn whose tag the agent did not write
//     are resent as one turn, at most steerResendLimit times each; a
//     confirmed steer causes no extra turn.  When a steer of that turn
//     starts the next turn by itself, the resend waits for that turn's end.
//   - hold: the account option "hold steers for the next turn"
//     (modelaccounts.Account.SteerHold, default SteerHoldDefault) queues a
//     person's steer like SteerOptions{Queue: true}; "Send now" bypasses it.
//   - injections: ARK UPDATE / background notices (SendInjection) wait in
//     meta.held_injections while a person's steer of the running turn is
//     pending, and are queued for the next turn when it ends.
//   - API errors: after a turn ended on an API error the next message
//     written starts with APIErrorNotice (once; meta.api_error_pending).

const (
	// APIErrorNotice opens the first message after a turn that died on an API error.
	APIErrorNotice = "Previous turn was interrupted by an API error; this is a new request."
	// SteerHoldDefault is the hold option of an account that never chose
	// (pending user decision D-0601: flip modelaccounts.SteerHoldDefault).
	SteerHoldDefault = modelaccounts.SteerHoldDefault
)

// steerHoldResolvers maps a Manager to its account lookup (the server wires
// it: SetSteerHoldResolver).
var steerHoldResolvers sync.Map

// SetSteerHoldResolver sets how the hold option of a session's model
// account (id "" = the harness's host account) is found.
func (m *Manager) SetSteerHoldResolver(fn func(accountID, harness string) (hold, ok bool)) {
	steerHoldResolvers.Store(m, fn)
}

// steerHold reports whether a person's steers to s wait for the next turn:
// meta.steer_hold (a session's own choice) wins, then its account's option.
func (m *Manager) steerHold(s *Session) bool {
	m.mu.Lock()
	own := s.Meta.Value("steer_hold")
	account, platform := strOr(s.Meta.Value("model_account")), strOr(s.Meta.Value("platform"))
	m.mu.Unlock()
	if b, ok := own.(bool); ok {
		return b
	}
	if fn, ok := steerHoldResolvers.Load(m); ok {
		if hold, found := fn.(func(string, string) (bool, bool))(account, platform); found {
			return hold
		}
	}
	return SteerHoldDefault
}

// claudeStreamLocked reports a Claude Code stream-json session (not the
// other long-lived harnesses that share meta.stream_input).
func claudeStreamLocked(s *Session) bool {
	return isStream(s) && !isCodexAppLocked(s) && !isAntigravityACPLocked(s) && !isDSHStreamLocked(s)
}

// deliverSteerStdin writes a steer item to a session that reads follow-up
// input on stdin (Claude Code stream-json, or a plain follow-up process) and
// marks it delivered.  A person's steer into a running Claude Code turn gets
// steerMarker (a tag to confirm, steer_confirm.go) and waits for its uptake;
// one that starts a turn is a new turn.
func (m *Manager) deliverSteerStdin(s *Session, item *pyjson.Object, text string, entries []*pyjson.Object, display string) error {
	t := trackOf(s)
	m.mu.Lock()
	claude := claudeStreamLocked(s)
	midTurn := claude && s.Meta.Value("turn_state") == "running"
	user := item != nil && item.Value("source") == "user"
	tag := ""
	if midTurn && user {
		if tag = strOr(item.Value("tag")); tag == "" {
			tag = nextSteerTagLocked(s)
		}
	}
	m.mu.Unlock()
	wire := text
	if tag != "" {
		wire = steerMarker(tag) + "\n" + text
		confirmTrackOf(s).await(tag)
	}
	mark := t.mark()
	if err := m.sendUserMessage(s, wire, entries, display, true); err != nil {
		return err
	}
	if item == nil {
		return nil
	}
	m.mu.Lock()
	item.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "stdin").Set("error", "")
	switch {
	case midTurn:
		item.Set("uptake", uptakePending).Set("uptake_mark", mark.calls).Set("uptake_mark_req", mark.requests).Set("uptake_head", uptakeHead(text))
		if tag != "" {
			item.Set("marked", true).Set("tag", tag).Set("confirm", confirmPending).Set("resends", 0)
		}
	case claude:
		uptakeNow(item)
	}
	m.saveLocked(s)
	m.mu.Unlock()
	return nil
}

// hasPendingUserSteerLocked reports a person's steer written into the
// running turn whose uptake is not settled yet (caller holds m.mu).
func hasPendingUserSteerLocked(s *Session) bool {
	for _, e := range pendingUptakeLocked(s) {
		if e.Value("source") == "user" {
			return true
		}
	}
	return false
}

// SendInjection writes ARK's own message (ARK UPDATE, background notices)
// like SendInput, except that while a person's steer of the running turn is
// pending it waits for the next turn (meta.held_injections).
func (m *Manager) SendInjection(h *Hooks, id, text string) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	hold := claudeStreamLocked(s) && s.Meta.Value("turn_state") == "running" && hasPendingUserSteerLocked(s) && strings.TrimSpace(text) != ""
	if hold {
		held, _ := s.Meta.Value("held_injections").([]any)
		s.Meta.Set("held_injections", append(append([]any{}, held...), text))
		m.saveLocked(s)
	}
	m.mu.Unlock()
	if hold {
		return m.Public(s, true), nil
	}
	return m.SendInput(h, id, text, nil)
}

// releaseInjectionsLocked queues the held injections as one message for
// the next turn (caller holds m.mu).
func releaseInjectionsLocked(s *Session) {
	held, _ := s.Meta.Value("held_injections").([]any)
	s.Meta.Delete("held_injections")
	var texts []string
	for _, h := range held {
		if t := strings.TrimSpace(pyjson.Str(h)); t != "" {
			texts = append(texts, t)
		}
	}
	if len(texts) == 0 {
		return
	}
	queue, _ := s.Meta.Value("steer_queue").([]any)
	item := pyjson.NewObject("id", "st_"+rnd.Hex("sessions", 4), "text", strings.Join(texts, "\n\n"), "status", "queued",
		"channel", "next_turn", "source", "ark", "created_at", NowISO(), "delivered_at", nil, "error", "")
	s.Meta.Set("steer_queue", append(append([]any{}, queue...), item))
}

// apiErrorRe recognizes a turn that died on the API, not on the work.
var apiErrorRe = regexp.MustCompile(`(?i)api error|\b(429|500|502|503|504|529)\b|overloaded|rate.?limit|econnreset|etimedout|econnrefused|socket hang up|fetch failed|connection (error|reset|refused)|network error|request timed out|internal server error|bad gateway|service unavailable`)

// isAPIErrorReason reports a result reason that names an API failure.
func isAPIErrorReason(reason string) bool { return apiErrorRe.MatchString(reason) }

// takeAPIErrorNotice opens payload with APIErrorNotice once after a turn
// that died on an API error.
func (m *Manager) takeAPIErrorNotice(s *Session, payload string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !pyjson.Truthy(s.Meta.Value("api_error_pending")) {
		return payload
	}
	s.Meta.Delete("api_error_pending")
	return APIErrorNotice + "\n\n" + payload
}

// steerTurnEndLocked settles the person's steers when a Claude Code turn
// ends (caller holds m.mu; fromTranscript: turnUptake).  It records an API
// error, queues held injections and returns the resend turn to send as the
// next turn ("" none; steer_confirm.go).
func (m *Manager) steerTurnEndLocked(s *Session, fromTranscript map[string]string, outcome, reason string, interrupted bool) (string, []steerResendPlan) {
	if !claudeStreamLocked(s) {
		return "", nil
	}
	due := confirmDueLocked(s)
	mid, newTurns := classifyUptakeLocked(s, fromTranscript, trackOf(s).mark())
	if outcome == "error" && !interrupted && isAPIErrorReason(reason) {
		s.Meta.Set("api_error_pending", true)
	}
	releaseInjectionsLocked(s)
	s.Meta.Delete("steer_followup_pending") // T-0733's deferred follow-up (now: the steers' confirm state)
	for _, e := range mid {
		if e.Value("confirm") == confirmPending {
			due = append(due, e)
		}
	}
	stopped := ""
	if interrupted {
		stopped = "stopped"
	} else if outcome == "error" {
		stopped = "failed"
	}
	tr := confirmTrackOf(s)
	newTurn := false
	for _, e := range newTurns {
		if e.Value("confirm") != confirmPending {
			newTurn = true
			continue
		}
		seen, known := tr.state(strOr(e.Value("tag")))
		switch {
		case seen:
			// Agent already wrote the confirmation tag during this turn;
			// stream uptake misclassified it (e.g. after a hot restart).
			e.Set("uptake", uptakeMidTurn)
			due = append(due, e)
		case !known:
			// Server restarted mid-turn: settle explicitly instead of
			// stranding the steer in confirm=pending / uptake=new_turn.
			due = append(due, e)
		case stopped != "":
			// The current turn was stopped or failed before taking the
			// steer in.  No automatic resend (D-0619), but settle it as
			// not_confirmed/stopped|failed rather than leaving it pending
			// forever if the next turn never starts.
			due = append(due, e)
		default:
			newTurn = true
		}
	}
	return settleConfirmsLocked(s, due, newTurn, stopped)
}
