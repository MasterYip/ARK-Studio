// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Codex sessions through `codex app-server` (D-0066, 2026-11-30).  `codex
// exec` takes one message per process, so a message sent while a turn runs
// could only wait for the next turn.  The app server is one long-lived
// process per session that speaks JSON-RPC on stdin/stdout (one JSON object
// per line, no "jsonrpc" field):
//
//   ARK -> Codex   initialize, initialized, thread/start or thread/resume
//                  {threadId}, turn/start {threadId, input}, turn/steer
//                  {threadId, expectedTurnId, input}, turn/interrupt
//                  {threadId, turnId}, and the answers to Codex's requests
//   Codex -> ARK   the answers, notifications (turn/started, turn/completed,
//                  item/started, item/completed, error, token usage, rate
//                  limits ...) and requests (approvals)
//
// The process runs like a long-lived Claude Code session (stream_input.go):
// meta.stream_input with turn_state running / waiting / interrupting, under
// the session relay so it outlives a server restart, closed after
// StreamIdleTimeout without messages (the next message resumes the thread
// with thread/resume).  What differs:
//
//   - A message sent while a turn runs goes to turn/steer at once and joins
//     that turn.  When Codex cannot take it (a review or compact turn, or the
//     turn changed meanwhile) it stays queued and starts the next turn.
//   - Stop sends turn/interrupt (killed after StopGrace like Claude Code).
//   - Codex's requests for approval become ARK approvals (approvalPolicy
//     follows the access mode; ARK's policy answers them as it does for
//     Claude Code).
//   - The notifications are written to the session log as the `codex exec
//     --json` events they correspond to (codex_app_events.go), so the
//     transcript, the usage and rate-limit reports, the waiting check and the
//     sub-agent / background-task lists read them unchanged.
//   - Watchdog (D-0067, codex_stall.go): a turn that reported a 429,
//     capacity or "exceeded retry limit" error and then sends nothing for
//     CodexStallTimeout ends as failed; queued messages then go on.
//
// The protocol state lives in meta.codex_app, so a server that takes over a
// relayed process (relay.go Resume) continues with the answers of requests
// the previous server sent.
//
// `codex exec` stays: ARK_CODEX_APP_SERVER=0 turns the app server off, =1
// forces it; by default it is used from codexAppSince on, for the standard
// `codex exec …` command (a custom command that picks its own sandbox keeps
// exec).  When the app server does not start or initialize, the session runs
// the turn with `codex exec` and this server keeps using exec.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/rnd"
)

const codexAppProtocol = "codex-app-server"

var (
	// codexAppSince is the first Codex version checked with the app server
	// (turn/steer, approvals, the item events ARK reads).
	codexAppSince = [3]int{0, 172, 0}
	// CodexAppInitTimeout: no thread after this long falls back to exec.
	CodexAppInitTimeout = envDuration("ARK_CODEX_APP_INIT", 90*time.Second)
	// codexSteerWait is how long a steer waits for Codex's answer before it
	// returns (the answer is still applied when it comes later).
	codexSteerWait = 5 * time.Second
	// codexTurnIDWait: a steer right after turn/start waits this long for
	// the turn id.
	codexTurnIDWait = 3 * time.Second
	// codexNoisy are notifications ARK does not need (streaming deltas the
	// completed items repeat); the app server leaves them out.
	codexNoisy = []string{"item/agentMessage/delta", "item/reasoning/summaryTextDelta", "item/reasoning/summaryPartAdded",
		"item/reasoning/textDelta", "item/commandExecution/outputDelta", "item/fileChange/outputDelta", "item/plan/delta",
		"turn/moderationMetadata", "turn/diff/updated", "thread/readState/changed", "rawResponseItem/completed",
		"rawResponse/completed", "item/mcpToolCall/progress", "fuzzyFileSearch/sessionUpdated", "fuzzyFileSearch/sessionCompleted",
		"process/outputDelta", "command/exec/outputDelta"}
)

// codexAppWanted reports whether a Codex command runs as an app server.
func (m *Manager) codexAppWanted(argv []string) bool {
	mode := pytext.Lower(pytext.Strip(os.Getenv("ARK_CODEX_APP_SERVER")))
	switch mode {
	case "0", "off", "false", "no", "exec":
		return false
	}
	if m.codexAppOff.Load() || len(argv) < 2 || indexOf(argv, "exec") < 1 || contains(argv, "resume") || codexChoosesSandbox(argv) {
		return false
	}
	if mode == "1" || mode == "on" || mode == "true" || mode == "yes" {
		return true
	}
	return versionAtLeast(CodexVersion(argv[0]), codexAppSince)
}

func tomlQuote(s string) string { return string(pyjson.Dumps(s)) }

// codexAppArgv turns a `codex exec … <prompt>` command into `codex …
// app-server`: the config overrides and features stay, a profile becomes
// `-c profile=…`, exec's own flags and the prompt go.
func codexAppArgv(argv []string, prompt string) []string {
	out := []string{argv[0]}
	at := indexOf(argv, "exec")
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if i == at || (prompt != "" && a == prompt) {
			continue
		}
		switch {
		case (a == "-c" || a == "--config" || a == "--enable" || a == "--disable") && i+1 < len(argv):
			out = append(out, a, argv[i+1])
			i++
		case strings.HasPrefix(a, "--config=") || strings.HasPrefix(a, "--enable=") || strings.HasPrefix(a, "--disable="):
			out = append(out, a)
		case (a == "-p" || a == "--profile") && i+1 < len(argv):
			out = append(out, "-c", "profile="+tomlQuote(argv[i+1]))
			i++
		}
	}
	return append(out, "app-server")
}

// codexAppAgentArgs is a named agent (`-p <profile>`) for the app server.
func codexAppAgentArgs(flag []string) []string {
	if len(flag) == 2 && flag[0] == "-p" {
		return []string{"-c", "profile=" + tomlQuote(flag[1])}
	}
	return nil
}

// codexAppPolicy is the sandbox and approval policy of an access mode:
// the same filesystem as `codex exec` (workspace plus the registered
// writable places, network on).  A full-access session may ask to go
// beyond the sandbox (approvals, answered by ARK's policy); the read modes
// never ask.
func codexAppPolicy(access string, writable []string) (sandbox string, policy *pyjson.Object, approval string) {
	if access == "full_access" || access == "accept_edits" || access == "ask" {
		roots := make([]any, 0, len(writable))
		for _, d := range writable {
			roots = append(roots, d)
		}
		approval = "never"
		if access == "full_access" {
			approval = "on-request"
		}
		return "workspace-write", pyjson.NewObject("type", "workspaceWrite", "writableRoots", roots, "networkAccess", true,
			"excludeTmpdirEnvVar", false, "excludeSlashTmp", false), approval
	}
	return "read-only", pyjson.NewObject("type", "readOnly", "networkAccess", true), "never"
}

func codexStateLocked(s *Session) *pyjson.Object {
	st, _ := s.Meta.Value("codex_app").(*pyjson.Object)
	return st
}

func isCodexAppLocked(s *Session) bool { return codexStateLocked(s) != nil && isStream(s) }

func (m *Manager) isCodexApp(s *Session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return isCodexAppLocked(s)
}

func codexPendingLocked(st *pyjson.Object) *pyjson.Object {
	p, ok := st.Value("pending").(*pyjson.Object)
	if !ok {
		p = pyjson.NewObject()
		st.Set("pending", p)
	}
	return p
}

// codexRPC sends one request; the channel receives Codex's answer (the
// whole response object) when it arrives while this server runs.
func (m *Manager) codexRPC(s *Session, method string, params any, note *pyjson.Object) (int64, chan *pyjson.Object, error) {
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return 0, nil, serr("not a Codex app-server session", 409, "")
	}
	id := intOr(st.Value("next_id"), 1)
	st.Set("next_id", id+1)
	if note == nil {
		note = pyjson.NewObject()
	}
	note.Set("method", method)
	codexPendingLocked(st).Set(strconv.FormatInt(id, 10), note)
	ch := make(chan *pyjson.Object, 1)
	if s.codexWait == nil {
		s.codexWait = map[int64]chan *pyjson.Object{}
	}
	s.codexWait[id] = ch
	m.saveLocked(s)
	m.mu.Unlock()
	frame := pyjson.NewObject("id", id, "method", method, "params", params)
	if err := m.writeInput(s, string(pyjson.Dumps(frame)), false, nil); err != nil {
		m.mu.Lock()
		codexPendingLocked(st).Delete(strconv.FormatInt(id, 10))
		delete(s.codexWait, id)
		m.mu.Unlock()
		return 0, nil, err
	}
	return id, ch, nil
}

func (m *Manager) codexSend(s *Session, frame *pyjson.Object) error {
	return m.writeInput(s, string(pyjson.Dumps(frame)), false, nil)
}

// codexUserInput is the input of a turn: the text and local images.
func codexUserInput(text string, images []string) []any {
	out := []any{}
	if pytext.Strip(text) != "" {
		out = append(out, pyjson.NewObject("type", "text", "text", text, "text_elements", []any{}))
	}
	for _, p := range images {
		out = append(out, pyjson.NewObject("type", "localImage", "path", p))
	}
	return out
}

// codexImagePaths are the absolute paths of the media in entries.
func (m *Manager) codexImagePaths(s *Session, entries []*pyjson.Object) []string {
	var out []string
	for _, e := range entries {
		if e.Value("kind") != "media" {
			continue
		}
		if target, _, err := m.artifactTarget(s, strOr(e.Value("path"))); err == nil {
			if _, ok := imageTypes[strings.ToLower(filepath.Ext(target))]; ok {
				out = append(out, target)
			}
		}
	}
	return out
}

func stringsOfAny(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// codexAppBegin starts a new app-server process and queues its first turn.
func (m *Manager) codexAppBegin(s *Session, text string, images []string, resumeID, preamble string, thread, turn *pyjson.Object, retry func()) {
	st := pyjson.NewObject("phase", "init", "next_id", int64(1), "pending", pyjson.NewObject(), "thread", "", "turn", "",
		"resume", resumeID, "thread_params", thread, "turn_params", turn)
	if pytext.Strip(text) != "" || len(images) > 0 {
		st.Set("input", pyjson.NewObject("text", text, "images", strList(images)))
	}
	m.mu.Lock()
	s.Meta.Set("codex_app", st)
	s.codexRetry, s.codexFallbackPreamble = retry, codexFallbackForResume(resumeID, preamble)
	m.saveLocked(s)
	p := s.proc
	m.mu.Unlock()
	caps := pyjson.NewObject("experimentalApi", true, "optOutNotificationMethods", strList(codexNoisy))
	params := pyjson.NewObject("clientInfo", pyjson.NewObject("name", "ark_studio", "title", "ARK Studio", "version", "1"),
		"capabilities", caps)
	if _, _, err := m.codexRPC(s, "initialize", params, nil); err != nil {
		m.codexAppAbort(s, p)
		return
	}
	go func() {
		deadline := time.Now().Add(CodexAppInitTimeout)
		for time.Now().Before(deadline) {
			if p == nil || !p.running() {
				return
			}
			m.mu.Lock()
			st := codexStateLocked(s)
			ready := st == nil || st.Value("phase") == "ready" || s.proc != p
			m.mu.Unlock()
			if ready {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		m.codexAppAbort(s, p)
	}()
}

// codexAppAbort ends an app server that did not get going; finish then runs
// the turn with codex exec (codexFallback).
func (m *Manager) codexAppAbort(s *Session, p *process) {
	if p == nil || !p.running() {
		return
	}
	p.closeStdin()
	go func() {
		deadline := time.Now().Add(3 * time.Second)
		for p.running() && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		m.terminate(p)
	}()
}

// codexFallback is called by finish: an app server that ended before its
// thread was open turns the app server off for this server and runs the
// turn again with codex exec.  nil when this does not apply.
func (m *Manager) codexFallback(s *Session) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := codexStateLocked(s)
	if st == nil || st.Value("phase") == "ready" || s.stopRequested || s.codexRetry == nil || m.detaching.Load() ||
		!activeStatuses[strOr(s.Meta.Value("status"))] {
		return nil
	}
	retry := s.codexRetry
	s.codexRetry = nil
	m.codexAppOff.Store(true)
	s.Meta.Delete("codex_app")
	s.Meta.Delete("stream_input")
	s.Meta.Delete("turn_state")
	s.Meta.Set("status", "starting").Set("pid", nil)
	s.proc = nil
	m.saveLocked(s)
	return retry
}

// ---------------------------------------------------------------- input

// codexStartTurnLocked prepares turn/start (caller holds m.mu): the turn
// runs from now on.
func codexTurnParamsLocked(st *pyjson.Object, text string, images []string) *pyjson.Object {
	params := objOr(st.Value("turn_params")).Copy()
	params.Set("threadId", strOr(st.Value("thread"))).Set("input", codexUserInput(text, images))
	return params
}

// codexStartTurn sends turn/start with a message (recorded as display when
// record is set).
func (m *Manager) codexStartTurn(s *Session, text string, images []string, display string, record bool) error {
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return serr("not a Codex app-server session", 409, "")
	}
	params := codexTurnParamsLocked(st, text, images)
	st.Set("turn", "").Set("turn_usage", pyjson.NewObject())
	s.Meta.Delete("codex_stall")
	s.Meta.Set("turn_state", "running")
	clearBackgroundPendingLocked(s)
	m.saveLocked(s)
	m.mu.Unlock()
	m.markTurnStart(s)
	if _, _, err := m.codexRPC(s, "turn/start", params, nil); err != nil {
		m.mu.Lock()
		s.Meta.Set("turn_state", "waiting")
		m.saveLocked(s)
		m.mu.Unlock()
		return err
	}
	if record {
		m.appendEvent(s, "stdout", "› "+strings.TrimRight(display, "\r\n"), "input")
	}
	return nil
}

// codexQueueLocked adds a message to the queue (the next turn takes it).
// Any pasted media entries are stored as kind/path/label references so
// codexDrain / antigravityACPDrain deliver them on the next turn.
func codexQueueLocked(s *Session, text, note string, entries ...*pyjson.Object) *pyjson.Object {
	if strings.TrimSpace(text) == "" && len(entries) > 0 {
		text = "Use the attached context."
	}
	item := pyjson.NewObject("id", "st_"+rnd.Hex("sessions", 4), "text", text, "status", "queued", "channel", "next_turn",
		"created_at", NowISO(), "delivered_at", nil, "error", note)
	if media := steerMedia(entries); len(media) > 0 {
		item.Set("context", media)
	}
	queue, _ := s.Meta.Value("steer_queue").([]any)
	if queue == nil {
		queue = []any{}
	}
	s.Meta.Set("steer_queue", append(queue, item))
	return item
}

// codexAppSend delivers a message to a live app server: turn/start when it
// waits, turn/steer while a turn runs.  item is the queued message it comes
// from (nil: a direct message, queued here when Codex cannot take it now).
// mode is "stdin" (a new turn), "steer" (joined the running turn) or
// "queued" (waits for the next turn).
func (m *Manager) codexAppSend(s *Session, text string, entries []*pyjson.Object, display string, item *pyjson.Object) (string, error) {
	m.autoTitle(s, text)
	payload := composeMessage(text, entries)
	images := m.codexImagePaths(s, entries)
	if strings.TrimSpace(display) == "" {
		display = payload
	}
	queue := func(note string) (string, error) {
		m.mu.Lock()
		if item == nil {
			item = codexQueueLocked(s, text, note, entries...)
		} else {
			item.Set("status", "queued").Set("error", note)
		}
		m.saveLocked(s)
		m.mu.Unlock()
		m.notify(s, EventSessionUpdated)
		return "queued", nil
	}
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return "", serr("not a Codex app-server session", 409, "")
	}
	state := strOr(s.Meta.Value("turn_state"))
	ready := st.Value("phase") == "ready"
	m.mu.Unlock()
	if !ready {
		return queue("")
	}
	if state == "waiting" {
		if err := m.codexStartTurn(s, payload, images, display, true); err != nil {
			return "", err
		}
		m.recordMedia(s, entries)
		if item != nil {
			m.mu.Lock()
			item.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "stdin").Set("error", "")
			m.saveLocked(s)
			m.mu.Unlock()
		}
		return "stdin", nil
	}
	// A turn runs: join it.  Its id may still be on its way (turn/start).
	turnID := ""
	deadline := time.Now().Add(codexTurnIDWait)
	for {
		m.mu.Lock()
		turnID = strOr(st.Value("turn"))
		state = strOr(s.Meta.Value("turn_state"))
		m.mu.Unlock()
		if turnID != "" || state == "waiting" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if state == "waiting" { // the turn ended meanwhile
		return m.codexAppSend(s, text, entries, display, item)
	}
	if turnID == "" || state == "interrupting" {
		return queue("")
	}
	m.mu.Lock()
	if item == nil {
		item = codexQueueLocked(s, text, "", entries...)
	}
	itemID := strOr(item.Value("id"))
	thread := strOr(st.Value("thread"))
	m.mu.Unlock()
	note := pyjson.NewObject("steer", itemID, "display", display, "turn", turnID)
	if len(entries) > 0 {
		var media []any
		for _, e := range entries {
			if e.Value("kind") == "media" {
				media = append(media, e.Value("path"))
			}
		}
		if media != nil {
			note.Set("media", media)
		}
	}
	params := pyjson.NewObject("threadId", thread, "expectedTurnId", turnID, "clientUserMessageId", itemID,
		"input", codexUserInput(payload, images))
	id, ch, err := m.codexRPC(s, "turn/steer", params, note)
	if err != nil {
		return queue("")
	}
	m.mu.Lock()
	item.Set("steer_request", id)
	m.saveLocked(s)
	m.mu.Unlock()
	select {
	case <-ch:
	case <-time.After(codexSteerWait):
		return "queued", nil // the answer is applied when it comes (codexAppResponse)
	}
	// codexAppResponse ran before the channel was filled.
	m.mu.Lock()
	status := strOr(item.Value("status"))
	m.mu.Unlock()
	if status == "delivered" {
		return "steer", nil
	}
	return "queued", nil
}

// codexAppStop interrupts the running turn (handled: true), or reports that
// the process waits (the caller ends it).
func (m *Manager) codexAppStop(s *Session, p *process) bool {
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil || pyjson.Str(or(s.Meta.Value("turn_state"), "running")) != "running" || st.Value("phase") != "ready" {
		m.mu.Unlock()
		return false
	}
	s.Meta.Set("turn_state", "interrupting")
	turnID, thread := strOr(st.Value("turn")), strOr(st.Value("thread"))
	if turnID == "" {
		st.Set("interrupt_pending", true) // sent at turn/started
	}
	m.saveLocked(s)
	m.mu.Unlock()
	if turnID != "" {
		if _, _, err := m.codexRPC(s, "turn/interrupt", pyjson.NewObject("threadId", thread, "turnId", turnID), nil); err != nil {
			m.mu.Lock()
			s.Meta.Set("turn_state", "running")
			m.mu.Unlock()
			return false
		}
	}
	go m.killIfStuck(s, p, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return s.Meta.Value("turn_state") == "interrupting"
	})
	return true
}

// ---------------------------------------------------------------- output

// codexAppLine follows one stdout line of the app server: answers move the
// protocol on, notifications become `codex exec --json` lines for the log
// (returned), requests become approvals.  after runs once the lines are
// recorded (a next turn starts after the end of the last one).
func (m *Manager) codexAppLine(s *Session, text string) (lines []string, after func()) {
	obj, ok := jsonLineObject(text)
	if !ok {
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		return []string{text}, nil
	}
	method := strOr(obj.Value("method"))
	_, hasID := obj.Get("id")
	switch {
	case method == "" && hasID:
		return m.codexAppResponse(s, obj)
	case method != "" && hasID:
		m.codexAppRequest(s, method, obj.Value("id"), objOr(obj.Value("params")))
		return nil, nil
	case method != "":
		return m.codexAppNotification(s, method, objOr(obj.Value("params")))
	}
	return nil, nil
}

func rpcErrorText(obj *pyjson.Object) string {
	e, ok := obj.Value("error").(*pyjson.Object)
	if !ok {
		return ""
	}
	msg := strOr(e.Value("message"))
	if msg == "" {
		msg = "error " + pyjson.Str(e.Value("code"))
	}
	return msg
}

func codexLine(kv ...any) string { return string(pyjson.Dumps(pyjson.NewObject(kv...))) }

func codexErrorLine(msg string) string { return codexLine("type", "error", "message", msg) }

func (m *Manager) codexAppResponse(s *Session, obj *pyjson.Object) ([]string, func()) {
	id, _ := pyIntValue(obj.Value("id"))
	key := strconv.FormatInt(id, 10)
	m.mu.Lock()
	st := codexStateLocked(s)
	var note *pyjson.Object
	if st != nil {
		p := codexPendingLocked(st)
		note, _ = p.Value(key).(*pyjson.Object)
		p.Delete(key)
	}
	ch := s.codexWait[id]
	delete(s.codexWait, id)
	m.mu.Unlock()
	if ch != nil {
		defer func() { ch <- obj }()
	}
	if note == nil {
		return nil, nil
	}
	failure := rpcErrorText(obj)
	result := objOr(obj.Value("result"))
	switch strOr(note.Value("method")) {
	case "initialize":
		if failure != "" {
			m.codexAppAbort(s, m.procOf(s))
			return []string{codexErrorLine("Codex app server: " + failure)}, nil
		}
		_ = m.codexSend(s, pyjson.NewObject("method", "initialized"))
		m.codexOpenThread(s, true)
	case "thread/start", "thread/resume":
		method := strOr(note.Value("method"))
		if failure != "" {
			if method == "thread/resume" {
				m.codexOpenThread(s, false)
				return []string{codexLine("type", "item.completed", "item", pyjson.NewObject("type", "error",
					"message", "Codex could not resume its thread ("+failure+"); the conversation continues in a new thread."))}, nil
			}
			m.codexAppAbort(s, m.procOf(s))
			return []string{codexErrorLine("Codex app server: " + failure)}, nil
		}
		thread := strOr(objOr(result.Value("thread")).Value("id"))
		m.mu.Lock()
		st.Set("thread", thread).Set("phase", "ready").Delete("resume")
		input, _ := st.Delete("input").(*pyjson.Object)
		fallbackPreamble := s.codexFallbackPreamble
		s.codexRetry, s.codexFallbackPreamble = nil, ""
		if input == nil {
			s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
		}
		m.saveLocked(s)
		m.mu.Unlock()
		lines := []string{codexLine("type", "thread.started", "thread_id", thread)}
		if input != nil {
			text, images := prependFallbackPreamble(method == "thread/start", fallbackPreamble, strOr(input.Value("text"))), stringsOfAny(input.Value("images"))
			return lines, func() {
				if err := m.codexStartTurn(s, text, images, "", false); err != nil {
					m.appendEvent(s, "stdout", codexErrorLine("Codex: "+err.Error()), "")
				}
			}
		}
		return lines, func() { m.codexDrain(s); m.notify(s, EventTurnEnded) }
	case "turn/start":
		if failure != "" {
			m.mu.Lock()
			s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
			setTurnEndLocked(s, "error", failure)
			m.saveLocked(s)
			m.mu.Unlock()
			return []string{codexLine("type", "turn.failed", "error", pyjson.NewObject("message", failure))}, func() { m.notify(s, EventTurnEnded) }
		}
		turn := strOr(objOr(result.Value("turn")).Value("id"))
		m.mu.Lock()
		if strOr(st.Value("turn")) == "" && s.Meta.Value("turn_state") != "waiting" {
			st.Set("turn", turn)
		}
		m.saveLocked(s)
		m.mu.Unlock()
	case "turn/steer":
		itemID := strOr(note.Value("steer"))
		display := strOr(note.Value("display"))
		m.mu.Lock()
		var item *pyjson.Object
		for _, e := range objects(s.Meta.Value("steer_queue")) {
			if strOr(e.Value("id")) == itemID {
				item = e
			}
		}
		waiting := s.Meta.Value("turn_state") == "waiting"
		if item != nil {
			item.Delete("steer_request")
			if failure == "" {
				item.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "steer").Set("error", "")
			} else {
				item.Set("status", "queued").Set("channel", "next_turn").
					Set("error", "Codex did not take it into the running turn ("+failure+"); it starts the next turn.")
			}
		}
		m.saveLocked(s)
		m.mu.Unlock()
		if failure == "" {
			m.appendEvent(s, "stdout", "› "+strings.TrimRight(display, "\r\n"), "input")
			if media, ok := note.Value("media").([]any); ok && len(media) > 0 {
				m.appendEvent(s, "stdout", string(pyjson.Dumps(media)), "media")
			}
			return nil, func() { m.notify(s, EventSessionUpdated) }
		}
		if waiting {
			return nil, func() { m.codexDrain(s) }
		}
		return nil, func() { m.notify(s, EventSessionUpdated) }
	case "turn/interrupt":
		if failure != "" {
			m.mu.Lock()
			if s.Meta.Value("turn_state") == "interrupting" {
				st.Set("interrupt_pending", true) // the turn was not active yet: at turn/started
				m.saveLocked(s)
			}
			m.mu.Unlock()
		}
	}
	return nil, nil
}

func (m *Manager) procOf(s *Session) *process {
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.proc
}

// codexOpenThread sends thread/resume (the session's Codex thread) or
// thread/start.
func (m *Manager) codexOpenThread(s *Session, resume bool) {
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return
	}
	params := objOr(st.Value("thread_params")).Copy()
	thread := strOr(st.Value("resume"))
	m.mu.Unlock()
	method := "thread/start"
	if resume && thread != "" {
		method = "thread/resume"
		params.Set("threadId", thread).Set("excludeTurns", true)
	}
	if _, _, err := m.codexRPC(s, method, params, nil); err != nil {
		m.codexAppAbort(s, m.procOf(s))
	}
}

// codexDrain starts the next turn with the first queued message, when the
// app server waits.
func (m *Manager) codexDrain(s *Session) {
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil || st.Value("phase") != "ready" || s.Meta.Value("turn_state") != "waiting" || !queuedNextLocked(s) {
		m.mu.Unlock()
		return
	}
	var next *pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("status") == "queued" && !e.Has("steer_request") {
			next = e
			break
		}
	}
	if next == nil {
		m.mu.Unlock()
		return
	}
	next.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "stdin").Set("error", "")
	text, media := strOr(next.Value("text")), steerContextLocked(next)
	m.saveLocked(s)
	m.mu.Unlock()
	entries := m.steerEntries(s, media) // the images pasted with it
	if err := m.codexStartTurn(s, composeMessage(text, entries), m.codexImagePaths(s, entries), text+contextMarker(entries), true); err != nil {
		m.mu.Lock()
		next.Set("status", "failed").Set("error", err.Error())
		m.saveLocked(s)
		m.mu.Unlock()
	} else {
		m.recordMedia(s, entries)
	}
	m.notify(s, EventTurnEnded)
}

func (m *Manager) codexAppNotification(s *Session, method string, p *pyjson.Object) ([]string, func()) {
	thread := strOr(p.Value("threadId"))
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return nil, nil
	}
	main := strOr(st.Value("thread"))
	other := thread != "" && main != "" && thread != main
	if !other && method != "error" && s.Meta.Has("codex_stall") {
		s.Meta.Delete("codex_stall") // something moves again (codex_stall.go)
	}
	m.mu.Unlock()
	if other {
		// A sub-agent's own thread: its items go to its tab (codexChildLines).
		if method == "item/started" || method == "item/completed" {
			return m.codexChildLines(s, thread, objOr(p.Value("item")), method == "item/completed"), nil
		}
		return nil, nil
	}
	switch method {
	case "turn/started":
		turn := strOr(objOr(p.Value("turn")).Value("id"))
		m.mu.Lock()
		st.Set("turn", turn)
		if s.Meta.Value("turn_state") == "waiting" { // a turn ARK did not start
			s.Meta.Set("turn_state", "running")
			clearBackgroundPendingLocked(s)
		}
		interrupt := pyjson.Truthy(st.Delete("interrupt_pending")) && s.Meta.Value("turn_state") == "interrupting"
		m.saveLocked(s)
		m.mu.Unlock()
		if interrupt {
			return nil, func() {
				_, _, _ = m.codexRPC(s, "turn/interrupt", pyjson.NewObject("threadId", main, "turnId", turn), nil)
			}
		}
		return nil, nil
	case "turn/completed":
		return m.codexTurnCompleted(s, objOr(p.Value("turn")))
	case "item/started", "item/completed":
		it := objOr(p.Value("item"))
		var lines []string
		if line := codexItemLine(it, method == "item/completed"); line != "" {
			lines = append(lines, line)
		}
		// A spawned sub-agent: its thread's items now have their tab.
		return append(lines, m.codexNoteChildren(s, it)...), nil
	case "turn/plan/updated":
		if line := codexPlanLine(p); line != "" {
			return []string{line}, nil
		}
	case "error":
		e := objOr(p.Value("error"))
		msg := strOr(e.Value("message"))
		if d := strOr(e.Value("additionalDetails")); d != "" && !strings.Contains(msg, d) {
			msg += " (" + d + ")"
		}
		if msg == "" {
			msg = "Codex reported an error"
		}
		retry := pyjson.Truthy(p.Value("willRetry"))
		if codexStallError(msg + " " + string(pyjson.Dumps(e.Value("codexErrorInfo")))) {
			m.mu.Lock()
			s.Meta.Set("codex_stall", pyjson.NewObject("at", NowISO(), "error", msg))
			m.saveLocked(s)
			m.mu.Unlock()
		}
		return []string{codexLine("type", "error", "message", msg, "will_retry", retry)}, nil
	case "thread/tokenUsage/updated":
		last := objOr(objOr(p.Value("tokenUsage")).Value("last"))
		m.mu.Lock()
		u, ok := st.Value("turn_usage").(*pyjson.Object)
		if !ok {
			u = pyjson.NewObject()
			st.Set("turn_usage", u)
		}
		for _, k := range []string{"inputTokens", "cachedInputTokens", "outputTokens", "reasoningOutputTokens", "totalTokens"} {
			if n, ok := pyIntValue(last.Value(k)); ok && n > 0 {
				u.Set(k, intOr(u.Value(k), 0)+n)
			}
		}
		m.mu.Unlock()
	case "account/rateLimits/updated":
		line := codexRateLimitLine(objOr(p.Value("rateLimits")))
		if line == "" {
			return nil, nil
		}
		m.mu.Lock()
		same := strOr(st.Value("rate_limits")) == line
		st.Set("rate_limits", line)
		m.mu.Unlock()
		if !same {
			return []string{line}, nil
		}
	case "warning", "configWarning", "deprecationNotice", "guardianWarning":
		msg := firstString(p, "message", "summary", "details")
		if msg != "" {
			return []string{codexLine("type", "item.completed", "item", pyjson.NewObject("type", "error", "message", msg))}, nil
		}
	case "serverRequest/resolved":
		id := "cx-" + pyjson.Str(p.Value("requestId"))
		m.mu.Lock()
		if r := findApprovalLocked(s, id); r != nil && r.Value("status") == "pending" {
			r.Set("status", "expired").Set("message", "Codex no longer waits for this decision").
				Set("decided_at", NowISO()).Set("decided_by", "adapter")
			m.saveLocked(s)
		}
		m.mu.Unlock()
	}
	return nil, nil
}

// codexTurnCompleted ends the turn: the next queued message starts the
// next one (not after a failed turn).
func (m *Manager) codexTurnCompleted(s *Session, turn *pyjson.Object) ([]string, func()) {
	id, status := strOr(turn.Value("id")), strOr(turn.Value("status"))
	m.mu.Lock()
	st := codexStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return nil, nil
	}
	if id != "" && strOr(st.Value("ended_turn")) == id { // the watchdog ended it already
		st.Delete("ended_turn")
		m.saveLocked(s)
		m.mu.Unlock()
		return nil, nil
	}
	interrupted := s.Meta.Value("turn_state") == "interrupting" || status == "interrupted"
	failed := status == "failed"
	usage, _ := st.Delete("turn_usage").(*pyjson.Object)
	st.Set("turn", "")
	st.Delete("interrupt_pending")
	s.Meta.Delete("codex_stall")
	s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
	msg := ""
	if failed {
		msg = strOr(objOr(turn.Value("error")).Value("message"))
		if msg == "" {
			msg = "Codex turn failed"
		}
	}
	drain := !failed && queuedNextLocked(s)
	switch {
	case drain:
	case interrupted:
		s.Meta.Delete("turn_end")
	case failed:
		setTurnEndLocked(s, "error", msg)
	default:
		setTurnEndDoneLocked(s, codexLastAgentText(turn))
	}
	m.saveLocked(s)
	m.mu.Unlock()
	m.guardAfterTurn(s)
	if failed {
		m.afterQuotaTurn(s)
	}
	var line string
	switch {
	case failed:
		line = codexLine("type", "turn.failed", "error", pyjson.NewObject("message", msg), "app", true)
	case interrupted:
		line = codexLine("type", "turn.interrupted", "app", true)
	default:
		line = codexLine("type", "turn.completed", "usage", codexUsage(usage), "app", true)
	}
	return []string{line}, func() {
		if drain {
			m.codexDrain(s)
		}
		m.notify(s, EventTurnEnded)
	}
}

func codexUsage(u *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	if u == nil {
		return out
	}
	for _, kv := range [][2]string{{"inputTokens", "input_tokens"}, {"cachedInputTokens", "cached_input_tokens"},
		{"outputTokens", "output_tokens"}, {"reasoningOutputTokens", "reasoning_output_tokens"}} {
		if n, ok := pyIntValue(u.Value(kv[0])); ok {
			out.Set(kv[1], n)
		}
	}
	return out
}

func codexLastAgentText(turn *pyjson.Object) string {
	text := ""
	for _, it := range objects(turn.Value("items")) {
		if it.Value("type") == "agentMessage" {
			text = strOr(it.Value("text"))
		}
	}
	return text
}

// ---------------------------------------------------------------- approvals

// codexAppRequest answers a request from Codex: approvals go to ARK's
// approvals (and its policy), questions ARK cannot ask are declined.
func (m *Manager) codexAppRequest(s *Session, method string, id any, p *pyjson.Object) {
	reply := func(result any) {
		_ = m.codexSend(s, pyjson.NewObject("id", id, "result", result))
	}
	native := method + "#" + string(pyjson.Dumps(id))
	request := pyjson.NewObject("request_id", "cx-"+pyjson.Str(id), "protocol", codexAppProtocol, "native_id", native,
		"description", strOr(p.Value("reason")), "input", p)
	switch method {
	case "item/commandExecution/requestApproval", "execCommandApproval":
		cmd := strOr(p.Value("command"))
		if list := stringsOfAny(p.Value("command")); len(list) > 0 {
			cmd = strings.Join(list, " ")
		}
		request.Set("kind", "command").Set("tool", "Bash").Set("command", codexCommand(cmd))
	case "item/fileChange/requestApproval", "applyPatchApproval":
		path := strOr(p.Value("grantRoot"))
		if fc, ok := p.Value("fileChanges").(*pyjson.Object); ok && path == "" && fc.Len() > 0 {
			path = fc.Keys()[0]
		}
		request.Set("kind", "file_change").Set("tool", "Edit").Set("path", path)
	case "item/permissions/requestApproval":
		request.Set("kind", "permissions").Set("tool", "Permissions")
	case "item/tool/requestUserInput":
		reply(pyjson.NewObject("answers", pyjson.NewObject()))
		return
	case "mcpServer/elicitation/request":
		reply(pyjson.NewObject("action", "decline", "content", nil, "_meta", nil))
		return
	default:
		_ = m.codexSend(s, pyjson.NewObject("id", id, "error", pyjson.NewObject("code", int64(-32601),
			"message", "ARK does not handle "+method)))
		return
	}
	m.registerPermissionRequest(s, request)
}

// codexApprovalFrame is the answer to an approval request of Codex.
func codexApprovalFrame(record *pyjson.Object, allow bool, scope string) *pyjson.Object {
	native := strOr(record.Value("native_id"))
	i := strings.LastIndex(native, "#")
	if i < 0 {
		return nil
	}
	method := native[:i]
	id, err := pyjson.Loads(native[i+1:])
	if err != nil {
		return nil
	}
	always := scope == "always"
	var result *pyjson.Object
	switch method {
	case "execCommandApproval", "applyPatchApproval":
		var d any = "approved"
		if always {
			d = "approved_for_session"
		}
		if !allow {
			d = "abort"
		}
		result = pyjson.NewObject("decision", d)
	case "item/permissions/requestApproval":
		grant := pyjson.NewObject()
		if allow {
			if in, ok := record.Value("input").(*pyjson.Object); ok {
				if req, ok := in.Value("permissions").(*pyjson.Object); ok {
					for _, k := range req.Keys() {
						if v := req.Value(k); v != nil {
							grant.Set(k, v)
						}
					}
				}
			}
		}
		sc := "turn"
		if always && allow {
			sc = "session"
		}
		result = pyjson.NewObject("permissions", grant, "scope", sc)
	default:
		d := "accept"
		if always {
			d = "acceptForSession"
		}
		if !allow {
			d = "decline"
		}
		result = pyjson.NewObject("decision", d)
	}
	return pyjson.NewObject("id", id, "result", result)
}

// ---------------------------------------------------------------- sub-agents

// codexChildCap bounds the lines of a sub-agent kept until its spawn call is
// known.
const codexChildCap = 400

// codexNoteChildren maps the threads a spawn call (or a sub-agent's start)
// names to the tool that shows the sub-agent, and returns the lines of those
// threads that came before it.
func (m *Manager) codexNoteChildren(s *Session, it *pyjson.Object) []string {
	pairs := map[string]string{}
	switch strOr(it.Value("type")) {
	case "collabAgentToolCall":
		if toolName := strOr(it.Value("tool")); toolName == "spawnAgent" || toolName == "spawn_agent" {
			for _, thread := range stringsOfAny(it.Value("receiverThreadIds")) {
				pairs[thread] = "codex-" + strOr(it.Value("id"))
			}
		}
	case "subAgentActivity":
		if thread := strOr(it.Value("agentThreadId")); thread != "" {
			pairs[thread] = "codex-agent-" + thread // codexSubagentActivity's call, unless a spawn call named it
		}
	}
	if len(pairs) == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := codexStateLocked(s)
	if st == nil {
		return nil
	}
	children, ok := st.Value("children").(*pyjson.Object)
	if !ok {
		children = pyjson.NewObject()
		st.Set("children", children)
	}
	var out []string
	for thread, call := range pairs {
		if children.Has(thread) {
			continue
		}
		children.Set(thread, call)
		for _, line := range s.codexChildBuf[thread] {
			out = append(out, codexWithParent(line, call))
		}
		delete(s.codexChildBuf, thread)
	}
	m.saveLocked(s)
	return out
}

// codexChildLines are the log lines of one item of a sub-agent's thread,
// marked with the tool that shows the sub-agent (parent_tool_use_id, as
// Claude Code marks its sub-agents' lines), so its tab shows them and the
// main transcript does not.
func (m *Manager) codexChildLines(s *Session, thread string, it *pyjson.Object, completed bool) []string {
	line := codexItemLine(it, completed)
	if line == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := codexStateLocked(s)
	if st == nil {
		return nil
	}
	if call := strOr(objOr(st.Value("children")).Value(thread)); call != "" {
		return []string{codexWithParent(line, call)}
	}
	if s.codexChildBuf == nil {
		s.codexChildBuf = map[string][]string{}
	}
	if len(s.codexChildBuf[thread]) < codexChildCap {
		s.codexChildBuf[thread] = append(s.codexChildBuf[thread], line)
	}
	return nil
}

func codexWithParent(line, call string) string {
	obj, ok := jsonLineObject(line)
	if !ok {
		return line
	}
	return string(pyjson.Dumps(obj.Set("parent_tool_use_id", call)))
}
