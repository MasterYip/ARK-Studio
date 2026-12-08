// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestServerEffectiveScopeDefaultsAuthVsLocal(t *testing.T) {
	cfg := pyjson.NewObject("enabled", true)
	plain := pyjson.NewObject("name", "host-gpu", "host", "10.0.0.1", "enabled", true)

	if got := ServerEffectiveScopeFor(plain, cfg, false); got != "all" {
		t.Fatalf("local default scope = %q, want all", got)
	}
	if got := ServerEffectiveScopeFor(plain, cfg, true); got != "owner" {
		t.Fatalf("multi-user auth default scope = %q, want owner", got)
	}

	explicitAll := pyjson.NewObject("name", "shared", "host", "10.0.0.2", "enabled", true, "scope", "all")
	if got := ServerEffectiveScopeFor(explicitAll, cfg, true); got != "all" {
		t.Fatalf("explicit scope: all in auth mode = %q, want all", got)
	}

	owned := pyjson.NewObject("name", "alice-box", "host", "10.0.0.3", "enabled", true, "owner", "alice")
	if got := ServerEffectiveScopeFor(owned, cfg, false); got != "owner" {
		t.Fatalf("server with owner = %q, want owner", got)
	}

	teamSrv := pyjson.NewObject("name", "ml-box", "host", "10.0.0.4", "enabled", true, "allowed_teams", []any{"ml"})
	if got := ServerEffectiveScopeFor(teamSrv, cfg, true); got != "users" {
		t.Fatalf("server with allowed_teams = %q, want users", got)
	}

	projSrv := pyjson.NewObject("name", "alpha-box", "host", "10.0.0.5", "enabled", true, "projects", []any{"prj_alpha"})
	if got := ServerEffectiveScopeFor(projSrv, cfg, true); got != "projects" {
		t.Fatalf("server with projects = %q, want projects", got)
	}
}

func TestServerAccessAllowedMatrix(t *testing.T) {
	cfg := pyjson.NewObject("enabled", true)
	hostDefault := pyjson.NewObject("name", "host-default", "host", "10.0.0.1", "enabled", true)
	ownerAlice := pyjson.NewObject("name", "alice-gpu", "host", "10.0.0.2", "enabled", true, "scope", "owner", "owner", "alice")
	usersSrv := pyjson.NewObject("name", "team-gpu", "host", "10.0.0.3", "enabled", true, "scope", "users",
		"owner", "alice", "allowed_users", []any{"bob"}, "allowed_teams", []any{"ml-team"})
	projectsSrv := pyjson.NewObject("name", "alpha-gpu", "host", "10.0.0.4", "enabled", true, "scope", "projects",
		"projects", []any{"prj_alpha"})
	optInSrv := pyjson.NewObject("name", "optin-gpu", "host", "10.0.0.5", "enabled", true, "scope", "project")
	sharedSrv := pyjson.NewObject("name", "shared-gpu", "host", "10.0.0.6", "enabled", true, "scope", "all")
	disabledSrv := pyjson.NewObject("name", "off-gpu", "host", "10.0.0.7", "enabled", false, "scope", "all")

	cases := []struct {
		name string
		srv  *pyjson.Object
		ac   AccessContext
		want bool
	}{
		// Local mode preserves open default for non-restricted scopes.
		{"local default", hostDefault, AccessContext{AuthRequired: false, ProjectID: "p1"}, true},
		{"local projects match", projectsSrv, AccessContext{AuthRequired: false, ProjectID: "prj_alpha"}, true},
		{"local projects mismatch even if setup registered", projectsSrv, AccessContext{AuthRequired: false, ProjectID: "prj_beta", ProjectSetupRegistered: true}, false},
		{"local optin unregistered", optInSrv, AccessContext{AuthRequired: false, ProjectID: "p1", ProjectSetupRegistered: false}, false},
		{"local optin registered", optInSrv, AccessContext{AuthRequired: false, ProjectID: "p1", ProjectSetupRegistered: true}, true},
		{"disabled never allowed", disabledSrv, AccessContext{AuthRequired: false, IsOrgAdmin: true, CanUseGPU: true}, false},

		// Multi-user default "owner" hides host GPUs from regular members (even with CanUseGPU + ProjectSetupRegistered!).
		{"auth default owner hidden from member", hostDefault, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true, ProjectSetupRegistered: true}, false},
		{"auth default owner visible to org admin", hostDefault, AccessContext{AuthRequired: true, Actor: "admin", IsOrgAdmin: true}, true},

		// scope: owner with explicit owner.
		{"auth owner visible to owner", ownerAlice, AccessContext{AuthRequired: true, Actor: "alice", CanUseGPU: false}, true},
		{"auth owner visible to org admin", ownerAlice, AccessContext{AuthRequired: true, Actor: "boss", IsOrgAdmin: true}, true},
		{"auth owner hidden from other member despite setup", ownerAlice, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true, ProjectSetupRegistered: true}, false},

		// scope: users with allowed_users and allowed_teams.
		{"auth users visible to owner", usersSrv, AccessContext{AuthRequired: true, Actor: "alice"}, true},
		{"auth users visible to allowed_user", usersSrv, AccessContext{AuthRequired: true, Actor: "BOB"}, true},
		{"auth users visible to allowed_team", usersSrv, AccessContext{AuthRequired: true, Actor: "carol", UserTeams: []string{"ml-team"}}, true},
		{"auth users hidden from outsider despite setup", usersSrv, AccessContext{AuthRequired: true, Actor: "dave", CanUseGPU: true, ProjectSetupRegistered: true}, false},

		// scope: projects is a HARD ALLOWLIST (never bypassable by setup registration in another project).
		{"auth projects allowed in matching project with CanUseGPU", projectsSrv, AccessContext{AuthRequired: true, Actor: "bob", ProjectID: "prj_alpha", CanUseGPU: true}, true},
		{"auth projects denied without CanUseGPU", projectsSrv, AccessContext{AuthRequired: true, Actor: "bob", ProjectID: "prj_alpha", CanUseGPU: false}, false},
		{"auth projects denied in other project despite setup", projectsSrv, AccessContext{AuthRequired: true, Actor: "bob", ProjectID: "prj_beta", CanUseGPU: true, ProjectSetupRegistered: true}, false},
		{"auth projects denied when AllowedGPUServers excludes it", projectsSrv, AccessContext{AuthRequired: true, Actor: "bob", ProjectID: "prj_alpha", CanUseGPU: true, AllowedGPUServers: []string{"other-gpu"}}, false},

		// scope: project requires ProjectSetupRegistered + CanUseGPU.
		{"auth project optin denied when unregistered", optInSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true, ProjectSetupRegistered: false}, false},
		{"auth project optin denied without CanUseGPU", optInSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: false, ProjectSetupRegistered: true}, false},
		{"auth project optin allowed when registered + CanUseGPU", optInSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true, ProjectSetupRegistered: true}, true},

		// scope: all respects CanUseGPU and AllowedGPUServers.
		{"auth all allowed for admin", sharedSrv, AccessContext{AuthRequired: true, Actor: "boss", IsOrgAdmin: true}, true},
		{"auth all denied without CanUseGPU", sharedSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: false}, false},
		{"auth all allowed with CanUseGPU", sharedSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true}, true},
		{"auth all respects AllowedGPUServers allowlist", sharedSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true, AllowedGPUServers: []string{"shared-gpu"}}, true},
		{"auth all blocks unlisted server when AllowedGPUServers set", sharedSrv, AccessContext{AuthRequired: true, Actor: "bob", CanUseGPU: true, AllowedGPUServers: []string{"other-gpu"}}, false},
	}

	for _, tc := range cases {
		if got := ServerAccessAllowed(cfg, tc.srv, tc.ac); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAllowedAndDiscoverableServersAndSubmitForbidden(t *testing.T) {
	cfgYAML := `enabled: true
servers:
  - name: host-personal
    host: 10.0.0.1
  - name: alice-own
    host: 10.0.0.2
    scope: owner
    owner: alice
  - name: proj-a-only
    host: 10.0.0.3
    scope: projects
    projects: [prj_a]
  - name: optin-box
    host: 10.0.0.4
    scope: project
  - name: org-shared
    host: 10.0.0.5
    scope: all
queue:
  enabled: true
`
	svc, _ := scopeService(t, cfgYAML)

	// Non-admin member bob in prj_b with CanUseGPU=true cannot unlock owner/projects servers via setupRegistered.
	bobCtx := AccessContext{AuthRequired: true, Actor: "bob", ProjectID: "prj_b", CanUseGPU: true}
	setupAttempt := []string{"host-personal", "alice-own", "proj-a-only"}
	if got := strings.Join(svc.AllowedConfiguredServers(bobCtx, setupAttempt), ","); got != "org-shared" {
		t.Fatalf("bob allowed = %q, want org-shared", got)
	}
	if got := strings.Join(svc.DiscoverableServers(bobCtx, setupAttempt), ","); got != "org-shared" {
		t.Fatalf("bob discoverable = %q, want org-shared", got)
	}

	// Org admin in prj_b sees owner + shared + optin (in discover) but still respects projects hard allowlist.
	adminCtx := AccessContext{AuthRequired: true, Actor: "owner", IsOrgAdmin: true, ProjectID: "prj_b"}
	if got := strings.Join(svc.DiscoverableServers(adminCtx, nil), ","); got != "host-personal,alice-own,optin-box,org-shared" {
		t.Fatalf("admin discoverable = %q, want host-personal,alice-own,optin-box,org-shared", got)
	}

	// Scope with CanSubmit=false, CanSubmitSet=true returns 403 GPU_FORBIDDEN on submit.
	deniedScope := Scope{AuthRequired: true, CanSubmit: false, CanSubmitSet: true}
	if _, err := svc.QueueSubmitFor(deniedScope, pyjson.NewObject("command", "echo hi"), "bob", "prj_b", "", ""); err == nil {
		t.Fatal("expected 403 GPU_FORBIDDEN on QueueSubmitFor")
	} else if st, code := codeOf(err); st != 403 || code != CodeForbidden {
		t.Fatalf("submit error = %d %s, want 403 %s", st, code, CodeForbidden)
	}
	wfBody := pyjson.NewObject("steps", []any{pyjson.NewObject("step_id", "s1", "command", "echo hi")})
	if _, err := svc.QueueSubmitWorkflowWake(deniedScope, wfBody, "bob", "prj_b", "", "", Wake{}); err == nil {
		t.Fatal("expected 403 GPU_FORBIDDEN on QueueSubmitWorkflowWake")
	} else if st, code := codeOf(err); st != 403 || code != CodeForbidden {
		t.Fatalf("workflow submit error = %d %s, want 403 %s", st, code, CodeForbidden)
	}
}
