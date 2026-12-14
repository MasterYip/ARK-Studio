// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// OpenCode (`opencode run --format json`) NDJSON event parser and legacy
// plain-text stderr compatibility parser.
//
// Verified against `opencode v2.5.1` `--format json` stdout events. Every
// line carries `type`, `timestamp`, and `sessionID`:
//
//   step_start      {sessionID, part: {type: "step-start", ...}}
//   step_finish     {sessionID, part: {type: "step-finish", cost, tokens: {input, output, reasoning, cache: {read, write}}}}
//   reasoning       {sessionID, part: {type: "reasoning", text}}
//   text            {sessionID, part: {type: "text", text}}
//   tool_use        {sessionID, part: {partID, id, tool, type: "tool", state: {status, input, output|error, title}}}
//   error           {sessionID, error: {name?, message, ...}}
//   retry           {sessionID, messageID, attempt, nextRetryAt, error: {message}}
//   background_wait {sessionID, jobs: [{id, kind, title}]}
//
// Older sessions recorded without `--format json` emit human TUI progress on
// stderr (`> build · <model>`, `→ Read ...`, `← Edit ...`, `$ <cmd>`, command
// output, `Thinking: ...`, `waiting for N background job...`, `! retrying`).
// `opencodeStderr` parses those into clean tools/notices instead of red errors
// while preserving real failure lines (`Error:`, `FATAL`, `panic:`, `✗`).

import (
	"fmt"
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// opencodeTranscriptState tracks per-turn legacy stderr tool state inside
// transcriptBuilder.
type opencodeTranscriptState struct {
	stderrTool    *pyjson.Object // active `$ <cmd>` tool item collecting continuation/output lines
	stderrCmdCont bool           // true while previous `$ ` command line ended with `\`
}

var (
	opencodeBrokenRe      = regexp.MustCompile(`^\{\s*"type"\s*:\s*"(?:step_start|step_finish|reasoning|text|tool_use|error|retry|background_wait)"`)
	opencodeBrokenSIDRe   = regexp.MustCompile(`"sessionID"\s*:\s*"`)
	opencodeBrokenToolRe  = regexp.MustCompile(`"tool"\s*:\s*"([^"]{1,120})"`)
	opencodeBrokenIDRe    = regexp.MustCompile(`"id"\s*:\s*"([^"]{1,200})"`)
	opencodeBrokenAltIDRe = regexp.MustCompile(`"(?:callID|partID)"\s*:\s*"([^"]{1,200})"`)
	opencodeBrokenStatRe  = regexp.MustCompile(`"status"\s*:\s*"([^"]{1,40})"`)

	// Legacy plain-text OpenCode stderr patterns (ANSI already stripped by cleanLine).
	opencodeStepHeaderRe = regexp.MustCompile(`^\s*>\s+\S+\s+·\s+\S+`)
	opencodeToolLineRe   = regexp.MustCompile(`^\s*[→←✱⚙]\s+([^\s]+)(?:\s+(.*))?$`)
	opencodeCmdLineRe    = regexp.MustCompile(`^\s*\$\s+(.+)$`)
	opencodeThinkingRe   = regexp.MustCompile(`(?i)^\s*Thinking:\s*(.*)$`)
	opencodeBgWaitRe     = regexp.MustCompile(`(?i)^\s*waiting for \d+ background job`)
	opencodeRetryRe      = regexp.MustCompile(`(?i)^\s*!\s*retrying\b`)
	opencodeErrorRe      = regexp.MustCompile(`(?i)^\s*(?:error\b|fatal\b|panic\s*:|✗|✖|traceback\b|unhandled\b|failed\b|api error|not authenticated|unauthorized\b|invalid api key|rate limit|quota exceeded)`)
)

var opencodeFileTools = set("read", "edit", "write", "patch", "view", "delete", "create", "multiedit", "apply_patch")

func opencodeToolKey(id string) any {
	if id == "" {
		return nil
	}
	return "opencode-" + id
}

func opencodeFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if x != x {
			return 0, false
		}
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	return 0, false
}

// opencodeErrorText extracts a human-readable message from an OpenCode error
// payload (string, {name, message}, or {name, data: {message}}).
func opencodeErrorText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return pytext.Strip(x)
	case *pyjson.Object:
		name := pytext.Strip(strOr(x.Value("name")))
		msg := pytext.Strip(strOr(or(x.Value("message"), x.Value("error"))))
		if msg == "" {
			if data, ok := x.Value("data").(*pyjson.Object); ok && data != nil {
				msg = pytext.Strip(strOr(or(data.Value("message"), data.Value("error"))))
			}
		}
		switch {
		case name != "" && msg != "" && !strings.HasPrefix(msg, name):
			return name + ": " + msg
		case msg != "":
			return msg
		default:
			return name
		}
	}
	return pytext.Strip(formatValue(v))
}

// opencodeUsage maps an OpenCode `step_finish` part onto ARK's standard
// integer usage keys.
func opencodeUsage(part *pyjson.Object) *pyjson.Object {
	out := pyjson.NewObject()
	if part == nil {
		return out
	}
	tokens, _ := part.Value("tokens").(*pyjson.Object)
	if tokens == nil {
		return out
	}
	if n, ok := pyIntValue(tokens.Value("input")); ok && n >= 0 {
		out.Set("input_tokens", n)
	}
	if n, ok := pyIntValue(tokens.Value("output")); ok && n >= 0 {
		out.Set("output_tokens", n)
	}
	if n, ok := pyIntValue(tokens.Value("reasoning")); ok && n >= 0 {
		out.Set("reasoning_tokens", n)
	}
	if cache, ok := tokens.Value("cache").(*pyjson.Object); ok && cache != nil {
		if n, ok := pyIntValue(cache.Value("read")); ok && n >= 0 {
			out.Set("cache_read_input_tokens", n)
		}
		if n, ok := pyIntValue(cache.Value("write")); ok && n >= 0 {
			out.Set("cache_creation_input_tokens", n)
		}
	}
	if n, ok := pyIntValue(tokens.Value("total")); ok && n >= 0 {
		out.Set("total_tokens", n)
	} else if out.Has("input_tokens") || out.Has("output_tokens") ||
		out.Has("cache_read_input_tokens") || out.Has("cache_creation_input_tokens") ||
		out.Has("reasoning_tokens") {
		in, _ := out.Value("input_tokens").(int64)
		o, _ := out.Value("output_tokens").(int64)
		cr, _ := out.Value("cache_read_input_tokens").(int64)
		cc, _ := out.Value("cache_creation_input_tokens").(int64)
		tot := in + o + cr + cc
		if tot == 0 {
			tot, _ = out.Value("reasoning_tokens").(int64)
		}
		out.Set("total_tokens", tot)
	}
	return out
}

func (b *transcriptBuilder) opencodeResetStderrTool() {
	b.opencode.stderrTool = nil
	b.opencode.stderrCmdCont = false
}

func (b *transcriptBuilder) opencodeErrorOnce(text string, at any, source string) {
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
	b.addError(text, at, source)
}

// opencodeEventObj parses one strictly guarded OpenCode `--format json` event
// object. Every OpenCode event carries `sessionID`, preventing collisions with
// Codex, Claude, Gemini, Antigravity, or DSH in mixed-harness sessions.
func (b *transcriptBuilder) opencodeEventObj(obj *pyjson.Object, at any) bool {
	if !obj.Has("sessionID") {
		return false
	}
	switch pytext.Lower(strOr(obj.Value("type"))) {
	case "step_start":
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		b.openAssistant = nil
		return true

	case "reasoning":
		part, ok := obj.Value("part").(*pyjson.Object)
		if !ok {
			return false
		}
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		if txt := pytext.Strip(strings.ReplaceAll(strOr(part.Value("text")), "\r\n", "\n")); txt != "" {
			b.addNotice(txt, at, "reasoning", "stdout")
		}
		return true

	case "text":
		part, ok := obj.Value("part").(*pyjson.Object)
		if !ok {
			return false
		}
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		text := strings.ReplaceAll(strOr(part.Value("text")), "\r\n", "\n")
		if pytext.Strip(text) != "" {
			b.addMessage("assistant", text, at, "stdout", true)
		}
		return true

	case "tool_use":
		part, ok := obj.Value("part").(*pyjson.Object)
		if !ok {
			return false
		}
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		name := firstString(part, "tool", "name")
		if name == "" {
			name = "tool"
		}
		rawID := firstString(part, "id", "callID", "partID")
		key := opencodeToolKey(rawID)
		state, _ := part.Value("state").(*pyjson.Object)
		status := "ok"
		var input any
		output := ""
		if state != nil {
			status = toolStatus(state.Value("status"), "ok")
			if state.Has("input") {
				input = safeJSON(state.Value("input"))
			}
			if input == nil {
				if title := pytext.Strip(strOr(state.Value("title"))); title != "" {
					input = title
				}
			}
			if state.Has("output") && state.Value("output") != nil {
				output = cleanOutput(formatValue(state.Value("output")))
			}
			if errMsg := opencodeErrorText(state.Value("error")); errMsg != "" {
				status = "error"
				if output == "" {
					output = errMsg
				} else if !strings.Contains(output, errMsg) {
					output = strings.TrimSpace(output + "\n" + errMsg)
				}
			}
		}
		tool := b.addToolCall(pyjson.NewObject("id", key, "name", name, "input", input,
			"status", "running", "at", at, "source", "stdout"))
		if status == "running" {
			if output != "" {
				tool.Set("output", output)
			}
			return true
		}
		b.addToolResult(pyjson.NewObject("id", tool.Value("id"), "name", name,
			"output", output, "status", status, "at", at))
		return true

	case "step_finish":
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		b.openAssistant = nil
		if part, ok := obj.Value("part").(*pyjson.Object); ok && part != nil {
			if n := opencodeUsage(part); n.Len() > 0 && pyjson.Truthy(n.Value("total_tokens")) {
				b.handleEvents([]*pyjson.Object{usageEvent(n)}, at, "stdout")
			}
			if cost, ok := opencodeFloat(part.Value("cost")); ok && cost > 0 {
				prev, _ := b.reported.Value("cost").(float64)
				b.reported.Set("cost", prev+cost)
			}
		}
		return true

	case "retry":
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		msg := opencodeErrorText(obj.Value("error"))
		attempt, _ := pyIntValue(obj.Value("attempt"))
		var text string
		switch {
		case attempt > 0 && msg != "":
			text = fmt.Sprintf("Retrying (attempt %d): %s", attempt, msg)
		case attempt > 0:
			text = fmt.Sprintf("Retrying (attempt %d)", attempt)
		case msg != "":
			text = "Retrying: " + msg
		default:
			text = "Retrying request"
		}
		b.addNotice(text, at, "warning", "stdout")
		return true

	case "background_wait":
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		var titles []string
		jobs, _ := obj.Value("jobs").([]any)
		for _, raw := range jobs {
			j, ok := raw.(*pyjson.Object)
			if !ok {
				continue
			}
			if label := firstString(j, "title", "kind", "id"); label != "" {
				titles = append(titles, label)
			}
		}
		var text string
		switch {
		case len(titles) == 1:
			text = "Waiting for 1 background job: " + titles[0]
		case len(titles) > 1:
			text = fmt.Sprintf("Waiting for %d background jobs: %s", len(titles), strings.Join(titles, ", "))
		case len(jobs) > 0:
			text = fmt.Sprintf("Waiting for %d background jobs", len(jobs))
		default:
			text = "Waiting for background jobs"
		}
		b.addNotice(text, at, "info", "stdout")
		return true

	case "error":
		if obj.Has("severity") || obj.Has("will_retry") {
			return false
		}
		b.seenOpenCode = true
		b.turnHarness = "opencode"
		b.opencodeResetStderrTool()
		msg := opencodeErrorText(obj.Value("error"))
		if msg == "" {
			msg = pytext.Strip(strOr(or(obj.Value("message"), obj.Value("text"))))
		}
		if msg == "" {
			msg = "OpenCode error"
		}
		b.opencodeErrorOnce(msg, at, "stdout")
		return true
	}
	return false
}

// opencodeBrokenLine handles an OpenCode JSON stdout line cut short by the log
// line limit so raw JSON never leaks and truncated tool_use lines remain
// visible as clean tool rows.
func (b *transcriptBuilder) opencodeBrokenLine(text string, at any) bool {
	if !opencodeBrokenRe.MatchString(text) || !opencodeBrokenSIDRe.MatchString(text) {
		return false
	}
	b.seenOpenCode = true
	b.turnHarness = "opencode"
	b.opencodeResetStderrTool()
	if strings.Contains(text, `"type":"tool_use"`) || strings.Contains(text, `"type": "tool_use"`) {
		name := "tool"
		if m := opencodeBrokenToolRe.FindStringSubmatch(text); m != nil {
			name = m[1]
		}
		var key any
		if m := opencodeBrokenIDRe.FindStringSubmatch(text); m != nil {
			key = opencodeToolKey(m[1])
		} else if m := opencodeBrokenAltIDRe.FindStringSubmatch(text); m != nil {
			key = opencodeToolKey(m[1])
		}
		status := "ok"
		if m := opencodeBrokenStatRe.FindStringSubmatch(text); m != nil {
			status = toolStatus(m[1], "ok")
		}
		tool := b.addToolCall(pyjson.NewObject("id", key, "name", name, "input", nil,
			"status", "running", "at", at, "source", "stdout"))
		b.addToolResult(pyjson.NewObject("id", tool.Value("id"), "name", name,
			"output", "(output too long; see the raw log)", "status", status, "at", at))
	} else if strings.Contains(text, `"type":"text"`) || strings.Contains(text, `"type": "text"`) {
		b.addNotice("(output too long; see the raw log)", at, "info", "stdout")
	}
	return true
}

// opencodeStderr parses legacy plain-text OpenCode stderr lines (sessions
// recorded without `--format json`) into clean tools, reasoning/status notices,
// and real errors.
func (b *transcriptBuilder) opencodeStderr(line string, at any) {
	trimmed := pytext.Strip(line)
	if trimmed == "" {
		return
	}
	if opencodeStepHeaderRe.MatchString(line) {
		b.opencodeResetStderrTool()
		b.openAssistant = nil
		return
	}
	if m := opencodeToolLineRe.FindStringSubmatch(line); m != nil {
		b.opencodeResetStderrTool()
		name := pytext.Strip(m[1])
		summary := pytext.Strip(m[2])
		var input any
		if summary != "" {
			if opencodeFileTools[pytext.Lower(name)] {
				input = pyjson.NewObject("path", summary)
			} else {
				input = summary
			}
		}
		tool := b.addToolCall(pyjson.NewObject("id", nil, "name", name, "input", input,
			"status", "running", "at", at, "source", "stderr"))
		b.addToolResult(pyjson.NewObject("id", tool.Value("id"), "name", name,
			"output", "", "status", "ok", "at", at))
		return
	}
	if m := opencodeCmdLineRe.FindStringSubmatch(line); m != nil {
		b.opencodeResetStderrTool()
		cmd := pytext.Strip(m[1])
		tool := b.addToolCall(pyjson.NewObject("id", nil, "name", "bash",
			"input", pyjson.NewObject("command", cmd), "status", "running", "at", at, "source", "stderr"))
		b.addToolResult(pyjson.NewObject("id", tool.Value("id"), "name", "bash",
			"output", "", "status", "ok", "at", at))
		b.opencode.stderrTool = tool
		b.opencode.stderrCmdCont = strings.HasSuffix(strings.TrimRight(cmd, " \t"), `\`)
		return
	}
	if m := opencodeThinkingRe.FindStringSubmatch(line); m != nil {
		b.opencodeResetStderrTool()
		txt := pytext.Strip(m[1])
		if txt == "" {
			txt = trimmed
		}
		b.addNotice(txt, at, "reasoning", "stderr")
		return
	}
	if opencodeBgWaitRe.MatchString(line) {
		b.opencodeResetStderrTool()
		b.addNotice(trimmed, at, "info", "stderr")
		return
	}
	if opencodeRetryRe.MatchString(line) {
		b.opencodeResetStderrTool()
		b.addNotice(trimmed, at, "warning", "stderr")
		return
	}
	if tool := b.opencode.stderrTool; tool != nil {
		if b.opencode.stderrCmdCont {
			if in, ok := tool.Value("input").(*pyjson.Object); ok && in != nil {
				prev := strOr(in.Value("command"))
				in.Set("command", truncate(prev+"\n"+line, maxTextChars))
			}
			b.opencode.stderrCmdCont = strings.HasSuffix(strings.TrimRight(line, " \t"), `\`)
			return
		}
		prev := strOr(tool.Value("output"))
		if prev == "" {
			tool.Set("output", truncate(line, maxTextChars))
		} else {
			tool.Set("output", truncate(prev+"\n"+line, maxTextChars))
		}
		tool.Set("completed_at", or(at, tool.Value("completed_at")))
		return
	}
	if opencodeErrorRe.MatchString(line) {
		b.opencodeErrorOnce(line, at, "stderr")
		return
	}
	b.addNotice(line, at, "info", "stderr")
}
