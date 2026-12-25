// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/schedules"
)

func stubScheduleRunner(t *testing.T, fn func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error)) {
	t.Helper()
	old := scheduleRunner
	scheduleRunner = fn
	t.Cleanup(func() { scheduleRunner = old })
}

// useProjectKey names DEEPSEEK_API_KEY as the project's Assistant key and
// sets it to value in the server environment.
func useProjectKey(t *testing.T, app *App, h map[string]string, value string) {
	t.Helper()
	t.Setenv("ARK_PROJECT_ASSISTANT_KEY_ENVS", "")
	t.Setenv("DEEPSEEK_API_KEY", value)
	r := gpuCall(t, app, "PATCH", "/api/project/settings", map[string]any{"assistant": map[string]any{"api_key_env": "DEEPSEEK_API_KEY"}}, h)
	if r.code != 200 {
		t.Fatalf("project assistant key: %d %s", r.code, r.raw)
	}
}

func waitRun(t *testing.T, app *App, h map[string]string, id string) map[string]any {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		r := gpuCall(t, app, "GET", schedulesPath, nil, h)
		for _, it := range r.body["tasks"].([]any) {
			task := it.(map[string]any)
			st, _ := task["state"].(map[string]any)
			if task["id"] == id && st["last_status"] != nil && st["running_since"] == nil {
				return task
			}
		}
	}
	t.Fatal("run did not finish")
	return nil
}

// Admins save and run tasks; readers only read; a dry run files its
// proposals as one review unit; a task never runs twice at once; a failed
// run is listed.
func TestSchedulesRoutes(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	vic := withProject(sessionCookie(app, "vic"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	release := make(chan struct{})
	var seen chat.ScheduledRequest
	var seenActor string
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		<-release
		seen, seenActor = req, env.Actor
		if req.Prompt == "fail" {
			return nil, errors.New("model said no")
		}
		return &chat.ScheduledResult{Message: "Proposed one tag.", Steps: 2, Tokens: 900, Touched: []string{"T-0001"},
			Proposals: []any{pyjson.NewObject("op", "add_tags", "args", pyjson.NewObject("ref", "T-0001", "tags", []any{"branch:x"}))}}, nil
	})
	// Only the single roadmap task is listed (off) until saved from its template.
	builtinIDs := func(body map[string]any) string {
		ids := []string{}
		for _, it := range body["builtin"].([]any) {
			ids = append(ids, it.(map[string]any)["id"].(string))
		}
		return strings.Join(ids, ",")
	}
	if got := builtinIDs(gpuCall(t, app, "GET", schedulesPath, nil, owner).body); got != schedules.RoadmapTemplate {
		t.Fatalf("builtin before saving: %q", got)
	}
	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	on := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{"name": tpl.Name, "prompt": tpl.Prompt,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1}, "mode": "suggest", "enabled": true, "template": tpl.ID}}, owner)
	if on.code != 200 || builtinIDs(on.body) != "" || len(on.body["tasks"].([]any)) != 1 {
		t.Fatalf("switch the roadmap task on: %d %s", on.code, on.raw)
	}
	// Legacy saved tasks referencing line-roadmaps remain editable without reintroducing a duplicate builtin.
	legacy := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{"name": "legacy line roadmap", "prompt": "keep",
		"schedule": map[string]any{"kind": "weekly", "at": "09:30", "weekday": 1}, "mode": "suggest", "enabled": false, "template": schedules.LineRoadmapTemplate}}, owner)
	if legacy.code != 200 || builtinIDs(legacy.body) != "" || len(legacy.body["tasks"].([]any)) != 2 {
		t.Fatalf("legacy line-roadmaps task save: %d %s", legacy.code, legacy.raw)
	}
	legacyID := legacy.body["tasks"].([]any)[1].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "delete", "id": legacyID}, owner); r.code != 200 || builtinIDs(r.body) != "" {
		t.Fatalf("delete legacy line-roadmaps task: %d %s", r.code, r.raw)
	}
	roadmapID := on.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "delete", "id": roadmapID}, owner); r.code != 200 || builtinIDs(r.body) != schedules.RoadmapTemplate {
		t.Fatalf("deleted roadmap task is listed again: %d %s", r.code, r.raw)
	}

	task := map[string]any{"name": "维护线标签", "prompt": "Tag units", "schedule": map[string]any{"kind": "daily", "at": "07:00"}, "enabled": true}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, vic); r.code != 403 {
		t.Fatalf("reader saves: %d %s", r.code, r.raw)
	}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	if r.code != 200 {
		t.Fatalf("save: %d %s", r.code, r.raw)
	}
	saved := r.body["tasks"].([]any)[0].(map[string]any)
	id := saved["id"].(string)
	if saved["owner"] != "owner" || saved["mode"] != "suggest" || saved["max_steps"] != float64(schedules.DefaultSteps) {
		t.Fatalf("saved: %v", saved)
	}
	if r := gpuCall(t, app, "GET", schedulesPath, nil, vic); r.code != 200 || len(r.body["tasks"].([]any)) != 1 || r.body["can_edit"] != false {
		t.Fatalf("reader list: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner); r.code != 200 {
		t.Fatalf("run: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner); r.code != 409 {
		t.Fatalf("second run while the first runs: %d %s", r.code, r.raw)
	}
	close(release)
	done := waitRun(t, app, owner, id)
	if done["state"].(map[string]any)["last_status"] != "ok" || !seen.Suggest || seenActor != scheduleActorPrefix+id {
		t.Fatalf("run: %v %+v %s", done, seen, seenActor)
	}
	runs := gpuCall(t, app, "GET", schedulesPath, nil, owner).body["runs"].([]any)
	run := runs[0].(map[string]any)
	review, _ := run["review"].(string)
	if run["status"] != "ok" || review == "" || run["proposals"] != float64(1) || run["trigger"] != "manual" {
		t.Fatalf("run log: %v", run)
	}
	unit := gpuCall(t, app, "GET", "/api/units/"+review, nil, owner)
	if u := unit.body["unit"].(map[string]any); u["status"] != "review" || u["type"] != "artifact" {
		t.Fatalf("review unit: %s", unit.raw)
	}
	if tr := gpuCall(t, app, "GET", scheduleTranscript+"?run="+run["id"].(string), nil, vic); tr.code != 200 && tr.code != 404 {
		t.Fatalf("transcript: %d %s", tr.code, tr.raw)
	}

	// A failing task is listed for Settings and Needs you.
	task["prompt"], task["id"] = "fail", id
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner); r.code != 200 {
		t.Fatalf("resave: %d %s", r.code, r.raw)
	}
	gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner)
	waitRun(t, app, owner, id)
	failing := gpuCall(t, app, "GET", schedulesPath, nil, vic).body["failing"].([]any)
	if len(failing) != 1 || failing[0].(map[string]any)["error"] != "model said no" {
		t.Fatalf("failing: %v", failing)
	}

	// Explicit 2M token limit is preserved without silent truncation below 2M.
	task["max_tokens"] = 2_000_000
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner); r.code != 200 {
		t.Fatalf("save 2M max_tokens: %d %s", r.code, r.raw)
	} else if got := r.body["tasks"].([]any)[0].(map[string]any)["max_tokens"]; got != float64(2_000_000) {
		t.Fatalf("saved 2M max_tokens = %v, want 2000000", got)
	}

	// Bad input (including negative max_tokens which must fail closed).
	for _, body := range []map[string]any{
		{"action": "save", "task": map[string]any{"name": "x", "prompt": "p", "schedule": map[string]any{"kind": "yearly"}}},
		{"action": "save", "task": map[string]any{"name": "x", "prompt": "p", "schedule": map[string]any{"kind": "daily", "at": "07:00"}, "max_tokens": -5000}},
		{"action": "nope"}, {"action": "delete", "id": "st_missing"},
	} {
		if r := gpuCall(t, app, "POST", schedulesPath, body, owner); r.code == 200 {
			t.Fatalf("accepted %v", body)
		}
	}
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "delete", "id": id}, owner); r.code != 200 || len(r.body["tasks"].([]any)) != 0 {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
}

// T-0797: Roadmap suggest run saves structured proposal summary, creates a
// readable review artifact, and supports one-click apply_roadmap by admins.
func TestScheduleRoadmapSuggestAndApplyProposal(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	vic := withProject(sessionCookie(app, "vic"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	// Seed one real unit so roadmap source validation passes.
	uRes := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Seed milestone"}, owner)
	if uRes.code != 200 {
		t.Fatalf("create unit: %d %s", uRes.code, uRes.raw)
	}
	seedUID := uRes.body["unit"].(map[string]any)["uid"].(string)
	var seenReq chat.ScheduledRequest
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		seenReq = req
		// Simulate warning-driven refinement: two save_roadmap calls on the same scope/base_revision.
		// Only the final refined draft must be summarized and applied (no 409 self-conflict).
		draftDoc := pyjson.NewObject(
			"goal", "Draft goal",
			"lanes", []any{pyjson.NewObject("id", "draft", "name", "旧草稿", "question", "旧？", "now", "草稿", "next", "待改")},
			"points", []any{pyjson.NewObject("id", "p0", "lane", "draft", "branch", int64(0), "date", "2026-12-18", "kind", "start", "label", "草稿点", "note", "", "sources", []any{seedUID}, "from", []any{})},
		)
		doc := pyjson.NewObject(
			"goal", "Deliver v2.4.2",
			"lanes", []any{pyjson.NewObject("id", "core", "name", "核心能力", "question", "如何推进？", "now", "完成验证", "next", "发布")},
			"points", []any{pyjson.NewObject("id", "p1", "lane", "core", "branch", int64(0), "date", "2026-12-19", "kind", "ok", "label", "完成里程碑", "note", "测试通过", "sources", []any{seedUID}, "from", []any{})},
		)
		return &chat.ScheduledResult{
			Message: "建议新增 1 条主线和 1 个关键里程碑点。",
			Steps:   3,
			Tokens:  1200,
			Proposals: []any{
				pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "roadmap", draftDoc)),
				pyjson.NewObject("op", "save_roadmap", "args", pyjson.NewObject("base_revision", int64(0), "roadmap", doc)),
			},
		}, nil
	})
	tpl, _ := schedules.TemplateByID(schedules.RoadmapTemplate)
	save := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": map[string]any{
		"name": tpl.Name, "prompt": tpl.Prompt, "template": tpl.ID, "mode": "suggest", "enabled": true,
		"schedule": map[string]any{"kind": "weekly", "at": "09:00", "weekday": 1},
	}}, owner)
	if save.code != 200 {
		t.Fatalf("save roadmap task: %d %s", save.code, save.raw)
	}
	savedTask := save.body["tasks"].([]any)[0].(map[string]any)
	if savedTask["max_steps"] != float64(0) || savedTask["max_writes"] != float64(0) || savedTask["max_tokens"] != float64(0) {
		t.Fatalf("roadmap defaults should be unlimited (0), got %v", savedTask)
	}
	tid := savedTask["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": tid}, owner); r.code != 200 {
		t.Fatalf("run roadmap task: %d %s", r.code, r.raw)
	}
	waitRun(t, app, owner, tid)
	if seenReq.WrapUpPrompt == "" || seenReq.MinProposals != 1 || seenReq.MaxSteps != 0 || seenReq.MaxOutput != 0 {
		t.Fatalf("roadmap suggest request should configure wrap-up, unlimited steps, and uncapped output: %+v", seenReq)
	}
	runs := gpuCall(t, app, "GET", schedulesPath, nil, owner).body["runs"].([]any)
	run := runs[0].(map[string]any)
	runID := run["id"].(string)
	reviewUID, _ := run["review"].(string)
	if run["can_apply_roadmap"] != true || !strings.Contains(run["proposal_summary"].(string), "核心能力") {
		t.Fatalf("expected can_apply_roadmap + summary on run, got %v", run)
	}
	// Reader cannot apply roadmap proposal.
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "apply_roadmap", "run": runID}, vic); r.code != 403 {
		t.Fatalf("reader applied roadmap: %d %s", r.code, r.raw)
	}
	// Admin one-click apply writes the roadmap and marks the run applied.
	ap := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "apply_roadmap", "run": runID}, owner)
	if ap.code != 200 {
		t.Fatalf("apply_roadmap: %d %s", ap.code, ap.raw)
	}
	appliedInfo := ap.body["applied"].(map[string]any)
	if appliedInfo["revision"] != float64(1) {
		t.Fatalf("expected revision 1 after apply, got %v", appliedInfo)
	}
	updatedRun := ap.body["runs"].([]any)[0].(map[string]any)
	if updatedRun["applied_at"] == nil || updatedRun["applied_revision"] != float64(1) {
		t.Fatalf("run not marked applied: %v", updatedRun)
	}
	if reviewUID != "" {
		if u := gpuCall(t, app, "GET", "/api/units/"+reviewUID, nil, owner); u.code != 200 || u.body["unit"].(map[string]any)["status"] != "done" {
			t.Fatalf("legacy apply_roadmap did not close review unit: %s", u.raw)
		}
	}
	// Verify roadmap is now live in the project.
	rm := gpuCall(t, app, "GET", "/api/project/roadmap", nil, owner)
	if rm.code != 200 || rm.body["revision"] != float64(1) {
		t.Fatalf("live roadmap after apply: %d %s", rm.code, rm.raw)
	}
}

// The scheduler starts a due task once; the admin who saved it losing
// admin access does not matter, since a task runs with the project key.
func TestScheduleTickCatchUpAndOwner(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	runs := make(chan string, 8)
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		runs <- req.Name
		return &chat.ScheduledResult{Message: "ok"}, nil
	})
	task := map[string]any{"name": "hourly", "prompt": "p", "mode": "apply", "schedule": map[string]any{"kind": "hours", "every": 1}, "enabled": true}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	id := r.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	p := app.nudgeProject(context.Background(), projectID)
	// Last run three hours ago: due, and run once.
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		f.State[id] = schedules.State{LastRunAt: time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.scheduleTick(context.Background(), true)
	app.scheduleTick(context.Background(), false)
	waitRun(t, app, owner, id)
	app.scheduleTick(context.Background(), false)
	time.Sleep(200 * time.Millisecond)
	if n := len(runs); n != 1 {
		t.Fatalf("%d runs after a missed period", n)
	}
	// Saved by someone who is not an admin (any more): it still runs.
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		f.Tasks[0].Owner = "vic"
		f.State[id] = schedules.State{LastRunAt: time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.scheduleTick(context.Background(), false)
	done := waitRun(t, app, owner, id)
	if st := done["state"].(map[string]any); st["last_status"] != "ok" || len(runs) != 2 {
		t.Fatalf("saved by a non-admin: %v", st)
	}
}

// A run uses the project's key from the server environment, not the
// personal key of the admin who saved it, and assigns nothing to that admin.
func TestScheduleUsesProjectKey(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	if r := gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{"api_key": "personal-owner-value",
		"model": "personal-model"}, owner); r.code != 200 {
		t.Fatalf("personal key: %d %s", r.code, r.raw)
	}
	useProjectKey(t, app, owner, "project-test-value")
	type seen struct{ key, keySource, model, creator, actor string }
	got := make(chan seen, 1)
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		src, _ := env.Config.Value("sources").(*pyjson.Object)
		creator := ""
		if env.Who.Creator != nil {
			creator = env.Who.Creator()
		}
		got <- seen{pyjson.Str(env.Config.Value("api_key")), pyjson.Str(src.Value("api_key")), pyjson.Str(env.Config.Value("model")), creator, env.Actor}
		return &chat.ScheduledResult{Message: "ok"}, nil
	})
	task := map[string]any{"name": "n", "prompt": "p", "schedule": map[string]any{"kind": "daily", "at": "07:00"}, "enabled": true}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	if r.code != 200 {
		t.Fatalf("save: %d %s", r.code, r.raw)
	}
	if pk := r.body["project_key"].(map[string]any); pk["ready"] != true || pk["env"] != "DEEPSEEK_API_KEY" {
		t.Fatalf("project_key: %v", pk)
	}
	id := r.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner); r.code != 200 {
		t.Fatalf("run: %d %s", r.code, r.raw)
	}
	s := <-got
	if s.key != "project-test-value" || s.keySource != "project" || s.model == "personal-model" || s.creator != "" ||
		s.actor != scheduleActorPrefix+id {
		t.Fatalf("run used key source %q, model %q, creator %q, actor %q (project key: %v)", s.keySource, s.model, s.creator, s.actor,
			s.key == "project-test-value")
	}
	waitRun(t, app, owner, id)
}

// Without a usable project key a task cannot be switched on or run; a task
// switched off can still be saved.
func TestScheduleNeedsProjectKey(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	t.Setenv("ARK_PROJECT_ASSISTANT_KEY_ENVS", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("ARK_DEEPSEEK_API_KEY", "")
	if r := gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{"api_key": "personal-owner-value"}, owner); r.code != 200 {
		t.Fatalf("personal key: %d %s", r.code, r.raw)
	}
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		t.Error("ran without a project key")
		return &chat.ScheduledResult{}, nil
	})
	task := map[string]any{"name": "n", "prompt": "p", "schedule": map[string]any{"kind": "daily", "at": "07:00"}, "enabled": true}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	if r.code != 409 || errCode(r) != scheduleNeedsKey {
		t.Fatalf("enable without a project key: %d %s", r.code, r.raw)
	}
	task["enabled"] = false
	r = gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	if r.code != 200 {
		t.Fatalf("save switched off: %d %s", r.code, r.raw)
	}
	if pk := r.body["project_key"].(map[string]any); pk["ready"] != false || pk["reason"] != "no_env" {
		t.Fatalf("project_key: %v", pk)
	}
	saved := r.body["tasks"].([]any)[0].(map[string]any)
	if _, has := saved["blocked"]; has {
		t.Fatalf("a task switched off is not blocked: %v", saved)
	}
	id := saved["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner); r.code != 409 || errCode(r) != scheduleNeedsKey {
		t.Fatalf("run without a project key: %d %s", r.code, r.raw)
	}
	// The variable is named but not set on the server.
	t.Setenv("DEEPSEEK_API_KEY", "")
	gpuCall(t, app, "PATCH", "/api/project/settings", map[string]any{"assistant": map[string]any{"api_key_env": "DEEPSEEK_API_KEY"}}, owner)
	task["enabled"], task["id"] = true, id
	r = gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	if r.code != 409 || errCode(r) != scheduleNeedsKey || !strings.Contains(r.raw, "not set") {
		t.Fatalf("enable with an unset variable: %d %s", r.code, r.raw)
	}
	if pk := gpuCall(t, app, "GET", schedulesPath, nil, owner).body["project_key"].(map[string]any); pk["reason"] != "unset" {
		t.Fatalf("project_key: %v", pk)
	}
}

// A project that names no key variable runs its tasks with the server's
// Assistant key (the key its Assistant settings show as inherited), never with
// the personal key of the admin who saved it.
func TestScheduleUsesServerKey(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	t.Setenv("ARK_PROJECT_ASSISTANT_KEY_ENVS", "")
	t.Setenv("ARK_DEEPSEEK_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "server-test-value")
	if r := gpuCall(t, app, "POST", "/api/personal/settings", map[string]any{"api_key": "personal-owner-value"}, owner); r.code != 200 {
		t.Fatalf("personal key: %d %s", r.code, r.raw)
	}
	got := make(chan [2]string, 1)
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		src, _ := env.Config.Value("sources").(*pyjson.Object)
		got <- [2]string{pyjson.Str(env.Config.Value("api_key")), pyjson.Str(src.Value("api_key"))}
		return &chat.ScheduledResult{Message: "ok"}, nil
	})
	if pk := gpuCall(t, app, "GET", schedulesPath, nil, owner).body["project_key"].(map[string]any); pk["ready"] != true || pk["env"] != "" {
		t.Fatalf("project_key with only a server key: %v", pk)
	}
	task := map[string]any{"name": "n", "prompt": "p", "schedule": map[string]any{"kind": "daily", "at": "07:00"}, "enabled": true}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	if r.code != 200 {
		t.Fatalf("enable with the server key: %d %s", r.code, r.raw)
	}
	saved := r.body["tasks"].([]any)[0].(map[string]any)
	if _, has := saved["blocked"]; has || saved["enabled"] != true {
		t.Fatalf("saved: %v", saved)
	}
	id := saved["id"].(string)
	if r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "run", "id": id}, owner); r.code != 200 {
		t.Fatalf("run: %d %s", r.code, r.raw)
	}
	if s := <-got; s[0] != "server-test-value" || s[1] != "global" {
		t.Fatalf("run used key source %q (server key: %v)", s[1], s[0] == "server-test-value")
	}
	waitRun(t, app, owner, id)
}

// A task switched on earlier does not run while the project has no key,
// shows why, and runs once the key is back.
func TestScheduleWaitsForProjectKey(t *testing.T) {
	app, projectID := authDesktopApp(t)
	owner := withProject(sessionCookie(app, "owner"), projectID)
	useProjectKey(t, app, owner, "project-test-value")
	runs := make(chan string, 4)
	stubScheduleRunner(t, func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		runs <- req.Name
		return &chat.ScheduledResult{Message: "ok"}, nil
	})
	task := map[string]any{"name": "hourly", "prompt": "p", "schedule": map[string]any{"kind": "hours", "every": 1}, "enabled": true}
	r := gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "save", "task": task}, owner)
	id := r.body["tasks"].([]any)[0].(map[string]any)["id"].(string)
	p := app.nudgeProject(context.Background(), projectID)
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		f.State[id] = schedules.State{LastRunAt: time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEEPSEEK_API_KEY", "")
	app.scheduleTick(context.Background(), true)
	time.Sleep(200 * time.Millisecond)
	if n := len(runs); n != 0 {
		t.Fatalf("%d runs without a project key", n)
	}
	got := gpuCall(t, app, "GET", schedulesPath, nil, owner)
	listed := got.body["tasks"].([]any)[0].(map[string]any)
	if listed["blocked"] != scheduleBlocked || listed["enabled"] != true || got.body["project_key"].(map[string]any)["ready"] != false {
		t.Fatalf("blocked task: %s", got.raw)
	}
	t.Setenv("DEEPSEEK_API_KEY", "project-test-value")
	app.scheduleTick(context.Background(), false)
	if done := waitRun(t, app, owner, id); done["state"].(map[string]any)["last_status"] != "ok" || len(runs) != 1 {
		t.Fatalf("after the key is back: %v", done)
	}
}

func TestScheduleGoOnlyRoutesListed(t *testing.T) {
	ids := map[string]bool{}
	for _, r := range GoOnlyRoutes {
		ids[r.ID] = true
	}
	for _, p := range []string{schedulesPath, scheduleTranscript, agentSchedulesPath} {
		if !ids["goonly:exact:"+p] {
			t.Errorf("%s not in GoOnlyRoutes", p)
		}
	}
}

func errCode(r gpuReply) string {
	e, _ := r.body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}
