// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

func TestQuotaSummaryAuthAndTokens(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := permApp(t)
	ctx := context.Background()

	// Route is registered in GoOnlyRoutes and denied in Assistant Tier 3 policy.
	foundRoute := false
	for _, r := range GoOnlyRoutes {
		if r.ID == "goonly:exact:"+modelAccountsQuotaSummaryPath {
			foundRoute = true
			break
		}
	}
	if !foundRoute {
		t.Fatalf("%s missing from GoOnlyRoutes", modelAccountsQuotaSummaryPath)
	}
	if got := routeSafetyTier("GET", modelAccountsQuotaSummaryPath); got != Tier3Deny {
		t.Fatalf("routeSafetyTier(GET, %s) = %v, want Tier3Deny", modelAccountsQuotaSummaryPath, got)
	}

	// 1. Anonymous -> 401.
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, nil); r.code != 401 {
		t.Fatalf("anonymous GET: got %d (%s), want 401", r.code, r.raw)
	}

	// 2. Task read token (X-ARK-Read-Token and Authorization: Bearer) -> 403.
	sess := startEcho(t, app, as(app, "ana", projectID), nil)
	readToken := sess["read_token"].(string)
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, map[string]string{"X-ARK-Read-Token": readToken}); r.code != 403 {
		t.Fatalf("task read token header: got %d (%s), want 403", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, map[string]string{"Authorization": "Bearer " + readToken}); r.code != 403 {
		t.Fatalf("task read token bearer: got %d (%s), want 403", r.code, r.raw)
	}

	// 3. Session-scoped agent token -> 403.
	sessSecret, _, err := app.Org.CreateSessionToken(ctx, "ana", "s_qs1234", "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, map[string]string{"Authorization": "Bearer " + sessSecret}); r.code != 403 {
		t.Fatalf("session agent token: got %d (%s), want 403", r.code, r.raw)
	}

	// 4. Regular write-scope agent token -> 403.
	writeTok, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "cli-write", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil,
		map[string]string{"Authorization": "Bearer " + pyjson.Str(writeTok.Value("token"))}); r.code != 403 {
		t.Fatalf("write-scope agent token: got %d (%s), want 403", r.code, r.raw)
	}

	// 5. Legacy server agent token -> 403.
	for _, hdr := range []map[string]string{
		{"X-ARK-Token": app.AgentToken()},
		{"X-ARK-Agent-Token": app.AgentToken()},
		{"Authorization": "Bearer " + app.AgentToken()},
	} {
		if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, hdr); r.code != 403 {
			t.Fatalf("legacy server agent token (%v): got %d (%s), want 403", hdr, r.code, r.raw)
		}
	}

	// 6. Browser session cookie -> 200.
	anaCookie := sessionCookie(app, "ana")
	r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, anaCookie)
	if r.code != 200 || r.body["ok"] != true {
		t.Fatalf("browser cookie GET: got %d (%s), want 200", r.code, r.raw)
	}

	// 7. PAT with settings:write scope -> 200.
	pat, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "settings-pat", "scope", "settings:write"))
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil,
		map[string]string{"Authorization": "Bearer " + pyjson.Str(pat.Value("token"))}); r.code != 200 {
		t.Fatalf("settings:write PAT GET: got %d (%s), want 200", r.code, r.raw)
	}
}

func TestQuotaSummaryAUD04IsolationAndRedaction(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectA := permApp(t)
	ctx := context.Background()
	projectB := newProjectFor(t, app, "owner", "Project B")

	// Create second non-admin member bob with access to projectB only (ana has projectA only).
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "bob",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	grant(t, app, projectB, "bob", "read")

	ownerCookie := sessionCookie(app, "owner")
	anaCookie := sessionCookie(app, "ana")
	bobCookie := sessionCookie(app, "bob")

	// Ana's personal account (warn: 20%).
	r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Personal", "harness": "claude", "method": "api_key",
		"api_key": "sk-ana-SECRET-9999",
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("ana personal create: %d %s", r.code, r.raw)
	}
	anaPersID := r.body["account"].(map[string]any)["id"].(string)

	// Bob's personal account (ok: 80%).
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Bob Personal", "harness": "codex", "method": "api_key",
		"api_key": "sk-bob-SECRET-8888",
	}, bobCookie)
	if r.code != 200 {
		t.Fatalf("bob personal create: %d %s", r.code, r.raw)
	}
	bobPersID := r.body["account"].(map[string]any)["id"].(string)

	// Project A shared account (low: 5%).
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "ProjA Shared", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "scope": "project", "project_id": projectA,
	}, ownerCookie)
	if r.code != 200 {
		t.Fatalf("projA create: %d %s", r.code, r.raw)
	}
	projAID := r.body["account"].(map[string]any)["id"].(string)

	// Project B shared account (exhausted: 0% + cooldown).
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "ProjB Shared", "harness": "claude", "method": "api_key",
		"key_env": "RELAY_KEY", "scope": "project", "project_id": projectB,
	}, ownerCookie)
	if r.code != 200 {
		t.Fatalf("projB create: %d %s", r.code, r.raw)
	}
	projBID := r.body["account"].(map[string]any)["id"].(string)

	// Server-wide account allowed for all members with local budget cap.
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Server Shared", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "all_members": true, "all_projects": true,
		"budget": map[string]any{"period": "monthly", "limit_tokens": 100000, "warn_percent": 20},
	}, ownerCookie)
	if r.code != 200 {
		t.Fatalf("server shared create: %d %s", r.code, r.raw)
	}
	srvAllID := r.body["account"].(map[string]any)["id"].(string)

	// Server-wide account restricted to bob only.
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Server Bob Only", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "all_members": false, "members": []any{"bob"}, "all_projects": true,
	}, ownerCookie)
	if r.code != 200 {
		t.Fatalf("server bob create: %d %s", r.code, r.raw)
	}
	srvBobID := r.body["account"].(map[string]any)["id"].(string)

	// Seed cached quota snapshots + cooldown (no live upstream calls).
	mkWin := func(rem float64, status string) *pyjson.Object {
		return pyjson.NewObject(
			"status", status,
			"windows", []any{pyjson.NewObject("name", "5h", "remaining_percent", rem)},
		)
	}
	modelaccounts.RecordStreamQuota(anaPersID, mkWin(20, "allowed_warning"), modelaccounts.QuotaSourceStream)
	modelaccounts.RecordStreamQuota(bobPersID, mkWin(80, "allowed"), modelaccounts.QuotaSourceStream)
	modelaccounts.RecordStreamQuota(projAID, mkWin(5, "allowed_warning"), modelaccounts.QuotaSourceStream)
	modelaccounts.RecordStreamQuota(projBID, mkWin(0, "rejected"), modelaccounts.QuotaSourceStream)
	modelaccounts.NoteCooldown(projBID, modelaccounts.Now().Add(time.Hour))
	t.Cleanup(func() {
		for _, id := range []string{anaPersID, bobPersID, projAID, projBID, srvAllID, srvBobID} {
			modelaccounts.NoteCooldown(id, time.Time{})
		}
	})

	idSet := func(body map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, raw := range body["accounts"].([]any) {
			m := raw.(map[string]any)
			out[m["id"].(string)] = m
		}
		return out
	}
	assertRedacted := func(label, raw string) {
		t.Helper()
		for _, forbidden := range []string{"api_key_sealed", "sk-", "SECRET", "config_dir", "key_env", "owner_user_id"} {
			if strings.Contains(raw, forbidden) {
				t.Fatalf("%s leaked %q in response: %s", label, forbidden, raw)
			}
		}
	}

	// 1. Global MyBoard for ana: sees anaPersID (warn), projAID (low), srvAllID (budget ok); NEVER bobPersID, projBID, srvBobID.
	r = gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, anaCookie)
	if r.code != 200 || r.body["project"] != "" {
		t.Fatalf("ana global GET: %d %s", r.code, r.raw)
	}
	assertRedacted("ana global", r.raw)
	anaIDs := idSet(r.body)
	if len(anaIDs) != 3 || anaIDs[anaPersID] == nil || anaIDs[projAID] == nil || anaIDs[srvAllID] == nil {
		t.Fatalf("ana global unexpected accounts: %v", anaIDs)
	}
	if anaIDs[bobPersID] != nil || anaIDs[projBID] != nil || anaIDs[srvBobID] != nil {
		t.Fatalf("ana global isolation breach: %v", anaIDs)
	}
	anaSum := r.body["summary"].(map[string]any)
	if anaSum["total"] != float64(3) || anaSum["monitored"] != float64(3) ||
		anaSum["ok"] != float64(1) || anaSum["warn"] != float64(1) || anaSum["low"] != float64(1) ||
		anaSum["exhausted"] != float64(0) || anaSum["unknown"] != float64(0) ||
		anaSum["cooling"] != float64(0) || anaSum["worst_health"] != "low" {
		t.Fatalf("ana global summary mismatch: %v", anaSum)
	}

	// 2. Global MyBoard for org admin (owner): sees projAID, projBID, srvAllID, srvBobID; NEVER anaPersID or bobPersID!
	r = gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, ownerCookie)
	if r.code != 200 {
		t.Fatalf("owner global GET: %d %s", r.code, r.raw)
	}
	assertRedacted("owner global", r.raw)
	ownerIDs := idSet(r.body)
	if ownerIDs[anaPersID] != nil || ownerIDs[bobPersID] != nil {
		t.Fatalf("AUD-04 breach: org admin saw personal accounts: %v", ownerIDs)
	}
	if len(ownerIDs) != 4 || ownerIDs[projAID] == nil || ownerIDs[projBID] == nil || ownerIDs[srvAllID] == nil || ownerIDs[srvBobID] == nil {
		t.Fatalf("owner global unexpected accounts: %v", ownerIDs)
	}
	ownerSum := r.body["summary"].(map[string]any)
	if ownerSum["worst_health"] != "exhausted" || ownerSum["cooling"] != float64(1) || ownerSum["unknown"] != float64(1) {
		t.Fatalf("owner global summary mismatch: %v", ownerSum)
	}

	// 3. Global MyBoard for bob: sees bobPersID, projBID, srvAllID, srvBobID; NEVER anaPersID or projAID.
	r = gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, bobCookie)
	if r.code != 200 {
		t.Fatalf("bob global GET: %d %s", r.code, r.raw)
	}
	assertRedacted("bob global", r.raw)
	bobIDs := idSet(r.body)
	if bobIDs[anaPersID] != nil || bobIDs[projAID] != nil {
		t.Fatalf("bob global isolation breach: %v", bobIDs)
	}
	if len(bobIDs) != 4 || bobIDs[bobPersID] == nil || bobIDs[projBID] == nil || bobIDs[srvAllID] == nil || bobIDs[srvBobID] == nil {
		t.Fatalf("bob global unexpected accounts: %v", bobIDs)
	}

	// 4. Project-scoped ?project=<projectA> for ana -> 200, scoped to projectA only.
	r = gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath+"?project="+projectA, nil, anaCookie)
	if r.code != 200 || r.body["project"] != projectA {
		t.Fatalf("ana projectA GET: %d %s", r.code, r.raw)
	}
	assertRedacted("ana projectA", r.raw)
	anaProjIDs := idSet(r.body)
	if len(anaProjIDs) != 3 || anaProjIDs[anaPersID] == nil || anaProjIDs[projAID] == nil || anaProjIDs[srvAllID] == nil {
		t.Fatalf("ana projectA unexpected accounts: %v", anaProjIDs)
	}
	if anaProjIDs[projAID]["project_id"] != projectA {
		t.Fatalf("expected project_id %q on projA account, got %v", projectA, anaProjIDs[projAID]["project_id"])
	}

	// 5. Project-scoped ?project=<projectB> for unauthorized ana -> 403!
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath+"?project="+projectB, nil, anaCookie); r.code != 403 {
		t.Fatalf("ana unauthorized projectB: got %d (%s), want 403", r.code, r.raw)
	}

	// 6. Missing project -> 404.
	if r := gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath+"?project=prj_does_not_exist", nil, anaCookie); r.code != 404 {
		t.Fatalf("missing project: got %d (%s), want 404", r.code, r.raw)
	}
}

func TestSwitchAvoidLowQuotaRoundTripAndSelection(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := permApp(t)
	ctx := context.Background()
	owner := as(app, "owner", projectID)

	mkProj := func(label string) string {
		r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
			"label": label, "harness": "codex", "method": "api_key",
			"key_env": "RELAY_KEY", "scope": "project", "project_id": projectID,
		}, owner)
		if r.code != 200 {
			t.Fatalf("create %s: %d %s", label, r.code, r.raw)
		}
		return r.body["account"].(map[string]any)["id"].(string)
	}
	curID := mkProj("Current")
	lowID := mkProj("LowQuota")
	okID := mkProj("Healthy")

	// Reject invalid thresholds (<0, >50).
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{
		"switching": map[string]any{"codex": map[string]any{"avoid_low_quota": true, "low_quota_threshold": -1}},
	}, owner); r.code != 400 {
		t.Fatalf("negative threshold should 400: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{
		"switching": map[string]any{"codex": map[string]any{"avoid_low_quota": true, "low_quota_threshold": 51}},
	}, owner); r.code != 400 {
		t.Fatalf("threshold >50 should 400: %d %s", r.code, r.raw)
	}

	// Round-trip save and read avoid_low_quota + low_quota_threshold.
	r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{
		"switching": map[string]any{
			"codex": map[string]any{
				"mode":                "auto",
				"new_sessions":        "least_used",
				"order":               []any{lowID, okID, curID},
				"avoid_low_quota":     true,
				"low_quota_threshold": 15,
			},
		},
	}, owner)
	if r.code != 200 {
		t.Fatalf("save switching: %d %s", r.code, r.raw)
	}
	codexSw := r.body["switching"].(map[string]any)["codex"].(map[string]any)
	if codexSw["avoid_low_quota"] != true || codexSw["low_quota_threshold"] != float64(15) ||
		codexSw["effective_avoid_low_quota"] != true || codexSw["effective_low_quota_threshold"] != float64(15) {
		t.Fatalf("unexpected switching payload: %v", codexSw)
	}

	// Seed cached quotas: lowID=5% (low), okID=70% (healthy), curID=60% (healthy).
	mkWin := func(rem float64) *pyjson.Object {
		return pyjson.NewObject("status", "allowed", "windows", []any{pyjson.NewObject("name", "5h", "remaining_percent", rem)})
	}
	modelaccounts.RecordStreamQuota(lowID, mkWin(5), modelaccounts.QuotaSourceStream)
	modelaccounts.RecordStreamQuota(okID, mkWin(70), modelaccounts.QuotaSourceStream)
	modelaccounts.RecordStreamQuota(curID, mkWin(60), modelaccounts.QuotaSourceStream)

	anaCtx := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: projectID}

	// modelAccountPick prefers healthy okID over earlier low-quota lowID.
	if got := anaCtx.modelAccountPick("ana", "codex"); got != okID {
		t.Fatalf("modelAccountPick = %q, want healthy %q (not low %q)", got, okID, lowID)
	}

	// peekAutoPick also prefers healthy okID.
	d, err := app.modelAccountStore().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if acc, ok := anaCtx.peekAutoPick(d, "ana", projectID, "codex", false); !ok || acc.ID != okID {
		t.Fatalf("peekAutoPick = (%q, %v), want %q", acc.ID, ok, okID)
	}

	// modelAccountSwitch starting from curID (order is [lowID, okID, curID]) skips lowID and chooses okID.
	if mode, next, _ := anaCtx.modelAccountSwitch("ana", "codex", curID, nil); mode != modelaccounts.SwitchAuto || next != okID {
		t.Fatalf("modelAccountSwitch = (%q, %q), want (auto, %q)", mode, next, okID)
	}

	// Graceful fallback: when every eligible candidate is low-quota, switch/pick still returns one rather than failing.
	modelaccounts.RecordStreamQuota(okID, mkWin(4), modelaccounts.QuotaSourceStream)
	modelaccounts.RecordStreamQuota(curID, mkWin(3), modelaccounts.QuotaSourceStream)
	if got := anaCtx.modelAccountPick("ana", "codex"); got != lowID {
		t.Fatalf("all-low modelAccountPick fallback = %q, want %q", got, lowID)
	}
	if mode, next, _ := anaCtx.modelAccountSwitch("ana", "codex", curID, nil); mode != modelaccounts.SwitchAuto || next != lowID {
		t.Fatalf("all-low modelAccountSwitch fallback = (%q, %q), want (auto, %q)", mode, next, lowID)
	}
}
