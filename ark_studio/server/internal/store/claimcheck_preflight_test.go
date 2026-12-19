// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestClaimCheckArkPreflight(t *testing.T) {
	s := reviewStore(t)
	ctx := context.Background()

	// 1. Valid ark-preflight block passes cleanly.
	okBody := "## Delivery Verification\n\n```ark-preflight\n" +
		`{"mode":"pr","head_sha":"eb0e7929","branch":"feat/T-0718-p2-skills-linters","exit_code":0,"steps":[` +
		`{"name":"spdx-headers","status":"PASS","exit_code":0,"command":"python3 -B scripts/dev/apply_license_headers.py --check"},` +
		`{"name":"arch-ratchet","status":"PASS","exit_code":0,"command":"python3 -B scripts/dev/arch_ratchet.py --check"},` +
		`{"name":"golangci-lint","status":"SKIP","detail":"golangci-lint not installed locally"}` +
		`]}` + "\n```\n"
	okUID := mkUnit(t, s, pyjson.NewObject("type", "artifact", "title", "Valid Preflight", "body", okBody), "agent:test")
	rep, err := s.VerifyUnitClaims(ctx, okUID, "", ClaimCheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Value("ok") != true {
		t.Fatalf("expected valid ark-preflight unit ok=true, got %v", rep)
	}
	parsed, errs := ParseArkPreflight(okBody)
	if len(errs) != 0 || len(parsed) != 1 || parsed[0].HeadSHA != "eb0e7929" || parsed[0].PassedGates != 2 {
		t.Fatalf("ParseArkPreflight mismatch: reports=%+v errs=%v", parsed, errs)
	}

	// 2. Missing HEAD SHA, non-zero exit_code, PASS without command, silent SKIP, 0 passed gates, and malformed JSON.
	badBody := "## Broken Preflight Reports\n\n" +
		"```ark-preflight\n" +
		`{"mode":"pr","head_sha":"","exit_code":1,"steps":[` +
		`{"name":"gofmt","status":"FAIL","exit_code":1,"command":"gofmt -l ./cmd"},` +
		`{"name":"ruff","status":"SKIP","detail":""}` +
		`]}` + "\n```\n\n" +
		"```ark-preflight\n" +
		`{"mode":"pr","head_sha":"eb0e7929","exit_code":0,"steps":[{"name":"spdx-headers","status":"PASS","command":""}]}` + "\n```\n\n" +
		"```ark-preflight\n{bad json\n```\n"
	badUID := mkUnit(t, s, pyjson.NewObject("type", "artifact", "title", "Broken Preflight", "body", badBody), "agent:test")
	badRep, err := s.VerifyUnitClaims(ctx, badUID, "", ClaimCheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if badRep.Value("ok") != false {
		t.Fatalf("expected broken ark-preflight ok=false, got %v", badRep)
	}
	summary := badRep.Value("summary").(*pyjson.Object)
	if summary.Value("errors").(int) < 7 {
		t.Fatalf("expected at least 7 hard errors on broken ark-preflight blocks, got %v\nitems=%v", summary, badRep.Value("items"))
	}
	rawJSON := string(pyjson.Dumps(badRep.Value("items")))
	for _, needle := range []string{"head_sha", "exit_code must be 0", "silently skipped", "at least one passed gate", "without an executed command", "invalid JSON"} {
		if !strings.Contains(rawJSON, needle) {
			t.Errorf("expected claimcheck error containing %q, got %s", needle, rawJSON)
		}
	}

	// 3. Unclosed ark-preflight fence produces a hard error.
	unclosedBody := "```ark-preflight\n{\"head_sha\":\"eb0e7929\",\"exit_code\":0,\"passed_gates\":1}\n"
	_, unclosedErrs := ParseArkPreflight(unclosedBody)
	if len(unclosedErrs) != 1 || !strings.Contains(unclosedErrs[0], "unclosed") {
		t.Fatalf("expected unclosed fence error, got %v", unclosedErrs)
	}
}
