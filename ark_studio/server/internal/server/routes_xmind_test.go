// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func makeTestXmindZip(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXmindRoutesAuthAndSafety(t *testing.T) {
	t.Parallel()
	app, teamID, _ := peopleApp(t)
	owner := asIn(app, "owner", teamID)
	row, ok, err := app.Org.ProjectRow(context.Background(), teamID)
	if err != nil || !ok {
		t.Fatalf("project row: %v %v", ok, err)
	}
	root := row.Str("path")
	otherRes := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "other-xmind"}, owner)
	if otherRes.code != 200 {
		t.Fatalf("create other project: %d %s", otherRes.code, otherRes.raw)
	}
	otherID := otherRes.body["summary"].(map[string]any)["id"].(string)
	idea := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "idea", "title": "XMind", "body": "x"}, owner)
	if idea.code != 200 {
		t.Fatalf("create unit: %d %s", idea.code, idea.raw)
	}
	uid := idea.body["unit"].(map[string]any)["uid"].(string)

	attach := func(name string, data []byte) (string, string) {
		t.Helper()
		rel := "assets/files/" + name
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o600); err != nil {
			t.Fatal(err)
		}
		r := gpuCall(t, app, "POST", "/api/media", map[string]any{"unit": uid, "url": rel, "kind": "file"}, owner)
		if r.code != 200 {
			t.Fatalf("attach %s: %d %s", name, r.code, r.raw)
		}
		id, _ := r.body["id"].(float64)
		if id == 0 {
			t.Fatalf("missing media id for %s: %s", name, r.raw)
		}
		return strconv.FormatInt(int64(id), 10), full
	}

	valid := makeTestXmindZip(t, map[string][]byte{
		"content.json": []byte(`[{"id":"s1","title":"Plan","rootTopic":{"id":"r1","title":"Root","href":"javascript:alert(1)","notes":{"plain":{"content":"Hello"}},"children":{"attached":[{"id":"c1","title":"Child"}]}}}]`),
	})
	legacy := makeTestXmindZip(t, map[string][]byte{"content.xml": []byte("<xmap-content/>")})
	validID, validPath := attach("demo.xmind", valid)
	legacyID, _ := attach("legacy.xmind", legacy)
	corruptID, _ := attach("broken.xmind", []byte("not a zip"))
	beforeHash := sha256.Sum256(valid)

	// Browser owner read succeeds, sends private/no-store, and strips javascript: href.
	req := httptest.NewRequest("GET", "/api/media/"+validID+"/xmind", nil)
	req.Host = "127.0.0.1:8765"
	req.RemoteAddr = "127.0.0.1:50000"
	for k, v := range owner {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("web xmind expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" && cc != "private, no-store" {
		t.Fatalf("expected no-store Cache-Control, got %q", cc)
	}
	rWeb := gpuCall(t, app, "GET", "/api/media/"+validID+"/xmind", nil, owner)
	if rWeb.code != 200 {
		t.Fatalf("web xmind expected 200, got %d: %s", rWeb.code, rWeb.raw)
	}

	agentTok, _, err := app.Org.CreateSessionToken(context.Background(), "owner", "s_20261229010203abcdef", "read", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentHeaders := map[string]string{
		"Authorization": "Bearer " + agentTok,
		"X-ARK-Project": teamID,
	}
	rAgent := gpuCall(t, app, "GET", "/api/agent/v1/media/"+validID+"/xmind", nil, agentHeaders)
	if rAgent.code != 200 {
		t.Fatalf("agent xmind expected 200, got %d: %s", rAgent.code, rAgent.raw)
	}
	if rWeb.raw == "" || !bytes.Contains([]byte(rAgent.raw), []byte(`"Root"`)) {
		t.Fatalf("unexpected agent projection: %s", rAgent.raw)
	}
	if bytes.Contains([]byte(rWeb.raw), []byte("javascript:")) || bytes.Contains([]byte(rAgent.raw), []byte("javascript:")) {
		t.Fatalf("javascript URI leaked in projection")
	}

	// Auth and cross-project isolation.
	if r := gpuCall(t, app, "GET", "/api/media/"+validID+"/xmind", nil, map[string]string{"X-ARK-Project": teamID}); r.code != 401 {
		t.Fatalf("unauthenticated web xmind expected 401, got %d", r.code)
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/media/"+validID+"/xmind", nil, owner); r.code != 401 {
		t.Fatalf("cookie-only agent xmind expected 401, got %d", r.code)
	}
	otherHeaders := map[string]string{
		"Authorization": "Bearer " + agentTok,
		"X-ARK-Project": otherID,
	}
	if r := gpuCall(t, app, "GET", "/api/agent/v1/media/"+validID+"/xmind", nil, otherHeaders); r.code != 404 {
		t.Fatalf("cross-project agent xmind expected 404, got %d", r.code)
	}

	// Error mapping & file immutability.
	if r := gpuCall(t, app, "GET", "/api/media/"+legacyID+"/xmind", nil, owner); r.code != 415 {
		t.Fatalf("legacy XML expected 415, got %d: %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/media/"+corruptID+"/xmind", nil, owner); r.code != 400 {
		t.Fatalf("corrupt archive expected 400, got %d: %s", r.code, r.raw)
	}
	after, err := os.ReadFile(validPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != beforeHash {
		t.Fatalf("valid .xmind file changed on disk during read")
	}

	want := map[string]bool{
		`goonly:regex:^/api/media/(\d+)/xmind$`:          false,
		`goonly:regex:^/api/agent/v1/media/(\d+)/xmind$`: false,
	}
	for _, gr := range GoOnlyRoutes {
		if _, ok := want[gr.ID]; ok {
			want[gr.ID] = true
		}
	}
	for id, found := range want {
		if !found {
			t.Fatalf("GoOnlyRoutes missing %s", id)
		}
	}
}
