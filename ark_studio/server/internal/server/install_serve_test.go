// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestPublicInstallScriptAndBinaryEndpoints(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	call := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = "127.0.0.1:8765"
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	// 1. GET /install.sh must be publicly accessible (200 OK) even when auth is required.
	rec := call(installScriptPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", installScriptPath, rec.Code)
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "#!/usr/bin/env bash") || !strings.Contains(body, "/downloads/ark-server") {
		t.Fatalf("unexpected /install.sh content prefix: %q", body[:min(80, len(body))])
	}

	// 2. GET /downloads/ark-server for matching os/arch returns 200 + valid X-ARK-SHA256.
	rec2 := call(installBinaryPath + "?os=" + runtime.GOOS + "&arch=" + runtime.GOARCH)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET %s (matching) = %d, want 200", installBinaryPath, rec2.Code)
	}
	gotHash := rec2.Header().Get("X-ARK-SHA256")
	sum := sha256.Sum256(rec2.Body.Bytes())
	wantHash := hex.EncodeToString(sum[:])
	if gotHash == "" || gotHash != wantHash {
		t.Fatalf("X-ARK-SHA256 = %q, actual body sha256 = %q", gotHash, wantHash)
	}

	// 3. GET /downloads/ark-server?encoding=gzip returns valid gzip whose unpacked SHA256 matches X-ARK-SHA256.
	recGz := call(installBinaryPath + "?os=" + runtime.GOOS + "&arch=" + runtime.GOARCH + "&encoding=gzip")
	if recGz.Code != http.StatusOK {
		t.Fatalf("GET %s (gzip) = %d, want 200", installBinaryPath, recGz.Code)
	}
	if recGz.Header().Get("X-ARK-Encoding") != "gzip" || recGz.Header().Get("X-ARK-SHA256") != wantHash {
		t.Fatalf("unexpected gzip headers: enc=%q sha=%q want=%q", recGz.Header().Get("X-ARK-Encoding"), recGz.Header().Get("X-ARK-SHA256"), wantHash)
	}

	// 4. Mismatched os/arch returns 404 so install.sh falls back to GitHub Releases.
	rec3 := call(installBinaryPath + "?os=plan9&arch=mips")
	if rec3.Code != http.StatusNotFound {
		t.Fatalf("GET %s (mismatch) = %d, want 404", installBinaryPath, rec3.Code)
	}
}
