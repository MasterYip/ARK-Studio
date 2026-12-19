// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sqlitedb"
)

// inboxTestApp: the account-mode app of authDesktopApp (owner; ana and vic
// with read grants on "Team"), with the arrival triage switched off.
func inboxTestApp(t *testing.T) (*App, string) {
	t.Helper()
	app, pid := authDesktopApp(t)
	app.Cfg.InboxTriageDelay = -1
	return app, pid
}

// newInboxToken creates a push token for user and returns its secret (kept
// in memory only).
func newInboxToken(t *testing.T, app *App, user string, body map[string]any) (string, string) {
	t.Helper()
	if body == nil {
		body = map[string]any{"label": "InfoHub"}
	}
	r := gpuCall(t, app, "POST", "/api/personal/inbox-tokens", body, sessionCookie(app, user))
	secret, _ := r.body["token"].(string)
	item, _ := r.body["item"].(map[string]any)
	id, _ := item["id"].(string)
	if r.code != 200 || !strings.HasPrefix(secret, "arki_") || id == "" {
		t.Fatalf("create inbox token: %d %s", r.code, r.errCode())
	}
	return secret, id
}

func inboxBearerH(secret string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + secret}
}

func pushItem(t *testing.T, app *App, secret string, body map[string]any) gpuReply {
	t.Helper()
	return gpuCall(t, app, "POST", "/api/inbox/v1/items", body, inboxBearerH(secret))
}

func TestInboxPushTokenScope(t *testing.T) {
	t.Parallel()
	app, projectID := inboxTestApp(t)
	secret, tokID := newInboxToken(t, app, "owner", nil)

	// The token works on the push API.
	if r := gpuCall(t, app, "GET", "/api/inbox/v1/ping", nil, inboxBearerH(secret)); r.code != 200 || r.body["label"] != "InfoHub" || r.body["user"] != "owner" {
		t.Fatalf("ping: %d %s", r.code, r.raw)
	}
	r := pushItem(t, app, secret, map[string]any{"title": "Read the new SLAM paper", "body": "From the group chat", "kind": "todo",
		"source": "infohub", "source_url": "https://infohub.example.com/unit/42", "idempotency_key": "infohub-unit-42",
		"channel": "Lab group", "sender": "Ana", "due_at": "2026-12-01", "tags": []any{"paper"}})
	id, _ := r.body["id"].(string)
	if r.code != 201 || !strings.HasPrefix(id, "inb_") || r.body["status"] != "pending" || r.body["duplicate"] != false {
		t.Fatalf("push: %d %s", r.code, r.raw)
	}
	statusURL, _ := r.body["status_url"].(string)
	if s := gpuCall(t, app, "GET", statusURL, nil, inboxBearerH(secret)); s.code != 200 || s.body["status"] != "pending" {
		t.Fatalf("status: %d %s", s.code, s.raw)
	}
	// Idempotent: the same key returns the same item.
	again := pushItem(t, app, secret, map[string]any{"title": "Read the new SLAM paper (edited)", "idempotency_key": "infohub-unit-42"})
	if again.code != 200 || again.body["id"] != id || again.body["duplicate"] != true {
		t.Fatalf("duplicate: %d %s", again.code, again.raw)
	}
	// source_ref alone also deduplicates (per source).
	a1 := pushItem(t, app, secret, map[string]any{"title": "x", "source": "wechat", "source_ref": "msg-1"})
	a2 := pushItem(t, app, secret, map[string]any{"title": "x", "source": "wechat", "source_ref": "msg-1"})
	if a1.code != 201 || a2.code != 200 || a1.body["id"] != a2.body["id"] {
		t.Fatalf("source_ref idempotency: %d %d", a1.code, a2.code)
	}

	// Nothing else answers to the push token.
	h := inboxBearerH(secret)
	h["X-ARK-Project"] = projectID
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/units"}, {"GET", "/api/project"}, {"GET", "/api/projects"}, {"GET", "/api/graph"},
		{"GET", "/api/agent/v1/whoami"}, {"GET", "/api/agent/v1/units"}, {"GET", "/api/agent/v1/context"},
		{"POST", "/api/agent/v1/units"}, {"POST", "/api/units"}, {"GET", "/api/inbox"}, {"GET", "/api/inbox/count"},
		{"POST", "/api/inbox/items/" + id + "/accept"}, {"GET", "/api/personal/inbox-tokens"},
		{"POST", "/api/personal/inbox-tokens"}, {"DELETE", "/api/personal/inbox-tokens/" + tokID},
		{"GET", "/api/personal/agent-tokens"}, {"GET", "/api/export"}, {"GET", "/api/inbox/v1/items"},
		{"DELETE", "/api/inbox/v1/items/" + id}, {"GET", "/api/inbox/v1/other"},
	} {
		var body any
		if c.method == "POST" {
			body = map[string]any{"type": "task", "title": "nope"}
		}
		if got := gpuCall(t, app, c.method, c.path, body, h); got.code < 400 {
			t.Errorf("%s %s answered %d to a push token", c.method, c.path, got.code)
		}
	}

	// Another person's token cannot see the item.
	anaSecret, _ := newInboxToken(t, app, "ana", nil)
	if s := gpuCall(t, app, "GET", statusURL, nil, inboxBearerH(anaSecret)); s.code != 404 {
		t.Fatalf("other token read the status: %d", s.code)
	}
	// ana has read access only: pushing into the project is refused.
	if f := pushItem(t, app, anaSecret, map[string]any{"title": "x", "project": projectID}); f.code != 403 || f.errCode() != "INBOX_PROJECT_FORBIDDEN" {
		t.Fatalf("project forbidden: %d %s", f.code, f.raw)
	}

	// Secrets are refused.
	leak := pushItem(t, app, secret, map[string]any{"title": "keys", "body": "token ghp_" + strings.Repeat("a1B2", 9)})
	if leak.code != 422 || leak.errCode() != "INBOX_SECRET_REFUSED" {
		t.Fatalf("secret: %d %s", leak.code, leak.raw)
	}
	// Validation and size.
	if bad := pushItem(t, app, secret, map[string]any{"title": ""}); bad.code != 400 || bad.errCode() != "INBOX_INVALID" {
		t.Fatalf("empty title: %d %s", bad.code, bad.raw)
	}
	if bad := pushItem(t, app, secret, map[string]any{"title": "x", "kind": "spaceship"}); bad.code != 400 {
		t.Fatalf("bad kind: %d", bad.code)
	}
	if big := pushItem(t, app, secret, map[string]any{"title": "x", "body": strings.Repeat("a", 70000)}); big.code != 413 || big.errCode() != "INBOX_TOO_LARGE" {
		t.Fatalf("too large: %d %s", big.code, big.raw)
	}

	// Revoked: refused everywhere.
	if d := gpuCall(t, app, "DELETE", "/api/personal/inbox-tokens/"+tokID, nil, mergeHeaders(sessionCookie(app, "owner"), map[string]string{"Origin": "http://127.0.0.1:8765"})); d.code != 200 {
		t.Fatalf("revoke: %d %s", d.code, d.raw)
	}
	if p := gpuCall(t, app, "GET", "/api/inbox/v1/ping", nil, inboxBearerH(secret)); p.code != 401 || p.errCode() != "INBOX_TOKEN_INVALID" {
		t.Fatalf("revoked ping: %d %s", p.code, p.raw)
	}
	if p := pushItem(t, app, secret, map[string]any{"title": "after revoke"}); p.code != 401 {
		t.Fatalf("revoked push: %d", p.code)
	}

	// Audit entries.
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	rows := orgRows(t, app, "SELECT action FROM audit WHERE user_id=? AND action LIKE '%inbox%'", ownerID)
	actions := map[string]bool{}
	for _, row := range rows {
		actions[row.Str("action")] = true
	}
	for _, want := range []string{"personal.inbox_token.create", "inbox.push", "inbox.push.refused", "personal.inbox_token.revoke"} {
		if !actions[want] {
			t.Errorf("audit misses %s (have %v)", want, actions)
		}
	}
	// Only the hash is stored.
	toks := orgRows(t, app, "SELECT token_hash, prefix FROM inbox_tokens")
	for _, row := range toks {
		if row.Str("token_hash") == secret || len(row.Str("prefix")) > 9 {
			t.Fatal("the secret is stored")
		}
	}
}

func orgRows(t *testing.T, app *App, query string, args ...any) []sqlitedb.Row {
	t.Helper()
	var out []sqlitedb.Row
	err := app.Org.DB.Read(context.Background(), func(q sqlitedb.Querier) error {
		var err error
		out, err = sqlitedb.Query(context.Background(), q, query, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func inboxPrefsOn() org.InboxPrefs { return org.InboxPrefs{AutoApply: true, Threshold: 0.5} }

func mergeHeaders(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func TestInboxPushRateLimit(t *testing.T) {
	app, _ := inboxTestApp(t)
	secret, _ := newInboxToken(t, app, "owner", nil)
	for i := 0; i < 30; i++ {
		if r := pushItem(t, app, secret, map[string]any{"title": "item"}); r.code != 201 {
			t.Fatalf("push %d: %d %s", i, r.code, r.raw)
		}
	}
	r := pushItem(t, app, secret, map[string]any{"title": "one too many"})
	if r.code != 429 || r.errCode() != "INBOX_RATE_LIMITED" {
		t.Fatalf("rate limit: %d %s", r.code, r.raw)
	}
	// Bad tokens are throttled per client.
	for i := 0; i < 25; i++ {
		gpuCall(t, app, "GET", "/api/inbox/v1/ping", nil, inboxBearerH("arki_wrongwrongwrongwrong"))
	}
	if r := gpuCall(t, app, "GET", "/api/inbox/v1/ping", nil, inboxBearerH("arki_wrongwrongwrongwrong")); r.code != 429 {
		t.Fatalf("guessing not throttled: %d", r.code)
	}
	// A valid token is never throttled by failed guesses.
	if r := gpuCall(t, app, "GET", "/api/inbox/v1/ping", nil, inboxBearerH(secret)); r.code != 200 {
		t.Fatalf("valid token throttled: %d", r.code)
	}
}

// fakeTriage answers with the given propose_filing calls.
func fakeTriage(t *testing.T, calls func(req chat.ScheduledRequest) []any) {
	t.Helper()
	old := inboxRunner
	inboxRunner = func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
		if !req.ExtraOnly || !req.Suggest {
			t.Error("triage must be a suggest run with the Inbox tools only")
		}
		return &chat.ScheduledResult{Message: "done", Proposals: calls(req)}, nil
	}
	t.Cleanup(func() { inboxRunner = old })
}

func filing(item string, kv ...any) any {
	args := pyjson.NewObject("item", item)
	for i := 0; i+1 < len(kv); i += 2 {
		args.Set(kv[i].(string), kv[i+1])
	}
	return pyjson.NewObject("op", "propose_filing", "args", args)
}

func TestInboxTriageAcceptReject(t *testing.T) {
	app, projectID := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	h := mergeHeaders(owner, map[string]string{"X-ARK-Project": projectID})
	topic := gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "SLAM reading list"}, h)
	parentUID, _ := topic.body["unit"].(map[string]any)["uid"].(string)
	if parentUID == "" {
		t.Fatalf("parent: %d %s", topic.code, topic.raw)
	}
	secret, _ := newInboxToken(t, app, "owner", nil)
	first := pushItem(t, app, secret, map[string]any{"title": "Read LIO-SAM", "kind": "todo", "source": "infohub",
		"source_url": "https://infohub.example.com/unit/7", "idempotency_key": "infohub-unit-7", "channel": "Lab group"})
	second := pushItem(t, app, secret, map[string]any{"title": "Lunch menu", "source": "wechat"})
	id1, id2 := first.body["id"].(string), second.body["id"].(string)

	fakeTriage(t, func(req chat.ScheduledRequest) []any {
		return []any{
			filing(id1, "project", projectID, "parent", parentUID, "type", "task", "title", "Read LIO-SAM", "agent", "mine", "confidence", 0.9, "reason", "reading list"),
			filing(id2, "project", "prj_not_mine", "confidence", 0.95), // not the person's: dropped
		}
	})
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	// Propose only (automatic filing is on by default): this test accepts by hand.
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{Threshold: 0.85}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	list := gpuCall(t, app, "GET", "/api/inbox", nil, owner)
	if list.code != 200 {
		t.Fatalf("list: %d %s", list.code, list.raw)
	}
	byID := map[string]map[string]any{}
	for _, it := range list.body["items"].([]any) {
		m := it.(map[string]any)
		byID[m["id"].(string)] = m
	}
	p1, _ := byID[id1]["proposal"].(map[string]any)
	if byID[id1]["status"] != "proposed" || p1["project"] != projectID || p1["parent"] != parentUID || p1["by"] != "assistant" {
		t.Fatalf("proposal 1: %v", byID[id1])
	}
	if p2, _ := byID[id2]["proposal"].(map[string]any); p2 != nil && p2["project"] == "prj_not_mine" {
		t.Fatalf("a project outside the person's access was proposed: %v", p2)
	}
	if list.body["unseen"].(float64) != 2 {
		t.Fatalf("unseen: %v", list.body["unseen"])
	}

	// Accept: the unit is created in the project, under the parent, with the source.
	acc := gpuCall(t, app, "POST", "/api/inbox/items/"+id1+"/accept", map[string]any{}, owner)
	unit, _ := acc.body["unit"].(map[string]any)
	if acc.code != 200 || unit == nil {
		t.Fatalf("accept: %d %s", acc.code, acc.raw)
	}
	uid := unit["uid"].(string)
	got := gpuCall(t, app, "GET", "/api/units/"+uid, nil, h)
	u, _ := got.body["unit"].(map[string]any)
	if u == nil {
		u = got.body
	}
	if u["source_ref"] != "https://infohub.example.com/unit/7" || u["origin"] != "inbox" || u["title"] != "Read LIO-SAM" {
		t.Fatalf("unit: %s", got.raw)
	}
	if !strings.Contains(got.raw, parentUID) || !strings.Contains(got.raw, "via Inbox (InfoHub)") {
		t.Fatalf("unit is not linked to the parent or lacks the source line: %s", got.raw)
	}
	item := acc.body["item"].(map[string]any)
	if item["status"] != "filed" || item["filed_uid"] != uid || item["filed_project"] != projectID {
		t.Fatalf("item after accept: %v", item)
	}
	// The status endpoint shows filed to the pushing token.
	if s := gpuCall(t, app, "GET", "/api/inbox/v1/items/"+id1, nil, inboxBearerH(secret)); s.body["status"] != "filed" {
		t.Fatalf("status after accept: %s", s.raw)
	}
	if again := gpuCall(t, app, "POST", "/api/inbox/items/"+id1+"/accept", map[string]any{}, owner); again.code != 409 {
		t.Fatalf("accepted twice: %d", again.code)
	}

	// Reject and reopen.
	rej := gpuCall(t, app, "POST", "/api/inbox/items/"+id2+"/reject", map[string]any{}, owner)
	if rej.code != 200 || rej.body["item"].(map[string]any)["status"] != "rejected" {
		t.Fatalf("reject: %d %s", rej.code, rej.raw)
	}
	if s := gpuCall(t, app, "GET", "/api/inbox/v1/items/"+id2, nil, inboxBearerH(secret)); s.body["status"] != "rejected" {
		t.Fatalf("status after reject: %s", s.raw)
	}
	if re := gpuCall(t, app, "POST", "/api/inbox/items/"+id2+"/reopen", map[string]any{}, owner); re.code != 200 {
		t.Fatalf("reopen: %d", re.code)
	}
	// Edit on accept: a different title and no parent.
	ed := gpuCall(t, app, "POST", "/api/inbox/items/"+id2+"/accept", map[string]any{"project": projectID, "title": "Team lunch", "type": "note", "parent": ""}, owner)
	if ed.code != 200 || ed.body["unit"].(map[string]any)["title"] != "Team lunch" {
		t.Fatalf("edited accept: %d %s", ed.code, ed.raw)
	}
	if c := gpuCall(t, app, "GET", "/api/inbox/count", nil, owner); c.body["open"].(float64) != 0 {
		t.Fatalf("open count: %s", c.raw)
	}
	// Filed items are listed under filed.
	if f := gpuCall(t, app, "GET", "/api/inbox?status=filed", nil, owner); len(f.body["items"].([]any)) != 2 {
		t.Fatalf("filed list: %s", f.raw)
	}
}

func TestInboxBulkAcceptAndAutoApply(t *testing.T) {
	app, projectID := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	secret, _ := newInboxToken(t, app, "owner", nil)
	var ids []string
	for _, title := range []string{"one", "two"} {
		r := pushItem(t, app, secret, map[string]any{"title": title})
		ids = append(ids, r.body["id"].(string))
	}
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(ids[0], "project", projectID, "confidence", 0.5), filing(ids[1], "project", projectID, "confidence", 0.5)}
	})
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	bulk := gpuCall(t, app, "POST", "/api/inbox/accept", map[string]any{"ids": []any{ids[0], ids[1]}}, owner)
	if bulk.code != 200 || bulk.body["filed"].(float64) != 2 {
		t.Fatalf("bulk: %d %s", bulk.code, bulk.raw)
	}

	// Auto-apply files confident model proposals only.
	if r := gpuCall(t, app, "POST", "/api/inbox/prefs", map[string]any{"auto_apply": true, "threshold": 0.8}, owner); r.code != 200 {
		t.Fatalf("prefs: %d %s", r.code, r.raw)
	}
	sure := pushItem(t, app, secret, map[string]any{"title": "sure"}).body["id"].(string)
	unsure := pushItem(t, app, secret, map[string]any{"title": "unsure"}).body["id"].(string)
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(sure, "project", projectID, "confidence", 0.9), filing(unsure, "project", projectID, "confidence", 0.6)}
	})
	if _, err := app.triageInbox(ctx, ownerID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if row, _, _ := app.Org.InboxItem(ctx, ownerID, sure); row.Str("status") != "filed" || row.Str("decided_by") != "assistant:inbox" {
		t.Fatalf("auto-apply: %s %s", row.Str("status"), row.Str("decided_by"))
	}
	if row, _, _ := app.Org.InboxItem(ctx, ownerID, unsure); row.Str("status") != "proposed" {
		t.Fatalf("low confidence was applied: %s", row.Str("status"))
	}
}

func TestInboxNoCrossUserLeak(t *testing.T) {
	app, projectID := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	ana := sessionCookie(app, "ana")
	secret, _ := newInboxToken(t, app, "owner", nil)
	id := pushItem(t, app, secret, map[string]any{"title": "owner's private note"}).body["id"].(string)

	if r := gpuCall(t, app, "GET", "/api/inbox", nil, ana); r.code != 200 || len(r.body["items"].([]any)) != 0 || strings.Contains(r.raw, "private note") {
		t.Fatalf("ana sees owner's items: %d %s", r.code, r.raw)
	}
	for _, op := range []string{"accept", "reject", "reopen", "delete", "triage"} {
		if r := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/"+op, map[string]any{"project": projectID}, ana); r.code != 404 {
			t.Errorf("ana %s on owner's item: %d", op, r.code)
		}
	}
	// ana can read "Team" but not write it: not offered, not proposed, not filed.
	ctx := context.Background()
	anaSecret, _ := newInboxToken(t, app, "ana", nil)
	anaItem := pushItem(t, app, anaSecret, map[string]any{"title": "Team idea"}).body["id"].(string)
	if r := gpuCall(t, app, "GET", "/api/inbox", nil, ana); len(r.body["projects"].([]any)) != 0 {
		t.Fatalf("read-only project offered: %s", r.raw)
	}
	fakeTriage(t, func(chat.ScheduledRequest) []any {
		return []any{filing(anaItem, "project", projectID, "confidence", 0.99)}
	})
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if _, err := app.triageInbox(ctx, anaID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if row, _, _ := app.Org.InboxItem(ctx, anaID, anaItem); row.Str("proposal_json") != "" {
		t.Fatalf("proposed a read-only project: %s", row.Str("proposal_json"))
	}
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+anaItem+"/accept", map[string]any{"project": projectID}, ana); r.code != 403 {
		t.Fatalf("filed into a read-only project: %d %s", r.code, r.raw)
	}

	// Agent tokens cannot open anyone's Inbox.
	tok, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "agent", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	agent := inboxBearerH(pyjson.Str(tok.Value("token")))
	agent["X-ARK-Project"] = projectID
	for _, path := range []string{"/api/inbox", "/api/inbox/count", "/api/personal/inbox-tokens"} {
		if r := gpuCall(t, app, "GET", path, nil, agent); r.code < 400 {
			t.Errorf("agent token read %s: %d", path, r.code)
		}
	}
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/accept", map[string]any{"project": projectID}, agent); r.code < 400 {
		t.Errorf("agent token accepted an item: %d", r.code)
	}
	// Signed out: nothing.
	if r := gpuCall(t, app, "GET", "/api/inbox", nil, nil); r.code != 401 {
		t.Errorf("signed out: %d", r.code)
	}
	_ = owner
}

// Without a model the word match proposes the only writable project with low
// confidence, and auto-apply never files it.
func TestInboxHeuristicFallback(t *testing.T) {
	app, projectID := inboxTestApp(t)
	private := t.TempDir()
	if err := os.WriteFile(filepath.Join(private, "assistant.json"), []byte(`{"api_key": ""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_PRIVATE_DIR", private)
	secret, _ := newInboxToken(t, app, "owner", nil)
	id := pushItem(t, app, secret, map[string]any{"title": "Team planning notes"}).body["id"].(string)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if err := app.Org.SetInboxPrefs(ctx, ownerID, inboxPrefsOn()); err != nil {
		t.Fatal(err)
	}
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	row, _, _ := app.Org.InboxItem(ctx, ownerID, id)
	if row.Str("status") != "proposed" || !strings.Contains(row.Str("proposal_json"), projectID) || !strings.Contains(row.Str("proposal_json"), `"heuristic"`) {
		t.Fatalf("heuristic: %s %s", row.Str("status"), row.Str("proposal_json"))
	}
}

func TestInboxWords(t *testing.T) {
	t.Parallel()
	w := inboxWords("SLAM 论文阅读 for the Lab")
	for _, want := range []string{"slam", "论文", "文阅", "lab"} {
		if !w[want] {
			t.Errorf("missing %q in %v", want, w)
		}
	}
	if w["the"] || w["for"] {
		t.Error("stop words kept")
	}
}

// The desktop gate lets a push token through for the push API only.
func TestInboxTokenDesktopGate(t *testing.T) {
	t.Parallel()
	app, _ := inboxTestApp(t)
	secret, _ := newInboxToken(t, app, "owner", nil)
	push := httptestRequest("GET", "/api/inbox/v1/ping")
	other := httptestRequest("GET", "/api/units")
	if !app.IssuedToken(push, secret) {
		t.Fatal("push API refused at the gate")
	}
	if app.IssuedToken(other, secret) {
		t.Fatal("a push token passed the gate for another route")
	}
}

// Automatic filing is on by default: a sure Assistant proposal is filed
// without asking (the user's choice, 2026-11-28); 0.80 is the threshold.
func TestInboxPrefsDefaultAutoApply(t *testing.T) {
	t.Parallel()
	app, _ := inboxTestApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	prefs, err := app.Org.GetInboxPrefs(ctx, ownerID)
	if err != nil || !prefs.AutoApply || prefs.Threshold != 0.80 {
		t.Fatalf("default prefs: %+v %v", prefs, err)
	}
}

func TestInboxResuggestNote(t *testing.T) {
	app, projectID := inboxTestApp(t)
	owner := sessionCookie(app, "owner")
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	if err := app.Org.SetInboxPrefs(ctx, ownerID, org.InboxPrefs{Threshold: 0.85}); err != nil {
		t.Fatal(err)
	}
	secret, _ := newInboxToken(t, app, "owner", nil)
	id := pushItem(t, app, secret, map[string]any{"title": "Try the new lidar driver", "source": "infohub"}).body["id"].(string)

	var prompts []string
	var itemsSeen []string
	fakeTriage(t, func(req chat.ScheduledRequest) []any {
		prompts = append(prompts, req.Prompt)
		for _, x := range req.Extra {
			if x.Name == "inbox_items" {
				out, _ := x.Run(pyjson.NewObject())
				itemsSeen = append(itemsSeen, string(pyjson.Dumps(out)))
			}
		}
		return []any{filing(id, "project", projectID, "type", "note", "confidence", 0.5, "reason", "first try")}
	})
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prompts[0], "User guidance") {
		t.Fatalf("guidance in a prompt without a note: %s", prompts[0])
	}

	// An empty note asks again as before and records nothing.
	r := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/triage", map[string]any{"note": "  "}, owner)
	if r.code != 200 || len(prompts) != 2 || strings.Contains(prompts[1], "User guidance") {
		t.Fatalf("empty note: %d %s", r.code, r.raw)
	}
	if g, _ := r.body["item"].(map[string]any)["guidance"].([]any); len(g) != 0 {
		t.Fatalf("empty note was recorded: %v", g)
	}

	// A note reaches the prompt and the item tool, with the suggestion it answers.
	note := "This is a task for the driver line, not a note"
	r = gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/triage", map[string]any{"note": note}, owner)
	if r.code != 200 {
		t.Fatalf("triage with note: %d %s", r.code, r.raw)
	}
	last := prompts[len(prompts)-1]
	if !strings.Contains(last, "User guidance") || !strings.Contains(last, note) || !strings.Contains(last, id) ||
		!strings.Contains(last, "previous suggestion: project "+projectID) || !strings.Contains(last, "type note") {
		t.Fatalf("note not in the prompt: %s", last)
	}
	if !strings.Contains(itemsSeen[len(itemsSeen)-1], note) {
		t.Fatalf("note not in inbox_items: %s", itemsSeen[len(itemsSeen)-1])
	}
	g, _ := r.body["item"].(map[string]any)["guidance"].([]any)
	if len(g) != 1 {
		t.Fatalf("history: %s", r.raw)
	}
	entry := g[0].(map[string]any)
	prev, _ := entry["previous"].(map[string]any)
	if entry["note"] != note || entry["by"] != "owner" || entry["at"] == "" || prev == nil || prev["project"] != projectID || prev["type"] != "note" {
		t.Fatalf("history entry: %v", entry)
	}

	// The next suggestion still sees the note; the list shows it to the reviewer.
	if _, err := app.triageInbox(ctx, ownerID, []string{id}, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompts[len(prompts)-1], note) {
		t.Fatalf("note lost on the next suggestion: %s", prompts[len(prompts)-1])
	}
	list := gpuCall(t, app, "GET", "/api/inbox", nil, owner)
	if !strings.Contains(list.raw, note) {
		t.Fatalf("list lacks the note: %s", list.raw)
	}

	// Too long a note is refused; another person cannot add one.
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/triage", map[string]any{"note": strings.Repeat("x", org.InboxMaxGuidance+1)}, owner); r.code != 400 {
		t.Fatalf("long note: %d", r.code)
	}
	if r := gpuCall(t, app, "POST", "/api/inbox/items/"+id+"/triage", map[string]any{"note": "mine now"}, sessionCookie(app, "ana")); r.code != 404 {
		t.Fatalf("other person: %d %s", r.code, r.raw)
	}
}
