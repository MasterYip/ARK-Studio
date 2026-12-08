// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Session read tokens (ARK_READ_TOKEN; D-0043, 2026-11-28).  A session's
// read token reaches the task-agent API only while the session runs: it is
// revoked when the process ends (stopped, closed, exited, errored, a failed
// start) and when ARK starts and finds the session ended.  A running
// session that has been idle longer than ReadTokenIdleTTL is refused too.
// Continuing a session issues a fresh token.  meta.json, which stores it,
// is written owner-only (0600).

import (
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
)

// ReadTokenIdleTTL is how long a running session's read token stays valid
// without activity (6 months / 180 days, matching sessionTokenTTL; still
// revoked immediately when the session ends or is deleted).
var ReadTokenIdleTTL = 180 * 24 * time.Hour

// Sessions is every known session (oldest first).
func (m *Manager) Sessions() []*Session { return m.all() }

func newReadToken() string { return rnd.URLSafe("sessions", 24) }

// readTokenLive reports whether s's read token may be used now.
func (m *Manager) readTokenLive(s *Session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.isActiveLocked(s) {
		return false
	}
	if last, ok := parseISO(s.Meta.Value("last_activity_at")); ok && clock.Now().Sub(last) > ReadTokenIdleTTL {
		return false
	}
	return true
}

// revokeReadTokenLocked forgets the session's read token (caller holds m.mu
// and saves).
func revokeReadTokenLocked(s *Session) {
	s.Meta.Delete("read_token")
	s.Meta.Set("read_token_revoked_at", NowISO())
}
