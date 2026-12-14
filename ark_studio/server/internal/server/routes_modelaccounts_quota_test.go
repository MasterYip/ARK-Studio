// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/modelaccounts"
)

func TestModelAccountsQuotaAndBudgetRoutes(t *testing.T) {
	private, vals := modelAccountsTestEnv(t)
	vals["OPENROUTER_KEY"] = "sk-or-secret-999999"
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	ownerProj := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectID}

	// Mock upstream probes for OpenRouter and Claude OAuth.
	modelaccounts.QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		switch raw {
		case "https://openrouter.ai/api/v1/key":
			return 200, []byte(`{"data":{"limit":50.0,"limit_remaining":4.0,"usage":46.0,"is_free_tier":false}}`), nil
		case "https://api.anthropic.com/api/oauth/usage":
			return 200, []byte(`{"five_hour":{"utilization":20.0,"resets_at":"2099-01-01T00:00:00Z"},"seven_day":{"utilization":40.0,"resets_at":"2099-01-07T00:00:00Z"}}`), nil
		}
		return 404, []byte(`not found`), nil
	}

	// 1. Server OpenRouter API-key account with local budget cap -> refresh quota returns credit + low summary.
	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "OpenRouter Team", "harness": "codex", "method": "api_key",
		"key_env": "OPENROUTER_KEY", "base_url": "https://openrouter.ai/api/v1",
		"budget": map[string]any{"period": "monthly", "limit_tokens": 5000000, "warn_percent": 20},
	}, owner)
	if r.code != 200 || strings.Contains(r.raw, "sk-or-secret") {
		t.Fatalf("create openrouter account: %d %s", r.code, r.raw)
	}
	orAcc := r.body["account"].(map[string]any)
	orID := orAcc["id"].(string)
	caps, _ := orAcc["quota_capabilities"].(map[string]any)
	if caps == nil || caps["can_refresh"] != true || caps["mode"] != "upstream" {
		t.Fatalf("expected upstream can_refresh=true on OpenRouter account: %v", caps)
	}
	bud, _ := orAcc["budget"].(map[string]any)
	if bud == nil || bud["period"] != "monthly" {
		t.Fatalf("expected persisted budget on account: %v", bud)
	}

	r = gpuCall(t, app, "POST", modelAccountsPath+"/"+orID+"/quota", nil, owner)
	if r.code != 200 || strings.Contains(r.raw, "sk-or-secret") {
		t.Fatalf("refresh openrouter quota: %d %s", r.code, r.raw)
	}
	refreshed := r.body["account"].(map[string]any)
	qObj, _ := refreshed["quota"].(map[string]any)
	if qObj == nil || qObj["kind"] != "credit" || qObj["probe_state"] != "ok" {
		t.Fatalf("expected credit quota after refresh: %v", qObj)
	}
	sumObj, _ := refreshed["quota_summary"].(map[string]any)
	if sumObj == nil || sumObj["health"] != "low" || sumObj["short_label"] != "$4.00" {
		t.Fatalf("expected low ($4.00) quota_summary: %v", sumObj)
	}

	// 2. Claude subscription account -> POST /quota probes Anthropic OAuth usage.
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Claude Sub", "harness": "claude", "method": "subscription",
	}, owner)
	if r.code != 200 {
		t.Fatalf("create claude sub: %d %s", r.code, r.raw)
	}
	clID := r.body["account"].(map[string]any)["id"].(string)
	clDir := filepath.Join(private, "model-accounts", clID)
	if err := os.WriteFile(filepath.Join(clDir, ".credentials.json"),
		[]byte(`{"claudeAiOauth":{"accessToken":"sk-ant-oat01-SECRET","subscriptionType":"pro"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = gpuCall(t, app, "POST", modelAccountsPath+"/"+clID+"/quota", nil, owner)
	if r.code != 200 || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("refresh claude quota: %d %s", r.code, r.raw)
	}
	clQuota := r.body["account"].(map[string]any)["quota"].(map[string]any)
	if clQuota["kind"] != "window" || clQuota["probe_state"] != "ok" {
		t.Fatalf("expected ok window quota for claude: %v", clQuota)
	}

	// 3. Account.Option() via /api/project/model-accounts includes quota_summary & cooldown_until!
	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, ownerProj)
	if r.code != 200 {
		t.Fatalf("GET project model accounts: %d %s", r.code, r.raw)
	}
	foundOr := false
	for _, raw := range r.body["accounts"].([]any) {
		opt := raw.(map[string]any)
		if opt["id"] == orID {
			foundOr = true
			qs, _ := opt["quota_summary"].(map[string]any)
			if qs == nil || qs["health"] != "low" || qs["short_label"] != "$4.00" {
				t.Fatalf("expected quota_summary on Account.Option(): %v", opt)
			}
			if _, hasCool := opt["cooldown_until"]; !hasCool {
				t.Fatalf("expected cooldown_until field on Account.Option(): %v", opt)
			}
		}
	}
	if !foundOr {
		t.Fatalf("openrouter account not in project usable options: %s", r.raw)
	}
}
