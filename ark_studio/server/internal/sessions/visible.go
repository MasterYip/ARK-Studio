// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// IDStatus is one session's id and display status, and what else a session
// list shows of it (title, closed, shared) so a rename or a close is
// announced as a change too.
type IDStatus struct {
	ID, Status, Title string
	Closed, Shared    bool
}

// Visible lists the sessions of projectID that (user, admin) may see:
// SessionManager.list() filtered like Handler._accessible_session_ids
// (session_context.can_view: admin, shared, or the owner = meta "actor").
func (m *Manager) Visible(projectID, user string, admin bool) []IDStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []IDStatus
	for _, id := range m.order {
		meta := m.sessions[id].Meta
		project, _ := meta.Value("project").(*pyjson.Object)
		pid := ""
		if project != nil {
			pid = pyjson.Str(or(project.Value("id"), ""))
		}
		if pid != projectID {
			continue
		}
		owner := pyjson.Str(or(meta.Value("actor"), ""))
		if !(admin || pyjson.Truthy(meta.Value("shared")) || (owner != "" && strings.EqualFold(owner, user))) {
			continue
		}
		out = append(out, IDStatus{ID: pyjson.Str(meta.Value("id")), Status: displayOnly(m.displayStatus(meta)),
			Title: strOr(meta.Value("title")), Closed: isManuallyStoppedMeta(meta),
			Shared: pyjson.Truthy(meta.Value("shared"))})
	}
	return out
}

func displayOnly(status, _ string) string { return status }

// Candidate is a session the Inbox may hand an item to (server
// inbox_triage.go): what the person and the model see of it.
type Candidate struct {
	ID, Title, Platform, PlatformLabel, Status, Owner, TaskRef string
	Shared, Closed, Active, Stream                             bool
	LastActivity                                               time.Time
	Units                                                      []string // task_ref and linked units
}

// Candidates are the sessions of projectID, newest activity first.
func (m *Manager) Candidates(projectID string) []Candidate {
	m.mu.Lock()
	defer m.mu.Unlock()
	labels := map[string]string{}
	for _, p := range m.Presets {
		labels[pyjson.Str(p.Value("id"))] = pyjson.Str(p.Value("label"))
	}
	var out []Candidate
	for _, id := range m.order {
		s := m.sessions[id]
		meta := s.Meta
		if strOr(objOr(meta.Value("project")).Value("id")) != projectID {
			continue
		}
		status, _ := m.displayStatus(meta)
		c := Candidate{ID: pyjson.Str(or(meta.Value("id"), id)), Title: strOr(meta.Value("title")),
			Platform: strOr(meta.Value("platform")), Status: status, Owner: strOr(meta.Value("actor")),
			TaskRef: strOr(meta.Value("task_ref")), Shared: pyjson.Truthy(meta.Value("shared")),
			Closed: isManuallyStoppedMeta(meta), Active: m.isActiveLocked(s), Stream: isStream(s)}
		c.PlatformLabel = labels[c.Platform]
		if t, ok := parseISO(meta.Value("last_activity_at")); ok {
			c.LastActivity = t
		} else if t, ok := parseISO(meta.Value("created_at")); ok {
			c.LastActivity = t
		}
		if c.TaskRef != "" {
			c.Units = append(c.Units, c.TaskRef)
		}
		if l, ok := meta.Value("linked_units").([]any); ok {
			for _, u := range l {
				if s := strOr(u); s != "" && s != c.TaskRef {
					c.Units = append(c.Units, s)
				}
			}
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastActivity.After(out[j].LastActivity) })
	return out
}
