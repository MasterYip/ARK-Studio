// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// DeepSeek Harness sub-agent transcripts (T-0826).
//
// DSH's `subagent` tool returns only a start receipt on the parent's stdout;
// the child's own conversation (reasoning, text, tool calls and results) is
// persisted by DSH as a separate child Session under
// `$DSH_HOME/sessions/<project-key>/<child-id>/session.v4.jsonl.zstd`.  The
// parent session log records `subagent/catalog` events mapping the sub-agent
// name to its child id.  Without reading those files AgentTranscript returns a
// valid but empty transcript for a DSH sub-agent, which is what Android (and
// the web) showed as "No transcript yet".
//
// This file maps the child log's v4 events onto the DSH `--json` events
// transcript_dsh.go already parses.  When the child file is genuinely
// unavailable it returns the sub-agent's prompt plus a clear notice instead of
// an empty transcript.

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

type dshChildState struct {
	lastMessage string
	endedAt     string
}

type dshChild struct {
	mu      sync.Mutex
	path    string
	size    int64
	modTime time.Time
	loaded  bool
	b       *transcriptBuilder
	last    *pyjson.Object
	lastKey string
	state   dshChildState
}

var dshChildren = rolloutCache[dshChild]{}

func dshChildFor(path string) *dshChild {
	return dshChildren.get(path, func() *dshChild {
		return &dshChild{path: path}
	})
}

func (c *dshChild) syncLocked(prompt string, promptAt any, fallbackAt any) error {
	fi, err := os.Stat(c.path)
	if err != nil {
		return err
	}
	if c.loaded && fi.Size() == c.size && fi.ModTime().Equal(c.modTime) {
		return nil
	}
	raw, err := dshDecodeSessionLog(c.path)
	if err != nil {
		return err
	}
	entries, state, hasUser := dshChildEntries(raw, strOr(fallbackAt))
	in := TranscriptInput{Platform: "dsh"}
	if !hasUser {
		in.Prompt, in.PromptAt = prompt, promptAt
	}
	b := newTranscriptBuilder(in)
	if len(entries) > 0 {
		b.feed(transcriptRows(entries, nil, 0, 0))
	}
	c.size, c.modTime = fi.Size(), fi.ModTime()
	c.b = b
	c.last = nil
	c.lastKey = ""
	c.state = state
	c.loaded = true
	return nil
}

func dshMillisISO(v any) string {
	switch t := v.(type) {
	case float64:
		if t > 0 {
			return time.UnixMilli(int64(t)).UTC().Format(time.RFC3339Nano)
		}
	case int64:
		if t > 0 {
			return time.UnixMilli(t).UTC().Format(time.RFC3339Nano)
		}
	case json.Number:
		if n, err := t.Int64(); err == nil && n > 0 {
			return time.UnixMilli(n).UTC().Format(time.RFC3339Nano)
		}
	case string:
		return t
	}
	return ""
}

func mapVal(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func listVal(v any) []any {
	l, _ := v.([]any)
	return l
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func dshArguments(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return map[string]any{}
	}
	var parsed any
	if json.Unmarshal([]byte(s), &parsed) == nil {
		return parsed
	}
	return s
}

func dshResultText(v any) string {
	var out strings.Builder
	for _, raw := range listVal(v) {
		if b := mapVal(raw); b != nil && strVal(b["type"]) == "text" {
			out.WriteString(strVal(b["text"]))
		}
	}
	return out.String()
}

func dshUserText(v any) string {
	var parts []string
	for _, raw := range listVal(v) {
		if b := mapVal(raw); b != nil && strVal(b["type"]) == "text" {
			if text := strVal(b["text"]); strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// dshChildEntries maps a DSH v4 child session log onto the DSH --json events
// transcript_dsh.go consumes.  It returns the log rows and the child's last
// assistant text/end time for the agent summary.
func dshChildEntries(raw []byte, fallbackAt string) (entries []*pyjson.Object, state dshChildState, hasUser bool) {
	lastAt := ""
	var pendingUsage map[string]any
	emit := func(at string, ev map[string]any) {
		if at == "" {
			at = lastAt
		}
		if at == "" {
			at = fallbackAt
		}
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		entries = append(entries, pyjson.NewObject("t", at, "line", string(b)))
	}
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var rec map[string]any
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		typ := strVal(rec["type"])
		at := dshMillisISO(rec["time"])
		if at != "" {
			lastAt = at
		} else {
			at = lastAt
		}
		data := mapVal(rec["data"])
		switch typ {
		case "turn/start":
			emit(at, map[string]any{"type": "status", "phase": "turn_start", "turn": data["turn"]})
		case "step/start":
			emit(at, map[string]any{"type": "status", "phase": "step_start", "turn": data["turn"], "step": data["step"]})
		case "step/end":
			ev := map[string]any{"type": "status", "phase": "step_end", "turn": data["turn"], "step": data["step"]}
			if len(pendingUsage) > 0 {
				ev["usage"] = pendingUsage
				pendingUsage = nil
			}
			emit(at, ev)
		case "assistant/message":
			msg := mapVal(data["message"])
			var text strings.Builder
			for _, rawBlock := range listVal(msg["content"]) {
				block := mapVal(rawBlock)
				if block == nil {
					continue
				}
				textValue := strVal(block["text"])
				switch strVal(block["type"]) {
				case "reasoning":
					if strings.TrimSpace(textValue) != "" {
						emit(at, map[string]any{"type": "thinking", "text": textValue})
					}
				case "text":
					if strings.TrimSpace(textValue) != "" {
						text.WriteString(textValue)
						emit(at, map[string]any{"type": "text", "text": textValue})
					}
				}
			}
			if strings.TrimSpace(text.String()) != "" {
				state.lastMessage = text.String()
			}
			if u := mapVal(data["usage"]); len(u) > 0 {
				pendingUsage = u
			}
		case "tool/call":
			name := strVal(data["name"])
			if name == "" {
				name = "tool"
			}
			emit(at, map[string]any{
				"type": "tool_call", "callId": strVal(data["callId"]),
				"tool": name, "input": dshArguments(data["arguments"]),
			})
		case "tool/result":
			if op := strVal(rec["surfaceOp"]); op != "" && op != "append" {
				continue
			}
			msg := mapVal(data["message"])
			callID := strVal(msg["toolCallId"])
			if callID == "" {
				callID = strVal(data["callId"])
			}
			status := "completed"
			if isErr, _ := msg["isError"].(bool); isErr {
				status = "error"
			}
			ev := map[string]any{
				"type": "tool_result", "callId": callID,
				"status": status, "result": dshResultText(msg["content"]),
			}
			if errObj := mapVal(data["error"]); len(errObj) > 0 {
				ev["error"] = errObj
			}
			emit(at, ev)
		case "user/message":
			src := mapVal(data["source"])
			if strVal(src["kind"]) == "runtime-context" {
				continue
			}
			text := dshUserText(data["content"])
			if strings.TrimSpace(text) == "" {
				continue
			}
			hasUser = true
			emit(at, map[string]any{
				"type": "user",
				"message": map[string]any{
					"role":    "user",
					"content": []any{map[string]any{"type": "text", "text": text}},
				},
			})
		case "turn/end":
			if at != "" {
				state.endedAt = at
			}
		}
	}
	return entries, state, hasUser
}

// dshSubagentCall reports whether a parent transcript tool item is a DSH
// subagent call whose transcript is served from the child session log.
func dshSubagentCall(platform string, call *pyjson.Object) bool {
	if call == nil || call.Value("type") != "tool" {
		return false
	}
	if !strings.EqualFold(strOr(call.Value("name")), "subagent") {
		return false
	}
	if strings.EqualFold(platform, "dsh") || strings.HasPrefix(strOr(call.Value("id")), "dsh-") {
		return true
	}
	if task, _ := call.Value("task").(*pyjson.Object); task != nil {
		return strings.HasPrefix(strOr(task.Value("id")), "dsh-agent:")
	}
	return false
}

func (m *Manager) dshAgentTranscript(s *Session, agent string, call *pyjson.Object, o TranscriptOptions,
	parentStatus string) (*pyjson.Object, error) {
	input := objOr(call.Value("input"))
	task, _ := call.Value("task").(*pyjson.Object)
	name := dshSubagentName(call)
	prompt := firstString(input, "prompt", "Prompt")
	description := firstString(input, "description", "Description")
	status := "stopped"
	if strOr(call.Value("status")) == "running" && activeStatuses[parentStatus] {
		status = "running"
	}
	if task != nil {
		if ts := strings.ToLower(strOr(task.Value("status"))); ts == "running" && activeStatuses[parentStatus] {
			status = "running"
		}
	}
	callAt := call.Value("at")
	path, childID := dshChildLog(s, name, description)
	var data, found *pyjson.Object
	var state dshChildState
	usedFile := false
	if path != "" {
		c := dshChildFor(path)
		c.mu.Lock()
		syncErr := c.syncLocked(prompt, callAt, callAt)
		if c.loaded && c.b != nil && (syncErr == nil || c.last != nil) {
			shown := status
			if shown == "" {
				shown = "stopped"
			}
			in := TranscriptInput{SessionID: s.ID, Status: shown, Platform: "dsh"}
			if c.last == nil || c.lastKey != shown {
				c.last, c.lastKey = c.b.finalize(in), shown
			}
			data = c.last.Copy()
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
			state = c.state
			usedFile = true
		}
		c.mu.Unlock()
	}
	if !usedFile {
		shown := status
		if shown == "" {
			shown = "stopped"
		}
		notice := "DeepSeek Harness's session file for this sub-agent is not on this server."
		if path != "" {
			notice = "DeepSeek Harness's transcript for this sub-agent could not be read on this server."
		} else if status == "running" {
			notice = "Waiting for DeepSeek Harness sub-agent transcript."
		}
		b := newTranscriptBuilder(TranscriptInput{Platform: "dsh", Prompt: prompt, PromptAt: callAt})
		data = b.finalize(TranscriptInput{SessionID: s.ID, Status: shown, Platform: "dsh", Notice: notice})
	}
	if o.Item != "" && found == nil {
		return m.TranscriptPage(s.ID, TranscriptOptions{Item: o.Item, Image: o.Image})
	}
	agentTask := pyjson.NewObject()
	if task != nil {
		agentTask = task.Copy()
	}
	agentTask.Set("status", status)
	if state.endedAt != "" && status != "running" {
		agentTask.Set("ended_at", state.endedAt)
	}
	if state.lastMessage != "" {
		agentTask.Set("summary", codexSummary(state.lastMessage))
	}
	output := call.Value("output")
	if state.lastMessage != "" {
		output = lastChars(state.lastMessage, 4000)
	}
	data.Set("signature", strOr(data.Value("signature"))+"|"+status+"|"+name)
	data.Set("agent", pyjson.NewObject("id", agent, "name", call.Value("name"),
		"description", input.Value("description"), "subagent_type", input.Value("subagent_type"),
		"model", input.Value("model"), "status", status, "agent_name", name, "session_id", childID,
		"task", agentTask, "output", output))
	return shapeTranscript(data, found, o), nil
}
