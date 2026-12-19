// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"
	"testing"
	"time"
)

// Read state per item: {ids} marks only those read, "unseen" marks one
// unread again; another account cannot touch it.
func TestInboxReadState(t *testing.T) {
	t.Parallel()
	app, _ := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	secret, _ := newInboxToken(t, app, "owner", nil)
	a := pushItem(t, app, secret, map[string]any{"title": "first"}).body["id"].(string)
	b := pushItem(t, app, secret, map[string]any{"title": "second"}).body["id"].(string)
	counts := func() (float64, float64) {
		r := gpuCall(t, app, "GET", "/api/inbox/count", nil, owner)
		return r.body["open"].(float64), r.body["unseen"].(float64)
	}
	if open, unseen := counts(); open != 2 || unseen != 2 {
		t.Fatalf("start: open %v unseen %v", open, unseen)
	}
	if r := gpuCall(t, app, "POST", "/api/inbox/seen", map[string]any{"ids": []any{a, "../x"}}, owner); r.code != 200 {
		t.Fatalf("seen ids: %d %s", r.code, r.raw)
	}
	if open, unseen := counts(); open != 2 || unseen != 1 {
		t.Fatalf("after reading one: open %v unseen %v", open, unseen)
	}
	r := gpuCall(t, app, "GET", "/api/inbox", nil, owner)
	seen := map[string]bool{}
	for _, it := range r.body["items"].([]any) {
		o := it.(map[string]any)
		seen[o["id"].(string)] = o["seen"].(bool)
	}
	if !seen[a] || seen[b] {
		t.Fatalf("seen flags: %v", seen)
	}
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+a+"/unseen", map[string]any{}, sessionCookie(app, "ana")); r.code != 404 {
		t.Fatalf("ana marked owner's item unread: %d", r.code)
	}
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+a+"/unseen", map[string]any{}, owner); r.code != 200 || r.body["item"].(map[string]any)["seen"] != false {
		t.Fatalf("mark unread: %d %s", r.code, r.raw)
	}
	if _, unseen := counts(); unseen != 2 {
		t.Fatalf("after mark unread: unseen %v", unseen)
	}
	// Without ids: every item (the older client).
	gpuCall(t, app, "POST", "/api/inbox/seen", map[string]any{}, owner)
	if open, unseen := counts(); open != 2 || unseen != 0 {
		t.Fatalf("after reading all: open %v unseen %v", open, unseen)
	}
}

// ?inbox=1 adds an "inbox" frame at the start and on every Inbox change.
func TestInboxEventStream(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Inbox events", "")
	frames := 0
	events := readEvents(t, app, "/api/events?inbox=1", 12*time.Second, func() {
		time.Sleep(300 * time.Millisecond)
		if r := gpuCall(t, app, "POST", "/api/inbox", map[string]any{"title": "pushed while open"}, nil); r.code != 200 {
			t.Errorf("add: %d %s", r.code, r.raw)
		}
	}, func(name, _ string) bool {
		if name == "inbox" {
			frames++
		}
		return frames >= 2
	})
	n := 0
	for _, e := range events {
		if strings.HasPrefix(e, "inbox ") {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("inbox frames: %v", events)
	}
}
