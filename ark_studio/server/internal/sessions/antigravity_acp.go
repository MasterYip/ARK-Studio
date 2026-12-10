// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity CLI sessions through `agy acp --stdio` (T-0223, 2026-12-02,
// verified against agy 1.5.21 in X-0012).
//
// `agy -p` runs one process per turn and `--input-format stream-json` queues
// a second message only after the first turn finishes.  `agy acp --stdio` is
// a long-lived JSON-RPC 2.0 server over stdin/stdout that supports:
//
//   - true non-destructive mid-turn steering: sending a second `session/prompt`
//     while a turn runs resolves the previous prompt in ~5ms without killing
//     running tools, and the model immediately incorporates the steer message;
//   - fast non-destructive cancellation: `session/cancel` stops the running
//     turn in ~6ms while keeping the ACP process and full conversation context;
//   - dynamic model and mode switching (`session/set_model`, `session/set_mode`);
//   - 100% bidirectional session continuity with `agy -p --conversation <id>`.
//
// Notifications (`session/update`) and prompt results are translated into the
// same `agy --output-format stream-json` lines that transcript_antigravity.go,
// antigravity_subagents.go, and antigravity_tasks.go already parse, so
// transcripts, token accounting, sub-agent tabs, and background task tracking
// stay unified across both ACP and print modes.
//
// `agy acp` does not accept `--settings`, so API-key accounts (which require
// `--settings '{"modelProvider":"gemini"}'`) and custom commands with `--mode`
// or `--settings` stay on `agy -p`.  ARK_ANTIGRAVITY_ACP=0 turns ACP off, =1
// forces it; if an ACP server fails before opening its session, ARK falls back
// to `agy -p` for the turn and disables ACP for this manager.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const antigravityACPProtocol = "antigravity-acp"

var (
	// antigravityACPSince is the first agy version verified with ACP steering.
	antigravityACPSince = [3]int{1, 5, 20}
	// AntigravityACPInitTimeout: no session after this long falls back to agy -p.
	AntigravityACPInitTimeout = envDuration("ARK_ANTIGRAVITY_ACP_INIT", 90*time.Second)

	agyVersionMu    sync.Mutex
	agyVersionCache = map[string][3]int{}
	reAgyVersion    = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)
)

// AntigravityVersion reports the version of an agy binary (cached); a zero
// version means unknown (such as a test double).  Variable so tests can swap it.
var AntigravityVersion = func(bin string) [3]int {
	if bin == "" {
		return [3]int{}
	}
	agyVersionMu.Lock()
	if v, ok := agyVersionCache[bin]; ok {
		agyVersionMu.Unlock()
		return v
	}
	agyVersionMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").CombinedOutput()
	var v [3]int
	if err == nil {
		v = parseAgyVersion(string(out))
	}
	agyVersionMu.Lock()
	agyVersionCache[bin] = v
	agyVersionMu.Unlock()
	return v
}

func parseAgyVersion(s string) [3]int {
	m := reAgyVersion.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	return [3]int{a, b, c}
}

// antigravityACPWanted reports whether an Antigravity command runs via ACP.
func (m *Manager) antigravityACPWanted(argv []string, acct agyAccount) bool {
	mode := pytext.Lower(pytext.Strip(os.Getenv("ARK_ANTIGRAVITY_ACP")))
	switch mode {
	case "0", "off", "false", "no", "print":
		return false
	}
	// agy acp does not accept --settings; API-key accounts or custom commands
	// that pick their own --mode/--settings stay on headless `agy -p`.
	if m.antigravityACPOff.Load() || len(argv) < 2 || !antigravityHeadless(argv) ||
		len(acct.settings) > 0 || hasFlag(argv, "--mode", "--settings") {
		return false
	}
	if mode == "1" || mode == "on" || mode == "true" || mode == "yes" {
		return true
	}
	return versionAtLeast(AntigravityVersion(argv[0]), antigravityACPSince)
}

// antigravityACPArgv builds `agy acp --stdio ...` from a headless agy command.
func antigravityACPArgv(argv []string, access string, acct agyAccount) []string {
	out := []string{argv[0], "acp", "--stdio"}
	if acct.geminiDir != "" {
		out = append(out, "--gemini_dir="+acct.geminiDir)
	}
	if access == "full_access" || hasFlag(argv, "--dangerously-skip-permissions") {
		out = append(out, "--dangerously-skip-permissions")
	}
	return out
}

func agyACPStateLocked(s *Session) *pyjson.Object {
	st, _ := s.Meta.Value("antigravity_acp").(*pyjson.Object)
	return st
}

func isAntigravityACPLocked(s *Session) bool {
	return agyACPStateLocked(s) != nil && isStream(s)
}

func (m *Manager) isAntigravityACP(s *Session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return isAntigravityACPLocked(s)
}

func agyACPPendingLocked(st *pyjson.Object) *pyjson.Object {
	p, ok := st.Value("pending").(*pyjson.Object)
	if !ok {
		p = pyjson.NewObject()
		st.Set("pending", p)
	}
	return p
}

func agyACPSupersededLocked(st *pyjson.Object) *pyjson.Object {
	p, ok := st.Value("superseded").(*pyjson.Object)
	if !ok {
		p = pyjson.NewObject()
		st.Set("superseded", p)
	}
	return p
}

func agyACPToolStepsLocked(st *pyjson.Object) *pyjson.Object {
	p, ok := st.Value("tool_steps").(*pyjson.Object)
	if !ok {
		p = pyjson.NewObject()
		st.Set("tool_steps", p)
	}
	return p
}

func agyACPToolMetaLocked(st *pyjson.Object, key string) *pyjson.Object {
	p, ok := st.Value(key).(*pyjson.Object)
	if !ok {
		p = pyjson.NewObject()
		st.Set(key, p)
	}
	return p
}

// agyACPRPC sends one JSON-RPC 2.0 request to the ACP server.
func (m *Manager) agyACPRPC(s *Session, method string, params any, note *pyjson.Object) (int64, chan *pyjson.Object, error) {
	m.mu.Lock()
	st := agyACPStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return 0, nil, serr("not an Antigravity ACP session", 409, "")
	}
	id := intOr(st.Value("next_id"), 1)
	st.Set("next_id", id+1)
	if note == nil {
		note = pyjson.NewObject()
	}
	note.Set("method", method)
	agyACPPendingLocked(st).Set(strconv.FormatInt(id, 10), note)
	ch := make(chan *pyjson.Object, 1)
	if s.agyACPWait == nil {
		s.agyACPWait = map[int64]chan *pyjson.Object{}
	}
	s.agyACPWait[id] = ch
	m.saveLocked(s)
	m.mu.Unlock()
	frame := pyjson.NewObject("jsonrpc", "2.0", "id", id, "method", method, "params", params)
	if err := m.writeInput(s, string(pyjson.Dumps(frame)), false, nil); err != nil {
		m.mu.Lock()
		agyACPPendingLocked(st).Delete(strconv.FormatInt(id, 10))
		delete(s.agyACPWait, id)
		m.mu.Unlock()
		return 0, nil, err
	}
	return id, ch, nil
}

func (m *Manager) agyACPSendFrame(s *Session, frame *pyjson.Object) error {
	if !frame.Has("jsonrpc") {
		frame.Set("jsonrpc", "2.0")
	}
	return m.writeInput(s, string(pyjson.Dumps(frame)), false, nil)
}

// agyACPPromptBlocks builds the ACP `prompt` content block array from text and
// local images (using ACP's base64 image block when promptCapabilities.image is set).
func (m *Manager) agyACPPromptBlocks(s *Session, text string, images []string) []any {
	out := []any{}
	if pytext.Strip(text) != "" {
		out = append(out, pyjson.NewObject("type", "text", "text", text))
	}
	for _, p := range images {
		mime := imageTypes[strings.ToLower(filepath.Ext(p))]
		if mime == "" {
			continue
		}
		blob, err := os.ReadFile(p)
		if err != nil || len(blob) == 0 || len(blob) > maxImageBlockBytes {
			continue
		}
		out = append(out, pyjson.NewObject("type", "image", "mimeType", mime,
			"data", base64.StdEncoding.EncodeToString(blob)))
	}
	if len(out) == 0 {
		out = append(out, pyjson.NewObject("type", "text", "text", "Use the attached context."))
	}
	return out
}

// antigravityACPBegin starts the ACP handshake for a newly launched process.
// reminder is the rules reminder (preamble.go) every prompt after this
// process's first one carries: the session block went into the first message
// of a new conversation only, and a compaction can drop it.
func (m *Manager) antigravityACPBegin(s *Session, text string, entries []*pyjson.Object, resumeID, cwdDir string,
	addDirs []string, model, effort, access, reminder string, retry func()) {
	cappedDirs := addDirs
	if len(cappedDirs) > antigravityMaxAddDirs {
		cappedDirs = cappedDirs[:antigravityMaxAddDirs]
	}
	// A fresh conversation's first prompt is text and already carries the
	// block; a resumed one, or one that starts without a message, does not.
	var from int64 = 1
	if resumeID != "" || pytext.Strip(text) == "" {
		from = 0
	}
	st := pyjson.NewObject(
		"phase", "init",
		"next_id", int64(1),
		"pending", pyjson.NewObject(),
		"superseded", pyjson.NewObject(),
		"session_id", "",
		"resume", resumeID,
		"cwd", cwdDir,
		"add_dirs", strList(cappedDirs),
		"model", model,
		"effort", effort,
		"access", access,
		"step_seq", int64(0),
		"text_step", int64(0),
		"active_prompt_id", int64(0),
		"rules_reminder_from", from,
		"prompts_sent", int64(0),
		"tool_steps", pyjson.NewObject(),
		"tool_names", pyjson.NewObject(),
		"tool_args", pyjson.NewObject(),
		"subagent_seen", pyjson.NewObject(),
	)
	images := m.codexImagePaths(s, entries)
	payload := composeMessage(text, entries)
	if pytext.Strip(payload) != "" || len(images) > 0 {
		st.Set("input", pyjson.NewObject("text", payload, "images", strList(images)))
	}
	m.mu.Lock()
	s.Meta.Set("antigravity_acp", st)
	s.agyACPRetry = retry
	s.agyRulesReminder = reminder
	m.saveLocked(s)
	p := s.proc
	m.mu.Unlock()
	params := pyjson.NewObject(
		"protocolVersion", int64(1),
		"clientCapabilities", pyjson.NewObject(),
		"clientInfo", pyjson.NewObject("name", "ark_studio", "version", "1.0.0"),
	)
	if _, _, err := m.agyACPRPC(s, "initialize", params, nil); err != nil {
		m.antigravityACPAbort(s, p)
		return
	}
	go func() {
		deadline := time.Now().Add(AntigravityACPInitTimeout)
		for time.Now().Before(deadline) {
			if p == nil || !p.running() {
				return
			}
			m.mu.Lock()
			st := agyACPStateLocked(s)
			ready := st == nil || st.Value("phase") == "ready" || s.proc != p
			m.mu.Unlock()
			if ready {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		m.antigravityACPAbort(s, p)
	}()
}

// antigravityACPAbort closes an ACP process that failed to initialize.
func (m *Manager) antigravityACPAbort(s *Session, p *process) {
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

// antigravityACPFallback is called by finish: if an ACP server died before
// opening its session, turn ACP off on this manager and retry once with agy -p.
func (m *Manager) antigravityACPFallback(s *Session) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := agyACPStateLocked(s)
	if st == nil || st.Value("phase") == "ready" || s.stopRequested || s.agyACPRetry == nil || m.detaching.Load() ||
		!activeStatuses[strOr(s.Meta.Value("status"))] {
		return nil
	}
	retry := s.agyACPRetry
	s.agyACPRetry = nil
	m.antigravityACPOff.Store(true)
	s.Meta.Delete("antigravity_acp")
	s.Meta.Delete("stream_input")
	s.Meta.Delete("turn_state")
	s.Meta.Set("status", "starting").Set("pid", nil)
	s.proc = nil
	m.saveLocked(s)
	return retry
}

// ---------------------------------------------------------------- input & steering

// agyACPStartPrompt sends `session/prompt`.  When steering is true, the
// previous active prompt ID is marked superseded so its ~5ms `end_turn` answer
// does not close the turn prematurely.
func (m *Manager) agyACPStartPrompt(s *Session, text string, images []string, display string, record, steering bool) (int64, error) {
	m.mu.Lock()
	st := agyACPStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return 0, serr("not an Antigravity ACP session", 409, "")
	}
	sid := strOr(st.Value("session_id"))
	if sid == "" {
		m.mu.Unlock()
		return 0, serr("Antigravity ACP session is not ready", 409, "")
	}
	// Every prompt after the one that carried the session block repeats the
	// rules (rulesReminder, preamble.go): Antigravity keeps no copy of them,
	// and a compaction can drop them from its history.
	if reminder := s.agyRulesReminder; reminder != "" {
		on := true
		if v := s.Meta.Value("rules_reminder"); v != nil {
			on = pyjson.Truthy(v)
		}
		n := intOr(st.Value("prompts_sent"), 0)
		if on && n >= intOr(st.Value("rules_reminder_from"), 0) && pytext.Strip(text) != "" {
			text = reminder + "\n\n---\n\n" + text
		}
		st.Set("prompts_sent", int64(n+1))
	}
	prevPromptID := intOr(st.Value("active_prompt_id"), 0)
	if steering && prevPromptID > 0 {
		agyACPSupersededLocked(st).Set(strconv.FormatInt(prevPromptID, 10), true)
	}
	st.Set("text_step", int64(0))
	if !steering {
		st.Set("last_text", "")
	}
	s.Meta.Set("turn_state", "running")
	clearBackgroundPendingLocked(s)
	m.saveLocked(s)
	m.mu.Unlock()

	if !steering {
		m.markTurnStart(s)
	}
	params := pyjson.NewObject("sessionId", sid, "prompt", m.agyACPPromptBlocks(s, text, images))
	note := pyjson.NewObject("steering", steering)
	id, _, err := m.agyACPRPC(s, "session/prompt", params, note)
	if err != nil {
		m.mu.Lock()
		if !steering {
			s.Meta.Set("turn_state", "waiting")
		} else if prevPromptID > 0 {
			agyACPSupersededLocked(st).Delete(strconv.FormatInt(prevPromptID, 10))
		}
		m.saveLocked(s)
		m.mu.Unlock()
		return 0, err
	}
	m.mu.Lock()
	st.Set("active_prompt_id", id)
	m.saveLocked(s)
	m.mu.Unlock()
	if record && strings.TrimSpace(display) != "" {
		m.appendEvent(s, "stdout", "› "+strings.TrimRight(display, "\r\n"), "input")
	}
	return id, nil
}

// antigravityACPSend delivers a message to a live ACP session: starts a turn
// when waiting, or injects a non-destructive mid-turn `session/prompt` steer
// while a turn is running.  Returns "stdin", "steer", or "queued".
func (m *Manager) antigravityACPSend(s *Session, text string, entries []*pyjson.Object, display string, item *pyjson.Object) (string, error) {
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
	st := agyACPStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return "", serr("not an Antigravity ACP session", 409, "")
	}
	state := strOr(s.Meta.Value("turn_state"))
	ready := st.Value("phase") == "ready"
	m.mu.Unlock()
	if !ready || state == "interrupting" {
		return queue("")
	}
	steering := state != "waiting"
	if _, err := m.agyACPStartPrompt(s, payload, images, display, true, steering); err != nil {
		if steering {
			return queue("Antigravity ACP could not steer into the running turn (" + err.Error() + "); it starts the next turn.")
		}
		return "", err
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

// antigravityACPStop cancels the running turn via `session/cancel` (~6ms)
// while keeping the ACP server alive.  Returns false when waiting (caller ends
// the process).
func (m *Manager) antigravityACPStop(s *Session, p *process) bool {
	m.mu.Lock()
	st := agyACPStateLocked(s)
	if st == nil || pyjson.Str(or(s.Meta.Value("turn_state"), "running")) != "running" || st.Value("phase") != "ready" {
		m.mu.Unlock()
		return false
	}
	sid := strOr(st.Value("session_id"))
	if sid == "" {
		m.mu.Unlock()
		return false
	}
	s.Meta.Set("turn_state", "interrupting")
	m.saveLocked(s)
	m.mu.Unlock()
	frame := pyjson.NewObject("jsonrpc", "2.0", "method", "session/cancel",
		"params", pyjson.NewObject("sessionId", sid))
	if err := m.agyACPSendFrame(s, frame); err != nil {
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

// antigravityACPDrain starts the next queued message when waiting.
func (m *Manager) antigravityACPDrain(s *Session) {
	m.mu.Lock()
	st := agyACPStateLocked(s)
	if st == nil || st.Value("phase") != "ready" || s.Meta.Value("turn_state") != "waiting" || !queuedNextLocked(s) {
		m.mu.Unlock()
		return
	}
	var next *pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("status") == "queued" {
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
	if _, err := m.agyACPStartPrompt(s, composeMessage(text, entries), m.codexImagePaths(s, entries), text+contextMarker(entries), true, false); err != nil {
		m.mu.Lock()
		next.Set("status", "failed").Set("error", err.Error())
		m.saveLocked(s)
		m.mu.Unlock()
	} else {
		m.recordMedia(s, entries)
	}
	m.notify(s, EventTurnEnded)
}

// ---------------------------------------------------------------- output

func agyEventLine(kv ...any) string {
	return string(pyjson.Dumps(pyjson.NewObject(kv...)))
}

// antigravityACPLine translates one ACP stdout JSON-RPC line into synthetic
// `agy --output-format stream-json` lines and an optional post-append callback.
func (m *Manager) antigravityACPLine(s *Session, text string) (lines []string, after func()) {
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
		return m.agyACPResponse(s, obj)
	case method != "" && hasID:
		m.agyACPRequest(s, method, obj.Value("id"), objOr(obj.Value("params")))
		return nil, nil
	case method == "session/update":
		return m.agyACPUpdate(s, objOr(obj.Value("params"))), nil
	}
	return nil, nil
}

func (m *Manager) agyACPOpenSession(s *Session, resume bool) {
	m.mu.Lock()
	st := agyACPStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return
	}
	cwd := strOr(st.Value("cwd"))
	resumeID := strOr(st.Value("resume"))
	addDirs := stringsOfAny(st.Value("add_dirs"))
	m.mu.Unlock()
	params := pyjson.NewObject("cwd", cwd, "mcpServers", m.acpMCPServers(s))
	if len(addDirs) > 0 {
		params.Set("additionalDirectories", strList(addDirs))
	}
	method := "session/new"
	if resume && resumeID != "" {
		method = "session/resume"
		params.Set("sessionId", resumeID)
	}
	if _, _, err := m.agyACPRPC(s, method, params, pyjson.NewObject("resume_id", resumeID)); err != nil {
		m.antigravityACPAbort(s, m.procOf(s))
	}
}

// agyACPResolveModel resolves a requested model + effort against the ACP
// session's availableModels (e.g., model="gemini-4-carbon", effort="low" ->
// "gemini-4-carbon-low" when present).
func agyACPResolveModel(result *pyjson.Object, model, effort string) (modelID, thoughtLevel string) {
	model = pytext.Strip(model)
	effort = pytext.Strip(effort)
	if model == "" {
		return "", effort
	}
	avail := map[string]bool{}
	if modelsObj, ok := result.Value("models").(*pyjson.Object); ok {
		for _, item := range objects(modelsObj.Value("availableModels")) {
			if id := strOr(item.Value("modelId")); id != "" {
				avail[id] = true
			}
		}
	}
	if effort != "" && !antigravityEffortSuffixRe.MatchString(model) {
		cand := model + "-" + effort
		if avail[cand] {
			return cand, ""
		}
	}
	return model, effort
}

func agyACPUsage(u *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	if u == nil {
		return out
	}
	for _, kv := range [][2]string{
		{"inputTokens", "input_tokens"},
		{"outputTokens", "output_tokens"},
		{"cachedReadTokens", "cache_read_tokens"},
		{"thoughtTokens", "thinking_tokens"},
		{"totalTokens", "total_tokens"},
	} {
		if n, ok := pyIntValue(u.Value(kv[0])); ok && n >= 0 {
			out.Set(kv[1], n)
		}
	}
	return out
}

func (m *Manager) agyACPResponse(s *Session, obj *pyjson.Object) ([]string, func()) {
	id, _ := pyIntValue(obj.Value("id"))
	key := strconv.FormatInt(id, 10)
	m.mu.Lock()
	st := agyACPStateLocked(s)
	var note *pyjson.Object
	if st != nil {
		p := agyACPPendingLocked(st)
		note, _ = p.Value(key).(*pyjson.Object)
		p.Delete(key)
	}
	ch := s.agyACPWait[id]
	delete(s.agyACPWait, id)
	m.mu.Unlock()
	if ch != nil {
		defer func() { ch <- obj }()
	}
	if note == nil {
		return nil, nil
	}
	failure := rpcErrorText(obj)
	result := objOr(obj.Value("result"))
	method := strOr(note.Value("method"))
	switch method {
	case "initialize":
		if failure != "" {
			m.antigravityACPAbort(s, m.procOf(s))
			return nil, nil
		}
		m.agyACPOpenSession(s, true)
	case "session/new", "session/resume":
		if failure != "" {
			if method == "session/resume" {
				m.agyACPOpenSession(s, false)
				return nil, nil
			}
			m.antigravityACPAbort(s, m.procOf(s))
			return nil, nil
		}
		sid := strOr(result.Value("sessionId"))
		if sid == "" {
			sid = strOr(note.Value("resume_id"))
		}
		if sid == "" {
			m.antigravityACPAbort(s, m.procOf(s))
			return nil, nil
		}
		m.mu.Lock()
		st.Set("session_id", sid).Set("phase", "ready")
		st.Delete("resume")
		cwd := strOr(st.Value("cwd"))
		model := strOr(st.Value("model"))
		effort := strOr(st.Value("effort"))
		access := strOr(st.Value("access"))
		input, _ := st.Delete("input").(*pyjson.Object)
		s.agyACPRetry = nil
		if nativeIDRe.MatchString(sid) {
			s.Meta.Set("native_session_id", sid)
		}
		if input == nil {
			s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
		}
		m.saveLocked(s)
		m.mu.Unlock()

		resolvedModel, thoughtLevel := agyACPResolveModel(result, model, effort)
		initLine := agyEventLine("event", "init", "conversation_id", sid,
			"init", pyjson.NewObject("cwd", cwd, "model", or(resolvedModel, model), "permission_mode", access))
		return []string{initLine}, func() {
			if access == "plan" {
				_, _, _ = m.agyACPRPC(s, "session/set_mode",
					pyjson.NewObject("sessionId", sid, "modeId", "plan"), nil)
			}
			if resolvedModel != "" {
				_, _, _ = m.agyACPRPC(s, "session/set_model",
					pyjson.NewObject("sessionId", sid, "modelId", resolvedModel), nil)
			}
			if thoughtLevel != "" {
				_, _, _ = m.agyACPRPC(s, "session/set_config_option",
					pyjson.NewObject("sessionId", sid, "configId", "thought_level", "value", thoughtLevel), nil)
			}
			if input != nil {
				text, images := strOr(input.Value("text")), stringsOfAny(input.Value("images"))
				if _, err := m.agyACPStartPrompt(s, text, images, "", false, false); err != nil {
					m.mu.Lock()
					s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
					setTurnEndLocked(s, "error", err.Error())
					m.saveLocked(s)
					m.mu.Unlock()
					m.notify(s, EventTurnEnded)
				}
				return
			}
			m.antigravityACPDrain(s)
			m.notify(s, EventTurnEnded)
		}
	case "session/prompt":
		m.mu.Lock()
		if st == nil {
			m.mu.Unlock()
			return nil, nil
		}
		superseded := agyACPSupersededLocked(st)
		wasSuperseded := pyjson.Truthy(superseded.Delete(key))
		activeID := intOr(st.Value("active_prompt_id"), 0)
		if wasSuperseded || (activeID > 0 && activeID != id) {
			// A mid-turn steer replaced this prompt (~5ms end_turn); keep the
			// turn running for the newer active_prompt_id.
			m.saveLocked(s)
			m.mu.Unlock()
			return nil, nil
		}
		sid := strOr(st.Value("session_id"))
		lastText := strOr(st.Value("last_text"))
		st.Set("active_prompt_id", int64(0)).Set("text_step", int64(0)).Set("last_text", "")
		st.Delete("tool_steps")
		st.Delete("tool_names")
		st.Delete("tool_args")
		st.Delete("tool_started")
		st.Delete("subagent_seen")
		stopReason := pytext.Lower(strOr(result.Value("stopReason")))
		interrupted := s.Meta.Value("turn_state") == "interrupting" || stopReason == "cancelled" || stopReason == "canceled"
		failed := failure != ""
		s.Meta.Set("turn_state", "waiting").Set("last_activity_at", NowISO())
		drain := !failed && !interrupted && queuedNextLocked(s)
		errMsg := ""
		status := "SUCCESS"
		switch {
		case failed:
			status = "ERROR"
			errMsg = antigravityErrorText(failure)
			setTurnEndLocked(s, "error", errMsg)
		case interrupted:
			status = "CANCELED"
			s.Meta.Delete("turn_end")
		case drain:
		default:
			setTurnEndDoneLocked(s, lastText)
		}
		m.saveLocked(s)
		m.mu.Unlock()

		resObj := pyjson.NewObject("conversation_id", sid, "status", status, "num_turns", int64(1))
		if errMsg != "" {
			resObj.Set("error", errMsg)
		}
		if u, ok := result.Value("usage").(*pyjson.Object); ok {
			resObj.Set("usage", agyACPUsage(u))
		}
		resLine := agyEventLine("event", "result", "result", resObj)
		return []string{resLine}, func() {
			m.guardAfterTurn(s)
			m.antigravityAfterACPTurn(s)
			if failed {
				m.afterQuotaTurn(s)
			}
			if drain {
				m.antigravityACPDrain(s)
			}
			m.notify(s, EventTurnEnded)
		}
	}
	return nil, nil
}

// agyACPTextFromContent extracts plain text from an ACP tool_call_update
// `content` array or `rawOutput` object.
func agyACPTextFromContent(update *pyjson.Object) (text string, exitCode int) {
	exitCode = -1
	if raw, ok := update.Value("rawOutput").(*pyjson.Object); ok {
		if n, ok := pyIntValue(raw.Value("exit_code")); ok {
			exitCode = int(n)
		}
		if out := strOr(raw.Value("output")); out != "" {
			return out, exitCode
		}
	} else if s, ok := update.Value("rawOutput").(string); ok && s != "" {
		return s, exitCode
	}
	var parts []string
	for _, block := range objects(update.Value("content")) {
		if inner, ok := block.Value("content").(*pyjson.Object); ok {
			if t := strOr(inner.Value("text")); t != "" {
				parts = append(parts, t)
			}
		} else if t := strOr(block.Value("text")); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n"), exitCode
}

// agyACPSubagentInfo parses invoke_subagent's ACP tool result JSON into the
// same `subagent_info` structure that `agy -p` emits.
func agyACPSubagentInfo(args *pyjson.Object, rawOut any, outText string) *pyjson.Object {
	var parsed map[string]any
	if ro, ok := rawOut.(*pyjson.Object); ok && ro.Len() > 0 {
		_ = json.Unmarshal(pyjson.Dumps(ro), &parsed)
	}
	if parsed == nil || (parsed["conversationId"] == nil && parsed["conversation_id"] == nil) {
		trimmed := strings.TrimSpace(outText)
		for off := 0; off < len(trimmed); {
			i := strings.IndexByte(trimmed[off:], '{')
			if i < 0 {
				break
			}
			off += i
			var cand map[string]any
			if err := json.NewDecoder(strings.NewReader(trimmed[off:])).Decode(&cand); err == nil && cand != nil {
				if cand["conversationId"] != nil || cand["conversation_id"] != nil || cand["result"] != nil {
					parsed = cand
					break
				}
			}
			off++
		}
	}
	if parsed == nil {
		return nil
	}
	// Support both top-level {conversationId, logAbsoluteUri} and {result: {...}}.
	res := parsed
	if inner, ok := parsed["result"].(map[string]any); ok {
		res = inner
	}
	cid, _ := res["conversationId"].(string)
	if cid == "" {
		cid, _ = res["conversation_id"].(string)
	}
	logURI, _ := res["logAbsoluteUri"].(string)
	if logURI == "" {
		logURI, _ = res["log_uri"].(string)
	}
	if cid == "" && logURI == "" {
		return nil
	}
	sa := pyjson.NewObject(
		"type_name", firstString(args, "TypeName", "type_name", "subagent_type"),
		"role", firstString(args, "Role", "role", "description"),
		"initial_prompt", firstString(args, "Prompt", "prompt"),
		"conversation_id", cid,
		"log_uri", logURI,
	)
	if ws, ok := res["workspaceUris"].([]any); ok && len(ws) > 0 {
		sa.Set("workspace_uris", ws)
	}
	return pyjson.NewObject("subagents", []any{sa})
}

func (m *Manager) agyACPUpdate(s *Session, params *pyjson.Object) []string {
	upd := objOr(params.Value("update"))
	if upd.Len() == 0 {
		return nil
	}
	kind := strOr(upd.Value("sessionUpdate"))
	var liveUsed []string
	if kind == "tool_call" || kind == "tool_call_update" {
		liveUsed = agyLiveSubagentIDs(s)
	}
	m.mu.Lock()
	st := agyACPStateLocked(s)
	if st == nil {
		m.mu.Unlock()
		return nil
	}
	sid := strOr(params.Value("sessionId"))
	if sid == "" {
		sid = strOr(st.Value("session_id"))
	}
	nextStep := func() int64 {
		n := intOr(st.Value("step_seq"), 0) + 1
		st.Set("step_seq", n)
		return n
	}
	switch kind {
	case "agent_message_chunk":
		content := objOr(upd.Value("content"))
		delta := strOr(content.Value("text"))
		if delta == "" {
			m.mu.Unlock()
			return nil
		}
		step := intOr(st.Value("text_step"), 0)
		if step == 0 {
			step = nextStep()
			st.Set("text_step", step)
		}
		st.Set("last_text", truncate(strOr(st.Value("last_text"))+delta, maxTextChars))
		m.mu.Unlock()
		return []string{agyEventLine("event", "step_update", "step_update", pyjson.NewObject(
			"conversation_id", sid, "step_index", step, "state", "ACTIVE",
			"step_type", "agent_response", "text_delta", delta,
		))}
	case "tool_call", "tool_call_update":
		callID := strOr(upd.Value("toolCallId"))
		if callID == "" {
			callID = "call-" + strconv.FormatInt(nextStep(), 10)
		}
		st.Set("text_step", int64(0))
		steps := agyACPToolStepsLocked(st)
		names := agyACPToolMetaLocked(st, "tool_names")
		argsMap := agyACPToolMetaLocked(st, "tool_args")
		startedMap := agyACPToolMetaLocked(st, "tool_started")
		step, ok := pyIntValue(steps.Value(callID))
		if !ok || step <= 0 {
			step = nextStep()
			steps.Set(callID, step)
		}
		if strOr(startedMap.Value(callID)) == "" {
			startedMap.Set(callID, NowISO())
		}
		name := strOr(upd.Value("name"))
		if name == "" {
			if title := strings.TrimSpace(strOr(upd.Value("title"))); strings.HasPrefix(title, "Run ") {
				cand := strings.TrimSpace(strings.TrimPrefix(title, "Run "))
				if cand != "" && !strings.ContainsAny(cand, " \t\r\n") {
					name = cand
				}
			}
		}
		if name != "" {
			names.Set(callID, name)
		} else {
			name = strOr(names.Value(callID))
		}
		var args *pyjson.Object
		if a, ok := upd.Value("args").(*pyjson.Object); ok && a.Len() > 0 {
			args = a
			argsMap.Set(callID, a)
		} else if a, ok := upd.Value("rawInput").(*pyjson.Object); ok && a.Len() > 0 {
			args = a
			argsMap.Set(callID, a)
		} else if prev, ok := argsMap.Value(callID).(*pyjson.Object); ok {
			args = prev
		} else {
			args = pyjson.NewObject()
		}
		statusRaw := pytext.Lower(strOr(upd.Value("status")))
		state := "ACTIVE"
		switch statusRaw {
		case "completed", "done", "success":
			state = "DONE"
		case "failed", "error", "cancelled", "canceled":
			state = "ERROR"
		}
		outText, exitCode := agyACPTextFromContent(upd)
		if state == "DONE" && exitCode > 0 {
			state = "ERROR"
		}
		toolInfo := pyjson.NewObject("name", name, "parameters", args)
		if outText != "" {
			toolInfo.Set("output", outText)
		}
		if state == "ERROR" && outText == "" {
			toolInfo.Set("error", pyjson.NewObject("type", "TOOL_ERROR", "message", "tool "+statusRaw))
		}
		su := pyjson.NewObject(
			"conversation_id", sid, "step_index", step, "state", state,
			"step_type", "tool", "tool_name", name, "tool_info", toolInfo,
		)
		if pytext.Lower(name) == "invoke_subagent" && state == "DONE" {
			usedObj := agyACPToolMetaLocked(st, "used_subagents")
			saInfo := agyACPSubagentInfo(args, upd.Value("rawOutput"), outText)
			if saInfo != nil {
				if list, ok := saInfo.Value("subagents").([]any); ok {
					for _, raw := range list {
						if sa, ok := raw.(*pyjson.Object); ok {
							if cid := strOr(sa.Value("conversation_id")); cid != "" {
								usedObj.Set(cid, true)
							}
						}
					}
				}
			} else if sid != "" {
				usedMap := map[string]bool{}
				for _, k := range usedObj.Keys() {
					if pyjson.Truthy(usedObj.Value(k)) {
						usedMap[k] = true
					}
				}
				for _, cid := range liveUsed {
					if cid != "" {
						usedMap[cid] = true
					}
				}
				var minCreatedAt time.Time
				if startedAt, ok := agyParseTime(strOr(startedMap.Value(callID))); ok {
					minCreatedAt = startedAt.Add(-agySubagentResolveSlack)
				} else {
					minCreatedAt = time.Now().UTC().Add(-agySubagentResolveSlack)
				}
				if entry, ok := agyResolveParentSubagentSince(sid, agyGeminiDir(), args, usedMap, minCreatedAt); ok {
					if entry.ConversationID != "" {
						usedObj.Set(entry.ConversationID, true)
					}
					sa := pyjson.NewObject(
						"type_name", firstNonEmpty(firstString(args, "TypeName", "type_name", "subagent_type"), entry.TypeName),
						"role", firstNonEmpty(firstString(args, "Role", "role", "description"), entry.Role),
						"initial_prompt", firstNonEmpty(firstString(args, "Prompt", "prompt", "initial_prompt"), entry.Prompt),
						"conversation_id", entry.ConversationID,
						"log_uri", entry.LogURI,
					)
					saInfo = pyjson.NewObject("subagents", []any{sa})
				}
			}
			if saInfo != nil {
				seen := agyACPToolMetaLocked(st, "subagent_seen")
				if !pyjson.Truthy(seen.Value(callID)) {
					seen.Set(callID, true)
					su.Set("step_type", "subagent").Set("subagent_info", saInfo)
				}
			}
		}
		if state == "DONE" || state == "ERROR" {
			argsMap.Delete(callID)
			names.Delete(callID)
			startedMap.Delete(callID)
		}
		m.mu.Unlock()
		return []string{agyEventLine("event", "step_update", "step_update", su)}
	}
	m.mu.Unlock()
	return nil
}

// ---------------------------------------------------------------- approvals

// agyACPRequest handles a server-to-client JSON-RPC request from `agy acp`.
func (m *Manager) agyACPRequest(s *Session, method string, id any, p *pyjson.Object) {
	if method != "session/request_permission" {
		_ = m.agyACPSendFrame(s, pyjson.NewObject("id", id,
			"error", pyjson.NewObject("code", int64(-32601), "message", "ARK does not handle "+method)))
		return
	}
	tc := objOr(p.Value("toolCall"))
	rawKind := pytext.Lower(strOr(tc.Value("kind")))
	kind := "other"
	tool := firstString(tc, "name", "title")
	if tool == "" {
		tool = "Antigravity"
	}
	switch rawKind {
	case "execute", "command", "shell":
		kind = "command"
	case "edit", "write", "delete", "move":
		kind = "file_change"
	}
	rawIn := objOr(tc.Value("rawInput"))
	cmd := firstString(rawIn, "CommandLine", "command")
	path := firstString(rawIn, "Path", "TargetFile", "path", "file_path")
	request := pyjson.NewObject(
		"request_id", "ag-"+pyjson.Str(id),
		"protocol", antigravityACPProtocol,
		"native_id", string(pyjson.Dumps(id)),
		"kind", kind,
		"tool", tool,
		"command", cmd,
		"path", path,
		"description", firstString(tc, "title"),
		"input", rawIn,
		"acp_options", p.Value("options"),
	)
	m.registerPermissionRequest(s, request)
}

// antigravityACPApprovalFrame encodes the JSON-RPC reply to
// `session/request_permission`.
func antigravityACPApprovalFrame(record *pyjson.Object, allow bool, scope string) *pyjson.Object {
	id, err := pyjson.Loads(strOr(record.Value("native_id")))
	if err != nil {
		return nil
	}
	opts := objects(record.Value("acp_options"))
	wantKind := "reject_once"
	fallbackKind := "reject_always"
	if allow {
		if scope == "always" {
			wantKind, fallbackKind = "allow_always", "allow_once"
		} else {
			wantKind, fallbackKind = "allow_once", "allow_always"
		}
	}
	pick := func(target string) string {
		for _, o := range opts {
			if pytext.Lower(strOr(o.Value("kind"))) == target {
				return strOr(o.Value("optionId"))
			}
		}
		return ""
	}
	optID := pick(wantKind)
	if optID == "" {
		optID = pick(fallbackKind)
	}
	if optID == "" {
		if allow {
			optID = "allow_once"
		} else {
			optID = "reject_once"
		}
	}
	return pyjson.NewObject("jsonrpc", "2.0", "id", id,
		"result", pyjson.NewObject("outcome", pyjson.NewObject("outcome", "selected", "optionId", optID)))
}
