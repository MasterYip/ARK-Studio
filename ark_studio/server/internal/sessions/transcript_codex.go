// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Codex `exec --json` events (2026-11-23).  ARK runs Codex with its JSON
// event stream; every stdout line is one event:
//
//   thread.started {thread_id}            the native id (ops.go)
//   turn.started / turn.completed {usage} / turn.failed {error}
//   item.started / item.updated / item.completed {item}
//   error {message}
//
// Items carry an id and a type: agent_message, reasoning, command_execution
// (command, aggregated_output, exit_code, status), file_change (changes:
// [{path, kind}]), mcp_tool_call, web_search, todo_list, error (a warning
// such as ignored config keys).  They map onto the blocks Claude Code
// sessions use: Markdown messages, collapsible commands with their output,
// file changes and reasoning notes.  An item that is started, updated and
// completed stays one block (keyed by its id), so nothing repeats.
//
// Without --json Codex writes a human log to stderr (feed's codexMode
// branch, kept for older sessions); its tracing lines are dropped there too.

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

var (
	// 2026-11-23T09:02:10.643786Z  WARN codex_core::...: message
	codexTracingRe  = regexp.MustCompile(`^\s*\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z?\s+(?:TRACE|DEBUG|INFO|WARN|ERROR)\s`)
	codexStdinRe    = regexp.MustCompile(`^\s*Reading (?:additional input|prompt) from stdin\.\.\.\s*$`)
	codexBrokenRe   = regexp.MustCompile(`^\{\s*"type"\s*:\s*"item\.(?:started|updated|completed)"`)
	codexBrokenIDRe = regexp.MustCompile(`"item"\s*:\s*\{\s*"id"\s*:\s*"([^"]{1,80})"`)
	// "C:\...\pwsh.exe" -Command "Get-Content x" / /bin/bash -lc 'ls -la'
	codexShellWrapRe = regexp.MustCompile(`(?is)^\s*(?:"[^"]*?(?:pwsh|powershell|bash|zsh|sh|cmd)(?:\.exe)?"|\S*?(?:pwsh|powershell|bash|zsh|sh|cmd)(?:\.exe)?)` +
		`\s+(?:-NoProfile\s+|-NoLogo\s+)*(?:-Command|-c|-lc|/c|/C)\s+(.+?)\s*$`)
)

// codexNoise reports Codex stderr lines that are not for the reader.
func codexNoise(line string) bool {
	return codexTracingRe.MatchString(line) || codexStdinRe.MatchString(line)
}

// codexCommand drops Codex's shell wrapper from a command line.
func codexCommand(cmd string) string {
	m := codexShellWrapRe.FindStringSubmatch(cmd)
	if m == nil {
		return cmd
	}
	inner := m[1]
	if n := len(inner); n >= 2 && (inner[0] == '"' || inner[0] == '\'') && inner[n-1] == inner[0] {
		double := inner[0] == '"'
		inner = inner[1 : n-1]
		if double {
			// Codex escapes a double-quoted argument the way a shell would.
			inner = strings.ReplaceAll(inner, `\\`, `\`)
			inner = strings.ReplaceAll(inner, `\"`, `"`)
		}
	}
	if strings.TrimSpace(inner) == "" {
		return cmd
	}
	return inner
}

// cleanOutput is command output as the transcript shows it: escape
// sequences removed, CRLF as LF, a line redrawn with CR kept as its last
// state.
func cleanOutput(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = cleanLine(line)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func (b *transcriptBuilder) codexItem(id string) *pyjson.Object {
	if id == "" || b.codexItems == nil {
		return nil
	}
	return b.codexItems[id]
}

func (b *transcriptBuilder) keepCodexItem(id string, item *pyjson.Object) {
	if id == "" {
		return
	}
	if b.codexItems == nil {
		b.codexItems = map[string]*pyjson.Object{}
	}
	b.codexItems[id] = item
}

// codexText adds or updates a message or reasoning note of one item.
func (b *transcriptBuilder) codexText(id, kind, text string, at any) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if pytext.Strip(text) == "" {
		return
	}
	if existing := b.codexItem(id); existing != nil {
		existing.Set("text", truncate(text, maxTextChars))
		b.markForkPoint(existing)
		return
	}
	b.openAssistant = nil
	var item *pyjson.Object
	if kind == "reasoning" {
		item = pyjson.NewObject("id", b.nextID("n"), "type", "notice", "level", "reasoning",
			"text", truncate(text, maxTextChars), "at", at, "source", "stdout")
	} else {
		item = pyjson.NewObject("id", b.nextID("m"), "type", "message", "role", "assistant",
			"text", truncate(text, maxTextChars), "at", at, "markdown", true, "source", "stdout")
	}
	b.items = append(b.items, item)
	b.markForkPoint(item)
	b.keepCodexItem(id, item)
	// Each agent message is complete: the next one is its own block.
	b.openAssistant = nil
}

func codexStatus(item *pyjson.Object, completed bool) string {
	switch pytext.Lower(strOr(item.Value("status"))) {
	case "failed", "declined", "error", "cancelled", "canceled":
		return "error"
	case "completed", "success", "succeeded":
		return "ok"
	case "in_progress", "running", "pending":
		if !completed {
			return "running"
		}
	}
	if completed {
		return "ok"
	}
	return "running"
}

// codexTool adds or updates the tool block of one item.
func (b *transcriptBuilder) codexTool(id, name string, input, output any, status string, at any) {
	key := "codex-" + id
	if id == "" {
		key = ""
	}
	call := pyjson.NewObject("id", nilIfEmpty(key), "name", name, "input", input, "status", "running", "at", at, "source", "stdout")
	tool := b.addToolCall(call)
	if input != nil {
		tool.Set("input", input)
	}
	if status == "running" {
		if output != nil && output != "" {
			tool.Set("output", output)
		}
		return
	}
	b.addToolResult(pyjson.NewObject("id", tool.Value("id"), "name", name, "output", output, "status", status, "at", at))
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func codexChanges(item *pyjson.Object) (files []any, summary string) {
	var lines []string
	list, _ := item.Value("changes").([]any)
	for _, raw := range list {
		c, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		path := strOr(c.Value("path"))
		kind := pytext.Lower(strOr(c.Value("kind")))
		if path == "" {
			continue
		}
		files = append(files, pyjson.NewObject("path", path, "kind", kind))
		verb := map[string]string{"add": "added", "delete": "deleted", "update": "updated"}[kind]
		if verb == "" {
			verb = "changed"
		}
		lines = append(lines, verb+" "+path)
	}
	return files, strings.Join(lines, "\n")
}

func codexTodo(item *pyjson.Object) (any, string) {
	list, _ := item.Value("items").([]any)
	var lines []string
	for _, raw := range list {
		t, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		mark := "[ ]"
		if pyjson.Truthy(t.Value("completed")) {
			mark = "[x]"
		}
		lines = append(lines, "- "+mark+" "+strOr(t.Value("text")))
	}
	return item.Value("items"), strings.Join(lines, "\n")
}

func codexMCPResult(item *pyjson.Object) any {
	if e, ok := item.Value("error").(*pyjson.Object); ok && pyjson.Truthy(e.Value("message")) {
		return strOr(e.Value("message"))
	}
	r, ok := item.Value("result").(*pyjson.Object)
	if !ok {
		return safeJSON(item.Value("result"))
	}
	var parts []string
	if list, ok := r.Value("content").([]any); ok {
		for _, raw := range list {
			if c, ok := raw.(*pyjson.Object); ok && pyjson.Truthy(c.Value("text")) {
				parts = append(parts, strOr(c.Value("text")))
			}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	return safeJSON(r)
}

// codexWarning shows a Codex warning once (it repeats some at start-up).
func (b *transcriptBuilder) codexWarning(text string, at any) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return
	}
	if b.codexSeen == nil {
		b.codexSeen = map[string]bool{}
	}
	if b.codexSeen[text] {
		return
	}
	b.codexSeen[text] = true
	b.openAssistant = nil
	b.items = append(b.items, pyjson.NewObject("id", b.nextID("n"), "type", "notice", "level", "warning",
		"text", truncate(text, maxTextChars), "at", at, "source", "stdout"))
}

func (b *transcriptBuilder) codexItemEvent(item *pyjson.Object, completed bool, at any) {
	id := strOr(item.Value("id"))
	itype := pytext.Lower(strOr(item.Value("type")))
	status := codexStatus(item, completed)
	switch itype {
	case "agent_message", "assistant_message":
		b.codexText(id, "message", strOr(or(item.Value("text"), item.Value("content"))), at)
	case "reasoning", "agent_reasoning":
		b.codexText(id, "reasoning", strOr(or(item.Value("text"), item.Value("content"))), at)
	case "command_execution", "command":
		if item.Has("exit_code") && item.Value("exit_code") != nil && completed {
			if ec, ok := pyIntValue(item.Value("exit_code")); ok && ec != 0 {
				status = "error"
			}
		}
		output := cleanOutput(strOr(or(item.Value("aggregated_output"), item.Value("output"))))
		var out any = output
		if status != "running" && output == "" {
			out = ""
		}
		cmd := codexCommand(strOr(item.Value("command")))
		if status == "running" {
			b.codexBackground(id) // an earlier command still running is a background terminal
		}
		b.codexTool(id, "command", pyjson.NewObject("command", cmd), out, status, at)
		b.codexCommandState(id, status, at)
	case "file_change", "patch_apply":
		files, summary := codexChanges(item)
		b.codexTool(id, "file_change", pyjson.NewObject("files", files), summary, status, at)
	case "mcp_tool_call", "tool_call":
		name := strOr(or(item.Value("tool"), item.Value("name")))
		if server := strOr(item.Value("server")); server != "" && name != "" {
			name = server + "." + name
		}
		if name == "" {
			name = "tool"
		}
		var out any
		if completed || status == "error" {
			out = codexMCPResult(item)
		}
		b.codexTool(id, name, safeJSON(item.Value("arguments")), out, status, at)
	case "web_search":
		b.codexTool(id, "web_search", pyjson.NewObject("query", strOr(item.Value("query"))), "", status, at)
	case "todo_list", "plan":
		items, text := codexTodo(item)
		b.codexTool(id, "update_plan", pyjson.NewObject("todos", items), text, "ok", at)
	case "collab_tool_call":
		b.codexCollab(id, item, status, at)
	case "subagent_activity":
		b.codexSubagentActivity(item, at)
	case "error":
		b.codexWarning(strOr(item.Value("message")), at)
	default:
		// A newer item type: shown as a tool with its fields, not as JSON text.
		if itype == "" {
			return
		}
		fields := item.Copy()
		fields.Delete("id")
		fields.Delete("type")
		fields.Delete("status")
		if fields.Len() == 0 {
			return
		}
		b.codexTool(id, itype, safeJSON(fields), nil, status, at)
	}
}

// Codex background terminals (unified exec).  A command Codex left running
// while it went on (the item started and the next one started before it
// completed) is a background task: its tool item gets a `task` {type:
// "command", background: true} that the session panel lists under
// background tasks.  It completes with its item; one still open when the
// turn ends was ended with the turn (Codex stops its terminals then).
func (b *transcriptBuilder) codexBackground(newID string) {
	for _, open := range b.codexOpen {
		if open == newID {
			continue
		}
		tool := b.tools["codex-"+open]
		if tool == nil || tool.Value("status") != "running" {
			continue
		}
		if task, _ := tool.Value("task").(*pyjson.Object); task != nil {
			continue
		}
		cmd := ""
		if in, ok := tool.Value("input").(*pyjson.Object); ok {
			cmd = strOr(in.Value("command"))
		}
		tool.Set("task", pyjson.NewObject("id", "codex-"+open, "type", "command", "background", true, "status", "running",
			"description", truncate(firstLineOf(cmd), maxTaskText), "started_at", tool.Value("at")))
		b.childEvents++
	}
}

func firstLineOf(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// codexCommandState keeps the open-command list and closes the task of a
// background command that completed.
func (b *transcriptBuilder) codexCommandState(id, status string, at any) {
	if status == "running" {
		for _, open := range b.codexOpen {
			if open == id {
				return
			}
		}
		b.codexOpen = append(b.codexOpen, id)
		return
	}
	for i, open := range b.codexOpen {
		if open == id {
			b.codexOpen = append(b.codexOpen[:i:i], b.codexOpen[i+1:]...)
			break
		}
	}
	if tool := b.tools["codex-"+id]; tool != nil {
		if task, _ := tool.Value("task").(*pyjson.Object); task != nil && pyjson.Truthy(task.Value("background")) {
			st := "completed"
			if status == "error" {
				st = "failed"
			}
			task.Set("status", st).Set("ended_at", at)
			if out := lastLine(strOr(tool.Value("output")), maxTaskText); out != "" {
				task.Set("summary", out)
			}
			b.childEvents++
		}
	}
}

// codexTurnEnded: `codex exec` ends its background terminals with the
// turn (the app server keeps them until it ends: "session.ended").
func (b *transcriptBuilder) codexTurnEnded(at any, reason string) {
	for _, open := range b.codexOpen {
		tool := b.tools["codex-"+open]
		if tool == nil {
			continue
		}
		if task, _ := tool.Value("task").(*pyjson.Object); task != nil && task.Value("status") == "running" {
			task.Set("status", "stopped").Set("ended_at", at).Set("reason", reason)
			b.childEvents++
		}
	}
	b.codexOpen = nil
}

// codexSettle: the Codex process is gone (the session stopped, a new
// `codex exec` or app server started its thread, or the app server ended),
// and with it every sub-agent and background terminal it ran.  Tasks still
// shown running are stopped.
func (b *transcriptBuilder) codexSettle(at any) {
	b.codexTurnEnded(at, "the Codex process ended")
	b.codexStopAgents(at, true)
}

// codexStopAgents stops the Codex sub-agents still shown running (and with
// `terminals` the background terminals): their turn or process ended without
// their end.  Such a sub-agent is marked `turn_stopped`: an item of its
// thread that comes later (app server, codexAgentActive) shows it running.
func (b *transcriptBuilder) codexStopAgents(at any, terminals bool) {
	for _, it := range b.items {
		if it.Value("type") != "tool" {
			continue
		}
		task, _ := it.Value("task").(*pyjson.Object)
		if task == nil || task.Value("status") != "running" {
			continue
		}
		switch {
		case task.Value("subagent_type") == "Codex sub-agent":
			task.Set("status", "stopped").Set("reason", "interrupted").Set("turn_stopped", true)
		case terminals && pyjson.Truthy(task.Value("background")) &&
			(strings.HasPrefix(strOr(it.Value("id")), "codex-") || strings.HasPrefix(strOr(task.Value("id")), "codex-")):
			task.Set("status", "stopped").Set("reason", "the turn ended")
		default:
			continue
		}
		if at != nil && !task.Has("ended_at") {
			task.Set("ended_at", at)
		}
		b.childEvents++
	}
}

// codexAgentActive: an item of a sub-agent's thread (app server, marked
// with its spawn call) after its parent's turn ended: it still works.  A new
// item that starts after the sub-agent completed means it took another turn
// (its parent, or another sub-agent, sent it more work: subagent_activity
// "interacted"), so it shows running again until its next end.
func (b *transcriptBuilder) codexAgentActive(call string, started bool) {
	tool := b.tools[call]
	if tool == nil {
		return
	}
	task, _ := tool.Value("task").(*pyjson.Object)
	if task == nil {
		return
	}
	switch {
	case task.Value("status") == "stopped" && pyjson.Truthy(task.Value("turn_stopped")):
	case task.Value("status") == "completed" && started:
	default:
		return
	}
	codexAgentRunning(task)
	b.childEvents++
}

// codexAgentRunning shows a Codex sub-agent's task running again.
func codexAgentRunning(task *pyjson.Object) {
	task.Set("status", "running").Delete("reason")
	task.Delete("ended_at")
	task.Delete("turn_stopped")
}

// codexCollab shows a multi-agent call (spawn_agent, send_input, wait,
// close_agent).  Codex 0.172 does not stream these in exec mode; ARK writes
// a spawn_agent item per sub-agent from the rollout files when the turn ends
// (codex_rollout.go), and newer streams use the same item type.  A spawned
// sub-agent's state (agent_status, or agents_states of its thread) goes on
// the item's `task`, which the session panel lists under sub-agents.
func (b *transcriptBuilder) codexCollab(id string, item *pyjson.Object, status string, at any) {
	tool := pytext.Lower(strOr(item.Value("tool")))
	var receivers []string
	if list, ok := item.Value("receiver_thread_ids").([]any); ok {
		for _, r := range list {
			if s := strOr(r); s != "" {
				receivers = append(receivers, s)
			}
		}
	}
	agentState := func(thread string) (string, string) {
		st := strOr(item.Value("agent_status"))
		msg := strOr(item.Value("last_message"))
		if states, ok := item.Value("agents_states").(*pyjson.Object); ok && thread != "" {
			if one, ok := states.Value(thread).(*pyjson.Object); ok {
				st, msg = strOr(one.Value("status")), strOr(or(one.Value("message"), msg))
			}
		}
		switch pytext.Lower(st) {
		case "pending_init", "running", "in_progress", "started":
			st = "running"
		case "completed", "complete", "done", "shutdown":
			st = "completed"
		case "interrupted", "stopped", "cancelled", "canceled", "aborted", "not_found":
			st = "stopped"
		case "errored", "error", "failed":
			st = "failed"
		}
		return st, msg
	}
	if tool != "spawn_agent" {
		// A follow-up call updates the agents it names.
		for _, thread := range receivers {
			if task := b.tasks[thread]; task != nil {
				st, msg := agentState(thread)
				if st == "" && (tool == "close_agent" || tool == "codex.close_agent") && status != "error" {
					st = "stopped"
				}
				if st != "" {
					if st == "running" {
						codexAgentRunning(task)
					} else {
						task.Set("status", st)
						if at != nil && !task.Has("ended_at") {
							task.Set("ended_at", at)
						}
					}
					if msg != "" {
						task.Set("summary", codexSummary(msg))
					}
					b.childEvents++
				}
			}
		}
		name := "codex." + tool
		if tool == "" {
			name = "codex.collab"
		}
		b.codexTool(id, name, pyjson.NewObject("receivers", strList(receivers), "prompt", truncate(strOr(item.Value("prompt")), maxToolInputString)),
			nil, status, at)
		return
	}
	desc := firstString(item, "description", "agent_nickname", "agent_path", "prompt")
	desc = strings.TrimPrefix(desc, "/root/")
	input := pyjson.NewObject("description", truncate(desc, maxTaskText), "subagent_type", "Codex sub-agent",
		"model", strOr(item.Value("model")))
	if p := strOr(item.Value("prompt")); p != "" {
		input.Set("prompt", truncate(p, maxToolInputString))
	}
	b.codexTool(id, "spawn_agent", input, nil, status, at)
	call := b.tools["codex-"+id]
	if call == nil || len(receivers) == 0 {
		return
	}
	thread := receivers[0]
	st, msg := agentState(thread)
	if st == "" {
		st = "running"
	}
	reason := strOr(item.Value("agent_status_reason"))
	if _, fromARK := item.Get("agent_status_reason"); fromARK && st == "running" && !pyjson.Truthy(item.Value("live")) {
		// Written by ARK after the turn ended (codex_rollout.go): the
		// sub-agent was stopped with the turn.
		st, reason = "stopped", "interrupted"
	}
	task := pyjson.NewObject("id", thread, "type", "agent", "status", st, "description", truncate(desc, maxTaskText),
		"subagent_type", "Codex sub-agent", "started_at", or(item.Value("started_at"), at))
	if v := strOr(item.Value("ended_at")); v != "" && st != "running" {
		task.Set("ended_at", v)
	}
	if reason != "" {
		task.Set("reason", reason)
	}
	if msg != "" {
		task.Set("summary", codexSummary(msg))
	}
	call.Set("task", task)
	if b.tasks == nil {
		b.tasks = map[string]*pyjson.Object{}
	}
	b.tasks[thread] = task
	b.childEvents++
}

// codexEventLine handles one Codex JSON event; false when the line is not one.
func (b *transcriptBuilder) codexEventLine(line string, at any) bool {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return false
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		if codexBrokenRe.MatchString(text) {
			b.seenCodex = true
			b.turnHarness = "codex"
			// Cut short by the log line limit: close the block it belongs to.
			if m := codexBrokenIDRe.FindStringSubmatch(text); m != nil {
				if tool := b.tools["codex-"+m[1]]; tool != nil && tool.Value("status") == "running" {
					tool.Set("status", "ok").Set("output", "(output too long; see the raw log)").Set("completed_at", at)
				}
			}
			return true
		}
		return false
	}
	return b.codexEventObj(obj, at)
}

func (b *transcriptBuilder) codexEventObj(obj *pyjson.Object, at any) bool {
	etype := pytext.Lower(strOr(obj.Value("type")))
	switch etype {
	case "thread.started":
		b.seenCodex = true
		b.turnHarness = "codex"
		b.codexDone, b.codexSpeaker, b.codexUsageNumber = false, "", false
		b.codexSettle(at) // a new Codex process: the last one's work ended with it
		return true
	case "turn.started":
		b.seenCodex = true
		b.turnHarness = "codex"
		b.codexDone, b.codexSpeaker, b.codexUsageNumber = false, "", false
		return true
	case "token_count": // rate limits (model accounts read them; codex_app_events.go)
		b.seenCodex = true
		b.turnHarness = "codex"
		return true
	case "turn.interrupted":
		b.seenCodex = true
		b.turnHarness = "codex"
		b.codexStopAgents(at, false) // app server: sub-agents end with the turn unless they report more
		return true
	case "session.ended": // the app server ended: its sub-agents and background terminals with it
		b.seenCodex = true
		b.turnHarness = "codex"
		b.codexSettle(at)
		return true
	case "turn.completed":
		b.seenCodex = true
		b.turnHarness = "codex"
		if !pyjson.Truthy(obj.Value("app")) {
			b.codexTurnEnded(at, "the turn ended")
		} else {
			b.codexStopAgents(at, false)
		}
		if n := usageNumbers(obj); n.Len() > 0 {
			b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
		}
		return true
	case "turn.failed":
		b.seenCodex = true
		b.turnHarness = "codex"
		if !pyjson.Truthy(obj.Value("app")) {
			b.codexTurnEnded(at, "the turn ended")
		} else {
			b.codexStopAgents(at, false)
		}
		msg := ""
		if e, ok := obj.Value("error").(*pyjson.Object); ok {
			msg = strOr(e.Value("message"))
		}
		if msg == "" {
			msg = "Codex turn failed"
		}
		b.addError(msg, at, "stdout")
		return true
	case "item.started", "item.updated", "item.completed":
		if !obj.Has("item") && !pyjson.Truthy(obj.Value("parent_tool_use_id")) {
			return false
		}
		b.seenCodex = true
		if b.turnHarness != "generic" {
			b.turnHarness = "codex"
		}
		if b.agent == "" && pyjson.Truthy(obj.Value("parent_tool_use_id")) {
			b.codexAgentActive(strOr(obj.Value("parent_tool_use_id")), etype == "item.started")
			return true // a sub-agent's item: shown in its own tab (codex_app.go)
		}
		if item, ok := obj.Value("item").(*pyjson.Object); ok {
			b.codexItemEvent(item, etype == "item.completed", at)
		}
		return true
	case "error":
		if obj.Has("severity") {
			return false
		}
		msg := strOr(obj.Value("message"))
		reconnecting := strings.Contains(strings.ToLower(msg), "reconnecting")
		if !obj.Has("will_retry") && b.turnHarness != "codex" && !(b.turnHarness == "" && b.codexMode) && !(b.seenCodex && reconnecting) {
			return false
		}
		b.seenCodex = true
		if b.turnHarness == "" {
			b.turnHarness = "codex"
		}
		if pyjson.Truthy(obj.Value("will_retry")) || reconnecting {
			b.codexWarning(msg, at)
		} else {
			b.addError(msg, at, "stdout")
		}
		return true
	}
	return false
}

// codexSubagentActivity follows a sub-agent of the app server
// (codex_app_events.go): its start, when no spawn call listed it, and the
// end of each of its turns.  A completed sub-agent can take another turn
// when it gets more input; its next item shows it running (codexAgentActive).
func (b *transcriptBuilder) codexSubagentActivity(item *pyjson.Object, at any) {
	thread := strOr(item.Value("thread"))
	if thread == "" {
		return
	}
	task := b.tasks[thread]
	kind := pytext.Lower(strOr(item.Value("kind")))
	if task == nil {
		if kind != "started" {
			return
		}
		label := strings.TrimPrefix(strOr(item.Value("agent_path")), "/root/")
		b.codexCollab("agent-"+thread, pyjson.NewObject("tool", "spawn_agent", "receiver_thread_ids", []any{thread},
			"description", label, "model", strOr(item.Value("model")), "agent_status", "running"), "ok", at)
		return
	}
	switch kind {
	case "started":
		// Started again (a resumed agent): running until its next end.
		if task.Value("status") != "running" {
			codexAgentRunning(task)
			b.childEvents++
		}
	case "completed":
		task.Set("status", "completed").Set("ended_at", at)
		task.Delete("reason")
		task.Delete("turn_stopped")
		b.childEvents++
	case "errored", "failed":
		task.Set("status", "failed").Set("ended_at", at)
		if msg := firstString(item, "message", "error", "reason"); msg != "" {
			task.Set("reason", msg)
		}
		task.Delete("turn_stopped")
		b.childEvents++
	case "interrupted", "shutdown", "closed":
		task.Set("status", "stopped").Set("ended_at", at)
		task.Delete("turn_stopped")
		b.childEvents++
	}
}
