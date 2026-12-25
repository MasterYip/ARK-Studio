// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessionnudge"
)

func createAuthProject(t *testing.T, app *App, owner, name string) string {
	t.Helper()
	r := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": name}, sessionCookie(app, owner)), "create project "+name)
	summary, _ := r.body["summary"].(map[string]any)
	pid, _ := summary["id"].(string)
	if pid == "" {
		t.Fatalf("create project %s missing id: %s", name, r.raw)
	}
	return pid
}

// T-0481 E2E: a session bound to project B (PredActorV2) that writes/submits
// deliverables in project A (ARK_Develop) is woken on send-back, comment,
// accept, decision, and review-group feedback in project A, with 0 duplicates
// across restarts and 0 false wakes of unrelated sessions or on unrelated units.
func TestCrossProjectReviewWakeAllHumanActionsAndZeroDecoyWakes(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	ctx := context.Background()
	projB := createAuthProject(t, app, "owner", "PredActorV2")

	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projA, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	if err := app.Org.SetProjectGrant(ctx, projB, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}

	sWorker := startAuthFakeSession(t, app, projB, "ana", "PredActor worker", false)
	sDecoyB := startAuthFakeSession(t, app, projB, "ana", "PredActor sibling", false)
	sDecoyA := startAuthFakeSession(t, app, projA, "owner", "ARK_Develop worker", false)

	// Session token for sWorker (standard $ARKT path) AND personal token + X-ARK-Session header.
	sessSecret, _, err := app.Org.CreateSessionToken(ctx, "ana", sWorker.ID, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	workerInA := map[string]string{
		"Authorization": "Bearer " + sessSecret,
		"X-ARK-Project": projA,
	}
	anaPersonal := issueTestToken(t, app, "ana")
	workerHeaderInA := map[string]string{
		"Authorization": "Bearer " + anaPersonal,
		"X-ARK-Project": projA,
		"X-ARK-Session": sWorker.ID,
	}
	ownerInA := asIn(app, "owner", projA)

	// Prime nudger so all sessions have baseline cursors on their home projects.
	n := &sessionnudge.Nudger{D: app.NudgeDeps()}
	n.Tick(ctx)

	// 1. sWorker creates an artifact in projA using its session token and submits to review.
	artRes := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":        "artifact",
		"title":       "Cross-project proposal",
		"body":        "## Proposal\nDetails here.",
		"status":      "review",
		"review_note": "Please review [Proposal](#proposal).",
	}, workerInA), "create cross-project artifact")
	artUID := artRes.body["unit"].(map[string]any)["uid"].(string)

	// Verify projA was automatically registered on sWorker (and NOT on decoys).
	foundExtra := false
	for _, ns := range app.NudgeDeps().Sessions() {
		if ns.ID == sWorker.ID {
			for _, ep := range ns.ExtraProjects {
				if ep == projA {
					foundExtra = true
				}
			}
		} else if len(ns.ExtraProjects) != 0 {
			t.Fatalf("decoy session %s unexpectedly has ExtraProjects=%v", ns.ID, ns.ExtraProjects)
		}
	}
	if !foundExtra {
		t.Fatalf("expected %s in sWorker ExtraProjects after cross-project write", projA)
	}

	// Action A: Human sends back artUID in projA -> wakes sWorker ONLY.
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+artUID+"/comments", map[string]any{
		"body": "Please tighten section 2",
		"kind": "sent_back",
	}, ownerInA), "send back artifact")
	tickRested(t, app, n, sWorker.ID)
	out := stdoutOf(t, app, sWorker.ID)
	for _, want := range []string{
		"X-ARK-Project: " + projA,
		"Please tighten section 2",
		artUID,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("send-back wake missing %q:\n%s", want, out)
		}
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("duplicate wake right after send-back: %v", got)
	}

	// Action B: Human posts a plain comment on artUID -> wakes sWorker ONLY.
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+artUID+"/comments", map[string]any{
		"body": "Also add latency numbers",
	}, ownerInA), "comment artifact")
	tickRested(t, app, n, sWorker.ID)
	if !strings.Contains(stdoutOf(t, app, sWorker.ID), "Also add latency numbers") {
		t.Fatalf("comment wake not delivered to sWorker")
	}

	// Action C: Human accepts artUID -> wakes sWorker ONLY.
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+artUID+"/comments", map[string]any{
		"body": "Looks solid, accepted",
		"kind": "accepted",
	}, ownerInA), "accept artifact")
	tickRested(t, app, n, sWorker.ID)
	if !strings.Contains(stdoutOf(t, app, sWorker.ID), "Looks solid, accepted") {
		t.Fatalf("accept wake not delivered to sWorker")
	}

	// Action D: sWorker creates an open decision in projA via personal token + X-ARK-Session
	// header (verifying cross-project X-ARK-Session attribution), and human decides it.
	decRes := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":   "decision",
		"title":  "Choose retention TTL",
		"body":   "## Options\n- 7 days\n- 24 hours",
		"status": "open",
	}, workerHeaderInA), "create cross-project decision")
	decUID := decRes.body["unit"].(map[string]any)["uid"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+decUID+"/comments", map[string]any{
		"body": "Go with 7 days",
		"kind": "decided",
	}, ownerInA), "decide unit")
	tickRested(t, app, n, sWorker.ID)
	if !strings.Contains(stdoutOf(t, app, sWorker.ID), "Go with 7 days") {
		t.Fatalf("decision wake not delivered to sWorker")
	}

	// Action E: Review group created by sWorker in projA -> human comment wakes sWorker ONLY.
	m1 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "RG member 1", "body": "## Check\nok",
	}, workerInA), "rg member 1").body["unit"].(map[string]any)["uid"].(string)
	m2 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "RG member 2", "body": "## Check\nok",
	}, workerInA), "rg member 2").body["unit"].(map[string]any)["uid"].(string)
	rgID := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title":       "Cross-project group",
		"summary":     "Two deliverables",
		"review_note": "Check [Check](#check).",
		"members":     []string{m1, m2},
	}, workerInA), "create cross-project rg").body["review"].(map[string]any)["id"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/comments", map[string]any{
		"body": "Please fix member 2",
	}, ownerInA), "comment cross-project rg")
	tickRested(t, app, n, sWorker.ID)
	if !strings.Contains(stdoutOf(t, app, sWorker.ID), "Please fix member 2") {
		t.Fatalf("review group wake not delivered to sWorker")
	}

	// Unrelated decoy unit in projA created by ana via web (never touched by sWorker):
	// even though ana has 0 home sessions in projA and sWorker watches projA,
	// cross-project polling enforces audience=="session" and MUST NOT fallback-wake sWorker
	// (nor wake owner's sDecoyA or ana's sDecoyB).
	anaInAWeb := asIn(app, "ana", projA)
	unrelUID := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Unrelated projA task",
	}, anaInAWeb), "create unrelated projA task").body["unit"].(map[string]any)["uid"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+unrelUID+"/comments", map[string]any{
		"body": "Internal note on unrelated unit",
	}, anaInAWeb), "comment unrelated projA task")
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("unrelated unit in projA woke %v (want none)", got)
	}

	// Restart nudger: zero duplicate wakes, and new event after restart delivers cleanly once.
	restarted := &sessionnudge.Nudger{D: app.NudgeDeps()}
	if got := restarted.Tick(ctx); len(got) != 0 {
		t.Fatalf("restarted nudger re-delivered old cross-project updates: %v", got)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+artUID+"/comments", map[string]any{
		"body": "Post-restart follow-up",
	}, ownerInA), "post-restart comment")
	tickRested(t, app, restarted, sWorker.ID)
	if !strings.Contains(stdoutOf(t, app, sWorker.ID), "Post-restart follow-up") {
		t.Fatalf("post-restart wake not delivered to sWorker")
	}
	if got := restarted.Tick(ctx); len(got) != 0 {
		t.Fatalf("post-restart duplicate wake: %v", got)
	}

	// Neither decoy session should have received ANY ARK UPDATE throughout the entire test.
	for _, decoy := range []string{sDecoyB.ID, sDecoyA.ID} {
		if strings.Contains(stdoutOf(t, app, decoy), "ARK UPDATE") {
			t.Fatalf("decoy session %s received unexpected ARK UPDATE:\n%s", decoy, stdoutOf(t, app, decoy))
		}
	}
}

// T-0481 E2E: cross-project wake respects real-time permission revocation,
// project archive state, 7-day retention TTL expiry, and manual session stop.
func TestCrossProjectWakeRespectsPermissionRevocationArchiveManualStopAndTTL(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	ctx := context.Background()
	projB := createAuthProject(t, app, "owner", "PredActorV2")

	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projA, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	if err := app.Org.SetProjectGrant(ctx, projB, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}

	sAna := startAuthFakeSession(t, app, projB, "ana", "Ana cross worker", false)
	sessSecret, _, err := app.Org.CreateSessionToken(ctx, "ana", sAna.ID, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	anaInA := map[string]string{
		"Authorization": "Bearer " + sessSecret,
		"X-ARK-Project": projA,
	}
	ownerInA := asIn(app, "owner", projA)

	n := &sessionnudge.Nudger{D: app.NudgeDeps()}
	n.Tick(ctx)

	uid := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":        "artifact",
		"title":       "Guarded deliverable",
		"body":        "## Body\nhello",
		"status":      "review",
		"review_note": "Check [Body](#body).",
	}, anaInA), "create guarded artifact").body["unit"].(map[string]any)["uid"].(string)

	// 1. Revoke ana's access to projA -> must NOT wake sAna.
	if _, err := app.Org.RevokeProject(ctx, "owner", projA, pyjson.NewObject("user", "ana")); err != nil {
		t.Fatal(err)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{
		"body": "Secret comment after revoke",
	}, ownerInA), "comment after revoke")
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("revoked user session was woken: %v", got)
	}

	// Restore read access for next checks and advance cursor past secret comment cleanly.
	if err := app.Org.SetProjectGrant(ctx, projA, anaID, "read", ownerID); err != nil {
		t.Fatal(err)
	}
	// 2. Archive projA -> must NOT wake sAna even though ana has read permission.
	mustOK(t, gpuCall(t, app, "POST", "/api/project/archive", nil, ownerInA), "archive projA")
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("archived project woke session: %v", got)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/project/unarchive", nil, ownerInA), "unarchive projA")

	// 3. No inactivity time-window cap (D-0759 / T-0894): even when touched_at
	// is 30+ days old, the cross-project watch entry stays active and still
	// wakes sAna when read permission is intact and projA is unarchived.
	oldEpoch, oldTop, err := app.NudgeDeps().Top(ctx, projA)
	if err != nil {
		t.Fatal(err)
	}
	staleAt := time.Now().UTC().Add(-35 * 24 * time.Hour).Format(time.RFC3339)
	app.Sessions.SetMeta(sAna, nudgeProjectsKey, pyjson.NewObject(
		projA, pyjson.NewObject("epoch", oldEpoch, "after", oldTop, "touched_at", staleAt),
	))
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{
		"body": "Follow-up after 35 days",
	}, ownerInA), "comment after 35 days")
	if got := n.Tick(ctx); len(got) != 1 || got[0] != sAna.ID {
		t.Fatalf("old cross-project watch (35d) failed to wake session: %v", got)
	}
	waitUntil(t, "sAna receives 35d cross-project comment", func() bool {
		return strings.Contains(stdoutOf(t, app, sAna.ID), "Follow-up after 35 days")
	})
	if m, _ := app.Sessions.MetaValue(sAna, nudgeProjectsKey).(*pyjson.Object); m == nil || !m.Has(projA) {
		t.Fatalf("cross-project watch %s was unexpectedly pruned", projA)
	}

	// 4. Manually stop sAna -> NudgeExcluded still keeps it silent.
	_, top, err := app.NudgeDeps().Top(ctx, projA)
	if err != nil {
		t.Fatal(err)
	}
	epoch, _, _ := app.NudgeDeps().Top(ctx, projA)
	app.registerNudgeProject(sAna.ID, projA, epoch, top)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/agent-sessions/"+sAna.ID, map[string]any{"closed": true}, asIn(app, "ana", projB)), "manual close sAna")
	waitUntil(t, "sAna closed", func() bool { return !app.Sessions.IsActive(sAna) })
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{
		"body": "After manual stop",
	}, ownerInA), "comment after manual stop")
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("manually stopped session was woken: %v", got)
	}
}

// T-0481 E2E: legacy cross-project deliverables created before this upgrade
// (so the author session has no nudge_projects entry yet) are automatically
// backfilled when a human sends back / comments on them, waking the author
// session on the very next tick with zero duplicates.
func TestCrossProjectLegacyDeliverableBackfillWithoutPriorRegistry(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	ctx := context.Background()
	projB := createAuthProject(t, app, "owner", "PredActorV2")

	sLegacy := startAuthFakeSession(t, app, projB, "owner", "Legacy F-0084 author", false)
	sessSecret, _, err := app.Org.CreateSessionToken(ctx, "owner", sLegacy.ID, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	legacyInA := map[string]string{
		"Authorization": "Bearer " + sessSecret,
		"X-ARK-Project": projA,
	}
	ownerInA := asIn(app, "owner", projA)

	// Create deliverable in projA, then wipe nudge_projects to simulate pre-upgrade state.
	uid := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":        "artifact",
		"title":       "Legacy F-0084 deliverable",
		"body":        "## Design\nPre-upgrade artifact.",
		"status":      "review",
		"review_note": "See [Design](#design).",
	}, legacyInA), "create legacy deliverable").body["unit"].(map[string]any)["uid"].(string)
	app.Sessions.SetMeta(sLegacy, nudgeProjectsKey, pyjson.NewObject())

	n := &sessionnudge.Nudger{D: app.NudgeDeps()}
	n.Tick(ctx) // prime home cursor while nudge_projects is empty

	// Human sends back the legacy deliverable -> backfill registers projA with after = eventID - 1.
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{
		"body": "Legacy send-back must wake PredActorV2 session",
		"kind": "sent_back",
	}, ownerInA), "send back legacy deliverable")

	tickRested(t, app, n, sLegacy.ID)
	out := stdoutOf(t, app, sLegacy.ID)
	if !strings.Contains(out, "Legacy send-back must wake PredActorV2 session") || !strings.Contains(out, "X-ARK-Project: "+projA) {
		t.Fatalf("legacy backfill wake missing expected content:\n%s", out)
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("legacy backfill delivered twice: %v", got)
	}
}
