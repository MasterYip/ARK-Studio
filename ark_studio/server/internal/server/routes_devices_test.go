// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/remoteworker"
)

func TestDevicesUnattachedAgentAccessReadOnlyGuardAndSoftAffinity(t *testing.T) {
	t.Parallel()
	app, _ := permApp(t)
	ts := httptest.NewTLSServer(app)
	defer ts.Close()
	app.Bind("127.0.0.1", ts.Listener.Addr().(*net.TCPAddr).Port)

	ownerCookie := sessionCookie(app, "owner")
	memberCookie := sessionCookie(app, "ana")

	// Mint owner write token (for tunnel), owner read-only session token (for D-0776 guard),
	// and member write token (for unattached agent accessing org-scoped device).
	ownerTokResp := mustOK(t, gpuCall(t, app, "POST", "/api/workers/token", map[string]any{
		"name":      "OrgDevBox",
		"worker_id": "org-dev-01",
	}, ownerCookie), "mint owner token")
	ownerTok, _ := ownerTokResp.body["token"].(string)

	readTok, _, err := app.Org.CreateSessionToken(context.Background(), "owner", "sess_ro", "read", 0)
	if err != nil {
		t.Fatalf("CreateSessionToken read: %v", err)
	}
	memberTokObj, err := app.Org.CreateAgentToken(context.Background(), "ana", pyjson.NewObject("label", "agent-ana", "scope", "write"))
	if err != nil {
		t.Fatalf("CreateAgentToken member: %v", err)
	}
	memberTok := strOrEmpty(memberTokObj.Value("token"))

	workRoot := t.TempDir()
	stateDir := t.TempDir()
	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:         ts.URL,
		Token:             ownerTok,
		WorkerID:          "org-dev-01",
		Name:              "Org Dev Box",
		Mode:              remoteworker.ModeDevice,
		Scope:             remoteworker.ScopeOrg,
		WorkRoots:         []string{workRoot},
		StateDir:          stateDir,
		AllowExec:         true,
		TelemetryInterval: 500 * time.Millisecond,
		TLSConfig:         ts.Client().Transport.(*http.Transport).TLSClientConfig,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = client.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if info, ok := app.Workers.GetVisibleWorker(remoteworker.DeviceAccessScope{Actor: "owner", AllowOrg: true}, "org-dev-01"); ok && info.Online {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	agentCall := func(method, path, tok string, payload any) (int, map[string]any, string) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out, string(raw)
	}

	// 1. Unattached member agent sees org-scoped device via GET /api/agent/v1/devices.
	code, body, raw := agentCall("GET", "/api/agent/v1/devices", memberTok, nil)
	if code != 200 {
		t.Fatalf("GET /api/agent/v1/devices (member): status=%d body=%s", code, raw)
	}
	if devs, _ := body["devices"].([]any); len(devs) != 1 {
		t.Fatalf("expected 1 org-scoped device visible to unattached member, got %s", raw)
	}

	// 2. Unattached write-scope agent runs SSH-equivalent exec & fs write without explicit session binding.
	code, body, raw = agentCall("POST", "/api/agent/v1/devices/org-dev-01/exec", memberTok, map[string]any{
		"cmd": "echo unattached-exec-ok",
	})
	if code != 200 || !strings.Contains(strOrEmpty(body["stdout"]), "unattached-exec-ok") {
		t.Fatalf("POST /devices/org-dev-01/exec: status=%d body=%s", code, raw)
	}
	code, _, raw = agentCall("POST", "/api/agent/v1/devices/org-dev-01/fs", memberTok, map[string]any{
		"op": "write", "path": "note.txt", "content": "from-agent",
	})
	if code != 200 {
		t.Fatalf("POST /devices/org-dev-01/fs write: status=%d body=%s", code, raw)
	}

	// 3. D-0776 Security Fix: Read-only agent token can list & read, but CANNOT exec or write (403)
	//    on BOTH /api/agent/v1/devices/... AND legacy /api/agent/v1/workers/.../jobs!
	code, body, raw = agentCall("GET", "/api/agent/v1/devices/org-dev-01/fs?op=read&path=note.txt", readTok, nil)
	if code != 200 || strOrEmpty(body["content"]) != "from-agent" {
		t.Fatalf("read-only GET fs read failed: status=%d body=%s", code, raw)
	}
	for _, tc := range []struct {
		path string
		body map[string]any
	}{
		{"/api/agent/v1/devices/org-dev-01/exec", map[string]any{"cmd": "id"}},
		{"/api/agent/v1/devices/org-dev-01/fs", map[string]any{"op": "write", "path": "x.txt", "content": "bad"}},
		{"/api/agent/v1/devices/org-dev-01/jobs", map[string]any{"command": "id"}},
		{"/api/agent/v1/workers/org-dev-01/jobs", map[string]any{"cmd": "id"}},
	} {
		cc, _, rr := agentCall("POST", tc.path, readTok, tc.body)
		if cc != 403 {
			t.Fatalf("read-only token POST %s: got %d, want 403 (body=%s)", tc.path, cc, rr)
		}
	}

	// 4. GET /api/agent/v1/context automatically exposes connected devices to agents.
	code, body, raw = agentCall("GET", "/api/agent/v1/context", memberTok, nil)
	if code != 200 {
		t.Fatalf("GET /api/agent/v1/context: status=%d body=%s", code, raw)
	}
	if ctxDevs, _ := body["devices"].([]any); len(ctxDevs) != 1 {
		t.Fatalf("expected /api/agent/v1/context to include devices, got %v", body["devices"])
	}

	// 5. Browser GET /api/devices works for both owner and member (org scope).
	for _, ck := range []map[string]string{ownerCookie, memberCookie} {
		rr := mustOK(t, gpuCall(t, app, "GET", "/api/devices", nil, ck), "browser GET /api/devices")
		if list, _ := rr.body["devices"].([]any); len(list) != 1 {
			t.Fatalf("expected 1 device in browser /api/devices, got %s", rr.raw)
		}
	}

	// 6. Disconnect and forget offline device via DELETE /api/devices/org-dev-01.
	cancel()
	<-done
	time.Sleep(100 * time.Millisecond)

	mustOK(t, gpuCall(t, app, "DELETE", "/api/devices/org-dev-01", nil, ownerCookie), "forget offline device")
}
