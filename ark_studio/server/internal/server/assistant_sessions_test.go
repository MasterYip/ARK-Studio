// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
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
	t.Parallel()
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
	if err == nil || !strings.Contains(err.Error(), "manually stopped or closed") {
		t.Fatalf("expected manually stopped/closed error for user-stopped session, got %v", err)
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
	t.Parallel()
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
	t.Parallel()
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

	// Scheduled tasks match interactive Assistant permissions (D-0174 / T-1088)
	// and set ownerOnly=true in auth mode so any run touching private sessions
	// stays strictly visible only to t.Owner.
	schedAna := app.scheduleSessionBridge(p, schedules.Task{ID: "sch_ana", Owner: "ana", MaxWrites: 3}, "assistant:schedule:sch_ana")
	if schedAna.sharedOnly || !schedAna.ownerOnly {
		t.Fatalf("auth-mode scheduleSessionBridge must set sharedOnly=false and ownerOnly=true (got sharedOnly=%v ownerOnly=%v)", schedAna.sharedOnly, schedAna.ownerOnly)
	}
	if !schedAna.canAccessSession(sPriv, "read") {
		t.Fatalf("auth-mode scheduled task MUST access owner's own private (shared=false) session")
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

	// Verify ownerOnly run isolation + activity log redaction when owner accesses own private session.
	sOwnerPriv := w.startSession(t, "owner private patrol")
	w.app.Sessions.SetMeta(sOwnerPriv, "actor", "owner", "shared", false, "project", pyjson.NewObject("id", p.ID(), "name", p.Name()))
	w.app.Sessions.SetMeta(sShared, "project", pyjson.NewObject("id", p.ID(), "name", p.Name()))
	w.app.Sessions.SetMeta(sPriv, "project", pyjson.NewObject("id", p.ID(), "name", p.Name()))

	listed, lerr := schedOwner.ListSessions(context.Background(), p.ID(), true)
	if lerr != nil {
		t.Fatalf("owner scheduled ListSessions failed: %v", lerr)
	}
	if listed.Value("total") != int64(2) {
		t.Fatalf("owner scheduled ListSessions expected 2 (own private + teammate shared), got %v", listed)
	}
	if !schedOwner.isPrivateRun() {
		t.Fatalf("expected touchedPrivate=true after listing owner's private session")
	}
	if _, serr := schedOwner.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		ProjectID: p.ID(),
		SessionID: sOwnerPriv.ID,
		Body:      "SECRET_PATROL_EXCERPT_TOKEN",
		Kind:      "patrol",
	}); serr != nil {
		t.Fatalf("owner scheduled SendSessionMessage to own private session failed: %v", serr)
	}
	act := gpuCall(t, app, "GET", "/api/projects/"+p.ID()+"/activity", nil, asIn(app, "owner", p.ID()))
	if act.code == 200 && strings.Contains(act.raw, "SECRET_PATROL_EXCERPT_TOKEN") {
		t.Fatalf("private session message excerpt leaked into project activity log: %s", act.raw)
	}
	// Shared-only run does NOT flip touchedPrivate.
	schedSharedOnly := app.scheduleSessionBridge(p, schedules.Task{ID: "sch_shared", Owner: "owner", MaxWrites: 3}, "assistant:schedule:sch_shared")
	if _, serr := schedSharedOnly.ReadSessionStatus(context.Background(), p.ID(), sShared.ID, 2); serr != nil {
		t.Fatalf("ReadSessionStatus on teammate shared session failed: %v", serr)
	}
	if schedSharedOnly.isPrivateRun() {
		t.Fatalf("expected touchedPrivate=false when only shared=true session was read")
	}

	// Verify schedules API and transcript API hide owner_only runs from non-owners (ana) while visible to owner.
	ownerHdr := asIn(app, "owner", p.ID())
	anaHdr := asIn(app, "ana", p.ID())
	runPriv := schedules.Run{
		ID: "sr_priv000001", Task: "sch_owner", Name: "Agent Patrol", Trigger: "manual",
		Mode: "apply", Owner: "owner", OwnerOnly: true, Status: "ok", Summary: "PRIVATE_OWNER_SUMMARY",
		StartedAt: "2026-12-27T14:00:00Z", FinishedAt: "2026-12-27T14:00:05Z",
	}
	runPub := schedules.Run{
		ID: "sr_pub0000001", Task: "sch_shared", Name: "Roadmap", Trigger: "schedule",
		Mode: "suggest", Owner: "owner", OwnerOnly: false, Status: "ok", Summary: "PUBLIC_ROADMAP_SUMMARY",
		StartedAt: "2026-12-27T14:01:00Z", FinishedAt: "2026-12-27T14:01:05Z",
	}
	if err := schedules.Update(p.Path, func(f *schedules.File) error {
		f.Runs = append(f.Runs, runPriv, runPub)
		return nil
	}); err != nil {
		t.Fatalf("seed schedule runs: %v", err)
	}
	tDir := filepath.Join(p.Path, "logs", "schedules")
	_ = os.MkdirAll(tDir, 0o755)
	_ = os.WriteFile(filepath.Join(tDir, runPriv.ID+".json"), []byte(`[{"role":"assistant","content":"PRIVATE_TRANSCRIPT"}]`), 0o600)
	_ = os.WriteFile(filepath.Join(tDir, runPub.ID+".json"), []byte(`[{"role":"assistant","content":"PUBLIC_TRANSCRIPT"}]`), 0o644)

	ownerList := gpuCall(t, app, "GET", schedulesPath, nil, ownerHdr)
	if ownerList.code != 200 || !strings.Contains(ownerList.raw, "PRIVATE_OWNER_SUMMARY") || !strings.Contains(ownerList.raw, "PUBLIC_ROADMAP_SUMMARY") {
		t.Fatalf("owner should see both private and public runs: %d %s", ownerList.code, ownerList.raw)
	}
	anaList := gpuCall(t, app, "GET", schedulesPath, nil, anaHdr)
	if anaList.code != 200 || strings.Contains(anaList.raw, "PRIVATE_OWNER_SUMMARY") || !strings.Contains(anaList.raw, "PUBLIC_ROADMAP_SUMMARY") {
		t.Fatalf("non-owner MUST NOT see owner_only run: %d %s", anaList.code, anaList.raw)
	}
	if tr := gpuCall(t, app, "GET", scheduleTranscript+"?run="+runPriv.ID, nil, ownerHdr); tr.code != 200 || !strings.Contains(tr.raw, "PRIVATE_TRANSCRIPT") {
		t.Fatalf("owner should read own private transcript: %d %s", tr.code, tr.raw)
	}
	if tr := gpuCall(t, app, "GET", scheduleTranscript+"?run="+runPriv.ID, nil, anaHdr); tr.code != 404 {
		t.Fatalf("non-owner MUST get 404 on owner_only transcript, got %d %s", tr.code, tr.raw)
	}
	if tr := gpuCall(t, app, "GET", scheduleTranscript+"?run="+runPub.ID, nil, anaHdr); tr.code != 200 {
		t.Fatalf("non-owner should still read public run transcript: %d %s", tr.code, tr.raw)
	}

	// Archived project refuses scheduled write/send.
	if err := p.Store.SetArchived(true, "owner"); err != nil {
		t.Fatalf("archive project: %v", err)
	}
	if _, _, err := schedOwner.resolve(context.Background(), p.ID(), "write"); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Fatalf("archived project must refuse scheduled session messaging, got %v", err)
	}
}

func TestAssistantAgentSessionMobileCrossProjectAndDesktopLock(t *testing.T) {
	t.Parallel()
	app, teamID, anaID := peopleApp(t) // owner: admin on Team, admin on AnaProj (org owner)
	pTeam := openTestProject(t, app, teamID)
	pAna := openTestProject(t, app, anaID)

	w := newJobWakeApp(t)
	sTeam := w.startSession(t, "team live")
	sAna := w.startSession(t, "ana live")
	w.app.Sessions.SetMeta(sTeam, "actor", "owner", "shared", true, "project", pyjson.NewObject("id", pTeam.ID(), "name", pTeam.Name()))
	w.app.Sessions.SetMeta(sAna, "actor", "owner", "shared", true, "project", pyjson.NewObject("id", pAna.ID(), "name", pAna.Name()))

	origSess := app.Sessions
	app.Sessions = w.app.Sessions
	t.Cleanup(func() { app.Sessions = origSess })

	pair := func(perm, source, label string) *mobile.Session {
		t.Helper()
		created, err := app.Mobile.Create(pTeam.ID(), pTeam.Name(), perm, nil, nil, "127.0.0.1", "owner", source)
		if err != nil {
			t.Fatalf("Mobile.Create(%s,%s): %v", perm, source, err)
		}
		claimed, err := app.Mobile.Claim(pyjson.Str(created.Value("token")), pTeam.ID(), "127.0.0.1", label)
		if err != nil {
			t.Fatalf("Mobile.Claim(%s,%s): %v", perm, source, err)
		}
		sess := app.Mobile.SessionForToken(pyjson.Str(claimed.Value("mobile_token")))
		if sess == nil {
			t.Fatalf("SessionForToken nil for %s", label)
		}
		return sess
	}

	// 1. QR-paired phone (mobileSession source="qr", forcedProject=teamID):
	//    cross-project list_agent_sessions ("all" and explicit anaID), auto-resolved
	//    ReadSessionStatus ("", sAna.ID), and cross-project SendSessionMessage MUST succeed.
	qrSess := pair("full", "qr", "TestPhone")
	qrRC := &reqCtx{app: app, ctx: context.Background(), r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	qrRC.bindMobile(qrSess.User, qrSess)
	qrBridge := qrRC.assistantSessionBridge(context.Background(), pTeam)

	allOut, err := qrBridge.ListSessions(context.Background(), "all", true)
	if err != nil {
		t.Fatalf("QR ListSessions(all) failed: %v", err)
	}
	if allOut.Value("total") != int64(2) {
		t.Fatalf("QR ListSessions(all) expected 2 sessions across both projects, got %v", allOut)
	}
	anaOut, err := qrBridge.ListSessions(context.Background(), pAna.ID(), true)
	if err != nil || anaOut.Value("total") != int64(1) {
		t.Fatalf("QR ListSessions(anaID) failed: out=%v err=%v", anaOut, err)
	}
	stOut, err := qrBridge.ReadSessionStatus(context.Background(), "", sAna.ID, 4)
	if err != nil || pyjson.Str(stOut.Value("project_id")) != pAna.ID() {
		t.Fatalf("QR ReadSessionStatus auto-resolve failed: out=%v err=%v", stOut, err)
	}
	msgOut, err := qrBridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		SessionID: sAna.ID,
		Body:      "Cross-project mobile handoff!",
		Kind:      "handoff",
	})
	if err != nil || !pyjson.Truthy(msgOut.Value("ok")) {
		t.Fatalf("QR cross-project SendSessionMessage failed: out=%v err=%v", msgOut, err)
	}

	// 2. Read-only QR phone can list/read cross-project, MUST NOT send messages.
	roSess := pair("read_only", "qr", "ROPhone")
	roRC := &reqCtx{app: app, ctx: context.Background(), r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	roRC.bindMobile(roSess.User, roSess)
	roBridge := roRC.assistantSessionBridge(context.Background(), pTeam)
	if _, err := roBridge.ReadSessionStatus(context.Background(), "", sAna.ID, 4); err != nil {
		t.Fatalf("read_only QR phone should still read cross-project session status: %v", err)
	}
	if _, err := roBridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		SessionID: sAna.ID,
		Body:      "Should fail",
	}); err == nil || !strings.Contains(err.Error(), "write access") {
		t.Fatalf("read_only QR phone MUST be refused write, got %v", err)
	}

	// 3. Desktop Link (SourceDesktop) stays strictly locked to its paired project.
	dlSess := pair("full", mobile.SourceDesktop, "LinkedDesk")
	dlRC := &reqCtx{app: app, ctx: context.Background(), r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	dlRC.bindMobile(dlSess.User, dlSess)
	dlBridge := dlRC.assistantSessionBridge(context.Background(), pTeam)
	dlAll, err := dlBridge.ListSessions(context.Background(), "all", true)
	if err != nil || dlAll.Value("total") != int64(1) {
		t.Fatalf("Desktop Link ListSessions(all) must narrow to paired project only, got out=%v err=%v", dlAll, err)
	}
	if _, err := dlBridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		SessionID: sAna.ID,
		Body:      "Desktop escape attempt",
	}); err == nil || !strings.Contains(err.Error(), "cross-project") {
		t.Fatalf("Desktop Link MUST reject cross-project session messaging, got %v", err)
	}
}

func TestAssistantSessionBridgeDistinguishesStandbyAndManuallyStopped(t *testing.T) {
	t.Parallel()
	w := newJobWakeApp(t)
	sStandby := w.startSession(t, "standby turn")
	sStopped := w.startSession(t, "manual stop turn")

	// Simulate normal clean completion (exit_code=0, not manually stopped) on sStandby,
	// and explicit human StopByUser on sStopped.
	if _, err := w.app.Sessions.RequestStop(sStandby.ID); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, w.app, sStandby.ID)
	w.app.Sessions.SetMeta(sStandby, "exit_code", int64(0))
	w.app.Sessions.SetMeta(sStandby, "native_session_id", "nat_standby")

	if _, err := w.app.Sessions.StopByUser(sStopped.ID); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, w.app, sStopped.ID)
	w.app.Sessions.SetMeta(sStopped, "native_session_id", "nat_stopped")

	rc := &reqCtx{app: w.app, ctx: context.Background(), r: httptest.NewRequest("POST", "/api/chat/stream", nil)}
	p, err := rc.projectByID(w.pid)
	if err != nil {
		t.Fatal(err)
	}
	bridge := rc.assistantSessionBridge(context.Background(), p)

	listed, err := bridge.ListSessions(context.Background(), p.ID(), false)
	if err != nil {
		t.Fatalf("ListSessions failed: %v", err)
	}
	items, _ := listed.Value("sessions").([]any)
	if len(items) != 1 {
		t.Fatalf("expected only standby session in default patrol list, got %d (%v)", len(items), items)
	}
	first := items[0].(*pyjson.Object)
	if pyjson.Str(first.Value("id")) != sStandby.ID || !pyjson.Truthy(first.Value("standby")) || pyjson.Truthy(first.Value("manually_stopped")) {
		t.Fatalf("unexpected standby summary: %v", first)
	}

	stStopped, err := bridge.ReadSessionStatus(context.Background(), p.ID(), sStopped.ID, 4)
	if err != nil {
		t.Fatalf("ReadSessionStatus on manually stopped failed: %v", err)
	}
	if !pyjson.Truthy(stStopped.Value("manually_stopped")) || pyjson.Truthy(stStopped.Value("standby")) {
		t.Fatalf("expected manually_stopped=true and standby=false, got %v", stStopped)
	}

	if _, err := bridge.SendSessionMessage(context.Background(), chat.SessionMessageReq{
		SessionID:   sStopped.ID,
		Body:        "Ping stopped session",
		Kind:        "patrol",
		WakeStopped: true,
	}); err == nil || !strings.Contains(err.Error(), "manually stopped") {
		t.Fatalf("expected manually stopped session to reject SendSessionMessage even with WakeStopped=true, got %v", err)
	}
}
