// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"
	"testing"
)

func TestReadOnlyComputeSkillRoutesAndAgentAuth(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	// Mint both a read-scoped and an admin-scoped personal agent token (arka_*).
	readTokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "rrsi-read", "scope": "read"}, ownerHdr)
	if readTokRes.code != 200 {
		t.Fatalf("mint read token: %d %s", readTokRes.code, readTokRes.raw)
	}
	readAgentHdr := map[string]string{
		"X-ARK-Token":   readTokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	adminTokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "rrsi-admin", "scope": "admin"}, ownerHdr)
	if adminTokRes.code != 200 {
		t.Fatalf("mint admin token: %d %s", adminTokRes.code, adminTokRes.raw)
	}
	adminAgentHdr := map[string]string{
		"X-ARK-Token":   adminTokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	// 1. auto-research skill is discoverable via /api/agent/v1/skills and /api/skills/auto-research.
	if r := gpuCall(t, app, "GET", "/api/agent/v1/skills", nil, readAgentHdr); r.code != 200 || !strings.Contains(string(r.raw), `"auto-research"`) {
		t.Fatalf("GET /api/agent/v1/skills missing auto-research: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/skills/auto-research", nil, readAgentHdr); r.code != 200 || !strings.Contains(string(r.raw), `program.md`) {
		t.Fatalf("GET /api/agent/v1/skills/auto-research failed: %d %s", r.code, r.raw)
	}

	// 2. Read-scoped personal agent token can call pure-compute RRSI & Auto-Research POSTs on BOTH /api/agent/v1/skills/* and /api/skills/*.
	rrsiRoundBody := map[string]any{
		"round":     0,
		"incumbent": map[string]any{"score": 0.60, "cost": 100},
		"s_star":    0.60,
		"candidates": []any{
			map[string]any{
				"variant": "cand-a",
				"score":   0.65,
				"cost":    100,
				"edits":   []any{map[string]any{"component": "prompt", "hypothesis": "tighten brief"}},
			},
		},
	}
	for _, p := range []string{"/api/agent/v1/skills/rrsi/round", "/api/skills/rrsi/round"} {
		r := gpuCall(t, app, "POST", p, rrsiRoundBody, readAgentHdr)
		if r.code != 200 {
			t.Fatalf("POST %s with read token: want 200, got %d %s", p, r.code, r.raw)
		}
		res := r.body["result"].(map[string]any)
		if res["winner"] != "cand-a" {
			t.Fatalf("POST %s winner mismatch: %v", p, res)
		}
	}

	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/rrsi/history", map[string]any{"entries": []any{}}, readAgentHdr); r.code != 200 {
		t.Fatalf("POST /api/agent/v1/skills/rrsi/history: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/rrsi/leakage", map[string]any{"text": "clean patch"}, readAgentHdr); r.code != 200 || r.body["ok"] != true {
		t.Fatalf("POST /api/agent/v1/skills/rrsi/leakage: %d %s", r.code, r.raw)
	}

	decideBody := map[string]any{
		"metric":      "val_bpb",
		"direction":   "lower_is_better",
		"incumbent":   map[string]any{"score": 1.25, "cost": 100},
		"rrsi_config": map[string]any{"delta": 0.005},
		"candidates": []any{
			map[string]any{"variant": "lr_tuned", "score": 1.22, "cost": 100},
		},
	}
	for _, p := range []string{"/api/agent/v1/skills/auto-research/decide", "/api/skills/auto-research/decide"} {
		r := gpuCall(t, app, "POST", p, decideBody, readAgentHdr)
		if r.code != 200 {
			t.Fatalf("POST %s with read token: want 200, got %d %s", p, r.code, r.raw)
		}
		res := r.body["result"].(map[string]any)
		if res["verdict"] != "keep" || res["winner"] != "lr_tuned" {
			t.Fatalf("POST %s unexpected verdict: %v", p, res)
		}
	}

	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/auto-research/render", map[string]any{"template": "program.md"}, readAgentHdr); r.code != 200 || !strings.Contains(string(r.raw), "Auto-Research Program") {
		t.Fatalf("POST /api/agent/v1/skills/auto-research/render: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/auto-research/validate", map[string]any{
		"kind": "spec",
		"payload": map[string]any{
			"metric":         "val_bpb",
			"direction":      "lower_is_better",
			"eval_command":   "bash eval.sh",
			"readonly_paths": []any{"eval.sh"},
			"budget":         map[string]any{"max_rounds": 5},
		},
	}, readAgentHdr); r.code != 200 || r.body["ok"] != true {
		t.Fatalf("POST /api/agent/v1/skills/auto-research/validate: %d %s", r.code, r.raw)
	}

	// 3. Mutating skill actions MUST remain strictly blocked for personal agent tokens (even admin-scoped!).
	if r := gpuCall(t, app, "POST", "/api/skills/setup/confirm", map[string]any{"digest": "fake"}, adminAgentHdr); r.code != 401 && r.code != 403 {
		t.Fatalf("POST /api/skills/setup/confirm with agent token: want 401/403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/setup/confirm", map[string]any{"digest": "fake"}, adminAgentHdr); r.code != 403 || r.errCode() != "SKILL_ACTION_FORBIDDEN" {
		t.Fatalf("POST /api/agent/v1/skills/setup/confirm with agent token: want 403 SKILL_ACTION_FORBIDDEN, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/agent-team/tasks", map[string]any{"title": "nope"}, adminAgentHdr); r.code != 403 || r.errCode() != "SKILL_ACTION_FORBIDDEN" {
		t.Fatalf("POST /api/agent/v1/skills/agent-team/tasks with agent token: want 403 SKILL_ACTION_FORBIDDEN, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/skills/rrsi/decide", decideBody, ownerHdr); r.code != 404 {
		t.Fatalf("POST /api/skills/rrsi/decide with human session: want 404, got %d %s", r.code, r.raw)
	}
}

func TestRepoMaintenanceSkillRoutesAndAgentAuth(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ownerHdr := hdrWithProject(sessionCookie(app, "owner"), projectID)

	readTokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "rm-read", "scope": "read"}, ownerHdr)
	if readTokRes.code != 200 {
		t.Fatalf("mint read token: %d %s", readTokRes.code, readTokRes.raw)
	}
	readAgentHdr := map[string]string{
		"X-ARK-Token":   readTokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}
	adminTokRes := gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "rm-admin", "scope": "admin"}, ownerHdr)
	if adminTokRes.code != 200 {
		t.Fatalf("mint admin token: %d %s", adminTokRes.code, adminTokRes.raw)
	}
	adminAgentHdr := map[string]string{
		"X-ARK-Token":   adminTokRes.body["token"].(string),
		"X-Agent-Name":  "claude",
		"X-ARK-Project": projectID,
	}

	// 1. repo-maintenance is discoverable via /api/agent/v1/skills and /api/agent/v1/skills/repo-maintenance.
	if r := gpuCall(t, app, "GET", "/api/agent/v1/skills", nil, readAgentHdr); r.code != 200 || !strings.Contains(string(r.raw), `"repo-maintenance"`) {
		t.Fatalf("GET /api/agent/v1/skills missing repo-maintenance: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/skills/repo-maintenance", nil, readAgentHdr); r.code != 200 || !strings.Contains(string(r.raw), `tdd-and-debugging.md`) {
		t.Fatalf("GET /api/agent/v1/skills/repo-maintenance failed: %d %s", r.code, r.raw)
	}

	// 2. Valid preflight report passes on both /api/agent/v1/skills/repo-maintenance/validate and /api/skills/repo-maintenance/validate.
	validReport := map[string]any{
		"mode":          "pr",
		"head_sha":      "eb0e7929",
		"branch":        "feat/T-0718-p2-skills-linters",
		"exit_code":     0,
		"changed_paths": []any{"ark_studio/server/internal/skillkit/repomaintenance.go"},
		"steps": []any{
			map[string]any{"name": "spdx-headers", "status": "PASS", "exit_code": 0, "command": "python3 -B scripts/dev/apply_license_headers.py --check --include-android-check"},
			map[string]any{"name": "arch-ratchet", "status": "PASS", "exit_code": 0, "command": "python3 -B scripts/dev/arch_ratchet.py --check"},
			map[string]any{"name": "conflict-markers", "status": "PASS", "exit_code": 0, "command": "python3 -B -m unittest tests.python.server.test_no_conflict_markers"},
			map[string]any{"name": "check-hosts", "status": "PASS", "exit_code": 0, "command": "node scripts/release/check-hosts.mjs"},
			map[string]any{"name": "version-parity", "status": "PASS", "exit_code": 0, "command": "node scripts/release/version.mjs --check"},
			map[string]any{"name": "gofmt", "status": "PASS", "exit_code": 0, "command": "gofmt -l ./cmd ./internal"},
			map[string]any{"name": "go-vet", "status": "PASS", "exit_code": 0, "command": "go vet ./..."},
			map[string]any{"name": "go-arch-and-docs", "status": "PASS", "exit_code": 0, "command": "go test -count=1 ./internal/archtest ./internal/agentdocs"},
			map[string]any{"name": "go-core-race", "status": "PASS", "exit_code": 0, "command": "go test -race ./internal/chat"},
			map[string]any{"name": "contract-go-only", "status": "PASS", "exit_code": 0, "command": "python3 -B -m unittest tests.python.contract.test_go_only"},
			map[string]any{"name": "contract-generators", "status": "PASS", "exit_code": 0, "command": "gen_*.py --check"},
		},
	}
	for _, p := range []string{"/api/agent/v1/skills/repo-maintenance/validate", "/api/skills/repo-maintenance/validate"} {
		r := gpuCall(t, app, "POST", p, validReport, readAgentHdr)
		if r.code != 200 || r.body["ok"] != true {
			t.Fatalf("POST %s valid report: want 200 ok=true, got %d %s", p, r.code, r.raw)
		}
	}

	// 3. Incomplete report returns 200 with ok=false and explicit errors.
	badRes := gpuCall(t, app, "POST", "/api/agent/v1/skills/repo-maintenance/validate", map[string]any{
		"mode":  "pr",
		"steps": []any{map[string]any{"name": "gofmt", "status": "PASS", "command": ""}},
	}, readAgentHdr)
	if badRes.code != 200 || badRes.body["ok"] != false {
		t.Fatalf("POST invalid preflight report: want 200 ok=false, got %d %s", badRes.code, badRes.raw)
	}

	// 4. Render works read-only; unknown actions remain strictly blocked.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/repo-maintenance/render", map[string]any{"template": "preflight_report.md", "context": map[string]any{"task_id": "T-0718"}}, readAgentHdr); r.code != 200 || !strings.Contains(string(r.raw), "T-0718") {
		t.Fatalf("POST render preflight_report.md failed: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/repo-maintenance/apply", map[string]any{}, readAgentHdr); r.code != 403 {
		t.Fatalf("POST unknown repo-maintenance action (read token): want 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/skills/repo-maintenance/apply", map[string]any{}, adminAgentHdr); r.code != 403 || r.errCode() != "SKILL_ACTION_FORBIDDEN" {
		t.Fatalf("POST unknown repo-maintenance action (admin token): want 403 SKILL_ACTION_FORBIDDEN, got %d %s", r.code, r.raw)
	}
}
