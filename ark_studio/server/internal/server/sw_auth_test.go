// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServiceWorkerIsPublicWhenSignedOut(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)

	call := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req.Host = "127.0.0.1:8765"
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	// Signed-out GET / still redirects to /login.
	root := call("/")
	if root.Code != 302 || !strings.Contains(root.Header().Get("Location"), "/login") {
		t.Fatalf("signed-out /: code=%d location=%q", root.Code, root.Header().Get("Location"))
	}

	// Signed-out GET /sw.js must return 200 OK with Cache-Control: no-store so
	// browsers can always update a stale service worker and self-heal.
	for _, target := range []string{"/sw.js", "/sw.js?v=" + app.Assets.Version()} {
		r := call(target)
		if r.Code != 200 {
			t.Fatalf("signed-out %s: code=%d body=%q", target, r.Code, r.Body.String())
		}
		if cc := r.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("signed-out %s: Cache-Control=%q, want no-store", target, cc)
		}
		if ct := r.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Fatalf("signed-out %s: Content-Type=%q, want javascript", target, ct)
		}
		if !strings.Contains(r.Body.String(), "CACHE_VERSION") {
			t.Fatalf("signed-out %s: unexpected body prefix", target)
		}
	}
}

func TestStaticAssetMarksStaleBuildVersion(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	hdrs := sessionCookie(app, "owner")
	call := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req.Host = "127.0.0.1:8765"
		req.RemoteAddr = "127.0.0.1:50000"
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}

	curVer := app.Assets.Version()
	fresh := call("/js/boot.js?v=" + curVer)
	if fresh.Code != 200 {
		t.Fatalf("fresh boot.js: code=%d", fresh.Code)
	}
	if !strings.Contains(fresh.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("fresh boot.js: Cache-Control=%q, want immutable", fresh.Header().Get("Cache-Control"))
	}
	if got := fresh.Header().Get("X-ARK-Stale-Build"); got != "" {
		t.Fatalf("fresh boot.js: unexpected X-ARK-Stale-Build=%q", got)
	}

	stale := call("/js/boot.js?v=stale-prev-build")
	if stale.Code != 200 {
		t.Fatalf("stale boot.js: code=%d", stale.Code)
	}
	if cc := stale.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("stale boot.js: Cache-Control=%q, want no-store", cc)
	}
	if got := stale.Header().Get("X-ARK-Stale-Build"); got != "1" {
		t.Fatalf("stale boot.js: X-ARK-Stale-Build=%q, want 1", got)
	}
	if got := stale.Header().Get("X-ARK-Build"); got != curVer {
		t.Fatalf("stale boot.js: X-ARK-Build=%q, want %q", got, curVer)
	}
}
