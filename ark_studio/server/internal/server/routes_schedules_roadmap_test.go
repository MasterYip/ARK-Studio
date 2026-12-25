// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/schedules"
)

func roadmapTestDoc(goal, laneID, laneName, pointID, label, source string) *pyjson.Object {
	return pyjson.NewObject("goal", goal,
		"lanes", []any{pyjson.NewObject("id", laneID, "name", laneName, "question", "怎么推进？", "now", "当前", "next", "下一步")},
		"points", []any{pyjson.NewObject("id", pointID, "lane", laneID, "branch", int64(0), "date", "2026-12-19",
			"kind", "ok", "label", label, "note", "说明", "sources", []any{source}, "from", []any{})})
}

func createScheduleTestUnit(t *testing.T, app *App, owner map[string]string, body map[string]any) string {
	t.Helper()
	r := gpuCall(t, app, "POST", "/api/units", body, owner)
	if r.code != 200 {
		t.Fatalf("create unit: %d %s", r.code, r.raw)
	}
	unit, _ := r.body["unit"].(map[string]any)
	uid, _ := unit["uid"].(string)
	if uid == "" {
		t.Fatalf("created unit without uid: %s", r.raw)
	}
	return uid
}

func runRoadmapSuggestSchedule(t *testing.T, app *App, owner map[string]string, proposals []any) (taskID, runID, reviewUID string) {
	t.Helper()
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		return &chat.ScheduledResult{Message: "建议更新路线图。", Steps: 2, Tokens: 800, Proposals: proposals}, nil
	})
	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": tpl.Name, "prompt": tpl.Prompt, "template": tpl.ID, "mode": "suggest", "enabled": true,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1},
	}}, owner)
	if save.code != 200 {
		t.Fatalf("save roadmap task: %d %s", save.code, save.raw)
	}
	taskID = save.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run roadmap task: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	for _, raw := range list.body["runs"].([]any) {
		run := raw.(map[string]any)
		if run["task"] == taskID && run["status"] == "ok" {
			runID, _ = run["id"].(string)
			reviewUID, _ = run["review"].(string)
			break
		}
	}
	if runID == "" || reviewUID == "" {
		t.Fatalf("roadmap run or review unit missing: %s", list.raw)
	}
	return taskID, runID, reviewUID
}

func findScheduleRun(t *testing.T, body map[string]any, id string) map[string]any {
	t.Helper()
	runs, _ := body["runs"].([]any)
	for _, raw := range runs {
		run, _ := raw.(map[string]any)
		if run["id"] == id {
			return run
		}
	}
	t.Fatalf("run %s not listed in %v", id, body["runs"])
	return nil
}

// T-0818: a roadmap suggest run records its run association in the review
// unit meta, exposes a before/after preview, and accepts via accept_roadmap:
// writes the roadmap atomically and closes the review unit as accepted/done.
func TestScheduleRoadmapPreviewAndAccept(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	vic := withProject(sessionCookie(app, "vic"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Deliver v2.5", "core", "核心能力", "p1", "完成里程碑", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	taskID, runID, reviewUID := runRoadmapSuggestSchedule(t, app, owner, proposals)

	unitRes := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner)
	unitMeta, _ := unitRes.body["unit"].(map[string]any)["meta"].(map[string]any)["roadmap_proposal"].(map[string]any)
	if unitMeta == nil || unitMeta["run"] != runID || unitMeta["task"] != taskID ||
		unitMeta["base_revision"] != float64(0) || unitMeta["scope"] != "" {
		t.Fatalf("review unit meta.roadmap_proposal = %v (unit %s)", unitMeta, unitRes.raw)
	}

	// Readers may preview; the preview returns current + proposed without writing.
	pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, vic)
	if pv.code != 200 {
		t.Fatalf("roadmap_preview: %d %s", pv.code, pv.raw)
	}
	if pv.body["run"] != runID || pv.body["task"] != taskID || pv.body["scope"] != "" ||
		pv.body["base_revision"] != float64(0) || pv.body["current_revision"] != float64(0) ||
		pv.body["stale"] != false || pv.body["applied_at"] != nil || pv.body["review_unit"] != reviewUID {
		t.Fatalf("preview fields: %s", pv.raw)
	}
	cur, _ := pv.body["current"].(map[string]any)
	prop, _ := pv.body["proposed"].(map[string]any)
	if cur == nil || cur["revision"] != float64(0) || cur["roadmap"] != nil {
		t.Fatalf("preview current: %s", pv.raw)
	}
	if prop == nil || prop["base_revision"] != float64(0) {
		t.Fatalf("preview proposed: %s", pv.raw)
	}
	if proposedDoc, _ := prop["roadmap"].(map[string]any); proposedDoc == nil || proposedDoc["goal"] != "Deliver v2.5" {
		t.Fatalf("preview proposed roadmap: %s", pv.raw)
	}

	// Reader cannot accept.
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, vic); r.code != 403 {
		t.Fatalf("reader accept_roadmap: %d %s", r.code, r.raw)
	}
	// An unrelated unit cannot be accepted for this run.
	otherUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Unrelated"})
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": otherUID}, owner); r.code != 409 || errCode(r) != "ROADMAP_UNIT_MISMATCH" {
		t.Fatalf("unrelated accept_roadmap: %d %s", r.code, r.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.code != 200 || rm.body["revision"] != float64(0) {
		t.Fatalf("roadmap written by rejected accept: %s", rm.raw)
	}
	if u := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner); u.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("review unit changed by rejected accept: %s", u.raw)
	}

	// Admin accepts: roadmap written, run marked applied, review unit done.
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, owner)
	if ap.code != 200 {
		t.Fatalf("accept_roadmap: %d %s", ap.code, ap.raw)
	}
	applied, _ := ap.body["applied"].(map[string]any)
	if applied == nil || applied["run"] != runID || applied["revision"] != float64(1) || applied["scope"] != "" {
		t.Fatalf("applied: %s", ap.raw)
	}
	acceptedUnit, _ := ap.body["unit"].(map[string]any)
	if acceptedUnit == nil || acceptedUnit["uid"] != reviewUID || acceptedUnit["status"] != "done" {
		t.Fatalf("accepted unit: %s", ap.raw)
	}
	updatedRun := findScheduleRun(t, ap.body, runID)
	if updatedRun["applied_at"] == nil || updatedRun["applied_revision"] != float64(1) {
		t.Fatalf("run after accept: %v", updatedRun)
	}
	rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner)
	if rm.code != 200 || rm.body["revision"] != float64(1) || rm.body["roadmap"].(map[string]any)["goal"] != "Deliver v2.5" {
		t.Fatalf("live roadmap after accept: %d %s", rm.code, rm.raw)
	}
	// Review round is closed as accepted and the unit carries the accepted needs tag.
	if ri := gpuCall(t, app, "GET", "/api/units/"+reviewUID+"/review", nil, owner); ri.code != 200 {
		t.Fatalf("review info: %d %s", ri.code, ri.raw)
	} else {
		rounds, _ := ri.body["rounds"].([]any)
		if len(rounds) == 0 {
			t.Fatalf("review rounds missing: %s", ri.raw)
		}
		last, _ := rounds[len(rounds)-1].(map[string]any)
		if last == nil || last["outcome"] != "accepted" || last["review_kind"] != "acceptance" {
			t.Fatalf("last review round: %v", last)
		}
	}
	unitAfter := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner).body["unit"].(map[string]any)
	tagsFound := false
	for _, raw := range unitAfter["tags"].([]any) {
		if raw == "needs:accepted" {
			tagsFound = true
		}
	}
	if !tagsFound {
		t.Fatalf("accepted unit tags: %v", unitAfter["tags"])
	}
	pj := gpuCall(t, app, "GET", "/api/project", nil, owner)
	for _, raw := range pj.body["needs_you"].([]any) {
		if raw.(map[string]any)["uid"] == reviewUID {
			t.Fatalf("accepted roadmap unit still in needs_you: %s", pj.raw)
		}
	}
	// Idempotent repeat: same applied state, no second roadmap revision.
	again := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, owner)
	if again.code != 200 {
		t.Fatalf("repeat accept_roadmap: %d %s", again.code, again.raw)
	}
	if applied2, _ := again.body["applied"].(map[string]any); applied2 == nil || applied2["revision"] != float64(1) {
		t.Fatalf("repeat applied: %s", again.raw)
	}
	if rm2 := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm2.body["revision"] != float64(1) {
		t.Fatalf("repeat accept wrote again: %s", rm2.raw)
	}
}

// T-0818: a stale suggestion (roadmap moved past base_revision) previews with
// stale=true, 409 ROADMAP_CHANGED on accept, writes nothing and leaves the
// review unit in review.
func TestScheduleRoadmapAcceptStaleConflict(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Suggested goal", "new", "新主线", "p1", "新点", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	_, runID, reviewUID := runRoadmapSuggestSchedule(t, app, owner, proposals)

	// Someone writes the roadmap before the suggestion is accepted.
	p := app.nudgeProject(context.Background(), projectID)
	existing := roadmapTestDoc("Existing goal", "old", "旧主线", "p0", "旧点", seedUID)
	if _, err := p.Store.SaveRoadmap(context.Background(), existing, 0, "human:ui"); err != nil {
		t.Fatalf("seed existing roadmap: %v", err)
	}
	pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, owner)
	if pv.code != 200 {
		t.Fatalf("stale preview: %d %s", pv.code, pv.raw)
	}
	if pv.body["stale"] != true || pv.body["base_revision"] != float64(0) || pv.body["current_revision"] != float64(1) {
		t.Fatalf("stale preview fields: %s", pv.raw)
	}
	if cur, _ := pv.body["current"].(map[string]any); cur == nil || cur["revision"] != float64(1) ||
		cur["roadmap"].(map[string]any)["goal"] != "Existing goal" {
		t.Fatalf("stale preview current: %s", pv.raw)
	}
	if prop, _ := pv.body["proposed"].(map[string]any); prop == nil || prop["base_revision"] != float64(0) ||
		prop["roadmap"].(map[string]any)["goal"] != "Suggested goal" {
		t.Fatalf("stale preview proposed: %s", pv.raw)
	}

	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, owner)
	if ap.code != 409 || errCode(ap) != "ROADMAP_CHANGED" {
		t.Fatalf("stale accept_roadmap: %d %s", ap.code, ap.raw)
	}
	rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner)
	if rm.code != 200 || rm.body["revision"] != float64(1) || rm.body["roadmap"].(map[string]any)["goal"] != "Existing goal" {
		t.Fatalf("stale accept changed roadmap: %s", rm.raw)
	}
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	if run := findScheduleRun(t, list.body, runID); run["applied_at"] != nil {
		t.Fatalf("stale accept marked run applied: %v", run)
	}
	if u := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner); u.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("stale accept changed review unit: %s", u.raw)
	}
	if pv2 := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, owner); pv2.body["stale"] != true {
		t.Fatalf("preview after stale conflict: %s", pv2.raw)
	}
}

// T-0818: scoped (topic) roadmap suggestions preview and accept through the
// same endpoints and write that scope's roadmap.
func TestScheduleRoadmapScopedPreviewAndAccept(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Scoped seed"})
	topicUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "topic", "title": "Topic roadmap"})
	scope := "topic:" + topicUID
	doc := roadmapTestDoc("Topic goal", "tl", "主题主线", "p1", "主题点", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "scope", scope, "roadmap", doc))}
	_, runID, reviewUID := runRoadmapSuggestSchedule(t, app, owner, proposals)

	pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, owner)
	if pv.code != 200 || pv.body["scope"] != scope || pv.body["stale"] != false ||
		pv.body["base_revision"] != float64(0) || pv.body["current_revision"] != float64(0) {
		t.Fatalf("scoped preview: %d %s", pv.code, pv.raw)
	}
	if prop, _ := pv.body["proposed"].(map[string]any); prop == nil || prop["roadmap"].(map[string]any)["goal"] != "Topic goal" {
		t.Fatalf("scoped preview proposed: %s", pv.raw)
	}
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, owner)
	if ap.code != 200 {
		t.Fatalf("scoped accept_roadmap: %d %s", ap.code, ap.raw)
	}
	if applied, _ := ap.body["applied"].(map[string]any); applied == nil || applied["scope"] != scope || applied["revision"] != float64(1) {
		t.Fatalf("scoped applied: %s", ap.raw)
	}
	rm := gpuCall(t, app, "GET", "/api/project/roadmap?scope="+scope, nil, owner)
	if rm.code != 200 || rm.body["scope"] != scope || rm.body["own"] != true || rm.body["revision"] != float64(1) ||
		rm.body["roadmap"].(map[string]any)["goal"] != "Topic goal" {
		t.Fatalf("scoped roadmap after accept: %s", rm.raw)
	}
	if u := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner); u.body["unit"].(map[string]any)["status"] != "done" {
		t.Fatalf("scoped accepted unit: %s", u.raw)
	}
}

func TestScheduleRoadmapPreviewRejectsBadRun(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	if r := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run=bad", nil, owner); r.code != 400 {
		t.Fatalf("bad run preview: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run=sr_missing", nil, owner); r.code != 404 {
		t.Fatalf("missing run preview: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": "sr_missing"}, owner); r.code != 404 || !strings.Contains(r.raw, "not found") {
		t.Fatalf("missing run accept: %d %s", r.code, r.raw)
	}
}

// T-0878: repeated GET /api/project/schedules and roadmap_preview reads with
// an existing pending scheduled proposal must not touch the store or bump
// Store.Revision (which previously triggered an SSE revision storm).
func TestScheduleRoadmapReadDoesNotBumpRevision(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Deliver v2.6", "core", "核心能力", "p1", "完成里程碑", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	_, runID, _ := runRoadmapSuggestSchedule(t, app, owner, proposals)

	// Settle any one-time legacy backfill on the first read.
	if r := gpuCall(t, app, "GET", schedulesPath, nil, owner); r.code != 200 {
		t.Fatalf("initial schedules get: %d %s", r.code, r.raw)
	}
	p := app.nudgeProject(context.Background(), projectID)
	revBefore, err := p.Store.Revision(context.Background())
	if err != nil {
		t.Fatalf("store revision before: %v", err)
	}
	for i := 0; i < 3; i++ {
		if r := gpuCall(t, app, "GET", schedulesPath, nil, owner); r.code != 200 {
			t.Fatalf("schedules get #%d: %d %s", i, r.code, r.raw)
		}
		if r := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, owner); r.code != 200 {
			t.Fatalf("roadmap_preview #%d: %d %s", i, r.code, r.raw)
		}
		revAfter, err := p.Store.Revision(context.Background())
		if err != nil {
			t.Fatalf("store revision after #%d: %v", i, err)
		}
		if revAfter != revBefore {
			t.Fatalf("roadmap schedule read #%d bumped store revision: %q -> %q", i, revBefore, revAfter)
		}
	}
}

func findBoardReviewCard(t *testing.T, board map[string]any, projectID, uid string) map[string]any {
	t.Helper()
	projects, _ := board["projects"].([]any)
	for _, rawP := range projects {
		p, _ := rawP.(map[string]any)
		if p == nil || p["id"] != projectID {
			continue
		}
		groups, _ := p["groups"].(map[string]any)
		reviews, _ := groups["review"].([]any)
		for _, rawIt := range reviews {
			it, _ := rawIt.(map[string]any)
			if it != nil && it["uid"] == uid {
				return it
			}
		}
	}
	return nil
}

// T-0987: in-place roadmap schedule update refreshes the open review round so
// /api/me/board returns new:true with an advanced since and /api/needs/new
// re-includes u:<UID>; apply-mode roadmap schedules inherit WrapUpPrompt /
// MinProposals=1 and assign the schedule owner so Home assignee filters match.
func TestScheduleRoadmapInPlaceUpdateRefreshesBoardAndApplyModeWrapUp(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})

	t1 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	clock.SetReplay(&t1)
	t.Cleanup(func() { clock.SetReplay(nil) })

	var capturedReq chat.ScheduledRequest
	currentGoal := "Roadmap v1"
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		capturedReq = req
		doc := roadmapTestDoc(currentGoal, "core", "核心能力", "p1", "完成里程碑", seedUID)
		return &chat.ScheduledResult{
			Message: "建议更新路线图：" + currentGoal,
			Steps:   2,
			Tokens:  600,
			Proposals: []any{pyjson.NewObject("op", "save_roadmap", "args",
				pyjson.NewObject("base_revision", int64(0), "roadmap", doc))},
		}, nil
	})

	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": tpl.Name, "prompt": tpl.Prompt, "template": tpl.ID, "mode": "apply", "enabled": true,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1},
	}}, owner)
	if save.code != 200 {
		t.Fatalf("save apply-mode roadmap task: %d %s", save.code, save.raw)
	}
	taskID := save.body["tasks"].([]any)[0].(map[string]any)["id"].(string)

	// Run #1: stages review card with assignee=owner and apply-mode wrap-up prompt.
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run #1: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)
	if capturedReq.Suggest {
		t.Fatalf("expected apply mode request (Suggest=false), got %+v", capturedReq)
	}
	if capturedReq.WrapUpPrompt == "" || capturedReq.MinProposals != 1 {
		t.Fatalf("apply-mode roadmap schedule must set WrapUpPrompt & MinProposals=1, got %+v", capturedReq)
	}
	runs1 := gpuCall(t, app, "GET", schedulesPath, nil, owner).body["runs"].([]any)
	reviewUID := runs1[0].(map[string]any)["review"].(string)
	if reviewUID == "" {
		t.Fatalf("missing review unit on run #1: %v", runs1[0])
	}

	board1 := gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner)
	if board1.code != 200 {
		t.Fatalf("board #1: %d %s", board1.code, board1.raw)
	}
	card1 := findBoardReviewCard(t, board1.body, projectID, reviewUID)
	if card1 == nil {
		t.Fatalf("roadmap review card %s missing from /api/me/board: %s", reviewUID, board1.raw)
	}
	if card1["new"] != true {
		t.Fatalf("expected new=true on run #1, got %v", card1)
	}
	if card1["assignee"] != "owner" {
		t.Fatalf("expected scheduled roadmap proposal assignee=owner, got %v", card1["assignee"])
	}
	since1, _ := card1["since"].(string)
	if since1 == "" {
		t.Fatalf("expected non-empty since on run #1, got %v", card1)
	}

	// Mark card opened -> /api/me/board reports new=false.
	seenKey := "u:" + reviewUID
	if r := gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{
		"items": []string{seenKey}, "opened": []string{seenKey},
	}, owner); r.code != 200 {
		t.Fatalf("post /api/needs/seen: %d %s", r.code, r.raw)
	}
	boardOpened := gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner)
	cardOpened := findBoardReviewCard(t, boardOpened.body, projectID, reviewUID)
	if cardOpened == nil || cardOpened["new"] != false {
		t.Fatalf("expected new=false after marking opened, got %v", cardOpened)
	}

	// Advance clock and run #2 -> in-place update must refresh review round so new=true & since advances!
	t2 := t1.Add(5 * time.Minute)
	clock.SetReplay(&t2)
	currentGoal = "Roadmap v2"
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run #2: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)

	board2 := gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner)
	if board2.code != 200 {
		t.Fatalf("board #2: %d %s", board2.code, board2.raw)
	}
	card2 := findBoardReviewCard(t, board2.body, projectID, reviewUID)
	if card2 == nil {
		t.Fatalf("in-place updated roadmap review card %s missing from /api/me/board: %s", reviewUID, board2.raw)
	}
	if card2["new"] != true {
		t.Fatalf("expected new=true after in-place roadmap update, got %v", card2)
	}
	since2, _ := card2["since"].(string)
	if since2 <= since1 {
		t.Fatalf("expected since to advance after in-place update: since1=%q since2=%q", since1, since2)
	}
	needsNew := gpuCall(t, app, "GET", "/api/needs/new", nil, owner)
	if needsNew.code != 200 {
		t.Fatalf("get /api/needs/new: %d %s", needsNew.code, needsNew.raw)
	}
	foundNewKey := false
	for _, raw := range needsNew.body["new_keys"].([]any) {
		if raw == seenKey {
			foundNewKey = true
			break
		}
	}
	if !foundNewKey {
		t.Fatalf("expected /api/needs/new to re-include %s after in-place roadmap update, got %s", seenKey, needsNew.raw)
	}
}
