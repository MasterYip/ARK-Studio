// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestScopeAccessAndLegacyDefault(t *testing.T) {
	// Legacy account without Scope defaults safely to "server".
	legacy := Account{ID: "ma_000001", Label: "Legacy", Harness: HarnessCodex, Method: MethodAPIKey, KeyEnv: "OPENAI_API_KEY", AllMembers: true, AllProjects: true}
	if legacy.EffectiveScope() != ScopeServer {
		t.Fatalf("legacy scope = %q", legacy.EffectiveScope())
	}
	if !AllowedFor(legacy, "u_ana", "ana", "prj_1", false, false) {
		t.Fatal("legacy server account should allow member")
	}

	// Project-scoped account is shared for all members of its project only.
	proj, err := Normalize(Account{ID: "ma_000002", Label: "Proj", Harness: HarnessClaude, Method: MethodAPIKey,
		KeyEnv: "CLAUDE_RELAY", Scope: ScopeProject, ProjectID: "prj_team"})
	if err != nil {
		t.Fatal(err)
	}
	if proj.EffectiveScope() != ScopeProject || !AllowedFor(proj, "u_ana", "ana", "prj_team", false, false) {
		t.Fatal("project-scoped account should allow any project member")
	}
	if AllowedFor(proj, "u_ana", "ana", "prj_other", true, false) {
		t.Fatal("project-scoped account must not apply to another project")
	}

	// Personal-scoped account is owner-only (even org admins cannot use another user's) and global across all projects.
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	sealed, hint, err := SealAPIKey("ma_000003", "u_ana", "sk-personal-SECRET-9999")
	if err != nil {
		t.Fatal(err)
	}
	if hint != "...9999" || strings.Contains(sealed, "SECRET") {
		t.Fatalf("sealed=%q hint=%q", sealed, hint)
	}
	pers, err := Normalize(Account{ID: "ma_000003", Label: "Ana Key", Harness: HarnessClaude, Method: MethodAPIKey,
		Scope: ScopePersonal, OwnerUserID: "u_ana", APIKeySealed: sealed, APIKeyHint: hint, BaseURL: "https://relay.ana.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !AllowedFor(pers, "u_ana", "ana", "prj_a", false, false) || !AllowedFor(pers, "u_ana", "ana", "prj_b", false, false) {
		t.Fatal("personal account should be global across projects for owner")
	}
	if AllowedFor(pers, "u_owner", "owner", "prj_a", true, false) {
		t.Fatal("org admin must NOT be allowed to use another user's personal account")
	}
	pub := pers.Public()
	if pyjson.Str(pub.Value("scope")) != ScopePersonal || pyjson.Str(pub.Value("api_key_hint")) != "...9999" || pub.Value("has_api_key") != true {
		t.Fatalf("public: %v", pub)
	}
	rawPub := string(pyjson.Dumps(pub))
	if strings.Contains(rawPub, "SECRET") || strings.Contains(rawPub, sealed) {
		t.Fatal("public leaked secret or sealed ciphertext")
	}

	// Launch resolves the sealed API key without needing any server env var.
	l, err := LaunchFor("", pers, "", false, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if l.Scope != ScopePersonal {
		t.Fatalf("launch scope = %q", l.Scope)
	}
	foundKey, foundBase := false, false
	for _, kv := range l.Env {
		if kv[0] == "ANTHROPIC_API_KEY" && kv[1] == "sk-personal-SECRET-9999" {
			foundKey = true
		}
		if kv[0] == "ANTHROPIC_BASE_URL" && kv[1] == "https://relay.ana.test" {
			foundBase = true
		}
	}
	if !foundKey || !foundBase {
		t.Fatalf("launch env missing key/base: %+v", l.Env)
	}
}

func TestResolveDefaultPrecedence(t *testing.T) {
	d := Data{
		Accounts: []Account{
			{ID: "ma_srv001", Harness: HarnessCodex, Scope: ScopeServer},
			{ID: "ma_prj001", Harness: HarnessCodex, Scope: ScopeProject, ProjectID: "prj_1"},
			{ID: "ma_per001", Harness: HarnessCodex, Scope: ScopePersonal, OwnerUserID: "u_ana"},
		},
		ServerDefaults:   map[string]string{HarnessCodex: "ma_srv001"},
		Defaults:         map[string]map[string]string{"prj_1": {HarnessCodex: "ma_prj001"}},
		PersonalDefaults: map[string]map[string]string{"u_ana": {HarnessCodex: "ma_per001"}},
	}

	// Default prefer_personal=true: personal default beats project default and server default.
	if got := d.ResolveDefault("u_ana", "prj_1", HarnessCodex); got != "ma_per001" {
		t.Fatalf("personal default should win: got %q", got)
	}
	// Another user without personal default gets project default.
	if got := d.ResolveDefault("u_bob", "prj_1", HarnessCodex); got != "ma_prj001" {
		t.Fatalf("project default should win over server default: got %q", got)
	}
	// Another user in a project without project default gets none: the
	// legacy server-wide default is not a level any more (D-0390).
	if got := d.ResolveDefault("u_bob", "prj_2", HarnessCodex); got != "" {
		t.Fatalf("no server default fallback: got %q", got)
	}
	// When user sets prefer_personal=false, project default wins over personal default,
	// while personal default still wins over server default in projects without a default.
	d.PersonalPrefer = map[string]bool{"u_ana": false}
	if got := d.ResolveDefault("u_ana", "prj_1", HarnessCodex); got != "ma_prj001" {
		t.Fatalf("prefer_personal=false should let project win: got %q", got)
	}
	if got := d.ResolveDefault("u_ana", "prj_2", HarnessCodex); got != "ma_per001" {
		t.Fatalf("prefer_personal=false still falls back to personal before server: got %q", got)
	}
	// Forget cleans personal defaults too.
	d.Forget("ma_per001")
	if got := d.PersonalDefault("u_ana", HarnessCodex); got != "" {
		t.Fatalf("Forget did not clear personal default: %q", got)
	}
}
