// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

func setupCapabilitiesOrg(t *testing.T) (*Manager, context.Context) {
	t.Helper()
	if len(AvatarColors) == 0 {
		AvatarColors = []string{"#4f46e5"}
	}
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	ctx := context.Background()
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	projects := []*pyjson.Object{
		pyjson.NewObject("id", "prj_1", "name", "Alpha", "path", "/tmp/alpha.ark"),
		pyjson.NewObject("id", "prj_secret", "name", "Secret", "path", "/tmp/secret.ark"),
	}
	if err := m.Bootstrap(ctx, "Boss", hash, false, projects); err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{
		"adam":     "admin",
		"ana":      "member",
		"bob":      "member",
		"outsider": "member",
		"vic":      "viewer",
	} {
		if _, err := m.CreateUser(ctx, "Boss", pyjson.NewObject("username", name, "password", "correct horse battery", "role", role)); err != nil {
			t.Fatal(err)
		}
	}
	return m, ctx
}

// TestCapabilitiesMigrationLegacyDB verifies that opening a pre-T-0495 SQLite DB
// lacking capabilities_json on project_grants, team_grants, and project_invites
// migrates all three tables idempotently.
func TestCapabilitiesMigrationLegacyDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy_org.sqlite3")
	db, err := sqlitedb.Open(path, sqlitedb.Options{Journal: "DELETE", Readers: 1, ForeignKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(store.OrgSchema); err != nil {
		t.Fatal(err)
	}
	legacyInvite := `CREATE TABLE project_invites(
		id TEXT PRIMARY KEY,
		project_id TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		hint TEXT NOT NULL DEFAULT '',
		permission TEXT NOT NULL,
		allow_signup INTEGER NOT NULL DEFAULT 1,
		label TEXT NOT NULL DEFAULT '',
		max_uses INTEGER NOT NULL DEFAULT 1,
		uses INTEGER NOT NULL DEFAULT 0,
		created_by TEXT NOT NULL,
		created_at TEXT NOT NULL,
		expires_at TEXT NOT NULL,
		revoked_at TEXT,
		revoked_by TEXT,
		last_used_at TEXT
	)`
	if err := db.Exec(legacyInvite); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// First open runs migration; second open confirms idempotency.
	for i := 0; i < 2; i++ {
		m, err := Open(path, 2)
		if err != nil {
			t.Fatalf("open %d: %v", i+1, err)
		}
		for _, table := range []string{"project_grants", "team_grants", "project_invites"} {
			rows, err := m.rows(context.Background(), "PRAGMA table_info("+table+")")
			if err != nil {
				t.Fatalf("pragma %s: %v", table, err)
			}
			found := false
			for _, r := range rows {
				if r.Str("name") == "capabilities_json" {
					found = true
				}
			}
			if !found {
				t.Fatalf("table %s missing capabilities_json after open %d", table, i+1)
			}
		}
		_ = m.Close()
	}
}

func TestProjectCapabilitiesDefaultsOverridesAndPrecedence(t *testing.T) {
	m, ctx := setupCapabilitiesOrg(t)

	// Org owner and admin always have all 6 capabilities without grants.
	for _, user := range []string{"Boss", "adam"} {
		caps, err := m.ProjectCapabilities(ctx, user, "prj_1")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(caps, AllCapabilities()) {
			t.Errorf("%s caps = %+v, want all true", user, caps)
		}
	}

	// Multi-user write default: edit_graph/edit_files/run_agents true; use_gpu/manage_* false.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject("user", "ana", "permission", "write")); err != nil {
		t.Fatal(err)
	}
	anaID, _ := m.UserIDFor(ctx, "ana")
	for _, ref := range []string{"ana", anaID} {
		caps, err := m.ProjectCapabilities(ctx, ref, "prj_1")
		if err != nil {
			t.Fatal(err)
		}
		want := Capabilities{EditGraph: true, EditFiles: true, RunAgents: true, UseGPU: false, ManageProject: false, ManageMembers: false}
		if !reflect.DeepEqual(caps, want) {
			t.Errorf("write default for %q = %+v, want %+v", ref, caps, want)
		}
	}

	// Explicit overrides round-trip via GrantProject, including allowed_gpu_servers.
	res, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana",
		"permission", "write",
		"capabilities", pyjson.NewObject(
			"use_gpu", true,
			"edit_files", false,
			"manage_project", true,
			"allowed_gpu_servers", []any{"gpu-b", "gpu-a", "gpu-a"},
		),
	))
	if err != nil {
		t.Fatal(err)
	}
	resCaps, _ := res.Value("capabilities").(*pyjson.Object)
	if resCaps == nil || resCaps.Value("use_gpu") != true || resCaps.Value("edit_files") != false || resCaps.Value("manage_project") != true {
		t.Fatalf("GrantProject returned capabilities = %v", resCaps)
	}
	caps, err := m.ProjectCapabilities(ctx, "ana", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	want := Capabilities{
		EditGraph:         true,
		EditFiles:         false,
		RunAgents:         true,
		UseGPU:            true,
		ManageProject:     true,
		ManageMembers:     false,
		AllowedGPUServers: []string{"gpu-a", "gpu-b"},
	}
	if !reflect.DeepEqual(caps, want) {
		t.Fatalf("overridden caps = %+v, want %+v", caps, want)
	}

	// Validation rejects unknown capability keys and non-bool values.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana", "permission", "write", "capabilities", pyjson.NewObject("bogus_cap", true),
	)); err == nil {
		t.Fatal("expected error for unknown capability")
	} else {
		var oe *Error
		if !errors.As(err, &oe) || oe.Code != "CAPABILITY_INVALID" {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	// Team grant union + direct user explicit false override precedence.
	teamA, err := m.CreateTeam(ctx, "Boss", pyjson.NewObject("name", "ml-a"))
	if err != nil {
		t.Fatal(err)
	}
	teamB, err := m.CreateTeam(ctx, "Boss", pyjson.NewObject("name", "ml-b"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tid := range []string{pyjson.Str(teamA.Value("id")), pyjson.Str(teamB.Value("id"))} {
		if _, err := m.AddTeamMember(ctx, "Boss", tid, pyjson.NewObject("user", "bob")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject(
		"team_id", teamA.Value("id"), "permission", "write",
		"capabilities", pyjson.NewObject("use_gpu", true, "allowed_gpu_servers", []any{"gpu-1"}),
	)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject(
		"team_id", teamB.Value("id"), "permission", "read",
		"capabilities", pyjson.NewObject("use_gpu", true, "allowed_gpu_servers", []any{"gpu-2"}),
	)); err != nil {
		t.Fatal(err)
	}
	bobCaps, err := m.ProjectCapabilities(ctx, "bob", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if !bobCaps.UseGPU || !bobCaps.EditGraph || !reflect.DeepEqual(bobCaps.AllowedGPUServers, []string{"gpu-1", "gpu-2"}) {
		t.Fatalf("team union caps for bob = %+v", bobCaps)
	}

	// Direct user explicit false override beats team grant!
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "bob", "permission", "write",
		"capabilities", pyjson.NewObject("use_gpu", false, "run_agents", false),
	)); err != nil {
		t.Fatal(err)
	}
	bobCaps, err = m.ProjectCapabilities(ctx, "bob", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if bobCaps.UseGPU || bobCaps.RunAgents || !bobCaps.EditGraph || len(bobCaps.AllowedGPUServers) != 0 {
		t.Fatalf("direct explicit false should override team grant, got %+v", bobCaps)
	}
}

func TestOrgViewerHardCeiling(t *testing.T) {
	m, ctx := setupCapabilitiesOrg(t)
	bossID, _ := m.UserIDFor(ctx, "Boss")
	vicID, _ := m.UserIDFor(ctx, "vic")

	// Even with an explicit admin direct grant AND an admin team grant, org viewer stays capped at read / all caps false.
	if err := m.SetProjectGrantWithCapabilities(ctx, "prj_1", vicID, "admin", `{"use_gpu":true,"edit_graph":true,"manage_project":true}`, bossID); err != nil {
		t.Fatal(err)
	}
	team, err := m.CreateTeam(ctx, "Boss", pyjson.NewObject("name", "admins"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddTeamMember(ctx, "Boss", pyjson.Str(team.Value("id")), pyjson.NewObject("user", "vic")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject("team_id", team.Value("id"), "permission", "admin")); err != nil {
		t.Fatal(err)
	}

	perm, err := m.ProjectPermission(ctx, "vic", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if perm != "read" {
		t.Fatalf("org viewer ProjectPermission = %q, want %q", perm, "read")
	}
	caps, err := m.ProjectCapabilities(ctx, "vic", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(caps, NoneCapabilities()) {
		t.Fatalf("org viewer ProjectCapabilities = %+v, want all false", caps)
	}
}

func TestInviteCapabilitiesRoundTrip(t *testing.T) {
	m, ctx := setupCapabilitiesOrg(t)

	invObj, token, _, err := m.CreateInvite(ctx, "Boss", "prj_1", pyjson.NewObject(
		"permission", "write",
		"max_uses", int64(2),
		"capabilities", pyjson.NewObject("use_gpu", true, "edit_files", false, "allowed_gpu_servers", []any{"h200-a"}),
	))
	if err != nil {
		t.Fatal(err)
	}
	icaps, _ := invObj.Value("capabilities").(*pyjson.Object)
	if icaps == nil || icaps.Value("use_gpu") != true || icaps.Value("edit_files") != false {
		t.Fatalf("CreateInvite capabilities = %v", icaps)
	}
	prev, err := m.PreviewInvite(ctx, token, "")
	if err != nil {
		t.Fatal(err)
	}
	pcaps, _ := prev.Value("capabilities").(*pyjson.Object)
	if pcaps == nil || pcaps.Value("use_gpu") != true || pcaps.Value("edit_files") != false {
		t.Fatalf("PreviewInvite capabilities = %v", pcaps)
	}

	// Existing member accepts invite -> capabilities applied.
	if _, err := m.AcceptInvite(ctx, token, "ana"); err != nil {
		t.Fatal(err)
	}
	got, err := m.ProjectCapabilities(ctx, "ana", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	want := Capabilities{
		EditGraph:         true,
		EditFiles:         false,
		RunAgents:         true,
		UseGPU:            true,
		AllowedGPUServers: []string{"h200-a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("AcceptInvite capabilities = %+v, want %+v", got, want)
	}

	// New account signs up via invite -> capabilities applied too.
	lookup, uname, err := m.SignupCheck(ctx, token, "newuser", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, err := m.SignupWithInvite(ctx, lookup, uname, "New User", hash); err != nil {
		t.Fatal(err)
	}
	gotNew, err := m.ProjectCapabilities(ctx, "newuser", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotNew, want) {
		t.Fatalf("SignupWithInvite capabilities = %+v, want %+v", gotNew, want)
	}
}

func TestOrgAdminIncludedInProjectMemberAndEnumerationClosure(t *testing.T) {
	m, ctx := setupCapabilitiesOrg(t)

	// Org admin adam has no manual project_grants row, yet ProjectMember and ProjectMemberNames include adam.
	isMem, err := m.ProjectMember(ctx, "adam", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if !isMem {
		t.Fatal("expected org admin adam to be a ProjectMember of prj_1")
	}
	names, err := m.ProjectMemberNames(ctx, "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	foundAdam := false
	for _, n := range names {
		if pyjson.Str(n.Value("username")) == "adam" {
			foundAdam = true
		}
	}
	if !foundAdam {
		t.Fatalf("expected org admin adam in ProjectMemberNames, got %v", names)
	}

	// Setup grants: ana and bob on prj_1; outsider NOT on prj_1; secretTeam granted prj_secret.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject("user", "ana", "permission", "write")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject("user", "bob", "permission", "write")); err != nil {
		t.Fatal(err)
	}
	secretTeam, err := m.CreateTeam(ctx, "Boss", pyjson.NewObject("name", "secret-team"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantTeam(ctx, "Boss", "prj_secret", pyjson.NewObject("team_id", secretTeam.Value("id"), "permission", "write")); err != nil {
		t.Fatal(err)
	}

	// Non-admin ana calling ProjectDetail(prj_1): must NOT see outsider or bob's grant or secret-team.
	detail, err := m.ProjectDetail(ctx, "ana", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range detail.Value("members").([]any) {
		u := item.(*pyjson.Object)
		if pyjson.Str(u.Value("username")) == "outsider" {
			t.Fatalf("non-admin ProjectDetail leaked unrelated org user outsider")
		}
	}
	grants := detail.Value("grants").([]any)
	if len(grants) != 1 || pyjson.Str(grants[0].(*pyjson.Object).Value("username")) != "ana" {
		t.Fatalf("non-admin ProjectDetail grants should only include caller ana, got %v", grants)
	}
	if teams := detail.Value("teams").([]any); len(teams) != 0 {
		t.Fatalf("non-admin ProjectDetail leaked org teams: %v", teams)
	}

	// Org admin adam calling ProjectDetail(prj_1): sees full org members & teams.
	adminDetail, err := m.ProjectDetail(ctx, "adam", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	sawOutsider := false
	for _, item := range adminDetail.Value("members").([]any) {
		if pyjson.Str(item.(*pyjson.Object).Value("username")) == "outsider" {
			sawOutsider = true
		}
	}
	if !sawOutsider || len(adminDetail.Value("teams").([]any)) != 1 {
		t.Fatalf("admin ProjectDetail should include full org members and teams")
	}

	// Non-admin ana calling ListTeamsFor / OrgOverview: secret-team's prj_secret grant is filtered out!
	teamsForAna, err := m.ListTeamsFor(ctx, "ana")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range teamsForAna {
		teamObj := item.(*pyjson.Object)
		for _, g := range teamObj.Value("grants").([]any) {
			if pyjson.Str(g.(*pyjson.Object).Value("project_id")) == "prj_secret" {
				t.Fatalf("ListTeamsFor leaked inaccessible project prj_secret to ana")
			}
		}
	}
	overviewAna, err := m.OrgOverview(ctx, "ana")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range overviewAna.Value("teams").([]any) {
		teamObj := item.(*pyjson.Object)
		for _, g := range teamObj.Value("grants").([]any) {
			if pyjson.Str(g.(*pyjson.Object).Value("project_id")) == "prj_secret" {
				t.Fatalf("OrgOverview leaked inaccessible project prj_secret to ana")
			}
		}
	}
}

func TestGrantPreservesCapabilitiesWhenOmitted(t *testing.T) {
	m, ctx := setupCapabilitiesOrg(t)
	anaID, _ := m.UserIDFor(ctx, "ana")
	bobID, _ := m.UserIDFor(ctx, "bob")

	userCapsRaw := func(uid string) string {
		t.Helper()
		r, ok, err := m.row(ctx, "SELECT capabilities_json FROM project_grants WHERE project_id='prj_1' AND user_id=?", uid)
		if err != nil || !ok {
			t.Fatalf("read user grant caps: ok=%v err=%v", ok, err)
		}
		return r.Str("capabilities_json")
	}
	teamCapsRaw := func(tid string) string {
		t.Helper()
		r, ok, err := m.row(ctx, "SELECT capabilities_json FROM team_grants WHERE project_id='prj_1' AND team_id=?", tid)
		if err != nil || !ok {
			t.Fatalf("read team grant caps: ok=%v err=%v", ok, err)
		}
		return r.Str("capabilities_json")
	}

	// --- User grants ---
	// (d) Brand-new grant without capabilities defaults to "{}".
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject("user", "ana", "permission", "write")); err != nil {
		t.Fatalf("new user grant without caps: %v", err)
	}
	if got := userCapsRaw(anaID); got != "{}" {
		t.Fatalf("new user grant capabilities_json = %q, want {}", got)
	}

	// (c) Explicitly passing new capabilities updates them.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana", "permission", "write",
		"capabilities", pyjson.NewObject(
			"use_gpu", true,
			"edit_files", false,
			"allowed_gpu_servers", []any{"gpu-b", "gpu-a"},
		),
	)); err != nil {
		t.Fatalf("set explicit user caps: %v", err)
	}
	storedCustom := userCapsRaw(anaID)
	if storedCustom == "{}" {
		t.Fatalf("expected non-empty capabilities_json after explicit set")
	}

	// (a) Updating permission with capabilities omitted preserves capabilities_json.
	res, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject("user", "ana", "permission", "admin"))
	if err != nil {
		t.Fatalf("update user permission omitting caps: %v", err)
	}
	if got := userCapsRaw(anaID); got != storedCustom {
		t.Fatalf("omitted caps overwrote user capabilities_json: got %q, want %q", got, storedCustom)
	}
	resCaps, _ := res.Value("capabilities").(*pyjson.Object)
	if resCaps == nil || resCaps.Value("use_gpu") != true || resCaps.Value("edit_files") != false || resCaps.Value("manage_project") != true {
		t.Fatalf("returned capabilities did not reflect preserved overrides: %v", resCaps)
	}
	eff, err := m.ProjectCapabilities(ctx, "ana", "prj_1")
	if err != nil {
		t.Fatal(err)
	}
	if !eff.UseGPU || eff.EditFiles || !eff.ManageProject || !reflect.DeepEqual(eff.AllowedGPUServers, []string{"gpu-a", "gpu-b"}) {
		t.Fatalf("effective user caps after omitted-caps permission update = %+v", eff)
	}

	// (b) Explicitly passing {} resets capabilities_json to "{}".
	resReset, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana", "permission", "write", "capabilities", pyjson.NewObject(),
	))
	if err != nil {
		t.Fatalf("reset user caps with {}: %v", err)
	}
	if got := userCapsRaw(anaID); got != "{}" {
		t.Fatalf("explicit {} user capabilities_json = %q, want {}", got)
	}
	eff, _ = m.ProjectCapabilities(ctx, "ana", "prj_1")
	if eff.UseGPU || !eff.EditFiles || len(eff.AllowedGPUServers) != 0 {
		t.Fatalf("user caps after explicit {} reset = %+v (res=%v)", eff, resReset)
	}

	// Explicit null also resets capabilities_json to "{}".
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana", "permission", "write",
		"capabilities", pyjson.NewObject("use_gpu", true, "allowed_gpu_servers", []any{"gpu-a"}),
	)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana", "permission", "write", "capabilities", nil,
	)); err != nil {
		t.Fatalf("reset user caps with explicit null: %v", err)
	}
	if got := userCapsRaw(anaID); got != "{}" {
		t.Fatalf("explicit null user capabilities_json = %q, want {}", got)
	}

	// --- Team grants ---
	team, err := m.CreateTeam(ctx, "Boss", pyjson.NewObject("name", "gpu-squad"))
	if err != nil {
		t.Fatal(err)
	}
	tid := pyjson.Str(team.Value("id"))
	if _, err := m.AddTeamMember(ctx, "Boss", tid, pyjson.NewObject("user", "bob")); err != nil {
		t.Fatal(err)
	}

	// (d) Brand-new team grant without capabilities defaults to "{}".
	if _, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject("team_id", tid, "permission", "write")); err != nil {
		t.Fatalf("new team grant without caps: %v", err)
	}
	if got := teamCapsRaw(tid); got != "{}" {
		t.Fatalf("new team grant capabilities_json = %q, want {}", got)
	}

	// (c) Explicitly passing new team capabilities updates them.
	if _, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject(
		"team_id", tid, "permission", "write",
		"capabilities", pyjson.NewObject("use_gpu", true, "edit_files", false, "allowed_gpu_servers", []any{"gpu-t1"}),
	)); err != nil {
		t.Fatalf("set explicit team caps: %v", err)
	}
	storedTeamCustom := teamCapsRaw(tid)

	// (a) Updating team permission with capabilities omitted preserves capabilities_json.
	tRes, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject("team_id", tid, "permission", "read"))
	if err != nil {
		t.Fatalf("update team permission omitting caps: %v", err)
	}
	if got := teamCapsRaw(tid); got != storedTeamCustom {
		t.Fatalf("omitted caps overwrote team capabilities_json: got %q, want %q", got, storedTeamCustom)
	}
	tCaps, _ := tRes.Value("capabilities").(*pyjson.Object)
	if tCaps == nil || tCaps.Value("use_gpu") != true || tCaps.Value("edit_files") != false {
		t.Fatalf("returned team capabilities missing preserved overrides: %v", tCaps)
	}
	bobEff, _ := m.ProjectCapabilities(ctx, "bob", "prj_1")
	if !bobEff.UseGPU || bobEff.EditFiles || !reflect.DeepEqual(bobEff.AllowedGPUServers, []string{"gpu-t1"}) {
		t.Fatalf("bob effective caps via team after omitted-caps update = %+v", bobEff)
	}

	// (b) Explicitly passing {} resets team capabilities_json to "{}".
	if _, err := m.GrantTeam(ctx, "Boss", "prj_1", pyjson.NewObject(
		"team_id", tid, "permission", "write", "capabilities", pyjson.NewObject(),
	)); err != nil {
		t.Fatalf("reset team caps with {}: %v", err)
	}
	if got := teamCapsRaw(tid); got != "{}" {
		t.Fatalf("explicit {} team capabilities_json = %q, want {}", got)
	}

	// --- Ceiling / escalation checks when capabilities is omitted ---
	// Give ana custom GPU capability; give bob manage_members WITHOUT use_gpu.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "ana", "permission", "write",
		"capabilities", pyjson.NewObject("use_gpu", true, "allowed_gpu_servers", []any{"gpu-1"}),
	)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "bob", "permission", "write",
		"capabilities", pyjson.NewObject("manage_members", true),
	)); err != nil {
		t.Fatal(err)
	}
	// bob lacks use_gpu -> updating ana without capabilities MUST be blocked (preserved use_gpu exceeds bob's ceiling).
	if _, err := m.GrantProject(ctx, "bob", "prj_1", pyjson.NewObject("user", "ana", "permission", "read")); err == nil {
		t.Fatalf("expected GRANT_ABOVE_OWN when manager without use_gpu updates grant with preserved use_gpu")
	} else {
		var oe *Error
		if !errors.As(err, &oe) || oe.Code != "GRANT_ABOVE_OWN" {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if p, _ := m.ProjectPermission(ctx, "ana", "prj_1"); p != "write" {
		t.Fatalf("blocked grant update mutated ana permission to %q", p)
	}
	// Give bob use_gpu restricted to gpu-other -> still cannot retain ana's gpu-1.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "bob", "permission", "write",
		"capabilities", pyjson.NewObject("manage_members", true, "use_gpu", true, "allowed_gpu_servers", []any{"gpu-other"}),
	)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantProject(ctx, "bob", "prj_1", pyjson.NewObject("user", "ana", "permission", "read")); err == nil {
		t.Fatalf("expected GRANT_ABOVE_OWN when manager's GPU allowlist excludes preserved gpu-1")
	}
	// Once bob holds admin (unrestricted all caps), bob CAN update ana's permission omitting caps and preserve them.
	if _, err := m.GrantProject(ctx, "Boss", "prj_1", pyjson.NewObject(
		"user", "bob", "permission", "admin", "capabilities", pyjson.NewObject(),
	)); err != nil {
		t.Fatal(err)
	}
	_ = bobID
	if _, err := m.GrantProject(ctx, "bob", "prj_1", pyjson.NewObject("user", "ana", "permission", "read")); err != nil {
		t.Fatalf("project admin updating ana omitting caps: %v", err)
	}
	anaAfter, _ := m.ProjectCapabilities(ctx, "ana", "prj_1")
	if !anaAfter.UseGPU || !reflect.DeepEqual(anaAfter.AllowedGPUServers, []string{"gpu-1"}) {
		t.Fatalf("project admin omitted-caps update lost ana GPU overrides: %+v", anaAfter)
	}
}
