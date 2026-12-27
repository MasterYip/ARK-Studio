// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/sessionnudge"
	"arkstudio/go/internal/sessions"
)

// T-1040 regression 1: A session-scoped token without X-ARK-Project must
// default to the session's own home project instead of drifting to
// users.last_project_id, while explicit X-ARK-Project stays authoritative and
// non-session PATs retain the legacy last_project_id fallback.
func TestSessionTokenDefaultsToHomeProjectNotLastProject(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	ctx := context.Background()
	projB := createAuthProject(t, app, "owner", "ConvexSpeedrun")

	ownerID, err := app.Org.UserIDFor(ctx, "owner")
	if err != nil || ownerID == "" {
		t.Fatalf("owner id: %v %q", err, ownerID)
	}
	// Simulate the human switching the UI to projA (ARK_Develop).
	if err := app.Org.SetLastProject(ctx, ownerID, projA); err != nil {
		t.Fatal(err)
	}

	sWorker := startAuthFakeSession(t, app, projB, "owner", "Convex worker", false)
	sessSecret, _, err := app.Org.CreateSessionToken(ctx, "owner", sWorker.ID, "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	patSecret := issueTestToken(t, app, "owner")

	// 1. Session token WITHOUT X-ARK-Project resolves to projB (session home), NOT projA.
	rHome := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/context", nil, map[string]string{
		"Authorization": "Bearer " + sessSecret,
	}), "session token context without X-ARK-Project")
	homeProj, _ := rHome.body["project"].(map[string]any)
	if got := homeProj["id"]; got != projB {
		t.Fatalf("session token without X-ARK-Project drifted to %v, want home project %s", got, projB)
	}

	// 2. Session token WITH explicit X-ARK-Project still honors projA.
	rExplicit := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/context", nil, map[string]string{
		"Authorization": "Bearer " + sessSecret,
		"X-ARK-Project": projA,
	}), "session token context with explicit X-ARK-Project")
	expProj, _ := rExplicit.body["project"].(map[string]any)
	if got := expProj["id"]; got != projA {
		t.Fatalf("session token with explicit X-ARK-Project=%s got %v", projA, got)
	}

	// 3. Non-session PAT without X-ARK-Project still falls back to users.last_project_id (projA).
	rPat := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/context", nil, map[string]string{
		"Authorization": "Bearer " + patSecret,
	}), "PAT context without X-ARK-Project")
	patProj, _ := rPat.body["project"].(map[string]any)
	if got := patProj["id"]; got != projA {
		t.Fatalf("PAT without X-ARK-Project got %v, want last_project_id %s", got, projA)
	}
}

// T-1040 regression 2: Cross-project gpu.job.done and gpu.job.event (external_watch
// "started") written to projA automatically register projA on wake.Session's
// nudge_projects and wake that session even with MultiSession active in both
// projects, with zero duplicates and zero decoy wakes.
func TestCrossProjectGPUJobDoneAndEventWakeOwningSession(t *testing.T) {
	t.Parallel()
	app, projA := authDesktopApp(t)
	ctx := context.Background()
	projB := createAuthProject(t, app, "owner", "ConvexSpeedrun")

	sWorker := startAuthFakeSession(t, app, projB, "owner", "Convex worker", false)
	sDecoyB := startAuthFakeSession(t, app, projB, "owner", "Convex decoy", false)
	sDecoyA1 := startAuthFakeSession(t, app, projA, "owner", "ARK decoy 1", false)
	sDecoyA2 := startAuthFakeSession(t, app, projA, "owner", "ARK decoy 2", false)

	n := &sessionnudge.Nudger{D: app.NudgeDeps()}
	n.Tick(ctx) // seed home cursors; nudge_projects starts empty

	if m, _ := app.Sessions.MetaValue(sWorker, nudgeProjectsKey).(*pyjson.Object); m != nil && m.Has(projA) {
		t.Fatalf("expected projA not registered before GPU event")
	}

	wake := gpu.Wake{Session: sWorker.ID, Token: "tok_cross_1"}

	// 1. Cross-project non-terminal external_watch "started" event.
	extJob := pyjson.NewObject(
		"id", "gpu_ext_nb1",
		"name", "optx-v28-nb-dz32c13",
		"project", projA,
		"server", "",
		"provider", "inspire",
		"execution_mode", "external_watch",
		"external_id", "optx-v28-nb-dz32c13",
		"status", "running",
		"owner", "owner",
	)
	if err := app.gpuJobEvent(extJob, wake, gpu.JobEvent{
		Event: "started", Rule: "started", PrevStatus: "queued", Status: "running",
		ExternalState: "RUNNING", StatusDetail: "notebook entered RUNNING", ElapsedS: 13200,
	}); err != nil {
		t.Fatalf("gpuJobEvent: %v", err)
	}
	tickRested(t, app, n, sWorker.ID)
	out1 := stdoutOf(t, app, sWorker.ID)
	for _, want := range []string{"cross-project ARK project", projA, "gpu_ext_nb1", "optx-v28-nb-dz32c13", "started"} {
		if !strings.Contains(out1, want) {
			t.Fatalf("cross-project started wake missing %q:\n%s", want, out1)
		}
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("duplicate wake after queue_job_event: %v", got)
	}

	// 2. Cross-project terminal gpu.job.done event.
	doneJob := pyjson.NewObject(
		"id", "gpu_r39_cross",
		"name", "optx-v284-ar-r39",
		"project", projA,
		"server", "qz-h200-4x",
		"execution_mode", "managed",
		"status", "completed",
		"exit_code", int64(0),
		"owner", "owner",
		"created_at", "2026-12-26T23:53:53+00:00",
		"started_at", "2026-12-26T23:55:35+00:00",
		"ended_at", "2026-12-27T00:05:35+00:00",
	)
	if err := app.gpuJobFinished(doneJob, wake); err != nil {
		t.Fatalf("gpuJobFinished: %v", err)
	}
	tickRested(t, app, n, sWorker.ID)
	out2 := stdoutOf(t, app, sWorker.ID)
	for _, want := range []string{"gpu_r39_cross", "optx-v284-ar-r39", "completed"} {
		if !strings.Contains(out2, want) {
			t.Fatalf("cross-project gpu_job_done wake missing %q:\n%s", want, out2)
		}
	}
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("duplicate wake after gpu_job_done: %v", got)
	}

	// Zero decoy wakes across all sibling sessions.
	for _, decoy := range []*sessions.Session{sDecoyB, sDecoyA1, sDecoyA2} {
		if out := stdoutOf(t, app, decoy.ID); strings.Contains(out, "gpu_ext_nb1") || strings.Contains(out, "gpu_r39_cross") {
			t.Fatalf("decoy session %s received cross-project GPU wake:\n%s", decoy.ID, out)
		}
	}
}
