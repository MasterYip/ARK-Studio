// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestIndexStylesheetsAndScriptsLoad guards the boot loading path: every
// stylesheet and local script referenced by the served index.html must be
// reachable with the server-generated ?v= version (T-0816). A missing or
// mistyped asset here leaves the app on "Stylesheet unavailable" at boot.
func TestIndexStylesheetsAndScriptsLoad(t *testing.T) {
	isolateTestEnv(t)
	webRoot := filepath.Join("..", "..", "..", "web")
	if _, err := os.Stat(filepath.Join(webRoot, "index.html")); err != nil {
		t.Skip("web sources not beside the server:", err)
	}
	root := t.TempDir()
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		Host:         "127.0.0.1",
		Port:         8765,
		NoDemo:       true,
		SessionsRoot: filepath.Join(root, "sessions"),
		WebRoot:      webRoot,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	app.Bind("127.0.0.1", 8765)
	get := func(target string) *httptest.ResponseRecorder {
		if strings.HasPrefix(target, "./") {
			target = "/" + target[2:]
		}
		r := httptest.NewRequest("GET", target, nil)
		r.Host = "127.0.0.1:8765"
		r.RemoteAddr = "127.0.0.1:50000"
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	page := get("/")
	if page.Code != 200 {
		t.Fatalf("GET / = %d body=%s", page.Code, page.Body.String())
	}
	html := page.Body.String()
	linkRe := regexp.MustCompile(`<link\b[^>]*>`)
	hrefRe := regexp.MustCompile(`\bhref="([^"]+)"`)
	styleRe := regexp.MustCompile(`\bdata-ark-style\b`)
	var styles [][]string
	for _, tag := range linkRe.FindAllString(html, -1) {
		if !styleRe.MatchString(tag) {
			continue
		}
		if m := hrefRe.FindStringSubmatch(tag); m != nil {
			styles = append(styles, m)
		}
	}
	if len(styles) < 20 {
		t.Fatalf("index declares only %d stylesheets", len(styles))
	}
	scriptRe := regexp.MustCompile(`<script\b[^>]*\bsrc="([^"]+)"`)
	scripts := scriptRe.FindAllStringSubmatch(html, -1)
	if len(scripts) < 2 {
		t.Fatalf("index declares only %d scripts", len(scripts))
	}
	for _, m := range styles {
		href := m[1]
		if !strings.Contains(href, "?v=") {
			t.Errorf("stylesheet %q has no version query", href)
		}
		w := get(href)
		if w.Code != 200 {
			t.Errorf("stylesheet %s = %d", href, w.Code)
			continue
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
			t.Errorf("stylesheet %s content-type = %q", href, ct)
		}
		if w.Body.Len() == 0 {
			t.Errorf("stylesheet %s is empty", href)
		}
	}
	for _, m := range scripts {
		src := m[1]
		if !strings.HasPrefix(src, "./") && !strings.HasPrefix(src, "/") {
			continue
		}
		if !strings.Contains(src, "?v=") {
			t.Errorf("script %q has no version query", src)
		}
		w := get(src)
		if w.Code != 200 {
			t.Errorf("script %s = %d", src, w.Code)
			continue
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Errorf("script %s content-type = %q", src, ct)
		}
		if w.Body.Len() == 0 {
			t.Errorf("script %s is empty", src)
		}
	}
}
