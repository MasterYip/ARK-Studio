// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Stalled Codex turns (D-0067, 2026-11-30).  T-0205 saw Codex turns where
// the model was at capacity or rate limited (429): Codex retried
// ("Reconnecting…"), gave up ("exceeded retry limit") and then neither ended
// the turn nor exited, so the session looked busy for good.  A Codex turn
// whose last event was such an error, and that sent nothing after it for
// CodexStallTimeout (5 minutes; ARK_CODEX_STALL sets another duration, "off"
// turns it off), ends as failed:
//
//   - app server (codex_app.go): the turn ends (turn/interrupt) and the
//     process stays for the next message;
//   - codex exec: the process is ended.
//
// The turn_end says why, and messages queued meanwhile start the next turn
// as after any other turn.
//
//   meta.codex_stall  {at, error}: set by such an error, removed by any
//                     later event of the turn.

import (
	"os"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// CodexStallTimeout is how long a Codex turn may stay silent after a
// capacity or rate-limit error (0: never ended).
var CodexStallTimeout = codexStallFromEnv(os.Getenv("ARK_CODEX_STALL"))

func codexStallFromEnv(v string) time.Duration {
	v = pytext.Lower(pytext.Strip(v))
	switch v {
	case "0", "off", "false", "no":
		return 0
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return 5 * time.Minute
}

var codexStallWords = []string{"retry limit", "429", "too many requests", "capacity", "overloaded", "reconnecting",
	"rate limit", "ratelimit", "toomanyfailedattempts", "stream disconnected", "streamdisconnected"}

// codexStallError reports an error after which Codex may go quiet: capacity,
// rate limits, retries.
func codexStallError(text string) bool {
	low := strings.ToLower(text)
	for _, w := range codexStallWords {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// observeCodexExecStall follows the events of a `codex exec` turn: a
// capacity or rate-limit error starts the clock, any other event stops it.
func (m *Manager) observeCodexExecStall(s *Session, line string) {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return
	}
	msg, stall := "", false
	if strings.Contains(text, `"error"`) {
		if obj, ok := jsonLineObject(text); ok && obj.Value("type") == "error" {
			msg = strOr(obj.Value("message"))
			stall = codexStallError(msg)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if strOr(s.Meta.Value("platform")) != "codex" || isCodexAppLocked(s) {
		return
	}
	if stall {
		s.Meta.Set("codex_stall", pyjson.NewObject("at", NowISO(), "error", msg))
		m.saveLocked(s)
	} else if s.Meta.Has("codex_stall") {
		s.Meta.Delete("codex_stall")
		m.saveLocked(s)
	}
}

// codexStallWatch ends the Codex turns that stalled (the stream reaper
// calls it every 30 seconds).
func (m *Manager) codexStallWatch(now time.Time) {
	if CodexStallTimeout <= 0 {
		return
	}
	for _, s := range m.all() {
		m.mu.Lock()
		st, _ := s.Meta.Value("codex_stall").(*pyjson.Object)
		app := isCodexAppLocked(s)
		due := false
		if st != nil && s.proc != nil && s.proc.running() && !s.stopRequested && (!app || s.Meta.Value("turn_state") != "waiting") {
			if at, ok := parseISO(st.Value("at")); ok && now.Sub(at) >= CodexStallTimeout {
				due = true
			}
		}
		m.mu.Unlock()
		switch {
		case due && app:
			m.codexStall(s)
		case due:
			m.codexExecStall(s)
		}
	}
}

func codexStallReason(st *pyjson.Object) string {
	return "Codex stopped after an error and sent nothing for " + CodexStallTimeout.String() + ": " + strOr(st.Value("error"))
}

// codexStall ends a stalled app-server turn as failed and asks Codex to
// stop it; the queue goes on.
func (m *Manager) codexStall(s *Session) {
	m.mu.Lock()
	st := codexStateLocked(s)
	stall, _ := s.Meta.Value("codex_stall").(*pyjson.Object)
	if st == nil || stall == nil {
		m.mu.Unlock()
		return
	}
	turn, thread := strOr(st.Value("turn")), strOr(st.Value("thread"))
	reason := codexStallReason(stall)
	s.Meta.Delete("codex_stall")
	st.Delete("turn_usage")
	st.Set("turn", "")
	if turn != "" {
		st.Set("ended_turn", turn) // its late turn/completed changes nothing
	}
	s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
	setTurnEndLocked(s, "error", reason)
	m.saveLocked(s)
	m.mu.Unlock()
	m.appendEvent(s, "stdout", codexLine("type", "turn.failed", "error", pyjson.NewObject("message", reason), "app", true), "")
	if turn != "" {
		_, _, _ = m.codexRPC(s, "turn/interrupt", pyjson.NewObject("threadId", thread, "turnId", turn), nil)
	}
	m.guardAfterTurn(s)
	m.notify(s, EventTurnEnded)
	m.codexDrain(s)
}

// codexExecStall ends a stalled `codex exec` process; finish records the
// failed turn and starts the queued message.
func (m *Manager) codexExecStall(s *Session) {
	m.mu.Lock()
	stall, _ := s.Meta.Value("codex_stall").(*pyjson.Object)
	p := s.proc
	if stall == nil || p == nil || !p.running() {
		m.mu.Unlock()
		return
	}
	reason := codexStallReason(stall)
	s.Meta.Delete("codex_stall")
	s.codexStalled = reason
	m.saveLocked(s)
	m.mu.Unlock()
	m.appendEvent(s, "stdout", codexLine("type", "turn.failed", "error", pyjson.NewObject("message", reason)), "")
	go m.terminate(p)
}
