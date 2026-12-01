package sessions

// Antigravity CLI `--output-format stream-json` events (2026-11-30, agy
// 1.5.20).  ARK runs agy headless (antigravity.go); every stdout line is one
// event, named by its "event" field:
//
//   init         {conversation_id, init {cwd, tools, permission_mode, model}}
//   step_update  {step_update {conversation_id, step_index, state ACTIVE|DONE,
//                 step_type, tool_name, text_delta, usage, tool_info
//                 {name, parameters, output, error {type, message}},
//                 subagent_info {subagents [{type_name, role, ...}]}}}
//   result       {result {conversation_id, status, response, error, usage}}
//
// step_type user_input repeats the prompt ARK sent (ARK shows the person's
// own message), agent_response carries the answer in text_delta pieces
// (ACTIVE pieces, then the DONE piece) that join into one Markdown message
// per step, tool steps become tool items (ACTIVE when they start, DONE with
// the output) keyed by their step index, and checkpoint / error_message
// steps are bookkeeping.  Token usage is taken from the result only (the
// steps' usage is part of it).  A run whose output is not JSON (a slash
// command agy answers itself, such as /model) shows as plain text.  stderr
// repeats errors ("error: ...", "AGY_ERROR: {...}") and prints the sign-in
// prompt; antigravityStderrKind sorts it.

import (
	"strconv"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// agyState is the antigravity part of the transcript builder.
type agyState struct {
	open     *pyjson.Object // the assistant message of the step below
	openStep int64
	said     bool // this turn showed answer text
}

func agyToolKey(conversation string, step int64) string {
	return "agy-" + conversation + "-" + strconv.FormatInt(step, 10)
}

// agyText adds a piece of a step's answer.
func (b *transcriptBuilder) agyText(step int64, text string, at any) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return
	}
	if open := b.agy.open; open != nil && b.openAssistant == open && b.agy.openStep == step {
		open.Set("text", truncate(strOr(open.Value("text"))+text, maxTextChars))
		return
	}
	if pytext.Strip(text) == "" {
		return
	}
	item := pyjson.NewObject("id", b.nextID("m"), "type", "message", "role", "assistant",
		"text", truncate(strings.TrimLeft(text, "\n"), maxTextChars), "at", at, "markdown", true, "source", "stdout")
	b.items = append(b.items, item)
	b.openAssistant, b.agy.open, b.agy.openStep = item, item, step
	b.agy.said = true
}

// agyUsage maps agy's usage onto the usage numbers.
func agyUsage(u *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	for _, k := range [][2]string{{"input_tokens", "input_tokens"}, {"output_tokens", "output_tokens"},
		{"total_tokens", "total_tokens"}, {"cache_read_tokens", "cache_read_input_tokens"},
		{"thinking_tokens", "reasoning_tokens"}} {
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

// agyErrorOnce adds an error unless it repeats the last one.
func (b *transcriptBuilder) agyErrorOnce(text string, at any) {
	text = pytext.Strip(text)
	if text == "" {
		return
	}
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

// agyToolOutput is a tool step's output text.
func agyToolOutput(info *pyjson.Object) (string, bool) {
	output := cleanOutput(strOr(info.Value("output")))
	failed := false
	if e, ok := info.Value("error").(*pyjson.Object); ok && e.Len() > 0 {
		failed = true
		if msg := strOr(e.Value("message")); msg != "" && !strings.Contains(output, msg) {
			output = strings.TrimSpace(output + "\n" + msg)
		}
	} else if msg := strOr(info.Value("error")); msg != "" {
		failed = true
		output = strings.TrimSpace(output + "\n" + msg)
	}
	return output, failed
}

// agySubagents describes the sub-agents a step started.
func agySubagents(info *pyjson.Object) string {
	list, _ := info.Value("subagents").([]any)
	var lines []string
	for _, raw := range list {
		sa, ok := raw.(*pyjson.Object)
		if !ok {
			continue
		}
		line := strOr(or(sa.Value("type_name"), sa.Value("role")))
		if role := strOr(sa.Value("role")); role != "" && role != line {
			line += ": " + role
		}
		if id := strOr(sa.Value("conversation_id")); id != "" {
			line += " (" + id + ")"
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// agyStep handles one step_update payload.
func (b *transcriptBuilder) agyStep(st *pyjson.Object, at any) {
	step, _ := pyIntValue(st.Value("step_index"))
	conversation := strOr(st.Value("conversation_id"))
	done := pytext.Upper(strOr(st.Value("state"))) == "DONE"
	switch pytext.Lower(strOr(st.Value("step_type"))) {
	case "user_input":
		b.agy.open, b.agy.said = nil, false
		b.openAssistant = nil
	case "agent_response":
		b.agyText(step, strOr(st.Value("text_delta")), at)
	case "tool", "subagent":
		info, _ := st.Value("tool_info").(*pyjson.Object)
		sub, _ := st.Value("subagent_info").(*pyjson.Object)
		name := strOr(st.Value("tool_name"))
		if name == "" && info != nil {
			name = strOr(info.Value("name"))
		}
		if name == "" && sub != nil {
			name = "subagents"
		}
		if name == "" {
			name = "tool"
		}
		id := agyToolKey(conversation, step)
		var input any
		if info != nil && info.Value("parameters") != nil {
			input = safeJSON(info.Value("parameters"))
		}
		b.addToolCall(pyjson.NewObject("id", id, "name", name, "input", input, "status", "running",
			"at", at, "source", "stdout"))
		if !done {
			return
		}
		output, failed := "", false
		if info != nil {
			output, failed = agyToolOutput(info)
		}
		if sub != nil {
			if text := agySubagents(sub); text != "" {
				output = strings.TrimSpace(output + "\n" + text)
			}
		}
		status := "ok"
		if failed {
			status = "error"
		}
		b.addToolResult(pyjson.NewObject("id", id, "name", name, "output", output, "status", status, "at", at))
	}
}

// antigravityEventLine handles one agy stream-json event; false when the
// line is not one.
func (b *transcriptBuilder) antigravityEventLine(line string, at any) bool {
	text := pytext.Strip(line)
	if !strings.HasPrefix(text, "{") {
		return false
	}
	obj, ok := jsonLineObject(text)
	if !ok {
		// Cut short by the log line limit: a step or a result.
		return strings.HasPrefix(text, `{"event":`)
	}
	switch pytext.Lower(strOr(obj.Value("event"))) {
	case "init":
		b.agy.open, b.agy.said = nil, false
		return true
	case "step_update":
		if st, ok := obj.Value("step_update").(*pyjson.Object); ok {
			b.agyStep(st, at)
		}
		return true
	case "result":
		res, ok := obj.Value("result").(*pyjson.Object)
		if !ok {
			return true
		}
		if u, ok := res.Value("usage").(*pyjson.Object); ok {
			if n := agyUsage(u); n.Len() > 0 && pyjson.Truthy(n.Value("total_tokens")) {
				b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
			}
		}
		outcome, reason := antigravityResult(res)
		if outcome == "done" && !b.agy.said {
			// The answer only in the result (no text steps were seen).
			if resp := strOr(res.Value("response")); pytext.Strip(resp) != "" {
				b.agyText(-1, resp, at)
			}
		}
		if outcome == "error" && reason != "interrupted" {
			b.agyErrorOnce(reason, at)
		}
		b.openAssistant, b.agy.open, b.agy.said = nil, nil, false
		return true
	case "user", "warning":
		return true
	}
	return false
}

// antigravityStderr shows an agy stderr line (antigravityStderrKind).
func (b *transcriptBuilder) antigravityStderr(line string, at any) {
	switch antigravityStderrKind(line) {
	case "drop":
	case "signin":
		b.agyErrorOnce(antigravitySignInHint, at)
	case "error":
		b.agyErrorOnce(antigravityErrorText(line), at)
	default:
		b.codexWarning(pytext.Strip(line), at) // once per text
	}
}
