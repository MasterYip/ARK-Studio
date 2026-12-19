// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// An HTML attachment previews in full by URL: a project file with its
// folder (relative assets), an upload alone (never its neighbours).
func TestMediaHTMLPreviewToken(t *testing.T) {
	t.Parallel()
	app, teamID, _ := peopleApp(t)
	owner := asIn(app, "owner", teamID)
	row, ok, err := app.Org.ProjectRow(context.Background(), teamID)
	if err != nil || !ok {
		t.Fatalf("project row: %v %v", ok, err)
	}
	root := row.Str("path")
	big := strings.Repeat("x", 3<<20) // larger than the 1 MiB text limit
	for rel, text := range map[string]string{
		"deck/index.html":            `<img src="img/a.svg"><!--` + big + `-->END`,
		"deck/img/a.svg":             "<svg/>",
		"assets/files/u1-deck.html":  "<p>upload</p>",
		"assets/files/u2-other.html": "<p>someone else's upload</p>",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idea := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "idea", "title": "Deck", "body": "x"}, owner)
	if idea.code != 200 {
		t.Fatalf("create: %d %s", idea.code, idea.raw)
	}
	uid := idea.body["unit"].(map[string]any)["uid"].(string)
	attach := func(url string) string {
		r := gpuCall(t, app, "POST", "/api/media", map[string]any{"unit": uid, "url": url, "kind": "document"}, owner)
		if r.code != 200 {
			t.Fatalf("attach %s: %d %s", url, r.code, r.raw)
		}
		id, _ := r.body["id"].(float64)
		if id == 0 {
			t.Fatalf("no media id for %s: %s", url, r.raw)
		}
		return strconv.FormatInt(int64(id), 10)
	}
	mint := func(id string) (string, string) {
		r := gpuCall(t, app, "GET", "/api/media/"+id+"/preview-token", nil, owner)
		token, _ := r.body["token"].(string)
		url, _ := r.body["url"].(string)
		if r.code != 200 || token == "" {
			t.Fatalf("mint %s: %d %s", id, r.code, r.raw)
		}
		return token, url
	}

	// A project file: the whole page (past 1 MiB) and the files next to it.
	token, url := mint(attach("deck/index.html"))
	if url != "/api/workspace/preview/"+token+"/index.html" {
		t.Fatalf("url %s", url)
	}
	page := previewGet(app, url, nil)
	if page.Code != 200 || !strings.HasSuffix(page.Body.String(), "END") || !strings.HasPrefix(page.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(page.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatalf("page: %d %q %d bytes", page.Code, page.Header().Get("Content-Type"), page.Body.Len())
	}
	if r := previewGet(app, "/api/workspace/preview/"+token+"/img/a.svg", nil); r.Code != 200 {
		t.Fatalf("relative asset: %d", r.Code)
	}

	// An upload: only its own file.
	token, url = mint(attach("assets/files/u1-deck.html"))
	if url != "/api/workspace/preview/"+token+"/u1-deck.html" {
		t.Fatalf("upload url %s", url)
	}
	if r := previewGet(app, url, nil); r.Code != 200 || !strings.Contains(r.Body.String(), "upload") {
		t.Fatalf("upload page: %d %s", r.Code, r.Body.String())
	}
	for _, other := range []string{"u2-other.html", "../files/u2-other.html", "%2e%2e/u2-other.html"} {
		if r := previewGet(app, "/api/workspace/preview/"+token+"/"+other, nil); r.Code == 200 {
			t.Fatalf("upload token read %s", other)
		}
	}

	// Only HTML, only with read access.
	if r := gpuCall(t, app, "GET", "/api/media/"+attach("deck/img/a.svg")+"/preview-token", nil, owner); r.code != 400 {
		t.Fatalf("non-HTML: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/media/1/preview-token", nil, map[string]string{"X-ARK-Project": teamID}); r.code != 401 {
		t.Fatalf("no session: %d %s", r.code, r.raw)
	}
	found := false
	for _, r := range GoOnlyRoutes {
		found = found || r.ID == `goonly:regex:^/api/media/(\d+)/preview-token$`
	}
	if !found {
		t.Fatal("preview-token route is Go only")
	}
}
