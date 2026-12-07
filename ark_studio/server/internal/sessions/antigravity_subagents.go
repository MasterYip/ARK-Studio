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
	"regexp"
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
	Status, Reason, Model         string
	StartedAt, EndedAt, LastAt    string
	Last, LastMessage             string
	InputTokens                   int64
	OutputTokens                  int64
	CacheReadTokens               int64
	TotalTokens                   int64
}

// agyChild is the incrementally parsed transcript.jsonl of one sub-agent.
type agyChild struct {
	mu     sync.Mutex
	tail   rolloutTail
	convID string

	status, reason, model      string // running | completed | failed | stopped ("" before first step)
	startedAt, endedAt, lastAt string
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
	c.startedAt, c.endedAt, c.lastAt = "", "", ""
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
		c.reset(prompt)
	}
	lines, reset := c.tail.read()
	if reset {
		c.reset(prompt)
	}
	for _, raw := range lines {
		c.consume(raw)
	}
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
	case "USER_INPUT":
		c.status, c.endedAt, c.reason = "running", "", ""
		c.sentFinalMsg = false
		c.addUserText(rec.Content, at)
	case "PLANNER_RESPONSE":
		c.seenPlanner = true
		c.sentFinalMsg = false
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

// ------------------------------------------------------------ parent index

// agyParentSubagentEntry is one invoke_subagent launch recovered from the
// parent conversation's on-disk transcript.jsonl (needed because `agy acp`
// omits rawOutput/content on invoke_subagent tool_call_update notifications).
type agyParentSubagentEntry struct {
	Role           string
	TypeName       string
	Prompt         string
	ConversationID string
	LogURI         string
	CreatedAt      string
	CompletedAt    string
	StepIndex      int64
}

// agySubagentResolveSlack tolerates parallel invoke_subagent batches where
// earlier calls start 30-120s+ before agy flushes the batch's step_update events.
const agySubagentResolveSlack = 3 * time.Minute

var (
	agyActiveSubagentCountRe = regexp.MustCompile(`(?i)You have (\d+) active subagent`)
	agyKilledRolesRe         = regexp.MustCompile(`(?im)^Killed roles:\s*(.+)$`)
)

func agyEntryEffectiveTime(e agyParentSubagentEntry) (time.Time, bool) {
	tCreated, okC := agyParseTime(e.CreatedAt)
	tDone, okD := agyParseTime(e.CompletedAt)
	switch {
	case okC && okD:
		if tDone.After(tCreated) {
			return tDone, true
		}
		return tCreated, true
	case okD:
		return tDone, true
	case okC:
		return tCreated, true
	default:
		return time.Time{}, false
	}
}

// agyParseManageSubagentsList extracts subagent rows from manage_subagents(Action="list")
// output and reports whether the snapshot is authoritative/complete (i.e. not truncated
// and matches any declared active count).
func agyParseManageSubagentsList(text string) ([]*pyjson.Object, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.Contains(trimmed, "<truncated") || strings.Contains(trimmed, "The tool's output was truncated") {
		return nil, false
	}
	raw := agyExtractJSONArray(trimmed)
	rows := make([]*pyjson.Object, 0, len(raw))
	for _, r := range raw {
		if elem, ok := r.(*pyjson.Object); ok {
			rows = append(rows, elem)
		}
	}
	if m := agyActiveSubagentCountRe.FindStringSubmatch(trimmed); m != nil {
		if expected, err := strconv.Atoi(m[1]); err == nil {
			return rows, len(rows) == expected
		}
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return rows, true
	}
	return rows, false
}

func agyExtractKilledRoles(text string) []string {
	m := agyKilledRolesRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	parts := strings.Split(m[1], ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if r := strings.TrimSpace(p); r != "" {
			out = append(out, r)
		}
	}
	return out
}

type agyManagedSubagentState struct {
	Status     string // running | completed | failed | stopped
	Detail     string // stateDetail / error message
	LastAt     string // lastStepTime or tool result CreatedAt
	LogURI     string // transcript / log_uri if reported
	ObservedAt string // tool result CreatedAt when manage_subagents ran
}

type agyParentPending struct {
	name     string
	role     string
	typeName string
	prompt   string
	action   string
	killIDs  []string
}

type agyParentIndex struct {
	mu      sync.Mutex
	tail    rolloutTail
	pending []agyParentPending
	entries []agyParentSubagentEntry
	seenIDs map[string]bool
	states  map[string]agyManagedSubagentState
}

var agyParentIndexes rolloutCache[agyParentIndex]

func agyParentIndexFor(path string) *agyParentIndex {
	return agyParentIndexes.get(path, func() *agyParentIndex {
		return &agyParentIndex{
			tail:    rolloutTail{path: path},
			seenIDs: map[string]bool{},
			states:  map[string]agyManagedSubagentState{},
		}
	})
}

func (idx *agyParentIndex) sync() {
	lines, reset := idx.tail.read()
	if reset {
		idx.pending = nil
		idx.entries = nil
		idx.seenIDs = map[string]bool{}
		idx.states = map[string]agyManagedSubagentState{}
	}
	if idx.states == nil {
		idx.states = map[string]agyManagedSubagentState{}
	}
	for _, raw := range lines {
		var rec agyTranscriptStep
		if json.Unmarshal(raw, &rec) != nil {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(rec.Type)) {
		case "PLANNER_RESPONSE":
			idx.pending = nil
			for _, tc := range rec.ToolCalls {
				args := agyUnquoteArgs(tc.Args)
				action := ""
				var killIDs []string
				if strings.EqualFold(tc.Name, "manage_subagents") {
					action = strings.ToLower(firstString(args, "Action", "action"))
					killIDs = agyParamStrings(args, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId")
				}
				idx.pending = append(idx.pending, agyParentPending{
					name:     tc.Name,
					role:     firstString(args, "Role", "role", "description"),
					typeName: firstString(args, "TypeName", "type_name", "subagent_type"),
					prompt:   firstString(args, "Prompt", "prompt", "initial_prompt"),
					action:   action,
					killIDs:  killIDs,
				})
			}
		case "GENERIC":
			looksSub := strings.Contains(rec.Content, `"conversationId"`) && strings.Contains(rec.Content, `"logAbsoluteUri"`)
			var p agyParentPending
			hasPending := len(idx.pending) > 0
			if looksSub {
				matchedIdx := -1
				for i, cand := range idx.pending {
					if strings.EqualFold(cand.name, "invoke_subagent") {
						matchedIdx = i
						break
					}
				}
				if matchedIdx >= 0 {
					p = idx.pending[matchedIdx]
					idx.pending = append(idx.pending[:matchedIdx], idx.pending[matchedIdx+1:]...)
				} else {
					hasPending = false
				}
			} else if hasPending {
				matchedIdx := -1
				for i, cand := range idx.pending {
					if !strings.EqualFold(cand.name, "invoke_subagent") {
						matchedIdx = i
						break
					}
				}
				if matchedIdx < 0 {
					matchedIdx = 0
				}
				p = idx.pending[matchedIdx]
				idx.pending = append(idx.pending[:matchedIdx], idx.pending[matchedIdx+1:]...)
			}
			isSub := strings.EqualFold(p.name, "invoke_subagent") || looksSub
			if isSub {
				saInfo := agyACPSubagentInfo(nil, nil, rec.Content)
				if saInfo == nil {
					continue
				}
				list, _ := saInfo.Value("subagents").([]any)
				for _, item := range list {
					sa, ok := item.(*pyjson.Object)
					if !ok {
						continue
					}
					cid := strOr(sa.Value("conversation_id"))
					uri := strOr(sa.Value("log_uri"))
					if cid == "" && uri == "" {
						continue
					}
					if cid != "" && idx.seenIDs[cid] {
						continue
					}
					if cid != "" {
						idx.seenIDs[cid] = true
					}
					idx.entries = append(idx.entries, agyParentSubagentEntry{
						Role:           p.role,
						TypeName:       p.typeName,
						Prompt:         p.prompt,
						ConversationID: cid,
						LogURI:         uri,
						CreatedAt:      rec.CreatedAt,
						CompletedAt:    matchGroup(agyCompletedAtRe, rec.Content),
						StepIndex:      rec.StepIndex,
					})
				}
				continue
			}
			isManage := strings.EqualFold(p.name, "manage_subagents") ||
				(!hasPending && strings.Contains(rec.Content, `"conversationId"`) && strings.Contains(rec.Content, `"state"`))
			if !isManage || agyIsErrorStepStatus(rec.Status) {
				continue
			}
			switch p.action {
			case "kill":
				for _, cid := range p.killIDs {
					idx.states[cid] = agyManagedSubagentState{
						Status:     "stopped",
						Detail:     "killed",
						LastAt:     rec.CreatedAt,
						ObservedAt: rec.CreatedAt,
					}
				}
			case "kill_all":
				for _, e := range idx.entries {
					if e.ConversationID == "" {
						continue
					}
					if prev, ok := idx.states[e.ConversationID]; !ok || prev.Status == "" || prev.Status == "running" {
						idx.states[e.ConversationID] = agyManagedSubagentState{
							Status:     "stopped",
							Detail:     "killed",
							LastAt:     rec.CreatedAt,
							ObservedAt: rec.CreatedAt,
						}
					}
				}
			default: // "list" or ""
				rows, complete := agyParseManageSubagentsList(rec.Content)
				if !complete && len(rows) == 0 {
					for _, rawElem := range agyExtractJSONArray(rec.Content) {
						if elem, ok := rawElem.(*pyjson.Object); ok {
							rows = append(rows, elem)
						}
					}
				}
				present := make(map[string]bool, len(rows))
				for _, elem := range rows {
					cid := firstString(elem, "conversationId", "conversation_id", "id")
					st := agyMapManageSubagentState(firstString(elem, "state", "status"))
					if cid != "" {
						present[cid] = true
					}
					if cid == "" || st == "" {
						continue
					}
					detail := firstString(elem, "stateDetail", "state_detail", "error")
					lastAt := firstString(elem, "lastStepTime", "last_step_time")
					uri := firstString(elem, "transcript", "log_uri", "logAbsoluteUri")
					idx.states[cid] = agyManagedSubagentState{
						Status:     st,
						Detail:     detail,
						LastAt:     firstNonEmpty(lastAt, rec.CreatedAt),
						LogURI:     uri,
						ObservedAt: rec.CreatedAt,
					}
				}
				if complete {
					for _, e := range idx.entries {
						if e.ConversationID == "" || present[e.ConversationID] {
							continue
						}
						if prev, ok := idx.states[e.ConversationID]; !ok || prev.Status == "" || prev.Status == "running" {
							idx.states[e.ConversationID] = agyManagedSubagentState{
								Status:     "stopped",
								Detail:     "not_active",
								LastAt:     rec.CreatedAt,
								ObservedAt: rec.CreatedAt,
							}
						}
					}
				}
			}
		}
	}
}

func agyParentManagedStates(parentConvID, geminiDir string) map[string]agyManagedSubagentState {
	if parentConvID == "" {
		return nil
	}
	if geminiDir == "" {
		geminiDir = agyGeminiDir()
	}
	path := agyParentTranscriptPath(geminiDir, parentConvID)
	if path == "" {
		return nil
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	idx := agyParentIndexFor(path)
	idx.mu.Lock()
	idx.sync()
	var out map[string]agyManagedSubagentState
	if len(idx.states) > 0 {
		out = make(map[string]agyManagedSubagentState, len(idx.states))
		for k, v := range idx.states {
			out[k] = v
		}
	}
	idx.mu.Unlock()
	return out
}

func agyMergeManagedStates(dst, src map[string]agyManagedSubagentState) {
	for cid, ms := range src {
		if cid == "" || ms.Status == "" {
			continue
		}
		cur, exists := dst[cid]
		if !exists {
			dst[cid] = ms
			continue
		}
		tNew, okNew := agyParseTime(firstNonEmpty(ms.ObservedAt, ms.LastAt))
		tCur, okCur := agyParseTime(firstNonEmpty(cur.ObservedAt, cur.LastAt))
		replace := false
		switch {
		case okNew && okCur:
			if tNew.After(tCur) {
				replace = true
			} else if tNew.Equal(tCur) && cur.Status == "running" && ms.Status != "running" {
				replace = true
			}
		case !okCur && okNew:
			replace = true
		case cur.Status == "running" && ms.Status != "running":
			replace = true
		}
		if replace {
			if ms.LogURI == "" {
				ms.LogURI = cur.LogURI
			}
			dst[cid] = ms
		} else if cur.LogURI == "" && ms.LogURI != "" {
			cur.LogURI = ms.LogURI
			dst[cid] = cur
		}
	}
}

func agyManagedStatesFromItems(items []*pyjson.Object) map[string]agyManagedSubagentState {
	out := map[string]agyManagedSubagentState{}
	var seenOrder []string
	seen := map[string]bool{}
	for _, it := range items {
		if it == nil || it.Value("type") != "tool" {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		if name == "invoke_subagent" {
			if ref, ok := antigravityChildRef(PlatformAntigravity, it); ok && ref.convID != "" && !seen[ref.convID] {
				seen[ref.convID] = true
				seenOrder = append(seenOrder, ref.convID)
			}
			continue
		}
		if name != "manage_subagents" || strOr(it.Value("status")) == "error" {
			continue
		}
		in := objOr(it.Value("input"))
		action := pytext.Lower(firstString(in, "Action", "action"))
		at := strOr(or(it.Value("completed_at"), it.Value("at")))
		switch action {
		case "kill":
			for _, cid := range agyParamStrings(in, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId") {
				out[cid] = agyManagedSubagentState{
					Status:     "stopped",
					Detail:     "killed",
					LastAt:     at,
					ObservedAt: at,
				}
			}
		case "kill_all":
			for _, cid := range seenOrder {
				if prev, ok := out[cid]; !ok || prev.Status == "" || prev.Status == "running" {
					out[cid] = agyManagedSubagentState{
						Status:     "stopped",
						Detail:     "killed",
						LastAt:     at,
						ObservedAt: at,
					}
				}
			}
		case "list", "":
			outText := strOr(it.Value("output"))
			rows, complete := agyParseManageSubagentsList(outText)
			if !complete && len(rows) == 0 {
				for _, rawElem := range agyExtractJSONArray(outText) {
					if elem, ok := rawElem.(*pyjson.Object); ok {
						rows = append(rows, elem)
					}
				}
			}
			present := make(map[string]bool, len(rows))
			for _, elem := range rows {
				cid := firstString(elem, "conversationId", "conversation_id", "id")
				st := agyMapManageSubagentState(firstString(elem, "state", "status"))
				if cid != "" {
					present[cid] = true
				}
				if cid == "" || st == "" {
					continue
				}
				detail := firstString(elem, "stateDetail", "state_detail", "error")
				lastAt := firstString(elem, "lastStepTime", "last_step_time")
				uri := firstString(elem, "transcript", "log_uri", "logAbsoluteUri")
				out[cid] = agyManagedSubagentState{
					Status:     st,
					Detail:     detail,
					LastAt:     firstNonEmpty(lastAt, at),
					LogURI:     uri,
					ObservedAt: at,
				}
			}
			if complete {
				for _, cid := range seenOrder {
					if present[cid] {
						continue
					}
					if prev, ok := out[cid]; !ok || prev.Status == "" || prev.Status == "running" {
						out[cid] = agyManagedSubagentState{
							Status:     "stopped",
							Detail:     "not_active",
							LastAt:     at,
							ObservedAt: at,
						}
					}
				}
			}
		}
	}
	return out
}

func agyChildNewerThanManaged(childLastAt string, ms agyManagedSubagentState) bool {
	ct, okC := agyParseTime(childLastAt)
	mt, okM := agyParseTime(firstNonEmpty(ms.ObservedAt, ms.LastAt))
	return okC && okM && ct.After(mt.Add(time.Second))
}

func agyApplyManagedState(cst *agyChildState, ms agyManagedSubagentState) {
	if ms.Status == "" || ms.Status == "running" {
		return
	}
	if cst.Status != "" && cst.Status != "running" {
		return
	}
	if agyChildNewerThanManaged(cst.LastAt, ms) {
		return
	}
	cst.Status = ms.Status
	if cst.EndedAt == "" {
		cst.EndedAt = firstNonEmpty(ms.LastAt, ms.ObservedAt, cst.LastAt)
	}
	if ms.Detail != "" {
		if cst.Reason == "" {
			cst.Reason = ms.Detail
		}
		if ms.Status == "failed" || cst.Last == "" {
			cst.Last = ms.Detail
		}
	}
}

func agyPromptMatch(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n > 120 {
		n = 120
	}
	return a[:n] == b[:n]
}

// agyResolveParentSubagent finds the child conversation_id and log_uri of an
// invoke_subagent call from the parent conversation's disk transcript.jsonl.
func agyResolveParentSubagent(parentConvID, geminiDir string, args *pyjson.Object, used map[string]bool) (agyParentSubagentEntry, bool) {
	return agyResolveParentSubagentSince(parentConvID, geminiDir, args, used, time.Time{})
}

// agyResolveParentSubagentSince resolves an invoke_subagent call against the
// parent conversation's disk transcript, scanning newest-first, skipping used
// conversation IDs, respecting minCreatedAt when non-zero, and never falling
// back to a TypeName-only match (which would hijack historical subagents).
func agyResolveParentSubagentSince(parentConvID, geminiDir string, args *pyjson.Object, used map[string]bool, minCreatedAt time.Time) (agyParentSubagentEntry, bool) {
	if parentConvID == "" {
		return agyParentSubagentEntry{}, false
	}
	if geminiDir == "" {
		geminiDir = agyGeminiDir()
	}
	path := agyParentTranscriptPath(geminiDir, parentConvID)
	if path == "" {
		return agyParentSubagentEntry{}, false
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return agyParentSubagentEntry{}, false
	}
	idx := agyParentIndexFor(path)
	idx.mu.Lock()
	idx.sync()
	entries := append([]agyParentSubagentEntry(nil), idx.entries...)
	idx.mu.Unlock()
	if len(entries) == 0 {
		return agyParentSubagentEntry{}, false
	}
	role := firstString(args, "Role", "role", "description")
	typeName := firstString(args, "TypeName", "type_name", "subagent_type")
	prompt := firstString(args, "Prompt", "prompt", "initial_prompt")
	avail := func(e agyParentSubagentEntry) bool {
		if e.ConversationID != "" && used[e.ConversationID] {
			return false
		}
		if !minCreatedAt.IsZero() {
			if ts, ok := agyEntryEffectiveTime(e); ok && ts.Before(minCreatedAt) {
				return false
			}
		}
		return true
	}
	// Pass 1: Role + TypeName + Prompt prefix match (newest-first).
	if role != "" && prompt != "" {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if avail(e) && e.Role == role && (typeName == "" || e.TypeName == "" || e.TypeName == typeName) && agyPromptMatch(e.Prompt, prompt) {
				return e, true
			}
		}
	}
	// Pass 2: Role + TypeName match (newest-first, respecting minCreatedAt),
	// only when at least one side has no prompt so we never override an explicit
	// prompt mismatch.
	if role != "" {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if avail(e) && e.Role == role && (typeName == "" || e.TypeName == "" || e.TypeName == typeName) && (prompt == "" || e.Prompt == "") {
				return e, true
			}
		}
	}
	// Pass 3: Prompt prefix match alone (newest-first).
	if prompt != "" {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if avail(e) && agyPromptMatch(e.Prompt, prompt) {
				return e, true
			}
		}
	}
	return agyParentSubagentEntry{}, false
}

// agyConvFromToolID extracts the parent conversation_id from "agy-<convID>-<step>"
// or "agy-<convID>-r<epoch>-<step>".
func agyConvFromToolID(id string) string {
	if !strings.HasPrefix(id, "agy-") {
		return ""
	}
	rest := strings.TrimPrefix(id, "agy-")
	last := strings.LastIndexByte(rest, '-')
	if last <= 0 {
		return ""
	}
	cand := rest[:last]
	if i := strings.LastIndex(cand, "-r"); i > 0 && i+2 < len(cand) {
		allDigits := true
		for _, ch := range cand[i+2:] {
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			cand = cand[:i]
		}
	}
	if nativeIDRe.MatchString(cand) {
		return cand
	}
	return ""
}

// ------------------------------------------------------------ AgentTranscript

// agyChildRef identifies an Antigravity sub-agent from its invoke_subagent call.
type agyChildRef struct {
	convID string
	logURI string
}

// antigravityChildRef extracts the sub-agent reference of an invoke_subagent
// call in an Antigravity session's transcript.
func antigravityChildRef(platform string, call *pyjson.Object) (agyChildRef, bool) {
	if pytext.Lower(platform) != PlatformAntigravity || call == nil {
		return agyChildRef{}, false
	}
	name := pytext.Lower(strOr(call.Value("name")))
	task, _ := call.Value("task").(*pyjson.Object)
	isSubagent := name == "invoke_subagent" || name == "subagents" || (task != nil && pytext.Lower(strOr(task.Value("type"))) == "agent")
	if !isSubagent {
		return agyChildRef{}, false
	}
	input := objOr(call.Value("input"))
	convID := strOr(input.Value("conversation_id"))
	if convID == "" && task != nil {
		if tid := strOr(task.Value("id")); nativeIDRe.MatchString(tid) && !strings.HasPrefix(tid, "agy-") {
			convID = tid
		}
	}
	logURI := strOr(input.Value("log_uri"))
	if logURI == "" && task != nil {
		logURI = strOr(task.Value("log_uri"))
	}
	return agyChildRef{convID: convID, logURI: logURI}, true
}

func (m *Manager) antigravityProcessAlive(s *Session) (bool, time.Time) {
	m.mu.Lock()
	p := s.proc
	acpSt := agyACPStateLocked(s)
	procStart := maxRFC3339Time(
		strOr(s.Meta.Value("started_at")),
		strOr(s.Meta.Value("continued_at")),
		strOr(s.Meta.Value("resumed_natively_at")),
	)
	m.mu.Unlock()
	if p == nil || !p.running() {
		return false, time.Time{}
	}
	// In ACP mode the server process stays alive across turn boundaries and
	// continues owning async sub-agents and daemon background tasks until the
	// process itself exits. Use process start time (not per-turn turnAt) as the
	// staleness floor so sub-agents spawned in turn N remain live in turn N+1.
	if acpSt != nil {
		if !procStart.IsZero() {
			return true, procStart
		}
		var at time.Time
		if v, ok := agyLive.Load(s); ok {
			st := v.(*agyLiveState)
			st.mu.Lock()
			if st.proc == p {
				at = st.turnAt
			}
			st.mu.Unlock()
		}
		return true, at
	}
	var at time.Time
	if v, ok := agyLive.Load(s); ok {
		st := v.(*agyLiveState)
		st.mu.Lock()
		if st.proc == p {
			at = st.turnAt
		}
		st.mu.Unlock()
	}
	if at.IsZero() {
		at = procStart
	}
	return true, at
}

// antigravityReconcileTranscript heals Antigravity invoke_subagent items in
// the cached transcript builder using the parent and child disk transcripts
// (fixes historical and ACP sessions where agy omitted rawOutput/subagent_info).
func (m *Manager) antigravityReconcileTranscript(s *Session, b *transcriptBuilder) bool {
	if s == nil || b == nil {
		return false
	}
	m.mu.Lock()
	parentConv := firstNonEmpty(strOr(s.Meta.Value("native_session_id")), s.antigravity.native, strOr(s.Meta.Value("native_id")))
	m.mu.Unlock()
	geminiDir := agyGeminiDir()
	alive, turnAt := m.antigravityProcessAlive(s)

	used := map[string]bool{}
	fallbackParentConv := parentConv
	for _, it := range b.items {
		if it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "invoke_subagent" {
			continue
		}
		if fallbackParentConv == "" {
			fallbackParentConv = agyConvFromToolID(strOr(it.Value("id")))
		}
		if ref, ok := antigravityChildRef(PlatformAntigravity, it); ok && ref.convID != "" {
			used[ref.convID] = true
		}
	}

	managed := agyManagedStatesFromItems(b.items)
	if pm := agyParentManagedStates(fallbackParentConv, geminiDir); len(pm) > 0 {
		agyMergeManagedStates(managed, pm)
	}
	// Track the latest authoritative 0-active manage_subagents(list) snapshot and
	// explicit "Killed roles:" notices so even subagents whose conversation_id could
	// not be resolved from disk never stay stuck as running after being killed/cleared.
	lastZeroListIdx := -1
	lastZeroListAt := ""
	killedRoleIdx := map[string]int{}
	killedRoleAt := map[string]string{}
	for idx, it := range b.items {
		if it == nil || it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "manage_subagents" || strOr(it.Value("status")) == "error" {
			continue
		}
		in := objOr(it.Value("input"))
		action := pytext.Lower(firstString(in, "Action", "action"))
		at := strOr(or(it.Value("completed_at"), it.Value("at")))
		outText := strOr(it.Value("output"))
		switch action {
		case "list", "":
			if rows, complete := agyParseManageSubagentsList(outText); complete && len(rows) == 0 {
				lastZeroListIdx = idx
				lastZeroListAt = at
			}
		case "kill":
			for _, role := range agyExtractKilledRoles(outText) {
				key := strings.ToLower(role)
				killedRoleIdx[key] = idx
				killedRoleAt[key] = at
			}
		case "kill_all":
			lastZeroListIdx = idx
			lastZeroListAt = at
		}
	}

	changed := false
	for idx, it := range b.items {
		if it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "invoke_subagent" {
			continue
		}
		input := objOr(it.Value("input"))
		task, _ := it.Value("task").(*pyjson.Object)
		ref, _ := antigravityChildRef(PlatformAntigravity, it)

		// 1. Recover missing conversation_id / log_uri from parent transcript.jsonl.
		if ref.convID == "" && ref.logURI == "" {
			pConv := parentConv
			if pConv == "" {
				pConv = agyConvFromToolID(strOr(it.Value("id")))
			}
			var minCreatedAt time.Time
			if alive {
				if callAt, ok := agyParseTime(strOr(it.Value("at"))); ok {
					minCreatedAt = callAt.Add(-agySubagentResolveSlack)
				}
			}
			if entry, ok := agyResolveParentSubagentSince(pConv, geminiDir, input, used, minCreatedAt); ok {
				ref.convID = entry.ConversationID
				ref.logURI = entry.LogURI
				if ref.convID != "" {
					used[ref.convID] = true
					input.Set("conversation_id", ref.convID)
					if task != nil {
						task.Set("id", ref.convID)
					}
					b.agyRememberSubagent(ref.convID, it, task)
				}
				if ref.logURI != "" {
					input.Set("log_uri", ref.logURI)
					if task != nil {
						task.Set("log_uri", ref.logURI)
					}
				}
				if entry.Role != "" && strOr(input.Value("description")) == "" {
					input.Set("description", truncate(entry.Role, maxTaskText)).Set("role", truncate(entry.Role, maxTaskText))
					if task != nil {
						task.Set("description", truncate(entry.Role, maxTaskText))
					}
				}
				if entry.TypeName != "" && strOr(input.Value("subagent_type")) == "" {
					input.Set("subagent_type", truncate(entry.TypeName, 80)).Set("type_name", truncate(entry.TypeName, 80))
					if task != nil {
						task.Set("subagent_type", truncate(entry.TypeName, 80))
					}
				}
				changed = true
			}
		}

		// 2. Reconcile status & metrics from child disk transcript + manage_subagents + kill map.
		if task == nil {
			continue
		}
		ms, hasManaged := managed[ref.convID]
		if hasManaged && ms.LogURI != "" && ref.logURI == "" {
			ref.logURI = ms.LogURI
			input.Set("log_uri", ms.LogURI)
			task.Set("log_uri", ms.LogURI)
			changed = true
		}
		curStatus := agyNormalizeStatus(strOr(task.Value("status")))
		curReason := pytext.Lower(strOr(task.Value("reason")))
		// Allow upgrading "stopped" (interrupted) back to "completed"/"failed"
		// when the child's disk transcript or manage_subagents reports a terminal result.
		if curStatus != "" && curStatus != "running" && !(curStatus == "stopped" && (curReason == "" || curReason == "interrupted")) {
			continue
		}
		// Check if manage_subagents killed this child before its conversation_id was known.
		if ref.convID != "" && b.agy.killed != nil {
			if killedAt, wasKilled := b.agy.killed[ref.convID]; wasKilled {
				if curStatus != "stopped" || curReason != "killed" {
					task.Set("status", "stopped").Set("reason", "killed")
					if killedAt != nil && !pyjson.Truthy(task.Value("ended_at")) {
						task.Set("ended_at", killedAt)
					}
					changed = true
				}
				continue
			}
		}
		if path := agyChildPath(ref.logURI, ref.convID); path != "" {
			c := agyChildFor(path, ref.convID)
			c.mu.Lock()
			c.sync(firstString(input, "prompt", "Prompt"))
			cst := c.state()
			c.mu.Unlock()
			if hasManaged {
				agyApplyManagedState(&cst, ms)
			}
			status, reason := agyEffectiveStatus(cst.Status, cst.LastAt, alive, turnAt)
			if reason == "" {
				reason = cst.Reason
			}
			if status != "" && status != curStatus {
				// Allow re-activating a stopped (interrupted) subagent back to
				// running only when the parent process is alive and the child
				// transcript has fresh activity newer than ended_at.
				if curStatus == "stopped" && status == "running" {
					canReactivate := false
					if alive && (curReason == "" || curReason == "interrupted") {
						if lastT, ok1 := agyParseTime(cst.LastAt); ok1 {
							endedAtStr := strOr(task.Value("ended_at"))
							if endedAtStr == "" {
								if !turnAt.IsZero() && lastT.After(turnAt) {
									canReactivate = true
								}
							} else if endT, ok2 := agyParseTime(endedAtStr); ok2 && lastT.After(endT) {
								canReactivate = true
							}
						}
					}
					if !canReactivate {
						continue
					}
				}
				task.Set("status", status)
				if status == "running" {
					task.Delete("ended_at")
					task.Delete("reason")
				} else {
					ended := cst.EndedAt
					if ended == "" {
						ended = cst.LastAt
					}
					if ended != "" {
						task.Set("ended_at", ended)
					}
					if reason != "" {
						task.Set("reason", reason)
					} else if status == "completed" {
						task.Delete("reason")
					}
				}
				changed = true
			}
			if cst.Model != "" && strOr(task.Value("model")) != cst.Model {
				task.Set("model", cst.Model)
				input.Set("model", cst.Model)
				changed = true
			}
			if cst.TotalTokens > 0 && intOr(task.Value("total_tokens"), 0) != cst.TotalTokens {
				task.Set("total_tokens", cst.TotalTokens)
				changed = true
			}
			if cst.Last != "" {
				last := truncate(cst.Last, maxTaskText)
				if strOr(task.Value("last")) != last {
					task.Set("last", last)
					changed = true
				}
			}
			if cst.LastMessage != "" {
				sum := codexSummary(cst.LastMessage)
				if strOr(task.Value("summary")) != sum {
					task.Set("summary", sum)
					changed = true
				}
			}
		} else if hasManaged && ms.Status != "" && ms.Status != "running" {
			if ms.Status != curStatus {
				task.Set("status", ms.Status)
				if ended := firstNonEmpty(ms.LastAt, ms.ObservedAt); ended != "" {
					task.Set("ended_at", ended)
				}
				if ms.Detail != "" {
					task.Set("reason", ms.Detail)
				} else if ms.Status == "completed" {
					task.Delete("reason")
				}
				changed = true
			}
			if ms.Detail != "" {
				last := truncate(ms.Detail, maxTaskText)
				if strOr(task.Value("last")) != last {
					task.Set("last", last)
					changed = true
				}
			}
		} else if curStatus == "running" {
			stale := !alive
			reason := "interrupted"
			endedAt := ""
			if !stale && !turnAt.IsZero() {
				if stAt := strOr(or(task.Value("started_at"), it.Value("at"))); stAt != "" {
					if t, err := time.Parse(time.RFC3339Nano, stAt); err == nil && t.Before(turnAt.Add(-5*time.Second)) {
						stale = true
					}
				}
			}
			if !stale && idx < lastZeroListIdx {
				stale = true
				reason = "not_active"
				endedAt = lastZeroListAt
			}
			if !stale {
				roleKey := strings.ToLower(firstString(input, "Role", "role", "description"))
				if roleKey != "" {
					if kIdx, ok := killedRoleIdx[roleKey]; ok && idx < kIdx {
						stale = true
						reason = "killed"
						endedAt = killedRoleAt[roleKey]
					}
				}
			}
			if stale {
				task.Set("status", "stopped").Set("reason", reason)
				if !pyjson.Truthy(task.Value("ended_at")) {
					if endedAt == "" {
						if !turnAt.IsZero() {
							endedAt = turnAt.UTC().Format(time.RFC3339Nano)
						} else {
							endedAt = firstNonEmpty(strOr(task.Value("started_at")), strOr(it.Value("at")), NowISO())
						}
					}
					if endedAt != "" {
						task.Set("ended_at", endedAt)
					}
				}
				changed = true
			}
		}
	}

	// 3. Reconcile Antigravity background command tasks against disk transcript
	// and live process state so finished or prior-process tasks never linger as running.
	if m.reconcileAgyBgTasks(b, geminiDir, parentConv, alive, turnAt) {
		changed = true
	}
	if changed {
		b.childEvents++
	}
	return changed
}

func agyMatchDiskTaskByDesc(task *pyjson.Object, diskTasks []agyBgTask) (agyBgTask, bool) {
	desc := strings.TrimSpace(strOr(task.Value("description")))
	if len(desc) < 12 {
		return agyBgTask{}, false
	}
	probe := desc
	if len(probe) > 64 {
		probe = probe[:64]
	}
	probe = strings.ToLower(probe)
	for i := len(diskTasks) - 1; i >= 0; i-- {
		dt := diskTasks[i]
		dDesc := strings.ToLower(strings.TrimSpace(dt.Description))
		if dDesc == "" {
			continue
		}
		if strings.Contains(dDesc, probe) || strings.Contains(probe, dDesc) {
			return dt, true
		}
	}
	return agyBgTask{}, false
}

func (m *Manager) reconcileAgyBgTasks(b *transcriptBuilder, geminiDir, parentConv string, alive bool, turnAt time.Time) bool {
	var running []*pyjson.Object
	for _, it := range b.items {
		typ := it.Value("type")
		if typ != "tool" && typ != "task" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil || !taskRunning(strOr(task.Value("status"))) {
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		if name == "invoke_subagent" {
			continue
		}
		kind := pytext.Lower(strOr(task.Value("type")))
		if kind == "agent" && name != "run_workflow" && name != "swarm" {
			continue
		}
		running = append(running, it)
	}
	if len(running) == 0 {
		return false
	}
	var diskTasks []agyBgTask
	var diskByID map[string]agyBgTask
	if parentConv != "" {
		if tasks := agyBgTasks(geminiDir, parentConv); len(tasks) > 0 {
			diskTasks = tasks
			diskByID = make(map[string]agyBgTask, len(tasks))
			for _, t := range tasks {
				if t.TaskID != "" {
					diskByID[t.TaskID] = t
				}
			}
		}
	}
	changed := false
	for _, it := range running {
		task, _ := it.Value("task").(*pyjson.Object)
		tid := strOr(task.Value("id"))
		dt, found := diskByID[tid]
		if !found && len(diskTasks) > 0 {
			dt, found = agyMatchDiskTaskByDesc(task, diskTasks)
			if found && dt.TaskID != "" && dt.TaskID != tid {
				if b.tasks != nil && b.tasks[tid] == task {
					delete(b.tasks, tid)
				}
				task.Set("id", dt.TaskID)
				if b.tasks == nil {
					b.tasks = map[string]*pyjson.Object{}
				}
				b.tasks[dt.TaskID] = task
				changed = true
			}
		}
		if found && !taskRunning(dt.Status) {
			task.Set("status", dt.Status)
			if dt.EndedAt != "" {
				task.Set("ended_at", dt.EndedAt)
			}
			if dt.ExitCode != nil {
				task.Set("exit_code", int64(*dt.ExitCode))
			}
			if dt.Summary != "" {
				task.Set("summary", truncate(dt.Summary, maxTaskText))
			}
			if dt.LastOutput != "" {
				task.Set("last", truncate(dt.LastOutput, maxTaskText))
			}
			changed = true
			continue
		}
		stale := !alive
		if !stale && !turnAt.IsZero() {
			if stAt := strOr(or(task.Value("started_at"), it.Value("at"))); stAt != "" {
				if t, err := time.Parse(time.RFC3339Nano, stAt); err == nil && t.Before(turnAt.Add(-5*time.Second)) {
					stale = true
				}
			}
		}
		if stale {
			task.Set("status", "stopped").Set("reason", "interrupted")
			changed = true
		}
	}
	if changed {
		b.childEvents++
	}
	return changed
}

// antigravityAgentTranscript is AgentTranscript for an Antigravity sub-agent:
// its own transcript.jsonl rendered incrementally.
func (m *Manager) antigravityAgentTranscript(s *Session, agent string, ref agyChildRef, call *pyjson.Object, o TranscriptOptions) (*pyjson.Object, error) {
	input := objOr(call.Value("input"))
	task, _ := call.Value("task").(*pyjson.Object)
	prompt := firstString(input, "prompt", "Prompt")
	alive, turnAt := m.antigravityProcessAlive(s)
	if ref.convID == "" && ref.logURI == "" {
		m.mu.Lock()
		parentConv := firstNonEmpty(strOr(s.Meta.Value("native_session_id")), s.antigravity.native, strOr(s.Meta.Value("native_id")))
		m.mu.Unlock()
		if parentConv == "" {
			parentConv = agyConvFromToolID(strOr(call.Value("id")))
		}
		var minCreatedAt time.Time
		if alive {
			if callAt, ok := agyParseTime(strOr(call.Value("at"))); ok {
				minCreatedAt = callAt.Add(-agySubagentResolveSlack)
			}
		}
		if entry, ok := agyResolveParentSubagentSince(parentConv, agyGeminiDir(), input, nil, minCreatedAt); ok {
			ref.convID = entry.ConversationID
			ref.logURI = entry.LogURI
		}
	}

	var data, found *pyjson.Object
	var st agyChildState
	status, reason := "", ""
	path := agyChildPath(ref.logURI, ref.convID)
	if path != "" {
		c := agyChildFor(path, ref.convID)
		c.mu.Lock()
		c.sync(prompt)
		st = c.state()
		status, reason = agyEffectiveStatus(st.Status, st.LastAt, alive, turnAt)
		// Respect terminal states already reconciled from manage_subagents (kill,
		// errored, idle->completed) while the parent process is still running.
		if status == "running" && task != nil {
			if ts := agyNormalizeStatus(strOr(task.Value("status"))); ts == "stopped" || ts == "failed" || ts == "completed" {
				r := strOr(task.Value("reason"))
				if ts == "failed" || ts == "completed" || r == "killed" {
					endedAt := strOr(task.Value("ended_at"))
					if !agyChildNewerThanManaged(st.LastAt, agyManagedSubagentState{Status: ts, LastAt: endedAt}) {
						status, reason = ts, r
					}
				}
			}
		}
		shown := "stopped"
		if status == "running" {
			shown = "running"
		}
		in := TranscriptInput{SessionID: s.ID, Status: shown, Platform: PlatformAntigravity}
		if c.lastObj == nil || c.lastKey != shown {
			c.lastObj, c.lastKey = c.b.finalize(in), shown
		}
		data = c.lastObj.Copy()
		if o.Item != "" && c.b.tools[o.Item] != nil {
			found = c.b.tools[o.Item].Copy()
			if urls := c.b.toolImages[o.Item]; len(urls) > 0 {
				list := make([]any, len(urls))
				for i, u := range urls {
					list[i] = u
				}
				found.Set("image_data", list)
			}
		}
		c.mu.Unlock()
	} else {
		if task != nil {
			st.Status = agyNormalizeStatus(strOr(task.Value("status")))
			st.LastMessage = strOr(task.Value("summary"))
			st.Reason = strOr(task.Value("reason"))
			st.Model = strOr(task.Value("model"))
		}
		status, reason = agyEffectiveStatus(st.Status, "", alive, turnAt)
		notice := "Antigravity's transcript file for this sub-agent is not on this server."
		shown := "stopped"
		if status == "running" {
			shown = "running"
			notice = "Waiting for Antigravity sub-agent transcript."
		}
		b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity, Prompt: prompt})
		data = b.finalize(TranscriptInput{SessionID: s.ID, Status: shown, Platform: PlatformAntigravity, Notice: notice})
	}
	if reason == "" {
		reason = st.Reason
	}
	agentTask := pyjson.NewObject()
	if task != nil {
		agentTask = task.Copy()
	}
	agentTask.Set("status", status)
	if reason != "" {
		agentTask.Set("reason", reason)
	}
	if st.EndedAt != "" && status != "running" {
		agentTask.Set("ended_at", st.EndedAt)
	}
	if st.Model != "" {
		agentTask.Set("model", st.Model)
	}
	if st.TotalTokens > 0 {
		agentTask.Set("total_tokens", st.TotalTokens)
	}
	if st.Last != "" {
		agentTask.Set("last", truncate(st.Last, maxTaskText))
	}
	if st.LastMessage != "" {
		agentTask.Set("summary", codexSummary(st.LastMessage))
	}
	model := st.Model
	if model == "" {
		model = strOr(input.Value("model"))
	}
	data.Set("signature", strOr(data.Value("signature"))+"|"+status+"|"+reason)
	data.Set("agent", pyjson.NewObject("id", agent, "name", call.Value("name"), "description", input.Value("description"),
		"subagent_type", input.Value("subagent_type"), "model", model, "status", status, "reason", reason,
		"conversation_id", ref.convID, "log_uri", ref.logURI, "task", agentTask, "output", lastChars(st.LastMessage, 4000)))
	return shapeTranscript(data, found, o), nil
}

// ------------------------------------------------------------ live watcher

type agyTrackedSubagent struct {
	CallID         string
	ConversationID string
	LogURI         string
	Role           string
	TypeName       string
	Prompt         string
	StartedAt      string
	Killed         bool
	Managed        agyManagedSubagentState
}

type agyLiveState struct {
	mu         sync.Mutex
	proc       *process
	turnAt     time.Time
	ended      bool
	watching   bool
	hasBgTools bool
	convID     string
	geminiDir  string
	agents     []*agyTrackedSubagent
	byCall     map[string]*agyTrackedSubagent
	byConv     map[string]*agyTrackedSubagent
	seen       map[string]string
}

var (
	agyLive sync.Map // *Session -> *agyLiveState
	// agyLiveEvery is how often a running Antigravity turn's sub-agents are polled.
	agyLiveEveryMu   sync.Mutex
	agyLiveEvery     = 3 * time.Second
	// agyRolloutSettle gives agy a brief moment to flush final sub-agent lines on exit.
	agyRolloutSettle = 250 * time.Millisecond
)

func getAgyLiveEvery() time.Duration {
	agyLiveEveryMu.Lock()
	defer agyLiveEveryMu.Unlock()
	return agyLiveEvery
}

func setAgyLiveEvery(d time.Duration) time.Duration {
	agyLiveEveryMu.Lock()
	defer agyLiveEveryMu.Unlock()
	old := agyLiveEvery
	agyLiveEvery = d
	return old
}

func agySubagentLine(a *agyTrackedSubagent, st agyChildState, status, reason, endedAt string, live bool) string {
	ev := map[string]any{
		"event":             "ark_agy_subagent",
		"call_id":           a.CallID,
		"conversation_id":   a.ConversationID,
		"log_uri":           a.LogURI,
		"role":              a.Role,
		"type_name":         a.TypeName,
		"model":             st.Model,
		"status":            status,
		"reason":            reason,
		"last":              st.Last,
		"summary":           codexSummary(st.LastMessage),
		"input_tokens":      st.InputTokens,
		"output_tokens":     st.OutputTokens,
		"cache_read_tokens": st.CacheReadTokens,
		"total_tokens":      st.TotalTokens,
		"started_at":        strOr(or(st.StartedAt, a.StartedAt)),
		"ended_at":          endedAt,
	}
	if live {
		ev["live"] = true
	}
	raw, _ := json.Marshal(ev)
	return string(raw)
}

func getAgyLiveState(s *Session, p *process) *agyLiveState {
	if v, ok := agyLive.Load(s); ok {
		st := v.(*agyLiveState)
		st.mu.Lock()
		same := st.proc == p && !st.ended
		st.mu.Unlock()
		if same {
			return st
		}
	}
	st := &agyLiveState{
		proc:   p,
		turnAt: time.Now(),
		byCall: map[string]*agyTrackedSubagent{},
		byConv: map[string]*agyTrackedSubagent{},
		seen:   map[string]string{},
	}
	agyLive.Store(s, st)
	return st
}

// observeAntigravityActivity inspects Antigravity stdout lines to track
// launched sub-agents and run a lightweight watcher that mirrors their disk
// transcript progress onto the session log while the turn runs.
func (m *Manager) observeAntigravityActivity(s *Session, line string) {
	if !strings.Contains(line, `"init"`) && !strings.Contains(line, `"invoke_subagent"`) &&
		!strings.Contains(line, `"subagent_info"`) && !strings.Contains(line, `"manage_subagents"`) &&
		!strings.Contains(line, `"run_command"`) && !strings.Contains(line, `"schedule"`) &&
		!strings.Contains(line, `"run_workflow"`) && !strings.Contains(line, `"swarm"`) &&
		!strings.Contains(line, `"manage_task"`) {
		return
	}
	m.mu.Lock()
	ours := strings.EqualFold(strOr(s.Meta.Value("platform")), PlatformAntigravity)
	p := s.proc
	m.mu.Unlock()
	if !ours {
		return
	}
	obj, ok := jsonLineObject(pytext.Strip(line))
	if !ok {
		return
	}
	switch pytext.Lower(strOr(obj.Value("event"))) {
	case "init":
		// Record turn start time and conversation id for sub-agent and background-task scans.
		st := getAgyLiveState(s, p)
		st.mu.Lock()
		if cid := strOr(obj.Value("conversation_id")); cid != "" {
			st.convID = cid
		}
		if st.geminiDir == "" {
			st.geminiDir = agyGeminiDir()
		}
		st.mu.Unlock()
	case "step_update":
		su, _ := obj.Value("step_update").(*pyjson.Object)
		if su == nil {
			return
		}
		stepType := pytext.Lower(strOr(su.Value("step_type")))
		info, _ := su.Value("tool_info").(*pyjson.Object)
		name := pytext.Lower(strOr(su.Value("tool_name")))
		if name == "" && info != nil {
			name = pytext.Lower(strOr(info.Value("name")))
		}
		state := pytext.Upper(strOr(su.Value("state")))

		isBgCapable := name == "run_command" || name == "schedule" || name == "run_workflow" || name == "swarm"
		if (isBgCapable && state != "ERROR") || (name == "manage_task" && (state == "ACTIVE" || state == "DONE")) {
			st := getAgyLiveState(s, p)
			st.mu.Lock()
			if isBgCapable {
				st.hasBgTools = true
			}
			if cid := strOr(su.Value("conversation_id")); cid != "" {
				st.convID = cid
			}
			if st.geminiDir == "" {
				st.geminiDir = agyGeminiDir()
			}
			convID, geminiDir := st.convID, st.geminiDir
			alive := st.proc != nil && st.proc.running() && !st.ended
			if convID != "" && (st.hasBgTools || len(st.agents) > 0) && !st.watching && alive {
				st.watching = true
				go m.watchAntigravitySubagents(s, st)
			}
			st.mu.Unlock()
			if name == "manage_task" && state == "DONE" && convID != "" && alive {
				go m.antigravityTasksScan(s, convID, geminiDir, true)
			}
			return
		}

		if stepType == "subagent" || name == "invoke_subagent" {
			sub, _ := su.Value("subagent_info").(*pyjson.Object)
			var list []any
			if sub != nil {
				list, _ = sub.Value("subagents").([]any)
			}
			if len(list) == 0 {
				// agy acp omits subagent_info/rawOutput on invoke_subagent; still
				// register the call from parameters so watchAntigravitySubagents
				// resolves its child conversation_id from parent transcript.jsonl.
				if state == "ERROR" {
					return
				}
				var params *pyjson.Object
				if info != nil {
					params, _ = info.Value("parameters").(*pyjson.Object)
				}
				list = []any{pyjson.NewObject(
					"role", firstString(params, "Role", "role", "description"),
					"type_name", firstString(params, "TypeName", "type_name", "subagent_type"),
					"initial_prompt", firstString(params, "Prompt", "prompt", "initial_prompt"),
				)}
			}
			conv := strOr(su.Value("conversation_id"))
			stepIdx, _ := pyIntValue(su.Value("step_index"))
			st := getAgyLiveState(s, p)
			st.mu.Lock()
			if conv != "" && st.convID == "" {
				st.convID = conv
			}
			if st.geminiDir == "" {
				st.geminiDir = agyGeminiDir()
			}
			startWatcher := false
			for i, raw := range list {
				sa, ok := raw.(*pyjson.Object)
				if !ok {
					continue
				}
				callID := agySubagentKey(conv, stepIdx, i)
				tr := st.byCall[callID]
				if tr == nil {
					tr = &agyTrackedSubagent{CallID: callID, StartedAt: NowISO()}
					st.byCall[callID] = tr
					st.agents = append(st.agents, tr)
				}
				if v := strOr(sa.Value("role")); v != "" {
					tr.Role = v
				}
				if v := strOr(sa.Value("type_name")); v != "" {
					tr.TypeName = v
				}
				if v := strOr(sa.Value("initial_prompt")); v != "" {
					tr.Prompt = v
				}
				if v := strOr(sa.Value("conversation_id")); v != "" {
					tr.ConversationID = v
					st.byConv[v] = tr
				}
				if v := strOr(sa.Value("log_uri")); v != "" {
					tr.LogURI = v
				}
				if state == "ERROR" {
					tr.Killed = true
				}
				if (tr.ConversationID != "" || tr.LogURI != "" || st.convID != "") && state != "ERROR" {
					startWatcher = true
				}
			}
			if startWatcher && !st.watching && st.proc != nil && st.proc.running() && !st.ended {
				st.watching = true
				go m.watchAntigravitySubagents(s, st)
			}
			st.mu.Unlock()
			return
		}

		if name == "manage_subagents" && state == "DONE" && info != nil {
			params, _ := info.Value("parameters").(*pyjson.Object)
			action := pytext.Lower(firstString(params, "Action", "action"))
			v, ok := agyLive.Load(s)
			if !ok {
				return
			}
			st := v.(*agyLiveState)
			st.mu.Lock()
			switch action {
			case "kill":
				for _, cid := range agyParamStrings(params, "ConversationIds", "conversation_ids", "conversationIds", "ConversationId", "conversation_id", "conversationId") {
					if tr := st.byConv[cid]; tr != nil {
						tr.Killed = true
					}
				}
			case "kill_all":
				for _, tr := range st.agents {
					tr.Killed = true
				}
			case "list":
				out, _ := agyToolOutput(info)
				nowAt := NowISO()
				for _, raw := range agyExtractJSONArray(out) {
					elem, ok := raw.(*pyjson.Object)
					if !ok {
						continue
					}
					cid := firstString(elem, "conversationId", "conversation_id", "id")
					if tr := st.byConv[cid]; tr != nil {
						if uri := firstString(elem, "transcript", "log_uri", "logAbsoluteUri"); uri != "" && tr.LogURI == "" {
							tr.LogURI = uri
						}
						if mapped := agyMapManageSubagentState(firstString(elem, "state", "status")); mapped != "" {
							tr.Managed = agyManagedSubagentState{
								Status:     mapped,
								Detail:     firstString(elem, "stateDetail", "state_detail", "error"),
								LastAt:     firstNonEmpty(firstString(elem, "lastStepTime", "last_step_time"), nowAt),
								LogURI:     tr.LogURI,
								ObservedAt: nowAt,
							}
						}
					}
				}
			}
			st.mu.Unlock()
		}
	}
}

func (m *Manager) watchAntigravitySubagents(s *Session, st *agyLiveState) {
	defer func() { _ = recover() }()
	tick := time.NewTicker(getAgyLiveEvery())
	defer tick.Stop()
	for range tick.C {
		alive, floor := m.antigravityProcessAlive(s)
		st.mu.Lock()
		if st.ended || st.proc == nil || !st.proc.running() || !alive || (len(st.agents) == 0 && !st.hasBgTools) {
			st.watching = false
			st.mu.Unlock()
			return
		}
		if floor.IsZero() {
			floor = st.turnAt
		}
		if len(st.agents) > 0 {
			m.antigravitySubagentsScanLocked(s, st, true, floor)
		}
		convID, geminiDir, hasBgTools := st.convID, st.geminiDir, st.hasBgTools
		st.mu.Unlock()
		if hasBgTools && convID != "" {
			m.antigravityTasksScan(s, convID, geminiDir, true)
		}
	}
}

// antigravityAfterACPTurn runs a live sub-agent and background-task scan when
// an ACP session/prompt turn completes while the ACP server process remains
// alive. Running async sub-agents and daemon tasks stay live across turn
// boundaries and are only settled to stopped/interrupted when the ACP process
// actually exits (via antigravityAfterTurn in process.go finish()).
func (m *Manager) antigravityAfterACPTurn(s *Session) {
	m.mu.Lock()
	ours := strings.EqualFold(strOr(s.Meta.Value("platform")), PlatformAntigravity)
	p := s.proc
	m.mu.Unlock()
	if !ours {
		return
	}
	if p == nil || !p.running() {
		m.antigravityAfterTurn(s)
		return
	}
	v, ok := agyLive.Load(s)
	if !ok {
		return
	}
	st := v.(*agyLiveState)
	_, floor := m.antigravityProcessAlive(s)
	st.mu.Lock()
	if st.ended || st.proc != p || !p.running() {
		st.mu.Unlock()
		return
	}
	if floor.IsZero() {
		floor = st.turnAt
	}
	hasAgents := len(st.agents) > 0
	hasBgTools := st.hasBgTools
	if hasAgents {
		m.antigravitySubagentsScanLocked(s, st, true, floor)
	}
	convID, geminiDir := st.convID, st.geminiDir
	if (hasAgents || (hasBgTools && convID != "")) && !st.watching && p.running() && !st.ended {
		st.watching = true
		go m.watchAntigravitySubagents(s, st)
	}
	st.mu.Unlock()
	if hasBgTools && convID != "" {
		m.antigravityTasksScan(s, convID, geminiDir, true)
	}
}

// antigravityAfterTurn runs a final sub-agent and background-task scan when an
// Antigravity turn ends (called from finish in process.go), settling any
// sub-agent or background task still marked running to "stopped" (interrupted).
func (m *Manager) antigravityAfterTurn(s *Session) {
	m.mu.Lock()
	ours := strings.EqualFold(strOr(s.Meta.Value("platform")), PlatformAntigravity)
	m.mu.Unlock()
	if !ours {
		return
	}
	v, ok := agyLive.Load(s)
	if !ok {
		return
	}
	st := v.(*agyLiveState)
	st.mu.Lock()
	st.ended = true
	hasAgents := len(st.agents) > 0
	convID, geminiDir := st.convID, st.geminiDir
	defer func() {
		st.mu.Unlock()
		agyLive.CompareAndDelete(s, st)
	}()
	if !hasAgents && convID == "" {
		return
	}
	if agyRolloutSettle > 0 {
		time.Sleep(agyRolloutSettle)
	}
	if hasAgents {
		m.antigravitySubagentsScanLocked(s, st, false, time.Time{})
	}
	if convID != "" {
		m.antigravityTasksScan(s, convID, geminiDir, false)
	}
}

// agyLiveSubagentIDs snapshots child conversation IDs already tracked by
// watchAntigravitySubagents for s without locking m.mu (preserving st.mu -> m.mu order).
func agyLiveSubagentIDs(s *Session) []string {
	if s == nil {
		return nil
	}
	v, ok := agyLive.Load(s)
	if !ok {
		return nil
	}
	lst := v.(*agyLiveState)
	lst.mu.Lock()
	defer lst.mu.Unlock()
	out := make([]string, 0, len(lst.agents)+len(lst.byConv))
	for _, a := range lst.agents {
		if a.ConversationID != "" {
			out = append(out, a.ConversationID)
		}
	}
	for cid := range lst.byConv {
		if cid != "" {
			out = append(out, cid)
		}
	}
	return out
}

func (m *Manager) recordAgyACPUsedSubagent(s *Session, cid string) {
	if m == nil || s == nil || cid == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if acpSt := agyACPStateLocked(s); acpSt != nil {
		agyACPToolMetaLocked(acpSt, "used_subagents").Set(cid, true)
	}
}

func (m *Manager) agyACPUsedSubagentIDs(s *Session) []string {
	if m == nil || s == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	acpSt := agyACPStateLocked(s)
	if acpSt == nil {
		return nil
	}
	usedObj, _ := acpSt.Value("used_subagents").(*pyjson.Object)
	if usedObj == nil {
		return nil
	}
	keys := usedObj.Keys()
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if pyjson.Truthy(usedObj.Value(k)) {
			out = append(out, k)
		}
	}
	return out
}

// antigravitySubagentsScanLocked reads each tracked sub-agent's disk
// transcript and appends an `ark_agy_subagent` line when its state changed
// (st.mu held).
func (m *Manager) antigravitySubagentsScanLocked(s *Session, st *agyLiveState, live bool, turnAt time.Time) {
	if st.seen == nil {
		st.seen = map[string]string{}
	}
	used := map[string]bool{}
	for _, a := range st.agents {
		if a.ConversationID != "" {
			used[a.ConversationID] = true
		}
	}
	for _, cid := range m.agyACPUsedSubagentIDs(s) {
		if cid != "" {
			used[cid] = true
		}
	}
	parentManaged := agyParentManagedStates(st.convID, st.geminiDir)
	for _, a := range st.agents {
		if a.ConversationID == "" && a.LogURI == "" && st.convID != "" {
			args := pyjson.NewObject("Role", a.Role, "TypeName", a.TypeName, "Prompt", a.Prompt)
			var minCreatedAt time.Time
			if live {
				if startedAt, ok := agyParseTime(a.StartedAt); ok {
					minCreatedAt = startedAt.Add(-agySubagentResolveSlack)
				}
			}
			if entry, ok := agyResolveParentSubagentSince(st.convID, st.geminiDir, args, used, minCreatedAt); ok {
				a.ConversationID = entry.ConversationID
				a.LogURI = entry.LogURI
				if a.ConversationID != "" {
					used[a.ConversationID] = true
					st.byConv[a.ConversationID] = a
					m.recordAgyACPUsedSubagent(s, a.ConversationID)
				}
			}
		}
		if a.ConversationID == "" && a.LogURI == "" {
			if live {
				continue
			}
			// Turn ended and no child transcript ever appeared: settle cleanly.
			line := agySubagentLine(a, agyChildState{}, "stopped", "interrupted", NowISO(), false)
			key := a.CallID
			if st.seen[key] != line {
				st.seen[key] = line
				m.appendEvent(s, "stdout", line, "")
			}
			continue
		}
		var cst agyChildState
		if path := agyChildPath(a.LogURI, a.ConversationID); path != "" {
			c := agyChildFor(path, a.ConversationID)
			c.mu.Lock()
			c.sync(a.Prompt)
			cst = c.state()
			c.mu.Unlock()
		}
		ms := a.Managed
		if pm, ok := parentManaged[a.ConversationID]; ok {
			merged := map[string]agyManagedSubagentState{}
			if ms.Status != "" {
				merged[a.ConversationID] = ms
			}
			agyMergeManagedStates(merged, map[string]agyManagedSubagentState{a.ConversationID: pm})
			ms = merged[a.ConversationID]
		}
		agyApplyManagedState(&cst, ms)
		var status, reason string
		if a.Killed && (cst.Status == "" || cst.Status == "running") {
			status, reason = "stopped", "killed"
		} else {
			status, reason = agyEffectiveStatus(cst.Status, cst.LastAt, live, turnAt)
			if reason == "" {
				reason = cst.Reason
			}
		}
		endedAt := cst.EndedAt
		if status != "running" && endedAt == "" {
			endedAt = cst.LastAt
		}
		line := agySubagentLine(a, cst, status, reason, endedAt, live)
		key := a.CallID
		if key == "" {
			key = a.ConversationID
		}
		var sig string
		if live {
			sig = fmt.Sprintf("live|%s|%s|%d|%d|%d|%d|%s|%s", status, cst.Model, cst.InputTokens, cst.OutputTokens, cst.CacheReadTokens, cst.TotalTokens, cst.Last, codexSummary(cst.LastMessage))
		} else {
			sig = line
		}
		if st.seen[key] == sig {
			continue
		}
		st.seen[key] = sig
		m.appendEvent(s, "stdout", line, "")
	}
}
