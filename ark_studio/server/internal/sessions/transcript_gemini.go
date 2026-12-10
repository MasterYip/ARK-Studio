// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Gemini CLI `--output-format stream-json` events (2026-11-27, checked
// against Gemini CLI 0.71).  ARK runs Gemini headless (gemini.go); every
// stdout line is one event:
//
//   init        {session_id, model}                    the native id (ops.go)
//   message     {role: user|assistant, content, delta} assistant text arrives
//                                                      in pieces (delta)
//   tool_use    {tool_name, tool_id, parameters}
//   tool_result {tool_id, status: success|error, output, error {type, message}}
//   error       {severity: warning|error, message}     not fatal
//   result      {status: success|error, error, stats}  the end of the turn
//
// The user message repeats the prompt ARK sent (with the session block):
// ARK shows the person's own message instead, so it is dropped.  Assistant
// pieces join into one Markdown message until a tool runs.  Tools keep
// Gemini's names (run_shell_command, read_file, replace, ...), the web UI
// sorts them by name.  stderr carries terminal warnings and stack dumps:
// noise is dropped, the rest shows as notices or errors (geminiStderrKind).

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

var (
	geminiBrokenRe   = regexp.MustCompile(`^\{\s*"type"\s*:\s*"(?:tool_result|tool_use|message)"`)
	geminiBrokenIDRe = regexp.MustCompile(`"tool_id"\s*:\s*"([^"]{1,200})"`)
)

// geminiText adds a piece of assistant text: it continues the open message.
func (b *transcriptBuilder) geminiText(text string, at any) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return
	}
	if open := b.geminiOpen; open != nil && b.openAssistant == open {
		open.Set("text", truncate(strOr(open.Value("text"))+text, maxTextChars))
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
	b.openAssistant, b.geminiOpen = item, item
}

func geminiToolKey(id string) any {
	if id == "" {
		return nil
	}
	return "gemini-" + id
}

// geminiUsage maps result stats onto the usage numbers.
func geminiUsage(stats *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	for _, k := range [][2]string{{"input_tokens", "input_tokens"}, {"output_tokens", "output_tokens"},
		{"total_tokens", "total_tokens"}, {"cached", "cache_read_input_tokens"}} {
		if n, ok := pyIntValue(stats.Value(k[0])); ok && n >= 0 {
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

// geminiErrorOnce adds an error unless it repeats the last one.
func (b *transcriptBuilder) geminiErrorOnce(text string, at any) {
	text = pytext.Strip(text)
	for i := len(b.items) - 1; i >= 0; i-- {
		it := b.items[i]
		if it.Value("type") == "error" {
			if pytext.Strip(strOr(it.Value("text"))) == text {
				return
			}
			break
		}
		if it.Value("type") == "message" || it.Value("type") == "tool" {
			break
		}
	}
	b.addError(text, at, "stdout")
}

func (b *transcriptBuilder) markGeminiTask(task *pyjson.Object) {
	if b == nil || task == nil {
		return
	}
	if b.geminiTasks == nil {
		b.geminiTasks = map[*pyjson.Object]bool{}
	}
	b.geminiTasks[task] = true
}

func (b *transcriptBuilder) isGeminiOwnedItem(it, task *pyjson.Object) bool {
	if task != nil && b.geminiTasks != nil && b.geminiTasks[task] {
		return true
	}
	if it != nil && strings.HasPrefix(strOr(it.Value("id")), "gemini-") {
		return true
	}
	return task != nil && strings.HasPrefix(strOr(task.Value("id")), "gemini-")
}

// geminiSettleTasks stops any still-running Gemini-owned sub-agent or
// background command tasks without affecting other harnesses.
func (b *transcriptBuilder) geminiSettleTasks(at any) {
	for _, it := range b.items {
		if it.Value("type") != "tool" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil || !taskRunning(strOr(task.Value("status"))) || !b.isGeminiOwnedItem(it, task) {
			continue
		}
		task.Set("status", "stopped")
		if at != nil && !pyjson.Truthy(task.Value("ended_at")) {
			task.Set("ended_at", at)
		}
		b.childEvents++
	}
}

// geminiEventLine handles one Gemini stream-json event; false when the line
// is not one.
func (b *transcriptBuilder) geminiEventLine(line string, at any) bool {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return false
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		if !geminiBrokenRe.MatchString(text) {
			return false
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		// Cut short by the log line limit: close the tool it belongs to.
		if m := geminiBrokenIDRe.FindStringSubmatch(text); m != nil {
			if tool := b.tools["gemini-"+m[1]]; tool != nil && tool.Value("status") == "running" &&
				strings.Contains(text, `"tool_result"`) {
				tool.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
			}
		}
		return true
	}
	return b.geminiEventObj(obj, at)
}

func (b *transcriptBuilder) geminiEventObj(obj *pyjson.Object, at any) bool {
	switch pytext.Lower(strOr(obj.Value("type"))) {
	case "init":
		if obj.Has("uuid") || obj.Has("subtype") || (!obj.Has("session_id") && !obj.Has("model")) {
			return false
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		return true
	case "message":
		if obj.Has("message") || !obj.Has("content") {
			return false
		}
		content, isStr := obj.Value("content").(string)
		if !isStr {
			return false
		}
		if !obj.Has("delta") && !obj.Has("timestamp") && b.turnHarness != "gemini" && !(b.turnHarness == "" && b.geminiMode) {
			return false
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		if pytext.Lower(strOr(obj.Value("role"))) == "user" {
			b.geminiOpen = nil
			return true
		}
		b.geminiText(content, at)
		return true
	case "tool_use":
		if !obj.Has("tool_id") && !(obj.Has("tool_name") && obj.Has("parameters")) {
			return false
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		name := strOr(or(obj.Value("tool_name"), obj.Value("name")))
		if name == "" {
			name = "tool"
		}
		rawID := strOr(obj.Value("tool_id"))
		toolID := geminiToolKey(rawID)
		params := safeJSON(obj.Value("parameters"))
		tool := b.addToolCall(pyjson.NewObject("id", toolID, "name", name,
			"input", params, "status", "running", "at", at, "source", "stdout"))
		lowerName := pytext.Lower(name)
		inObj, _ := params.(*pyjson.Object)
		if geminiSubagentTools[lowerName] {
			tid := strOr(or(toolID, tool.Value("id")))
			desc := firstNonEmpty(firstString(inObj, "description", "objective", "query", "prompt", "agent_name"), name)
			task := pyjson.NewObject("id", tid, "type", "agent", "background", false, "status", "running",
				"description", truncate(firstLineOf(desc), maxTaskText), "subagent_type", name, "started_at", at)
			tool.Set("task", task)
			b.markGeminiTask(task)
			if b.tasks == nil {
				b.tasks = map[string]*pyjson.Object{}
			}
			b.tasks[tid] = task
			b.childEvents++
		} else if lowerName == "run_shell_command" && inObj != nil && pyjson.Truthy(inObj.Value("is_background")) {
			tid := strOr(or(toolID, tool.Value("id")))
			desc := firstNonEmpty(firstString(inObj, "description", "command"), name)
			task := pyjson.NewObject("id", tid, "type", "command", "background", true, "status", "running",
				"description", truncate(firstLineOf(desc), maxTaskText), "started_at", at)
			tool.Set("task", task)
			b.markGeminiTask(task)
			if b.tasks == nil {
				b.tasks = map[string]*pyjson.Object{}
			}
			b.tasks[tid] = task
			b.childEvents++
		}
		return true
	case "tool_result":
		if !obj.Has("tool_id") {
			if obj.Has("callId") || obj.Has("id") || obj.Has("tool_use_id") || obj.Has("tool_call_id") ||
				!obj.Has("output") || (b.turnHarness != "gemini" && !(b.turnHarness == "" && b.geminiMode)) {
				return false
			}
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		status := "ok"
		output := cleanOutput(strOr(obj.Value("output")))
		if pytext.Lower(strOr(obj.Value("status"))) == "error" {
			status = "error"
			if e, ok := obj.Value("error").(*pyjson.Object); ok {
				if msg := strOr(e.Value("message")); msg != "" && !strings.Contains(output, msg) {
					output = strings.TrimSpace(output + "\n" + msg)
				}
			}
		}
		toolID := geminiToolKey(strOr(obj.Value("tool_id")))
		b.addToolResult(pyjson.NewObject("id", toolID,
			"name", obj.Value("tool_name"), "output", output, "status", status, "at", at))
		if tid := strOr(toolID); tid != "" {
			if tool := b.tools[tid]; tool != nil {
				lowerName := pytext.Lower(strOr(tool.Value("name")))
				task, _ := tool.Value("task").(*pyjson.Object)
				if lowerName == "run_shell_command" && status != "error" && hasGeminiBackgroundPIDs(output) {
					if task == nil {
						inObj, _ := tool.Value("input").(*pyjson.Object)
						desc := firstNonEmpty(firstString(inObj, "description", "command"), "run_shell_command")
						task = pyjson.NewObject("id", tid, "type", "command", "background", true, "status", "running",
							"description", truncate(firstLineOf(desc), maxTaskText), "started_at", or(tool.Value("at"), at))
						tool.Set("task", task)
						b.markGeminiTask(task)
						if b.tasks == nil {
							b.tasks = map[string]*pyjson.Object{}
						}
						b.tasks[tid] = task
					} else {
						task.Set("background", true).Set("status", "running")
						b.markGeminiTask(task)
					}
					b.childEvents++
				} else if task != nil && taskRunning(strOr(task.Value("status"))) {
					if status == "error" {
						task.Set("status", "failed")
					} else {
						task.Set("status", "completed")
					}
					task.Set("ended_at", at)
					if sum := lastLine(output, maxTaskText); sum != "" {
						task.Set("summary", sum)
					}
					b.childEvents++
				}
			}
		}
		return true
	case "error":
		if !obj.Has("severity") {
			return false
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		msg := strOr(obj.Value("message"))
		if pytext.Lower(strOr(obj.Value("severity"))) == "error" {
			b.geminiErrorOnce(msg, at)
		} else {
			b.codexWarning(msg, at) // once per text
		}
		return true
	case "result":
		if obj.Has("result") || obj.Has("usage") || obj.Has("uuid") || obj.Has("session_id") {
			return false
		}
		statusVal := pytext.Lower(strOr(obj.Value("status")))
		if !obj.Has("stats") && statusVal != "success" && statusVal != "error" {
			return false
		}
		b.seenGemini = true
		b.turnHarness = "gemini"
		// One-shot Gemini CLI turn finished: settle any still-running Gemini
		// sub-agent or background command tasks so stale entries never linger.
		b.geminiSettleTasks(at)
		if stats, ok := obj.Value("stats").(*pyjson.Object); ok {
			if n := geminiUsage(stats); n.Len() > 0 && pyjson.Truthy(n.Value("total_tokens")) {
				b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
			}
		}
		if outcome, reason := geminiResultOutcome(obj); outcome == "error" && reason != "interrupted" {
			b.geminiErrorOnce(reason, at)
		}
		b.openAssistant, b.geminiOpen = nil, nil
		return true
	}
	return false
}

// geminiStderr shows a Gemini stderr line (geminiStderrKind).
func (b *transcriptBuilder) geminiStderr(line string, at any) {
	switch kind := geminiStderrKind(line); kind {
	case "drop":
	case "error":
		b.geminiErrorOnce(geminiTagRe.ReplaceAllString(pytext.Strip(line), ""), at)
	default:
		text := geminiTagRe.ReplaceAllString(pytext.Strip(line), "")
		if kind == "warning" {
			b.codexWarning(text, at)
		} else {
			b.addNotice(text, at, "info", "stderr")
		}
	}
}
