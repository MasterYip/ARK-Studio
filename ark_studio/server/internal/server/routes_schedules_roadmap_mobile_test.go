// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// T-0822: a paired full-access phone can accept a roadmap suggestion (it only
// needs edit_graph), while D-0366 still blocks other schedule mutations.
func TestPhoneAcceptsRoadmapSuggestionOnly(t *testing.T) {
	app, projectID := authDesktopApp(t)
	app.Bind("0.0.0.0", 8765)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	seedUID := createScheduleTestUnit(t, app, owner, map[string]any{"type": "task", "title": "Seed milestone"})
	doc := roadmapTestDoc("Phone accepts v2.5", "core", "核心能力", "p1", "完成里程碑", seedUID)
	proposals := []any{pyjson.NewObject("op", "save_roadmap", "args",
		pyjson.NewObject("base_revision", int64(0), "roadmap", doc))}
	_, runID, reviewUID := runRoadmapSuggestSchedule(t, app, owner, proposals)

	token, _ := pairPhone(t, app, "owner", projectID, "full")
	phone := mobileHeader(token)
	phone["X-ARK-Project"] = projectID
	if pv := gpuCall(t, app, "GET", schedulesPath+"?action=roadmap_preview&run="+runID, nil, phone); pv.code != 200 {
		t.Fatalf("phone roadmap_preview: %d %s", pv.code, pv.raw)
	}
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": runID, "unit": reviewUID}, phone)
	if ap.code != 200 {
		t.Fatalf("phone accept_roadmap: %d %s", ap.code, ap.raw)
	}
	if rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner); rm.code != 200 ||
		rm.body["roadmap"].(map[string]any)["goal"] != "Phone accepts v2.5" {
		t.Fatalf("roadmap not written by phone accept: %d %s", rm.code, rm.raw)
	}
	if u := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner); u.code != 200 ||
		u.body["unit"].(map[string]any)["status"] != "done" {
		t.Fatalf("review unit not closed by phone accept: %d %s", u.code, u.raw)
	}
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{"name": "nope"}}, phone)
	if save.code != 403 || save.errCode() != codeCapabilityForbidden {
		t.Fatalf("D-0366 mobile schedule save should stay 403: %d %s", save.code, save.raw)
	}
}
