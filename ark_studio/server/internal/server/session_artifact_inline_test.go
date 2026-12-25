// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T-0993: Session artifact download supports ?inline=1 for inline PDF preview
// with PDFCSP + X-Frame-Options: SAMEORIGIN + Accept-Ranges: bytes while
// keeping attachment disposition by default for backwards compatibility.
func TestSessionArtifactDownloadInlinePDF(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	r := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{
		"platform": "echo",
		"title":    "PDF Artifact Session",
		"prompt":   "hello",
	}, nil)
	if r.code != 200 {
		t.Fatalf("start session: %d %s", r.code, r.raw)
	}
	sid := r.body["session"].(map[string]any)["id"].(string)
	t.Cleanup(func() {
		gpuCall(t, app, "PATCH", "/api/agent-sessions/"+sid, map[string]any{"closed": true}, nil)
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if s, _ := app.Sessions.Get(sid); s == nil || !app.Sessions.IsActive(s) {
				return
			}
		}
	})
	sess, err := app.Sessions.Get(sid)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	pdfBytes := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	pdfPath := filepath.Join(sess.Workspace(), "report.pdf")
	if err := os.WriteFile(pdfPath, pdfBytes, 0o644); err != nil {
		t.Fatalf("write pdf: %v", err)
	}
	htmlPath := filepath.Join(sess.Workspace(), "page.html")
	if err := os.WriteFile(htmlPath, []byte("<h1>unsafe</h1>"), 0o644); err != nil {
		t.Fatalf("write html: %v", err)
	}

	req := func(method, url string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(method, url, nil)
		r.Host = "127.0.0.1:8765"
		r.RemoteAddr = "127.0.0.1:50000"
		app.ServeHTTP(rec, r)
		return rec
	}

	// 1. inline=1 GET serves PDF inline with PDFCSP, SAMEORIGIN, Accept-Ranges: bytes.
	got := req(http.MethodGet, "/api/agent-sessions/"+sid+"/artifacts/download?path=report.pdf&inline=1")
	if got.Code != 200 {
		t.Fatalf("inline GET: %d %s", got.Code, got.Body.String())
	}
	if ct := got.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("inline Content-Type = %q, want application/pdf", ct)
	}
	if cd := got.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
		t.Fatalf("inline Content-Disposition = %q, want inline;", cd)
	}
	if xfo := got.Header().Get("X-Frame-Options"); xfo != "SAMEORIGIN" {
		t.Fatalf("inline X-Frame-Options = %q, want SAMEORIGIN", xfo)
	}
	if csp := got.Header().Get("Content-Security-Policy"); csp != PDFCSP {
		t.Fatalf("inline CSP = %q, want PDFCSP %q", csp, PDFCSP)
	}
	if ar := got.Header().Get("Accept-Ranges"); ar != "bytes" {
		t.Fatalf("inline Accept-Ranges = %q, want bytes", ar)
	}
	if got.Body.String() != string(pdfBytes) {
		t.Fatalf("inline body mismatch: got %d bytes", got.Body.Len())
	}

	// 2. inline=1 HEAD succeeds with matching headers and empty body.
	head := req(http.MethodHead, "/api/agent-sessions/"+sid+"/artifacts/download?path=report.pdf&inline=1")
	if head.Code != 200 || head.Header().Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(head.Header().Get("Content-Disposition"), "inline;") ||
		head.Body.Len() != 0 {
		t.Fatalf("inline HEAD: code=%d ct=%q cd=%q body=%d", head.Code, head.Header().Get("Content-Type"), head.Header().Get("Content-Disposition"), head.Body.Len())
	}

	// 3. Default without inline=1 keeps Content-Disposition: attachment.
	dl := req(http.MethodGet, "/api/agent-sessions/"+sid+"/artifacts/download?path=report.pdf")
	if dl.Code != 200 {
		t.Fatalf("default download: %d %s", dl.Code, dl.Body.String())
	}
	if cd := dl.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("default Content-Disposition = %q, want attachment;", cd)
	}
	if ar := dl.Header().Get("Accept-Ranges"); ar != "bytes" {
		t.Fatalf("default Accept-Ranges = %q, want bytes", ar)
	}

	// 4. Non-previewable active content (.html) stays attachment even with inline=1.
	htmlResp := req(http.MethodGet, "/api/agent-sessions/"+sid+"/artifacts/download?path=page.html&inline=1")
	if htmlResp.Code != 200 {
		t.Fatalf("html inline: %d", htmlResp.Code)
	}
	if cd := htmlResp.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("html Content-Disposition = %q, want attachment;", cd)
	}
	if ct := htmlResp.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("html Content-Type = %q, want application/octet-stream", ct)
	}
}
