// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

func startManagedSessionForCheckout(t *testing.T, app *App, title string) (*sessions.Session, map[string]string) {
	t.Helper()
	sMap := startEcho(t, app, nil, map[string]any{"title": title, "access": "full_access"})
	id := sMap["id"].(string)
	sess, err := app.Sessions.Get(id)
	if err != nil {
		t.Fatalf("Sessions.Get(%s): %v", id, err)
	}
	secret, _, err := app.sessionAgentToken("local", id, "full_access")
	if err != nil || secret == "" {
		t.Fatalf("sessionAgentToken(%s): %v", id, err)
	}
	return sess, map[string]string{
		"Authorization": "Bearer " + secret,
		"X-ARK-Session": id,
	}
}

func createCheckoutTestUnit(t *testing.T, app *App, typ, title, status string) string {
	t.Helper()
	w := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": typ, "title": title, "status": status}, nil)
	if w.code != 200 {
		t.Fatalf("create %s %q: %d %s", typ, title, w.code, w.raw)
	}
	return w.body["unit"].(map[string]any)["uid"].(string)
}

func issueCheckoutAgentToken(t *testing.T, app *App, label, scope string) string {
	t.Helper()
	tokObj, err := app.Org.CreateAgentToken(context.Background(), "local", pyjson.NewObject("label", label, "scope", scope))
	if err != nil {
		t.Fatalf("CreateAgentToken: %v", err)
	}
	return pyjson.Str(tokObj.Value("token"))
}

func unitHasCheckout(t *testing.T, app *App, uid string) (string, bool) {
	t.Helper()
	r := gpuCall(t, app, "GET", "/api/units/"+uid, nil, nil)
	if r.code != 200 {
		t.Fatalf("GET /api/units/%s: %d %s", uid, r.code, r.raw)
	}
	co, ok := r.body["unit"].(map[string]any)["checkout"].(map[string]any)
	if !ok || co == nil {
		return "", false
	}
	sid, _ := co["session_id"].(string)
	return sid, sid != ""
}

// TestCheckoutForgotToUnlockAutoReleaseLifecycle verifies that forgetting to
// call /release after moving a task to done, review, blocked, or archiving it
// NEVER leaves a lingering lock blocking subsequent agents.
func TestCheckoutForgotToUnlockAutoReleaseLifecycle(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	tok := issueCheckoutAgentToken(t, app, "corner-lifecycle", "write")
	hdrA := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": "ext_agent_a"}
	hdrB := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": "ext_agent_b"}

	// 1. status -> done without calling /release
	tDone := createCheckoutTestUnit(t, app, "task", "Finish without release", "active")
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tDone+"/checkout", map[string]any{}, hdrA); r.code != 200 {
		t.Fatalf("checkout tDone: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tDone, map[string]any{"status": "done"}, hdrA); r.code != 200 {
		t.Fatalf("mark tDone done: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, tDone); ok {
		t.Fatalf("expected tDone lock auto-released on status=done, still held by %s", sid)
	}

	// 2. status -> review without calling /release
	tRev := createCheckoutTestUnit(t, app, "task", "Review without release", "active")
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tRev+"/checkout", map[string]any{}, hdrA); r.code != 200 {
		t.Fatalf("checkout tRev: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tRev, map[string]any{
		"status":      "review",
		"body":        "## Summary {#summary}\nDone.",
		"review_note": "Please verify the completed summary in [Summary](#summary) before acceptance.",
	}, hdrA); r.code != 200 {
		t.Fatalf("mark tRev review: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, tRev); ok {
		t.Fatalf("expected tRev lock auto-released on status=review, still held by %s", sid)
	}

	// 3. status -> blocked without calling /release, then Agent B takes over immediately
	tBlk := createCheckoutTestUnit(t, app, "task", "Blocked without release", "active")
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tBlk+"/checkout", map[string]any{}, hdrA); r.code != 200 {
		t.Fatalf("checkout tBlk: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tBlk, map[string]any{"status": "blocked"}, hdrA); r.code != 200 {
		t.Fatalf("mark tBlk blocked: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tBlk+"/checkout", map[string]any{}, hdrB); r.code != 200 {
		t.Fatalf("expected Agent B to checkout blocked unit after auto-release, got %d %s", r.code, r.raw)
	}

	// 4. Archive clears lock, archived unit refuses checkout, restore has no zombie lock
	tArch := createCheckoutTestUnit(t, app, "task", "Archive while locked", "active")
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tArch+"/checkout", map[string]any{}, hdrA); r.code != 200 {
		t.Fatalf("checkout tArch: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+tArch+"/archive", map[string]any{}, nil); r.code != 200 {
		t.Fatalf("archive tArch: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tArch+"/checkout", map[string]any{}, hdrB); r.code == 200 {
		t.Fatalf("expected archived unit checkout to be rejected, got 200: %s", r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+tArch+"/restore", map[string]any{}, nil); r.code != 200 {
		t.Fatalf("restore tArch: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, tArch); ok {
		t.Fatalf("expected restored unit to have no zombie lock, still held by %s", sid)
	}
}

// TestCheckoutForgotToUnlockReviewGroupPresenceAndPeerHandoff verifies automatic
// lock release across P6 review group submission, human review decisions, C9
// presence=done announcements, and peer session handoffs.
func TestCheckoutForgotToUnlockReviewGroupPresenceAndPeerHandoff(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	tok := issueCheckoutAgentToken(t, app, "corner-collab", "write")
	hdrA := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": "ext_agent_a"}
	hdrB := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": "ext_agent_b"}

	// 1. P6 review group submission (members stay active) releases submitter's locks only
	t1 := createCheckoutTestUnit(t, app, "task", "RG member task", "active")
	f1 := createCheckoutTestUnit(t, app, "artifact", "RG member artifact", "active")
	tOther := createCheckoutTestUnit(t, app, "task", "Unrelated task locked by B", "active")
	gpuCall(t, app, "PUT", "/api/units/"+f1, map[string]any{"body": "## Evidence {#evidence}\nVerified."}, nil)

	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+t1+"/checkout", map[string]any{}, hdrA); r.code != 200 {
		t.Fatalf("checkout t1: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+f1+"/checkout", map[string]any{}, hdrA); r.code != 200 {
		t.Fatalf("checkout f1: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tOther+"/checkout", map[string]any{}, hdrB); r.code != 200 {
		t.Fatalf("checkout tOther: %d %s", r.code, r.raw)
	}
	rgRes := gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title":       "Wave 1 corner test group",
		"review_kind": "acceptance",
		"review_note": "Submitted multi-unit review group with evidence in [Evidence](" + f1 + "#evidence) for verification.",
		"members":     []string{t1, f1},
	}, hdrA)
	if rgRes.code != 200 {
		t.Fatalf("submit review group: %d %s", rgRes.code, rgRes.raw)
	}
	if sid, ok := unitHasCheckout(t, app, t1); ok {
		t.Fatalf("expected t1 auto-released on review group submit, still held by %s", sid)
	}
	if sid, ok := unitHasCheckout(t, app, f1); ok {
		t.Fatalf("expected f1 auto-released on review group submit, still held by %s", sid)
	}
	if sid, ok := unitHasCheckout(t, app, tOther); !ok || sid != "ext_agent_b" {
		t.Fatalf("expected B's unrelated lock preserved, got %q (%v)", sid, ok)
	}

	// 2. Human deciding a review group clears member locks
	rgID := rgRes.body["review"].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+t1+"/checkout", map[string]any{}, hdrB); r.code != 200 {
		t.Fatalf("B checkout t1: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/decide", map[string]any{"action": "send_back", "note": "fix"}, nil); r.code != 200 {
		t.Fatalf("decide RG: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, t1); ok {
		t.Fatalf("expected t1 lock cleared on human review decision, still held by %s", sid)
	}

	// 3. C9 presence state="done" releases caller's lease on that unit (or all units when omitted)
	p1 := createCheckoutTestUnit(t, app, "task", "Presence unit 1", "active")
	p2 := createCheckoutTestUnit(t, app, "task", "Presence unit 2", "active")
	gpuCall(t, app, "POST", "/api/agent/v1/units/"+p1+"/checkout", map[string]any{}, hdrA)
	gpuCall(t, app, "POST", "/api/agent/v1/units/"+p2+"/checkout", map[string]any{}, hdrA)

	if r := gpuCall(t, app, "POST", "/api/agent/v1/presence", map[string]any{"unit": p1, "state": "done"}, hdrA); r.code != 200 {
		t.Fatalf("presence done p1: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, p1); ok {
		t.Fatalf("expected p1 auto-released on presence=done, still held by %s", sid)
	}
	if sid, ok := unitHasCheckout(t, app, p2); !ok || sid != "ext_agent_a" {
		t.Fatalf("expected p2 still held by ext_agent_a, got %q (%v)", sid, ok)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/presence", map[string]any{"state": "done"}, hdrA); r.code != 200 {
		t.Fatalf("presence done all: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, p2); ok {
		t.Fatalf("expected p2 auto-released on session-wide presence=done, still held by %s", sid)
	}
	if sid, ok := unitHasCheckout(t, app, tOther); !ok || sid != "ext_agent_b" {
		t.Fatalf("expected B's lock unaffected by A's presence=done, got %q (%v)", sid, ok)
	}

	// 4. Peer handoff (kind="handoff") releases sender's lease so receiver can checkout immediately
	sA, hdrSA := startManagedSessionForCheckout(t, app, "handoff-a")
	sB, hdrSB := startManagedSessionForCheckout(t, app, "handoff-b")

	tHand := createCheckoutTestUnit(t, app, "task", "Peer handoff target", "active")
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tHand+"/checkout", map[string]any{}, hdrSA); r.code != 200 {
		t.Fatalf("sA checkout tHand: %d %s", r.code, r.raw)
	}
	// FYI message must NOT drop sA's lock
	if r := gpuCall(t, app, "POST", "/api/agent/v1/sessions/"+sB.ID+"/message", map[string]any{
		"kind": "fyi", "unit": tHand, "delivery_mode": "note", "body": "FYI progress update",
	}, hdrSA); r.code != 200 {
		t.Fatalf("peer fyi: %d %s", r.code, r.raw)
	}
	if sid, ok := unitHasCheckout(t, app, tHand); !ok || sid != sA.ID {
		t.Fatalf("expected FYI to keep sA lock, got %q (%v)", sid, ok)
	}
	// Handoff message MUST release sA's lock so sB immediately acquires tHand
	handRes := gpuCall(t, app, "POST", "/api/agent/v1/sessions/"+sB.ID+"/message", map[string]any{
		"kind": "handoff", "unit": tHand, "delivery_mode": "note", "body": "Handing off tHand to you",
	}, hdrSA)
	if handRes.code != 200 || handRes.body["checkout_released"] != true {
		t.Fatalf("peer handoff expected checkout_released=true: %d %s", handRes.code, handRes.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tHand+"/checkout", map[string]any{}, hdrSB); r.code != 200 {
		t.Fatalf("expected sB immediate checkout after handoff, got %d %s", r.code, r.raw)
	}
}

// TestCheckoutManagedSessionExitTurnDoneErrorAndWaiting verifies that managed
// sessions never leave forgotten locks after turn completion, error, process
// exit, close, or delete, while preserving locks when actively waiting on human input.
func TestCheckoutManagedSessionExitTurnDoneErrorAndWaiting(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	sA, hdrSA := startManagedSessionForCheckout(t, app, "life-a")
	extTok := issueCheckoutAgentToken(t, app, "life-b", "write")
	hdrB := map[string]string{"Authorization": "Bearer " + extTok, "X-ARK-Agent-Session": "ext_b"}

	u1 := createCheckoutTestUnit(t, app, "task", "Session lifecycle 1", "active")
	u2 := createCheckoutTestUnit(t, app, "task", "Session lifecycle 2", "active")

	// 1. EventTurnEnded with outcome="waiting" preserves lock while session is active
	gpuCall(t, app, "POST", "/api/agent/v1/units/"+u1+"/checkout", map[string]any{}, hdrSA)
	app.Sessions.SetMeta(sA, "turn_end", pyjson.NewObject("outcome", "waiting", "reason", "Awaiting decision"))
	app.onSessionChange(sA, sessions.EventTurnEnded)
	if sid, ok := unitHasCheckout(t, app, u1); !ok || sid != sA.ID {
		t.Fatalf("expected waiting turn to preserve lock, got %q (%v)", sid, ok)
	}

	// 2. EventTurnEnded with outcome="done" auto-releases ALL leases held by sA
	gpuCall(t, app, "POST", "/api/agent/v1/units/"+u2+"/checkout", map[string]any{}, hdrSA)
	app.Sessions.SetMeta(sA, "turn_end", pyjson.NewObject("outcome", "done"))
	app.onSessionChange(sA, sessions.EventTurnEnded)
	if sid, ok := unitHasCheckout(t, app, u1); ok {
		t.Fatalf("expected u1 auto-released on turn_done, still held by %s", sid)
	}
	if sid, ok := unitHasCheckout(t, app, u2); ok {
		t.Fatalf("expected u2 auto-released on turn_done, still held by %s", sid)
	}

	// 3. EventTurnEnded with outcome="error" auto-releases lease
	gpuCall(t, app, "POST", "/api/agent/v1/units/"+u1+"/checkout", map[string]any{}, hdrSA)
	app.Sessions.SetMeta(sA, "turn_end", pyjson.NewObject("outcome", "error", "reason", "rate limit"))
	app.onSessionChange(sA, sessions.EventTurnEnded)
	if sid, ok := unitHasCheckout(t, app, u1); ok {
		t.Fatalf("expected u1 auto-released on turn_error, still held by %s", sid)
	}

	// 4. Real process exit (RequestStop -> EventProcessExited) proactively releases lease
	gpuCall(t, app, "POST", "/api/agent/v1/units/"+u2+"/checkout", map[string]any{}, hdrSA)
	if _, err := app.Sessions.RequestStop(sA.ID); err != nil {
		t.Fatalf("RequestStop: %v", err)
	}
	waitEnded(t, app, sA.ID)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := unitHasCheckout(t, app, u2); !ok {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if sid, ok := unitHasCheckout(t, app, u2); ok {
		t.Fatalf("expected u2 auto-released on real process exit, still held by %s", sid)
	}

	// 5. Crash/restart corner case: a stopped-but-resumable session still has a lease row
	// in SQLite (simulating server crash before onSessionChange ran) -> sessionCheckoutAlive
	// MUST return false so Agent B reclaims immediately (reclaim_reason="dead_session")
	// instead of waiting 30 minutes.
	app.Sessions.SetMeta(sA, "resume_id", "res_123")
	if app.sessionCheckoutAlive(sA.ID) {
		t.Fatalf("stopped managed session must NOT be considered checkout-alive")
	}
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Store.CheckoutUnit(context.Background(), u1, store.CheckoutReq{
		SessionID: sA.ID, ManagedSession: true, Actor: "agent:crash", TTL: 30 * time.Minute,
	}, nil); err != nil {
		t.Fatalf("seed crashed-session lease: %v", err)
	}
	reclaim := gpuCall(t, app, "POST", "/api/agent/v1/units/"+u1+"/checkout", map[string]any{}, hdrB)
	if reclaim.code != 200 || reclaim.body["reclaimed"] != true || reclaim.body["reclaim_reason"] != "dead_session" {
		t.Fatalf("expected immediate dead_session reclaim for stopped session, got %d %s", reclaim.code, reclaim.raw)
	}
}

// TestCheckoutMultiAgentGraphWriteGuardDeadlockAndETagExpiry tests multi-agent
// graph mutations under lock (direct overwrite blocked with 409, links/comments/
// child units remain non-blocking, human UI edits remain allowed, circular lock
// attempts never deadlock, and ETag invalidates immediately on wall-clock expiry).
func TestCheckoutMultiAgentGraphWriteGuardDeadlockAndETagExpiry(t *testing.T) {
	// Not t.Parallel because we control clock.Wall for ETag expiry verification.
	now := time.Date(2026, 12, 18, 5, 0, 0, 0, time.UTC)
	prevWall := clock.Wall
	clock.Wall = func() time.Time { return now }
	t.Cleanup(func() { clock.Wall = prevWall })

	app, _ := localGPUApp(t)
	tok := issueCheckoutAgentToken(t, app, "graph-multi", "write")
	hdrA := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": "ext_graph_a"}
	hdrB := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": "ext_graph_b"}

	tParent := createCheckoutTestUnit(t, app, "task", "Shared graph parent", "active")
	tPeer := createCheckoutTestUnit(t, app, "task", "Peer graph task", "active")

	// Agent A locks tParent with 60s TTL; Agent B locks tPeer.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tParent+"/checkout", map[string]any{"ttl_seconds": 60}, hdrA); r.code != 200 {
		t.Fatalf("A checkout tParent: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tPeer+"/checkout", map[string]any{"ttl_seconds": 60}, hdrB); r.code != 200 {
		t.Fatalf("B checkout tPeer: %d %s", r.code, r.raw)
	}

	// 1. Direct overwrite by Agent B (ignoring /checkout) MUST be rejected with 409 UNIT_CHECKED_OUT.
	ow := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tParent, map[string]any{"body": "hijacked by B"}, hdrB)
	if ow.code != 409 {
		t.Fatalf("expected 409 blocking cross-session direct overwrite, got %d %s", ow.code, ow.raw)
	}
	if errObj, _ := ow.body["error"].(map[string]any); errObj == nil || errObj["code"] != "UNIT_CHECKED_OUT" {
		t.Fatalf("expected UNIT_CHECKED_OUT error code, got %s", ow.raw)
	}

	// 2. Non-blocking graph operations by Agent B MUST succeed while A holds tParent:
	//    (a) create child artifact, (b) link child part_of tParent, (c) comment on tParent.
	childRes := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "artifact", "title": "Parallel child artifact by B", "status": "active",
	}, hdrB)
	if childRes.code != 200 {
		t.Fatalf("B create child unit: %d %s", childRes.code, childRes.raw)
	}
	childUID := childRes.body["unit"].(map[string]any)["uid"].(string)
	if r := gpuCall(t, app, "POST", "/api/agent/v1/links", map[string]any{
		"source": childUID, "target": tParent, "relation": "part_of",
	}, hdrB); r.code != 200 {
		t.Fatalf("B link child->tParent must not block: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tParent+"/comments", map[string]any{
		"body": "Non-blocking review note from B",
	}, hdrB); r.code != 200 {
		t.Fatalf("B comment on tParent must not block: %d %s", r.code, r.raw)
	}

	// 3. Holder A can update tParent; Human UI can also edit tParent without being locked out.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tParent, map[string]any{"body": "Progress from holder A"}, hdrA); r.code != 200 {
		t.Fatalf("holder A update tParent: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PUT", "/api/units/"+tParent, map[string]any{"body": "Human edit in UI"}, nil); r.code != 200 {
		t.Fatalf("human UI edit must never be blocked: %d %s", r.code, r.raw)
	}

	// 4. Circular lock attempt (A wants tPeer, B wants tParent) -> instant 409, zero deadlock.
	var wg sync.WaitGroup
	var codeAB, codeBA int
	wg.Add(2)
	go func() {
		defer wg.Done()
		codeAB = gpuCall(t, app, "POST", "/api/agent/v1/units/"+tPeer+"/checkout", map[string]any{}, hdrA).code
	}()
	go func() {
		defer wg.Done()
		codeBA = gpuCall(t, app, "POST", "/api/agent/v1/units/"+tParent+"/checkout", map[string]any{}, hdrB).code
	}()
	wg.Wait()
	if codeAB != 409 || codeBA != 409 {
		t.Fatalf("circular lock attempt must return 409/409 immediately, got %d/%d", codeAB, codeBA)
	}

	// 5. ETag / response cache MUST invalidate immediately on wall-clock lease expiry (no ghost badge / stale 304).
	getUnits := func(ifNoneMatch string) (int, string, map[string]any) {
		req := httptest.NewRequest(http.MethodGet, "/api/units", nil)
		req.Host = "127.0.0.1:8765"
		req.RemoteAddr = "127.0.0.1:50000"
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var parsed map[string]any
		if rec.Code == 200 {
			_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
		}
		return rec.Code, rec.Header().Get("ETag"), parsed
	}
	c1, etag1, body1 := getUnits("")
	if c1 != 200 || etag1 == "" {
		t.Fatalf("initial GET /api/units: code=%d etag=%q", c1, etag1)
	}
	foundLock := false
	for _, raw := range body1["items"].([]any) {
		u := raw.(map[string]any)
		if u["uid"] == tParent && u["checkout"] != nil {
			foundLock = true
		}
	}
	if !foundLock {
		t.Fatalf("expected active checkout for %s in GET /api/units", tParent)
	}
	if c304, _, _ := getUnits(etag1); c304 != 304 {
		t.Fatalf("expected 304 before expiry, got %d", c304)
	}

	// Advance wall clock past 60s TTL WITHOUT any SQLite write!
	now = now.Add(65 * time.Second)
	c2, etag2, body2 := getUnits(etag1)
	if c2 != 200 || etag2 == etag1 {
		t.Fatalf("expected 200 with fresh ETag after lease expiry (no stale 304), got code=%d etag1=%q etag2=%q", c2, etag1, etag2)
	}
	for _, raw := range body2["items"].([]any) {
		u := raw.(map[string]any)
		if u["uid"] == tParent && u["checkout"] != nil {
			t.Fatalf("expected expired lease omitted from GET /api/units, got %v", u["checkout"])
		}
	}

	// Direct overwrite by B now succeeds after A's lease expired (auto-reaping expired row).
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+tParent, map[string]any{"body": "Takeover after expiry"}, hdrB); r.code != 200 {
		t.Fatalf("expected B write to succeed after expiry, got %d %s", r.code, r.raw)
	}

	// 6. 8-agent parallel graph swarm stress: mixed lock/update/link/auto-release leaves 0 leaked locks.
	swarmTasks := make([]string, 4)
	for i := range swarmTasks {
		swarmTasks[i] = createCheckoutTestUnit(t, app, "task", fmt.Sprintf("Swarm task %d", i), "active")
	}
	var swg sync.WaitGroup
	errs := make(chan string, 32)
	for i := 0; i < 8; i++ {
		swg.Add(1)
		go func(idx int) {
			defer swg.Done()
			hdr := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Agent-Session": fmt.Sprintf("ext_swarm_%02d", idx)}
			target := swarmTasks[idx%len(swarmTasks)]
			co := gpuCall(t, app, "POST", "/api/agent/v1/units/"+target+"/checkout", map[string]any{"ttl_seconds": 60}, hdr)
			if co.code == 200 {
				// Winner performs graph work (child unit + link) and finishes via different forget-to-unlock paths
				cRes := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
					"type": "artifact", "title": fmt.Sprintf("Swarm artifact %d", idx), "status": "active",
				}, hdr)
				if cRes.code != 200 {
					errs <- fmt.Sprintf("swarm %d create artifact: %d", idx, cRes.code)
					return
				}
				cUID := cRes.body["unit"].(map[string]any)["uid"].(string)
				if lk := gpuCall(t, app, "POST", "/api/agent/v1/links", map[string]any{
					"source": cUID, "target": target, "relation": "part_of",
				}, hdr); lk.code != 200 {
					errs <- fmt.Sprintf("swarm %d link: %d", idx, lk.code)
					return
				}
				switch idx % 3 {
				case 0:
					// Forgot /release, but set status=done
					if u := gpuCall(t, app, "POST", "/api/agent/v1/units/"+target, map[string]any{"status": "done"}, hdr); u.code != 200 {
						errs <- fmt.Sprintf("swarm %d status=done: %d %s", idx, u.code, u.raw)
					}
				case 1:
					// Forgot /release, but posted presence=done
					if pr := gpuCall(t, app, "POST", "/api/agent/v1/presence", map[string]any{"unit": target, "state": "done"}, hdr); pr.code != 200 {
						errs <- fmt.Sprintf("swarm %d presence=done: %d", idx, pr.code)
					}
				default:
					// Explicit release
					if rel := gpuCall(t, app, "POST", "/api/agent/v1/units/"+target+"/release", map[string]any{}, hdr); rel.code != 200 {
						errs <- fmt.Sprintf("swarm %d release: %d", idx, rel.code)
					}
				}
			} else if co.code != 409 {
				errs <- fmt.Sprintf("swarm %d unexpected checkout code %d: %s", idx, co.code, co.raw)
			}
		}(i)
	}
	swg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	for _, uid := range swarmTasks {
		if sid, ok := unitHasCheckout(t, app, uid); ok {
			t.Errorf("leaked checkout lock on %s held by %s after swarm completion", uid, sid)
		}
	}
}
