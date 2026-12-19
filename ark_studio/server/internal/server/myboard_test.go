// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: GET /api/me/board (myboard.go).

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestMeBoardGroupsPerProject(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projectID, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	as := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = projectID
		return h
	}
	owner, ana := as("owner"), as("ana")
	create := func(who map[string]string, body map[string]any) string {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/units", body, who), "create")
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	dec := create(owner, map[string]any{"type": "decision", "title": "Pick the loss", "body": "## Options\n- focal\n- dice",
		"tags": []any{"branch:seg/loss"}})
	task := create(ana, map[string]any{"type": "task", "title": "Ablation", "body": "Done on the new split.", "tags": []any{"branch:seg/ablation"}})
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+task, map[string]any{"status": "review"}, ana), "review")
	root := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+task+"/comments", map[string]any{"body": "Which split?", "kind": "comment"}, owner),
		"comment").body["comment"].(map[string]any)["id"]
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+task+"/comments", map[string]any{"body": "The **v2** split.", "kind": "comment",
		"reply_to": root}, ana), "reply")

	inbox := func(who map[string]string, query string) map[string]any {
		return mustOK(t, gpuCall(t, app, "GET", "/api/me/board"+query, nil, who), "inbox"+query).body
	}
	body := inbox(owner, "?fresh=1")
	projects := body["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("projects: %v", body)
	}
	p := projects[0].(map[string]any)
	counts := p["counts"].(map[string]any)
	if p["id"] != projectID || counts["decision"] != float64(1) || counts["review"] != float64(1) || counts["reply"] != float64(1) {
		t.Fatalf("owner counts: %v", counts)
	}
	groups := p["groups"].(map[string]any)
	d := groups["decision"].([]any)[0].(map[string]any)
	if d["uid"] != dec || d["key"] != "u:"+dec || d["new"] != true || d["lines"].([]any)[0] != "seg/loss" || d["excerpt"] == "" {
		t.Fatalf("decision item: %v", d)
	}
	r := groups["review"].([]any)[0].(map[string]any)
	if r["uid"] != task || r["kind"] != "review" || r["lines"].([]any)[0] != "seg/ablation" {
		t.Fatalf("review item: %v", r)
	}
	rep := groups["reply"].([]any)[0].(map[string]any)
	if rep["author"] != "ana" || rep["body"] != "The **v2** split." {
		t.Fatalf("reply item: %v", rep)
	}
	if body["totals"].(map[string]any)["total"] != float64(3) {
		t.Fatalf("totals: %v", body["totals"])
	}
	// Opening the decision makes it seen; the board asks fresh after an action.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"opened": []any{"u:" + dec}}, owner), "opened")
	d = inbox(owner, "?fresh=1")["projects"].([]any)[0].(map[string]any)["groups"].(map[string]any)["decision"].([]any)[0].(map[string]any)
	if d["new"] != false {
		t.Fatalf("decision after opening: %v", d)
	}
	// Ana: her own review request is not new for her, no reply waits for her.
	ap := inbox(ana, "?fresh=1")["projects"].([]any)[0].(map[string]any)
	if ap["counts"].(map[string]any)["reply"] != float64(0) {
		t.Fatalf("ana counts: %v", ap["counts"])
	}
	// One project on request; an unknown one is refused.
	if got := inbox(owner, "?project="+projectID)["projects"].([]any); len(got) != 1 {
		t.Fatalf("one project: %v", got)
	}
	if r := gpuCall(t, app, "GET", "/api/me/board?project=prj_nothere", nil, owner); r.code != 404 {
		t.Fatalf("unknown project: %d %s", r.code, r.raw)
	}
	// Signed out: refused.
	if r := gpuCall(t, app, "GET", "/api/me/board", nil, nil); r.code != 401 {
		t.Fatalf("signed out: %d", r.code)
	}
}

func TestBoardDecisionsMarksOpenOnes(t *testing.T) {
	t.Parallel()
	cards := []store.NeedsCard{{Kind: "decision", Ref: "D-0002", Title: "Drop depth?"}, {Kind: "review", Ref: "T-0001"}}
	got := boardDecisions(cards, []string{"D-0002", "D-0009"})
	if len(got) != 2 {
		t.Fatalf("decisions: %v", got)
	}
	a, b := got[0].(*pyjson.Object), got[1].(*pyjson.Object)
	if a.Value("open") != true || a.Value("title") != "Drop depth?" || b.Value("open") != false {
		t.Fatalf("decisions: %v / %v", a, b)
	}
}

func TestExcerptTailKeepsTheEnd(t *testing.T) {
	t.Parallel()
	if got := excerptTail("  short answer \n", 20); got != "short answer" {
		t.Errorf("short: %q", got)
	}
	text := strings.Repeat("前文", 50) + "\n\nStill open: merge the folder?"
	got := excerptTail(text, 30)
	if !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "merge the folder?") || len([]rune(got)) > 31 {
		t.Errorf("tail: %q", got)
	}
}

func TestMyBoardCrossProjectPairedPhoneAccess(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	app.Bind("0.0.0.0", 8765)
	owner := sessionCookie(app, "owner")

	// Create a second project B that owner also has access to, plus a task in review there.
	rB := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "Project B"}, owner), "create B")
	projB := rB.body["summary"].(map[string]any)["id"].(string)
	ownerB := sessionCookie(app, "owner")
	ownerB["X-ARK-Project"] = projB
	uB := mustOK(t, gpuCall(t, app, "POST", "/api/units",
		map[string]any{"type": "task", "title": "Task in B", "status": "review"}, ownerB), "create task B").body["unit"].(map[string]any)["uid"].(string)

	// Pair a full-access phone pinned to Project A.
	ownerA := sessionCookie(app, "owner")
	ownerA["X-ARK-Project"] = projA
	pair := mustOK(t, gpuCall(t, app, "POST", "/api/mobile/pair",
		map[string]any{"permission": "full", "device_name": "Phone"}, ownerA), "pair")
	code := pair.body["code"].(string)
	claim := mustOK(t, gpuCall(t, app, "POST", "/api/mobile/pair/claim",
		map[string]any{"code": code, "device_name": "Phone"}, nil), "claim")
	token := claim.body["mobile_token"].(string)

	// Acting on Project B from My Board via X-ARK-Project must work without switching the phone's project.
	phoneOnB := map[string]string{"X-ARK-Mobile-Token": token, "X-ARK-Project": projB}
	mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, phoneOnB), "phone read B")
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uB+"/comments",
		map[string]any{"body": "Looks good from My Board", "kind": "accepted"}, phoneOnB), "phone comment B")
	patched := mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uB,
		map[string]any{"status": "done"}, phoneOnB), "phone accept B")
	if patched.body["unit"].(map[string]any)["status"] != "done" {
		t.Fatalf("expected done in B, got %v", patched.body)
	}

	// Unknown/unauthorized project via X-ARK-Project must still be refused (not fall back to A).
	phoneOnBad := map[string]string{"X-ARK-Mobile-Token": token, "X-ARK-Project": "prj_nope"}
	if bad := gpuCall(t, app, "GET", "/api/project", nil, phoneOnBad); bad.code != 404 && bad.code != 409 {
		t.Fatalf("unknown X-ARK-Project should be refused (404/409), got %d %s", bad.code, bad.raw)
	}

	// A read-only paired phone must still be refused writes on Project B.
	roPair := mustOK(t, gpuCall(t, app, "POST", "/api/mobile/pair",
		map[string]any{"permission": "read_only", "device_name": "RO Phone"}, ownerA), "ro pair")
	roCode := roPair.body["code"].(string)
	roClaim := mustOK(t, gpuCall(t, app, "POST", "/api/mobile/pair/claim",
		map[string]any{"code": roCode, "device_name": "RO Phone"}, nil), "ro claim")
	roOnB := map[string]string{"X-ARK-Mobile-Token": roClaim.body["mobile_token"].(string), "X-ARK-Project": projB}
	mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, roOnB), "ro phone read B")
	if wr := gpuCall(t, app, "PATCH", "/api/units/"+uB, map[string]any{"status": "active"}, roOnB); wr.code != 403 {
		t.Fatalf("read-only phone write on B should 403, got %d %s", wr.code, wr.raw)
	}
}

func TestMeBoardAndProjectIncludeFullMediaAndCommentCounts(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = projectID

	created := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type":   "artifact",
		"title":  "Android preview APK bundle",
		"body":   "5 APKs attached",
		"status": "review",
	}, owner), "create unit")
	uid := created.body["unit"].(map[string]any)["uid"].(string)

	for _, name := range []string{"app-37.apk", "app-38.apk", "app-39.apk"} {
		mustOK(t, gpuCall(t, app, "POST", "/api/media", map[string]any{
			"unit": uid,
			"url":  "assets/files/" + name,
			"kind": "file",
		}, owner), "attach "+name)
	}
	cmt := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{
		"body": "Tested on device",
		"kind": "comment",
	}, owner), "comment")
	cid := int64(cmt.body["comment"].(map[string]any)["id"].(float64))
	mustOK(t, gpuCall(t, app, "POST", fmt.Sprintf("/api/units/%s/comments/%d/resolve", uid, cid), map[string]any{"resolved": true}, owner), "resolve comment")

	// /api/project needs_you reports full media_count (3 APKs) even when own_media (visual previews) is 0, plus total comments (1) while comments_open is 0.
	proj := mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, owner), "project").body
	needs, _ := proj["needs_you"].([]any)
	var found map[string]any
	for _, raw := range needs {
		if m, ok := raw.(map[string]any); ok && m["uid"] == uid {
			found = m
			break
		}
	}
	if found == nil {
		t.Fatalf("unit %s missing from /api/project needs_you", uid)
	}
	if found["media_count"] != float64(3) || found["own_media"] != float64(0) {
		t.Fatalf("expected media_count=3 own_media=0, got media_count=%v own_media=%v", found["media_count"], found["own_media"])
	}
	if found["comments"] != float64(1) || found["comments_open"] != float64(0) {
		t.Fatalf("expected comments=1 comments_open=0, got comments=%v comments_open=%v", found["comments"], found["comments_open"])
	}

	// /api/me/board also carries media_count=3 and comments=1 directly on the card.
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "me/board").body
	projects, _ := board["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("expected 1 project on board, got %d", len(projects))
	}
	reviews := projects[0].(map[string]any)["groups"].(map[string]any)["review"].([]any)
	var card map[string]any
	for _, raw := range reviews {
		if m, ok := raw.(map[string]any); ok && m["uid"] == uid {
			card = m
			break
		}
	}
	if card == nil {
		t.Fatalf("unit %s missing from /api/me/board review group", uid)
	}
	if card["media_count"] != float64(3) || card["comments"] != float64(1) {
		t.Fatalf("expected board card media_count=3 comments=1, got media_count=%v comments=%v", card["media_count"], card["comments"])
	}
}
