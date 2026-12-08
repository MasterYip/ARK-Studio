// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package auth

// Session bookkeeping for a personal server (Go only): Settings shows how
// many sign-ins are active, and turning accounts off signs everybody out.

// ActiveSessions counts the unexpired sessions per username.
func (m *Manager) ActiveSessions() map[string]int {
	now := m.Clock()
	out := map[string]int{}
	m.mu.RLock()
	for _, s := range m.sessions {
		if float64(s.ExpiresAt) > now {
			out[s.Username]++
		}
	}
	m.mu.RUnlock()
	return out
}

// RevokeAll drops every session (also the saved ones) and returns the count.
func (m *Manager) RevokeAll() int {
	m.mu.Lock()
	n := len(m.sessions)
	m.sessions = map[string]*Session{}
	m.mu.Unlock()
	m.saveSessions()
	return n
}
