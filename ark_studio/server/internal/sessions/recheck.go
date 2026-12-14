// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// RecheckWaiting reads the last answer of sessions whose turn ended "done"
// before the waiting check existed (meta.turn_end without "checked"), and
// marks those that ask the person something as "waiting" (waiting.go). When
// Manager.TurnInspector is configured, recent finished sessions not yet
// semantically verified by the Assistant API are also queued for inspection.
// Sessions older than `within` are left alone. Returns how many became
// "waiting" immediately via fallback (plus any scheduled async inspections).
func (m *Manager) RecheckWaiting(within time.Duration, now time.Time) int {
	changed := m.recheckWaiting(within, now, m.lastAssistantText)
	if m.TurnInspector != nil {
		m.PatrolTurnEnds(within, now)
	}
	return changed
}

func (m *Manager) recheckWaiting(within time.Duration, now time.Time, lastAnswer func(id string) string) int {
	changed := 0
	for _, s := range m.all() {
		m.mu.Lock()
		if isManuallyStoppedMeta(s.Meta) {
			m.mu.Unlock()
			continue
		}
		te, ok := s.Meta.Value("turn_end").(*pyjson.Object)
		due := ok && strOr(te.Value("outcome")) == "done" && !pyjson.Truthy(te.Value("checked"))
		at := ""
		if ok {
			at = strOr(te.Value("at"))
		}
		m.mu.Unlock()
		if !due {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil && now.Sub(t) > within {
			continue
		}
		text := lastAnswer(s.ID)
		m.mu.Lock()
		if !isManuallyStoppedMeta(s.Meta) {
			te, ok = s.Meta.Value("turn_end").(*pyjson.Object)
			if ok && strOr(te.Value("outcome")) == "done" && !pyjson.Truthy(te.Value("checked")) {
				if w := WaitingOn(text); w != nil {
					te.Set("outcome", "waiting").Set("reason", limit(w.Questions[0], turnEndReasonMax)).
						Set("questions", strList(w.Questions)).Set("decisions", strList(w.Decisions))
					changed++
				}
				te.Set("checked", true)
				m.saveLocked(s)
			}
		}
		m.mu.Unlock()
	}
	return changed
}

// lastAssistantText is the newest assistant message of a session ("" when
// there is none).
func (m *Manager) lastAssistantText(id string) string {
	data, err := m.TranscriptPage(id, TranscriptOptions{Tail: 16})
	if err != nil || data == nil {
		return ""
	}
	items, _ := data.Value("items").([]any)
	for i := len(items) - 1; i >= 0; i-- {
		it, ok := items[i].(*pyjson.Object)
		if !ok || strOr(it.Value("type")) != "message" {
			continue
		}
		if strOr(it.Value("role")) == "user" {
			return ""
		}
		if strOr(it.Value("role")) == "assistant" {
			if text := strOr(it.Value("text")); text != "" {
				return text
			}
		}
	}
	return ""
}
