// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAgentBaseURLSchemeDetection(t *testing.T) {
	app := &App{Port: 8000}

	// 1. Empty host falls back to loopback http://127.0.0.1:<port>.
	if got := app.agentBaseURL("", nil); got != "http://127.0.0.1:8000" {
		t.Fatalf("empty host: got %q", got)
	}
	// 2. Direct TLS connection -> https://.
	reqTLS := httptest.NewRequest(http.MethodPost, "/api/agent-sessions", nil)
	reqTLS.TLS = &tls.ConnectionState{}
	if got := app.agentBaseURL("ark.example.com", reqTLS); got != "https://ark.example.com" {
		t.Fatalf("TLS request: got %q", got)
	}
	// 3. Reverse proxy X-Forwarded-Proto: https -> https://.
	reqProxy := httptest.NewRequest(http.MethodPost, "/api/agent-sessions", nil)
	reqProxy.Header.Set("X-Forwarded-Proto", "https, http")
	if got := app.agentBaseURL("ark.example.com", reqProxy); got != "https://ark.example.com" {
		t.Fatalf("X-Forwarded-Proto https: got %q", got)
	}
	// 4. :8443 / :443 suffix -> https:// even without TLS/X-Forwarded-Proto.
	if got := app.agentBaseURL("ark-direct.example.com:8443", nil); got != "https://ark-direct.example.com:8443" {
		t.Fatalf(":8443 host: got %q", got)
	}
	if got := app.agentBaseURL("ark.example.com:443", nil); got != "https://ark.example.com:443" {
		t.Fatalf(":443 host: got %q", got)
	}
	// 5. Plain local port stays http://.
	if got := app.agentBaseURL("127.0.0.1:8000", nil); got != "http://127.0.0.1:8000" {
		t.Fatalf("plain local port: got %q", got)
	}
}

func TestParseTurnInspectJSONViolationKind(t *testing.T) {
	for _, vk := range []string{"unpushed_question", "unpushed_review", "announcement_only", "legitimate_blocker"} {
		raw := `{"status":"waiting","violation_kind":"` + vk + `","reason":"check","questions":["q1"]}`
		res, err := parseTurnInspectJSON(raw, "answer")
		if err != nil {
			t.Fatalf("parseTurnInspectJSON(%s) err: %v", vk, err)
		}
		if res.Outcome != "waiting" || res.ViolationKind != vk {
			t.Fatalf("got outcome=%q violation_kind=%q, want waiting/%q", res.Outcome, res.ViolationKind, vk)
		}
	}
}

func TestC5ReviewHumanOnlyGuardrailHTTP(t *testing.T) {
	app, _ := localGPUApp(t)
	h := map[string]string{"Authorization": "Bearer " + app.AgentToken()}

	// Create a task unit as agent.
	created := gpuCall(t, app, http.MethodPost, "/api/agent/v1/units", map[string]any{
		"type":   "task",
		"title":  "C5 Guardrail Task",
		"body":   "## Plan\nSteps here.",
		"status": "active",
	}, h)
	if created.code != 200 {
		t.Fatalf("create failed: %d %v", created.code, created.body)
	}
	unitObj, _ := created.body["unit"].(map[string]any)
	uid, _ := unitObj["uid"].(string)
	if uid == "" {
		uid, _ = created.body["uid"].(string)
	}
	if uid == "" {
		t.Fatalf("missing uid: %v", created.body)
	}

	// Put unit into review with valid anchored review_note.
	rev := gpuCall(t, app, http.MethodPost, "/api/agent/v1/units/"+uid, map[string]any{
		"status":      "review",
		"review_kind": "acceptance",
		"review_note": "Please verify [Plan](#plan) before accepting this task.",
	}, h)
	if rev.code != 200 {
		t.Fatalf("set review failed: %d %v", rev.code, rev.body)
	}

	// Agent attempting review -> done MUST be rejected with 403 REVIEW_HUMAN_ONLY.
	selfAccept := gpuCall(t, app, http.MethodPost, "/api/agent/v1/units/"+uid, map[string]any{
		"status": "done",
	}, h)
	if selfAccept.code != 403 || selfAccept.errCode() != "REVIEW_HUMAN_ONLY" {
		t.Fatalf("expected 403 REVIEW_HUMAN_ONLY, got %d code=%q body=%v", selfAccept.code, selfAccept.errCode(), selfAccept.body)
	}

	// Human UI actor can still accept review -> done cleanly.
	humanAccept := gpuCall(t, app, http.MethodPatch, "/api/units/"+uid, map[string]any{
		"status": "done",
	}, nil)
	if humanAccept.code != 200 {
		t.Fatalf("expected human review->done to succeed, got %d body=%v", humanAccept.code, humanAccept.body)
	}
}
