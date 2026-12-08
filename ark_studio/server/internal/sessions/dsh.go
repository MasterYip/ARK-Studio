// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// DeepSeek Harness (DSH) headless CLI sessions (`@deepseek-ai/dsh-headless`).
// ARK runs DSH in its headless one-shot mode, one process per turn:
//
//   dsh headless --json --permission-mode <preset> [--approval-policy <policy>]
//                [--add-dir <dir> ...] [--session-id <id>] -
//
// With `--json`, stdout emits one NDJSON event per line (transcript_dsh.go):
// session {sessionId, cwd}, status {phase, turn, step, usage, reason},
// thinking {text}, text {text}, tool_call {callId, tool, input},
// tool_result {callId, status, result, error}, error {message}, and a
// closing final {sessionId, reason, text}.  The opening `session` event's
// `sessionId` is the native session id; later turns pass `--session-id <id>`
// so DSH adopts and resumes the persisted Session while ARK sends only the
// new message (plus the compact rules reminder on resumed turns).
//
// Access modes map onto DSH's permission presets and approval policies:
//
//   read_only, plan  --permission-mode read-only
//   ask, accept_edits --permission-mode workspace-write --approval-policy ask [--add-dir ...]
//   full_access      --permission-mode danger-full-access --approval-policy never
//
// Options already supplied by a custom command (ARK_TASK_DSH_COMMAND or a
// personal override) are preserved, and non-headless custom commands are
// left untouched.

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/sessionstart"
)

// dshMaxAddDirs caps how many extra writable roots ARK passes with --add-dir.
const dshMaxAddDirs = 8

// dshHeadlessInsertAt returns the index in argv right after `headless` or
// `--profile headless` / `--profile=headless` (and any immediately following
// DSH launcher options such as `--patch` or `--from-default-profile`) where
// dsh-headless app options belong (ahead of `-` or positional task args), or
// -1 if argv is not a standard dsh headless invocation.
func dshHeadlessInsertAt(argv []string) int {
	if len(argv) < 2 {
		return -1
	}
	at := -1
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if a == "--" {
			return -1
		}
		if a == "headless" || a == "--profile=headless" || a == "-p=headless" {
			at = i + 1
			break
		}
		if (a == "--profile" || a == "-p") && i+1 < len(argv) && argv[i+1] == "headless" {
			at = i + 2
			break
		}
	}
	if at < 0 {
		return -1
	}
	for at < len(argv) {
		a := argv[at]
		if a == "--patch" || a == "--from-default-profile" {
			if at+1 < len(argv) {
				at += 2
			} else {
				at++
			}
			continue
		}
		if strings.HasPrefix(a, "--patch=") || strings.HasPrefix(a, "--from-default-profile=") {
			at++
			continue
		}
		break
	}
	return at
}

// dshPermissionMode maps an ARK access mode to a DSH --permission-mode preset.
func dshPermissionMode(access string) string {
	switch access {
	case "full_access":
		return "danger-full-access"
	case "read_only", "plan":
		return "read-only"
	}
	return "workspace-write"
}

// dshEffectivePermissionMode returns the --permission-mode already in argv, or
// the mapped preset for access.
func dshEffectivePermissionMode(argv []string, access string) string {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if a == "--" {
			break
		}
		if a == "--permission-mode" && i+1 < len(argv) {
			return pytext.Strip(argv[i+1])
		}
		if strings.HasPrefix(a, "--permission-mode=") {
			return pytext.Strip(strings.TrimPrefix(a, "--permission-mode="))
		}
	}
	return dshPermissionMode(access)
}

// dshArgv injects ARK's `--json`, permission, writable-dir, and `--session-id`
// options into a standard `dsh headless` / `dsh --profile headless` command
// right after the headless marker (always before `-` or task arguments).
// Existing flags in argv are preserved, and arbitrary non-headless custom
// commands are returned unchanged.
func dshArgv(argv []string, access string, extraDirs []string, nativeID string) []string {
	at := dshHeadlessInsertAt(argv)
	if at < 0 {
		return argv
	}
	var extra []string
	if !hasFlag(argv, "--json") {
		extra = append(extra, "--json")
	}
	if !hasFlag(argv, "--permission-mode") {
		extra = append(extra, "--permission-mode", dshPermissionMode(access))
	}
	if !hasFlag(argv, "--approval-policy") {
		if access == "full_access" {
			extra = append(extra, "--approval-policy", "never")
		} else if isApprovalMode(access) {
			extra = append(extra, "--approval-policy", "ask")
		}
	}
	if dshEffectivePermissionMode(argv, access) == "workspace-write" && len(extraDirs) > 0 {
		seen := map[string]bool{}
		for i := 1; i < len(argv); i++ {
			a := argv[i]
			if a == "--" {
				break
			}
			if a == "--add-dir" && i+1 < len(argv) {
				seen[filepath.Clean(argv[i+1])] = true
			} else if strings.HasPrefix(a, "--add-dir=") {
				seen[filepath.Clean(strings.TrimPrefix(a, "--add-dir="))] = true
			}
		}
		added := 0
		for _, d := range extraDirs {
			if added >= dshMaxAddDirs {
				break
			}
			if d == "" || strings.ContainsRune(d, 0) || !filepath.IsAbs(d) {
				continue
			}
			clean := filepath.Clean(d)
			if seen[clean] {
				continue
			}
			seen[clean] = true
			extra = append(extra, "--add-dir", clean)
			added++
		}
	}
	if nativeID != "" && !hasFlag(argv, "--session-id") {
		extra = append(extra, "--session-id", nativeID)
	}
	if len(extra) == 0 {
		return argv
	}
	return insertAt(argv, at, extra...)
}

// dshPhysicalDir returns the physical absolute path for an existing directory
// (`dsh --add-dir` expects physical absolute paths).
func dshPhysicalDir(p string) string {
	if p == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

// dshWritableDirs collects existing writable extra roots outside cwd: the
// session workspace (when working in a worktree) and the registered writable
// taskspace/repo folders.
func dshWritableDirs(cwd, workspace string, folder *sessionstart.Folder) []string {
	physCwd := dshPhysicalDir(cwd)
	var out []string
	add := func(p string) {
		if p == "" || !isDir(p) || !canWriteDir(p) || len(out) >= dshMaxAddDirs {
			return
		}
		phys := dshPhysicalDir(p)
		if !filepath.IsAbs(phys) || within(phys, physCwd) {
			return
		}
		for _, have := range out {
			if within(phys, have) {
				return
			}
		}
		out = append(out, phys)
	}
	add(workspace)
	for _, p := range codexWritableDirs(folder) {
		add(p)
	}
	return out
}

// ------------------------------------------------------------ turn end

// dshTurn tracks how the running DSH headless turn ended, from its `--json`
// stdout stream and `dsh:` stderr diagnostics, plus live stream bridge state.
type dshTurn struct {
	outcome       string // "done" or "error" from final/error events
	reason        string // failure reason from final.reason or error.message
	lastErr       string // last diagnostic error line from stderr
	native        string // sessionId from session/final event
	resumeFailed  bool   // --session-id adoption failed (not a bridge incompatibility)
	streamReady   bool   // stream bridge emitted its opening `session` event
	streamRetry   func() // fallback to one-shot `dsh headless` if bridge exits before ready
	initialPrompt string // initial prompt buffered until `session` arrives
	rulesReminder string // compact rules reminder for subsequent turns on the same process
	rulesFrom     int64
	promptsSent   int64
}

var (
	dshJSONEventRe = regexp.MustCompile(`"type"\s*:\s*"(?:session|final|error|status)"`)
	// Adoption failures emitted by @deepseek-ai/dsh-headless when `--session-id`
	// cannot be resumed (missing session, cwd mismatch, subagent/preset mismatch).
	dshResumeFailedRe = regexp.MustCompile(`(?i)session\s+"[^"]*"\s+(?:does not exist|was recorded in|is a subagent session|runs under agent preset|recorded no working directory|records a malformed)`)
)

// dshFinalOutcome interprets a DSH `--json` `final` event's `reason` field.
// Real `@deepseek-ai/dsh-headless` emits `TurnEndReason` objects (e.g.
// `{"kind":"completed"}`, `{"kind":"error","error":{"code":"...","message":"..."}}`,
// `{"kind":"aborted",...}`, `{"kind":"blocked"}`, `{"kind":"max-tokens"}`) or
// `null`; string reasons such as `"end_turn"` / `"completed"` are also accepted.
func dshFinalOutcome(obj *pyjson.Object) (string, string) {
	raw, has := obj.Get("reason")
	if !has || raw == nil {
		return "error", "DSH turn ended without completing"
	}
	switch r := raw.(type) {
	case string:
		low := pytext.Lower(pytext.Strip(r))
		switch low {
		case "", "completed", "end_turn", "done", "success", "ok":
			return "done", ""
		case "aborted", "interrupted", "cancelled", "canceled":
			return "error", "interrupted"
		default:
			return "error", "DSH turn ended: " + pytext.Strip(r)
		}
	case *pyjson.Object:
		kind := pytext.Lower(pytext.Strip(strOr(r.Value("kind"))))
		switch kind {
		case "completed", "end_turn", "done", "success":
			return "done", ""
		case "aborted", "interrupted":
			if cause, ok := r.Value("reason").(*pyjson.Object); ok {
				if msg := pytext.Strip(strOr(cause.Value("reason"))); msg != "" {
					return "error", "aborted: " + msg
				}
			}
			return "error", "interrupted"
		case "error":
			if e, ok := r.Value("error").(*pyjson.Object); ok {
				code := pytext.Strip(strOr(e.Value("code")))
				msg := pytext.Strip(strOr(e.Value("message")))
				if code != "" && msg != "" {
					return "error", code + ": " + msg
				}
				if msg != "" {
					return "error", msg
				}
				if code != "" {
					return "error", code
				}
			}
			if msg := pytext.Strip(strOr(r.Value("message"))); msg != "" {
				return "error", msg
			}
			return "error", "DSH turn failed"
		case "blocked":
			return "error", "DSH turn blocked"
		case "max-tokens", "max_tokens":
			return "error", "DSH turn reached max tokens"
		default:
			if kind != "" {
				return "error", "DSH turn ended: " + kind
			}
			return "error", "DSH turn failed"
		}
	}
	return "done", ""
}

// observeDSH follows a DSH headless turn: its `sessionId`, terminal `final` /
// `error` outcome, and `dsh:` stderr diagnostics.  If DSH rejects an adopted
// `--session-id`, the stale native_session_id is cleared so a subsequent turn
// starts a fresh DSH session with handoff context.
func (m *Manager) observeDSH(s *Session, stream, text string) {
	m.mu.Lock()
	ours := strOr(s.Meta.Value("platform")) == "dsh"
	m.mu.Unlock()
	if !ours {
		return
	}
	if stream == "stderr" {
		trimmed := pytext.Strip(text)
		if trimmed == "" || reMatches(reasoningMarkerRe, trimmed) {
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if strings.HasPrefix(strings.ToLower(trimmed), "dsh:") {
			if msg := pytext.Strip(trimmed[4:]); msg != "" {
				s.dsh.lastErr = limit(msg, 2000)
			}
		} else if s.dsh.lastErr == "" {
			s.dsh.lastErr = limit(trimmed, 2000)
		}
		if dshResumeFailedRe.MatchString(trimmed) {
			s.dsh.resumeFailed = true
			if s.Meta.Has("native_session_id") {
				s.Meta.Delete("native_session_id")
				m.saveLocked(s)
			}
		}
		return
	}
	trimmed := pytext.Strip(text)
	if !strings.HasPrefix(trimmed, "{") || !dshJSONEventRe.MatchString(trimmed) {
		return
	}
	obj, ok := jsonLineObject(trimmed)
	if !ok {
		return
	}
	switch pytext.Lower(strOr(obj.Value("type"))) {
	case "session":
		if id := strOr(obj.Value("sessionId")); nativeIDRe.MatchString(id) {
			m.mu.Lock()
			s.dsh.native = id
			if strOr(s.Meta.Value("native_session_id")) != id {
				s.Meta.Set("native_session_id", id)
				m.saveLocked(s)
			}
			m.mu.Unlock()
		}
		m.observeDSHStreamSession(s)
	case "status":
		if pytext.Lower(pytext.Strip(strOr(obj.Value("phase")))) == "turn_start" {
			m.mu.Lock()
			if isDSHStreamLocked(s) && s.Meta.Value("turn_state") == "waiting" {
				s.dsh.outcome, s.dsh.reason = "", ""
				s.Meta.Set("turn_state", "running")
				clearBackgroundPendingLocked(s)
				m.saveLocked(s)
			}
			m.mu.Unlock()
		}
	case "final":
		outcome, reason := dshFinalOutcome(obj)
		m.mu.Lock()
		s.dsh.outcome, s.dsh.reason = outcome, reason
		if id := strOr(obj.Value("sessionId")); nativeIDRe.MatchString(id) {
			s.dsh.native = id
			if strOr(s.Meta.Value("native_session_id")) != id {
				s.Meta.Set("native_session_id", id)
				m.saveLocked(s)
			}
		}
		m.mu.Unlock()
		m.observeDSHStreamFinal(s, obj, outcome, reason)
	case "error":
		msg := pytext.Strip(strOr(obj.Value("message")))
		if msg == "" {
			msg = "DSH turn failed"
		}
		m.mu.Lock()
		s.dsh.outcome = "error"
		s.dsh.reason = limit(msg, 2000)
		if dshResumeFailedRe.MatchString(msg) {
			s.dsh.resumeFailed = true
			if s.Meta.Has("native_session_id") {
				s.Meta.Delete("native_session_id")
				m.saveLocked(s)
			}
		}
		m.mu.Unlock()
	}
}

// failure is why the DSH turn failed ("" when it succeeded or nothing better
// than the exit code is known).
func (t dshTurn) failure(code *int) string {
	if t.outcome == "error" {
		return t.reason
	}
	if code == nil || *code == 0 {
		return ""
	}
	if t.lastErr != "" {
		return t.lastErr
	}
	switch *code {
	case 130, 143, 129:
		return "interrupted (exit code " + strconv.Itoa(*code) + ")"
	}
	return ""
}
