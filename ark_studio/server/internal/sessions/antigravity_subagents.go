// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Antigravity CLI sub-agents (T-0220 / C-0004, checked against agy 1.5.21).
//
// When `agy` runs `invoke_subagent`, stdout stream-json emits step_update
// ACTIVE and then DONE immediately upon async launch (with the child's
// `conversation_id` and `log_uri` pointing to its disk `transcript.jsonl`).
// The sub-agent continues executing asynchronously while the parent turn runs,
// writing one JSON step per line to `transcript.jsonl`:
//
//   SYSTEM_MESSAGE    initial prompt wrapper (step 0) or later wakeup
//   USER_INPUT        explicit follow-up input starting a new turn
//   PLANNER_RESPONSE  model turn with model, tokens, thinking, content,
//                     and tool_calls (whose args values are JSON-encoded strings)
//   GENERIC           tool results, pairing 1-to-1 in order with the preceding
//                     PLANNER_RESPONSE's tool_calls
//
// While the parent `agy` process runs, ARK tails each launched sub-agent's
// `transcript.jsonl` and writes synthetic `ark_agy_subagent` lines to the
// session log whenever state changes; when the parent turn finishes,
// antigravityAfterTurn runs a final scan so any sub-agent still running is
// settled to "stopped" (interrupted).  Opening the sub-agent tab
// (AgentTranscript) serves the sub-agent's own parsed transcript incrementally.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/providers"
)

// agyFileURIPath converts a `file:///...` URI into a clean absolute local path.
// Non-file URIs, remote hosts, relative paths, and paths containing NUL bytes
// are rejected (returning "").
func agyFileURIPath(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	u, err := url.Parse(uri)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return ""
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return ""
	}
	p := u.Path
	if p == "" || strings.ContainsRune(p, 0) {
		return ""
	}
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	clean := filepath.Clean(filepath.FromSlash(p))
	if !filepath.IsAbs(clean) {
		return ""
	}
	return clean
}

// agyGeminiDir returns the Antigravity gemini directory (default ~/.gemini).
func agyGeminiDir() string {
	if v := strings.TrimSpace(os.Getenv("AGY_GEMINI_DIR")); v != "" {
		return v
	}
	home := pyos.Home()
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return ""
	}
	return providers.AntigravityDir(home)
}

// agyFallbackTranscriptPath is the standard on-disk transcript path for a
// sub-agent conversation id under a gemini directory.
func agyFallbackTranscriptPath(geminiDir, convID string) string {
	if geminiDir == "" || convID == "" || !nativeIDRe.MatchString(convID) || strings.Contains(convID, "..") {
		return ""
	}
	return filepath.Join(geminiDir, "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
}

// agyParentTranscriptPath prefers transcript_full.jsonl (untruncated tool
// outputs containing invoke_subagent conversationId/logAbsoluteUri and full
// background task completion messages), falling back to transcript.jsonl.
func agyParentTranscriptPath(geminiDir, convID string) string {
	if geminiDir == "" || convID == "" || !nativeIDRe.MatchString(convID) || strings.Contains(convID, "..") {
		return ""
	}
	logsDir := filepath.Join(geminiDir, "antigravity-cli", "brain", convID, ".system_generated", "logs")
	full := filepath.Join(logsDir, "transcript_full.jsonl")
	if fi, err := os.Stat(full); err == nil && fi.Mode().IsRegular() {
		return full
	}
	return filepath.Join(logsDir, "transcript.jsonl")
}

// agyChildPath resolves a sub-agent's transcript.jsonl on disk from log_uri
// first, falling back to <geminiDir>/antigravity-cli/brain/<convID>/....
func agyChildPath(logURI, convID string) string {
	if p := agyFileURIPath(logURI); p != "" {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	if p := agyFallbackTranscriptPath(agyGeminiDir(), convID); p != "" {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// ------------------------------------------------------------ child transcript

type agyTranscriptCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type agyTranscriptStep struct {
	StepIndex       int64               `json:"step_index"`
	Source          string              `json:"source"`
	Sender          string              `json:"sender"`
	Type            string              `json:"type"`
	Status          string              `json:"status"`
	CreatedAt       string              `json:"created_at"`
	Model           string              `json:"model"`
	InputTokens     int64               `json:"input_tokens"`
	CacheReadTokens int64               `json:"cache_read_tokens"`
	OutputTokens    int64               `json:"output_tokens"`
	ThinkingTokens  int64               `json:"thinking_tokens"`
	TotalTokens     int64               `json:"total_tokens"`
	Thinking        string              `json:"thinking"`
	Content         string              `json:"content"`
	Error           string              `json:"error"`
	ToolCalls       []agyTranscriptCall `json:"tool_calls"`
}

type agyPendingTool struct {
	id   string
	name string
}

// agyChildState is a sub-agent's state as its transcript.jsonl shows it.
type agyChildState struct {
	Status, Reason, Model      string
	StartedAt, EndedAt, LastAt string
	LastActiveAt               string
	Last, LastMessage          string
	InputTokens                int64
	OutputTokens               int64
	CacheReadTokens            int64
	TotalTokens                int64
}

// agyChild is the incrementally parsed transcript.jsonl of one sub-agent.
type agyChild struct {
	mu     sync.Mutex
	tail   rolloutTail
	convID string

	status, reason, model      string // running | completed | failed | stopped ("" before first step)
	startedAt, endedAt, lastAt string
	lastActiveAt               string
	last, lastMessage          string
	inputTokens                int64
	outputTokens               int64
	cacheReadTokens            int64
	totalTokens                int64
	seenPlanner                bool
	sentFinalMsg               bool
	pending                    []agyPendingTool
	pendingBg                  map[string]bool
	pendingBgByStep            map[int64]string

	b       *transcriptBuilder
	n       int
	prompt  string
	lastObj *pyjson.Object
	lastKey string

	hasSynced   bool
	lastSize    int64
	lastModTime int64
}

var agyChildren rolloutCache[agyChild]

func agyChildFor(path, convID string) *agyChild {
	return agyChildren.get(path, func() *agyChild {
		return &agyChild{tail: rolloutTail{path: path}, convID: convID}
	})
}

func (c *agyChild) state() agyChildState {
	status, endedAt := c.status, c.endedAt
	if status == "running" && c.sentFinalMsg && len(c.pending) == 0 && len(c.pendingBg) == 0 {
		status = "completed"
		if endedAt == "" {
			endedAt = c.lastAt
		}
	}
	return agyChildState{
		Status:          status,
		Reason:          c.reason,
		Model:           c.model,
		StartedAt:       c.startedAt,
		EndedAt:         endedAt,
		LastAt:          c.lastAt,
		LastActiveAt:    c.lastActiveAt,
		Last:            c.last,
		LastMessage:     c.lastMessage,
		InputTokens:     c.inputTokens,
		OutputTokens:    c.outputTokens,
		CacheReadTokens: c.cacheReadTokens,
		TotalTokens:     c.totalTokens,
	}
}

func (c *agyChild) reset(prompt string) {
	c.status, c.reason, c.model = "", "", ""
	c.startedAt, c.endedAt, c.lastAt, c.lastActiveAt = "", "", "", ""
	c.last, c.lastMessage = "", ""
	c.inputTokens, c.outputTokens, c.cacheReadTokens, c.totalTokens = 0, 0, 0, 0
	c.seenPlanner = false
	c.sentFinalMsg = false
	c.pending = nil
	c.pendingBg = nil
	c.pendingBgByStep = nil
	c.n = 0
	c.lastObj, c.lastKey = nil, ""
	c.prompt = prompt
	c.b = newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity, Prompt: prompt})
}

func (c *agyChild) clearPendingBg(id string) {
	if id == "" {
		return
	}
	delete(c.pendingBg, id)
	for step, bgID := range c.pendingBgByStep {
		if bgID == id {
			delete(c.pendingBgByStep, step)
		}
	}
}

// agyIsErrorStepStatus reports whether a child transcript.jsonl step status
// indicates an execution error / crash.
func agyIsErrorStepStatus(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "ERROR", "ERRORED", "FAILED", "EXECUTION_ERROR":
		return true
	}
	return false
}

// agyMapManageSubagentState maps a manage_subagents(Action="list") state string
// onto ARK's four task states. In manage_subagents list output, "idle" means
// the sub-agent finished its turn and is waiting ("completed").
func agyMapManageSubagentState(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "idle":
		return "completed"
	case "errored", "error", "failed", "failure", "timeout", "timed_out":
		return "failed"
	case "killed", "stopped", "cancelled", "canceled", "interrupted", "aborted":
		return "stopped"
	default:
		return agyNormalizeStatus(v)
	}
}

func agyParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// sync reads complete lines appended to the sub-agent's transcript.jsonl since
// the last call (c.mu held).
func (c *agyChild) sync(prompt string) {
	if c.b == nil {
		c.prompt = prompt
		c.b = newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity, Prompt: prompt})
	} else if prompt != "" && c.prompt == "" {
		// Rebuild once with the parent's initial_prompt at the top.
		c.tail.off = 0
		c.hasSynced = false
		c.reset(prompt)
	}
	fi, err := os.Stat(c.tail.path)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	size, modTime := fi.Size(), fi.ModTime().UnixNano()
	if c.hasSynced && c.lastSize == size && c.lastModTime == modTime {
		return
	}
	lines, reset := c.tail.read()
	if reset {
		c.reset(prompt)
	}
	for _, raw := range lines {
		c.consume(raw)
	}
	c.hasSynced = true
	c.lastSize = size
	c.lastModTime = modTime
	if len(lines) > 0 || reset {
		c.lastObj = nil
	}
}

func agyAnyToPyJSON(v any) any {
	switch x := v.(type) {
	case nil, bool, string, int64:
		return x
	case int:
		return int64(x)
	case float64:
		if x == float64(int64(x)) && x <= 9.2e18 && x >= -9.2e18 {
			return int64(x)
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = agyAnyToPyJSON(item)
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := pyjson.NewObject()
		for _, k := range keys {
			out.Set(k, agyAnyToPyJSON(x[k]))
		}
		return out
	}
	return v
}

// agyUnquoteArgs decodes tool_calls[].args where agy stores values as
// JSON-encoded strings (e.g. `"\"ls -la\""`, `"5000"`, `"true"`).
func agyUnquoteArgs(raw map[string]any) *pyjson.Object {
	if len(raw) == 0 {
		return nil
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := pyjson.NewObject()
	for _, k := range keys {
		v := raw[k]
		if s, ok := v.(string); ok {
			if decoded, err := pyjson.Loads(s); err == nil {
				out.Set(k, safeJSON(decoded))
				continue
			}
			out.Set(k, safeJSON(s))
			continue
		}
		out.Set(k, safeJSON(agyAnyToPyJSON(v)))
	}
	return out
}

func agyToolPreview(name string, args *pyjson.Object) string {
	detail := ""
	if args != nil {
		detail = firstString(args, "toolSummary", "CommandLine", "command", "Path", "path", "file_path",
			"query", "Query", "description", "Action", "TaskId", "Prompt", "prompt")
	}
	if detail == "" {
		return truncate(name, maxTaskText)
	}
	return truncate(name+": "+firstLineOf(detail), maxTaskText)
}

func (c *agyChild) addAssistantText(text string, at any) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if pytext.Strip(text) == "" {
		return
	}
	c.b.openAssistant = nil
	c.b.items = append(c.b.items, pyjson.NewObject("id", c.b.nextID("m"), "type", "message", "role", "assistant",
		"text", truncate(text, maxTextChars), "at", at, "markdown", true, "source", "stdout"))
}

func (c *agyChild) addReasoningText(text string, at any) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if pytext.Strip(text) == "" {
		return
	}
	c.b.openAssistant = nil
	c.b.items = append(c.b.items, pyjson.NewObject("id", c.b.nextID("n"), "type", "notice", "level", "reasoning",
		"text", truncate(text, maxTextChars), "at", at, "source", "stdout"))
}

func (c *agyChild) addUserText(text string, at any) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if pytext.Strip(text) == "" {
		return
	}
	c.b.openAssistant = nil
	c.b.items = append(c.b.items, pyjson.NewObject("id", c.b.nextID("m"), "type", "message", "role", "user",
		"text", truncate(text, maxTextChars), "at", at, "markdown", false, "source", "stdin"))
}

func (c *agyChild) consume(raw []byte) {
	var rec agyTranscriptStep
	if json.Unmarshal(raw, &rec) != nil {
		return
	}
	c.n++
	at := rec.CreatedAt
	if at != "" {
		c.lastAt = at
		if c.startedAt == "" {
			c.startedAt = at
		}
	}
	if rec.Model != "" {
		c.model = rec.Model
	}
	switch strings.ToUpper(strings.TrimSpace(rec.Type)) {
	case "SYSTEM_MESSAGE":
		// Clear any pending child-level background tasks reported as finished/cancelled.
		if len(c.pendingBg) > 0 {
			for _, m := range agyTaskFinishedRe.FindAllStringSubmatch(rec.Content, -1) {
				if id := strings.TrimSpace(m[1]); id != "" {
					c.clearPendingBg(id)
				}
			}
			for _, m := range agyTaskCancelledRe.FindAllStringSubmatch(rec.Content, -1) {
				if id := strings.TrimSpace(m[1]); id != "" {
					c.clearPendingBg(id)
				}
			}
			if sender := strings.TrimSpace(rec.Sender); sender != "" {
				c.clearPendingBg(sender)
			}
			if sender := matchGroup(agyMsgSenderRe, rec.Content); sender != "" {
				c.clearPendingBg(sender)
			}
		}
		// Step 0 is the initial prompt wrapper (already shown via initial_prompt).
		// A later SYSTEM_MESSAGE after completion starts a new turn.
		if !c.seenPlanner && rec.StepIndex == 0 {
			if c.status == "" {
				c.status = "running"
			}
			return
		}
		c.status, c.endedAt, c.reason = "running", "", ""
		c.sentFinalMsg = false
		if at != "" {
			c.lastActiveAt = at
		}
	case "USER_INPUT":
		c.status, c.endedAt, c.reason = "running", "", ""
		c.sentFinalMsg = false
		if at != "" {
			c.lastActiveAt = at
		}
		c.addUserText(rec.Content, at)
	case "PLANNER_RESPONSE":
		c.seenPlanner = true
		c.sentFinalMsg = false
		if at != "" {
			c.lastActiveAt = at
		}
		c.pending = nil
		stepTotal := rec.TotalTokens
		if stepTotal <= 0 {
			stepTotal = rec.InputTokens + rec.OutputTokens + rec.CacheReadTokens
		}
		if rec.InputTokens > 0 {
			c.inputTokens += rec.InputTokens
		}
		if rec.OutputTokens > 0 {
			c.outputTokens += rec.OutputTokens
		}
		if rec.CacheReadTokens > 0 {
			c.cacheReadTokens += rec.CacheReadTokens
		}
		if stepTotal > 0 {
			c.totalTokens += stepTotal
		}
		if rec.InputTokens > 0 || rec.OutputTokens > 0 || rec.CacheReadTokens > 0 || rec.ThinkingTokens > 0 || stepTotal > 0 {
			u := pyjson.NewObject()
			if rec.InputTokens > 0 {
				u.Set("input_tokens", rec.InputTokens)
			}
			if rec.OutputTokens > 0 {
				u.Set("output_tokens", rec.OutputTokens)
			}
			if stepTotal > 0 {
				u.Set("total_tokens", stepTotal)
			}
			if rec.CacheReadTokens > 0 {
				u.Set("cache_read_input_tokens", rec.CacheReadTokens)
			}
			if rec.ThinkingTokens > 0 {
				u.Set("reasoning_tokens", rec.ThinkingTokens)
			}
			c.b.handleEvents([]*pyjson.Object{usageEvent(u)}, at, "stdout")
		}
		if strings.TrimSpace(rec.Thinking) != "" {
			c.addReasoningText(rec.Thinking, at)
		}
		if strings.TrimSpace(rec.Content) != "" {
			c.addAssistantText(rec.Content, at)
			c.lastMessage = rec.Content
			if line := lastLine(rec.Content, maxTaskText); line != "" {
				c.last = line
			}
		}
		for i, tc := range rec.ToolCalls {
			name := tc.Name
			if name == "" {
				name = "tool"
			}
			id := fmt.Sprintf("agy-step-%d-%d", rec.StepIndex, i)
			argsObj := agyUnquoteArgs(tc.Args)
			c.b.addToolCall(pyjson.NewObject("id", id, "name", name, "input", argsObj, "status", "running",
				"at", at, "source", "stdout"))
			c.pending = append(c.pending, agyPendingTool{id: id, name: name})
			c.last = agyToolPreview(name, argsObj)
		}
		stUpper := strings.ToUpper(strings.TrimSpace(rec.Status))
		switch {
		case agyIsErrorStepStatus(rec.Status) || strings.TrimSpace(rec.Error) != "":
			errMsg := strings.TrimSpace(rec.Error)
			if errMsg != "" {
				c.b.addError(errMsg, at, "stdout")
			}
			c.status, c.endedAt, c.reason = "failed", at, errMsg
		case stUpper == "DONE" && len(rec.ToolCalls) == 0 && strings.TrimSpace(rec.Content) != "" && len(c.pendingBg) == 0:
			c.status, c.endedAt, c.reason = "completed", at, ""
		default:
			c.status, c.endedAt, c.reason = "running", "", ""
		}
	case "GENERIC":
		sameStepTerminal := false
		if strings.EqualFold(strings.TrimSpace(rec.Status), "RUNNING") {
			if m := agyBgTaskStartRe.FindStringSubmatch(rec.Content); m != nil {
				if bgID := strings.TrimRight(strings.TrimSpace(m[1]), ".,;"); bgID != "" {
					if cm := agyTaskIDConvRe.FindStringSubmatch(bgID); cm != nil && (c.convID == "" || cm[1] == c.convID) {
						if c.pendingBg == nil {
							c.pendingBg = map[string]bool{}
						}
						c.pendingBg[bgID] = true
						if c.pendingBgByStep == nil {
							c.pendingBgByStep = map[int64]string{}
						}
						c.pendingBgByStep[rec.StepIndex] = bgID
					}
				}
			}
		} else if len(c.pendingBgByStep) > 0 {
			if norm := agyNormalizeTaskStatus(rec.Status); norm != "" && !taskRunning(norm) {
				if bgID, ok := c.pendingBgByStep[rec.StepIndex]; ok {
					c.clearPendingBg(bgID)
					sameStepTerminal = true
				}
			}
		}
		if len(c.pendingBg) > 0 {
			for _, m := range agyTaskFinishedRe.FindAllStringSubmatch(rec.Content, -1) {
				if bgID := strings.TrimSpace(m[1]); bgID != "" {
					c.clearPendingBg(bgID)
				}
			}
			for _, m := range agyTaskCancelledRe.FindAllStringSubmatch(rec.Content, -1) {
				if bgID := strings.TrimSpace(m[1]); bgID != "" {
					c.clearPendingBg(bgID)
				}
			}
			if mtID := matchGroup(agyManageTaskIDRe, rec.Content); mtID != "" {
				if norm := agyNormalizeTaskStatus(matchGroup(agyManageStatusRe, rec.Content)); norm != "" && !taskRunning(norm) {
					c.clearPendingBg(mtID)
				}
			}
		}
		if sameStepTerminal || len(c.pending) == 0 {
			return
		}
		p := c.pending[0]
		c.pending = c.pending[1:]
		output, code := agyOutputHeader(cleanOutput(rec.Content))
		failed := strings.EqualFold(strings.TrimSpace(rec.Status), "ERROR") || code > 0 || strings.TrimSpace(rec.Error) != ""
		if code > 0 {
			output = strings.TrimLeft(strings.TrimRight(output, "\n")+"\nexit code "+strconv.Itoa(code), "\n")
		}
		if errMsg := strings.TrimSpace(rec.Error); errMsg != "" && !strings.Contains(output, errMsg) {
			output = strings.TrimSpace(output + "\n" + errMsg)
		}
		resStatus := "ok"
		if failed {
			resStatus = "error"
		}
		c.b.addToolResult(pyjson.NewObject("id", p.id, "name", p.name, "output", truncate(output, codexChildOutputChars),
			"status", resStatus, "at", at))
		if strings.EqualFold(p.name, "send_message") && !failed {
			c.sentFinalMsg = true
		}
	case "ERROR_MESSAGE", "ERROR", "EXECUTION_ERROR", "FAILED":
		errMsg := strings.TrimSpace(rec.Error)
		if errMsg == "" {
			errMsg = strings.TrimSpace(rec.Content)
		}
		if errMsg != "" {
			c.b.addError(errMsg, at, "stdout")
		}
		c.status, c.endedAt, c.reason = "failed", at, errMsg
	default:
		if agyIsErrorStepStatus(rec.Status) || strings.TrimSpace(rec.Error) != "" {
			errMsg := strings.TrimSpace(rec.Error)
			if errMsg == "" {
				errMsg = strings.TrimSpace(rec.Content)
			}
			if errMsg != "" {
				c.b.addError(errMsg, at, "stdout")
			}
			c.status, c.endedAt, c.reason = "failed", at, errMsg
		}
	}
}

// agyEffectiveStatus reconciles a sub-agent's on-disk status with whether its
// parent `agy` process is still alive (analogous to codexEffectiveStatus).
// Sub-agents run inside the parent `agy` process, so one still showing
// "running" after the parent exits — or last active before the current turn
// started — was stopped with the parent.
func agyEffectiveStatus(status, lastAt string, alive bool, turnAt time.Time) (string, string) {
	if status != "" && status != "running" {
		return status, ""
	}
	if !alive {
		return "stopped", "interrupted"
	}
	if !turnAt.IsZero() && lastAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, lastAt); err == nil && t.Before(turnAt.Add(-5*time.Second)) {
			return "stopped", "interrupted"
		}
	}
	return "running", ""
}
