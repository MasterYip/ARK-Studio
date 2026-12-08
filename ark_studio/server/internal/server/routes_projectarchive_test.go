// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"testing"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

func listedArchived(t *testing.T, app *App, h map[string]string, projectID string) any {
	t.Helper()
	r := gpuCall(t, app, "GET", "/api/projects", nil, h)
	if r.code != 200 {
		t.Fatalf("projects: %d %s", r.code, r.raw)
	}
	for _, it := range r.body["projects"].([]any) {
		if p := it.(map[string]any); p["id"] == projectID {
			return p["archived"]
		}
	}
	t.Fatalf("project %s not listed", projectID)
	return nil
}

// Only project admins archive and unarchive; an archived project refuses
// every write with 409 PROJECT_ARCHIVED and keeps answering reads; both
// directions are audited; the project lists say archived.
func TestProjectArchiveRoutes(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projectID, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	owner := withProject(sessionCookie(app, "owner"), projectID)
	ana := withProject(sessionCookie(app, "ana"), projectID)
	vic := withProject(sessionCookie(app, "vic"), projectID)

	r := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Before"}, ana)
	if r.code != 200 {
		t.Fatalf("unit: %d %s", r.code, r.raw)
	}
	uid := r.body["unit"].(map[string]any)["uid"].(string)

	for name, h := range map[string]map[string]string{"writer": ana, "reader": vic} {
		if r := gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, h); r.code != 403 {
			t.Fatalf("%s archives: %d %s", name, r.code, r.raw)
		}
	}
	if listedArchived(t, app, owner, projectID) != nil {
		t.Fatal("listed as archived before archiving")
	}
	r = gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, owner)
	if r.code != 200 || r.body["archived"] != true || r.body["changed"] != true {
		t.Fatalf("archive: %d %s", r.code, r.raw)
	}
	if s := r.body["summary"].(map[string]any); s["archived"] != true || s["archived_by"] != "owner" || s["archived_at"] == nil {
		t.Fatalf("summary: %v", s)
	}
	if listedArchived(t, app, ana, projectID) != true {
		t.Fatal("not listed as archived")
	}
	if r := gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, owner); r.code != 200 || r.body["changed"] != false {
		t.Fatalf("archive twice: %d %s", r.code, r.raw)
	}

	writes := []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/units", map[string]any{"type": "task", "title": "After"}},
		{"PATCH", "/api/units/" + uid, map[string]any{"title": "Renamed"}},
		{"POST", "/api/units/" + uid + "/comments", map[string]any{"body": "hello"}},
		{"POST", "/api/units/" + uid + "/archive", map[string]any{}},
		{"POST", "/api/links", map[string]any{"source": uid, "target": uid, "relation": "relates_to"}},
		{"PATCH", "/api/project", map[string]any{"name": "Other"}},
		{"PATCH", "/api/project/settings", map[string]any{"assistant": map[string]any{"model": "x"}}},
		{"POST", "/api/agent-sessions", map[string]any{"platform": "claude", "prompt": "hi"}},
		{"POST", "/api/agent/v1/units", map[string]any{"type": "note", "title": "Agent"}},
		{"POST", schedulesPath, map[string]any{"action": "delete", "id": "st_x"}},
		{"DELETE", "/api/chat", nil},
	}
	for _, w := range writes {
		for name, h := range map[string]map[string]string{"owner": owner, "writer": ana} {
			r := gpuCall(t, app, w.method, w.path, w.body, h)
			if r.code != 409 || r.errCode() != store.ArchivedCode {
				t.Fatalf("%s %s %s on an archived project: %d %s", name, w.method, w.path, r.code, r.raw)
			}
		}
	}
	// A reader still gets the access error, not the archive one.
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"title": "x"}, vic); r.code != 403 {
		t.Fatalf("reader write: %d %s", r.code, r.raw)
	}
	for _, path := range []string{"/api/units", "/api/units/" + uid, "/api/project", "/api/graph", "/api/bootstrap", "/api/units/" + uid + "/comments"} {
		for name, h := range map[string]map[string]string{"owner": owner, "writer": ana, "reader": vic} {
			if r := gpuCall(t, app, "GET", path, nil, h); r.code != 200 {
				t.Fatalf("%s reads %s: %d %s", name, path, r.code, r.raw)
			}
		}
	}
	r = gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana)
	if launch, _ := r.body["launch"].(map[string]any); r.code != 200 || launch["allowed"] != false || launch["code"] != store.ArchivedCode {
		t.Fatalf("launch state on an archived project: %d %s", r.code, r.raw)
	}
	// The store refuses new units too (the Inbox and other non-HTTP writers).
	p := app.nudgeProject(ctx, projectID)
	if _, err := p.Store.CreateUnit(ctx, pyjson.NewObject("title", "direct"), "human:test", store.Who{}); err == nil {
		t.Fatal("store created a unit in an archived project")
	}
	if app.inboxCanWrite(ctx, "owner", projectID) {
		t.Fatal("the Inbox may file into an archived project")
	}

	if r := gpuCall(t, app, "POST", projectUnarchivePath, map[string]any{}, ana); r.code != 403 {
		t.Fatalf("writer unarchives: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", projectUnarchivePath, map[string]any{}, owner)
	if r.code != 200 || r.body["archived"] != false || r.body["summary"].(map[string]any)["archived"] != nil {
		t.Fatalf("unarchive: %d %s", r.code, r.raw)
	}
	if listedArchived(t, app, owner, projectID) != nil {
		t.Fatal("still listed as archived")
	}
	if r := gpuCall(t, app, "PATCH", "/api/units/"+uid, map[string]any{"title": "Renamed"}, ana); r.code != 200 {
		t.Fatalf("write after unarchiving: %d %s", r.code, r.raw)
	}

	audit, err := app.Org.ListAudit(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, it := range audit {
		row := it.(*pyjson.Object)
		if a := pyjson.Str(row.Value("action")); (a == "project.archive" || a == "project.unarchive") && pyjson.Str(row.Value("project_id")) == projectID {
			actions = append(actions, a)
		}
	}
	if len(actions) != 2 || actions[0] != "project.unarchive" || actions[1] != "project.archive" {
		t.Fatalf("audit: %v", actions)
	}
}

// Local mode: the person at the computer archives; writes are refused.
func TestProjectArchiveLocal(t *testing.T) {
	app, _ := localGPUApp(t)
	r := gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, nil)
	if r.code != 200 || r.body["archived"] != true {
		t.Fatalf("archive: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"title": "x"}, nil); r.code != 409 || r.errCode() != store.ArchivedCode {
		t.Fatalf("write: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "GET", "/api/projects", nil, nil)
	found := false
	for _, it := range r.body["projects"].([]any) {
		found = found || it.(map[string]any)["archived"] == true
	}
	if !found {
		t.Fatalf("list: %s", r.raw)
	}
	if r := gpuCall(t, app, "POST", projectUnarchivePath, map[string]any{}, nil); r.code != 200 {
		t.Fatalf("unarchive: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/units", map[string]any{"title": "x"}, nil); r.code != 200 {
		t.Fatalf("write after unarchiving: %d %s", r.code, r.raw)
	}
}

// The scheduler runs nothing in an archived project.
func TestScheduleTickSkipsArchived(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	runs := make(chan string, 4)
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		runs <- req.Name
		return &chat.ScheduledResult{Message: "ok"}, nil
	})
	task := map[string]any{"name": "hourly", "prompt": "p", "mode": "apply", "schedule": map[string]any{"kind": "hours", "every": 1}, "enabled": true}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	id := r.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	p := app.nudgeProject(context.Background(), projectID)
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		f.State[id] = schedules.State{LastRunAt: time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "POST", projectArchivePath, map[string]any{}, owner); r.code != 200 {
		t.Fatalf("archive: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner); r.code != 409 || r.errCode() != store.ArchivedCode {
		t.Fatalf("manual run: %d %s", r.code, r.raw)
	}
	app.scheduleTick(context.Background(), false)
	time.Sleep(200 * time.Millisecond)
	if n := len(runs); n != 0 {
		t.Fatalf("%d runs in an archived project", n)
	}
	gpuCall(t, app, "POST", projectUnarchivePath, map[string]any{}, owner)
	app.scheduleTick(context.Background(), false)
	waitRun(t, app, owner, id)
	if n := len(runs); n != 1 {
		t.Fatalf("%d runs after unarchiving", n)
	}
}

// The writes an archived project still accepts.
func TestArchivedWriteAllowed(t *testing.T) {
	if archivedWriteAllowed("POST", "/api/units") || !archivedWriteAllowed("POST", "/api/agent-sessions/s1/stop") ||
		!archivedWriteAllowed("DELETE", "/api/project") || archivedWriteAllowed("DELETE", "/api/agent-sessions/s1") {
		t.Fatal("archivedWriteAllowed")
	}
}
