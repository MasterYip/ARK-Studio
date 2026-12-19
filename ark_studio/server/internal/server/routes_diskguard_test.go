// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/diskguard"
)

func newDiskGuardTestApp(t *testing.T, freeBytes *atomic.Int64) (*App, *diskguard.Guard) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("ARK_BLACKBOX", "1")
	t.Setenv("ARK_BLACKBOX_DIR", filepath.Join(base, "blackbox"))
	app, err := NewApp(Config{
		Root:         filepath.Join(base, "projects"),
		SessionsRoot: filepath.Join(base, "sessions"),
		NoDemo:       true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.Bind("127.0.0.1", 8765)

	g := diskguard.New(diskguard.Config{
		Targets: []diskguard.Target{
			{Label: "projects", Path: app.Root},
			{Label: "sessions", Path: filepath.Join(base, "sessions")},
		},
		WarnBytes:       20 << 30,
		CriticalBytes:   10 << 30,
		HysteresisBytes: 1 << 30,
		FreeFunc:        func(string) (int64, bool) { return freeBytes.Load(), true },
		StatFunc:        func(string) (int64, string, bool) { return 200 << 30, "dev:1", true },
	})
	app.SetDiskGuard(g)
	return app, g
}

func diskGuardHTTP(t *testing.T, app *App, method, path string, body []byte, contentType string, extraHeaders map[string]string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:8765"+path, bytes.NewReader(body))
	req.Host = "127.0.0.1:8765"
	req.RemoteAddr = "127.0.0.1:54321"
	req.RequestURI = path
	if len(body) > 0 {
		req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", "http://127.0.0.1:8765")
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	raw := rec.Body.String()
	var parsed map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	return rec.Code, parsed, raw
}

func TestDiskGuardGoOnlyRouteRegistered(t *testing.T) {
	want := "goonly:exact:" + diskGuardPath
	for _, r := range GoOnlyRoutes {
		if r.ID == want {
			return
		}
	}
	t.Fatalf("%s missing from GoOnlyRoutes", want)
}

func TestDiskGuardHealthAndStatusEndpoint(t *testing.T) {
	var free atomic.Int64
	free.Store(15 << 30) // warn
	app, g := newDiskGuardTestApp(t, &free)

	code, health, raw := diskGuardHTTP(t, app, http.MethodGet, "/api/health", nil, "", nil)
	if code != 200 {
		t.Fatalf("GET /api/health: %d %s", code, raw)
	}
	dg, _ := health["disk_guard"].(map[string]any)
	if dg == nil || dg["level"] != "warn" || dg["shedding"] != false {
		t.Fatalf("expected warn disk_guard summary in /api/health, got %s", raw)
	}
	if _, leaked := dg["mounts"]; leaked {
		t.Fatalf("/api/health must stay compact without mount paths: %s", raw)
	}

	code, status, raw := diskGuardHTTP(t, app, http.MethodGet, diskGuardPath, nil, "", nil)
	if code != 200 || status["level"] != "warn" || status["shedding"] != false {
		t.Fatalf("GET %s: %d %s", diskGuardPath, code, raw)
	}
	mounts, _ := status["mounts"].([]any)
	if len(mounts) != 1 {
		t.Fatalf("expected 1 deduped mount, got %s", raw)
	}

	// Drop below critical and verify both endpoints report critical + shedding=true.
	free.Store(4 << 30)
	g.Refresh()
	code, health, raw = diskGuardHTTP(t, app, http.MethodGet, "/api/health", nil, "", nil)
	if code != 200 {
		t.Fatalf("GET /api/health critical: %d %s", code, raw)
	}
	dg, _ = health["disk_guard"].(map[string]any)
	if dg == nil || dg["level"] != "critical" || dg["shedding"] != true {
		t.Fatalf("expected critical disk_guard summary in /api/health, got %s", raw)
	}
}

func TestDiskGuardCriticalShedsSnapshotsAndLargeUploadsWhilePreservingCoreWrites(t *testing.T) {
	var free atomic.Int64
	free.Store(4 << 30) // critical (< 10 GiB)
	app, _ := newDiskGuardTestApp(t, &free)

	p := app.project
	beforeSnaps := len(app.Blackbox.List(bbProject{app, p}))

	// 1. Periodic blackbox snapshot is rejected/skipped cleanly without creating files.
	if _, err := app.Blackbox.Snapshot(context.Background(), bbProject{app, p}, "periodic", true); !errors.Is(err, diskguard.ErrDiskSpaceLow) {
		t.Fatalf("expected ErrDiskSpaceLow on periodic blackbox snapshot, got %v", err)
	}
	if got := len(app.Blackbox.List(bbProject{app, p})); got != beforeSnaps {
		t.Fatalf("periodic snapshot should not create files under critical pressure: before=%d after=%d", beforeSnaps, got)
	}

	// 2. Manual POST /api/blackbox returns 507 DISK_SPACE_LOW.
	code, body, raw := diskGuardHTTP(t, app, http.MethodPost, "/api/blackbox", []byte(`{"reason":"manual"}`), "application/json", nil)
	if code != http.StatusInsufficientStorage {
		t.Fatalf("POST /api/blackbox expected 507, got %d %s", code, raw)
	}
	if errObj, _ := body["error"].(map[string]any); errObj == nil || errObj["code"] != diskguard.CodeDiskSpaceLow {
		t.Fatalf("POST /api/blackbox expected DISK_SPACE_LOW, got %s", raw)
	}

	// 3. pre-agent blackbox snapshot during prepareSessionLaunch is skipped cleanly without failing launch.
	c := &reqCtx{app: app, ctx: context.Background()}
	launchBody := pyjson.NewObject("access_mode", "full_access")
	if err := c.prepareSessionLaunch(p, launchBody); err != nil {
		t.Fatalf("prepareSessionLaunch must not fail when pre-agent snapshot is shed: %v", err)
	}
	if got := len(app.Blackbox.List(bbProject{app, p})); got != beforeSnaps {
		t.Fatalf("pre-agent snapshot should be skipped under critical pressure: before=%d after=%d", beforeSnaps, got)
	}

	// 4. Core unit creation, editing, comments, and delete/cleanup MUST succeed under critical disk space.
	code, unitResp, raw := diskGuardHTTP(t, app, http.MethodPost, "/api/units",
		[]byte(`{"title":"Core unit under disk pressure","type":"note","content":"important decision"}`), "application/json", nil)
	if code != 200 {
		t.Fatalf("core POST /api/units must succeed under critical disk pressure: %d %s", code, raw)
	}
	unitObj, _ := unitResp["unit"].(map[string]any)
	uid, _ := unitObj["uid"].(string)
	if uid == "" {
		t.Fatalf("missing uid in unit response: %s", raw)
	}

	code, _, raw = diskGuardHTTP(t, app, http.MethodPost, "/api/units/"+uid+"/comments",
		[]byte(`{"body":"still allowed"}`), "application/json", nil)
	if code != 200 {
		t.Fatalf("core POST comment must succeed under critical disk pressure: %d %s", code, raw)
	}

	// 5. Non-essential large uploads (> 1 MiB) return 507 DISK_SPACE_LOW.
	largeBytes := bytes.Repeat([]byte("A"), 1<<20+64)
	largeB64 := base64.StdEncoding.EncodeToString(largeBytes)
	largeMediaReq, _ := json.Marshal(map[string]any{
		"unit":     uid,
		"filename": "large.png",
		"data":     largeB64,
	})
	code, body, raw = diskGuardHTTP(t, app, http.MethodPost, "/api/media/upload", largeMediaReq, "application/json", nil)
	if code != http.StatusInsufficientStorage {
		t.Fatalf("large /api/media/upload expected 507, got %d %s", code, raw)
	}
	if errObj, _ := body["error"].(map[string]any); errObj == nil || errObj["code"] != diskguard.CodeDiskSpaceLow {
		t.Fatalf("large /api/media/upload expected DISK_SPACE_LOW, got %s", raw)
	}

	// Large streaming multipart upload (> 1 MiB) also returns 507 DISK_SPACE_LOW.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(largeBytes); err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("unit", uid)
	_ = mw.Close()
	code, body, raw = diskGuardHTTP(t, app, http.MethodPost, mediaUploadStreamPath, mpBuf.Bytes(), mw.FormDataContentType(), nil)
	if code != http.StatusInsufficientStorage {
		t.Fatalf("large streaming upload expected 507, got %d %s", code, raw)
	}
	if errObj, _ := body["error"].(map[string]any); errObj == nil || errObj["code"] != diskguard.CodeDiskSpaceLow {
		t.Fatalf("large streaming upload expected DISK_SPACE_LOW, got %s", raw)
	}

	// Large agent asset upload (> 1 MiB) returns 507 DISK_SPACE_LOW.
	agentHeaders := map[string]string{"Authorization": "Bearer " + app.AgentToken()}
	code, body, raw = diskGuardHTTP(t, app, http.MethodPost, "/api/agent/v1/assets/upload", largeMediaReq, "application/json", agentHeaders)
	if code != http.StatusInsufficientStorage {
		t.Fatalf("large agent asset upload expected 507, got %d %s", code, raw)
	}
	if errObj, _ := body["error"].(map[string]any); errObj == nil || errObj["code"] != diskguard.CodeDiskSpaceLow {
		t.Fatalf("large agent asset upload expected DISK_SPACE_LOW, got %s", raw)
	}

	// Large session upload (> 1 MiB) returns 507 DISK_SPACE_LOW (enable session uploads first).
	code, _, raw = diskGuardHTTP(t, app, http.MethodPatch, "/api/project/settings",
		[]byte(`{"sessions":{"accept_uploads":true}}`), "application/json", nil)
	if code != 200 {
		t.Fatalf("enable session uploads: %d %s", code, raw)
	}
	largeSessReq, _ := json.Marshal(map[string]any{
		"content": string(largeBytes),
		"mode":    "replace",
		"offset":  0,
	})
	code, body, raw = diskGuardHTTP(t, app, http.MethodPost, "/api/agent/v1/sessions/sess_diskguard_1/upload",
		largeSessReq, "application/json", agentHeaders)
	if code != http.StatusInsufficientStorage {
		t.Fatalf("large session upload expected 507, got %d %s", code, raw)
	}
	if errObj, _ := body["error"].(map[string]any); errObj == nil || errObj["code"] != diskguard.CodeDiskSpaceLow {
		t.Fatalf("large session upload expected DISK_SPACE_LOW, got %s", raw)
	}

	// Small media upload (<= 1 MiB) still succeeds.
	smallMediaReq, _ := json.Marshal(map[string]any{
		"unit":     uid,
		"filename": "tiny.png",
		"data":     base64.StdEncoding.EncodeToString([]byte("small-png-bytes")),
	})
	code, _, raw = diskGuardHTTP(t, app, http.MethodPost, "/api/media/upload", smallMediaReq, "application/json", nil)
	if code != 200 {
		t.Fatalf("small <=1MiB media upload should still succeed: %d %s", code, raw)
	}

	// Delete / archive cleanup operations ALWAYS succeed under critical disk pressure.
	code, _, raw = diskGuardHTTP(t, app, http.MethodPost, "/api/units/"+uid+"/archive", []byte(`{}`), "application/json", nil)
	if code != 200 {
		t.Fatalf("archive unit must succeed under critical disk pressure: %d %s", code, raw)
	}
	code, _, raw = diskGuardHTTP(t, app, http.MethodDelete, "/api/trash", nil, "", nil)
	if code != 200 {
		t.Fatalf("DELETE /api/trash must succeed under critical disk pressure: %d %s", code, raw)
	}
}
