// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// Account mode: a session run gets a personal token of the person who
// launched it (write for full access, read otherwise) that the agent API
// accepts, and it stops working once the run's tokens are revoked.
// Local mode: the shared server token, for full access only.
func TestSessionAgentTokens(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	h := map[string]string{"X-ARK-Project": projectID}
	call := func(secret string) int {
		h["Authorization"] = "Bearer " + secret
		return gpuCall(t, app, "GET", "/api/agent/v1/setup", nil, h).code
	}
	if code := call(app.AgentToken()); code != 401 {
		t.Fatalf("the shared server token should be refused in account mode: %d", code)
	}
	secret, id, err := app.sessionAgentToken("owner", "s_test1", "full_access")
	if err != nil || !strings.HasPrefix(secret, "arka_") || id == "" {
		t.Fatalf("%q %q %v", secret, id, err)
	}
	if code := call(secret); code != 200 {
		t.Fatalf("session token refused: %d", code)
	}
	h["Authorization"] = "Bearer " + secret
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "from a session"}, h); r.code != 200 {
		t.Fatalf("full access cannot write: %d %s", r.code, r.raw)
	}
	read, _, err := app.sessionAgentToken("owner", "s_test2", "read_only")
	if err != nil {
		t.Fatal(err)
	}
	h["Authorization"] = "Bearer " + read
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "x"}, h); r.code == 200 {
		t.Fatal("a read-only run wrote a unit")
	}
	// Not counted against the person's limit, listed with the session id, valid for 6 months (180 days).
	list, err := app.Org.ListAgentTokens(context.Background(), "owner")
	if err != nil || !strings.Contains(string(pyjson.Dumps(list)), "ARK session s_test1") {
		t.Fatalf("%v %v", err, list)
	}
	foundExpiry := false
	tokens, _ := list.Value("tokens").([]any)
	for _, raw := range tokens {
		obj, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		tokID, _ := obj.Value("id").(string)
		if tokID != id {
			continue
		}
		createdStr, _ := obj.Value("created_at").(string)
		expiresStr, _ := obj.Value("expires_at").(string)
		if _, err := time.Parse(time.RFC3339, createdStr); err != nil {
			t.Fatalf("parse created_at: %v", err)
		}
		if expiresStr != "" {
			t.Fatalf("session token should not expire (sessionTokenTTL=0), got expires_at=%q", expiresStr)
		}
		foundExpiry = true
	}
	if !foundExpiry {
		t.Fatalf("session token %s not found in ListAgentTokens", id)
	}
	if err := app.Org.RevokeTokenID(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if code := call(secret); code != 401 {
		t.Fatalf("revoked token still works: %d", code)
	}
	// Local mode keeps the shared token for full access only.
	local, _ := localGPUApp(t)
	if s, _, _ := local.sessionAgentToken("local", "s_x", "full_access"); s != local.AgentToken() {
		t.Fatal("local full access")
	}
	if s, _, _ := local.sessionAgentToken("local", "s_x", "read_only"); s != "" {
		t.Fatal("local read-only gets no token")
	}
}

// The nudger's safety net: a watcher waiting on /updates with a session's
// token marks that token as long-polling while it waits (T-0053).
func TestSessionTokenLongPollIsSeen(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	secret, id, err := app.sessionAgentToken("owner", "s_poll", "full_access")
	if err != nil {
		t.Fatal(err)
	}
	h := map[string]string{"X-ARK-Project": projectID, "Authorization": "Bearer " + secret}
	first := gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, h)
	cursor, _ := first.body["cursor"].(string)
	if first.code != 200 || cursor == "" {
		t.Fatalf("first: %d %s", first.code, first.raw)
	}
	if app.tokenLongPolling(id) {
		t.Fatal("nothing waits yet")
	}
	done := make(chan int, 1)
	go func() { done <- gpuCall(t, app, "GET", "/api/agent/v1/updates?wait=2&since="+cursor, nil, h).code }()
	seen := false
	for i := 0; i < 30 && !seen; i++ {
		time.Sleep(50 * time.Millisecond)
		seen = app.tokenLongPolling(id)
	}
	if code := <-done; code != 200 || !seen {
		t.Fatalf("long poll %d, seen %v", code, seen)
	}
	if app.tokenLongPolling(id) {
		t.Fatal("still marked after the poll returned")
	}
}

func TestSessionAgentTokenReusedAcrossCalls(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	s1, id1, err := app.sessionAgentToken("owner", "s_reuse_1", "full_access")
	if err != nil || s1 == "" || id1 == "" {
		t.Fatalf("first issue: %q %q %v", s1, id1, err)
	}
	s2, id2, err := app.sessionAgentToken("owner", "s_reuse_1", "full_access")
	if err != nil || s2 != s1 || id2 != id1 {
		t.Fatalf("expected reused token across calls, got %s/%s want %s/%s err=%v", id2, s2, id1, s1, err)
	}
	if err := app.Org.RevokeTokenID(context.Background(), id1); err != nil {
		t.Fatal(err)
	}
	s3, id3, err := app.sessionAgentToken("owner", "s_reuse_1", "full_access")
	if err != nil || id3 == id1 || s3 == s1 {
		t.Fatalf("expected fresh replacement after revoke, got %s/%s err=%v", id3, s3, err)
	}
}
