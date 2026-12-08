// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

// failingTriage makes every model run fail with err (after the given calls).
func failingTriage(t *testing.T, err error) {
	t.Helper()
	old := inboxRunner
	inboxRunner = func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		return &chat.ScheduledResult{Proposals: []any{}}, err
	}
	t.Cleanup(func() { inboxRunner = old })
}

func proposalOf(t *testing.T, app *App, userID, id string) *pyjson.Object {
	t.Helper()
	row, ok, err := app.Org.InboxItem(context.Background(), userID, id)
	if err != nil || !ok {
		t.Fatalf("item %s: %v", id, err)
	}
	p := jsonObj(row.Str("proposal_json"))
	if p == nil {
		t.Fatalf("no proposal on %s (status %s)", id, row.Str("status"))
	}
	return p
}

func issueCode(p *pyjson.Object) string {
	if o, _ := p.Value("issue").(*pyjson.Object); o != nil {
		return pyjson.Str(o.Value("code"))
	}
	return ""
}

// inboxTwoProjects is the test app with a second project "WM HOI & Sandbox"
// and one pushed item; it returns the app, both project ids, the owner's
// user id and the item id.
func inboxTwoProjects(t *testing.T, title string) (*App, string, string, string, string) {
	t.Helper()
	app, team := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	r := gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "WM HOI & Sandbox"}, owner)
	summary, _ := r.body["summary"].(map[string]any)
	hoi, _ := summary["id"].(string)
	if r.code != 200 || hoi == "" {
		t.Fatalf("create project: %d %s", r.code, r.raw)
	}
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{Threshold: 0.85}); err != nil {
		t.Fatal(err)
	}
	secret, _ := newInboxToken(t, app, "owner", nil)
	id := pushItem(t, app, secret, map[string]any{"title": title, "kind": "todo", "source": "infohub"}).body["id"].(string)
	return app, team, hoi, ownerID, id
}

func addNote(t *testing.T, app *App, userID, id, note string) {
	t.Helper()
	row, _, _ := app.Org.InboxItem(context.Background(), userID, id)
	if _, err := app.Org.AddInboxGuidance(context.Background(), userID, id, "owner", note, inboxProposalBrief(jsonObj(row.Str("proposal_json")))); err != nil {
		t.Fatal(err)
	}
}

func TestInboxResolveFuzzy(t *testing.T) {
	cands := []inboxCandidate{
		{inboxProject: inboxProject{ID: "prj_a", Name: "WM HOI & Sandbox", Alias: "hoi-generation"},
			lines: [][2]string{{"branch:sandbox/agents", "sandbox/agents"}, {"branch:sandbox/literature", "sandbox/literature"},
				{"branch:wm-hoi/literature", "wm-hoi/literature"}, {"branch:meta", "meta"}}},
		{inboxProject: inboxProject{ID: "prj_b", Name: "PredActorV2", Alias: "predactor-v2"}},
		{inboxProject: inboxProject{ID: "prj_c", Name: "Team"}},
		{inboxProject: inboxProject{ID: "prj_d", Name: "Team Two"}},
	}
	for q, want := range map[string]string{"prj_b": "prj_b", "HOI": "prj_a", "hoi_generation": "prj_a", "HOI_Generation": "prj_a",
		"wm hoi & sandbox": "prj_a", "predactorv2": "prj_b", "team": "prj_c", "two": "prj_d", "Tea": "", "nothing": "", "": ""} {
		c, ok := inboxResolveProject(q, cands)
		if (want == "") == ok || (ok && c.ID != want) {
			t.Errorf("project %q: got %q ok=%v, want %q", q, c.ID, ok, want)
		}
	}
	hoi := cands[0]
	for q, want := range map[string]string{"branch:sandbox/agents": "branch:sandbox/agents", "sandbox/agents": "branch:sandbox/agents",
		"Agents": "branch:sandbox/agents", "META": "branch:meta", "literature": "", "RUA": "", "wm-hoi/Literature": "branch:wm-hoi/literature"} {
		tag, _, ok := inboxResolveLine(q, hoi)
		if (want == "") == ok || tag != want {
			t.Errorf("line %q: got %q ok=%v, want %q", q, tag, ok, want)
		}
	}
	for q, want := range map[string]string{"RUA": "branch:rua", "branch:RUA": "branch:rua", "Sandbox/RUA works": "branch:sandbox/rua-works", "  /  ": ""} {
		if tag, _ := inboxNewLine(q, hoi); tag != want {
			t.Errorf("new line %q: got %q, want %q", q, tag, want)
		}
	}
}

// The case seen in production: the note names the project loosely ("HOI")
// and a line that does not exist ("RUA").  The model's proposal is kept with
// a new line, follows the note (confidence), and is not filed automatically.
func TestInboxNoteFuzzyProjectNewLine(t *testing.T) {
	app, _, hoi, ownerID, id := inboxTwoProjects(t, "把 nw 的模型加入 RUA related works")
	ctx := context.Background()
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{AutoApply: true, Threshold: 0.5}); err != nil {
		t.Fatal(err)
	}
	addNote(t, app, ownerID, id, "HOI项目里面的RUA线")
	var checked []*pyjson.Object
	fakeTriage(t, func(req chat.ScheduledRequest) []any {
		for _, x := range req.Extra {
			if x.Name == "propose_filing" && x.Check != nil {
				checked = append(checked, x.Check(pyjson.NewObject("item", id, "project", "HOI_Gen", "confidence", 0.9)))
				checked = append(checked, x.Check(pyjson.NewObject("item", id, "project", "HOI", "line", "RUA", "confidence", 0.4)))
			}
		}
		return []any{filing(id, "project", "HOI", "line", "RUA", "type", "related_work", "confidence", 0.4, "reason", "note")}
	})
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	if len(checked) != 2 || !checked[0].Has("error") || checked[0].Value("projects") == nil || checked[1] == nil || checked[1].Value("new_line") != "branch:rua" {
		t.Fatalf("tool feedback: %v", checked)
	}
	p := proposalOf(t, app, ownerID, id)
	conf, _ := p.Value("confidence").(float64)
	if p.Value("project") != hoi || p.Value("line") != "branch:rua" || p.Value("new_line") != true || p.Value("by") != "assistant" ||
		conf < 0.8 || p.Value("guided") != true || issueCode(p) != "" {
		t.Fatalf("proposal: %s", pyjson.Dumps(p))
	}
	if row, _, _ := app.Org.InboxItem(ctx, ownerID, id); row.Str("status") != "proposed" {
		t.Fatalf("a new line was filed automatically: %s", row.Str("status"))
	}
	// Accepting creates the line.
	acc := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/accept", map[string]any{}, sessionCookie(app, "owner"))
	if acc.code != 200 {
		t.Fatalf("accept: %d %s", acc.code, acc.raw)
	}
	b, err := app.inboxOpenProject(ctx, hoi).Store.Branches(ctx)
	if err != nil || !strings.Contains(string(pyjson.Dumps(b)), `"branch:rua"`) {
		t.Fatalf("line not created: %v %s", err, pyjson.Dumps(b))
	}
}

// A line the model invents without new_line (and the note does not name)
// is left out with a reason; the rest of the proposal stays the model's.
func TestInboxLineMissingKeepsModelProposal(t *testing.T) {
	app, team, _, ownerID, id := inboxTwoProjects(t, "Read the HOI survey")
	addNote(t, app, ownerID, id, "put it in Team")
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(id, "project", team, "line", "vision", "parent", "NOPE-1", "confidence", 0.3)}
	})
	if _, err := app.triageInbox(context.Background(), ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	p := proposalOf(t, app, ownerID, id)
	// Not replaced by the word match (which would pick the HOI project).
	if p.Value("by") != "assistant" || p.Value("project") != team || p.Value("line") != "" || p.Value("parent") != "" || issueCode(p) != "parent_missing" {
		t.Fatalf("proposal: %s", pyjson.Dumps(p))
	}
	if conf, _ := p.Value("confidence").(float64); conf < 0.8 {
		t.Fatalf("a proposal that follows the note is not likely: %v", conf)
	}
}

// A model error never falls back silently: the previous Assistant
// suggestion stays with the error, or the word match carries the reason.
func TestInboxModelErrorReason(t *testing.T) {
	app, team, hoi, ownerID, id := inboxTwoProjects(t, "Lunch plans")
	ctx := context.Background()
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(id, "project", team, "confidence", 0.5)}
	})
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	addNote(t, app, ownerID, id, "this belongs in HOI")
	failingTriage(t, errors.New("DeepSeek request failed: 502 Bad Gateway"))
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err == nil {
		t.Fatal("the model error was swallowed")
	}
	p := proposalOf(t, app, ownerID, id)
	issue, _ := p.Value("issue").(*pyjson.Object)
	if p.Value("by") != "assistant" || p.Value("project") != team || issue == nil || issue.Value("code") != "model_error" ||
		issue.Value("kept") != true || !strings.Contains(pyjson.Str(issue.Value("detail")), "502") {
		t.Fatalf("kept proposal: %s", pyjson.Dumps(p))
	}
	// The card reason reaches the list.
	if l := gpuCall(t, app, "GET", "/api/inbox", nil, sessionCookie(app, "owner")); !strings.Contains(l.raw, "model_error") {
		t.Fatalf("list lacks the reason: %s", l.raw)
	}

	// Without an earlier Assistant suggestion the word match follows the note, with the reason.
	secret, _ := newInboxToken(t, app, "owner", map[string]any{"label": "other"})
	id2 := pushItem(t, app, secret, map[string]any{"title": "Dinner"}).body["id"].(string)
	addNote(t, app, ownerID, id2, "HOI项目")
	failingTriage(t, context.DeadlineExceeded)
	_, _ = app.triageInbox(ctx, ownerID, []string{id2}, "")
	p2 := proposalOf(t, app, ownerID, id2)
	issue2, _ := p2.Value("issue").(*pyjson.Object)
	if p2.Value("by") != "heuristic" || p2.Value("project") != hoi || p2.Value("reason_code") != "note" || issue2 == nil ||
		issue2.Value("code") != "model_error" || issue2.Value("detail") != "timed out" {
		t.Fatalf("fallback: %s", pyjson.Dumps(p2))
	}
}

// Without a model a note cannot take effect: the card says so, and the
// word match still reads the note.
func TestInboxNoModelNoteReason(t *testing.T) {
	app, _, hoi, ownerID, id := inboxTwoProjects(t, "Something to file")
	private := t.TempDir()
	if err := os.WriteFile(filepath.Join(private, "assistant.json"), []byte(`{"api_key": ""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_PRIVATE_DIR", private)
	old := inboxRunner
	inboxRunner = nil
	t.Cleanup(func() { inboxRunner = old })
	addNote(t, app, ownerID, id, "goes to the hoi-generation project")
	if _, err := app.triageInbox(context.Background(), ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	p := proposalOf(t, app, ownerID, id)
	if issueCode(p) != "no_model" || p.Value("project") != hoi || p.Value("by") != "heuristic" {
		t.Fatalf("no model: %s", pyjson.Dumps(p))
	}
}

// The model answers nothing usable: the rejection is the reason.
func TestInboxRejectedProposalReason(t *testing.T) {
	app, team, _, ownerID, id := inboxTwoProjects(t, "Team lunch")
	addNote(t, app, ownerID, id, "Lab project")
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(id, "project", "Lab", "confidence", 0.9)}
	})
	if _, err := app.triageInbox(context.Background(), ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	p := proposalOf(t, app, ownerID, id)
	if issueCode(p) != "rejected" || p.Value("project") != team || !strings.Contains(string(pyjson.Dumps(p)), "unknown project Lab") {
		t.Fatalf("rejected: %s", pyjson.Dumps(p))
	}
}

// "Propose again" outlives the request deadline: the answer comes back
// while the model still runs, and its suggestion is stored afterwards.
func TestInboxResuggestOutlivesRequest(t *testing.T) {
	app, _, hoi, ownerID, id := inboxTwoProjects(t, "Slow one")
	oldWait := inboxTriageWait
	inboxTriageWait = 50 * time.Millisecond
	t.Cleanup(func() { inboxTriageWait = oldWait })
	release := make(chan struct{})
	finished := make(chan struct{})
	old := inboxRunner
	inboxRunner = func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		<-release
		if err := env.Ctx.Err(); err != nil {
			t.Errorf("the run lost its context: %v", err)
		}
		return &chat.ScheduledResult{Proposals: []any{filing(id, "project", hoi, "confidence", 0.7)}}, nil
	}
	t.Cleanup(func() { inboxRunner = old })
	r := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/triage", map[string]any{"note": "HOI please"}, sessionCookie(app, "owner"))
	if r.code != 200 || r.body["running"] != true {
		t.Fatalf("triage: %d %s", r.code, r.raw)
	}
	go func() {
		defer close(finished)
		for range 200 {
			row, _, _ := app.Org.InboxItem(context.Background(), ownerID, id)
			if p := jsonObj(row.Str("proposal_json")); p != nil && p.Value("project") == hoi {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	close(release)
	<-finished
	if p := proposalOf(t, app, ownerID, id); p.Value("project") != hoi || p.Value("by") != "assistant" {
		t.Fatalf("late proposal: %s", pyjson.Dumps(p))
	}
}

// A note that keeps the project but asks for something else (another
// session) is followed: the confidence is not lowered as for a repeat
// (T-0216: "交给正在跑实验的会话" dropped a correct proposal to 0.45).
func TestInboxNoteSameProjectChangeKeepsConfidence(t *testing.T) {
	app, team, _, ownerID, id := inboxTwoProjects(t, "Run the comparison")
	ctx := context.Background()
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(id, "project", team, "confidence", 0.6)}
	})
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	addNote(t, app, ownerID, id, "give it to whoever runs experiments")
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(id, "project", team, "type", "question", "line", "experiments", "new_line", true, "confidence", 0.85)}
	})
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	if conf, _ := proposalOf(t, app, ownerID, id).Value("confidence").(float64); conf != 0.85 {
		t.Fatalf("a changed proposal lost its confidence: %v", conf)
	}
	// The same suggestion again, although the note answered it: unsure.
	addNote(t, app, ownerID, id, "not that either")
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	if conf, _ := proposalOf(t, app, ownerID, id).Value("confidence").(float64); conf > 0.45 {
		t.Fatalf("a repeated proposal kept its confidence: %v", conf)
	}
}

// Items the model did not answer (word match with no_answer or
// model_error) are tried again by the next batch run; answered ones are not.
func TestInboxBatchRetriesModelMissed(t *testing.T) {
	app, team, _, ownerID, id := inboxTwoProjects(t, "Team planning notes")
	ctx := context.Background()
	fakeTriage(t, func(chat.ScheduledRequest) []any { return []any{} })
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if p := proposalOf(t, app, ownerID, id); p.Value("by") != "heuristic" || issueCode(p) != "no_answer" {
		t.Fatalf("fallback: %s", pyjson.Dumps(p))
	}
	app.inbox.mu.Lock()
	app.inbox.tried = map[string]time.Time{}
	app.inbox.mu.Unlock()
	var seen []string
	fakeTriage(t, func(req chat.ScheduledRequest) []any {
		for _, x := range req.Extra {
			if x.Name == "inbox_items" {
				out, _ := x.Run(pyjson.NewObject())
				for _, it := range out.Value("items").([]any) {
					seen = append(seen, pyjson.Str(it.(*pyjson.Object).Value("id")))
				}
			}
		}
		return []any{filing(id, "project", team, "confidence", 0.7)}
	})
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != id {
		t.Fatalf("not retried: %v", seen)
	}
	if p := proposalOf(t, app, ownerID, id); p.Value("by") != "assistant" {
		t.Fatalf("retry result: %s", pyjson.Dumps(p))
	}
	app.inbox.mu.Lock()
	app.inbox.tried = map[string]time.Time{}
	app.inbox.mu.Unlock()
	seen = nil
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 0 {
		t.Fatalf("an answered item was sorted again: %v", seen)
	}
}
func TestInboxUnrelatedProposal(t *testing.T) {
	app, _, _, userID, item := inboxTwoProjects(t, "parcel pickup")
	ctx := context.Background()
	if err := app.Org.SetInboxPrefs(ctx, userID, org.InboxPrefs{AutoApply: true, Threshold: 0.4}); err != nil {
		t.Fatal(err)
	}
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(item, "project", "", "unrelated", true, "reason", "personal delivery", "confidence", 1.0)}
	})
	if _, err := app.triageInbox(ctx, userID, []string{item}, ""); err != nil {
		t.Fatal(err)
	}
	p := proposalOf(t, app, userID, item)
	if p.Value("unrelated") != true || p.Value("by") != "assistant" || p.Has("project") {
		t.Fatal("expected unrelated assistant proposal")
	}
	owner := sessionCookie(app, "owner")
	path := "/api/inbox/items/" + item
	if r := gpuCall(t, app, "POST", path+"/accept", map[string]any{}, owner); r.code != 400 {
		t.Fatalf("accepted unrelated: %d", r.code)
	}
	if r := gpuCall(t, app, "POST", path+"/reject", map[string]any{"if_unrelated": true}, owner); r.code != 200 {
		t.Fatalf("reject: %d %s", r.code, r.raw)
	}
}
