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
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// dshTranscriptState tracks DSH `--json` stream state within transcriptBuilder.
type dshTranscriptState struct {
	open          *pyjson.Object // current open assistant message from `text` event(s)
	lastText      string         // accumulated text of the latest committed assistant message in this turn
	lastTruncated bool           // whether the latest `text` event was truncated at 8 KiB
}

var (
	dshBrokenRe       = regexp.MustCompile(`^\{\s*"type"\s*:\s*"(?:tool_result|tool_call|text|thinking|final|error|status|session)"`)
	dshBrokenCallIDRe = regexp.MustCompile(`"callId"\s*:\s*"([^"]{1,200})"`)
)

func dshToolKey(callID string) any {
	if callID == "" {
		return nil
	}
	return "dsh-" + callID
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
		b.addToolCall(pyjson.NewObject("id", dshToolKey(callID), "name", name,
			"input", input, "status", "running", "at", at, "source", "stdout"))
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
		return true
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
				return true
			}
			return false
		}
		b.seenDsh = true
		b.turnHarness = "dsh"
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
