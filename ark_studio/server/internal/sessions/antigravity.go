// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity CLI sessions (2026-11-30, checked against agy 1.5.20).
// Google replaced Gemini CLI for personal accounts with Antigravity CLI
// (`agy`, a single Go binary).  ARK runs it in its headless print mode, one
// process per turn, the way it runs Gemini CLI:
//
//   agy --output-format stream-json [--model <m>] [--effort <e>]
//       [--mode plan | --dangerously-skip-permissions] [--settings <json>]
//       [--add-dir <dir> ...] [--conversation <id>] -p "<prompt>"
//
// stream-json prints one event per stdout line (transcript_antigravity.go):
// init {conversation_id, init {cwd, tools, permission_mode, model}},
// step_update {step_index, state ACTIVE|DONE, step_type user_input |
// agent_response | tool | checkpoint | ..., text_delta, tool_info, usage}
// and a closing result {conversation_id, status SUCCESS|ERROR|..., response,
// error, usage}.  The conversation id is the native id; later turns pass
// `--conversation <id>` so agy keeps the whole conversation and ARK sends
// only the new message.  agy has no fork: forks start from a summary.
//
// agy also has a long-lived stream input mode (--input-format stream-json)
// and an ACP server (`agy acp`).  The stream mode takes the next message
// only after the running turn's result, and ACP needs a JSON-RPC client;
// one process per turn keeps every turn independent of a process ARK would
// have to keep alive, and steering waits for the turn like Gemini's.
//
// Access modes.  Headless agy soft-denies every action that needs an
// approval (the run goes on and says so on stderr), so:
//
//   read_only    default mode, toolPermission request-review: reads and
//                searches run, edits and commands are refused
//   plan         --mode plan (agy drafts an implementation plan), same
//                permissions as read_only
//   full_access  --dangerously-skip-permissions: every tool runs
//
// Without a mode agy -p runs in its "auto" mode where the sandbox allows it
// (edits and safe commands without asking), so read_only and plan pin the
// default agent mode through --settings (a per-run settings object that is
// never saved).  A command that picks its own mode (ARK_TASK_ANTIGRAVITY_COMMAND
// or the personal command with --mode, --dangerously-skip-permissions or
// --settings) is left alone.
//
// Models: `agy models` lists slugs such as gemini-3.8-flash-high whose last
// part is the reasoning effort; --effort with such a slug is an error, so
// ARK passes --effort only with a model without that suffix (or none).

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
)

// PlatformAntigravity is the preset and platform id of Antigravity CLI.
const PlatformAntigravity = "antigravity"

// antigravityMaxAddDirs is how many folders ARK adds with --add-dir.
const antigravityMaxAddDirs = 5

// antigravityEffortSuffixRe matches a model slug that names its effort.
var antigravityEffortSuffixRe = regexp.MustCompile(`-(?:low|medium|high|xhigh|max)$`)

// agyAccount is what a model account changes in an agy run: the gemini
// dir of a Google sign-in folder, the settings of an API-key account
// (modelaccounts/antigravity.go).  The environment comes with the account.
type agyAccount struct {
	geminiDir string
	settings  map[string]any
}

// antigravityAccount reads a session's model account (nil: the server's
// own setup).
func antigravityAccount(l *modelaccounts.Launch) agyAccount {
	if l == nil || l.Harness != modelaccounts.HarnessAntigravity {
		return agyAccount{}
	}
	if l.Subscription {
		return agyAccount{geminiDir: l.ConfigDir}
	}
	return agyAccount{settings: map[string]any{"modelProvider": modelaccounts.AntigravityModelProvider}}
}

// antigravityFileToken: the server's own setup keeps its sign-in in a file
// (signed in over SSH), so agy should read that file first (it would ask
// the OS keyring before the file when not run over SSH).  A model account
// replaces the variable (withAccountEnv).
func antigravityFileToken(home string) bool {
	return home != "" && providers.AntigravitySignedIn(providers.AntigravityDir(home))
}

// antigravityServerFileToken is antigravityFileToken of the server's home
// (a variable so tests can replace it).
var antigravityServerFileToken = func() bool { return antigravityFileToken(pyos.Home()) }

// antigravityHeadless: the command runs agy's print mode.
func antigravityHeadless(argv []string) bool {
	return hasFlag(argv, "-p", "--print", "--prompt")
}

// antigravitySettings is the per-run settings object of an access mode
// (nil: none needed), merged with the account's own (extra).
func antigravitySettings(access string, extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range extra {
		out[k] = v
	}
	if access != "full_access" {
		// Pin the default agent mode ("auto" would run edits) and the
		// review preset: headless agy then refuses what needs an approval.
		out["agentMode"] = ""
		out["toolPermission"] = "request-review"
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// antigravityArgv adds ARK's options to a headless agy command (right after
// the program, so the prompt stays last).  Options the command sets itself
// are kept.  acct is the session's model account.
func antigravityArgv(argv []string, model, effort, access string, dirs []string, acct agyAccount) []string {
	if len(argv) < 2 || !antigravityHeadless(argv) {
		return argv
	}
	var extra []string
	if acct.geminiDir != "" && !hasFlag(argv, "--gemini_dir", "--gemini-dir") {
		extra = append(extra, "--gemini_dir="+acct.geminiDir)
	}
	if !hasFlag(argv, "--output-format") {
		extra = append(extra, "--output-format", "stream-json")
	}
	if model != "" && !hasFlag(argv, "--model") {
		extra = append(extra, "--model", model)
	}
	if effort != "" && !hasFlag(argv, "--effort") && !antigravityEffortSuffixRe.MatchString(model) {
		extra = append(extra, "--effort", effort)
	}
	ownMode := hasFlag(argv, "--mode", "--dangerously-skip-permissions", "--settings")
	if !ownMode {
		switch access {
		case "full_access":
			extra = append(extra, "--dangerously-skip-permissions")
		case "plan":
			extra = append(extra, "--mode", "plan")
		}
	}
	if !hasFlag(argv, "--settings") {
		mode := access
		if ownMode {
			mode = "full_access" // the command's own mode: only the account's settings
		}
		if s := antigravitySettings(mode, acct.settings); s != nil {
			if raw, err := json.Marshal(s); err == nil { // keys sorted
				extra = append(extra, "--settings", string(raw))
			}
		}
	}
	n := 0
	for _, d := range dirs {
		if n >= antigravityMaxAddDirs {
			break
		}
		extra = append(extra, "--add-dir", d)
		n++
	}
	if len(extra) == 0 {
		return argv
	}
	return insertAt(argv, 1, extra...)
}

// ------------------------------------------------------------ turn end

// antigravityTurn is how the running turn ended, as its output says.
type antigravityTurn struct {
	outcome string // "done" or "error" from the result event
	reason  string // the result's error message
	lastErr string // the last error line on stderr (start-up failures)
	native  string // the conversation id of this run
	signIn  bool   // agy asked for a sign-in
}

var (
	antigravityEventRe = regexp.MustCompile(`"event"\s*:\s*"(?:result|init)"`)
	// "error: conversation "<id>" not found" when the conversation is gone.
	antigravityResumeFailedRe = regexp.MustCompile(`(?i)conversation\s+"[^"]*"\s+not found`)
	antigravitySignInRe       = regexp.MustCompile(`(?i)^(?:Authentication required|Error: authentication required|error: authentication failed or timed out|Please sign in)`)
	// The sign-in prompt of print mode (the URL waits for a code ARK cannot
	// type), the structured copy of the error line, and progress lines.
	antigravityNoiseRe = regexp.MustCompile(`^(?:AGY_ERROR:|\s+https?://|https?://|Waiting for authentication|` +
		`Or, paste the authorization code|Fetching available models|Error: authentication interrupted)`)
	antigravityErrorRe = regexp.MustCompile(`(?i)^(?:error:|Error:|Fatal)`)
	// The Gemini API error inside agy's executor message.
	antigravityAPIErrorRe = regexp.MustCompile(`Error (\d{3}), Message: (.+?), Status: ([A-Z_]+)`)
)

// antigravitySignInHint replaces agy's sign-in prompt in ARK.
const antigravitySignInHint = "Antigravity CLI is not signed in. Run `agy` once in a terminal on the server and sign in " +
	"with Google, or use an Antigravity model account."

// antigravityErrorText shortens agy's error messages: the Gemini API error
// inside an executor error becomes its code, status and message.
func antigravityErrorText(text string) string {
	text = pytext.Strip(text)
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "error:"), "Error:"))
	if m := antigravityAPIErrorRe.FindStringSubmatch(text); m != nil {
		return "Gemini API error " + m[1] + " (" + m[3] + "): " + m[2]
	}
	if strings.EqualFold(text, "authentication failed or timed out") || strings.EqualFold(text, "authentication required") {
		return antigravitySignInHint
	}
	return text
}

// antigravityStderrKind sorts an agy stderr line: "drop", "signin",
// "error" or "warning".
func antigravityStderrKind(line string) string {
	text := pytext.Strip(line)
	switch {
	case text == "" || antigravityNoiseRe.MatchString(line) || antigravityNoiseRe.MatchString(text):
		return "drop"
	case antigravitySignInRe.MatchString(text):
		return "signin"
	case antigravityErrorRe.MatchString(text):
		return "error"
	}
	return "warning"
}

// antigravityResult reads a stream-json result payload.
func antigravityResult(obj *pyjson.Object) (string, string) {
	status := pytext.Upper(strOr(obj.Value("status")))
	switch status {
	case "SUCCESS", "":
		return "done", ""
	case "CANCELED", "INTERRUPTED":
		return "error", "interrupted"
	}
	reason := antigravityErrorText(strOr(obj.Value("error")))
	if reason == "" {
		reason = "Antigravity turn ended with status " + status
	}
	return "error", reason
}

// antigravityRan: a failed result whose conversation did work (the model
// was called; not a sign-in failure).  agy keeps such a conversation, and
// `--conversation <id>` continues it with everything the turn did before
// the error (checked with agy 1.5.21 after a mid-turn API 404).
func antigravityRan(res *pyjson.Object, signIn bool) bool {
	if signIn || antigravityResumeFailedRe.MatchString(strOr(res.Value("error"))) {
		return false
	}
	if n, ok := pyIntValue(res.Value("num_turns")); ok {
		return n > 0
	}
	if u, ok := res.Value("usage").(*pyjson.Object); ok {
		if n, ok := pyIntValue(u.Value("total_tokens")); ok && n > 0 {
			return true
		}
	}
	return false
}

// observeAntigravity follows an agy turn: its conversation id, its result
// and its stderr errors.  The id is kept after a successful result and
// after a failed one whose conversation did work (antigravityRan), so the
// next message continues it; "conversation not found" forgets it: the next
// message starts a new conversation with the earlier output as context.
func (m *Manager) observeAntigravity(s *Session, stream, text string) {
	m.mu.Lock()
	ours := strOr(s.Meta.Value("platform")) == PlatformAntigravity
	m.mu.Unlock()
	if !ours {
		return
	}
	if stream == "stderr" {
		kind := antigravityStderrKind(text)
		if kind != "error" && kind != "signin" {
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if kind == "signin" {
			s.antigravity.signIn = true
			s.antigravity.lastErr = antigravitySignInHint
		} else {
			s.antigravity.lastErr = limit(antigravityErrorText(text), 2000)
		}
		if antigravityResumeFailedRe.MatchString(text) && s.Meta.Has("native_session_id") {
			s.Meta.Delete("native_session_id")
			m.saveLocked(s)
		}
		return
	}
	trimmed := pytext.Strip(text)
	if !strings.HasPrefix(trimmed, "{") || !antigravityEventRe.MatchString(trimmed) {
		return
	}
	obj, ok := jsonLineObject(trimmed)
	if !ok {
		return
	}
	switch strOr(obj.Value("event")) {
	case "init":
		if id := strOr(obj.Value("conversation_id")); nativeIDRe.MatchString(id) {
			m.mu.Lock()
			s.antigravity.native = id
			// Persist native_session_id as soon as init provides it so an
			// interrupted first turn (`agy -p` Path C) can still resume cleanly.
			if !s.antigravity.signIn && strOr(s.Meta.Value("native_session_id")) != id {
				s.Meta.Set("native_session_id", id)
				m.saveLocked(s)
			}
			m.mu.Unlock()
		}
	case "result":
		res, _ := obj.Value("result").(*pyjson.Object)
		if res == nil {
			return
		}
		outcome, reason := antigravityResult(res)
		m.mu.Lock()
		defer m.mu.Unlock()
		if outcome == "error" && s.antigravity.signIn && strings.Contains(pytext.Lower(strOr(res.Value("error"))), "authentication") {
			reason = antigravitySignInHint
		}
		s.antigravity.outcome, s.antigravity.reason = outcome, reason
		native := s.antigravity.native
		if id := strOr(res.Value("conversation_id")); nativeIDRe.MatchString(id) {
			native = id
		}
		if (outcome == "done" || antigravityRan(res, s.antigravity.signIn)) && native != "" &&
			strOr(s.Meta.Value("native_session_id")) != native {
			s.Meta.Set("native_session_id", native)
			m.saveLocked(s)
		}
	}
}

// failure is why the turn failed ("" when it did not, or when nothing
// better than the exit code is known).
func (t antigravityTurn) failure(code *int) string {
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
