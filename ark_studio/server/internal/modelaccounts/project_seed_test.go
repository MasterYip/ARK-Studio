// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSeedProject(t *testing.T) {
	srv := func(id, h string) Account {
		return Account{ID: id, Harness: h, Scope: ScopeServer, AllMembers: true, AllProjects: true}
	}
	d := Data{Accounts: []Account{
		srv("a1", HarnessCodex), srv("a2", HarnessCodex), srv("c1", HarnessClaude),
		{ID: "p1", Harness: HarnessCodex, Scope: ScopePersonal, OwnerUserID: "u1"},
		{ID: "x1", Harness: HarnessCodex, Scope: ScopeServer, AllMembers: true, Projects: []string{"other"}},
		srv("d1", HarnessDSH),
	},
		Defaults:  map[string]map[string]string{"prj": {HarnessClaude: "keep"}},
		Switching: map[string]SwitchPolicy{HarnessCodex: {Order: []string{"a2", "a1"}}},
	}
	allowed := func(a Account) bool { return Allowed(a, "ann", "prj", false, false) }
	added, set := d.SeedProject("prj", allowed)
	if !reflect.DeepEqual(added, []string{"a2", "a1", "c1"}) {
		t.Fatalf("added: %v", added) // no personal, filtered-out or DSH account
	}
	// The switching order picks the default; an existing default stays.
	if !reflect.DeepEqual(set, map[string]string{HarnessCodex: "a2"}) || d.Default("prj", HarnessClaude) != "keep" {
		t.Fatalf("defaults: %v %v", set, d.Defaults)
	}
	if again, set := d.SeedProject("prj", allowed); len(again) != 0 || len(set) != 0 {
		t.Fatalf("not idempotent: %v %v", again, set)
	}
	// The default lookup reaches it through the project only.
	if got := d.ResolveDefault("u2", "prj", HarnessCodex); got != "a2" {
		t.Fatalf("resolve: %q", got)
	}
	if got := d.ResolveDefault("u2", "elsewhere", HarnessCodex); got != "" {
		t.Fatalf("no server fallback: %q", got)
	}

	// Removing an account from the project drops the default naming it.
	if err := d.SetProjectAccounts("prj", []string{"a1", "c1"}, nil); err != nil {
		t.Fatal(err)
	}
	if d.Default("prj", HarnessCodex) != "" || !reflect.DeepEqual(d.ProjectAccountIDs("prj"), []string{"a1", "c1"}) {
		t.Fatalf("remove: %v %v", d.Defaults, d.ProjectAccounts)
	}
	if err := d.SetProjectAccounts("prj", []string{"p1"}, nil); err == nil {
		t.Fatal("a personal account cannot be added to a project")
	}
	// Deleting or moving an account takes it out of every project.
	d.Forget("a1")
	if !reflect.DeepEqual(d.ProjectAccountIDs("prj"), []string{"c1"}) {
		t.Fatalf("forget: %v", d.ProjectAccounts)
	}
	if _, err := d.ToPersonal("c1", "u1"); err != nil {
		t.Fatal(err)
	}
	if d.ProjectAccounts != nil {
		t.Fatalf("to personal: %v", d.ProjectAccounts)
	}
}

func TestProjectAccountsAllowlistAndConfiguredJSON(t *testing.T) {
	srv1 := Account{ID: "ma_srv00001", Harness: HarnessCodex, Scope: ScopeServer, AllMembers: true, AllProjects: true}
	srv2 := Account{ID: "ma_srv00002", Harness: HarnessCodex, Scope: ScopeServer, AllMembers: true, AllProjects: true}
	proj := Account{ID: "ma_prj00001", Harness: HarnessCodex, Scope: ScopeProject, ProjectID: "prj_1"}
	pers := Account{ID: "ma_per00001", Harness: HarnessCodex, Scope: ScopePersonal, OwnerUserID: "u_ana"}

	// Legacy project: ProjectAccounts never configured -> all admin-visible server accounts allowed.
	d := Data{
		Accounts: []Account{srv1, srv2, proj, pers},
		Defaults: map[string]map[string]string{"prj_1": {HarnessCodex: srv1.ID}},
	}
	if d.ProjectAccountsRestricted("prj_1") {
		t.Fatal("legacy project should not be restricted")
	}
	if !d.AllowedFor(srv1, "u_ana", "ana", "prj_1", false, false) || !d.AllowedFor(srv2, "u_ana", "ana", "prj_1", false, false) {
		t.Fatal("legacy project should allow both server accounts")
	}

	// Explicitly configure to [srv2]: srv1 blocked, stale server default dropped.
	if err := d.SetProjectAccounts("prj_1", []string{srv2.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if !d.ProjectAccountsRestricted("prj_1") || d.Default("prj_1", HarnessCodex) != "" {
		t.Fatalf("configured state: restricted=%v defaults=%v", d.ProjectAccountsRestricted("prj_1"), d.Defaults)
	}
	if d.AllowedFor(srv1, "u_ana", "ana", "prj_1", false, false) {
		t.Fatal("unbound server account srv1 must be denied")
	}
	if !d.AllowedFor(srv2, "u_ana", "ana", "prj_1", false, false) ||
		!d.AllowedFor(proj, "u_ana", "ana", "prj_1", false, false) ||
		!d.AllowedFor(pers, "u_ana", "ana", "prj_1", false, false) {
		t.Fatal("bound server, project-owned, and personal accounts must be allowed")
	}

	// Set a project-owned default, then empty the server allowlist:
	// server accounts must stay blocked even across JSON roundtrip, while project-owned default stays.
	d.Defaults = map[string]map[string]string{"prj_1": {HarnessCodex: proj.ID}}
	if err := d.SetProjectAccounts("prj_1", []string{}, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Data
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	if !loaded.ProjectAccountsRestricted("prj_1") {
		t.Fatalf("empty allowlist lost after JSON roundtrip: %s", raw)
	}
	if loaded.AllowedFor(srv1, "u_ana", "ana", "prj_1", true, true) || loaded.AllowedFor(srv2, "u_ana", "ana", "prj_1", true, true) {
		t.Fatal("explicitly emptied project must allow 0 server accounts")
	}
	if !loaded.AllowedFor(proj, "u_ana", "ana", "prj_1", false, false) || loaded.Default("prj_1", HarnessCodex) != proj.ID {
		t.Fatalf("project-owned account/default affected by server allowlist: %+v", loaded.Defaults)
	}
}

func TestResolveDefaultReasonAndErrNoAccount(t *testing.T) {
	d := Data{
		Accounts: []Account{
			{ID: "ma_prj00001", Harness: HarnessCodex, Scope: ScopeProject, ProjectID: "prj_1"},
			{ID: "ma_per00001", Harness: HarnessCodex, Scope: ScopePersonal, OwnerUserID: "u_ana"},
		},
		Defaults:         map[string]map[string]string{"prj_1": {HarnessCodex: "ma_prj00001"}},
		PersonalDefaults: map[string]map[string]string{"u_ana": {HarnessCodex: "ma_per00001"}},
	}
	if id, r := d.ResolveDefaultReason("u_ana", "prj_1", HarnessCodex); id != "ma_per00001" || r != ReasonPersonalDefault {
		t.Fatalf("personal default: %q %q", id, r)
	}
	d.PersonalPrefer = map[string]bool{"u_ana": false}
	if id, r := d.ResolveDefaultReason("u_ana", "prj_1", HarnessCodex); id != "ma_prj00001" || r != ReasonProjectDefault {
		t.Fatalf("project default: %q %q", id, r)
	}
	if id, r := d.ResolveDefaultReason("u_ana", "prj_empty", HarnessCodex); id != "ma_per00001" || r != ReasonPersonalFallback {
		t.Fatalf("personal fallback: %q %q", id, r)
	}
	if id, r := d.ResolveDefaultReason("u_bob", "prj_empty", HarnessCodex); id != "" || r != "" {
		t.Fatalf("none: %q %q", id, r)
	}
	e := ErrNoAccount(HarnessCodex)
	if !strings.Contains(e.Message, "Settings › Personal › My coding agents") || strings.Contains(e.Message, "Agent access") {
		t.Fatalf("ErrNoAccount message: %q", e.Message)
	}
}
