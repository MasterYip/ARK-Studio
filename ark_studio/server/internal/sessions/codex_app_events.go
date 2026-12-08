// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// The app server's items as `codex exec --json` events (codex_app.go).  The
// app server names things in camelCase and nests some values; the session
// log keeps the exec shape the transcript already reads
// (transcript_codex.go):
//
//   agentMessage          agent_message {text}
//   reasoning             reasoning {text: summary, else content}
//   plan                  agent_message (a proposed plan)
//   commandExecution      command_execution {command, aggregated_output,
//                         exit_code, status}
//   fileChange            file_change {changes: [{path, kind}]}
//   mcpToolCall           mcp_tool_call {server, tool, arguments, result, error}
//   dynamicToolCall       mcp_tool_call (no server)
//   webSearch             web_search {query}
//   collabAgentToolCall   collab_tool_call {tool, receiver_thread_ids,
//                         prompt, model, agents_states}
//   subAgentActivity      subagent_activity {kind, thread, agent_path}
//   contextCompaction     a notice
//   userMessage           not written (ARK records the messages it sends)
//
// turn/plan/updated is a todo_list item; account/rateLimits/updated a
// `token_count` line with Codex's rate_limits (providers/ratelimits.go);
// the end of a turn is turn.completed {usage} / turn.failed {error} /
// turn.interrupted, marked "app" (the app server keeps its background
// terminals across turns).

import (
	"strings"
	"unicode"

	"arkstudio/go/internal/compat/pyjson"
)

// snakeCase is inProgress -> in_progress.
func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func joinStrings(v any) string {
	return strings.Join(stringsOfAny(v), "\n\n")
}

// codexItemLine is the exec event of one app-server item ("" when the log
// does not need it).
func codexItemLine(it *pyjson.Object, completed bool) string {
	id := strOr(it.Value("id"))
	status := snakeCase(strOr(it.Value("status")))
	if status == "" {
		status = "in_progress"
		if completed {
			status = "completed"
		}
	}
	var item *pyjson.Object
	switch t := strOr(it.Value("type")); t {
	case "", "userMessage", "hookPrompt":
		return ""
	case "agentMessage", "plan":
		item = pyjson.NewObject("id", id, "type", "agent_message", "text", strOr(it.Value("text")))
	case "reasoning":
		text := joinStrings(it.Value("summary"))
		if text == "" {
			text = joinStrings(it.Value("content"))
		}
		if text == "" {
			return ""
		}
		item = pyjson.NewObject("id", id, "type", "reasoning", "text", text)
	case "commandExecution":
		item = pyjson.NewObject("id", id, "type", "command_execution", "command", strOr(it.Value("command")),
			"aggregated_output", strOr(it.Value("aggregatedOutput")), "exit_code", it.Value("exitCode"), "status", status)
	case "fileChange":
		changes := []any{}
		for _, c := range objects(it.Value("changes")) {
			kind := strOr(objOr(c.Value("kind")).Value("type"))
			if k, ok := c.Value("kind").(string); ok {
				kind = k
			}
			changes = append(changes, pyjson.NewObject("path", strOr(c.Value("path")), "kind", kind))
		}
		item = pyjson.NewObject("id", id, "type", "file_change", "changes", changes, "status", status)
	case "mcpToolCall":
		item = pyjson.NewObject("id", id, "type", "mcp_tool_call", "server", strOr(it.Value("server")),
			"tool", strOr(it.Value("tool")), "arguments", it.Value("arguments"), "result", it.Value("result"),
			"error", it.Value("error"), "status", status)
	case "dynamicToolCall":
		var content []any
		for _, c := range objects(it.Value("contentItems")) {
			if txt := strOr(c.Value("text")); txt != "" {
				content = append(content, pyjson.NewObject("type", "text", "text", txt))
			}
		}
		var result any
		if content != nil {
			result = pyjson.NewObject("content", content)
		}
		item = pyjson.NewObject("id", id, "type", "mcp_tool_call", "server", strOr(it.Value("namespace")),
			"tool", strOr(it.Value("tool")), "arguments", it.Value("arguments"), "result", result, "status", status)
	case "webSearch":
		item = pyjson.NewObject("id", id, "type", "web_search", "query", strOr(it.Value("query")), "status", status)
	case "collabAgentToolCall":
		states := pyjson.NewObject()
		if raw, ok := it.Value("agentsStates").(*pyjson.Object); ok {
			for _, k := range raw.Keys() {
				one := objOr(raw.Value(k))
				states.Set(k, pyjson.NewObject("status", snakeCase(strOr(one.Value("status"))), "message", strOr(one.Value("message"))))
			}
		}
		item = pyjson.NewObject("id", id, "type", "collab_tool_call", "tool", snakeCase(strOr(it.Value("tool"))),
			"status", status, "receiver_thread_ids", it.Value("receiverThreadIds"), "prompt", strOr(it.Value("prompt")),
			"model", strOr(it.Value("model")), "agents_states", states)
	case "subAgentActivity":
		item = pyjson.NewObject("id", id, "type", "subagent_activity", "kind", strOr(it.Value("kind")),
			"thread", strOr(it.Value("agentThreadId")), "agent_path", strOr(it.Value("agentPath")), "model", strOr(it.Value("model")))
	case "contextCompaction":
		if !completed {
			return ""
		}
		item = pyjson.NewObject("id", id, "type", "error", "message", "Codex compacted the conversation to fit its context window.")
	case "enteredReviewMode", "exitedReviewMode":
		return ""
	default:
		item = it.Copy()
		item.Delete("startedAtMs")
		item.Delete("completedAtMs")
		item.Set("type", snakeCase(t))
	}
	event := "item.started"
	if completed {
		event = "item.completed"
	}
	return codexLine("type", event, "item", item)
}

// codexPlanLine is turn/plan/updated as a todo_list item.
func codexPlanLine(p *pyjson.Object) string {
	var items []any
	for _, step := range objects(p.Value("plan")) {
		items = append(items, pyjson.NewObject("text", strOr(step.Value("step")), "completed", step.Value("status") == "completed"))
	}
	if items == nil {
		return ""
	}
	return codexLine("type", "item.completed", "item", pyjson.NewObject("id", "plan-"+strOr(p.Value("turnId")),
		"type", "todo_list", "items", items))
}

// codexRateLimitLine is a rate-limit snapshot in the shape of Codex's
// token_count events ({rate_limits: {primary, secondary, plan_type}}).
func codexRateLimitLine(rl *pyjson.Object) string {
	out := pyjson.NewObject()
	for _, name := range []string{"primary", "secondary"} {
		w, ok := rl.Value(name).(*pyjson.Object)
		if !ok {
			continue
		}
		win := pyjson.NewObject("used_percent", w.Value("usedPercent"))
		if v := w.Value("windowDurationMins"); v != nil {
			win.Set("window_minutes", v)
		}
		if v := w.Value("resetsAt"); v != nil {
			win.Set("resets_at", v)
		}
		out.Set(name, win)
	}
	if out.Len() == 0 {
		return ""
	}
	if plan := strOr(rl.Value("planType")); plan != "" {
		out.Set("plan_type", plan)
	}
	return codexLine("type", "token_count", "rate_limits", out)
}
