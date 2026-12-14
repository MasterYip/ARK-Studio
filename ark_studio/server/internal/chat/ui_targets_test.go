// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestUITargetsRegistryInvariants(t *testing.T) {
	if len(UITargets) < 25 {
		t.Fatalf("expected >= 25 whitelisted UI targets, got %d", len(UITargets))
	}
	idRe := regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9_]+)+$`)
	selRe := regexp.MustCompile(`^\[data-ui-target="[a-z0-9_.-]+"\]$`)
	seen := map[string]bool{}
	for _, tgt := range UITargets {
		if !idRe.MatchString(tgt.ID) {
			t.Errorf("invalid target ID %q", tgt.ID)
		}
		if seen[tgt.ID] {
			t.Errorf("duplicate target ID %q", tgt.ID)
		}
		seen[tgt.ID] = true
		if tgt.LabelEN == "" || tgt.LabelZH == "" || tgt.BreadcrumbEN == "" || tgt.BreadcrumbZH == "" {
			t.Errorf("target %q missing EN/ZH labels or breadcrumbs", tgt.ID)
		}
		if tgt.SummaryEN == "" || tgt.SummaryZH == "" {
			t.Errorf("target %q missing EN/ZH summaries", tgt.ID)
		}
		if !selRe.MatchString(tgt.Selector) {
			t.Errorf("target %q selector %q must be a strict [data-ui-target=\"...\"] selector", tgt.ID, tgt.Selector)
		}
		switch tgt.Kind {
		case "workspace":
			if tgt.Workspace == "" {
				t.Errorf("workspace target %q missing Workspace", tgt.ID)
			}
		case "tab":
			if tgt.Tab == "" {
				t.Errorf("tab target %q missing Tab", tgt.ID)
			}
		case "settings":
			if tgt.SettingsTab == "" || tgt.SettingsScope == "" {
				t.Errorf("settings target %q missing SettingsTab/SettingsScope", tgt.ID)
			}
			if tgt.SettingsScope == "admin" && (!tgt.RequiresAdmin || !tgt.FullModeOnly) {
				t.Errorf("admin settings target %q must have RequiresAdmin=true and FullModeOnly=true", tgt.ID)
			}
		default:
			t.Errorf("target %q has unknown Kind %q", tgt.ID, tgt.Kind)
		}
	}
}

func TestSearchUITargetsAndLocateUI(t *testing.T) {
	env := &Env{Ctx: context.Background()}

	// Empty query lists grouped catalog of all targets.
	all, err := env.searchUITargets(pyjson.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	if total, _ := all.Value("total").(int64); total != int64(len(UITargets)) {
		t.Fatalf("catalog total = %v, want %d", total, len(UITargets))
	}

	// Bilingual searches resolve expected targets.
	for _, tc := range []struct {
		query  string
		wantID string
	}{
		{"手机配对", "settings.personal.mobile"},
		{"简单模式", "settings.personal.ui_mode"},
		{"cloudflare tunnel", "settings.admin.tunnel"},
		{"个人助手 api key", "settings.personal.assistant"},
		{"审阅 审批", "view.review"},
	} {
		res, err := env.searchUITargets(pyjson.NewObject("query", tc.query))
		if err != nil {
			t.Fatalf("searchUITargets(%q): %v", tc.query, err)
		}
		list, _ := res.Value("targets").([]any)
		found := false
		for _, raw := range list {
			if pyjson.Str(raw.(*pyjson.Object).Value("id")) == tc.wantID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("searchUITargets(%q) did not include %q: %s", tc.query, tc.wantID, pyjson.Dumps(res))
		}
	}

	// Valid locate_ui returns full structured ui_action.
	okRes, err := env.locateUI(pyjson.NewObject("target_id", "settings.personal.ui_mode", "reason", "Switch between Simple and Full Mode"))
	if err != nil || okRes.Has("error") {
		t.Fatalf("locateUI valid failed: %v %s", err, pyjson.Dumps(okRes))
	}
	action, _ := okRes.Value("ui_action").(*pyjson.Object)
	if action == nil || pyjson.Str(action.Value("target_id")) != "settings.personal.ui_mode" ||
		pyjson.Str(action.Value("settings_tab")) != "display" ||
		pyjson.Str(action.Value("selector")) != `[data-ui-target="settings.personal.ui_mode"]` {
		t.Fatalf("unexpected ui_action: %s", pyjson.Dumps(okRes))
	}

	// Overlong reason is clamped cleanly to 200 runes (UTF-8 safe).
	longReason := strings.Repeat("配对手机", 80) // 320 runes
	clampedRes, err := env.locateUI(pyjson.NewObject("target_id", "settings.personal.mobile", "reason", longReason))
	if err != nil || clampedRes.Has("error") {
		t.Fatalf("locateUI long reason failed: %v %s", err, pyjson.Dumps(clampedRes))
	}
	clampedAction := clampedRes.Value("ui_action").(*pyjson.Object)
	gotReason := pyjson.Str(clampedAction.Value("reason"))
	if !utf8.ValidString(gotReason) || utf8.RuneCountInString(gotReason) != 200 {
		t.Errorf("reason not clamped to 200 valid runes: len=%d valid=%v", utf8.RuneCountInString(gotReason), utf8.ValidString(gotReason))
	}

	// Unknown target_id or selector injection is rejected cleanly.
	for _, bad := range []string{"settings.does.not.exist", "[onclick=alert(1)]", "javascript:alert(1)"} {
		badRes, err := env.locateUI(pyjson.NewObject("target_id", bad))
		if err != nil {
			t.Fatalf("locateUI(%q) err: %v", bad, err)
		}
		if !badRes.Has("error") || badRes.Has("ui_action") {
			t.Errorf("locateUI(%q) should be rejected, got %s", bad, pyjson.Dumps(badRes))
		}
	}
}

func TestRunAndStreamEmitAndPersistDeduplicatedUIActions(t *testing.T) {
	// Ensure plugin tool specs stay untouched.
	for _, spec := range pluginToolSpecs() {
		name := pyjson.Str(spec.(*pyjson.Object).Value("function").(*pyjson.Object).Value("name"))
		if name == "search_ark_docs" || name == "read_ark_doc" || name == "search_ui_targets" || name == "locate_ui" {
			t.Fatalf("interactive tool %q leaked into pluginToolSpecs", name)
		}
	}

	// 1. Non-streaming Run() collects deduplicated ui_actions and sends docs/UI tool specs.
	model := newFakeModel(t,
		map[string]any{"content": "", "tool_calls": []any{
			toolCall("c1", "locate_ui", map[string]any{"target_id": "settings.personal.mobile", "reason": "Pair your phone"}),
			toolCall("c2", "locate_ui", map[string]any{"target_id": "settings.personal.mobile", "reason": "Duplicate"}),
			toolCall("c3", "locate_ui", map[string]any{"target_id": "settings.personal.ui_mode"}),
		}},
		map[string]any{"content": "You can pair your phone under Settings › Personal › Mobile."},
	)
	env, _ := pluginEnv(t, model.URL)
	env.Docs = loadTestDocs(t)

	runOut, err := env.Run("怎么把手机配对？")
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	actions, _ := runOut.Value("ui_actions").([]any)
	if len(actions) != 2 {
		t.Fatalf("expected 2 deduplicated ui_actions from Run, got %d: %s", len(actions), pyjson.Dumps(runOut))
	}
	if pyjson.Str(actions[0].(*pyjson.Object).Value("target_id")) != "settings.personal.mobile" ||
		pyjson.Str(actions[1].(*pyjson.Object).Value("target_id")) != "settings.personal.ui_mode" {
		t.Errorf("unexpected ui_actions order: %s", pyjson.Dumps(actions))
	}
	// Verify tool specs offered to the model included the 4 new tools.
	rawSpecs, _ := json.Marshal(model.requests[0]["tools"])
	for _, want := range []string{`"search_ark_docs"`, `"read_ark_doc"`, `"search_ui_targets"`, `"locate_ui"`} {
		if !strings.Contains(string(rawSpecs), want) {
			t.Errorf("interactive Run missing tool spec %s", want)
		}
	}

	// 2. Streaming Stream() emits SSE ui_action events and returns ui_actions on final result.
	s, err := store.Open(t.TempDir(), store.NewManifest(pyjson.NewObject("id", "p2", "name", "StreamDemo")), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		round++
		w.Header().Set("Content-Type", "text/event-stream")
		if round == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"tc1\",\"type\":\"function\",\"function\":{\"name\":\"locate_ui\",\"arguments\":\"{\\\"target_id\\\":\\\"settings.personal.mobile\\\"}\"}},{\"index\":1,\"id\":\"tc2\",\"type\":\"function\",\"function\":{\"name\":\"locate_ui\",\"arguments\":\"{\\\"target_id\\\":\\\"settings.personal.mobile\\\"}\"}}]},\"finish_reason\":null}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Click below to open Mobile pairing.\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)

	user := "alice"
	cfg := pyjson.NewObject("base_url", srv.URL, "api_key", "k", "model", "m", "reasoning_effort", "low", "timeout", int64(10))
	sEnv := &Env{Ctx: context.Background(), Store: s, Config: cfg, ProjectName: "StreamDemo", HistoryUser: &user, Docs: loadTestDocs(t)}
	var emittedActions []*pyjson.Object
	streamOut, err := sEnv.Stream("Where is phone pairing?", func(ev *pyjson.Object) {
		if ev.Value("type") == "ui_action" {
			if a, ok := ev.Value("action").(*pyjson.Object); ok {
				emittedActions = append(emittedActions, a)
			}
		}
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if len(emittedActions) != 1 || pyjson.Str(emittedActions[0].Value("target_id")) != "settings.personal.mobile" {
		t.Fatalf("expected 1 deduplicated ui_action SSE event, got %d", len(emittedActions))
	}
	finalActions, _ := streamOut.Value("ui_actions").([]any)
	if len(finalActions) != 1 || pyjson.Str(finalActions[0].(*pyjson.Object).Value("target_id")) != "settings.personal.mobile" {
		t.Fatalf("expected 1 ui_action on Stream result, got %s", pyjson.Dumps(streamOut))
	}
}

func TestUITargetsProjectInfoDisplayAndAssistantPaths(t *testing.T) {
	// 1. projectInfo target exists, matches settings-tabs.js, and owns archive/delete project references.
	info, ok := LookupUITarget("settings.project.info")
	if !ok {
		t.Fatalf("missing settings.project.info target")
	}
	if info.SettingsTab != "projectInfo" || info.SettingsScope != "project" || info.FullModeOnly {
		t.Fatalf("settings.project.info metadata mismatch: %+v", info)
	}
	data, ok := LookupUITarget("settings.project.data")
	if !ok {
		t.Fatalf("missing settings.project.data target")
	}
	if strings.Contains(strings.ToLower(data.LabelEN+" "+data.SummaryEN), "archive") ||
		strings.Contains(strings.ToLower(data.SummaryEN), "delete") {
		t.Fatalf("settings.project.data should not retain stale archive/delete references: %+v", data)
	}

	env := &Env{Ctx: context.Background()}
	for _, q := range []string{"project info", "projectInfo", "archive project", "delete project", "归档", "删除项目"} {
		res, err := env.searchUITargets(pyjson.NewObject("query", q))
		if err != nil {
			t.Fatalf("searchUITargets(%q): %v", q, err)
		}
		list, _ := res.Value("targets").([]any)
		if len(list) == 0 || pyjson.Str(list[0].(*pyjson.Object).Value("id")) != "settings.project.info" {
			t.Fatalf("searchUITargets(%q) top match = %s, want settings.project.info", q, pyjson.Dumps(res))
		}
	}

	// 2. Display replaces stale Appearance in EN labels and breadcrumbs across all targets.
	for _, tgt := range UITargets {
		if strings.Contains(tgt.LabelEN, "Appearance") || strings.Contains(tgt.BreadcrumbEN, "Appearance") {
			t.Errorf("target %q retains stale Appearance reference: label=%q breadcrumb=%q", tgt.ID, tgt.LabelEN, tgt.BreadcrumbEN)
		}
	}
	for _, id := range []string{"settings.personal.appearance", "settings.personal.ui_mode", "settings.personal.theme"} {
		tgt, ok := LookupUITarget(id)
		if !ok {
			t.Fatalf("missing %s", id)
		}
		if !strings.Contains(tgt.BreadcrumbEN, "Settings › Personal › Display") {
			t.Errorf("%s BreadcrumbEN = %q, want Settings › Personal › Display", id, tgt.BreadcrumbEN)
		}
	}
	disp, _ := LookupUITarget("settings.personal.appearance")
	if disp.LabelEN != "Display" {
		t.Errorf("settings.personal.appearance LabelEN = %q, want Display", disp.LabelEN)
	}

	// 3. Personal Assistant lives under Personal scope (My coding agents).
	asst, ok := LookupUITarget("settings.personal.assistant")
	if !ok {
		t.Fatalf("missing settings.personal.assistant")
	}
	if asst.SettingsScope != "personal" || !strings.Contains(asst.BreadcrumbEN, "Settings › Personal › My coding agents") {
		t.Errorf("settings.personal.assistant = scope:%q breadcrumb:%q", asst.SettingsScope, asst.BreadcrumbEN)
	}
}
