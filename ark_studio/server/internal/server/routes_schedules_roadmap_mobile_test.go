// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/schedules"
)

// T-0822 + D-0814:
//   - A paired full phone of a project admin retains manage_project on
//     /api/project/schedules (can_edit=true, can save/run/delete/accept_roadmap).
//   - A paired full phone of a write-only collaborator (edit_graph, no
//     manage_project) can accept a roadmap suggestion (T-0822), while
//     save/run stay 403 CAPABILITY_FORBIDDEN.
//   - A read-only paired phone and a write-scoped personal agent token stay
//     blocked from mutating or running schedules.
func TestPhoneSchedulesPermissionsD0814(t *testing.T) {
	app, projectID := authDesktopApp(t)
	app.Bind("0.0.0.0", 8765)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	grant(t, app, projectID, "ana", "write")
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Phone accepts v2.5", "core", "核心能力", "p1", "完成里程碑", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	taskID, runID, reviewUID := runRoadmapSuggestSchedule(t, app, owner, proposals)

	// 1. Write-only collaborator's full phone: can accept_roadmap (T-0822),
	//    cannot save or run schedules (no manage_project).
	anaTok, _ := pairPhone(t, app, "ana", projectID, "full")
	anaPhone := mobileHeader(anaTok)
	anaPhone["X-ARK-Project"] = projectID
	if getAna := gpuCall(t, app, "GET", schedulesPath, nil, anaPhone); getAna.code != 200 || getAna.body["can_edit"] != false {
		t.Fatalf("write-only phone GET schedules expected can_edit=false: %d %s", getAna.code, getAna.raw)
	}
	if pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, anaPhone); pv.code != 200 {
		t.Fatalf("phone roadmap_preview: %d %s", pv.code, pv.raw)
	}
	if ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, anaPhone); ap.code != 200 {
		t.Fatalf("write-only phone accept_roadmap: %d %s", ap.code, ap.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.code != 200 ||
		rm.body["roadmap"].(map[string]any)["goal"] != "Phone accepts v2.5" {
		t.Fatalf("roadmap not written by phone accept: %d %s", rm.code, rm.raw)
	}
	if u := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner); u.code != 200 ||
		u.body["unit"].(map[string]any)["status"] != "done" {
		t.Fatalf("review unit not closed by phone accept: %d %s", u.code, u.raw)
	}
	if save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{"name": "nope"}}, anaPhone); save.code != 403 || save.errCode() != codeCapabilityForbidden {
		t.Fatalf("write-only phone schedule save should stay 403: %d %s", save.code, save.raw)
	}
	if runDenied := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, anaPhone); runDenied.code != 403 || runDenied.errCode() != codeCapabilityForbidden {
		t.Fatalf("write-only phone schedule run should stay 403: %d %s", runDenied.code, runDenied.raw)
	}

	// 2. Admin's full phone: can_edit=true, can run and save/delete schedules (D-0814).
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		return &chat.ScheduledResult{Message: "ok", Steps: 1, Tokens: 100}, nil
	})
	adminTok, _ := pairPhone(t, app, "owner", projectID, "full")
	adminPhone := mobileHeader(adminTok)
	adminPhone["X-ARK-Project"] = projectID
	if getAdmin := gpuCall(t, app, "GET", schedulesPath, nil, adminPhone); getAdmin.code != 200 || getAdmin.body["can_edit"] != true {
		t.Fatalf("admin full phone GET schedules expected can_edit=true: %d %s", getAdmin.code, getAdmin.raw)
	}
	if runOK := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, adminPhone); runOK.code != 200 || runOK.body["can_edit"] != true {
		t.Fatalf("admin full phone schedule run failed: %d %s", runOK.code, runOK.raw)
	}
	waitRun(t, app, owner, taskID)

	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	saveOK := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": "Phone schedule", "prompt": tpl.Prompt, "template": tpl.ID, "mode": "suggest", "enabled": false,
		"schedule": map[string]any{"kind": "daily", "at": "09:00"},
	}}, adminPhone)
	if saveOK.code != 200 {
		t.Fatalf("admin full phone schedule save failed: %d %s", saveOK.code, saveOK.raw)
	}

	// 3. Admin's read-only phone: can_edit=false and POST denied.
	roTok, _ := pairPhone(t, app, "owner", projectID, "read_only")
	roPhone := mobileHeader(roTok)
	roPhone["X-ARK-Project"] = projectID
	if getRO := gpuCall(t, app, "GET", schedulesPath, nil, roPhone); getRO.code != 200 || getRO.body["can_edit"] != false {
		t.Fatalf("read-only phone GET schedules expected can_edit=false: %d %s", getRO.code, getRO.raw)
	}
	if roRun := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": taskID}, roPhone); roRun.code != 403 {
		t.Fatalf("read-only phone schedule run should be 403: %d %s", roRun.code, roRun.raw)
	}

	// 4. Write-scoped personal agent token: still blocked from schedule run/save.
	pat := issueTestToken(t, app, "owner")
	patHdr := map[string]string{"Authorization": "Bearer " + pat, "X-ARK-Project": projectID}
	if patRun := gpuCall(t, app, "POST", agentSchedulesPath, map[string]any{"action": "run", "id": taskID}, patHdr); patRun.code != 403 || patRun.errCode() != codeCapabilityForbidden {
		t.Fatalf("write PAT schedule run should stay 403: %d %s", patRun.code, patRun.raw)
	}
}
