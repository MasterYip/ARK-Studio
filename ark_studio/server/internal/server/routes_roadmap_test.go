// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// GET /api/project/roadmap, GET/POST /api/agent/v1/roadmap
// (routes_roadmap.go, store/roadmap.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

func roadmapDoc(points ...any) map[string]any {
	return map[string]any{
		"goal":   "Walk on rough terrain from text commands.",
		"lanes":  []any{map[string]any{"id": "text", "name": "Text control", "question": "How can it follow more commands?", "now": "Evaluating", "next": "Compare"}},
		"points": points,
	}
}

func roadmapPoint(id, date, source string, from ...any) map[string]any {
	return map[string]any{"id": id, "lane": "text", "date": date, "kind": "ok", "label": "Step " + id,
		"sources": []any{source}, "from": from}
}

// The scheduled task's roadmap tools: check stores nothing and reports
// warnings or errors; save_roadmap is proposal-only (never writes directly).
func TestRoadmapScheduleTools(t *testing.T) {
	t.Parallel()
	app, p := chatScopeApp(t)
	a := trashCreate(t, app, "First result")
	ctx := context.Background()
	tools := map[string]chat.ExtraTool{}
	for _, tool := range scheduleTools(ctx, p.Store, scheduleActorPrefix+"st_test", app.scheduleWho(ctx, p)) {
		tools[tool.Name] = tool
	}
	get, save := tools["get_roadmap"], tools["save_roadmap"]
	if get.Run == nil || get.Write || save.Run == nil || !save.Write || !save.ProposalOnly || save.Check == nil {
		t.Fatal("get_roadmap reads, save_roadmap is proposal-only and is checked")
	}
	args := func(base int, points ...any) *pyjson.Object {
		raw, _ := json.Marshal(map[string]any{"base_revision": base, "roadmap": roadmapDoc(points...)})
		o, ok := pyjson.LoadsObject(string(raw))
		if !ok {
			t.Fatal("args")
		}
		return o
	}
	many := []any{}
	for i := 0; i < 13; i++ {
		many = append(many, roadmapPoint(fmt.Sprintf("m%d", i), "2026-12-01", a))
	}
	checked := save.Check(args(0, many...))
	if checked.Has("error") || !strings.Contains(fmt.Sprint(checked.Value("warnings")), "13 points; about 12") {
		t.Fatalf("check over the budget: %s", pyjson.Dumps(checked))
	}
	if !save.Check(args(0, roadmapPoint("p1", "2026-12-01", "X-9999"))).Has("error") {
		t.Error("check: an unknown unit is an error for the model to fix")
	}
	if got, _ := get.Run(nil); got.Value("revision") != int64(0) {
		t.Fatalf("a check stores nothing: %s", pyjson.Dumps(got))
	}
	out, err := save.Run(args(0, many[0]))
	if err != nil || out.Value("proposed") != true || out.Value("revision") != nil {
		t.Fatalf("proposal-only save: %v %s", err, pyjson.Dumps(out))
	}
	if got, _ := get.Run(nil); got.Value("revision") != int64(0) {
		t.Fatalf("save_roadmap must not write the live roadmap: %s", pyjson.Dumps(got))
	}
	// Seed a live roadmap directly to test stale detection.
	seed := args(0, many[0]).Value("roadmap").(*pyjson.Object)
	if _, err := p.Store.SaveRoadmap(ctx, seed, 0, "human:ui"); err != nil {
		t.Fatalf("seed live roadmap: %v", err)
	}
	if !save.Check(args(0, many[0])).Has("error") {
		t.Error("check: a stale base_revision is an error")
	}
}

func TestRoadmap(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	auth := map[string]string{"Authorization": "Bearer " + app.AgentToken(), "X-Agent-Name": "mapper"}
	human := map[string]string{"Sec-Fetch-Site": "same-origin"}
	accept := func(run, unit string) gpuReply {
		t.Helper()
		return gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap", "run": run, "unit": unit}, human)
	}
	a, b, c := trashCreate(t, app, "First result"), trashCreate(t, app, "Second result"), trashCreate(t, app, "Unrelated")
	if r := gpuCall(t, app, "POST", "/api/agent/v1/links", map[string]any{"source": b, "target": a, "relation": "derived_from"}, auth); r.code != 200 {
		t.Fatalf("link: %d %s", r.code, r.raw)
	}
	read := func(path string) map[string]any {
		t.Helper()
		r := gpuCall(t, app, "GET", path, nil, auth)
		if r.code != 200 {
			t.Fatalf("GET %s: %d %s", path, r.code, r.raw)
		}
		return r.body
	}
	if got := read(agentRoadmapPath); got["roadmap"] != nil || got["revision"] != float64(0) {
		t.Fatalf("no roadmap yet: %v", got)
	}
	post := func(base int, doc map[string]any) gpuReply {
		return gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{"base_revision": base, "roadmap": doc}, auth)
	}
	doc := roadmapDoc(roadmapPoint("p1", "2026-12-01", a), roadmapPoint("p2", "2026-12-02", b, "p1"), roadmapPoint("p3", "2026-12-03", c, "p2"))
	r1 := post(0, doc)
	if r1.code != 200 || r1.body["proposed"] != true || r1.body["revision"] != nil || r1.body["scope"] != "" ||
		r1.body["base_revision"] != float64(0) || !strings.HasPrefix(fmt.Sprint(r1.body["run"]), "sr_") || r1.body["review_unit"] == nil {
		t.Fatalf("stage proposal: %d %s", r1.code, r1.raw)
	}
	runID, reviewUID := fmt.Sprint(r1.body["run"]), fmt.Sprint(r1.body["review_unit"])
	if r1.body["warnings"] != nil {
		t.Fatalf("unexpected warnings: %s", r1.raw)
	}
	if got := read(agentRoadmapPath); got["revision"] != float64(0) || got["roadmap"] != nil {
		t.Fatalf("staging must not write the live roadmap: %v", got)
	}
	// Same source + scope while pending updates the same card in place.
	r2 := post(0, doc)
	if r2.code != 200 || r2.body["run"] != runID || r2.body["review_unit"] != reviewUID {
		t.Fatalf("dedup in place: %d %s", r2.code, r2.raw)
	}
	// Human acceptance writes revision 1.
	ap := accept(runID, reviewUID)
	if ap.code != 200 {
		t.Fatalf("accept_roadmap: %d %s", ap.code, ap.raw)
	}
	if applied, _ := ap.body["applied"].(map[string]any); applied == nil || applied["revision"] != float64(1) || applied["scope"] != "" {
		t.Fatalf("applied: %s", ap.raw)
	}
	if r := post(0, doc); r.code != 409 || r.errCode() != "ROADMAP_CHANGED" {
		t.Fatalf("stale write: %d %s", r.code, r.raw)
	}
	points := read(roadmapPath)["roadmap"].(map[string]any)["points"].([]any)
	p2, p3 := points[1].(map[string]any), points[2].(map[string]any)
	if got := fmt.Sprint(p2["linked"]); got != "[p1]" {
		t.Errorf("p2 is linked to p1 in the project: %v", got)
	}
	if got := fmt.Sprint(p3["linked"]); got != "[]" {
		t.Errorf("p3 has no link to p2: %v", got)
	}
	if unit := p2["units"].([]any)[0].(map[string]any); unit["title"] != "Second result" || unit["found"] != true {
		t.Errorf("source unit: %v", unit)
	}

	tooMany := []any{}
	for i := 0; i < 501; i++ {
		tooMany = append(tooMany, roadmapPoint(fmt.Sprintf("m%d", i), "2026-12-01", a))
	}
	deep := roadmapPoint("p1", "2026-12-01", a)
	deep["branch"] = 7
	long := roadmapPoint("p1", "2026-12-01", a)
	long["label"] = strings.Repeat("字", 31)
	noSource := roadmapPoint("p1", "2026-12-01", a)
	noSource["sources"] = []any{}
	for name, bad := range map[string]map[string]any{
		"501 points":      roadmapDoc(tooMany...),
		"branch 7":        roadmapDoc(deep),
		"long label":      roadmapDoc(long),
		"no source":       roadmapDoc(noSource),
		"unknown unit":    roadmapDoc(roadmapPoint("p1", "2026-12-01", "X-9999")),
		"backwards":       roadmapDoc(roadmapPoint("p1", "2026-12-02", a), roadmapPoint("p2", "2026-12-01", b, "p1")),
		"circle":          roadmapDoc(roadmapPoint("p1", "2026-12-01", a, "p2"), roadmapPoint("p2", "2026-12-01", b, "p1")),
		"unknown from":    roadmapDoc(roadmapPoint("p1", "2026-12-01", a, "p9")),
		"duplicate point": roadmapDoc(roadmapPoint("p1", "2026-12-01", a), roadmapPoint("p1", "2026-12-01", a)),
	} {
		if r := post(1, bad); r.code != 400 {
			t.Errorf("%s: %d %s", name, r.code, r.raw)
		}
	}
	if got := read(agentRoadmapPath); got["revision"] != float64(1) {
		t.Errorf("refused writes must not add a revision: %v", got["revision"])
	}
	// Past the project's budget (a new project: 12 points) a proposal is
	// accepted with warnings; the live read reports them after acceptance.
	many := []any{}
	for i := 0; i < 41; i++ {
		many = append(many, roadmapPoint(fmt.Sprintf("m%d", i), "2026-12-01", a))
	}
	soft := post(1, roadmapDoc(many...))
	if warnings := fmt.Sprint(soft.body["warnings"]); soft.code != 200 || soft.body["proposed"] != true ||
		soft.body["revision"] != nil || !strings.Contains(warnings, "41 points; about 12") {
		t.Fatalf("over the budget: %d %s", soft.code, soft.raw)
	}
	if got := read(agentRoadmapPath); got["revision"] != float64(1) {
		t.Fatalf("over-budget proposal must not write before acceptance: %v", got["revision"])
	}
	sofAp := accept(fmt.Sprint(soft.body["run"]), fmt.Sprint(soft.body["review_unit"]))
	if sofAp.code != 200 {
		t.Fatalf("accept over-budget proposal: %d %s", sofAp.code, sofAp.raw)
	}
	got := read(agentRoadmapPath)
	limits := got["limits"].(map[string]any)
	if got["revision"] != float64(2) || limits["points"] != float64(12) || limits["lanes"] != float64(4) || limits["soft"] != true ||
		limits["max"].(map[string]any)["points"] != float64(500) || len(got["warnings"].([]any)) != 1 {
		t.Fatalf("read over the budget: limits %v warnings %v", limits, got["warnings"])
	}
	anon := gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{"base_revision": 1, "roadmap": doc}, nil)
	if anon.code != 401 && anon.code != 403 {
		t.Errorf("write without a token: %d", anon.code)
	}
}

// A line reads the part of the project's roadmap from its units until it
// stages and accepts its own (scope in the query and the body).
func TestScopedRoadmapRoutes(t *testing.T) {
	t.Parallel()
	app, _ := chatScopeApp(t)
	auth := map[string]string{"Authorization": "Bearer " + app.AgentToken(), "X-Agent-Name": "mapper"}
	human := map[string]string{"Sec-Fetch-Site": "same-origin"}
	accept := func(r gpuReply) gpuReply {
		t.Helper()
		return gpuCall(t, app, "POST", schedulesPath, map[string]any{"action": "accept_roadmap",
			"run": fmt.Sprint(r.body["run"]), "unit": fmt.Sprint(r.body["review_unit"])}, human)
	}
	create := func(title, tag string) string {
		t.Helper()
		r := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "experiment", "title": title, "tags": []any{tag}}, auth)
		if r.code != 200 {
			t.Fatalf("create: %d %s", r.code, r.raw)
		}
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	a, b := create("Alpha step", "branch:alpha"), create("Beta step", "branch:beta")
	write := func(scope string, base int, doc map[string]any) gpuReply {
		return gpuCall(t, app, "POST", agentRoadmapPath, map[string]any{"base_revision": base, "roadmap": doc, "scope": scope}, auth)
	}
	proj := write("", 0, roadmapDoc(roadmapPoint("p1", "2026-12-01", a), roadmapPoint("p2", "2026-12-02", b, "p1")))
	if proj.code != 200 {
		t.Fatalf("project proposal: %d %s", proj.code, proj.raw)
	}
	if ap := accept(proj); ap.code != 200 {
		t.Fatalf("project accept: %d %s", ap.code, ap.raw)
	}
	read := func(path string) gpuReply {
		t.Helper()
		return gpuCall(t, app, "GET", path, nil, auth)
	}
	r := read(roadmapPath + "?scope=line:alpha")
	if r.code != 200 || r.body["own"] != false || r.body["scope"] != "line:branch:alpha" ||
		len(r.body["roadmap"].(map[string]any)["points"].([]any)) != 1 {
		t.Fatalf("derived line: %d %s", r.code, r.raw)
	}
	w := write("line:alpha", 0, roadmapDoc(roadmapPoint("a1", "2026-12-01", a), roadmapPoint("a2", "2026-12-03", a, "a1")))
	if w.code != 200 || w.body["scope"] != "line:branch:alpha" {
		t.Fatalf("line proposal: %d %s", w.code, w.raw)
	}
	wa := accept(w)
	if wa.code != 200 {
		t.Fatalf("line accept: %d %s", wa.code, wa.raw)
	}
	wapplied, _ := wa.body["applied"].(map[string]any)
	if wapplied == nil || wapplied["scope"] != "line:branch:alpha" {
		t.Fatalf("line applied: %s", wa.raw)
	}
	if r := read(agentRoadmapPath + "?scope=line:branch:alpha"); r.code != 200 || r.body["own"] != true || r.body["revision"] != wapplied["revision"] {
		t.Fatalf("own line: %d %s", r.code, r.raw)
	}
	if r := read(roadmapPath); r.body["revision"] != float64(1) || len(r.body["scoped"].([]any)) != 1 {
		t.Fatalf("project after a line write: %s", r.raw)
	}
	if r := read(roadmapPath + "?scope=foo:bar"); r.code != 400 {
		t.Fatalf("bad scope: %d %s", r.code, r.raw)
	}
}
