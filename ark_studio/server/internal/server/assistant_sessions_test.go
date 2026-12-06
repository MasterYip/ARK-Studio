package server

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
)

func TestAssistantAgentPatrolAndMessaging(t *testing.T) {
	w := newJobWakeApp(t)
	s1 := w.startSession(t, "hello s1")
	s2 := w.startSession(t, "hello s2")
	uRes := gpuCall(t, w.app, "POST", "/api/units", map[string]any{"type": "task", "title": "Patrol target task", "status": "active"}, nil)
	if uRes.code != 200 {
		t.Fatalf("create unit: %d %s", uRes.code, uRes.raw)
	}
	uid := uRes.body["unit"].(map[string]any)["uid"].(string)

	// Scripted Assistant patrol:
	// 1. list_agent_sessions
	// 2. get_agent_session_status on s2
	// 3. message_agent_session to s2 (patrol, linked to uid)
	// 4. message_agent_session with secret -> rejected
	// 5. message_agent_session 2nd time to s2 -> allowed (limit=2 per 10m)
	// 6. message_agent_session 3rd time to s2 -> rejected by cooldown!
	model, reqs := scopeModel(t, []scriptedCall{
		{"list_agent_sessions", map[string]any{}},
		{"get_agent_session_status", map[string]any{"session_id": s2.ID, "tail_items": 5}},
		{"message_agent_session", map[string]any{
			"session_id": s2.ID,
			"body":       "Patrol check-in: please report progress on " + uid,
			"kind":       "patrol",
			"unit":       uid,
		}},
		{"message_agent_session", map[string]any{
			"session_id": s2.ID,
			"body":       "Here is sk-ant-api03-abcdefghijklmnopqrstuvwxyz123456",
		}},
		{"message_agent_session", map[string]any{
			"session_id": s2.ID,
			"body":       "Second follow-up check-in.",
			"kind":       "fyi",
		}},
		{"message_agent_session", map[string]any{
			"session_id": s2.ID,
			"body":       "Third rapid message should hit cooldown.",
		}},
	})
	scopeModelEnv(t, model.URL)

	tools := chatTools(t, w.app, nil)
	if len(tools) != 6 {
		t.Fatalf("expected 6 tool calls, got %d: %v", len(tools), tools)
	}

	// Verify tool specs were actually advertised to the model.
	if seen := reqs(); len(seen) == 0 {
		t.Fatalf("expected model request")
	} else {
		rawTools, _ := seen[0]["tools"].([]any)
		foundMsgSpec := false
		for _, raw := range rawTools {
			fn, _ := raw.(map[string]any)["function"].(map[string]any)
			if fn != nil && fn["name"] == "message_agent_session" {
				foundMsgSpec = true
				break
			}
		}
		if !foundMsgSpec {
			t.Fatalf("message_agent_session spec not advertised to Assistant model")
		}
	}

	// 1. list_agent_sessions saw both s1 and s2.
	r0 := toolResult(tools[0])
	sessList, _ := r0["sessions"].([]any)
	if len(sessList) != 2 {
		t.Fatalf("list_agent_sessions expected 2 sessions, got %v", r0)
	}

	// 2. get_agent_session_status returned s2 summary + recent_items.
	r1 := toolResult(tools[1])
	if r1["id"] != s2.ID {
		t.Fatalf("get_agent_session_status id = %v, want %s", r1["id"], s2.ID)
	}
	if _, ok := r1["recent_items"].([]any); !ok {
		t.Fatalf("expected recent_items array in status: %v", r1)
	}

	// 3. First patrol message succeeded and arrived at s2 with unforgeable envelope.
	r2 := toolResult(tools[2])
	if r2["ok"] != true || r2["session_id"] != s2.ID || r2["unit"] != uid {
		t.Fatalf("first message_agent_session failed: %v", r2)
	}
	waitUntil(t, "s2 receives assistant patrol envelope", func() bool {
		out := stdoutOf(t, w.app, s2.ID)
		return strings.Contains(out, "[ARK ASSISTANT MESSAGE | from assistant:") &&
			strings.Contains(out, "kind=patrol | unit="+uid+"]") &&
			strings.Contains(out, "Patrol check-in: please report progress on "+uid)
	})

	// 4. Secret message was rejected.
	r3 := toolResult(tools[3])
	if !strings.Contains(strOrEmptyAny(r3["error"]), "secret") {
		t.Fatalf("expected secret rejection, got %v", r3)
	}

	// 5. Second message succeeded; 6. Third rapid message hit cooldown.
	r4 := toolResult(tools[4])
	if r4["ok"] != true {
		t.Fatalf("second message should succeed: %v", r4)
	}
	r5 := toolResult(tools[5])
	if !strings.Contains(strOrEmptyAny(r5["error"]), "Cooldown active") {
		t.Fatalf("expected cooldown rejection on 3rd rapid message, got %v", r5)
	}

	// Verify activity audit entry recorded assistant.session.message.
	act := gpuCall(t, w.app, "GET", "/api/activity", nil, nil)
	if act.code != 200 || !strings.Contains(act.raw, "assistant.session.message") {
		t.Fatalf("expected assistant.session.message in activity log: %d %s", act.code, act.raw)
	}
	_ = s1
}

func openTestProject(t *testing.T, app *App, pid string) *project.Project {
	t.Helper()
	for _, s := range app.Projects.ListProjects() {
		if pyjson.Str(s.Value("id")) == pid {
			p, err := app.Projects.Open(pyjson.Str(s.Value("path")))
			if err != nil {
				t.Fatalf("open project %s: %v", pid, err)
			}
			return p
		}
	}
	t.Fatalf("project %s not found in ListProjects", pid)
	return nil
}

func TestAssistantAgentSessionStoppedAndOwnershipGuards(t *testing.T) {
	w := newJobWakeApp(t)
	sStopped := w.startSession(t, "stop me")
	if _, err := w.app.Sessions.StopByUser(sStopped.ID); err != nil {
		t.Fatalf("stop session: %v", err)
	}
	waitUntil(t, "session stops", func() bool {
		return !w.app.Sessions.IsActive(sStopped)
	})

	p := openTestProject(t, w.app, w.pid)
	bridge := &assistantSessionBridge{
		app:        w.app,
		owner:      "alice",
		actorLabel: "assistant:alice",
		perRunMax:  4,
		resolve: func(_ context.Context, projectID, level string) (*project.Project, string, error) {
			return p, "admin", nil
		},
	}

	// User-stopped/excluded session MUST be refused even with wake_stopped=true.
	_, err := bridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		ProjectID:   p.ID(),
		SessionID:   sStopped.ID,
		Body:        "Are you there?",
		WakeStopped: true,
	})
	if err == nil || !strings.Contains(err.Error(), "closed or excluded") {
		t.Fatalf("expected closed/excluded error for user-stopped session, got %v", err)
	}

	// Naturally exited (non-excluded) stopped session MUST refuse default wake_stopped=false.
	w.app.Sessions.Reopen(sStopped)
	_, err = bridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		ProjectID: p.ID(),
		SessionID: sStopped.ID,
		Body:      "Are you there?",
	})
	if err == nil || !strings.Contains(err.Error(), "wake_stopped=true") {
		t.Fatalf("expected wake_stopped=true error for stopped session, got %v", err)
	}

	// ReadSessionStatus exposes project_id, session_id, nudge_excluded and redacts secrets.
	stObj, err := bridge.ReadSessionStatus(context.Background(), p.ID(), sStopped.ID, 5)
	if err != nil {
		t.Fatalf("ReadSessionStatus: %v", err)
	}
	if pyjson.Str(stObj.Value("project_id")) != p.ID() || pyjson.Str(stObj.Value("session_id")) != sStopped.ID {
		t.Fatalf("ReadSessionStatus missing project_id/session_id: %v", stObj)
	}
	if _, hasExcl := stObj.Get("nudge_excluded"); !hasExcl {
		t.Fatalf("ReadSessionStatus missing nudge_excluded: %v", stObj)
	}

	// Envelope header sanitization strips CR/LF and brackets.
	env := formatAssistantEnvelope("assistant:a]\nb", "owner]\r\nx", "patrol]", "T-1]", "clean body")
	firstLine := strings.SplitN(env, "\n", 2)[0]
	if strings.Count(firstLine, "[") != 1 || strings.Count(firstLine, "]") != 1 {
		t.Fatalf("envelope header not sanitized: %q", firstLine)
	}

	// Invalid kind rejected.
	_, err = bridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		ProjectID: p.ID(),
		SessionID: sStopped.ID,
		Body:      "Hello",
		Kind:      "spam",
	})
	if err == nil || !strings.Contains(err.Error(), "kind must be") {
		t.Fatalf("expected bad kind error, got %v", err)
	}
}

func TestAssistantAgentSessionCrossUserIsolation(t *testing.T) {
	app, teamID, anaID := peopleApp(t) // owner: admin on Team, ana: read on Team, admin on AnaProj
	// ana chats from her own project (anaID) and attempts to message an agent session in Team (read-only).
	anaHdr := asIn(app, "ana", anaID)
	model, _ := scopeModel(t, []scriptedCall{
		{"message_agent_session", map[string]any{
			"project":    teamID,
			"session_id": "s_fake_owner_session",
			"body":       "Trying to write from read-only member",
		}},
	})
	scopeModelEnv(t, model.URL)
	tools := chatTools(t, app, anaHdr)
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(tools))
	}
	errMsg := strOrEmptyAny(toolResult(tools[0])["error"])
	if !strings.Contains(errMsg, "write access") && !strings.Contains(errMsg, "not available") {
		t.Fatalf("expected write-access refusal for read-only member, got %q", errMsg)
	}
}

func TestScheduleAgentPatrolSuggestAndApply(t *testing.T) {
	// 1. Verify built-in agent-patrol template exists with safe default mode "suggest".
	tpl, ok := schedules.TemplateByID("agent-patrol")
	if !ok {
		t.Fatalf("expected built-in agent-patrol schedule template")
	}
	if tpl.Mode != "suggest" {
		t.Fatalf("agent-patrol template mode = %q, want suggest", tpl.Mode)
	}

	// 2. Verify scheduleSessionTools in suggest mode vets via Check and sends ZERO real messages,
	//    while apply mode delivers the real envelope to the live session.
	w := newJobWakeApp(t)
	s1 := w.startSession(t, "hello schedule patrol")
	p := openTestProject(t, w.app, w.pid)
	task := schedules.Task{ID: "sch_patrol_1", Name: "Agent Patrol", Owner: "", Mode: "suggest", MaxWrites: 5}
	tools := scheduleSessionTools(context.Background(), w.app, p, task, "assistant:schedule:sch_patrol_1")
	byName := map[string]chat.ExtraTool{}
	for _, et := range tools {
		byName[et.Name] = et
	}
	msgTool := byName["message_agent_session"]
	if !msgTool.Write || msgTool.Check == nil {
		t.Fatalf("message_agent_session scheduled tool must be Write with Check")
	}

	// Check (suggest mode dry-run) validates cleanly without delivering.
	chk := msgTool.Check(pyjson.NewObject("session_id", s1.ID, "body", "Dry run check-in", "kind", "patrol"))
	if chk == nil || chk.Has("error") || !pyjson.Truthy(chk.Value("valid")) {
		t.Fatalf("suggest Check should pass for live session: %v", chk)
	}
	if strings.Contains(stdoutOf(t, w.app, s1.ID), "Dry run check-in") {
		t.Fatalf("suggest Check must NOT deliver a real message")
	}

	// Check rejects secrets even in suggest mode.
	badChk := msgTool.Check(pyjson.NewObject("session_id", s1.ID, "body", "leak sk-ant-api03-abcdefghijklmnopqrstuvwxyz123456"))
	if badChk == nil || !badChk.Has("error") {
		t.Fatalf("suggest Check must reject secrets: %v", badChk)
	}

	// Apply mode Run delivers the real message with schedule actor label.
	out, err := msgTool.Run(pyjson.NewObject("session_id", s1.ID, "body", "Scheduled patrol check-in!", "kind", "patrol"))
	if err != nil || !pyjson.Truthy(out.Value("ok")) {
		t.Fatalf("apply Run failed: %v %v", out, err)
	}
	waitUntil(t, "s1 receives scheduled assistant patrol envelope", func() bool {
		raw := stdoutOf(t, w.app, s1.ID)
		return strings.Contains(raw, "[ARK ASSISTANT MESSAGE | from assistant:schedule:sch_patrol_1 | kind=patrol]") &&
			strings.Contains(raw, "Scheduled patrol check-in!")
	})
}

func TestAssistantAgentSessionSharedPolicyD0174(t *testing.T) {
	// Verify D-0174 multi-user auth policy:
	// - own session: accessible to owner at read/write/admin
	// - teammate shared=true session: accessible ONLY to project admin
	// - teammate shared=false (private) session: NEVER accessible, even to admin
	// - scheduled task owner with revoked/insufficient project access: refused
	app, teamID, _ := peopleApp(t) // owner=admin on Team, ana=read on Team
	p := openTestProject(t, app, teamID)

	// Start two lightweight fake sessions in app.Sessions if Sessions is configured, else verify via auth-enabled manager.
	if app.Sessions == nil {
		t.Fatalf("expected app.Sessions on authDesktopApp")
	}
	// Register synthetic sessions with distinct owners & shared flags directly via Manager meta for pure policy test.
	w := newJobWakeApp(t)
	sPriv := w.startSession(t, "ana private")
	sShared := w.startSession(t, "ana shared")
	w.app.Sessions.SetMeta(sPriv, "actor", "ana", "shared", false)
	w.app.Sessions.SetMeta(sShared, "actor", "ana", "shared", true)

	origSess := app.Sessions
	app.Sessions = w.app.Sessions
	t.Cleanup(func() { app.Sessions = origSess })

	ownerBridge := &assistantSessionBridge{app: app, owner: "owner"}
	if ownerBridge.canAccessSession(sPriv, "admin") {
		t.Fatalf("admin MUST NOT access another user's private (shared=false) session")
	}
	if !ownerBridge.canAccessSession(sShared, "admin") {
		t.Fatalf("admin MUST be allowed to access teammate's shared=true session (D-0174)")
	}
	if ownerBridge.canAccessSession(sShared, "write") {
		t.Fatalf("non-admin write member MUST NOT access another user's shared session")
	}
	anaBridge := &assistantSessionBridge{app: app, owner: "ana"}
	if !anaBridge.canAccessSession(sPriv, "write") {
		t.Fatalf("session owner MUST be allowed to access their own private session")
	}

	// Scheduled task in auth mode sets sharedOnly=true so private sessions are NEVER exposed in project-wide schedule logs!
	schedAna := app.scheduleSessionBridge(p, schedules.Task{ID: "sch_ana", Owner: "ana", MaxWrites: 3}, "assistant:schedule:sch_ana")
	if !schedAna.sharedOnly {
		t.Fatalf("auth-mode scheduleSessionBridge must set sharedOnly=true")
	}
	if schedAna.canAccessSession(sPriv, "admin") {
		t.Fatalf("auth-mode scheduled task MUST NOT access private (shared=false) sessions")
	}
	if !schedAna.canAccessSession(sShared, "write") {
		t.Fatalf("auth-mode scheduled task should access owner's shared=true session")
	}
	// Scheduled task owned by ana (only read on Team) must be refused on write/send!
	if _, _, err := schedAna.resolve(context.Background(), p.ID(), "write"); err == nil {
		t.Fatalf("scheduled task whose owner lacks write access must be refused")
	}
	// Scheduled task owned by owner (admin on Team) resolves with admin role & can reach teammate's shared session.
	schedOwner := app.scheduleSessionBridge(p, schedules.Task{ID: "sch_owner", Owner: "owner", MaxWrites: 3}, "assistant:schedule:sch_owner")
	if _, role, err := schedOwner.resolve(context.Background(), p.ID(), "write"); err != nil || role != "admin" {
		t.Fatalf("scheduled task owned by project admin should resolve admin role, got role=%q err=%v", role, err)
	}
	if !schedOwner.canAccessSession(sShared, "admin") {
		t.Fatalf("admin scheduled task should reach teammate's shared=true session (D-0174)")
	}
	if schedOwner.canAccessSession(sPriv, "admin") {
		t.Fatalf("admin scheduled task MUST NOT reach teammate's private session")
	}

	// Archived project refuses scheduled write/send.
	if err := p.Store.SetArchived(true, "owner"); err != nil {
		t.Fatalf("archive project: %v", err)
	}
	if _, _, err := schedOwner.resolve(context.Background(), p.ID(), "write"); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Fatalf("archived project must refuse scheduled session messaging, got %v", err)
	}
}
