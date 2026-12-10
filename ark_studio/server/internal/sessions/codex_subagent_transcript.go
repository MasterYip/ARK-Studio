// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// The conversation of a Codex sub-agent (2026-11-30).  A sub-agent's
// messages, reasoning summaries, commands and tool calls are not in the
// session log: Codex writes them to the sub-agent's own rollout file
// (codex_rollout.go).  When the web opens a Codex sub-agent tab
// (AgentTranscript with the spawn_agent call id), ARK reads that file and
// turns its items into the `exec --json` items transcript_codex.go already
// shows:
//
//   event_msg item_completed {item: {type: AgentMessage | Reasoning |
//       CommandExecution | FileChange | McpToolCall | WebSearch |
//       CollabAgentToolCall | ImageView | UserMessage, ...}}
//   event_msg task_started / task_complete / turn_aborted / error
//   response_item message / reasoning (the same ids as the items above;
//       older Codex versions only write these, with function_call and
//       function_call_output for the tools)
//
// A spawned sub-agent's rollout starts with a copy of its parent's history
// (session_meta.forked_from_id); its own part begins with the first line
// of its thread (thread_id) or the task message addressed to it.
//
// Each rollout file is read once and then followed from its last offset, so
// a live sub-agent costs one small read per poll.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	codexRolloutCacheMax = 32
	codexRolloutIdle     = 30 * time.Minute
	// Command output kept per item before the transcript's own cap.
	codexChildOutputChars = 4 * maxToolOutputChars
)

// rolloutTail follows a growing JSONL file from an offset.
type rolloutTail struct {
	path string
	off  int64
}

// read returns the complete lines appended since the last read; reset is
// true when the file shrank (it was replaced) and the lines start over.
func (t *rolloutTail) read() (lines [][]byte, reset bool) {
	f, err := os.Open(t.path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	if fi.Size() < t.off {
		t.off, reset = 0, true
	}
	if fi.Size() == t.off {
		return nil, reset
	}
	if _, err := f.Seek(t.off, io.SeekStart); err != nil {
		return nil, reset
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, reset
	}
	end := bytes.LastIndexByte(raw, '\n')
	if end < 0 {
		return nil, reset
	}
	t.off += int64(end + 1)
	for _, line := range bytes.Split(raw[:end], []byte{'\n'}) {
		if line = bytes.TrimSpace(line); len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines, reset
}

// rolloutCache keeps one parsed state per rollout file (the newest used
// codexRolloutCacheMax files).
type rolloutCache[T any] struct {
	mu sync.Mutex
	m  map[string]*rolloutEntry[T]
}

type rolloutEntry[T any] struct {
	v      *T
	usedAt time.Time
}

func (c *rolloutCache[T]) get(key string, create func() *T) *T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*rolloutEntry[T]{}
	}
	now := time.Now()
	if e := c.m[key]; e != nil {
		e.usedAt = now
		return e.v
	}
	if len(c.m) >= codexRolloutCacheMax {
		oldest := ""
		for k, e := range c.m {
			if now.Sub(e.usedAt) > codexRolloutIdle {
				delete(c.m, k)
				continue
			}
			if oldest == "" || e.usedAt.Before(c.m[oldest].usedAt) {
				oldest = k
			}
		}
		if len(c.m) >= codexRolloutCacheMax && oldest != "" {
			delete(c.m, oldest)
		}
	}
	v := create()
	c.m[key] = &rolloutEntry[T]{v: v, usedAt: now}
	return v
}

// codexChild is the parsed rollout of one sub-agent thread.
type codexChild struct {
	mu     sync.Mutex
	tail   rolloutTail
	thread string

	metaSeen, own, modern bool
	path, nickname        string // its agent path (/root/name) and nickname
	status, reason        string // running | completed | stopped | failed ("" before its own part)
	startedAt, endedAt    string
	lastAt, lastMessage   string
	legacy                map[string]string // older Codex: call id -> command ("" for other tools)

	b       *transcriptBuilder
	n       int
	prompt  string
	last    *pyjson.Object
	lastKey string
}

var codexChildren rolloutCache[codexChild]

func codexChildFor(path, thread string) *codexChild {
	return codexChildren.get(path, func() *codexChild {
		return &codexChild{tail: rolloutTail{path: path}, thread: thread}
	})
}

// sync reads what the rollout gained (c.mu held).  `prompt` is the task
// the parent gave, when it is known (the first user message).
func (c *codexChild) sync(prompt string) {
	if c.b == nil || (prompt != "" && c.prompt == "" && c.n == 0) {
		c.b, c.prompt = newTranscriptBuilder(TranscriptInput{Platform: "codex", Prompt: prompt}), prompt
	}
	lines, reset := c.tail.read()
	if reset {
		c.reset(prompt)
	}
	var entries []*pyjson.Object
	for _, raw := range lines {
		entries = append(entries, c.consume(raw)...)
	}
	if len(entries) > 0 {
		c.b.feed(transcriptRows(entries, nil, c.n, 0))
		c.n += len(entries)
		c.last = nil
	}
}

// reset forgets what was read (the file was replaced; c.mu held).
func (c *codexChild) reset(prompt string) {
	c.metaSeen, c.own, c.modern = false, false, false
	c.path, c.nickname, c.status, c.reason = "", "", "", ""
	c.startedAt, c.endedAt, c.lastAt, c.lastMessage = "", "", "", ""
	c.legacy, c.n, c.last, c.lastKey, c.prompt = nil, 0, nil, "", prompt
	c.b = newTranscriptBuilder(TranscriptInput{Platform: "codex", Prompt: prompt})
}

func codexEntry(at string, v any) *pyjson.Object {
	raw, _ := json.Marshal(v)
	return pyjson.NewObject("t", at, "line", string(raw))
}

func codexItemEntry(at, event string, item map[string]any) *pyjson.Object {
	return codexEntry(at, map[string]any{"type": event, "item": item})
}

func jsonStr(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func jsonMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// codexTexts joins the text parts of a content list ([{type, text}] or
// plain strings).
func codexTexts(v any, sep string) string {
	list, _ := v.([]any)
	var parts []string
	for _, raw := range list {
		switch p := raw.(type) {
		case string:
			if strings.TrimSpace(p) != "" {
				parts = append(parts, p)
			}
		case map[string]any:
			if t := jsonStr(p, "text"); strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, sep)
}

// codexArgv is a command as one line: the script of a `bash -lc` wrapper,
// else the words joined.
func codexArgv(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var words []string
		for _, w := range c {
			if s, ok := w.(string); ok {
				words = append(words, s)
			}
		}
		if n := len(words); n >= 3 {
			switch words[n-2] {
			case "-lc", "-c", "-Command", "/c", "/C":
				return words[n-1]
			}
		}
		return strings.Join(words, " ")
	}
	return ""
}

// consume handles one rollout line and returns the session-log entries the
// transcript builder gets for it.
func (c *codexChild) consume(raw []byte) []*pyjson.Object {
	var r rolloutLine
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	var p map[string]any
	if json.Unmarshal(r.Payload, &p) != nil || p == nil {
		return nil
	}
	ptype := jsonStr(p, "type")
	if r.Type == "session_meta" {
		if c.metaSeen {
			return nil // the parent's meta inside the copied history
		}
		c.metaSeen = true
		c.own = jsonStr(p, "forked_from_id") == ""
		if spawn := jsonMap(jsonMap(jsonMap(p["source"])["subagent"])["thread_spawn"]); spawn != nil {
			c.path, c.nickname = jsonStr(spawn, "agent_path"), jsonStr(spawn, "agent_nickname")
		}
		if v := jsonStr(p, "agent_nickname"); v != "" {
			c.nickname = v
		}
		return nil
	}
	if !c.metaSeen {
		c.metaSeen, c.own = true, true
	}
	if !c.own {
		if jsonStr(p, "thread_id") == c.thread || (ptype == "agent_message" && c.path != "" && jsonStr(p, "recipient") == c.path) {
			c.own = true
		} else {
			return nil // the parent's history the sub-agent started with
		}
	}
	at := r.Timestamp
	if at != "" {
		c.lastAt = at
	}
	switch r.Type {
	case "event_msg":
		return c.event(p, ptype, at)
	case "response_item":
		return c.responseItem(p, ptype, at)
	}
	return nil
}

func (c *codexChild) event(p map[string]any, ptype, at string) []*pyjson.Object {
	switch ptype {
	case "task_started":
		c.status, c.reason, c.endedAt = "running", "", ""
		if c.startedAt == "" {
			c.startedAt = at
		}
	case "task_complete":
		c.status, c.reason, c.endedAt = "completed", "", at
		if m := jsonStr(p, "last_agent_message"); m != "" {
			c.lastMessage = m
		}
		return []*pyjson.Object{codexEntry(at, map[string]any{"type": "turn.completed"})}
	case "turn_aborted":
		c.status, c.reason, c.endedAt = "stopped", jsonStr(p, "reason"), at
		return []*pyjson.Object{codexEntry(at, map[string]any{"type": "turn.completed"})}
	case "error":
		msg := jsonStr(p, "message")
		if !strings.Contains(strings.ToLower(msg), "reconnecting") {
			c.status, c.endedAt = "failed", at
		}
		return []*pyjson.Object{codexEntry(at, map[string]any{"type": "error", "message": msg})}
	case "item_started", "item_updated", "item_completed":
		c.modern = true
		item := jsonMap(p["item"])
		if item == nil {
			return nil
		}
		event := "item." + strings.TrimPrefix(ptype, "item_")
		if jsonStr(item, "type") == "UserMessage" {
			if event != "item.completed" {
				return nil
			}
			return c.input(codexTexts(item["content"], "\n"), at)
		}
		if conv := c.convertItem(item); conv != nil {
			return []*pyjson.Object{codexItemEntry(at, event, conv)}
		}
	}
	return nil
}

func (c *codexChild) input(text, at string) []*pyjson.Object {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return []*pyjson.Object{pyjson.NewObject("t", at, "line", text, "kind", "input")}
}

// convertItem maps a rollout item onto the `exec --json` item shape.
func (c *codexChild) convertItem(item map[string]any) map[string]any {
	id := jsonStr(item, "id")
	status := jsonStr(item, "status")
	switch jsonStr(item, "type") {
	case "AgentMessage":
		text := codexTexts(item["content"], "\n")
		if text == "" {
			text = jsonStr(item, "text")
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		c.lastMessage = text
		return map[string]any{"id": id, "type": "agent_message", "text": text}
	case "Reasoning":
		text := codexTexts(item["summary_text"], "\n\n")
		if text == "" {
			text = codexTexts(item["summary"], "\n\n")
		}
		if strings.TrimSpace(text) == "" {
			return nil // encrypted reasoning: nothing to show
		}
		return map[string]any{"id": id, "type": "reasoning", "text": text}
	case "CommandExecution":
		out := map[string]any{"id": id, "type": "command_execution", "command": codexArgv(item["command"]),
			"aggregated_output": truncate(jsonStr(item, "aggregated_output"), codexChildOutputChars), "status": status}
		if v, ok := item["exit_code"]; ok && v != nil {
			out["exit_code"] = v
		}
		return out
	case "FileChange":
		var changes []any
		list, _ := item["changes"].([]any)
		for _, raw := range list {
			ch := jsonMap(raw)
			kind := jsonStr(ch, "kind")
			if k := jsonMap(ch["kind"]); k != nil {
				kind = jsonStr(k, "type")
			}
			changes = append(changes, map[string]any{"path": jsonStr(ch, "path"), "kind": kind})
		}
		return map[string]any{"id": id, "type": "file_change", "changes": changes, "status": status}
	case "McpToolCall":
		return map[string]any{"id": id, "type": "mcp_tool_call", "server": item["server"], "tool": item["tool"],
			"arguments": item["arguments"], "result": item["result"], "error": item["error"], "status": status}
	case "WebSearch":
		return map[string]any{"id": id, "type": "web_search", "query": item["query"], "status": status}
	case "CollabAgentToolCall":
		return map[string]any{"id": id, "type": "collab_tool_call", "tool": item["tool"], "status": status,
			"receiver_thread_ids": item["receiver_thread_ids"], "agents_states": item["agents_states"], "prompt": item["prompt"]}
	case "ImageView":
		return map[string]any{"id": id, "type": "view_image", "path": item["path"], "status": "completed"}
	case "SubAgentActivity", "":
		// Messages to other agents (their text is encrypted) and the
		// sub-agent's own spawns: the collab calls above show them.
		return nil
	}
	// A newer item type: transcript_codex.go shows it with its fields.
	out := map[string]any{}
	for k, v := range item {
		out[k] = v
	}
	out["type"] = codexSnake(jsonStr(item, "type"))
	return out
}

func codexSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

var codexLegacyShell = set("shell", "exec_command", "local_shell", "container.exec", "shell_command")

func (c *codexChild) responseItem(p map[string]any, ptype, at string) []*pyjson.Object {
	id := jsonStr(p, "id")
	switch ptype {
	case "message":
		text := codexTexts(p["content"], "\n")
		switch jsonStr(p, "role") {
		case "assistant":
			if strings.TrimSpace(text) == "" {
				return nil
			}
			c.lastMessage = text
			// The same id as the AgentMessage item: one block.
			return []*pyjson.Object{codexItemEntry(at, "item.completed", map[string]any{"id": id, "type": "agent_message", "text": text})}
		case "user":
			if c.modern || strings.HasPrefix(strings.TrimSpace(text), "<") {
				return nil
			}
			return c.input(text, at)
		}
	case "reasoning":
		text := codexTexts(p["summary"], "\n\n")
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return []*pyjson.Object{codexItemEntry(at, "item.completed", map[string]any{"id": id, "type": "reasoning", "text": text})}
	case "agent_message":
		// A message from another agent: the part after the routing header,
		// when it is not encrypted.
		list, _ := p["content"].([]any)
		var parts []string
		for _, raw := range list {
			part := jsonMap(raw)
			if jsonStr(part, "type") != "input_text" {
				continue
			}
			t := jsonStr(part, "text")
			if i := strings.Index(t, "Payload:\n"); i >= 0 && strings.HasPrefix(t, "Message Type:") {
				t = t[i+len("Payload:\n"):]
			}
			if strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
		return c.input(strings.Join(parts, "\n"), at)
	case "function_call", "custom_tool_call", "local_shell_call":
		if c.modern {
			return nil // the items above show these
		}
		callID := jsonStr(p, "call_id")
		if callID == "" {
			callID = id
		}
		name := jsonStr(p, "name")
		var args any = jsonStr(p, "input")
		if a := jsonStr(p, "arguments"); a != "" {
			var parsed any
			if json.Unmarshal([]byte(a), &parsed) == nil {
				args = parsed
			} else {
				args = a
			}
		}
		if c.legacy == nil {
			c.legacy = map[string]string{}
		}
		if codexLegacyShell[name] || ptype == "local_shell_call" {
			am := jsonMap(args)
			cmd := codexArgv(am["command"])
			if cmd == "" {
				cmd = codexArgv(am["cmd"])
			}
			if cmd == "" {
				cmd = codexArgv(jsonMap(p["action"])["command"])
			}
			c.legacy[callID] = "\x00" + cmd
			return []*pyjson.Object{codexItemEntry(at, "item.started", map[string]any{"id": callID, "type": "command_execution",
				"command": cmd, "status": "in_progress"})}
		}
		c.legacy[callID] = name
		return []*pyjson.Object{codexItemEntry(at, "item.started", map[string]any{"id": callID, "type": "mcp_tool_call",
			"tool": name, "arguments": args, "status": "in_progress"})}
	case "function_call_output", "custom_tool_call_output":
		callID := jsonStr(p, "call_id")
		known, ok := c.legacy[callID]
		if c.modern || !ok {
			return nil
		}
		delete(c.legacy, callID)
		out := jsonStr(p, "output")
		if out == "" {
			out = codexTexts(p["output"], "\n")
		}
		var exit any
		var wrapped struct {
			Output   string `json:"output"`
			Metadata struct {
				ExitCode *int `json:"exit_code"`
			} `json:"metadata"`
		}
		if json.Unmarshal([]byte(out), &wrapped) == nil && wrapped.Output != "" {
			out = wrapped.Output
			if wrapped.Metadata.ExitCode != nil {
				exit = *wrapped.Metadata.ExitCode
			}
		}
		out = truncate(out, codexChildOutputChars)
		if cmd, isShell := strings.CutPrefix(known, "\x00"); isShell {
			item := map[string]any{"id": callID, "type": "command_execution", "command": cmd, "aggregated_output": out, "status": "completed"}
			if exit != nil {
				item["exit_code"] = exit
			}
			return []*pyjson.Object{codexItemEntry(at, "item.completed", item)}
		}
		return []*pyjson.Object{codexItemEntry(at, "item.completed", map[string]any{"id": callID, "type": "mcp_tool_call", "tool": known,
			"result": map[string]any{"content": []any{map[string]any{"type": "text", "text": out}}}, "status": "completed"})}
	}
	return nil
}

// codexChildState is a sub-agent's state as its rollout shows it.
type codexChildState struct {
	Status, Reason, StartedAt, EndedAt, LastAt, LastMessage, Nickname, Path string
}

func (c *codexChild) state() codexChildState {
	return codexChildState{Status: c.status, Reason: c.reason, StartedAt: c.startedAt, EndedAt: c.endedAt, LastAt: c.lastAt,
		LastMessage: c.lastMessage, Nickname: c.nickname, Path: c.path}
}

// codexEffectiveStatus: a sub-agent of `codex exec` lives only as long as
// the process that started it.  One that its rollout shows running is
// stopped ("interrupted") when the session's Codex process is gone, or when
// it was last active before the running process started (an earlier turn's
// sub-agent that Codex ended without writing it down).
func codexEffectiveStatus(status, lastAt string, alive bool, turnAt time.Time) (string, string) {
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

// codexProcessAlive: the session's agent process runs, and since when (the
// start of its Codex thread, codex_rollout.go).
func (m *Manager) codexProcessAlive(s *Session) (bool, time.Time) {
	m.mu.Lock()
	platform := pytext.Lower(strOr(s.Meta.Value("platform")))
	p := s.proc
	m.mu.Unlock()
	if platform != "codex" || p == nil || !p.running() {
		return false, time.Time{}
	}
	var at time.Time
	if v, ok := codexLive.Load(s); ok {
		st := v.(*codexLiveState)
		if st.proc == p {
			at = st.turnAt
		}
	}
	return true, at
}

// codexChildThread is the Codex thread of a spawn_agent call in a session's
// transcript (including historical Codex turns after switching harnesses), or "".
func codexChildThread(platform string, call *pyjson.Object) string {
	if call == nil || strOr(call.Value("name")) != "spawn_agent" {
		return ""
	}
	task, _ := call.Value("task").(*pyjson.Object)
	if task == nil {
		return ""
	}
	if pytext.Lower(platform) != "codex" &&
		strOr(task.Value("subagent_type")) != "Codex sub-agent" &&
		!strings.HasPrefix(strOr(call.Value("id")), "codex-") {
		return ""
	}
	thread := strOr(task.Value("id"))
	if !nativeIDRe.MatchString(thread) {
		return ""
	}
	return thread
}

// codexAgentTranscript is AgentTranscript for a Codex sub-agent: its own
// rollout as a transcript.
func (m *Manager) codexAgentTranscript(s *Session, agent, thread string, call *pyjson.Object, o TranscriptOptions) (*pyjson.Object, error) {
	input := objOr(call.Value("input"))
	task, _ := call.Value("task").(*pyjson.Object)
	prompt := strOr(input.Value("prompt"))
	alive, turnAt := m.codexProcessAlive(s)

	var data, found *pyjson.Object
	var st codexChildState
	path := codexRolloutPath(codexHome(nil), thread)
	if path == "" {
		if task != nil {
			st.Status, st.LastMessage = strOr(task.Value("status")), strOr(task.Value("summary"))
		}
	}
	status, reason := "", ""
	if path != "" {
		c := codexChildFor(path, thread)
		c.mu.Lock()
		c.sync(prompt)
		st = c.state()
		status, reason = codexEffectiveStatus(st.Status, st.LastAt, alive, turnAt)
		shown := "stopped"
		if status == "running" {
			shown = "running"
		}
		in := TranscriptInput{SessionID: s.ID, Status: shown, Platform: "codex"}
		key := shown
		if c.last == nil || c.lastKey != key {
			c.last, c.lastKey = c.b.finalize(in), key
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
		c.mu.Unlock()
	} else {
		status, reason = codexEffectiveStatus(st.Status, "", alive, turnAt)
		if status == "running" {
			status = "stopped"
		}
		b := newTranscriptBuilder(TranscriptInput{Platform: "codex", Prompt: prompt})
		data = b.finalize(TranscriptInput{SessionID: s.ID, Status: "stopped", Platform: "codex",
			Notice: "Codex's session file for this sub-agent is not on this server."})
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
	if st.LastMessage != "" {
		agentTask.Set("summary", codexSummary(st.LastMessage))
	}
	data.Set("signature", strOr(data.Value("signature"))+"|"+status+"|"+reason)
	data.Set("agent", pyjson.NewObject("id", agent, "name", call.Value("name"), "description", input.Value("description"),
		"subagent_type", input.Value("subagent_type"), "model", input.Value("model"), "status", status, "reason", reason,
		"thread_id", thread, "nickname", st.Nickname, "task", agentTask, "output", lastChars(st.LastMessage, 4000)))
	return shapeTranscript(data, found, o), nil
}

// codexSummary is a sub-agent's last message as the one-line summary the
// session panel shows (its last line): whitespace folded, cut with "…" (a
// "[truncated]" marker would be all the panel shows).
func codexSummary(text string) string {
	text = strings.TrimSpace(text)
	text = strings.TrimSpace(strings.TrimSuffix(text, "…[truncated]"))
	text = strings.Join(strings.Fields(text), " ")
	if pytext.Len(text) > maxTaskText {
		text = strings.TrimSpace(pytext.Prefix(text, maxTaskText-1)) + "…"
	}
	return text
}
