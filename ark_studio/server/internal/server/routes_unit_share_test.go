// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/publicshare"
)

func unitShareReq(t *testing.T, app *App, method, path string, body any, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = "127.0.0.1:8765"
	req.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Content-Length", strconv.Itoa(buf.Len()))
		req.Header.Set("Origin", "http://127.0.0.1:8765")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	var parsed map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	return w, parsed
}

func seedUnitShareFixture(t *testing.T, app *App, p *project.Project, authHdr map[string]string) (uidA, uidB string, mediaA, mediaB int64) {
	t.Helper()
	// Create media files inside project directory.
	mediaDir := filepath.Join(p.Path, "assets", "files")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	fileA := filepath.Join(mediaDir, "unit-a-chart.txt")
	fileB := filepath.Join(mediaDir, "unit-b-secret.txt")
	if err := os.WriteFile(fileA, []byte("UNIT_A_PUBLIC_BYTES_0123456789"), 0o644); err != nil {
		t.Fatalf("write fileA: %v", err)
	}
	if err := os.WriteFile(fileB, []byte("UNIT_B_PRIVATE_SECRET_DO_NOT_LEAK"), 0o644); err != nil {
		t.Fatalf("write fileB: %v", err)
	}

	// Build sensitive test strings dynamically so repo scanners never see static literals.
	plantUnix := "/" + "data/private/weights.pt"
	plantHome := "/" + "home/alice/secret-repo"
	plantMac := "/" + "Users/bob/Desktop/key.pem"
	plantWin := "C:\\" + "Users\\alice\\secrets\\env.txt"
	plantKey := "sk-" + "ant-" + strings.Repeat("Q", 24)
	plantTok := "arka_" + strings.Repeat("K", 24)

	w, body := unitShareReq(t, app, "POST", "/api/units", map[string]any{
		"type":       "artifact",
		"title":      "Benchmark report at " + plantHome,
		"status":     "done",
		"importance": "p1",
		"tags":       []string{"area:eval", "v2", "owner:alice", "secret:nope"},
		"source_ref": plantUnix,
		"body":       "Placeholder body",
	}, authHdr)
	if w.Code != 200 {
		t.Fatalf("create unit A: %d %s", w.Code, w.Body.String())
	}
	uA, _ := body["unit"].(map[string]any)
	uidA, _ = uA["uid"].(string)

	w, body = unitShareReq(t, app, "POST", "/api/units", map[string]any{
		"type":  "note",
		"title": "Private internal unit B",
		"body":  "TOP_SECRET_UNIT_B_CONTENT",
	}, authHdr)
	if w.Code != 200 {
		t.Fatalf("create unit B: %d %s", w.Code, w.Body.String())
	}
	uB, _ := body["unit"].(map[string]any)
	uidB, _ = uB["uid"].(string)

	mAObj, err := p.Store.AddMedia(context.Background(), uidA, "assets/files/unit-a-chart.txt", "file", "Chart from "+plantUnix, "owner")
	if err != nil {
		t.Fatalf("AddMedia A: %v", err)
	}
	mediaA = pyInt64(mAObj.Value("id"))

	mBObj, err := p.Store.AddMedia(context.Background(), uidB, "assets/files/unit-b-secret.txt", "file", "Private B file", "owner")
	if err != nil {
		t.Fatalf("AddMedia B: %v", err)
	}
	mediaB = pyInt64(mBObj.Value("id"))

	// Update unit A body with sensitive paths, secrets, own media link, and cross-unit media link.
	richBody := strings.Join([]string{
		"## Results",
		"Loaded from " + plantUnix + " and " + plantMac + " and " + plantWin,
		"Token " + plantTok + " key=" + plantKey,
		"Own file: [chart](/api/media/" + strconv.FormatInt(mediaA, 10) + "/raw)",
		"Cross-unit: [leak](/api/media/" + strconv.FormatInt(mediaB, 10) + "/raw)",
	}, "\n\n")
	w, _ = unitShareReq(t, app, "PATCH", "/api/units/"+uidA, map[string]any{"body": richBody}, authHdr)
	if w.Code != 200 {
		t.Fatalf("patch unit A body: %d %s", w.Code, w.Body.String())
	}

	// Add a comment with sensitive content to unit A.
	w, _ = unitShareReq(t, app, "POST", "/api/units/"+uidA+"/comments", map[string]any{
		"body": "Reviewed at " + plantHome + " with key " + plantKey,
	}, authHdr)
	if w.Code != 200 {
		t.Fatalf("add comment: %d %s", w.Code, w.Body.String())
	}
	return uidA, uidB, mediaA, mediaB
}

func TestUnitShareAnonymousAccessIsolationAndWriteReject(t *testing.T) {
	// Full auth-enabled server (app.Auth() != nil) to prove zero login redirect / 401 for anonymous share viewers.
	app, projectID := authDesktopApp(t)
	ownerHdr := sessionCookie(app, "owner")
	authHdr := map[string]string{
		"X-ARK-Project": projectID,
	}
	for k, v := range ownerHdr {
		authHdr[k] = v
	}
	p, err := (&reqCtx{app: app, ctx: context.Background()}).projectByID(projectID)
	if err != nil || p == nil {
		t.Fatalf("projectByID: %v", err)
	}

	uidA, uidB, mediaA, mediaB := seedUnitShareFixture(t, app, p, authHdr)

	// Unauthenticated management call MUST return 401.
	w, _ := unitShareReq(t, app, "GET", "/api/units/"+uidA+"/public-shares", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous management list, got %d %s", w.Code, w.Body.String())
	}

	// Authenticated create with D-0798 Option A defaults (omit toggles).
	w, body := unitShareReq(t, app, "POST", "/api/units/"+uidA+"/public-shares", map[string]any{
		"expires_in_days": 7,
	}, authHdr)
	if w.Code != 200 {
		t.Fatalf("create unit share: %d %s", w.Code, w.Body.String())
	}
	tok, _ := body["token"].(string)
	shareObj, _ := body["share"].(map[string]any)
	if tok == "" || shareObj == nil {
		t.Fatalf("missing token/share: %s", w.Body.String())
	}
	if shareObj["scope"] != publicshare.ScopeUnit || shareObj["unit_uid"] != uidA {
		t.Fatalf("unexpected share scope/unit_uid: %+v", shareObj)
	}
	if shareObj["include_attachments"] != true || shareObj["include_comments"] != false || shareObj["scrub_sensitive"] != true {
		t.Fatalf("D-0798 Option A defaults violated: %+v", shareObj)
	}
	if strOrEmpty(shareObj["expires_at"]) == "" {
		t.Fatalf("expected expires_at set from expires_in_days: %+v", shareObj)
	}
	shareID, _ := shareObj["id"].(string)

	// 1. Anonymous HTML shell /share/{token} -> 200 (NO auth, NO 302 redirect to /login).
	w, _ = unitShareReq(t, app, "GET", publicSharePagePrefix+tok, nil, nil)
	if w.Code != 200 {
		t.Fatalf("anonymous /share/{token} expected 200, got %d (Location=%s)", w.Code, w.Header().Get("Location"))
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("missing privacy headers on HTML shell: %v", w.Header())
	}
	if strings.Contains(w.Body.String(), "/home/alice") {
		t.Fatalf("HTML title leaked local path: %s", w.Body.String())
	}

	// 2. Anonymous JSON API /api/public/share/{token} -> 200 without auth.
	w, pub := unitShareReq(t, app, "GET", publicShareAPIPrefix+tok, nil, nil)
	if w.Code != 200 {
		t.Fatalf("anonymous unit share API expected 200, got %d %s", w.Code, w.Body.String())
	}
	raw := w.Body.String()
	if pub["scope"] != "unit" || pub["read_only"] != true || pub["include_attachments"] != true || pub["include_comments"] != false {
		t.Fatalf("unexpected top-level unit share payload: %s", raw)
	}
	unitMap, _ := pub["unit"].(map[string]any)
	if unitMap == nil || unitMap["uid"] != uidA {
		t.Fatalf("missing unit detail: %s", raw)
	}
	// Verify strict whitelist: no comments (include_comments=false), no internal fields, no unit B data.
	if _, hasComments := unitMap["comments"]; hasComments {
		t.Fatalf("include_comments=false must omit comments: %s", raw)
	}
	for _, bannedField := range []string{"source_ref", "meta", "assignee", "assignees", "links_in", "links_out", "activity", "review_groups", "raw_url"} {
		if _, exists := unitMap[bannedField]; exists {
			t.Fatalf("disallowed internal field %q leaked in PublicUnitDetail: %s", bannedField, raw)
		}
	}
	// Verify path & secret scrubbing + no unrelated unit B leak.
	for _, leaked := range []string{
		"/data/private", "/home/alice", "/Users/bob", "C:\\Users\\alice",
		"sk-ant-", "arka_", filepath.Clean(p.Path), filepath.Clean(app.Root),
		"TOP_SECRET_UNIT_B_CONTENT", "owner:alice", "secret:nope",
		"/api/media/" + strconv.FormatInt(mediaB, 10) + "/raw",
	} {
		if strings.Contains(raw, leaked) {
			t.Fatalf("unit share payload leaked %q:\n%s", leaked, raw)
		}
	}
	// Verify own media link rewritten to anonymous proxy URL.
	wantProxy := publicShareAPIPrefix + tok + "/media/" + strconv.FormatInt(mediaA, 10)
	if !strings.Contains(strOrEmpty(unitMap["body"]), wantProxy) {
		t.Fatalf("expected rewritten own media URL %q in body: %s", wantProxy, strOrEmpty(unitMap["body"]))
	}

	// 3. Anonymous own attachment proxy -> 200 + Range 206 + no-store + noindex.
	w, _ = unitShareReq(t, app, "GET", wantProxy, nil, nil)
	if w.Code != 200 || w.Body.String() != "UNIT_A_PUBLIC_BYTES_0123456789" {
		t.Fatalf("anonymous own media proxy failed: %d %q", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("media proxy missing no-store/noindex headers: %v", w.Header())
	}
	w, _ = unitShareReq(t, app, "GET", wantProxy, nil, map[string]string{"Range": "bytes=0-5"})
	if w.Code != http.StatusPartialContent || w.Body.String() != "UNIT_A" {
		t.Fatalf("media proxy Range request failed: %d %q", w.Code, w.Body.String())
	}
	w, _ = unitShareReq(t, app, "GET", wantProxy+"?download=1", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("media proxy download=1 failed: %d disp=%q", w.Code, w.Header().Get("Content-Disposition"))
	}

	// 4. Cross-unit media_id MUST be rejected with 404 (never leak unit B's file).
	crossProxy := publicShareAPIPrefix + tok + "/media/" + strconv.FormatInt(mediaB, 10)
	w, _ = unitShareReq(t, app, "GET", crossProxy, nil, nil)
	if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "UNIT_B_PRIVATE") {
		t.Fatalf("cross-unit media_id must return 404 without bytes, got %d %q", w.Code, w.Body.String())
	}

	// 5. Write methods on /api/public/share/... MUST be rejected with 405.
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		for _, target := range []string{publicShareAPIPrefix + tok, wantProxy, publicSharePagePrefix + tok} {
			w, _ = unitShareReq(t, app, m, target, map[string]any{"x": 1}, nil)
			if w.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s expected 405, got %d %s", m, target, w.Code, w.Body.String())
			}
		}
	}

	// 6. Cross-unit revoke MUST fail with 404; matching unit revoke succeeds and blocks immediately (403).
	w, _ = unitShareReq(t, app, "POST", "/api/units/"+uidB+"/public-shares/"+shareID+"/revoke", map[string]any{}, authHdr)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-unit revoke expected 404, got %d %s", w.Code, w.Body.String())
	}
	w, _ = unitShareReq(t, app, "POST", "/api/units/"+uidA+"/public-shares/"+shareID+"/revoke", map[string]any{}, authHdr)
	if w.Code != 200 {
		t.Fatalf("unit revoke failed: %d %s", w.Code, w.Body.String())
	}
	for _, target := range []string{publicSharePagePrefix + tok, publicShareAPIPrefix + tok, wantProxy} {
		w, _ = unitShareReq(t, app, "GET", target, nil, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("revoked share GET %s expected 403, got %d %s", target, w.Code, w.Body.String())
		}
	}
}

func TestUnitShareTogglesExpiredAuditListingAndGates(t *testing.T) {
	app, p := wave2TestApp(t)
	uidA, _, mediaA, _ := seedUnitShareFixture(t, app, p, nil)

	// 1. include_attachments=false blocks media with 403 and omits unit.media.
	w, body := unitShareReq(t, app, "POST", "/api/units/"+uidA+"/public-shares", map[string]any{
		"label":               "No attachments with comments",
		"include_attachments": false,
		"include_comments":    true,
		"scrub_sensitive":     true,
	}, nil)
	if w.Code != 200 {
		t.Fatalf("create no-attach share: %d %s", w.Code, w.Body.String())
	}
	tokNoAtt, _ := body["token"].(string)

	w, pub := unitShareReq(t, app, "GET", publicShareAPIPrefix+tokNoAtt, nil, nil)
	if w.Code != 200 {
		t.Fatalf("get no-attach share: %d %s", w.Code, w.Body.String())
	}
	uMap, _ := pub["unit"].(map[string]any)
	if _, hasMedia := uMap["media"]; hasMedia {
		t.Fatalf("include_attachments=false must omit unit.media: %s", w.Body.String())
	}
	comments, _ := uMap["comments"].([]any)
	if len(comments) != 1 {
		t.Fatalf("include_comments=true expected 1 comment, got %d: %s", len(comments), w.Body.String())
	}
	if strings.Contains(w.Body.String(), "/home/alice") || strings.Contains(w.Body.String(), "sk-ant-") {
		t.Fatalf("comment leaked un-scrubbed path/secret: %s", w.Body.String())
	}
	w, _ = unitShareReq(t, app, "GET", publicShareAPIPrefix+tokNoAtt+"/media/"+strconv.FormatInt(mediaA, 10), nil, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "ATTACHMENTS_DISABLED") {
		t.Fatalf("include_attachments=false media proxy expected 403 ATTACHMENTS_DISABLED, got %d %s", w.Code, w.Body.String())
	}

	// 2. Expired unit share returns 403 SHARE_EXPIRED on page, API, and media.
	past := time.Now().UTC().Add(-5 * time.Minute).Format(time.RFC3339)
	w, body = unitShareReq(t, app, "POST", "/api/units/"+uidA+"/public-shares", map[string]any{
		"label":      "Expired unit share",
		"expires_at": past,
	}, nil)
	if w.Code != 200 {
		t.Fatalf("create expired share: %d %s", w.Code, w.Body.String())
	}
	expTok, _ := body["token"].(string)
	for _, target := range []string{
		publicSharePagePrefix + expTok,
		publicShareAPIPrefix + expTok,
		publicShareAPIPrefix + expTok + "/media/" + strconv.FormatInt(mediaA, 10),
	} {
		w, _ = unitShareReq(t, app, "GET", target, nil, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expired share GET %s expected 403, got %d %s", target, w.Code, w.Body.String())
		}
	}

	// 2b. scrub_sensitive=false + expires_in_hours preserves content path while still enforcing strict whitelist.
	w, body = unitShareReq(t, app, "POST", "/api/units/"+uidA+"/public-shares", map[string]any{
		"label":            "Unscrubbed share",
		"scrub_sensitive":  false,
		"expires_in_hours": 12,
	}, nil)
	if w.Code != 200 {
		t.Fatalf("create unscrubbed share: %d %s", w.Code, w.Body.String())
	}
	unscrubTok, _ := body["token"].(string)
	w, pubUnscrub := unitShareReq(t, app, "GET", publicShareAPIPrefix+unscrubTok, nil, nil)
	if w.Code != 200 || pubUnscrub["scrub_sensitive"] != false || strOrEmpty(pubUnscrub["expires_at"]) == "" {
		t.Fatalf("unscrubbed share get failed: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "/data/private/weights.pt") {
		t.Fatalf("scrub_sensitive=false should preserve path in body: %s", w.Body.String())
	}
	if uU, _ := pubUnscrub["unit"].(map[string]any); uU != nil {
		if _, has := uU["source_ref"]; has {
			t.Fatalf("strict whitelist must still omit source_ref even when scrub_sensitive=false")
		}
	}

	// 3. Project share + unit share audit listing: project list has all, unit list has only unit shares.
	w, _ = unitShareReq(t, app, "POST", publicSharesManagePath, map[string]any{"label": "Project roadmap"}, nil)
	if w.Code != 200 {
		t.Fatalf("create project share: %d %s", w.Code, w.Body.String())
	}
	w, projList := unitShareReq(t, app, "GET", publicSharesManagePath, nil, nil)
	if w.Code != 200 {
		t.Fatalf("list project shares: %d %s", w.Code, w.Body.String())
	}
	w, unitList := unitShareReq(t, app, "GET", "/api/units/"+uidA+"/public-shares", nil, nil)
	if w.Code != 200 {
		t.Fatalf("list unit shares: %d %s", w.Code, w.Body.String())
	}
	pShares, _ := projList["shares"].([]any)
	uShares, _ := unitList["shares"].([]any)
	if len(pShares) != 4 || len(uShares) != 3 {
		t.Fatalf("expected 4 project-audit shares and 3 unit shares, got project=%d unit=%d", len(pShares), len(uShares))
	}

	// 4. Route capability & tunnel gate checks for unit share paths.
	for _, rp := range []string{
		"/api/units/" + uidA + "/public-shares",
		"/api/units/" + uidA + "/public-shares/psh_abc123/revoke",
	} {
		caps := routeCapabilities(rp)
		if len(caps) != 1 || caps[0] != org.CapManageProject {
			t.Fatalf("routeCapabilities(%s) = %v, want [%s]", rp, caps, org.CapManageProject)
		}
	}
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, publicShareAPIPrefix + "arks_demo1234/media/1", true},
		{http.MethodPost, publicShareAPIPrefix + "arks_demo1234", false},
		{http.MethodPost, publicShareAPIPrefix + "arks_demo1234/media/1", false},
		{http.MethodDelete, publicShareAPIPrefix + "arks_demo1234", false},
	} {
		req := httptest.NewRequest(tc.method, "https://example.com"+tc.path, nil)
		if got := app.tunnelAllowed(req); got != tc.want {
			t.Fatalf("tunnelAllowed(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}
