// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestXmindPatchRoutesAuthConflictAndDryRun(t *testing.T) {
	t.Parallel()
	app, teamID, _ := peopleApp(t)
	owner := asIn(app, "owner", teamID)
	row, ok, err := app.Org.ProjectRow(context.Background(), teamID)
	if err != nil || !ok {
		t.Fatalf("project row: %v %v", ok, err)
	}
	root := row.Str("path")
	idea := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "idea", "title": "XMind Patch", "body": "x"}, owner)
	if idea.code != 200 {
		t.Fatalf("create unit: %d %s", idea.code, idea.raw)
	}
	uid := idea.body["unit"].(map[string]any)["uid"].(string)

	orig := makeTestXmindZip(t, map[string][]byte{
		"content.json":       []byte(`[{"id":"s1","title":"Plan","rootTopic":{"id":"r1","title":"Root","children":{"attached":[{"id":"c1","title":"Child"}]}}}]`),
		"resources/keep.txt": []byte("keep-me"),
	})
	rel := "assets/files/editable.xmind"
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	att := gpuCall(t, app, "POST", "/api/media", map[string]any{"unit": uid, "url": rel, "kind": "file"}, owner)
	if att.code != 200 {
		t.Fatalf("attach: %d %s", att.code, att.raw)
	}
	id := strconv.FormatInt(int64(att.body["id"].(float64)), 10)

	got := gpuCall(t, app, "GET", "/api/media/"+id+"/xmind", nil, owner)
	if got.code != 200 {
		t.Fatalf("get xmind: %d %s", got.code, got.raw)
	}
	rev, _ := got.body["revision"].(string)
	if rev == "" {
		t.Fatalf("missing revision on GET xmind: %s", got.raw)
	}

	readTok, _, err := app.Org.CreateSessionToken(context.Background(), "owner", "s_20261229020304abcdef", "read", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	writeTok, _, err := app.Org.CreateSessionToken(context.Background(), "owner", "s_20261229020305abcdef", "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	patchPayload := map[string]any{
		"expected_sha256": rev,
		"ops":             []map[string]any{{"op": "rename_topic", "sheet_id": "s1", "topic_id": "c1", "title": "Renamed"}},
	}

	// Read-only agent token MUST be refused with 403.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/media/"+id+"/xmind/patch", patchPayload, map[string]string{
		"Authorization": "Bearer " + readTok, "X-ARK-Project": teamID,
	}); r.code != 403 {
		t.Fatalf("read token patch expected 403, got %d: %s", r.code, r.raw)
	}
	// Cookie-only on agent route MUST be refused with 401.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/media/"+id+"/xmind/patch", patchPayload, owner); r.code != 401 {
		t.Fatalf("cookie-only agent patch expected 401, got %d", r.code)
	}

	// Dry run leaves file untouched.
	dry := gpuCall(t, app, "POST", "/api/media/"+id+"/xmind/patch", map[string]any{
		"expected_sha256": rev,
		"dry_run":         true,
		"ops":             patchPayload["ops"],
	}, owner)
	if dry.code != 200 {
		t.Fatalf("dry run expected 200, got %d: %s", dry.code, dry.raw)
	}
	afterDry, _ := os.ReadFile(full)
	if !bytes.Equal(afterDry, orig) {
		t.Fatalf("dry run modified file on disk")
	}

	// Agent write token applies patch and advances revision.
	applied := gpuCall(t, app, "POST", "/api/agent/v1/media/"+id+"/xmind/patch", patchPayload, map[string]string{
		"Authorization": "Bearer " + writeTok, "X-ARK-Project": teamID,
	})
	if applied.code != 200 {
		t.Fatalf("agent patch expected 200, got %d: %s", applied.code, applied.raw)
	}
	newRev, _ := applied.body["revision"].(string)
	if newRev == "" || newRev == rev {
		t.Fatalf("expected updated revision, got %q vs %q", newRev, rev)
	}

	// Stale revision fails with 409 XMIND_CONFLICT.
	stale := gpuCall(t, app, "POST", "/api/media/"+id+"/xmind/patch", patchPayload, owner)
	if stale.code != 409 {
		t.Fatalf("stale patch expected 409, got %d: %s", stale.code, stale.raw)
	}

	// Concurrent HTTP patch requests sharing the same expected_sha256: exactly one 200, others 409.
	const racers = 4
	codes := make(chan int, racers)
	gate := make(chan struct{})
	for i := 0; i < racers; i++ {
		title := "Racer-" + strconv.Itoa(i)
		go func(ttl string) {
			<-gate
			resp := gpuCall(t, app, "POST", "/api/media/"+id+"/xmind/patch", map[string]any{
				"expected_sha256": newRev,
				"ops":             []map[string]any{{"op": "rename_topic", "sheet_id": "s1", "topic_id": "c1", "title": ttl}},
			}, owner)
			codes <- resp.code
		}(title)
	}
	close(gate)
	var ok200, conflict409 int
	for i := 0; i < racers; i++ {
		switch c := <-codes; c {
		case 200:
			ok200++
		case 409:
			conflict409++
		default:
			t.Fatalf("unexpected concurrent patch HTTP status: %d", c)
		}
	}
	if ok200 != 1 || conflict409 != racers-1 {
		t.Fatalf("expected 1x200 and %dx409, got 200=%d 409=%d", racers-1, ok200, conflict409)
	}

	// Confirm GoOnlyRoutes includes both POST patch routes.
	want := map[string]bool{
		`goonly:regex:^/api/media/(\d+)/xmind/patch$`:          false,
		`goonly:regex:^/api/agent/v1/media/(\d+)/xmind/patch$`: false,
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
