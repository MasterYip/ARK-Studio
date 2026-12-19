// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package skillkit

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func makePassingPRReport() *obj {
	return pyjson.NewObject(
		"mode", "pr",
		"head_sha", "eb0e7929",
		"branch", "feat/T-0718-p2-skills-linters",
		"exit_code", int64(0),
		"changed_paths", []any{
			"ark_studio/server/internal/skillkit/repomaintenance.go",
			"ark_studio/web/js/app.js",
		},
		"steps", []any{
			pyjson.NewObject("name", "spdx-headers", "status", "PASS", "exit_code", int64(0), "command", "python3 -B scripts/dev/apply_license_headers.py --check --include-android-check"),
			pyjson.NewObject("name", "arch-ratchet", "status", "PASS", "exit_code", int64(0), "command", "python3 -B scripts/dev/arch_ratchet.py --check"),
			pyjson.NewObject("name", "conflict-markers", "status", "PASS", "exit_code", int64(0), "command", "python3 -B -m unittest tests.python.server.test_no_conflict_markers"),
			pyjson.NewObject("name", "check-hosts", "status", "PASS", "exit_code", int64(0), "command", "node scripts/release/check-hosts.mjs"),
			pyjson.NewObject("name", "version-parity", "status", "PASS", "exit_code", int64(0), "command", "node scripts/release/version.mjs --check"),
			pyjson.NewObject("name", "gofmt", "status", "PASS", "exit_code", int64(0), "command", "gofmt -l ./cmd ./internal"),
			pyjson.NewObject("name", "go-vet", "status", "PASS", "exit_code", int64(0), "command", "go vet ./..."),
			pyjson.NewObject("name", "go-arch-and-docs", "status", "PASS", "exit_code", int64(0), "command", "go test -count=1 ./internal/archtest ./internal/agentdocs"),
			pyjson.NewObject("name", "go-core-race", "status", "PASS", "exit_code", int64(0), "command", "go test -race ./internal/chat ./internal/resources ./internal/api/gpu"),
			pyjson.NewObject("name", "web-js-tests", "status", "PASS", "exit_code", int64(0), "command", "node --test tests/js/*.test.mjs"),
			pyjson.NewObject("name", "i18n-audit", "status", "PASS", "exit_code", int64(0), "command", "python3 -B scripts/dev/i18n_audit.py"),
			pyjson.NewObject("name", "contract-go-only", "status", "PASS", "exit_code", int64(0), "command", "python3 -B -m unittest tests.python.contract.test_go_only"),
			pyjson.NewObject("name", "contract-generators", "status", "PASS", "exit_code", int64(0), "command", "gen_*.py --check"),
			pyjson.NewObject("name", "golangci-lint", "status", "SKIP", "detail", "golangci-lint not installed locally (optional)"),
		},
	)
}

func TestRepoMaintenanceValidatePreflightPass(t *testing.T) {
	rep := makePassingPRReport()
	res, err := ValidatePreflightReport(rep)
	if err != nil {
		t.Fatalf("ValidatePreflightReport error: %v", err)
	}
	if res.Value("ok") != true {
		t.Fatalf("expected valid PR preflight report to pass, got errors=%v warnings=%v", res.Value("errors"), res.Value("warnings"))
	}
	sum := res.Value("summary").(*obj)
	if sum.Value("passed_gates").(int64) != 13 || sum.Value("failed_gates").(int64) != 0 || sum.Value("skipped_gates").(int64) != 1 {
		t.Fatalf("unexpected summary counts: %v", sum)
	}
}

func TestRepoMaintenanceValidatePreflightRejectsMissingAndSilentSkips(t *testing.T) {
	// Missing command on PASS, silent SKIP on optional gate, skipped mandatory gate, bad HEAD SHA, non-zero exit code.
	bad := pyjson.NewObject(
		"mode", "pr",
		"head_sha", "unknown",
		"branch", "",
		"exit_code", int64(1),
		"changed_paths", []any{"ark_studio/server/internal/server/routes_skills.go", "../escape.go"},
		"steps", []any{
			pyjson.NewObject("name", "spdx-headers", "status", "PASS", "command", ""),
			pyjson.NewObject("name", "arch-ratchet", "status", "SKIP", "detail", "too slow"),
			pyjson.NewObject("name", "golangci-lint", "status", "SKIP", "detail", ""),
			pyjson.NewObject("name", "gofmt", "status", "FAIL", "exit_code", int64(1), "command", "gofmt -l ./cmd ./internal"),
		},
	)
	res, err := ValidatePayload("repo-maintenance", "preflight", bad, "", false, nil)
	if err != nil {
		t.Fatalf("ValidatePayload error: %v", err)
	}
	if res.Value("ok") != false {
		t.Fatalf("expected invalid preflight report to fail, got %v", res)
	}
	joined := strings.ToLower(string(pyjson.Dumps(res.Value("errors"))))
	for _, needle := range []string{
		"head_sha",
		"branch is required",
		"exit_code must be 0",
		"without an executed command",
		"silently skipped",
		"mandatory gate cannot be skipped: arch-ratchet",
		"missing mandatory gate",
		"repo-relative without '..'",
	} {
		if !strings.Contains(joined, needle) {
			t.Errorf("expected error mentioning %q, got errors: %s", needle, joined)
		}
	}
}

func TestRepoMaintenanceDomainCoverage(t *testing.T) {
	// Report passes Go/core checks but changes a desktop Rust file without running desktop-rust.
	rep := makePassingPRReport()
	rep.Set("changed_paths", []any{
		"ark_studio/server/internal/skillkit/repomaintenance.go",
		"ark_studio/desktop/src-tauri/src/lib.rs",
	})
	res, err := ValidatePreflightReport(rep)
	if err != nil {
		t.Fatalf("ValidatePreflightReport error: %v", err)
	}
	if res.Value("ok") != false {
		t.Fatalf("expected missing desktop-rust gate to fail when desktop paths changed, got %v", res)
	}
	joined := string(pyjson.Dumps(res.Value("errors")))
	if !strings.Contains(joined, "desktop-rust") {
		t.Fatalf("expected error mentioning desktop-rust, got %s", joined)
	}
}

func TestRepoMaintenanceRenderAndChecklist(t *testing.T) {
	for _, tmpl := range []string{"preflight_report.md", "bug_triage_report.md", "maintenance_checklist.json"} {
		rendered, err := RenderTemplate("repo-maintenance", tmpl, pyjson.NewObject("task_id", "T-0718"), nil)
		if err != nil {
			t.Fatalf("RenderTemplate(%s) error: %v", tmpl, err)
		}
		text := pyjson.Str(rendered.Value("text"))
		if !strings.Contains(text, "T-0718") {
			t.Fatalf("rendered %s missing T-0718:\n%s", tmpl, text)
		}
	}

	chk := ExampleMaintenanceChecklist(pyjson.NewObject("name", "ARK Studio"))
	res, err := ValidatePayload("repo-maintenance", "checklist", chk, "", false, nil)
	if err != nil {
		t.Fatalf("ValidatePayload checklist error: %v", err)
	}
	if res.Value("ok") != true {
		t.Fatalf("example maintenance_checklist.json must validate cleanly, got errors=%v", res.Value("errors"))
	}
}
