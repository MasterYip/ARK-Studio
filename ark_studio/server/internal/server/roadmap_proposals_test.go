// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

func roadmapProposalID(t *testing.T, body map[string]any) (string, string) {
	t.Helper()
	run, _ := body["run"].(string)
	unit, _ := body["review_unit"].(string)
	if run == "" || unit == "" {
		t.Fatalf("proposal response missing run/review_unit: %v", body)
	}
	return run, unit
}

func findRunByID(body map[string]any, id string) map[string]any {
	runs, _ := body["runs"].([]any)
	for _, raw := range runs {
		if run, ok := raw.(map[string]any); ok && run["id"] == id {
			return run
		}
	}
	return nil
}

// T-0866: even a scheduled roadmap task saved in mode "apply" only stages a
// human-confirmed proposal card.  The compatibility payload lists it as a
// synthetic suggest run before history and never truncates it; accepting as
// a human writes the roadmap, marks the run applied and closes the unit.
func TestRoadmapScheduleApplyModeStagesProposalCompat(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Apply mode proposal", "core", "核心能力", "p1", "完成里程碑", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		return &chat.ScheduledResult{Message: "建议更新路线图。", Steps: 2, Tokens: 500, Proposals: proposals}, nil
	})
	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": tpl.Name, "prompt": tpl.Prompt, "template": tpl.ID, "mode": "apply", "enabled": true,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1},
	}}, owner)
	if save.code != 200 {
		t.Fatalf("save roadmap apply task: %d %s", save.code, save.raw)
	}
	taskID := save.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run roadmap task: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.code != 200 || rm.body["revision"] != float64(0) || rm.body["roadmap"] != nil {
		t.Fatalf("apply-mode roadmap task must not write directly: %s", rm.raw)
	}
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	var run map[string]any
	for _, raw := range list.body["runs"].([]any) {
		r := raw.(map[string]any)
		if r["task"] == taskID && r["mode"] == "suggest" {
			run = r
			break
		}
	}
	if run == nil {
		t.Fatalf("synthetic pending roadmap run missing: %s", list.raw)
	}
	runID, reviewUID := fmt.Sprint(run["id"]), fmt.Sprint(run["review"])
	if !strings.HasPrefix(runID, "sr_") || reviewUID == "" || run["status"] != "ok" ||
		run["can_apply_roadmap"] != true || run["applied_at"] != nil {
		t.Fatalf("synthetic run does not satisfy client contract: %v", run)
	}
	// The real history run is kept and marked applied only after acceptance.
	p := app.nudgeProject(context.Background(), projectID)
	f, err := schedules.Load(p.Path)
	if err != nil {
		t.Fatal(err)
	}
	var real schedules.Run
	for _, r := range f.Runs {
		if r.ID == runID {
			real = r
			break
		}
	}
	if real.ID == "" || real.Mode != "apply" || real.CanApplyRoadmap != true || real.Review != reviewUID || real.AppliedAt != "" {
		t.Fatalf("schedules.json real run: %+v", real)
	}
	// Push the pending run out of the 30-run history window: it still appears
	// synthetically before history.
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		var dummies []schedules.Run
		for i := 0; i < 35; i++ {
			dummies = append(dummies, schedules.Run{
				ID: fmt.Sprintf("sr_dummy%08d", i), Task: "st_dummy", Name: "dummy", Trigger: "schedule",
				Mode: "suggest", Status: "ok", StartedAt: "2026-12-20T00:00:00Z", FinishedAt: "2026-12-20T00:00:00Z",
			})
		}
		f.Runs = append(dummies, f.Runs...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	list = gpuCall(t, app, "GET", schedulesPath, nil, owner)
	runs := list.body["runs"].([]any)
	if len(runs) == 0 || runs[0].(map[string]any)["id"] != runID || len(runs) > 31 {
		t.Fatalf("pending proposal must be before history and not truncated: len=%d first=%v", len(runs), runs[0])
	}
	if findRunByID(list.body, runID) == nil {
		t.Fatalf("pending run hidden after history cap: %s", list.raw)
	}
	// Human acceptance writes the live roadmap and closes the card.
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, owner)
	if ap.code != 200 {
		t.Fatalf("accept_roadmap: %d %s", ap.code, ap.raw)
	}
	if applied, _ := ap.body["applied"].(map[string]any); applied == nil || applied["revision"] != float64(1) {
		t.Fatalf("applied: %s", ap.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.code != 200 ||
		rm.body["revision"] != float64(1) || rm.body["roadmap"].(map[string]any)["goal"] != "Apply mode proposal" {
		t.Fatalf("live roadmap after accept: %s", rm.raw)
	}
	after := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	realAfter := findRunByID(after.body, runID)
	if realAfter == nil || realAfter["applied_at"] == nil || realAfter["applied_revision"] != float64(1) {
		t.Fatalf("real run after accept: %v", realAfter)
	}
}

// T-0866: same source + scope updates one card in place; different scopes
// are independent; overview lists every pending proposal; preview supports
// ?scope=; send-back retires a card; generic unit done/meta tampering is
// refused with 409 ROADMAP_USE_ACCEPT_CARD; archive rejects the proposal.
func TestRoadmapProposalDedupScopesGuardsAndCompat(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seed := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed"})
	branchSeed := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Branch seed", "tags": []any{"branch:alpha"}})
	tok := issueTestToken(t, app, "owner")
	agent := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Project": projectID,
		"X-ARK-Agent-Session": "agent-session-1"}
	post := func(scope string, base int, doc map[string]any) gpuReply {
		return gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{"base_revision": base, "roadmap": doc, "scope": scope}, agent)
	}
	projectDoc := roadmapDoc(roadmapPoint("p1", "2026-12-01", seed))
	r1 := post("", 0, projectDoc)
	if r1.code != 200 || r1.body["proposed"] != true {
		t.Fatalf("stage project proposal: %d %s", r1.code, r1.raw)
	}
	run1, unit1 := roadmapProposalID(t, r1.body)
	r2 := post("", 0, roadmapDoc(roadmapPoint("p2", "2026-12-02", seed)))
	if r2.code != 200 {
		t.Fatalf("update project proposal: %d %s", r2.code, r2.raw)
	}
	run2, unit2 := roadmapProposalID(t, r2.body)
	if run2 != run1 || unit2 != unit1 {
		t.Fatalf("same source+scope should update same card: (%s,%s) vs (%s,%s)", run1, unit1, run2, unit2)
	}
	lineDoc := roadmapDoc(roadmapPoint("a1", "2026-12-01", branchSeed))
	rl := post("line:alpha", 0, lineDoc)
	if rl.code != 200 || rl.body["scope"] != "line:branch:alpha" {
		t.Fatalf("stage line proposal: %d %s", rl.code, rl.raw)
	}
	lineRun, lineUnit := roadmapProposalID(t, rl.body)
	if lineRun == run1 || lineUnit == unit1 {
		t.Fatalf("different scope should be an independent card")
	}
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	projectSynthetic := findRunByID(list.body, run1)
	lineSynthetic := findRunByID(list.body, lineRun)
	if projectSynthetic == nil || lineSynthetic == nil {
		t.Fatalf("pending proposals missing from schedules runs: %s", list.raw)
	}
	for _, run := range []map[string]any{projectSynthetic, lineSynthetic} {
		if run["mode"] != "suggest" || run["status"] != "ok" || run["can_apply_roadmap"] != true ||
			run["applied_at"] != nil || run["review"] == "" {
			t.Fatalf("synthetic run contract: %v", run)
		}
	}
	// Preview resolves each scope; ?scope= accepts canonical or raw input.
	pvProject := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+run1, nil, owner)
	if pvProject.code != 200 || pvProject.body["run"] != run1 || pvProject.body["scope"] != "" ||
		pvProject.body["source_kind"] != store.RoadmapSourceAgent ||
		pvProject.body["review_unit"] != unit1 || pvProject.body["review_status"] != "review" ||
		pvProject.body["current_revision"] != float64(0) || pvProject.body["stale"] != false {
		t.Fatalf("project preview: %d %s", pvProject.code, pvProject.raw)
	}
	if proposed := pvProject.body["proposed"].(map[string]any)["roadmap"].(map[string]any); proposed["goal"] != "Walk on rough terrain from text commands." {
		t.Fatalf("project preview doc: %v", proposed)
	}
	pvLine := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+lineRun+"&scope=line:alpha", nil, owner)
	if pvLine.code != 200 || pvLine.body["scope"] != "line:branch:alpha" ||
		pvLine.body["proposed"].(map[string]any)["roadmap"].(map[string]any)["points"] == nil {
		t.Fatalf("line preview by raw scope: %d %s", pvLine.code, pvLine.raw)
	}
	if badPv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+lineRun+"&scope=topic:T-9999", nil, owner); badPv.code != 404 {
		t.Fatalf("unknown scope preview: %d %s", badPv.code, badPv.raw)
	}
	// Generic unit done / meta tampering are refused on unapplied proposal cards.
	if r := gpuCall(t, app, "PATCH", "/api/units/"+unit1, map[string]any{"status": "done"}, owner); r.code != 409 || r.errCode() != "ROADMAP_USE_ACCEPT_CARD" {
		t.Fatalf("human generic done on roadmap card: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+unit1, map[string]any{"status": "done"}, agent); r.code != 409 || r.errCode() != "ROADMAP_USE_ACCEPT_CARD" {
		t.Fatalf("agent generic done on roadmap card: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", "/api/units/"+unit1, map[string]any{"meta": map[string]any{"roadmap_proposal": map[string]any{"run": "sr_fake"}}}, owner); r.code != 409 || r.errCode() != "ROADMAP_USE_ACCEPT_CARD" {
		t.Fatalf("meta tamper on roadmap card: %d %s", r.code, r.raw)
	}
	// Send-back is allowed and retires the proposal.
	if r := gpuCall(t, app, "PATCH", "/api/units/"+unit1, map[string]any{"status": "active"}, owner); r.code != 200 {
		t.Fatalf("send back roadmap card: %d %s", r.code, r.raw)
	}
	afterBack := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	if findRunByID(afterBack.body, run1) != nil {
		t.Fatalf("sent-back proposal still listed as pending: %s", afterBack.raw)
	}
	if pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+run1, nil, owner); pv.code != 200 ||
		pv.body["review_status"] == "review" || pv.body["review_status"] == nil || pv.body["applied_at"] != nil {
		t.Fatalf("sent-back preview should be retired: %s", pv.raw)
	}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": run1, "unit": unit1}, owner); r.code != 409 || r.errCode() != "ROADMAP_SUPERSEDED" {
		t.Fatalf("accept sent-back proposal: %d %s", r.code, r.raw)
	}
	// Archive also rejects a pending proposal card.
	if r := gpuCall(t, app, "POST", "/api/units/"+lineUnit+"/archive", map[string]any{}, owner); r.code != 200 {
		t.Fatalf("archive roadmap card: %d %s", r.code, r.raw)
	}
	if pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+lineRun, nil, owner); pv.code != 200 || pv.body["review_status"] == "review" {
		t.Fatalf("archived preview should be retired: %s", pv.raw)
	}
}

// T-0866: only a real human surface may accept a roadmap proposal: personal
// agent tokens, server/session agent tokens, task read tokens, MCP synthetic
// tokens, Assistant in-process dispatch, plain loopback scripts and read-only
// phones are all refused; a browser/local-window session and a full paired
// phone are allowed.
func TestRoadmapHumanConfirmGuardMatrix(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Guard goal", "core", "核心能力", "p1", "完成里程碑", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	useProjectKey(t, app, owner, "project-test-value")
	_, runID, reviewUID := runRoadmapSuggestSchedule(t, app, owner, proposals)
	acceptBody := map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}

	// Personal arka_ token: both schedule routes reject it, and the human
	// confirm guard itself sees a token.
	tok := issueTestToken(t, app, "owner")
	personal := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Project": projectID}
	if r := gpuCall(t, app, "POST", agentSchedulesPath, acceptBody, personal); r.code != 403 || r.errCode() != "AGENT_TOKEN_FORBIDDEN" {
		t.Fatalf("personal token agent schedule accept: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", schedulesPath, acceptBody, personal); r.code == 200 {
		t.Fatalf("personal token project schedule accept succeeded: %d %s", r.code, r.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.body["revision"] != float64(0) {
		t.Fatalf("personal token changed roadmap: %s", rm.raw)
	}

	// Direct guard matrix.
	localApp, _ := localGPUApp(t)
	req := func() *reqCtx {
		r := httptest.NewRequest("POST", schedulesPath, nil)
		r.Host = "127.0.0.1:8765"
		r.RemoteAddr = "127.0.0.1:50000"
		return &reqCtx{app: app, ctx: context.Background(), r: r}
	}
	sess := &auth.Session{Username: "owner"}
	fullPhone := &mobile.Session{Permission: "full"}
	roPhone := &mobile.Session{Permission: "read_only"}
	cases := []struct {
		name    string
		rc      *reqCtx
		wantErr string
	}{
		{"personal token", func() *reqCtx { c := req(); c.token = &personalToken{}; return c }(), "AGENT_TOKEN_FORBIDDEN"},
		{"server agent token", func() *reqCtx {
			c := req()
			c.r.Header.Set("Authorization", "Bearer "+app.AgentToken())
			return c
		}(), "AGENT_TOKEN_FORBIDDEN"},
		{"task read token", func() *reqCtx {
			c := req()
			c.r.Header.Set("X-ARK-Read-Token", "task-token")
			return c
		}(), "AGENT_TOKEN_FORBIDDEN"},
		{"task session", func() *reqCtx { c := req(); c.task = &sessions.Session{}; return c }(), "AGENT_TOKEN_FORBIDDEN"},
		{"assistant dispatch with session", func() *reqCtx {
			c := req()
			c.session = sess
			c.assistantDispatch = &assistantDispatchState{session: sess, user: "owner"}
			return c
		}(), "HUMAN_CONFIRM_REQUIRED"},
		{"read only phone", func() *reqCtx { c := req(); c.mobileSession = roPhone; return c }(), "HUMAN_CONFIRM_REQUIRED"},
		{"loopback script", func() *reqCtx { c := req(); c.app = localApp; return c }(), "HUMAN_CONFIRM_REQUIRED"},
		{"browser session", func() *reqCtx { c := req(); c.session = sess; return c }(), ""},
		{"full phone", func() *reqCtx { c := req(); c.mobileSession = fullPhone; return c }(), ""},
	}
	for _, tc := range cases {
		err := tc.rc.requireHumanRoadmapConfirm()
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("%s: want allowed, got %v", tc.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: want %s, got allowed", tc.name, tc.wantErr)
			continue
		}
		if ae, ok := err.(*ApiError); !ok || ae.Code != tc.wantErr || ae.Status != 403 {
			t.Errorf("%s: want 403 %s, got %v", tc.name, tc.wantErr, err)
		}
	}
	// Loopback script cannot accept through the route either; the pending
	// proposal stays pending.
	if r := gpuCall(t, app, "POST", schedulesPath, acceptBody, nil); r.code == 200 {
		t.Fatalf("anonymous accept succeeded: %d %s", r.code, r.raw)
	}
	// Owner browser session succeeds.
	ap := gpuCall(t, app, "POST", schedulesPath, acceptBody, owner)
	if ap.code != 200 {
		t.Fatalf("owner accept: %d %s", ap.code, ap.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.body["revision"] != float64(1) {
		t.Fatalf("owner accept did not write roadmap: %s", rm.raw)
	}
}

// T-0866: local single-user mode allows the desktop/browser window markers
// (desktop gate or same-origin), but not a plain loopback script.
func TestRoadmapLocalBrowserRequired(t *testing.T) {
	app, _ := localGPUApp(t)
	agent := map[string]string{"Authorization": "Bearer " + app.AgentToken(), "X-Agent-Name": "local-agent"}
	seed := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "Seed"}, agent)
	if seed.code != 200 {
		t.Fatalf("seed: %d %s", seed.code, seed.raw)
	}
	seedUID := seed.body["unit"].(map[string]any)["uid"].(string)
	stage := gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{
		"base_revision": 0, "roadmap": roadmapDoc(roadmapPoint("p1", "2026-12-01", seedUID)),
	}, agent)
	if stage.code != 200 {
		t.Fatalf("stage: %d %s", stage.code, stage.raw)
	}
	runID, unitID := roadmapProposalID(t, stage.body)
	body := map[string]any{"action": "accept_roadmap", "run": runID, "unit": unitID}
	if r := gpuCall(t, app, "POST", schedulesPath, body, nil); r.code != 403 || r.errCode() != "HUMAN_CONFIRM_REQUIRED" {
		t.Fatalf("plain loopback script accept: %d %s", r.code, r.raw)
	}
	browser := map[string]string{"Sec-Fetch-Site": "same-origin"}
	if r := gpuCall(t, app, "POST", schedulesPath, body, browser); r.code != 200 {
		t.Fatalf("local browser accept: %d %s", r.code, r.raw)
	}
}

// T-0866: Assistant policy denies accept_roadmap/apply_roadmap on all
// schedule routes and keeps POST /api/agent/v1/roadmap Tier 3; the bridge
// refuses them even in full_access while propose_roadmap stages under
// source_kind "assistant".
func TestRoadmapAssistantPolicyBridgeAndAutoApprove(t *testing.T) {
	for _, path := range []string{"/api/project/schedules", "/api/schedules", "/api/agent/v1/schedules"} {
		for _, action := range []string{"accept_roadmap", "apply_roadmap"} {
			if got := routeSafetyTierWithBody("POST", path, pyjson.NewObject("action", action)); got != Tier3Deny {
				t.Errorf("assistant policy POST %s %s = %v, want Tier3Deny", path, action, got)
			}
		}
		if got := routeSafetyTierWithBody("POST", path, pyjson.NewObject("action", "save")); got != Tier2Confirm && path != "/api/agent/v1/schedules" {
			t.Errorf("assistant policy POST %s save = %v, want Tier2Confirm", path, got)
		}
	}
	if got := routeSafetyTierWithBody("POST", "/api/agent/v1/roadmap", pyjson.NewObject("base_revision", int64(0))); got != Tier3Deny {
		t.Errorf("assistant policy POST /api/agent/v1/roadmap = %v, want Tier3Deny", got)
	}

	app, projectID := authDesktopApp(t)
	app.Bind("0.0.0.0", 8765)
	setIsolation(t, app, map[string]any{"enforced": false})
	ownerHdr := withProject(sessionCookie(app, "owner"), projectID)
	seedUID := createScheduleTestUnit(t, app, ownerHdr, map[string]any{"type": "task", "title": "Seed"})
	setPersonalPermissionMode(t, app, ownerHdr, "full_access")
	ctx := context.Background()
	p, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil || p == nil {
		t.Fatalf("project: %v", err)
	}
	ownerRC := &reqCtx{app: app, ctx: ctx, user: "owner", project: p, resolved: true,
		r: httptest.NewRequest("POST", "/api/chat", nil)}
	bridge := ownerRC.assistantAPIBridge(ctx, p)
	rb, _ := bridge.(chat.RoadmapProposalBridge)
	if rb == nil {
		t.Fatal("assistant bridge lacks RoadmapProposalBridge")
	}
	doc := pyjson.NewObject(
		"goal", "Assistant proposal",
		"lanes", []any{pyjson.NewObject("id", "core", "name", "Core", "question", "Q", "now", "N", "next", "X")},
		"points", []any{pyjson.NewObject(
			"id", "p1", "lane", "core", "branch", int64(0), "date", "2026-12-19",
			"kind", "ok", "label", "Point", "note", "", "sources", []any{seedUID}, "from", []any{},
		)},
	)
	req := chat.RoadmapProposalReq{BaseRevision: 0, Roadmap: doc, Summary: "assistant proposal summary"}
	res, err := rb.ProposeRoadmap(ctx, req)
	if err != nil || pyjson.Truthy(res.Value("ok")) != true || pyjson.Truthy(res.Value("proposed")) != true {
		t.Fatalf("assistant propose roadmap: %v %v", err, res)
	}
	runID, unitID := pyjson.Str(res.Value("run")), pyjson.Str(res.Value("review_unit"))
	if !strings.HasPrefix(runID, "sr_") || unitID == "" || pyjson.Str(res.Value("deep_link")) != "#/map?roadmap=1&proposal="+runID {
		t.Fatalf("assistant proposal reply: %v", res)
	}
	prop, ok, _ := p.Store.GetRoadmapProposal(ctx, runID)
	if !ok || prop.SourceKind != store.RoadmapSourceAssistant || prop.SourceID != "owner" {
		t.Fatalf("stored assistant proposal: %v", prop)
	}
	if rm, _ := p.Store.ScopedRoadmap(ctx, ""); rm.Value("revision") != int64(0) {
		t.Fatalf("assistant staging wrote roadmap: %v", rm)
	}
	// Assistant accept attempts remain unconditionally blocked even in full_access.
	acceptRes, _, _ := bridge.CallAPI(ctx, chat.APICallReq{Method: "POST", Path: "/api/project/schedules",
		Body: pyjson.NewObject("action", "accept_roadmap", "run", runID, "unit", unitID)})
	if pyjson.Truthy(acceptRes.Value("ok")) || pyjson.Str(acceptRes.Value("code")) != "FORBIDDEN_TIER3" {
		t.Fatalf("full_access assistant accept_roadmap must be Tier3: %v", acceptRes)
	}
	agentRes, _, _ := bridge.CallAPI(ctx, chat.APICallReq{Method: "POST", Path: "/api/agent/v1/roadmap",
		Body: pyjson.NewObject("base_revision", int64(0), "roadmap", req.Roadmap)})
	if pyjson.Truthy(agentRes.Value("ok")) || pyjson.Str(agentRes.Value("code")) != "FORBIDDEN_TIER3" {
		t.Fatalf("assistant /api/agent/v1/roadmap must be Tier3: %v", agentRes)
	}
	if propAfter, _, _ := p.Store.GetRoadmapProposal(ctx, runID); propAfter.Status != store.RoadmapStatusPending {
		t.Fatalf("assistant accept attempt changed proposal: %v", propAfter.Status)
	}
	// Read-only mode cannot call propose_roadmap.
	setPersonalPermissionMode(t, app, ownerHdr, "read_only")
	roRes, err := rb.ProposeRoadmap(ctx, req)
	if err != nil || pyjson.Truthy(roRes.Value("ok")) || pyjson.Str(roRes.Value("code")) != chat.CodePermissionModeDenied {
		t.Fatalf("read_only propose_roadmap: %v %v", err, roRes)
	}

	// Auto-approval candidate carries the roadmap flag and hard redline; the
	// needs-review hook skips roadmap proposal units entirely.
	unit, _ := p.Store.GetUnit(ctx, unitID)
	if unit == nil {
		t.Fatalf("proposal unit missing")
	}
	cand, waiting, err := app.buildAutoApproveCandidate(ctx, p, "unit", unitID, autoapprove.DefaultConfig())
	if err != nil || !waiting || !cand.IsRoadmapProposal {
		t.Fatalf("auto-approve candidate: waiting=%v flag=%v err=%v", waiting, cand.IsRoadmapProposal, err)
	}
	foundRedline := false
	for _, code := range autoapprove.CheckRedlines(cand) {
		if code == autoapprove.RedlineRoadmapProposal {
			foundRedline = true
		}
	}
	if !foundRedline {
		t.Fatalf("CheckRedlines missing %s: %v", autoapprove.RedlineRoadmapProposal, autoapprove.CheckRedlines(cand))
	}
	app.onUnitNeedsReview(p, unit, "owner")
	app.AutoApprove.mu.Lock()
	defer app.AutoApprove.mu.Unlock()
	for k := range app.AutoApprove.debounce {
		if strings.Contains(k, unitID) {
			t.Fatalf("onUnitNeedsReview scheduled auto-approval for roadmap unit: %s", k)
		}
	}
}

// T-0866: repeated schedule runs for the same task+scope update the older
// pending card in place (same sr_ id/review unit) while keeping run history.
func TestRoadmapScheduleDedupInPlace(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed"})
	var goal = "Dedup goal one"
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		doc := roadmapTestDoc(goal, "core", "核心能力", "p1", "完成里程碑", seedUID)
		return &chat.ScheduledResult{Message: "建议更新路线图。", Steps: 1, Proposals: []any{
			pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "roadmap", doc)),
		}}, nil
	})
	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": tpl.Name, "prompt": tpl.Prompt, "template": tpl.ID, "mode": "suggest", "enabled": true,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1},
	}}, owner)
	taskID := save.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run 1: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)
	list1 := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	var run1, unit1 string
	for _, raw := range list1.body["runs"].([]any) {
		r := raw.(map[string]any)
		if r["task"] == taskID && r["mode"] == "suggest" && r["can_apply_roadmap"] == true {
			run1, unit1 = fmt.Sprint(r["id"]), fmt.Sprint(r["review"])
		}
	}
	if run1 == "" || unit1 == "" {
		t.Fatalf("first pending roadmap run missing: %s", list1.raw)
	}
	goal = "Dedup goal two"
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run 2: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)
	list2 := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	pendingCount := 0
	for _, raw := range list2.body["runs"].([]any) {
		r := raw.(map[string]any)
		if r["mode"] == "suggest" && r["status"] == "ok" && r["can_apply_roadmap"] == true && r["applied_at"] == nil && fmt.Sprint(r["review"]) != "" {
			pendingCount++
			if fmt.Sprint(r["id"]) != run1 || fmt.Sprint(r["review"]) != unit1 {
				t.Fatalf("dedup pending run changed id/unit: %v", r)
			}
		}
	}
	if pendingCount != 1 {
		t.Fatalf("expected one pending roadmap card after repeat run, got %d: %s", pendingCount, list2.raw)
	}
	pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+run1, nil, owner)
	if pv.code != 200 || pv.body["proposed"].(map[string]any)["roadmap"].(map[string]any)["goal"] != "Dedup goal two" {
		t.Fatalf("preview after in-place update: %d %s", pv.code, pv.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.body["revision"] != float64(0) {
		t.Fatalf("repeat runs wrote live roadmap: %s", rm.raw)
	}
}

// T-0866: a schedule run with several roadmap scopes uses one run-level card
// and one atomic accept; preview supports ?scope= on the stored scopes_json.
func TestRoadmapScheduleMultiScopePreviewAndAccept(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed"})
	lineSeed := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Line seed", "tags": []any{"branch:alpha"}})
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		projectDoc := roadmapTestDoc("Multi project", "core", "核心能力", "p1", "项目点", seedUID)
		lineDoc := roadmapTestDoc("Multi line", "line", "支线", "l1", "支线点", lineSeed)
		return &chat.ScheduledResult{Message: "两项建议。", Steps: 1, Proposals: []any{
			pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "roadmap", projectDoc)),
			pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "scope", "line:alpha", "roadmap", lineDoc)),
		}}, nil
	})
	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": tpl.Name, "prompt": tpl.Prompt, "template": tpl.ID, "mode": "suggest", "enabled": true,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1},
	}}, owner)
	taskID := save.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, owner); r.code != 200 {
		t.Fatalf("run: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, taskID)
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	var runID, unitID string
	for _, raw := range list.body["runs"].([]any) {
		r := raw.(map[string]any)
		if r["task"] == taskID && r["mode"] == "suggest" && r["can_apply_roadmap"] == true {
			runID, unitID = fmt.Sprint(r["id"]), fmt.Sprint(r["review"])
		}
	}
	if runID == "" || unitID == "" {
		t.Fatalf("multi-scope pending run missing: %s", list.raw)
	}
	unit := gpuCall(t, app, "GET", "/api/units/"+unitID, nil, owner)
	meta, _ := unit.body["unit"].(map[string]any)["meta"].(map[string]any)["roadmap_proposal"].(map[string]any)
	if meta == nil || meta["run"] != runID || len(meta["scopes"].([]any)) != 2 {
		t.Fatalf("multi-scope meta: %s", unit.raw)
	}
	projectPv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, owner)
	if projectPv.code != 200 || projectPv.body["scope"] != "" || len(projectPv.body["scopes"].([]any)) != 2 {
		t.Fatalf("multi-scope project preview: %d %s", projectPv.code, projectPv.raw)
	}
	linePv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID+"&scope=line:alpha", nil, owner)
	if linePv.code != 200 || linePv.body["scope"] != "line:branch:alpha" ||
		linePv.body["proposed"].(map[string]any)["roadmap"].(map[string]any)["goal"] != "Multi line" {
		t.Fatalf("multi-scope line preview: %d %s", linePv.code, linePv.raw)
	}
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": unitID}, owner)
	if ap.code != 200 {
		t.Fatalf("multi-scope accept: %d %s", ap.code, ap.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.code != 200 ||
		rm.body["roadmap"].(map[string]any)["goal"] != "Multi project" {
		t.Fatalf("multi-scope project roadmap: %s", rm.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap?scope=line:branch:alpha", nil, owner); rm.code != 200 ||
		rm.body["own"] != true || rm.body["roadmap"].(map[string]any)["goal"] != "Multi line" {
		t.Fatalf("multi-scope line roadmap: %s", rm.raw)
	}
}

// T-0866: legacy schedules.json pending runs are idempotently backfilled into
// roadmap_proposals and keep working through preview and human acceptance.
func TestRoadmapLegacyPendingRunBackfillAndAccept(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Legacy seed"})
	doc := roadmapTestDoc("Legacy backfilled goal", "core", "核心能力", "p1", "旧点", seedUID)
	unitRes := gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "artifact", "title": "Legacy roadmap card", "status": "review",
		"review_note": "看 [建议的改动](#changes)：旧版路线图建议尚未写入，请到地图路线图页确认。",
		"body":        "## 建议的改动 {#changes}\n\n旧建议。\n",
		"meta": map[string]any{"roadmap_proposal": map[string]any{"run": "sr_legacy000009", "task": "st_legacy",
			"scope": "", "base_revision": 0}},
	}, owner)
	if unitRes.code != 200 {
		t.Fatalf("legacy unit: %d %s", unitRes.code, unitRes.raw)
	}
	unitUID := unitRes.body["unit"].(map[string]any)["uid"].(string)
	p := app.nudgeProject(context.Background(), projectID)
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		f.Runs = append(f.Runs, schedules.Run{ID: "sr_legacy000009", Task: "st_legacy", Name: "Legacy task",
			Trigger: "schedule", Mode: "suggest", Status: "ok", StartedAt: "2026-12-19T00:00:00Z",
			FinishedAt: "2026-12-19T00:01:00Z", Review: unitUID, CanApplyRoadmap: true,
			ProposalSummary: "legacy summary", Proposals: 1})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saveRunProposals(p.Path, "sr_legacy000009", []any{
		pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "roadmap", doc)),
	})
	// GET schedules backfills and lists the legacy run as a synthetic pending run.
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	run := findRunByID(list.body, "sr_legacy000009")
	if run == nil || run["mode"] != "suggest" || run["can_apply_roadmap"] != true || run["review"] != unitUID {
		t.Fatalf("legacy pending run after backfill: %s", list.raw)
	}
	if prop, ok, _ := p.Store.GetRoadmapProposal(context.Background(), "sr_legacy000009"); !ok || prop.SourceKind != store.RoadmapSourceSchedule {
		t.Fatalf("legacy proposal not backfilled: %v", prop)
	}
	pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run=sr_legacy000009", nil, owner)
	if pv.code != 200 || pv.body["task"] != "st_legacy" || pv.body["task_name"] != "Legacy task" ||
		pv.body["proposed"].(map[string]any)["roadmap"].(map[string]any)["goal"] != "Legacy backfilled goal" {
		t.Fatalf("legacy preview: %d %s", pv.code, pv.raw)
	}
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": "sr_legacy000009", "unit": unitUID}, owner)
	if ap.code != 200 {
		t.Fatalf("legacy accept: %d %s", ap.code, ap.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.body["revision"] != float64(1) ||
		rm.body["roadmap"].(map[string]any)["goal"] != "Legacy backfilled goal" {
		t.Fatalf("roadmap after legacy accept: %s", rm.raw)
	}
	if u := gpuCall(t, app, "GET", "/api/units/"+unitUID, nil, owner); u.body["unit"].(map[string]any)["status"] != "done" {
		t.Fatalf("legacy review unit not closed: %s", u.raw)
	}
}

// T-0866: the interactive Assistant exposes get_roadmap + propose_roadmap,
// stages an assistant proposal card and returns the Map > Roadmap deep link
// without changing the live roadmap; POST /api/agent/v1/roadmap stays denied.
func TestAssistantRoadmapToolsEndToEnd(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ownerHdr := withProject(sessionCookie(app, "owner"), projectID)
	seedUID := createScheduleTestUnit(t, app, ownerHdr, map[string]any{"type": "task", "title": "Seed"})
	setPersonalPermissionMode(t, app, ownerHdr, "read_write")
	call := func(points ...any) map[string]any {
		return roadmapDoc(points...)
	}
	model, _ := scopeModel(t, []scriptedCall{
		{"get_roadmap", map[string]any{}},
		{"propose_roadmap", map[string]any{
			"base_revision": 0,
			"summary":       "assistant end-to-end proposal",
			"roadmap":       call(roadmapPoint("p1", "2026-12-01", seedUID)),
		}},
		{"ark_api_call", map[string]any{"method": "POST", "path": "/api/agent/v1/roadmap",
			"body": map[string]any{"base_revision": 0, "roadmap": call(roadmapPoint("p1", "2026-12-01", seedUID))}}},
	})
	scopeModelEnv(t, model.URL)
	tools := chatTools(t, app, ownerHdr)
	if len(tools) != 3 {
		t.Fatalf("expected 3 assistant tool calls, got %d: %v", len(tools), tools)
	}
	if r := toolResult(tools[0]); r["ok"] != true || r["data"].(map[string]any)["revision"] != float64(0) {
		t.Fatalf("get_roadmap result: %v", r)
	}
	propose := toolResult(tools[1])
	if propose["ok"] != true || propose["proposed"] != true {
		t.Fatalf("propose_roadmap result: %v", propose)
	}
	runID := fmt.Sprint(propose["run"])
	if runID == "" || propose["deep_link"] != "#/map?roadmap=1&proposal="+runID || propose["review_unit"] == "" {
		t.Fatalf("propose_roadmap deep link fields: %v", propose)
	}
	if r := toolResult(tools[2]); r["ok"] != false || r["code"] != "FORBIDDEN_TIER3" {
		t.Fatalf("assistant ark_api_call POST /api/agent/v1/roadmap: %v", r)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, ownerHdr); rm.code != 200 || rm.body["revision"] != float64(0) {
		t.Fatalf("assistant proposals must not change live roadmap: %s", rm.raw)
	}
	list := gpuCall(t, app, "GET", schedulesPath, nil, ownerHdr)
	run := findRunByID(list.body, runID)
	if run == nil || run["mode"] != "suggest" || run["can_apply_roadmap"] != true || run["review"] == "" {
		t.Fatalf("assistant proposal missing from schedules runs: %s", list.raw)
	}
	pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, ownerHdr)
	if pv.code != 200 || pv.body["source_kind"] != store.RoadmapSourceAssistant ||
		pv.body["proposed"].(map[string]any)["base_revision"] != float64(0) {
		t.Fatalf("assistant proposal preview: %d %s", pv.code, pv.raw)
	}
	prop, ok, _ := app.nudgeProject(context.Background(), projectID).Store.GetRoadmapProposal(context.Background(), runID)
	if !ok || prop.SourceKind != store.RoadmapSourceAssistant {
		t.Fatalf("assistant proposal source: %v", prop)
	}
}

// T-0881: accepting a pending roadmap proposal automatically supersedes other
// pending proposals targeting the same scope (and retires their review units)
// while leaving other-scope proposals pending; preview always reports source_kind.
func TestRoadmapProposalAcceptSupersedesCompetingAndReportsSourceKind(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed"})
	branchSeed := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Alpha seed", "tags": []any{"branch:alpha"}})

	// Proposal A: schedule run for project scope "".
	schedDoc := roadmapTestDoc("Schedule accepted goal", "core", "核心能力", "p1", "里程碑", seedUID)
	_, runA, unitA := runRoadmapSuggestSchedule(t, app, owner, []any{
		pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "roadmap", schedDoc)),
	})

	// Proposal B (same scope "") and Proposal C (other scope "line:alpha") from an agent session.
	tok := issueTestToken(t, app, "owner")
	agent := map[string]string{
		"Authorization": "Bearer " + tok, "X-ARK-Project": projectID,
		"X-ARK-Agent-Session": "s_20261221roadmap",
	}
	rB := gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{
		"base_revision": 0, "scope": "", "roadmap": roadmapDoc(roadmapPoint("b1", "2026-12-01", seedUID)),
	}, agent)
	if rB.code != 200 {
		t.Fatalf("stage agent proposal B: %d %s", rB.code, rB.raw)
	}
	runB, unitB := roadmapProposalID(t, rB.body)
	rC := gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{
		"base_revision": 0, "scope": "line:alpha", "roadmap": roadmapDoc(roadmapPoint("c1", "2026-12-01", branchSeed)),
	}, agent)
	if rC.code != 200 {
		t.Fatalf("stage agent proposal C: %d %s", rC.code, rC.raw)
	}
	runC, unitC := roadmapProposalID(t, rC.body)

	// Preview exposes exact source_kind for schedule and agent proposals.
	pvA := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runA, nil, owner)
	if pvA.code != 200 || pvA.body["source_kind"] != store.RoadmapSourceSchedule {
		t.Fatalf("schedule preview source_kind: %d %s", pvA.code, pvA.raw)
	}
	pvB := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runB, nil, owner)
	if pvB.code != 200 || pvB.body["source_kind"] != store.RoadmapSourceAgent {
		t.Fatalf("agent preview source_kind: %d %s", pvB.code, pvB.raw)
	}

	// Accept A: B (same scope "") is auto-superseded and retired; C (other scope) stays pending.
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runA, "unit": unitA}, owner)
	if ap.code != 200 {
		t.Fatalf("accept A: %d %s", ap.code, ap.raw)
	}
	p := app.nudgeProject(context.Background(), projectID)
	propB, ok, _ := p.Store.GetRoadmapProposal(context.Background(), runB)
	if !ok || propB.Status != store.RoadmapStatusSuperseded {
		t.Fatalf("competing proposal B status = %+v, want superseded", propB)
	}
	propC, ok, _ := p.Store.GetRoadmapProposal(context.Background(), runC)
	if !ok || propC.Status != store.RoadmapStatusPending {
		t.Fatalf("different-scope proposal C status = %+v, want pending", propC)
	}
	if uB := gpuCall(t, app, "GET", "/api/units/"+unitB, nil, owner); uB.code != 200 ||
		uB.body["unit"].(map[string]any)["status"] != "archived" {
		t.Fatalf("competing unit B should be retired from review: %d %s", uB.code, uB.raw)
	}
	if uC := gpuCall(t, app, "GET", "/api/units/"+unitC, nil, owner); uC.code != 200 ||
		uC.body["unit"].(map[string]any)["status"] != "review" {
		t.Fatalf("other-scope unit C should remain in review: %d %s", uC.code, uC.raw)
	}
	list := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	if findRunByID(list.body, runB) != nil {
		t.Fatalf("superseded proposal B still listed as pending run: %s", list.raw)
	}
	if findRunByID(list.body, runC) == nil {
		t.Fatalf("other-scope proposal C missing from pending runs: %s", list.raw)
	}
	pvBAfter := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runB, nil, owner)
	if pvBAfter.code != 200 || pvBAfter.body["review_status"] != store.RoadmapStatusSuperseded {
		t.Fatalf("superseded preview B should report review_status=superseded: %d %s", pvBAfter.code, pvBAfter.raw)
	}
	if rej := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runB, "unit": unitB}, owner); rej.code != 409 || rej.errCode() != "ROADMAP_SUPERSEDED" {
		t.Fatalf("accepting superseded proposal B should fail 409 ROADMAP_SUPERSEDED: %d %s", rej.code, rej.raw)
	}
}
