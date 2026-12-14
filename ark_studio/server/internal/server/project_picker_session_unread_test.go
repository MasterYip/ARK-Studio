// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: project picker unread badges count waiting and errored agent
// sessions alongside Needs-you review items and track seen state live
// (T-0637; project_reviews.go, session_notices.go, routes_desktop.go).

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
)

func TestProjectPickerSessionUnread(t *testing.T) {
	app, team := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, team, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })
	at := func(d time.Duration) string { return clock.Format(now.Add(d)) }
	in := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = team
		return h
	}

	root := filepath.Join(filepath.Dir(app.Root), "sessions")
	proj := map[string]any{"id": team, "name": "Team"}
	turnEnd := func(outcome, when, reason string) map[string]any {
		te := map[string]any{"at": when, "outcome": outcome, "reason": reason}
		if outcome == "waiting" {
			te["questions"] = []any{"Should we proceed with release?"}
		}
		return te
	}
	// Owner has 1 waiting, 1 error, 1 clean done session in the project; 0 review units.
	writeSession(t, root, "s_pickwait01", map[string]any{
		"title": "Release check", "actor": "owner", "project": proj,
		"status": "stopped", "exit_code": 0, "ended_at": at(-3 * time.Minute),
		"turn_end": turnEnd("waiting", at(-3*time.Minute), "Should we proceed with release?"),
	})
	writeSession(t, root, "s_pickerr001", map[string]any{
		"title": "Train run", "actor": "owner", "project": proj,
		"status": "errored", "ended_at": at(-2 * time.Minute), "error": "exit 1",
		"turn_end": turnEnd("error", at(-2*time.Minute), "API Error: 529 overloaded"),
	})
	writeSession(t, root, "s_pickdone01", map[string]any{
		"title": "Clean run", "actor": "owner", "project": proj,
		"status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute),
		"turn_end": turnEnd("done", at(-time.Minute), ""),
	})
	// Ana has her own waiting and errored sessions in the same project.
	writeSession(t, root, "s_anawait001", map[string]any{
		"title": "Ana wait", "actor": "ana", "project": proj,
		"status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute),
		"turn_end": turnEnd("waiting", at(-time.Minute), "Pick option A or B?"),
	})
	writeSession(t, root, "s_anaerr0001", map[string]any{
		"title": "Ana fail", "actor": "ana", "project": proj,
		"status": "errored", "ended_at": at(-time.Minute), "error": "boom",
		"turn_end": turnEnd("error", at(-time.Minute), "boom"),
	})

	mgr, err := sessions.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	expectBadge := func(label, user string, wantNew, wantTotal, wantWait, wantErr, wantUnread int) {
		t.Helper()
		p := listedAs(t, app, user)[team]
		if p == nil {
			t.Fatalf("%s: project %s missing for %s", label, team, user)
		}
		got := [5]any{p["review_new"], p["review_total"], p["session_waiting"], p["session_error"], p["session_unread"]}
		want := [5]any{float64(wantNew), float64(wantTotal), float64(wantWait), float64(wantErr), float64(wantUnread)}
		if got != want {
			t.Fatalf("%s (%s): got (new,total,wait,err,unread)=%v, want %v", label, user, got, want)
		}
	}

	// (a) Default done_unread=false: owner sees 1 waiting + 1 error = 2; clean done excluded;
	// (d) Ana's sessions do NOT leak into owner's badge (and vice versa).
	expectBadge("default owner", "owner", 2, 2, 1, 1, 2)
	expectBadge("default ana", "ana", 2, 2, 1, 1, 2)

	// (c) Enabling done_unread=true includes owner's unseen clean done session (review_new=3).
	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"prefs": map[string]any{"done_unread": true}}, in("owner")), "enable done_unread")
	expectBadge("done_unread=true owner", "owner", 3, 3, 1, 1, 3)
	// Turning done_unread back off drops clean done back out.
	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"prefs": map[string]any{"done_unread": false}}, in("owner")), "disable done_unread")
	expectBadge("done_unread=false restored", "owner", 2, 2, 1, 1, 2)

	// (e) Create a Needs-you review unit, mark it seen via POST /api/needs/seen,
	// and verify the response preserves the 2 unread waiting/errored sessions.
	uRes := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Needs check", "status": "review", "assignee": "owner",
	}, in("owner")), "create review unit")
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)
	expectBadge("with review unit + 2 sessions", "owner", 3, 3, 1, 1, 2)

	seenRes := mustOK(t, gpuCall(t, app, "POST", needsSeenPath, map[string]any{"opened": []any{"u:" + uid}}, in("owner")), "mark review unit seen")
	if seenRes.body["review_new"] != float64(2) || seenRes.body["review_total"] != float64(3) ||
		seenRes.body["session_waiting"] != float64(1) || seenRes.body["session_error"] != float64(1) ||
		seenRes.body["session_unread"] != float64(2) {
		t.Fatalf("POST /api/needs/seen did not preserve session unread counts: %s", seenRes.raw)
	}
	expectBadge("after marking review seen", "owner", 2, 3, 1, 1, 2)

	// Resolve the review unit so only sessions remain for step (b).
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uid, map[string]any{"status": "done"}, in("owner")), "close review unit")
	expectBadge("only sessions remain", "owner", 2, 2, 1, 1, 2)

	// (b) Mark one session seen -> decrements to 1; mark second seen -> drops to 0.
	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"seen": []any{"s_pickerr001"}}, in("owner")), "mark error session seen")
	expectBadge("after marking error seen", "owner", 1, 1, 1, 0, 1)

	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{"seen": []any{"s_pickwait01"}}, in("owner")), "mark waiting session seen")
	expectBadge("after marking both seen", "owner", 0, 0, 0, 0, 0)

	// Ana's counts remain untouched throughout.
	expectBadge("ana unaffected after owner marks seen", "ana", 2, 2, 1, 1, 2)
}
