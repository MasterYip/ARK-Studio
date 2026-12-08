// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// PendingLayer describes one setup layer ("project" or "user") that has valid
// unconfirmed changes ("draft", "stale", or "proposed") awaiting the viewer's
// confirmation.
type PendingLayer struct {
	Layer         string
	State         string
	Digest        string
	UpdatedAt     string
	UpdatedBy     string
	Baseline      string
	ChangeCount   int
	ResourceNames []string
	Summary       string
}

func pendingState(state string) bool {
	return state == "draft" || state == "stale" || state == "proposed"
}

func userProfileEmpty(profile *obj) bool {
	if profile == nil {
		return true
	}
	if len(listOr(profile.Value("resources"))) > 0 {
		return false
	}
	if pol := mapOf(profile.Value("policies")); pol != nil && pol.Len() > 0 {
		return false
	}
	if strings.TrimSpace(orStr(profile.Value("notes"))) != "" {
		return false
	}
	if len(listOr(profile.Value("unknowns"))) > 0 {
		return false
	}
	return true
}

func appendUniqueName(dst []string, seen map[string]bool, name string, max int) []string {
	n := strings.TrimSpace(name)
	if n == "" || seen[n] || (max > 0 && len(dst) >= max) {
		return dst
	}
	seen[n] = true
	return append(dst, n)
}

func (e *Env) buildPendingLayer(layer string, record *obj) PendingLayer {
	changes := e.Changes(record)
	baseline := str(changes.Value("baseline"))
	if baseline == "" {
		baseline = "none"
	}
	var names []string
	seen := map[string]bool{}
	var parts []string
	seenPart := map[string]bool{}
	changeCount := 0

	if baseline == "confirmed" {
		for _, raw := range listOr(changes.Value("resources")) {
			m := mapOf(raw)
			if m == nil {
				continue
			}
			changeCount++
			n := orStr(or(m.Value("name"), m.Value("id")))
			names = appendUniqueName(names, seen, n, 6)
			if n != "" {
				ch := orStr(m.Value("change"))
				prefix := ""
				switch ch {
				case "added":
					prefix = "+"
				case "removed":
					prefix = "-"
				}
				parts = appendUniqueName(parts, seenPart, prefix+n, 6)
			}
		}
		for _, raw := range listOr(changes.Value("fields")) {
			m := mapOf(raw)
			if m == nil {
				continue
			}
			changeCount++
			f := orStr(m.Value("field"))
			parts = appendUniqueName(parts, seenPart, f, 6)
		}
		for _, raw := range listOr(changes.Value("policies")) {
			m := mapOf(raw)
			if m == nil {
				continue
			}
			changeCount++
			f := orStr(m.Value("field"))
			if f != "" {
				parts = appendUniqueName(parts, seenPart, "policy:"+f, 6)
			}
		}
		for _, raw := range listOr(changes.Value("locations")) {
			m := mapOf(raw)
			if m == nil {
				continue
			}
			changeCount++
			r := orStr(m.Value("resource"))
			if idx := strings.LastIndex(r, "/"); idx >= 0 && idx+1 < len(r) {
				r = r[idx+1:]
			}
			names = appendUniqueName(names, seen, r, 6)
			parts = appendUniqueName(parts, seenPart, r, 6)
		}
	}

	if len(names) == 0 {
		prof := profileOf(record)
		for _, raw := range listOr(get(prof, "resources")) {
			m := mapOf(raw)
			if m == nil {
				continue
			}
			n := orStr(or(m.Value("name"), m.Value("id")))
			names = appendUniqueName(names, seen, n, 6)
			if len(parts) < 6 {
				parts = appendUniqueName(parts, seenPart, n, 6)
			}
		}
		if len(parts) == 0 && prof != nil {
			if objText := strings.TrimSpace(orStr(prof.Value("objective"))); objText != "" {
				r := []rune(objText)
				if len(r) > 80 {
					objText = string(r[:80]) + "…"
				}
				parts = append(parts, objText)
			}
		}
	}

	return PendingLayer{
		Layer:         layer,
		State:         str(record.Value("state")),
		Digest:        orStr(record.Value("digest")),
		UpdatedAt:     orStr(record.Value("updated_at")),
		UpdatedBy:     orStr(record.Value("updated_by")),
		Baseline:      baseline,
		ChangeCount:   changeCount,
		ResourceNames: names,
		Summary:       strings.Join(parts, ", "),
	}
}

// PendingConfirm returns the setup layers ("project", "user") that are valid,
// in state "draft", "stale", or "proposed", and confirmable by viewer v.
// It reads only the project layer and the viewer's own layer (skipping
// markdown rendering, device scans, and other users' files).
func (e *Env) PendingConfirm(v *Viewer) ([]PendingLayer, error) {
	if v == nil || v.Legacy || !v.CanWrite {
		return nil, nil
	}
	mu.Lock()
	defer mu.Unlock()

	project, err := e.loadProject()
	if err != nil {
		return nil, err
	}
	var out []PendingLayer
	if v.Admin {
		state := str(project.Value("state"))
		if pendingState(state) && pyjson.Truthy(project.Value("valid")) && !isUnreadableRecord(project) {
			out = append(out, e.buildPendingLayer("project", project))
		}
	}
	if v.User != "" {
		projectPolicies := mapOf(get(profileOf(project), "policies"))
		mine, err := e.loadUser(v.User, projectPolicies)
		if err != nil {
			return nil, err
		}
		state := str(mine.Value("state"))
		if pendingState(state) && pyjson.Truthy(mine.Value("valid")) && !isUnreadableRecord(mine) {
			// Skip host-only user drafts created by SetHost when the user layer has
			// never been confirmed and contains no resources, policies, notes, or unknowns.
			if state != "draft" || mapOf(mine.Value(SnapshotKey)) != nil || !userProfileEmpty(profileOf(mine)) {
				out = append(out, e.buildPendingLayer("user", mine))
			}
		}
	}
	return out, nil
}
