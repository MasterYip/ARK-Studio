// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// DeepSeek Harness (`@deepseek-ai/dsh-headless`) `--json` NDJSON event parser.
// Verified against `@deepseek-ai/dsh-headless/src/json-stream.ts` and
// `src/index.ts`:
//
//   session     {sessionId, cwd}
//   status      {phase: turn_start|step_start|step_end|turn_end, turn, step?, usage?, reason?}
//   thinking    {text}
//   text        {text, truncated?}
//   tool_call   {callId, tool, input}
//   tool_result {callId, status: completed|error, result, error?: {name, code, reason?}}
//   error       {message}
//   final       {sessionId, reason: TurnEndReason|string|null, text}
//
// Legacy plain-text DSH runs (without `--json`) emit plain assistant stdout
// lines and `dsh: reasoning:` / `dsh: <kind>: <text>` stderr lines.  Any
// non-JSON stdout line falls through to the legacy path unchanged.

import (
	"regexp"
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// dshTranscriptState tracks DSH `--json` stream state within transcriptBuilder.
type dshTranscriptState struct {
	open          *pyjson.Object            // current open assistant message from `text` event(s)
	lastText      string                    // accumulated text of the latest committed assistant message in this turn
	lastTruncated bool                      // whether the latest `text` event was truncated at 8 KiB
	jobs          map[string]*pyjson.Object // DSH background job tasks by jobId (T-0821)
	agentNames    map[string]string         // DSH subagent childId -> catalog name (T-0831)
	agentChildIDs map[string]string         // DSH subagent catalog name -> childId (T-0831)
	agentSettled  map[string]dshSubagentEnd // DSH subagent settlement by childId/name (T-0831)
}

var (
	dshBrokenRe       = regexp.MustCompile(`^\{\s*"type"\s*:\s*"(?:tool_result|tool_call|text|thinking|final|error|status|session|job|subagent)"`)
	dshBrokenCallIDRe = regexp.MustCompile(`"callId"\s*:\s*"([^"]{1,200})"`)
	dshAgentRowRe     = regexp.MustCompile(`^(\S+)\s+\[([^\]]+)\]\s*(?:[—–-]\s*(.*))?$`)
)

func dshToolKey(callID string) any {
	if callID == "" {
		return nil
	}
	return "dsh-" + callID
}

// DSH `subagent` returns immediately after accepting a child. Since T-0831
// the stream bridge forwards the parent Session's durable lifecycle facts:
// `subagent/catalog` (childId <-> name/label), the Cordis `subagent/end`
// settlement edge, and the parent `subagent-settled` user message. Keep the
// child's task record on the subagent tool item so the sidebar/activity/busy
// counters report running children and settle them as soon as DSH reports the
// finish; `list_agents` snapshots (`<name> [running|inactive] — <desc>`) remain
// a fallback for transcripts produced by older bridges.

func dshSubagentName(it *pyjson.Object) string {
	if it == nil {
		return ""
	}
	if task, _ := it.Value("task").(*pyjson.Object); task != nil {
		if id := strOr(task.Value("id")); strings.HasPrefix(id, "dsh-agent:") {
			return strings.TrimPrefix(id, "dsh-agent:")
		}
	}
	if in, _ := it.Value("input").(*pyjson.Object); in != nil {
		return pytext.Strip(firstString(in, "name", "Name"))
	}
	return ""
}

func dshEnsureSubagentTask(it *pyjson.Object, name string, at any) *pyjson.Object {
	if it == nil {
		return nil
	}
	if name == "" {
		name = strOr(it.Value("id"))
	}
	task, _ := it.Value("task").(*pyjson.Object)
	if task == nil {
		task = pyjson.NewObject("id", "dsh-agent:"+name, "type", "agent")
		it.Set("task", task)
	}
	if strOr(task.Value("id")) == "" && name != "" {
		task.Set("id", "dsh-agent:"+name)
	}
	if strOr(task.Value("type")) == "" {
		task.Set("type", "agent")
	}
	if strOr(task.Value("status")) == "" {
		task.Set("status", "running")
	}
	if at != nil && !task.Has("started_at") {
		task.Set("started_at", at)
	}
	return task
}

func (b *transcriptBuilder) dshSubagentStarted(item *pyjson.Object, callID string, input any, at any) {
	if item == nil {
		return
	}
	name := ""
	desc := ""
	if in, _ := input.(*pyjson.Object); in != nil {
		name = pytext.Strip(firstString(in, "name", "Name"))
		desc = pytext.Strip(firstString(in, "description", "Description"))
	}
	if name == "" {
		name = callID
	}
	task := dshEnsureSubagentTask(item, name, at)
	if task != nil {
		task.Set("status", "running")
		if desc != "" && !task.Has("description") {
			task.Set("description", truncate(desc, maxTaskText))
		}
	}
}

func (b *transcriptBuilder) dshSubagentResult(item *pyjson.Object, output string, at any) {
	if item == nil || item.Value("status") == "error" {
		return
	}
	task := dshEnsureSubagentTask(item, "", at)
	if task == nil {
		return
	}
	line := strings.TrimSpace(output)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	const receipt = "started subagent "
	if len(line) > len(receipt) && strings.EqualFold(line[:len(receipt)], receipt) {
		if name := strings.TrimSpace(line[len(receipt):]); name != "" && !strings.ContainsAny(name, " \t") {
			task.Set("id", "dsh-agent:"+name)
		}
	}
	if task.Has("ended_at") && !taskRunning(strOr(task.Value("status"))) {
		// The settlement arrived before this (duplicated/replayed) start receipt.
		return
	}
	if name := dshSubagentNameFromTask(task); name != "" {
		if cid := b.dsh.agentChildIDs[name]; cid != "" {
			task.Set("child_id", cid)
		}
		if end, ok := b.dshAgentSettledFor("", name); ok {
			b.dshApplySubagentEnd(task, end)
			b.childEvents++
			return
		}
	}
	task.Set("status", "running")
	if at != nil && !task.Has("started_at") {
		task.Set("started_at", at)
	}
}

func (b *transcriptBuilder) dshApplyAgentList(output string, at any) {
	rows := map[string]string{}
	parsed, total := 0, 0
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		total++
		m := dshAgentRowRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		parsed++
		rows[strings.TrimSpace(m[1])] = pytext.Lower(strings.TrimSpace(m[2]))
	}
	if parsed == 0 || parsed != total {
		return
	}
	_, hasRoot := rows["lead"]
	for _, it := range b.items {
		if it == nil || it.Value("type") != "tool" || pytext.Lower(strOr(it.Value("name"))) != "subagent" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil {
			continue
		}
		name := dshSubagentName(it)
		if name == "" {
			continue
		}
		st, ok := rows[name]
		if !ok {
			if hasRoot {
				task.Set("status", "inactive").Set("ended_at", at)
			}
			continue
		}
		if st == "running" {
			task.Set("status", "running")
			task.Delete("ended_at")
		} else {
			task.Set("status", "inactive").Set("ended_at", at)
		}
	}
}

// DSH background jobs (T-0821): the stream bridge forwards `job/registered`
// and `job/settled` session events for jobs started with run_in_background (or
// promoted from a foreground call).  Keep one task record per job on its
// starting tool item (or a hidden task item when that call is not in the
// transcript window), so Busy counts verified running jobs only and settles
// them when DSH reports the terminal status.

func dshJobTaskType(kind string) string {
	k := pytext.Lower(strings.TrimSpace(kind))
	if strings.Contains(k, "agent") {
		return "agent"
	}
	return "command"
}

func (b *transcriptBuilder) dshJobToolItem(obj *pyjson.Object) *pyjson.Object {
	toolCall, _ := obj.Value("toolCall").(*pyjson.Object)
	if toolCall == nil {
		return nil
	}
	for _, key := range []string{"callId", "rootCallId"} {
		if id := firstString(toolCall, key); id != "" {
			if item := b.tools[strOr(dshToolKey(id))]; item != nil {
				return item
			}
		}
	}
	return nil
}

func (b *transcriptBuilder) dshJobTaskFor(jobID string, item *pyjson.Object) *pyjson.Object {
	if task := b.dsh.jobs[jobID]; task != nil {
		return task
	}
	if item != nil {
		if task, _ := item.Value("task").(*pyjson.Object); task != nil {
			return task
		}
	}
	return nil
}

func (b *transcriptBuilder) dshJobRegistered(obj *pyjson.Object, at any) {
	jobID := firstString(obj, "jobId", "id")
	if jobID == "" {
		return
	}
	kind := firstString(obj, "kind")
	item := b.dshJobToolItem(obj)
	var task *pyjson.Object
	if item != nil {
		task, _ = item.Value("task").(*pyjson.Object)
	}
	if task == nil {
		task = pyjson.NewObject("id", jobID, "type", dshJobTaskType(kind), "background", true,
			"status", "running", "started_at", at)
		if item != nil {
			item.Set("task", task)
		} else {
			item = pyjson.NewObject("id", b.nextID("k"), "type", "task", "task", task, "at", at, "source", "stdout")
			b.items = append(b.items, item)
		}
	}
	task.Set("id", jobID)
	task.Set("type", dshJobTaskType(kind))
	task.Set("background", true)
	task.Set("status", "running")
	task.Delete("ended_at")
	task.Delete("exit_code")
	if at != nil && !task.Has("started_at") {
		task.Set("started_at", at)
	}
	desc := ""
	if item != nil {
		if in, _ := item.Value("input").(*pyjson.Object); in != nil {
			desc = firstString(in, "description", "Description")
		}
	}
	if desc == "" {
		desc = firstString(obj, "label")
	}
	if desc != "" {
		task.Set("description", truncate(desc, maxTaskText))
	}
	if b.tasks == nil {
		b.tasks = map[string]*pyjson.Object{}
	}
	b.tasks[jobID] = task
	if b.dsh.jobs == nil {
		b.dsh.jobs = map[string]*pyjson.Object{}
	}
	b.dsh.jobs[jobID] = task
	b.childEvents++
}

func (b *transcriptBuilder) dshJobSettled(obj *pyjson.Object, at any) {
	jobID := firstString(obj, "jobId", "id")
	if jobID == "" {
		return
	}
	task := b.dshJobTaskFor(jobID, b.dshJobToolItem(obj))
	if task == nil {
		return
	}
	status := pytext.Lower(firstString(obj, "status"))
	switch status {
	case "completed", "failed", "killed", "stopped":
	default:
		status = "completed"
	}
	task.Set("status", status)
	task.Set("background", true)
	if at != nil {
		task.Set("ended_at", at)
	}
	if detail := firstString(obj, "detail"); detail != "" {
		task.Set("summary", truncate(detail, maxTaskText))
		if m := exitCodeRe.FindStringSubmatch(detail); m != nil {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				task.Set("exit_code", n)
			}
		}
	}
	if cause := firstString(obj, "cause"); cause != "" {
		task.Set("cause", cause)
	}
	if b.dsh.jobs == nil {
		b.dsh.jobs = map[string]*pyjson.Object{}
	}
	b.dsh.jobs[jobID] = task
	b.childEvents++
}

// dshSettleRunningJobs settles every still-running DSH job task when a new
// `session` event opens a fresh DSH process: jobs are process-local and do not
// survive a bridge restart.
func (b *transcriptBuilder) dshSettleRunningJobs(at any) {
	for _, task := range b.dsh.jobs {
		if task == nil || !taskRunning(strOr(task.Value("status"))) {
			continue
		}
		task.Set("status", "stopped")
		if at != nil && !task.Has("ended_at") {
			task.Set("ended_at", at)
		}
		b.childEvents++
	}
}

// dshUsage maps DSH `status` (`step_end`) camelCase usage counters onto ARK's
// standard usage keys.
func dshUsage(u *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	for _, k := range [][2]string{
		{"inputTokens", "input_tokens"},
		{"input_tokens", "input_tokens"},
		{"outputTokens", "output_tokens"},
		{"output_tokens", "output_tokens"},
		{"totalTokens", "total_tokens"},
		{"total_tokens", "total_tokens"},
		{"cacheReadTokens", "cache_read_input_tokens"},
		{"cache_read_input_tokens", "cache_read_input_tokens"},
		{"reasoningTokens", "reasoning_tokens"},
		{"reasoning_tokens", "reasoning_tokens"},
	} {
		if out.Has(k[1]) {
			continue
		}
		if n, ok := pyIntValue(u.Value(k[0])); ok && n >= 0 {
			out.Set(k[1], n)
		}
	}
	if !out.Has("total_tokens") && (out.Has("input_tokens") || out.Has("output_tokens")) {
		in, _ := out.Value("input_tokens").(int64)
		o, _ := out.Value("output_tokens").(int64)
		out.Set("total_tokens", in+o)
	}
	return out
}

// dshToolErrorText formats durable `tool_result.error` ({name, code, reason?, message?}).
func dshToolErrorText(e *pyjson.Object) string {
	code := pytext.Strip(strOr(e.Value("code")))
	msg := pytext.Strip(strOr(or(e.Value("reason"), e.Value("message"))))
	name := pytext.Strip(strOr(e.Value("name")))
	switch {
	case code != "" && msg != "":
		return code + ": " + msg
	case msg != "":
		if name != "" && !strings.HasPrefix(msg, name) {
			return name + ": " + msg
		}
		return msg
	case code != "":
		return code
	default:
		return name
	}
}

func dshCanonicalError(text string) string {
	s := pytext.Strip(text)
	if strings.HasPrefix(strings.ToLower(s), "dsh:") {
		s = pytext.Strip(s[4:])
	}
	return s
}

func (b *transcriptBuilder) dshErrorAlreadyShown(text string) bool {
	want := dshCanonicalError(text)
	if want == "" {
		return true
	}
	for i := len(b.items) - 1; i >= 0; i-- {
		it := b.items[i]
		if it.Value("type") == "error" {
			if dshCanonicalError(strOr(it.Value("text"))) == want {
				return true
			}
			break
		}
		if it.Value("type") == "message" || it.Value("type") == "tool" {
			break
		}
	}
	return false
}

func (b *transcriptBuilder) dshErrorOnce(text string, at any, source string) {
	text = pytext.Strip(text)
	if text == "" || b.dshErrorAlreadyShown(text) {
		return
	}
	b.addError(text, at, source)
}

func (b *transcriptBuilder) dshResetOpen() {
	b.dsh.open = nil
	b.dsh.lastText = ""
	b.dsh.lastTruncated = false
}

// dshText appends a committed `text` block to the open assistant message (or
// starts one when none is open).
func (b *transcriptBuilder) dshText(text string, truncated bool, at any) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return
	}
	if open := b.dsh.open; open != nil && b.openAssistant == open {
		joined := strOr(open.Value("text")) + text
		open.Set("text", truncate(joined, maxTextChars))
		b.dsh.lastText += text
		b.dsh.lastTruncated = b.dsh.lastTruncated || truncated
		b.markForkPoint(open)
		return
	}
	if pytext.Strip(text) == "" {
		return
	}
	item := pyjson.NewObject("id", b.nextID("m"), "type", "message", "role", "assistant",
		"text", truncate(strings.TrimLeft(text, "\n"), maxTextChars), "at", at, "markdown", true, "source", "stdout")
	b.items = append(b.items, item)
	b.markForkPoint(item)
	b.openAssistant, b.dsh.open = item, item
	b.dsh.lastText = text
	b.dsh.lastTruncated = truncated
}

// dshEventLine handles one DSH `--json` stdout event line; returns false for
// non-JSON / legacy plain-text lines so they fall through unchanged.
func (b *transcriptBuilder) dshEventLine(line string, at any) bool {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return false
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		if !dshBrokenRe.MatchString(text) {
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		if m := dshBrokenCallIDRe.FindStringSubmatch(text); m != nil {
			if tool := b.tools["dsh-"+m[1]]; tool != nil && tool.Value("status") == "running" &&
				strings.Contains(text, `"tool_result"`) {
				tool.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
			}
		}
		return true
	}
	return b.dshEventObj(obj, at)
}

func (b *transcriptBuilder) dshEventObj(obj *pyjson.Object, at any) bool {
	inDSHTurn := b.turnHarness == "dsh" || (b.turnHarness == "" && b.dshMode)
	switch pytext.Lower(strOr(obj.Value("type"))) {
	case "session":
		if !obj.Has("sessionId") && !(inDSHTurn && (obj.Has("cwd") || pyjson.Truthy(obj.Value("truncated")))) {
			return false
		}
		if b.seenDsh {
			b.dshSettleRunningJobs(at)
			b.dshSettleRunningSubagents(at, "stopped")
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshResetOpen()
		b.openAssistant = nil
		return true
	case "status":
		if !obj.Has("phase") {
			if pyjson.Truthy(obj.Value("truncated")) && (inDSHTurn || b.seenDsh) {
				b.seenDsh = true
				b.turnHarness = "dsh"
				return true
			}
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		switch pytext.Lower(pytext.Strip(strOr(obj.Value("phase")))) {
		case "turn_start", "step_start":
			b.dshResetOpen()
			b.openAssistant = nil
		case "step_end":
			if u, ok := obj.Value("usage").(*pyjson.Object); ok {
				if n := dshUsage(u); n.Len() > 0 && pyjson.Truthy(n.Value("total_tokens")) {
					b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
				}
			}
		}
		return true
	case "thinking":
		if !obj.Has("text") || !inDSHTurn {
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshResetOpen()
		if txt := pytext.Strip(strOr(obj.Value("text"))); txt != "" {
			b.addNotice(txt, at, "reasoning", "stdout")
		}
		return true
	case "text":
		if obj.Has("role") || obj.Has("message") || obj.Has("uuid") || obj.Has("session_id") {
			return false
		}
		if !obj.Has("text") {
			if !pyjson.Truthy(obj.Value("truncated")) {
				return false
			}
			b.seenDsh = true
			b.turnHarness = "dsh"
			placeholder := "(output too long; see the raw log)"
			if open := b.dsh.open; open != nil && b.openAssistant == open {
				b.dshText("\n"+placeholder, true, at)
			} else {
				b.dshText(placeholder, true, at)
			}
			return true
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshText(strOr(obj.Value("text")), pyjson.Truthy(obj.Value("truncated")), at)
		return true
	case "tool_call":
		if !obj.Has("callId") {
			if !pyjson.Truthy(obj.Value("truncated")) || obj.Has("id") || obj.Has("name") || obj.Has("tool_call_id") {
				return false
			}
			b.seenDsh = true
			b.turnHarness = "dsh"
			b.dshResetOpen()
			b.addNotice("(tool call too long; see the raw log)", at, "info", "stdout")
			return true
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshResetOpen()
		name := strOr(or(obj.Value("tool"), obj.Value("name")))
		if name == "" {
			name = "tool"
		}
		callID := strOr(or(obj.Value("callId"), obj.Value("id")))
		input := safeJSON(obj.Value("input"))
		if !obj.Has("input") && pyjson.Truthy(obj.Value("truncated")) {
			input = "(input too long; see the raw log)"
		}
		if item := b.addToolCall(pyjson.NewObject("id", dshToolKey(callID), "name", name,
			"input", input, "status", "running", "at", at, "source", "stdout")); strings.EqualFold(name, "subagent") {
			b.dshSubagentStarted(item, callID, input, at)
		}
		return true
	case "tool_result":
		if !obj.Has("callId") {
			if obj.Has("tool_id") || obj.Has("id") || obj.Has("tool_use_id") || obj.Has("tool_call_id") {
				return false
			}
			if pyjson.Truthy(obj.Value("truncated")) {
				b.seenDsh = true
				b.turnHarness = "dsh"
				b.dshResetOpen()
				b.openAssistant = nil
				for i := len(b.items) - 1; i >= 0; i-- {
					c := b.items[i]
					if c.Value("type") == "tool" && c.Value("status") == "running" && strings.HasPrefix(strOr(c.Value("id")), "dsh-") {
						c.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
						return true
					}
				}
				b.addNotice("(tool result too long; see the raw log)", at, "info", "stdout")
				return true
			}
			if !inDSHTurn || !obj.Has("result") {
				return false
			}
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshResetOpen()
		callID := strOr(or(obj.Value("callId"), obj.Value("id")))
		status := toolStatus(obj.Value("status"), "ok")
		output := cleanOutput(formatValue(obj.Value("result")))
		if output == "" && pyjson.Truthy(obj.Value("truncated")) {
			output = "(output too long; see the raw log)"
		}
		if e, ok := obj.Value("error").(*pyjson.Object); ok && e.Len() > 0 {
			status = "error"
			if msg := dshToolErrorText(e); msg != "" && !strings.Contains(output, msg) {
				output = strings.TrimSpace(output + "\n" + msg)
			}
		} else if msg := pytext.Strip(strOr(obj.Value("error"))); msg != "" {
			status = "error"
			if !strings.Contains(output, msg) {
				output = strings.TrimSpace(output + "\n" + msg)
			}
		}
		b.addToolResult(pyjson.NewObject("id", dshToolKey(callID), "name", obj.Value("tool"),
			"output", output, "status", status, "at", at))
		if callID != "" {
			if item := b.tools[strOr(dshToolKey(callID))]; item != nil {
				switch pytext.Lower(strOr(item.Value("name"))) {
				case "subagent":
					b.dshSubagentResult(item, output, at)
				case "list_agents":
					b.dshApplyAgentList(output, at)
				}
			}
		}
		return true
	case "subagent":
		phase := pytext.Lower(pytext.Strip(firstString(obj, "phase")))
		childID := pytext.Strip(firstString(obj, "childId", "child_id", "id"))
		name := pytext.Strip(firstString(obj, "name"))
		if childID == "" && name == "" {
			if pyjson.Truthy(obj.Value("truncated")) && (inDSHTurn || b.seenDsh) {
				b.seenDsh = true
				b.turnHarness = "dsh"
				return true
			}
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		switch phase {
		case "registered":
			b.dshSubagentRegistered(obj)
		case "started":
			b.dshSubagentStartedEvent(obj, at)
		case "settled":
			b.dshSubagentSettled(obj, at)
		}
		return true
	case "job":
		if jobID := firstString(obj, "jobId", "id"); jobID != "" {
			b.seenDsh = true
			b.turnHarness = "dsh"
			switch pytext.Lower(firstString(obj, "phase")) {
			case "registered":
				b.dshJobRegistered(obj, at)
			case "settled":
				b.dshJobSettled(obj, at)
			}
			return true
		}
		if pyjson.Truthy(obj.Value("truncated")) && (inDSHTurn || b.seenDsh) {
			b.seenDsh = true
			b.turnHarness = "dsh"
			return true
		}
		return false
	case "error":
		if obj.Has("severity") || obj.Has("will_retry") || !inDSHTurn {
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshResetOpen()
		msg := pytext.Strip(strOr(or(obj.Value("message"), obj.Value("text"))))
		if msg != "" {
			b.dshErrorOnce(msg, at, "stdout")
		}
		return true
	case "final":
		if !obj.Has("sessionId") && !obj.Has("reason") && !obj.Has("text") {
			if pyjson.Truthy(obj.Value("truncated")) {
				b.seenDsh = true
				b.turnHarness = "dsh"
				b.openAssistant = nil
				b.dshResetOpen()
				b.dshSettleRunningSubagents(at, "inactive")
				return true
			}
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
		b.dshSettleRunningSubagents(at, "inactive")
		finalText := strings.ReplaceAll(strOr(obj.Value("text")), "\r\n", "\n")
		trimmedFinal := pytext.Strip(finalText)
		trimmedLast := pytext.Strip(b.dsh.lastText)
		if trimmedFinal != "" {
			if open := b.dsh.open; open != nil && b.openAssistant == open {
				if trimmedFinal == trimmedLast {
					// Already emitted verbatim by `text`; avoid duplicate assistant message.
				} else if b.dsh.lastTruncated || (trimmedLast != "" && strings.HasPrefix(finalText, b.dsh.lastText)) {
					// `text` was truncated at 8 KiB while `final.text` is lossless: replace in place.
					open.Set("text", truncate(strings.TrimLeft(finalText, "\n"), maxTextChars))
					b.markForkPoint(open)
				} else {
					b.openAssistant = nil
					b.dshText(finalText, false, at)
				}
			} else if trimmedFinal != trimmedLast {
				b.dshText(finalText, false, at)
			}
		}
		if outcome, reason := dshFinalOutcome(obj); outcome == "error" && reason != "interrupted" {
			b.dshErrorOnce(reason, at, "stdout")
		}
		b.openAssistant = nil
		b.dshResetOpen()
		return true
	}
	return false
}

// dshStderr handles a DSH stderr line while keeping 100% compatibility with
// legacy plain-text `dsh: reasoning:` and `dsh: <kind>: <text>` lines.
func (b *transcriptBuilder) dshStderr(line string, at any, reasoningStream *bool) {
	if reMatches(reasoningMarkerRe, line) {
		*reasoningStream = true
		return
	}
	if *reasoningStream {
		m, s, ok := reSearch(dshEventRe, line)
		if ok && !reasoningTypes[pytext.Lower(reGroup(m, s, 1))] {
			*reasoningStream = false
		} else {
			b.addNotice(line, at, "reasoning", "stderr")
			return
		}
	}
	if b.dshErrorAlreadyShown(line) {
		return
	}
	b.addError(line, at, "stderr")
}
