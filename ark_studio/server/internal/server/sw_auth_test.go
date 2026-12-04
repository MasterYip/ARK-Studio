package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServiceWorkerIsPublicWhenSignedOut(t *testing.T) {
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
