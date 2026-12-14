// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// New projects start with the server's accounts (T-0586, D-0391/D-0392).
// When a project is created, every server-scoped account of a sign-in
// harness whose filters let the new project use it is added to the project
// (ProjectAccounts), and the first of them per harness (in the switching
// order) becomes the project's default where the project has none.  That is
// the only way a server account reaches a session without being picked:
// the default lookup stays personal -> project (scope.go).  Existing
// projects are not backfilled; project managers add or remove accounts in
// the project's settings.

// ProjectAccountIDs are the server accounts added to projectID, in the
// order they were added.
func (d Data) ProjectAccountIDs(projectID string) []string {
	return append([]string(nil), d.ProjectAccounts[projectID]...)
}

// SeedProject adds to projectID every server account of a sign-in harness
// that allowed accepts, and makes the first per harness (switching order)
// the project's default where it has none.  Returns the ids added and the
// defaults set.  Idempotent.
func (d *Data) SeedProject(projectID string, allowed func(Account) bool) ([]string, map[string]string) {
	if projectID == "" {
		return nil, nil
	}
	have := map[string]bool{}
	for _, id := range d.ProjectAccounts[projectID] {
		have[id] = true
	}
	var added []string
	set := map[string]string{}
	for _, h := range Harnesses {
		if !HostHarness(h) {
			continue // DSH, Cursor: unchanged (their server setup still runs)
		}
		first := ""
		for _, id := range d.Candidates(h) {
			a, ok := d.Find(id)
			if !ok || a.EffectiveScope() != ScopeServer || (allowed != nil && !allowed(a)) {
				continue
			}
			if first == "" {
				first = id
			}
			if !have[id] {
				have[id] = true
				added = append(added, id)
			}
		}
		// Accounts the switching order excludes are still added, never the default.
		for _, a := range d.Accounts {
			if a.Harness == h && a.EffectiveScope() == ScopeServer && !have[a.ID] && (allowed == nil || allowed(a)) {
				have[a.ID] = true
				added = append(added, a.ID)
			}
		}
		if first != "" && d.Default(projectID, h) == "" {
			if d.Defaults == nil {
				d.Defaults = map[string]map[string]string{}
			}
			if d.Defaults[projectID] == nil {
				d.Defaults[projectID] = map[string]string{}
			}
			d.Defaults[projectID][h] = first
			set[h] = first
		}
	}
	if len(added) > 0 {
		if d.ProjectAccounts == nil {
			d.ProjectAccounts = map[string][]string{}
		}
		d.ProjectAccounts[projectID] = append(d.ProjectAccounts[projectID], added...)
		if d.ProjectAccountsConfigured == nil {
			d.ProjectAccountsConfigured = map[string]bool{}
		}
		d.ProjectAccountsConfigured[projectID] = true
	}
	return added, set
}

// ProjectAccountsRestricted reports whether projectID has an explicit
// server-account allowlist (seeded or saved via SetProjectAccounts,
// including an empty list). Legacy projects that never configured
// ProjectAccounts return false for backward compatibility.
func (d Data) ProjectAccountsRestricted(projectID string) bool {
	return projectID != "" && (d.ProjectAccountsConfigured[projectID] || len(d.ProjectAccounts[projectID]) > 0)
}

// ProjectAllowsServerAccount reports whether a server-scoped account id is
// allowed in projectID by its bound-account allowlist.
func (d Data) ProjectAllowsServerAccount(projectID, id string) bool {
	if !d.ProjectAccountsRestricted(projectID) {
		return true
	}
	for _, x := range d.ProjectAccounts[projectID] {
		if x == id {
			return true
		}
	}
	return false
}

// AllowedFor reports whether userID/username may use account a in projectID,
// enforcing scope ownership, admin member/project filters, and projectID's
// bound server-account allowlist when configured.
func (d Data) AllowedFor(a Account, userID, username, projectID string, admin, local bool) bool {
	if !AllowedFor(a, userID, username, projectID, admin, local) {
		return false
	}
	if a.EffectiveScope() == ScopeServer && projectID != "" {
		return d.ProjectAllowsServerAccount(projectID, a.ID)
	}
	return true
}

// SetProjectAccounts replaces the server accounts added to projectID with
// ids (each must be a server account allowed accepts).  A default that
// names a removed or unbound server account is dropped.
func (d *Data) SetProjectAccounts(projectID string, ids []string, allowed func(Account) bool) error {
	keep := map[string]bool{}
	var list []string
	for _, id := range ids {
		a, ok := d.Find(id)
		if !ok || a.EffectiveScope() != ScopeServer || (allowed != nil && !allowed(a)) {
			return errf(400, "MODEL_ACCOUNT_PROJECT_ACCOUNT", "That account cannot be added to this project.")
		}
		if !keep[id] {
			keep[id] = true
			list = append(list, id)
		}
	}
	for h, v := range d.Defaults[projectID] {
		if keep[v] {
			continue
		}
		if a, ok := d.Find(v); ok && a.EffectiveScope() == ScopeServer {
			delete(d.Defaults[projectID], h)
		}
	}
	if len(d.Defaults[projectID]) == 0 {
		delete(d.Defaults, projectID)
	}
	if len(d.Defaults) == 0 {
		d.Defaults = nil
	}
	if d.ProjectAccounts == nil {
		d.ProjectAccounts = map[string][]string{}
	}
	if len(list) == 0 {
		delete(d.ProjectAccounts, projectID)
	} else {
		d.ProjectAccounts[projectID] = list
	}
	if len(d.ProjectAccounts) == 0 {
		d.ProjectAccounts = nil
	}
	if d.ProjectAccountsConfigured == nil {
		d.ProjectAccountsConfigured = map[string]bool{}
	}
	d.ProjectAccountsConfigured[projectID] = true
	return nil
}

// forgetProjectAccount takes id out of every project's added accounts.
func (d *Data) forgetProjectAccount(id string) {
	for pid, ids := range d.ProjectAccounts {
		if left := without(ids, id); len(left) == 0 {
			delete(d.ProjectAccounts, pid)
		} else {
			d.ProjectAccounts[pid] = left
		}
	}
	if len(d.ProjectAccounts) == 0 {
		d.ProjectAccounts = nil
	}
}
