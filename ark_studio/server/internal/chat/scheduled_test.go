// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// Suggest mode changes nothing: write tools (built-in and extra) become
// proposals; read tools run.
func TestScheduledRunSuggestProposes(t *testing.T) {
	f := newFakeModel(t,
		map[string]any{"content": "", "tool_calls": []any{toolCall("c1", "list_units", map[string]any{"limit": 5})}},
		map[string]any{"content": "", "tool_calls": []any{
			toolCall("c2", "add_tags", map[string]any{"ref": "S-0001", "tags": []any{"branch:pilot"}}),
			toolCall("c3", "create_unit", map[string]any{"type": "note", "title": "Summary"}),
			toolCall("c4", "link_units", map[string]any{"source": "$n1", "target": "S-0001", "relation": "part_of"}),
		}},
		map[string]any{"content": "Proposed a tag and a note."},
	)
	e, uid := pluginEnv(t, f.URL)
	ran := false
	before := countUnits(t, e)
	res, err := e.ScheduledRun(ScheduledRequest{Name: "Tags", Prompt: "Tag things", Suggest: true,
		Extra: []ExtraTool{{Name: "add_tags", Write: true, Spec: fnSpec("add_tags", "add", params(pyjson.NewObject())),
			Run: func(*pyjson.Object) (*pyjson.Object, error) { ran = true; return pyjson.NewObject("uid", uid), nil }}}})
	if err != nil {
		t.Fatal(err)
	}
	if ran || countUnits(t, e) != before {
		t.Fatal("suggest mode wrote")
	}
	if len(res.Proposals) != 3 || res.Reads != 1 || res.Steps != 3 || res.Message != "Proposed a tag and a note." {
		t.Fatalf("result: %+v", res)
	}
	if len(res.Touched) != 1 || res.Touched[0] != uid {
		t.Fatalf("touched: %v", res.Touched)
	}
}

// Apply mode writes as the run's actor, up to the write cap.
func TestScheduledRunApplyAndWriteCap(t *testing.T) {
	f := newFakeModel(t,
		map[string]any{"content": "", "tool_calls": []any{
			toolCall("c1", "create_unit", map[string]any{"type": "note", "title": "One"}),
			toolCall("c2", "create_unit", map[string]any{"type": "note", "title": "Two"}),
		}},
		map[string]any{"content": "Done."},
	)
	e, _ := pluginEnv(t, f.URL)
	e.Actor = "assistant:schedule:st_x"
	before := countUnits(t, e)
	res, err := e.ScheduledRun(ScheduledRequest{Name: "Notes", Prompt: "Make notes", MaxWrites: 1})
	if err != nil {
		t.Fatal(err)
	}
	if countUnits(t, e) != before+1 || len(res.Writes) != 1 || len(res.Touched) != 1 {
		t.Fatalf("write cap: %d units, %+v", countUnits(t, e)-before, res)
	}
	acts, err := e.Store.Activity(e.Ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range acts {
		if o, ok := a.(*pyjson.Object); ok && o.Value("actor") == "assistant:schedule:st_x" {
			found = true
		}
	}
	if !found {
		t.Fatal("the write is not logged as the task")
	}
}

// The step and token caps end a run that keeps calling tools.
func TestScheduledRunCaps(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": "", "tool_calls": []any{toolCall("c", "get_context", map[string]any{})}}}},
			"usage":   map[string]any{"total_tokens": 1000},
		})
	}))
	t.Cleanup(srv.Close)
	e, _ := pluginEnv(t, srv.URL)
	res, err := e.ScheduledRun(ScheduledRequest{Name: "Loop", Prompt: "Loop", MaxSteps: 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Steps != 3 || calls != 3 {
		t.Fatalf("steps: %+v calls %d", res, calls)
	}
	calls = 0
	res, err = e.ScheduledRun(ScheduledRequest{Name: "Loop", Prompt: "Loop", MaxSteps: 20, MaxTokens: 2500})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stopped != "tokens" || calls != 3 || res.Tokens != 3000 {
		t.Fatalf("tokens: %+v calls %d", res, calls)
	}
	if _, err := (&Env{Ctx: e.Ctx, Store: e.Store, Config: pyjson.NewObject()}).ScheduledRun(ScheduledRequest{Prompt: "x"}); err != ErrNoModel {
		t.Fatalf("no model: %v", err)
	}
}

// A Check that answers with an error keeps the call out of the proposals
// (the model gets the error and may correct it); other answers are added
// to what the model reads.
func TestScheduledRunSuggestCheck(t *testing.T) {
	f := newFakeModel(t,
		map[string]any{"content": "", "tool_calls": []any{
			toolCall("c1", "propose", map[string]any{"project": "nope"}),
			toolCall("c2", "propose", map[string]any{"project": "ok"}),
		}},
		map[string]any{"content": "done"},
	)
	e, _ := pluginEnv(t, f.URL)
	var answers []*pyjson.Object
	res, err := e.ScheduledRun(ScheduledRequest{Name: "Check", Prompt: "x", Suggest: true, ExtraOnly: true, MaxWrites: 1,
		Extra: []ExtraTool{{Name: "propose", Write: true, Spec: fnSpec("propose", "p", params(pyjson.NewObject())),
			Run: func(*pyjson.Object) (*pyjson.Object, error) { return pyjson.NewObject("proposed", true), nil },
			Check: func(args *pyjson.Object) *pyjson.Object {
				var out *pyjson.Object
				if args.Value("project") == "nope" {
					out = pyjson.NewObject("error", "unknown project")
				} else {
					out = pyjson.NewObject("warning", "line left out")
				}
				answers = append(answers, out)
				return out
			}}}})
	if err != nil {
		t.Fatal(err)
	}
	// Only the good call counts (the write cap of one is not used up by the bad one).
	if len(res.Proposals) != 1 || len(answers) != 2 {
		t.Fatalf("proposals: %v", res.Proposals)
	}
	raw := string(pyjson.Dumps(res.Transcript))
	if !jsonContains(raw, "unknown project") || !jsonContains(raw, "line left out") {
		t.Fatalf("the model did not see the check answers: %s", raw)
	}
}

func jsonContains(raw, s string) bool {
	b, _ := json.Marshal(s)
	return strings.Contains(raw, string(b[1:len(b)-1]))
}

// A reply cut off at the output limit ends in a call whose arguments are
// not JSON: it is not run, not sent back (the provider refuses such a
// conversation) and the model is asked to make it again.  The output limit
// of a run can be raised.
func TestScheduledRunDropsCutOffCall(t *testing.T) {
	cut := map[string]any{"id": "c2", "type": "function", "function": map[string]any{"name": "propose", "arguments": `{"item": "a", "confid`}}
	f := newFakeModel(t,
		map[string]any{"content": "", "tool_calls": []any{toolCall("c1", "propose", map[string]any{"item": "x"}), cut}},
		map[string]any{"content": "", "tool_calls": []any{toolCall("c3", "propose", map[string]any{"item": "a"})}},
		map[string]any{"content": "Done."},
	)
	e, _ := pluginEnv(t, f.URL)
	var got []string
	res, err := e.ScheduledRun(ScheduledRequest{Name: "P", Prompt: "p", Suggest: true, ExtraOnly: true, MaxOutput: 7000,
		Extra: []ExtraTool{{Name: "propose", Write: true, Spec: fnSpec("propose", "p", params(pyjson.NewObject())),
			Check: func(a *pyjson.Object) *pyjson.Object { got = append(got, pyjson.Str(a.Value("item"))); return nil }}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Proposals) != 2 || strings.Join(got, ",") != "x,a" || res.Message != "Done." {
		t.Fatalf("result: %+v %v", res, got)
	}
	second, _ := json.Marshal(f.requests[1]["messages"])
	if strings.Contains(string(second), `confid`) || !strings.Contains(string(second), "cut off") {
		t.Fatalf("second request: %s", second)
	}
	if mt, _ := f.requests[0]["max_tokens"].(float64); mt != 7000 {
		t.Fatalf("max_tokens: %v", f.requests[0]["max_tokens"])
	}
}

func TestScheduledRunWrapUpSavesProposalsAtTokenCap(t *testing.T) {
	var reqs []map[string]any
	responses := []map[string]any{
		// Turn 1: model runs a read tool and consumes 900 tokens (over 75% of 1000 cap).
		{
			"choices": []any{map[string]any{"message": map[string]any{
				"role": "assistant", "content": "",
				"tool_calls": []any{map[string]any{"id": "c1", "type": "function",
					"function": map[string]any{"name": "search", "arguments": `{}`}}},
			}}},
			"usage": map[string]any{"total_tokens": 900},
		},
		// Turn 2 (wrap-up write-only turn): model emits the proposal!
		{
			"choices": []any{map[string]any{"message": map[string]any{
				"role": "assistant", "content": "",
				"tool_calls": []any{map[string]any{"id": "c2", "type": "function",
					"function": map[string]any{"name": "propose_filing", "arguments": `{"item":"inb_1"}`}}},
			}}},
			"usage": map[string]any{"total_tokens": 200},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		idx := len(reqs)
		reqs = append(reqs, body)
		if idx >= len(responses) {
			idx = len(responses) - 1
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(responses[idx])
	}))
	defer srv.Close()

	env, _ := pluginEnv(t, srv.URL)
	res, err := env.ScheduledRun(ScheduledRequest{
		Name:         "inbox",
		Prompt:       "sort",
		Suggest:      true,
		ExtraOnly:    true,
		MaxSteps:     5,
		MaxTokens:    1000,
		WrapUpPrompt: "STOP SEARCHING AND PROPOSE NOW",
		MinProposals: 1,
		Extra: []ExtraTool{
			{Name: "search", Write: false, Spec: fnSpec("search", "s", params(pyjson.NewObject())),
				Run: func(*pyjson.Object) (*pyjson.Object, error) { return pyjson.NewObject("ok", true), nil }},
			{Name: "propose_filing", Write: true, Spec: fnSpec("propose_filing", "p", params(pyjson.NewObject()))},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Proposals) != 1 {
		t.Fatalf("expected 1 proposal from wrap-up turn, got %d (%+v)", len(res.Proposals), res)
	}
	if len(reqs) < 2 {
		t.Fatalf("expected at least 2 requests, got %d", len(reqs))
	}
	// Second request must expose ONLY write tools (propose_filing, not search) and include WrapUpPrompt.
	tools2, _ := reqs[1]["tools"].([]any)
	if len(tools2) != 1 {
		t.Fatalf("expected 1 write-only tool on wrap-up turn, got %d", len(tools2))
	}
	msgs2, _ := json.Marshal(reqs[1]["messages"])
	if !strings.Contains(string(msgs2), "STOP SEARCHING AND PROPOSE NOW") {
		t.Fatalf("wrap-up prompt missing from second request: %s", msgs2)
	}
}

// D-0681 / T-0797: MaxSteps == 0 means no default 8-step cutoff, and when the
// model finishes early in suggest mode without calling a write tool, WrapUpPrompt
// still triggers one write-only proposal turn.
func TestScheduledRunUnlimitedStepsAndEarlyWrapUp(t *testing.T) {
	responses := []map[string]any{}
	// 10 read-only turns (> old default of 8) followed by a text-only turn, then wrap-up proposal.
	for i := 0; i < 10; i++ {
		responses = append(responses, map[string]any{
			"content":    "",
			"tool_calls": []any{toolCall("r"+string(rune('a'+i)), "search", map[string]any{})},
		})
	}
	responses = append(responses,
		map[string]any{"content": "Gathered context."},
		map[string]any{"content": "Proposed roadmap.", "tool_calls": []any{toolCall("w1", "save_roadmap", map[string]any{"base_revision": 0, "roadmap": map[string]any{}})}},
	)
	f := newFakeModel(t, responses...)
	e, _ := pluginEnv(t, f.URL)
	res, err := e.ScheduledRun(ScheduledRequest{
		Name:         "维护路线图",
		Prompt:       "update roadmap",
		Suggest:      true,
		ExtraOnly:    true,
		MaxSteps:     0, // unlimited by default
		MaxWrites:    0, // unlimited by default
		WrapUpPrompt: "CALL SAVE_ROADMAP NOW",
		MinProposals: 1,
		Extra: []ExtraTool{
			{Name: "search", Write: false, Spec: fnSpec("search", "s", params(pyjson.NewObject())),
				Run: func(*pyjson.Object) (*pyjson.Object, error) { return pyjson.NewObject("ok", true), nil }},
			{Name: "save_roadmap", Write: true, Spec: fnSpec("save_roadmap", "w", params(pyjson.NewObject()))},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Steps != 12 || res.Stopped != "" || len(res.Proposals) != 1 {
		t.Fatalf("expected 12 steps (no 8-step cap) and 1 proposal, got steps=%d stopped=%q proposals=%d", res.Steps, res.Stopped, len(res.Proposals))
	}
}

func TestClampScheduledUnitOutput(t *testing.T) {
	big := strings.Repeat("中", maxScheduledUnitBodyRunes+500)
	out := pyjson.NewObject("unit", pyjson.NewObject("uid", "T-0001", "body", big))
	got := clampScheduledUnitOutput("get_unit", out)
	u := got.Value("unit").(*pyjson.Object)
	body := orEmpty(u.Value("body"))
	if !strings.Contains(body, "[truncated for scheduled run]") || len([]rune(body)) > maxScheduledUnitBodyRunes+64 {
		t.Fatalf("expected truncated body, got rune len=%d", len([]rune(body)))
	}
	if u.Value("body_truncated") != true {
		t.Fatalf("expected body_truncated=true, got %v", u.Value("body_truncated"))
	}
}

func TestScheduledRunEmptyReplySetsStoppedNotOK(t *testing.T) {
	// If both the main reply and the wrap-up reply come back empty with zero
	// proposals, ScheduledRun must mark Stopped instead of silently returning ok.
	f := newFakeModel(t,
		map[string]any{"content": ""},
		map[string]any{"content": ""},
	)
	e, _ := pluginEnv(t, f.URL)
	res, err := e.ScheduledRun(ScheduledRequest{
		Name:         "维护路线图",
		Prompt:       "update roadmap",
		Suggest:      true,
		ExtraOnly:    true,
		WrapUpPrompt: "CALL SAVE_ROADMAP NOW",
		MinProposals: 1,
		Extra: []ExtraTool{
			{Name: "save_roadmap", Write: true, Spec: fnSpec("save_roadmap", "w", params(pyjson.NewObject()))},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Stopped == "" || len(res.Proposals) != 0 {
		t.Fatalf("expected non-empty Stopped on empty wrap-up with 0 proposals, got stopped=%q proposals=%d", res.Stopped, len(res.Proposals))
	}
}
