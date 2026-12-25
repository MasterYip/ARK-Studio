// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessionstart"
)

func TestCheckoutHTTPRaceConflictReleaseAndForceRelease(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)

	// Issue a personal write-scope agent token so /api/agent/v1/* calls authenticate cleanly.
	tokObj, err := app.Org.CreateAgentToken(context.Background(), "local", pyjson.NewObject("label", "wave1-test", "scope", "write"))
	if err != nil {
		t.Fatalf("CreateAgentToken: %v", err)
	}
	secret := pyjson.Str(tokObj.Value("token"))
	if secret == "" {
		t.Fatalf("empty token secret: %v", tokObj)
	}

	// Create a task unit.
	w := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Atomic Lock HTTP Target", "status": "active"}, nil)
	if w.code != 200 {
		t.Fatalf("create unit: %d %s", w.code, w.raw)
	}
	uid := w.body["unit"].(map[string]any)["uid"].(string)

	// 10 concurrent agent sessions race POST /api/agent/v1/units/{uid}/checkout.
	const n = 10
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := []string{}
	conflicts := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		agentSess := fmt.Sprintf("ext_worker_%02d", i)
		go func(sess string) {
			defer wg.Done()
			<-start
			hdr := map[string]string{
				"Authorization":       "Bearer " + secret,
				"X-ARK-Agent-Session": sess,
			}
			r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/checkout", map[string]any{
				"ttl_seconds": 600,
				"note":        "working on " + uid,
			}, hdr)
			mu.Lock()
			defer mu.Unlock()
			switch r.code {
			case 200:
				winners = append(winners, sess)
			case 409:
				errObj, _ := r.body["error"].(map[string]any)
				if errObj == nil || errObj["code"] != "UNIT_CHECKED_OUT" {
					t.Errorf("409 missing UNIT_CHECKED_OUT code: %s", r.raw)
				}
				if _, ok := r.body["checkout"].(map[string]any); !ok {
					t.Errorf("409 missing checkout holder metadata: %s", r.raw)
				}
				conflicts++
			default:
				t.Errorf("unexpected status %d: %s", r.code, r.raw)
			}
		}(agentSess)
	}
	close(start)
	wg.Wait()
	if len(winners) != 1 || conflicts != n-1 {
		t.Fatalf("want 1 winner and %d conflicts, got winners=%v conflicts=%d", n-1, winners, conflicts)
	}
	winner := winners[0]
	loser := "ext_worker_other"
	winnerHdr := map[string]string{"Authorization": "Bearer " + secret, "X-ARK-Agent-Session": winner}
	loserHdr := map[string]string{"Authorization": "Bearer " + secret, "X-ARK-Agent-Session": loser}

	// Idempotent same-session re-checkout renews lease.
	renew := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/checkout", map[string]any{"ttl_seconds": 900}, winnerHdr)
	if renew.code != 200 || renew.body["renewed"] != true {
		t.Fatalf("expected renewed=true, got %d %s", renew.code, renew.raw)
	}

	// GET /api/units/{uid} and GET /api/agent/v1/context both expose checkout.
	uGet := gpuCall(t, app, "GET", "/api/units/"+uid, nil, nil)
	if uGet.code != 200 {
		t.Fatalf("GET unit: %d %s", uGet.code, uGet.raw)
	}
	uObj := uGet.body["unit"].(map[string]any)
	coObj, _ := uObj["checkout"].(map[string]any)
	if coObj == nil || coObj["session_id"] != winner {
		t.Fatalf("GET /api/units/%s checkout = %v, want %s", uid, uObj["checkout"], winner)
	}
	ctxRes := gpuCall(t, app, "GET", "/api/agent/v1/context", nil, winnerHdr)
	if ctxRes.code != 200 {
		t.Fatalf("GET context: %d %s", ctxRes.code, ctxRes.raw)
	}
	foundInCtx := false
	for _, raw := range ctxRes.body["active_tasks"].([]any) {
		item := raw.(map[string]any)
		if item["uid"] == uid {
			if c, _ := item["checkout"].(map[string]any); c != nil && c["session_id"] == winner {
				foundInCtx = true
			}
		}
	}
	if !foundInCtx {
		t.Fatalf("expected active_tasks in /api/agent/v1/context to carry checkout for %s: %s", uid, ctxRes.raw)
	}

	// Non-holder cannot release (409) and write-scope token cannot force-release (403).
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/release", map[string]any{}, loserHdr); r.code != 409 {
		t.Fatalf("non-holder release: want 409, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/force-release", map[string]any{}, loserHdr); r.code != 403 {
		t.Fatalf("write-scope agent force-release: want 403, got %d %s", r.code, r.raw)
	}

	// Holder releases cleanly -> loser can now acquire -> Web UI admin force-releases.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/release", map[string]any{}, winnerHdr); r.code != 200 || r.body["released"] != true {
		t.Fatalf("holder release: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/checkout", map[string]any{}, loserHdr); r.code != 200 {
		t.Fatalf("loser acquire after release: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units/"+uid+"/checkout/force-release", map[string]any{}, nil); r.code != 200 || r.body["forced"] != true || r.body["released"] != true {
		t.Fatalf("UI force-release: %d %s", r.code, r.raw)
	}

	// After force-release, GET /api/units/{uid} has no checkout field.
	uAfter := gpuCall(t, app, "GET", "/api/units/"+uid, nil, nil)
	if uAfter.body["unit"].(map[string]any)["checkout"] != nil {
		t.Fatalf("expected checkout cleared after force-release: %s", uAfter.raw)
	}
}

func TestSessionStartIncludesGoalAncestry(t *testing.T) {
	t.Parallel()
	app, _ := localGPUApp(t)
	ctx := context.Background()

	mk := func(typ, title, status string) string {
		t.Helper()
		r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": typ, "title": title, "status": status}, nil)
		if r.code != 200 {
			t.Fatalf("create %s: %d %s", typ, r.code, r.raw)
		}
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	link := func(src, dst, rel string) {
		t.Helper()
		r := gpuCall(t, app, "POST", "/api/links", map[string]any{"source": src, "target": dst, "relation": rel}, nil)
		if r.code != 200 {
			t.Fatalf("link %s->%s: %d %s", src, dst, r.code, r.raw)
		}
	}

	tp := mk("topic", "ARK PM 演进主线", "active")
	parent := mk("task", "Wave 1 落地总计划", "active")
	leaf := mk("task", "实现目标血统面包屑", "active")
	dec := mk("decision", "首期仅批 Wave 1", "done")
	link(parent, tp, "part_of")
	link(leaf, parent, "part_of")
	link(dec, parent, "part_of")

	got := gpuCall(t, app, "GET", "/api/agent-sessions/start?task="+leaf, nil, nil)
	if got.code != 200 {
		t.Fatalf("GET session start: %d %s", got.code, got.raw)
	}
	anc, ok := got.body["ancestry"].(map[string]any)
	if !ok || anc == nil {
		t.Fatalf("expected ancestry in /api/agent-sessions/start response: %s", got.raw)
	}
	summary, _ := anc["summary"].(string)
	if !strings.Contains(summary, tp) || !strings.Contains(summary, parent) || !strings.Contains(summary, leaf) || !strings.Contains(summary, dec) {
		t.Fatalf("ancestry summary missing expected UIDs: %q", summary)
	}

	p, err := (&reqCtx{app: app, ctx: ctx}).currentProject()
	if err != nil {
		t.Fatal(err)
	}
	facts := (&reqCtx{app: app, ctx: ctx}).sessionTaskFacts(p, leaf)
	st := sessionstart.Compose(sessionstart.Facts{
		Setup: sessionstart.Setup{Known: true, ProjectState: "confirmed"},
		Task:  facts,
	})
	if st.Ancestry == nil || !strings.Contains(st.Text, "Goal ancestry: ") || !strings.Contains(st.Text, dec) {
		t.Fatalf("expected Goal ancestry in composed Start.Text:\n%s", st.Text)
	}
}

func TestCheckoutGoOnlyRoutesListed(t *testing.T) {
	have := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		have[r.ID] = true
	}
	for _, want := range checkoutGoOnly {
		if !have[want.ID] {
			t.Errorf("%s missing from GoOnlyRoutes", want.ID)
		}
	}
}
