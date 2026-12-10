// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Long-lived DeepSeek Harness (DSH) stream sessions (T-0493).
//
// Standard `dsh headless -` runs one process per turn. By loading a minimal
// embedded Cordis overlay (`--patch <sessionDir>/dsh-stream/dsh_stream_patch.yml`)
// that disables `headless-runner` and mounts `ark-dsh-stream`
// (`dsh_stream_bridge.mjs`), ARK keeps one DSH process per session:
//
//   ARK -> DSH   {"type":"prompt","text":"..."}  (agent.followup)
//                {"type":"steer","text":"..."}   (agent.steer — next-step
//                                                 non-destructive mid-turn injection)
//                {"type":"cancel"}               (agent.cancel({ kind: 'user' }))
//                stdin EOF                       (flush session and exit 0)
//   DSH -> ARK   the exact same NDJSON event stream parsed by transcript_dsh.go
//                (session, status, thinking, text, tool_call, tool_result,
//                error, final), preserving native session_id and token usage.
//
// Opt out with ARK_DSH_STREAM=0. If a bridge process exits before emitting its
// opening `session` event (excluding missing-session resume errors), ARK turns
// stream mode off for this manager and transparently retries the turn with
// one-shot `dsh headless`.

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/sessionstart"
)

//go:embed dsh_stream_patch.yml
var dshStreamPatchYAML []byte

//go:embed dsh_stream_bridge.mjs
var dshStreamBridgeMJS []byte

// DSHStreamInitTimeout bounds how long ARK waits for a newly started DSH stream
// bridge to emit its opening `session` event before aborting and falling back
// to one-shot `dsh headless`.
var DSHStreamInitTimeout = envDuration("ARK_DSH_STREAM_INIT", 90*time.Second)

// dshStreamWanted reports whether a DSH headless invocation should use the
// long-lived stream bridge.
func (m *Manager) dshStreamWanted(argv []string) bool {
	mode := pytext.Lower(pytext.Strip(os.Getenv("ARK_DSH_STREAM")))
	switch mode {
	case "0", "off", "false", "no", "oneshot":
		return false
	}
	if m.dshStreamOff.Load() {
		return false
	}
	return dshHeadlessInsertAt(argv) >= 0
}

// materializeDSHStream writes the embedded Cordis patch and ESM bridge into
// `<sessionFolder>/dsh-stream/` with world-readable permissions (0755/0644)
// so wrapped Linux accounts (`linuxacct.Wrap`) can read them.
func materializeDSHStream(sessionFolder string) (string, error) {
	dir := filepath.Join(sessionFolder, "dsh-stream")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o755)
	patchPath := filepath.Join(dir, "dsh_stream_patch.yml")
	bridgePath := filepath.Join(dir, "dsh_stream_bridge.mjs")
	if err := os.WriteFile(bridgePath, dshStreamBridgeMJS, 0o644); err != nil {
		return "", err
	}
	_ = os.Chmod(bridgePath, 0o644)
	if err := os.WriteFile(patchPath, dshStreamPatchYAML, 0o644); err != nil {
		return "", err
	}
	_ = os.Chmod(patchPath, 0o644)
	return patchPath, nil
}

// dshStreamArgv injects `--patch <patchPath>` right after `headless` (and any
// existing launcher flags) before calling dshArgv for `--json`, permission,
// writable-dir, and `--session-id` flags.
func dshStreamArgv(argv []string, patchPath, access string, extraDirs []string, nativeID string) []string {
	at := dshHeadlessInsertAt(argv)
	if at < 0 {
		return argv
	}
	withPatch := insertAt(argv, at, "--patch", patchPath)
	return dshArgv(withPatch, access, extraDirs, nativeID)
}

// prepareDSHArgv prepares argv for a DSH spawn, enabling long-lived stream mode
// when supported and falling back cleanly to one-shot dshArgv otherwise.
func (m *Manager) prepareDSHArgv(s *Session, argv []string, resumeID, forkID, cwdDir, workspace string,
	folder *sessionstart.Folder) ([]string, bool) {
	m.mu.Lock()
	access := pyjson.Str(or(s.Meta.Value("access_mode"), "read_only"))
	s.dsh = dshTurn{}
	m.mu.Unlock()
	dirs := dshWritableDirs(cwdDir, workspace, folder)
	if forkID == "" && m.dshStreamWanted(argv) {
		if patchPath, err := materializeDSHStream(s.Folder); err == nil {
			return dshStreamArgv(argv, patchPath, access, dirs, resumeID), true
		}
	}
	return dshArgv(argv, access, dirs, resumeID), false
}

func isDSHStreamLocked(s *Session) bool {
	return pyjson.Truthy(s.Meta.Value("dsh_stream")) && isStream(s)
}

func (m *Manager) isDSHStream(s *Session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return isDSHStreamLocked(s)
}

func dshStreamReadyLocked(s *Session) bool {
	return s.dsh.streamReady || pyjson.Truthy(s.Meta.Value("dsh_stream_ready"))
}

func dshStreamFrame(kind, text string) string {
	if kind == "cancel" {
		return string(pyjson.Dumps(pyjson.NewObject("type", "cancel")))
	}
	return string(pyjson.Dumps(pyjson.NewObject("type", kind, "text", text)))
}

// dshStreamBegin configures fallback and initial prompt dispatch for a newly
// launched DSH stream process.
func (m *Manager) dshStreamBegin(s *Session, prompt string, pending []*pyjson.Object, resumeID, reminder string, retry func()) {
	payload := composeMessage(prompt, pending)
	m.mu.Lock()
	ready := dshStreamReadyLocked(s)
	if !ready {
		s.dsh.streamRetry = retry
	}
	s.dsh.rulesReminder = reminder
	s.dsh.promptsSent = 0
	s.dsh.rulesFrom = 1
	if resumeID != "" || pytext.Strip(payload) == "" {
		s.dsh.rulesFrom = 0
	}
	if pytext.Strip(payload) != "" {
		s.dsh.initialPrompt = payload
	}
	p := s.proc
	initial := ""
	if ready && s.dsh.initialPrompt != "" {
		initial = dshStreamWithReminderLocked(s, s.dsh.initialPrompt, false)
		s.dsh.initialPrompt = ""
	}
	if s.dsh.initialPrompt == "" && initial == "" {
		s.Meta.Set("turn_state", "waiting")
		m.saveLocked(s)
	}
	m.mu.Unlock()

	if initial != "" {
		go m.dshStreamWriteInitial(s, p, initial)
	}
	if !ready {
		go m.dshStreamWatchInit(s, p)
	}
}

func (m *Manager) dshStreamWriteInitial(s *Session, p *process, payload string) {
	if p == nil || !p.running() {
		return
	}
	_ = m.writeInput(s, dshStreamFrame("prompt", payload), false, nil)
}

func (m *Manager) dshStreamWatchInit(s *Session, p *process) {
	deadline := time.Now().Add(DSHStreamInitTimeout)
	for time.Now().Before(deadline) {
		if p == nil || !p.running() {
			return
		}
		m.mu.Lock()
		done := !isDSHStreamLocked(s) || dshStreamReadyLocked(s) || s.proc != p
		m.mu.Unlock()
		if done {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if p == nil || !p.running() {
		return
	}
	p.closeStdin()
	go func() {
		end := time.Now().Add(3 * time.Second)
		for p.running() && time.Now().Before(end) {
			time.Sleep(50 * time.Millisecond)
		}
		m.terminate(p)
	}()
}

// dshStreamFallback is called by finish: if the stream bridge exited before
// emitting its opening `session` event (and not because of a missing resume
// session id), turn DSH stream mode off for this manager and retry once with
// one-shot `dsh headless`.
func (m *Manager) dshStreamFallback(s *Session) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !isDSHStreamLocked(s) || dshStreamReadyLocked(s) || s.dsh.resumeFailed || s.stopRequested ||
		s.dsh.streamRetry == nil || m.detaching.Load() || !activeStatuses[strOr(s.Meta.Value("status"))] {
		return nil
	}
	retry := s.dsh.streamRetry
	s.dsh.streamRetry = nil
	s.dsh.initialPrompt = ""
	m.dshStreamOff.Store(true)
	s.Meta.Delete("dsh_stream")
	s.Meta.Delete("dsh_stream_ready")
	s.Meta.Delete("stream_input")
	s.Meta.Delete("turn_state")
	s.Meta.Set("followup", false).Set("status", "starting").Set("pid", nil)
	s.proc = nil
	m.saveLocked(s)
	return retry
}

// dshStreamWithReminder prepends the compact rules reminder on subsequent turns
// within the same long-lived DSH process (caller holds m.mu).
func dshStreamWithReminderLocked(s *Session, text string, steering bool) string {
	if steering {
		return text
	}
	n := s.dsh.promptsSent
	s.dsh.promptsSent = n + 1
	if s.dsh.rulesReminder == "" || n < s.dsh.rulesFrom || pytext.Strip(text) == "" {
		return text
	}
	if v := s.Meta.Value("rules_reminder"); v != nil && !pyjson.Truthy(v) {
		return text
	}
	return s.dsh.rulesReminder + "\n\n---\n\n" + text
}

// dshStreamSend delivers a message to a live DSH stream session: starts a new
// turn via `{"type":"prompt"}` when waiting, or injects a non-destructive
// mid-turn `{"type":"steer"}` while a turn runs. Returns "stdin", "steer", or
// "queued".
func (m *Manager) dshStreamSend(s *Session, text string, entries []*pyjson.Object, display string, item *pyjson.Object) (string, error) {
	m.autoTitle(s, text)
	payload := composeMessage(text, entries)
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
	if !isDSHStreamLocked(s) {
		m.mu.Unlock()
		return "", serr("not a DSH stream session", 409, "")
	}
	state := pyjson.Str(or(s.Meta.Value("turn_state"), "running"))
	ready := dshStreamReadyLocked(s)
	if !ready || state == "interrupting" {
		m.mu.Unlock()
		return queue("")
	}
	steering := state != "waiting"
	wireText := dshStreamWithReminderLocked(s, payload, steering)
	kind := "prompt"
	if steering {
		kind = "steer"
	} else {
		s.dsh.outcome, s.dsh.reason = "", ""
		s.Meta.Set("turn_state", "running")
		clearBackgroundPendingLocked(s)
		m.saveLocked(s)
	}
	m.mu.Unlock()

	if !steering {
		m.markTurnStart(s)
	}
	if err := m.writeInput(s, dshStreamFrame(kind, wireText), false, nil); err != nil {
		if !steering {
			m.mu.Lock()
			s.Meta.Set("turn_state", "waiting")
			m.saveLocked(s)
			m.mu.Unlock()
			return "", err
		}
		return queue("DSH stream could not steer into the running turn (" + err.Error() + "); it starts the next turn.")
	}
	if strings.TrimSpace(display) != "" {
		m.appendEvent(s, "stdout", "› "+strings.TrimRight(display, "\r\n"), "input")
	}
	m.recordMedia(s, entries)
	if item != nil {
		channel := "stdin"
		if steering {
			channel = "steer"
		}
		m.mu.Lock()
		item.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", channel).Set("error", "")
		m.saveLocked(s)
		m.mu.Unlock()
	}
	m.notify(s, EventSessionUpdated)
	if steering {
		return "steer", nil
	}
	return "stdin", nil
}

// dshStreamStop cancels the running turn via `{"type":"cancel"}` while keeping
// the DSH stream process alive. Returns false when waiting (caller closes stdin).
func (m *Manager) dshStreamStop(s *Session, p *process) bool {
	m.mu.Lock()
	if !isDSHStreamLocked(s) || !dshStreamReadyLocked(s) || pyjson.Str(or(s.Meta.Value("turn_state"), "running")) != "running" {
		m.mu.Unlock()
		return false
	}
	s.Meta.Set("turn_state", "interrupting")
	m.saveLocked(s)
	m.mu.Unlock()
	if err := m.writeInput(s, dshStreamFrame("cancel", ""), false, nil); err != nil {
		m.mu.Lock()
		s.Meta.Set("turn_state", "running")
		m.saveLocked(s)
		m.mu.Unlock()
		return false
	}
	go m.killIfStuck(s, p, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return s.Meta.Value("turn_state") == "interrupting"
	})
	return true
}

// observeDSHStreamSession marks the bridge ready when the opening `session`
// event arrives and dispatches any buffered initial prompt.
func (m *Manager) observeDSHStreamSession(s *Session) {
	m.mu.Lock()
	if !isDSHStreamLocked(s) {
		m.mu.Unlock()
		return
	}
	s.dsh.streamReady = true
	s.dsh.streamRetry = nil
	s.Meta.Set("dsh_stream_ready", true)
	initial := s.dsh.initialPrompt
	s.dsh.initialPrompt = ""
	p := s.proc
	if initial != "" {
		initial = dshStreamWithReminderLocked(s, initial, false)
		s.Meta.Set("turn_state", "running")
	} else if strOr(s.Meta.Value("turn_state")) != "running" {
		s.Meta.Set("turn_state", "waiting")
	}
	m.saveLocked(s)
	m.mu.Unlock()
	if initial != "" {
		go m.dshStreamWriteInitial(s, p, initial)
	}
}

// observeDSHStreamFinal transitions a live DSH stream session to `waiting` on a
// `final` event, updates `turn_end`, and drains the next queued message if any.
func (m *Manager) observeDSHStreamFinal(s *Session, obj *pyjson.Object, outcome, reason string) {
	m.mu.Lock()
	if !isDSHStreamLocked(s) {
		m.mu.Unlock()
		return
	}
	interrupted := s.Meta.Value("turn_state") == "interrupting"
	s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
	var next *pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("status") == "queued" {
			next = e
			break
		}
	}
	var nextText string
	var nextMedia []any
	if next != nil {
		next.Set("status", "delivered").Set("delivered_at", NowISO()).Set("channel", "stdin").Set("error", "")
		nextText, nextMedia = strOr(next.Value("text")), steerContextLocked(next)
	} else if interrupted {
		s.Meta.Delete("turn_end")
	} else if outcome == "done" {
		setTurnEndDoneLocked(s, strOr(obj.Value("text")))
	} else {
		setTurnEndLocked(s, outcome, reason)
	}
	m.saveLocked(s)
	m.mu.Unlock()
	m.guardAfterTurn(s)
	if next == nil {
		m.afterQuotaTurn(s)
	}
	if next != nil {
		entries := m.steerEntries(s, nextMedia)
		display := nextText + contextMarker(entries)
		if _, err := m.dshStreamSend(s, nextText, entries, display, next); err != nil {
			m.mu.Lock()
			next.Set("status", "failed").Set("error", err.Error())
			m.saveLocked(s)
			m.mu.Unlock()
		}
	}
	m.notify(s, EventTurnEnded)
}
