// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

func providersRateLimits(line string) *pyjson.Object {
	o, _ := jsonLineObject(line)
	return providers.RateLimitsFromEvent(o, "2026-11-30T00:00:00Z")
}

// fakeCodexApp is a Codex CLI for the app-server tests (ARK_FAKE_CODEX_APP):
// `… app-server` speaks the JSON-RPC subset ARK uses, `… exec …` prints one
// exec turn (the fallback).  Every request it gets is appended to
// ARK_FAKE_CODEX_LOG.  The text of a turn picks what it does:
//
//	"slow …"    runs until the file ARK_FAKE_GATE exists (it removes it);
//	            each steer is answered with "steered: <text>"
//	"review …"  the same, but steers are refused (activeTurnNotSteerable)
//	"approve …" asks to run a command and reports the decision
//	"stall …"   reports an error and goes quiet until interrupted
//	other       a command and "echo: <text>"
func fakeCodexApp() {
	logf := func(format string, a ...any) {
		if f, err := os.OpenFile(os.Getenv("ARK_FAKE_CODEX_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintf(f, format+"\n", a...)
			_ = f.Close()
		}
	}
	args := strings.Join(os.Args[1:], " ")
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "app-server" {
		prompt := fakeLastLine(os.Args[len(os.Args)-1])
		logf("exec %s", prompt)
		if strings.HasPrefix(prompt, "stall") { // a 429 after the retries, then silence
			fmt.Println(`{"type":"turn.started"}`)
			fmt.Println(`{"type":"error","message":"exceeded retry limit, last status: 429 Too Many Requests"}`)
			time.Sleep(60 * time.Second)
			return
		}
		fmt.Println(`{"type":"thread.started","thread_id":"exec-thread-01"}`)
		b, _ := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{"id": "m1", "type": "agent_message", "text": "exec: " + prompt}})
		fmt.Println(string(b))
		fmt.Println(`{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}`)
		return
	}
	logf("args %s", args)
	if os.Getenv("ARK_FAKE_CODEX_APP_BROKEN") == "1" {
		fmt.Fprintln(os.Stderr, "error: unrecognized subcommand 'app-server'")
		os.Exit(2)
	}
	var outMu sync.Mutex
	out := func(v map[string]any) {
		b, _ := json.Marshal(v)
		outMu.Lock()
		fmt.Println(string(b))
		outMu.Unlock()
	}
	notify := func(method string, params map[string]any) { out(map[string]any{"method": method, "params": params}) }
	type msg struct {
		ID     any             `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
	}
	type turnRun struct {
		id      string
		kind    string
		steer   chan string
		stop    chan struct{}
		replies chan json.RawMessage
	}
	var mu sync.Mutex
	var active *turnRun
	thread := ""
	turns, requests := 0, 0
	item := func(turnID, method string, it map[string]any) {
		notify(method, map[string]any{"threadId": thread, "turnId": turnID, "item": it})
	}
	say := func(turnID, text string) {
		turns := fmt.Sprintf("msg-%d", time.Now().UnixNano())
		item(turnID, "item/completed", map[string]any{"type": "agentMessage", "id": turns, "text": text})
	}
	finish := func(t *turnRun, status string) {
		mu.Lock()
		if active == t {
			active = nil
		}
		mu.Unlock()
		items := []any{}
		notify("turn/completed", map[string]any{"threadId": thread, "turn": map[string]any{"id": t.id, "status": status, "items": items, "error": nil}})
	}
	usage := func(turnID string) {
		notify("thread/tokenUsage/updated", map[string]any{"threadId": thread, "turnId": turnID, "tokenUsage": map[string]any{
			"total": map[string]any{"inputTokens": 100, "outputTokens": 10}, "last": map[string]any{"inputTokens": 40, "cachedInputTokens": 30, "outputTokens": 5, "totalTokens": 45}}})
		notify("account/rateLimits/updated", map[string]any{"rateLimits": map[string]any{"limitId": "codex",
			"primary": map[string]any{"usedPercent": 52, "windowDurationMins": 10080, "resetsAt": 1796346314}, "planType": "pro"}})
	}
	runTurn := func(t *turnRun, text string) {
		notify("turn/started", map[string]any{"threadId": thread, "turn": map[string]any{"id": t.id, "status": "inProgress", "items": []any{}}})
		item(t.id, "item/completed", map[string]any{"type": "userMessage", "id": "u-" + t.id, "content": []any{map[string]any{"type": "text", "text": text}}})
		switch t.kind {
		case "slow", "review":
			steers := 0
			gate := os.Getenv("ARK_FAKE_GATE")
			tick := time.NewTicker(30 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case s := <-t.steer:
					steers++
					say(t.id, "steered: "+s)
				case <-t.stop:
					finish(t, "interrupted")
					return
				case <-tick.C:
					if _, err := os.Stat(gate); err == nil {
						_ = os.Remove(gate)
						say(t.id, fmt.Sprintf("%s done (steers: %d)", t.kind, steers))
						usage(t.id)
						finish(t, "completed")
						return
					}
				}
			}
		case "approve":
			mu.Lock()
			requests++
			rid := requests
			mu.Unlock()
			item(t.id, "item/started", map[string]any{"type": "commandExecution", "id": "cmd-a", "command": "/bin/bash -lc 'touch x'", "status": "inProgress"})
			out(map[string]any{"id": rid, "method": "item/commandExecution/requestApproval", "params": map[string]any{
				"threadId": thread, "turnId": t.id, "itemId": "cmd-a", "command": "/bin/bash -lc 'touch x'", "reason": "write outside"}})
			var answer struct {
				Decision string `json:"decision"`
			}
			select {
			case raw := <-t.replies:
				_ = json.Unmarshal(raw, &answer)
			case <-t.stop:
				finish(t, "interrupted")
				return
			}
			say(t.id, "approval: "+answer.Decision)
			finish(t, "completed")
		case "spawn": // a sub-agent: its thread's first item comes before the spawn call names it
			child := "thr-child-1"
			notify("item/completed", map[string]any{"threadId": child, "turnId": "ct-1", "item": map[string]any{
				"type": "agentMessage", "id": "child-msg-1", "text": "child: looking around"}})
			item(t.id, "item/completed", map[string]any{"type": "collabAgentToolCall", "id": "call-spawn-1", "tool": "spawnAgent",
				"status": "completed", "senderThreadId": thread, "receiverThreadIds": []any{child}, "prompt": "look around",
				"agentsStates": map[string]any{child: map[string]any{"status": "running"}}})
			notify("item/completed", map[string]any{"threadId": child, "turnId": "ct-1", "item": map[string]any{
				"type": "commandExecution", "id": "child-cmd-1", "command": "/bin/bash -lc 'pwd'", "status": "completed",
				"aggregatedOutput": "/w\n", "exitCode": 0}})
			item(t.id, "item/completed", map[string]any{"type": "subAgentActivity", "id": "act-1", "kind": "completed",
				"agentThreadId": child, "agentPath": "/root/look"})
			say(t.id, "spawned and done")
			finish(t, "completed")
		case "stall":
			notify("error", map[string]any{"threadId": thread, "turnId": t.id, "willRetry": false,
				"error": map[string]any{"message": "exceeded retry limit, last status: 429 Too Many Requests"}})
			<-t.stop
			finish(t, "interrupted")
		default:
			item(t.id, "item/started", map[string]any{"type": "commandExecution", "id": "cmd-" + t.id, "command": "/bin/bash -lc 'ls'", "status": "inProgress"})
			item(t.id, "item/completed", map[string]any{"type": "commandExecution", "id": "cmd-" + t.id, "command": "/bin/bash -lc 'ls'",
				"status": "completed", "aggregatedOutput": "a.txt\n", "exitCode": 0})
			say(t.id, "echo: "+text)
			usage(t.id)
			finish(t, "completed")
		}
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var in msg
		if json.Unmarshal(sc.Bytes(), &in) != nil {
			continue
		}
		if in.Method == "" { // an answer to our request
			mu.Lock()
			t := active
			mu.Unlock()
			logf("reply %s", string(in.Result))
			if t != nil {
				t.replies <- in.Result
			}
			continue
		}
		var p struct {
			ThreadID       string `json:"threadId"`
			ExpectedTurnID string `json:"expectedTurnId"`
			TurnID         string `json:"turnId"`
			Model          string `json:"model"`
			Effort         string `json:"effort"`
			SandboxPolicy  struct {
				Type string `json:"type"`
			} `json:"sandboxPolicy"`
			ApprovalPolicy string `json:"approvalPolicy"`
			Input          []struct {
				Type string `json:"type"`
				Text string `json:"text"`
				Path string `json:"path"`
			} `json:"input"`
		}
		_ = json.Unmarshal(in.Params, &p)
		text, images := "", 0
		for _, i := range p.Input {
			text += i.Text
			if i.Type == "localImage" {
				images++
			}
		}
		text = fakeLastLine(text)
		reply := func(result any) { out(map[string]any{"id": in.ID, "result": result}) }
		fail := func(message string, data any) {
			e := map[string]any{"code": -32600, "message": message}
			if data != nil {
				e["data"] = data
			}
			out(map[string]any{"id": in.ID, "error": e})
		}
		switch in.Method {
		case "initialize":
			logf("initialize")
			reply(map[string]any{"userAgent": "fake/0.172.0", "codexHome": "/tmp/codex", "platformFamily": "unix", "platformOs": "linux"})
		case "initialized":
		case "thread/start":
			thread = "thr-0001"
			logf("thread/start model=%s", p.Model)
			notify("thread/started", map[string]any{"thread": map[string]any{"id": thread, "parentThreadId": nil}})
			reply(map[string]any{"thread": map[string]any{"id": thread}})
		case "thread/resume":
			thread = p.ThreadID
			logf("thread/resume %s", thread)
			reply(map[string]any{"thread": map[string]any{"id": thread}})
		case "turn/start":
			mu.Lock()
			turns++
			kind := strings.Fields(text + " x")[0]
			t := &turnRun{id: fmt.Sprintf("turn-%d", turns), kind: kind, steer: make(chan string, 8), stop: make(chan struct{}),
				replies: make(chan json.RawMessage, 1)}
			active = t
			mu.Unlock()
			logf("turn/start %s effort=%s sandbox=%s approval=%s images=%d", text, p.Effort, p.SandboxPolicy.Type, p.ApprovalPolicy, images)
			reply(map[string]any{"turn": map[string]any{"id": t.id, "status": "inProgress", "items": []any{}}})
			go runTurn(t, text)
		case "turn/steer":
			mu.Lock()
			t := active
			mu.Unlock()
			logf("turn/steer %s", text)
			switch {
			case t == nil || t.id != p.ExpectedTurnID:
				fail("expected active turn id `"+p.ExpectedTurnID+"` but found another", nil)
			case t.kind == "review":
				fail("cannot steer a review turn", map[string]any{"codexErrorInfo": map[string]any{"activeTurnNotSteerable": map[string]any{"turnKind": "review"}}})
			default:
				reply(map[string]any{"turnId": t.id})
				t.steer <- text
			}
		case "turn/interrupt":
			mu.Lock()
			t := active
			mu.Unlock()
			logf("turn/interrupt %s", p.TurnID)
			if t == nil || t.id != p.TurnID {
				fail("no active turn to interrupt", nil)
				continue
			}
			reply(map[string]any{})
			close(t.stop)
		default:
			fail("unknown method "+in.Method, nil)
		}
	}
	logf("eof")
}

func codexAppManager(t *testing.T, root string) (m *Manager, log, gate string) {
	t.Helper()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	m.Relay = false
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", "codex", "label", "Codex", "available", true,
		"command", []any{exe, "exec", "--json", "--skip-git-repo-check", "{prompt}"}, "prompt_mode", "arg", "followup", false,
		"efforts", []any{"low", "medium", "high"})}
	old := CodexVersion
	CodexVersion = func(string) [3]int { return [3]int{0, 172, 0} }
	t.Cleanup(func() { CodexVersion = old })
	dir := t.TempDir()
	log, gate = dir+"/codex.log", dir+"/gate"
	t.Setenv("ARK_FAKE_CODEX_APP", "1")
	t.Setenv("ARK_FAKE_CODEX_LOG", log)
	t.Setenv("ARK_FAKE_GATE", gate)
	t.Cleanup(func() { killAll(m) })
	return m, log, gate
}

func fileText(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func touchFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func steerStatus(m *Manager, s *Session, id string) (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if strOr(e.Value("id")) == id {
			return strOr(e.Value("status")), strOr(e.Value("error"))
		}
	}
	return "", ""
}

func TestCodexAppSession(t *testing.T) {
	m, log, gate := codexAppManager(t, t.TempDir())
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "hello", "effort", "high",
		"access_mode", "full_access"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !m.isCodexApp(s) || !strings.Contains(strOr(metaOf(m, s, "command_preview")), "app-server") {
		t.Fatalf("a Codex session runs an app server: %v", metaOf(m, s, "command_preview"))
	}
	waitFor(t, "first turn", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if !strings.Contains(logText(m, s), "echo: hello") || metaOf(m, s, "native_session_id") != "thr-0001" {
		t.Fatalf("first turn:\n%s\nnative=%v", logText(m, s), metaOf(m, s, "native_session_id"))
	}
	if !strings.Contains(fileText(log), "effort=high sandbox=workspaceWrite approval=on-request") {
		t.Errorf("turn params:\n%s", fileText(log))
	}
	pub := m.Public(s, false)
	caps := pub.Value("capabilities").(*pyjson.Object)
	if pub.Value("status") != "idle" || !pyjson.Truthy(caps.Value("stream_input")) || !pyjson.Truthy(caps.Value("live_steer")) {
		t.Fatalf("waiting session: %v %v", pub.Value("status"), caps)
	}
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(pyjson.Dumps(tr)); !strings.Contains(raw, "echo: hello") || !strings.Contains(raw, `"command"`) || strings.Contains(raw, "item/completed") {
		t.Errorf("transcript: %s", raw)
	}
	if u, limits := reportedUsage(s); intOr(u.Value("input_tokens"), 0) != 40 || limits == nil {
		t.Errorf("usage %v limits %v", u, limits)
	}

	// A slow turn: a message during it joins the turn (turn/steer).
	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn", func() bool { return strings.Contains(fileText(log), "turn/start slow work") })
	res, err := m.Steer(nil, s.ID, "also this", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := res.Value("steer").(*pyjson.Object).Value("status"); st != "delivered" {
		t.Fatalf("a message during the turn is steered in: %v", st)
	}
	waitFor(t, "steered", func() bool { return strings.Contains(logText(m, s), "steered: also this") })
	touchFile(t, gate)
	waitFor(t, "slow done", func() bool { return strings.Contains(logText(m, s), "slow done (steers: 1)") })
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })

	// A turn that refuses steers: the message waits and starts the next turn.
	if _, err := m.Steer(nil, s.ID, "review this", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "review turn", func() bool { return strings.Contains(fileText(log), "turn/start review this") })
	waitFor(t, "turn id", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return strOr(codexStateLocked(s).Value("turn")) != ""
	})
	res, err = m.Steer(nil, s.ID, "late note", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := strOr(res.Value("steer").(*pyjson.Object).Value("id"))
	if st, note := steerStatus(m, s, id); st != "queued" || !strings.Contains(note, "next turn") {
		t.Fatalf("a refused steer stays queued: %v %q", st, note)
	}
	touchFile(t, gate)
	waitFor(t, "queued message runs next", func() bool { return strings.Contains(logText(m, s), "echo: late note") })
	if st, _ := steerStatus(m, s, id); st != "delivered" {
		t.Fatalf("queued message delivered: %v", st)
	}

	// Stop during a turn interrupts it; the process stays.
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if _, err := m.Steer(nil, s.ID, "slow again", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow again", func() bool { return strings.Contains(fileText(log), "turn/start slow again") })
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "interrupted", func() bool { return strings.Contains(fileText(log), "turn/interrupt turn-") })
	waitFor(t, "waiting after the interrupt", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	if !m.IsActive(s) || metaOf(m, s, "turn_end") != nil {
		t.Fatalf("an interrupt keeps the process: active=%v turn_end=%v", m.IsActive(s), metaOf(m, s, "turn_end"))
	}
	// Stop while it waits ends the process; the next message resumes the thread.
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return !m.IsActive(s) })
	if metaOf(m, s, "status") != "stopped" {
		t.Fatalf("after stop: %v", metaOf(m, s, "status"))
	}
	if _, err := m.ContinueSession(nil, s.ID, "welcome back", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed turn", func() bool { return strings.Contains(logText(m, s), "echo: welcome back") })
	if !strings.Contains(fileText(log), "thread/resume thr-0001") {
		t.Fatalf("resume:\n%s", fileText(log))
	}
}

func TestCodexAppSendNowAndInterruptBeforeStart(t *testing.T) {
	m, log, gate := codexAppManager(t, t.TempDir())
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "slow start"), "http://127.0.0.1:1", "bob")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "running", func() bool { return strings.Contains(fileText(log), "turn/start slow start") })
	// "Send now" on a queued message steers it in.
	m.mu.Lock()
	item := codexQueueLocked(s, "queued then sent", "")
	m.mu.Unlock()
	res, err := m.SendSteerNow(nil, s.ID, strOr(item.Value("id")), "bob")
	if err != nil || res.Value("mode") != "steer" {
		t.Fatalf("send now: %v %v", res, err)
	}
	waitFor(t, "steered", func() bool { return strings.Contains(logText(m, s), "steered: queued then sent") })
	touchFile(t, gate)
	waitFor(t, "waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	// Stop before the turn id is known: sent when the turn starts.
	m.mu.Lock()
	codexStateLocked(s).Set("interrupt_pending", true)
	s.Meta.Set("turn_state", "interrupting")
	m.mu.Unlock()
	lines, after := m.codexAppNotification(s, "turn/started", pyjson.NewObject("threadId", "thr-0001",
		"turn", pyjson.NewObject("id", "turn-x")))
	if lines != nil || after == nil {
		t.Fatal("a pending interrupt is sent at turn/started")
	}
	after()
	waitFor(t, "interrupt sent", func() bool { return strings.Contains(fileText(log), "turn/interrupt turn-x") })
}

func TestCodexAppApprovals(t *testing.T) {
	m, log, _ := codexAppManager(t, t.TempDir())
	full, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "approve it", "access_mode", "full_access"), "http://127.0.0.1:1", "carol")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "allowed", func() bool { return strings.Contains(logText(m, full), "approval: accept") })
	m.mu.Lock()
	fullID1 := codexApprovalRequestIDLocked(full, 1)
	rec := findApprovalLocked(full, fullID1)
	m.mu.Unlock()
	if !strings.HasPrefix(fullID1, "cx-") || !strings.HasSuffix(fullID1, "-1") || fullID1 == "cx-1" {
		t.Fatalf("expected epoch-scoped codex approval id, got %q", fullID1)
	}
	if rec == nil || rec.Value("status") != "allowed" || rec.Value("kind") != "command" || rec.Value("command") != "touch x" {
		t.Fatalf("approval record: %v", rec)
	}
	ro, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "approve it", "access_mode", "read_only"), "http://127.0.0.1:1", "carol")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "denied", func() bool { return strings.Contains(logText(m, ro), "approval: decline") })
	if !strings.Contains(fileText(log), "sandbox=readOnly approval=never") {
		t.Errorf("read-only params:\n%s", fileText(log))
	}
	// A person's decision (no automatic policy) goes back as the answer.
	m.mu.Lock()
	ro.Meta.Set("access_mode", "ask")
	m.mu.Unlock()
	waitFor(t, "waiting", func() bool { return metaOf(m, ro, "turn_state") == "waiting" })
	if _, err := m.Steer(nil, ro.ID, "approve again", nil); err != nil {
		t.Fatal(err)
	}
	var roID2 string
	waitFor(t, "pending", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		roID2 = codexApprovalRequestIDLocked(ro, 2)
		r := findApprovalLocked(ro, roID2)
		return r != nil && r.Value("status") == "pending"
	})
	if _, err := m.DecideApproval(ro.ID, roID2, "always", "", "carol"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "accepted for the session", func() bool { return strings.Contains(logText(m, ro), "approval: acceptForSession") })
}

func TestCodexAppWatchdog(t *testing.T) {
	m, log, _ := codexAppManager(t, t.TempDir())
	if CodexStallTimeout != 5*time.Minute || codexStallFromEnv("off") != 0 || codexStallFromEnv("90s") != 90*time.Second {
		t.Fatal("the watchdog is on by default (5 min); ARK_CODEX_STALL changes or disables it")
	}
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "stall here"), "http://127.0.0.1:1", "dan")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "error", func() bool { return strings.Contains(logText(m, s), "exceeded retry limit") })
	m.mu.Lock()
	codexQueueLocked(s, "queued after stall", "")
	m.mu.Unlock()
	m.codexStallWatch(time.Now()) // not yet
	if metaOf(m, s, "turn_state") != "running" {
		t.Fatal("the watchdog waits CodexStallTimeout")
	}
	m.codexStallWatch(time.Now().Add(CodexStallTimeout + time.Second))
	waitFor(t, "interrupt", func() bool { return strings.Contains(fileText(log), "turn/interrupt turn-1") })
	// The failed turn says why; the queued message then runs (D-0067).
	waitFor(t, "queued message runs", func() bool { return strings.Contains(logText(m, s), "echo: queued after stall") })
	if !strings.Contains(logText(m, s), "sent nothing for 5m0s") {
		t.Fatalf("the failed turn is in the log:\n%s", logText(m, s))
	}
	if !m.IsActive(s) {
		t.Fatal("the app server stays")
	}
}

// The same watchdog for `codex exec`: the stalled process is ended, the
// turn failed, and the queue goes on.
func TestCodexExecWatchdog(t *testing.T) {
	m, log, _ := codexAppManager(t, t.TempDir())
	CodexVersion = func(string) [3]int { return [3]int{0, 169, 0} }
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "stall here"), "http://127.0.0.1:1", "dan")
	if err != nil {
		t.Fatal(err)
	}
	if m.isCodexApp(s) {
		t.Fatal("exec for 0.169")
	}
	waitFor(t, "error", func() bool { return metaOf(m, s, "codex_stall") != nil })
	if _, err := m.Steer(nil, s.ID, "after stall", nil); err != nil {
		t.Fatal(err)
	}
	m.codexStallWatch(time.Now().Add(time.Minute))
	if !m.IsActive(s) {
		t.Fatal("not before CodexStallTimeout")
	}
	m.codexStallWatch(time.Now().Add(CodexStallTimeout + time.Second))
	waitFor(t, "next turn from the queue", func() bool { return strings.Contains(logText(m, s), "exec: after stall") })
	if !strings.Contains(fileText(log), "exec after stall") || !strings.Contains(logText(m, s), "sent nothing for 5m0s: exceeded retry limit") {
		t.Fatalf("log:\n%s\n%s", fileText(log), logText(m, s))
	}
}

func TestCodexAppFallbackToExec(t *testing.T) {
	m, log, _ := codexAppManager(t, t.TempDir())
	t.Setenv("ARK_FAKE_CODEX_APP_BROKEN", "1")
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "hello"), "http://127.0.0.1:1", "erin")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "exec turn", func() bool { return strings.Contains(logText(m, s), "exec: hello") })
	waitFor(t, "ended", func() bool { return !m.IsActive(s) })
	if metaOf(m, s, "status") != "stopped" || m.isCodexApp(s) || !m.codexAppOff.Load() {
		t.Fatalf("fallback: status=%v app=%v off=%v", metaOf(m, s, "status"), m.isCodexApp(s), m.codexAppOff.Load())
	}
	if !strings.Contains(fileText(log), "exec hello") {
		t.Fatalf("log:\n%s", fileText(log))
	}
	// Later sessions on this server use exec directly.
	next, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "again"), "http://127.0.0.1:1", "erin")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "exec again", func() bool { return strings.Contains(logText(m, next), "exec: again") })
	if strings.Contains(strOr(metaOf(m, next, "command_preview")), "app-server") {
		t.Fatal("exec after the fallback")
	}
}

func TestCodexAppModeSwitch(t *testing.T) {
	m, _, _ := codexAppManager(t, t.TempDir())
	argv := []string{"codex", "exec", "--json", "--skip-git-repo-check", "-c", "x=1", "-p", "fast", "do it"}
	if !m.codexAppWanted(argv) {
		t.Fatal("0.172 runs the app server")
	}
	if got := strings.Join(codexAppArgv(argv, "do it"), " "); got != `codex -c x=1 -c profile="fast" app-server` {
		t.Fatalf("argv: %s", got)
	}
	t.Setenv("ARK_CODEX_APP_SERVER", "0")
	if m.codexAppWanted(argv) {
		t.Fatal("ARK_CODEX_APP_SERVER=0 keeps exec")
	}
	t.Setenv("ARK_CODEX_APP_SERVER", "")
	CodexVersion = func(string) [3]int { return [3]int{0, 169, 0} }
	if m.codexAppWanted(argv) {
		t.Fatal("older Codex keeps exec")
	}
	t.Setenv("ARK_CODEX_APP_SERVER", "1")
	if !m.codexAppWanted(argv) || m.codexAppWanted([]string{"codex", "exec", "-s", "read-only", "x"}) {
		t.Fatal("=1 forces the app server, except for a command that picks its sandbox")
	}
}

func TestCodexAppItemLines(t *testing.T) {
	obj := func(raw string) *pyjson.Object {
		o, ok := pyjson.LoadsObject(raw)
		if !ok {
			t.Fatalf("bad json %s", raw)
		}
		return o
	}
	cases := []struct{ in, want string }{
		{`{"type":"fileChange","id":"f1","changes":[{"path":"/w/a.txt","kind":{"type":"add"},"diff":"A"}],"status":"completed"}`,
			`"type": "file_change", "changes": [{"path": "/w/a.txt", "kind": "add"}], "status": "completed"`},
		{`{"type":"collabAgentToolCall","id":"c1","tool":"spawnAgent","status":"completed","senderThreadId":"t","receiverThreadIds":["k1"],"prompt":"look","model":null,"agentsStates":{"k1":{"status":"pendingInit","message":null}}}`,
			`"tool": "spawn_agent"`},
		{`{"type":"reasoning","id":"r1","summary":["thinking"],"content":[]}`, `"type": "reasoning", "text": "thinking"`},
		{`{"type":"userMessage","id":"u1","content":[]}`, ``},
	}
	for _, c := range cases {
		got := codexItemLine(obj(c.in), true)
		if (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	if !strings.Contains(codexItemLine(obj(`{"type":"collabAgentToolCall","id":"c1","tool":"spawnAgent","status":"completed","receiverThreadIds":["k1"],"agentsStates":{"k1":{"status":"pendingInit"}}}`), true), `"pending_init"`) {
		t.Error("agent states in snake case")
	}
	line := codexRateLimitLine(obj(`{"primary":{"usedPercent":52,"windowDurationMins":10080,"resetsAt":1796346314},"planType":"pro"}`))
	if rl := providersRateLimits(line); rl == nil {
		t.Errorf("rate limits not read from %s", line)
	}
	// A spawned sub-agent shows in the session panel and ends with its activity.
	rows := []string{
		codexItemLine(obj(`{"type":"collabAgentToolCall","id":"c1","tool":"spawnAgent","status":"completed","receiverThreadIds":["k1"],"prompt":"scan the repo","agentsStates":{"k1":{"status":"running"}}}`), true),
		codexItemLine(obj(`{"type":"subAgentActivity","id":"a1","kind":"completed","agentThreadId":"k1","agentPath":"/root/scan"}`), true),
	}
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	for _, r := range rows {
		b.codexEventLine(r, "2026-11-30T00:00:00Z")
	}
	if task := b.tasks["k1"]; task == nil || task.Value("status") != "completed" {
		t.Fatalf("sub-agent task: %v", task)
	}
}

// A sub-agent's own items reach its tab (AgentTranscript), not the main
// transcript, also those that came before the spawn call named its thread.
func TestCodexAppSubagentTab(t *testing.T) {
	m, _, _ := codexAppManager(t, t.TempDir())
	s, err := m.Start(nil, pyjson.NewObject("platform", "codex", "prompt", "spawn one"), "http://127.0.0.1:1", "fay")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn", func() bool { return strings.Contains(logText(m, s), "spawned and done") })
	main, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(pyjson.Dumps(main))
	if strings.Contains(raw, "child: looking around") || !strings.Contains(raw, "spawn_agent") {
		t.Fatalf("main transcript: %s", raw)
	}
	tab, err := m.AgentTranscript(s.ID, "codex-call-spawn-1", TranscriptOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw = string(pyjson.Dumps(tab))
	if !strings.Contains(raw, "child: looking around") || !strings.Contains(raw, "pwd") || strings.Contains(raw, "spawned and done") {
		t.Fatalf("sub-agent tab: %s", raw)
	}
	if st := tab.Value("agent").(*pyjson.Object).Value("task").(*pyjson.Object).Value("status"); st != "completed" {
		t.Fatalf("sub-agent state: %v", st)
	}
}

// A sub-agent that completed a turn and then got more work (subagent_activity
// "interacted", then new items of its thread) shows running again: three
// sub-agents at work count three, not the one that never paused.
func TestCodexAppSubagentNextTurnRunning(t *testing.T) {
	obj := func(raw string) *pyjson.Object {
		o, ok := pyjson.LoadsObject(raw)
		if !ok {
			t.Fatalf("bad json %s", raw)
		}
		return o
	}
	act := func(id, kind, thread, path, parent string) string {
		line := codexItemLine(obj(`{"type":"subAgentActivity","id":"`+id+`","kind":"`+kind+`","agentThreadId":"`+thread+`","agentPath":"`+path+`"}`), true)
		if parent != "" {
			line = codexWithParent(line, parent)
		}
		return line
	}
	child := func(thread, id string, completed bool) string {
		return codexWithParent(codexItemLine(obj(`{"type":"commandExecution","id":"`+id+`","command":"ls","status":"inProgress"}`), completed), "codex-agent-"+thread)
	}
	rows := []string{
		act("s1", "started", "k1", "/root/graph", ""),
		act("s2", "started", "k2", "/root/runs", ""),
		act("s3", "started", "k3", "/root/routes", ""),
		child("k1", "e1", false), child("k2", "e2", false), child("k3", "e3", false),
		act("i1", "interacted", "root", "/root", "codex-agent-k3"), // k3 messages its parent
		child("k2", "e2", true),
		act("c2", "completed", "k2", "/root/runs", ""),
		child("k2", "e2", true), // a late end of an item: still completed
		child("k3", "e3", true),
		act("c3", "completed", "k3", "/root/routes", ""),
	}
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	run := func(lines []string) map[string]string {
		for _, r := range lines {
			b.codexEventLine(r, "2026-12-01T10:20:00Z")
		}
		out := map[string]string{}
		for thread, task := range b.tasks {
			out[thread] = strOr(task.Value("status"))
		}
		return out
	}
	if got := run(rows); got["k1"] != "running" || got["k2"] != "completed" || got["k3"] != "completed" {
		t.Fatalf("after the first turns: %v", got)
	}
	got := run([]string{
		act("i2", "interacted", "k2", "/root/runs", ""),                 // the parent sends k2 more work
		act("i3", "interacted", "k3", "/root/routes", "codex-agent-k1"), // another sub-agent sends k3 work
		child("k2", "e4", false), child("k3", "e5", false),
	})
	if got["k1"] != "running" || got["k2"] != "running" || got["k3"] != "running" {
		t.Fatalf("after more work: %v", got)
	}
	if task := b.tasks["k2"]; task.Has("ended_at") {
		t.Errorf("a running sub-agent keeps an end time: %v", task)
	}
	if got := run([]string{child("k2", "e4", true), act("c4", "completed", "k2", "/root/runs", "")}); got["k2"] != "completed" {
		t.Fatalf("second end: %v", got)
	}
}
