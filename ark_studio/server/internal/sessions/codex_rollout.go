// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Codex sub-agents (T-0205, 2026-11-30).  `codex exec --json` does not put
// the multi-agent tools on its event stream: a spawn_agent call, the
// sub-agent's own thread and its end are only in Codex's rollout files
// ($CODEX_HOME/sessions/YYYY/MM/DD/rollout-<time>-<thread id>.jsonl):
//
//   parent rollout  event_msg item_completed {item: {type: "SubAgentActivity",
//                   id: <call id>, kind: "started" | "interacted",
//                   agent_thread_id, agent_path, model, reasoning_effort}}
//   child rollout   session_meta {forked_from_id, source: {subagent:
//                   {thread_spawn: {parent_thread_id, agent_path,
//                   agent_nickname}}}}, a copy of the parent's history, then
//                   its own items and task_complete (it finished) or
//                   turn_aborted (stopped).
//
// While a Codex turn runs and when it ends, ARK reads the rollout of the
// session's threads and writes one Codex-shaped `collab_tool_call` item per
// sub-agent to the session log, so the transcript shows it and the session
// panel lists it under sub-agents with its real state
// (session-activity-model.js).  The item id is the spawn call id: a later
// line updates the same entry.  The sub-agent's own conversation is read
// from its rollout when its tab is opened (codex_subagent_transcript.go).
//
// A sub-agent of `codex exec` lives inside that one process: when the turn
// ends, Codex stops every sub-agent still running, often without writing
// that down.  The entry then says so ("stopped", interrupted), instead of
// the agent's claim that they run.
//
// Under `codex app-server` (codex_app.go) the server writes the sub-agents
// and their items to the log itself; the scans here do not run for those
// sessions.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// codexHome is Codex's state folder for a session environment.
func codexHome(env map[string]string) string {
	if v := strings.TrimSpace(env["CODEX_HOME"]); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		return v
	}
	home := env["HOME"]
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexRolloutPath finds the rollout file of a thread (newest day first).
// A path once found is remembered while the file is there.
func codexRolloutPath(home, threadID string) string {
	if home == "" || !nativeIDRe.MatchString(threadID) {
		return ""
	}
	key := home + "\x00" + threadID
	if v, ok := codexRolloutPaths.Load(key); ok {
		if fi, err := os.Stat(v.(string)); err == nil && fi.Mode().IsRegular() {
			return v.(string)
		}
		codexRolloutPaths.Delete(key)
	}
	matches, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+threadID+".jsonl"))
	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	path := matches[len(matches)-1]
	codexRolloutPaths.Store(key, path)
	return path
}

var codexRolloutPaths sync.Map // home + thread id -> rollout path

type rolloutLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// eachRolloutLine calls fn for every line of a rollout file.
func eachRolloutLine(path string, fn func(rolloutLine)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var r rolloutLine
		if json.Unmarshal(sc.Bytes(), &r) == nil {
			fn(r)
		}
	}
}

// codexSubagent is one sub-agent a Codex thread started.
type codexSubagent struct {
	CallID, Thread, Path, Nickname, Model, Effort string
	Status                                        string // running | completed | stopped | failed
	Reason, LastMessage, StartedAt, EndedAt       string
	LastAt                                        string // its last own rollout line
}

// codexParent is the followed rollout of a thread that spawns sub-agents.
type codexParent struct {
	mu     sync.Mutex
	tail   rolloutTail
	agents []codexSubagent
	seen   map[string]int
}

var codexParents rolloutCache[codexParent]

// sync reads the SubAgentActivity items the rollout gained (p.mu held).
func (p *codexParent) sync() {
	lines, reset := p.tail.read()
	if reset {
		p.agents, p.seen = nil, nil
	}
	if p.seen == nil {
		p.seen = map[string]int{}
	}
	for _, raw := range lines {
		if !bytes.Contains(raw, []byte("SubAgentActivity")) {
			continue
		}
		var r rolloutLine
		if json.Unmarshal(raw, &r) != nil || r.Type != "event_msg" {
			continue
		}
		var ev struct {
			Item struct {
				Type   string `json:"type"`
				ID     string `json:"id"`
				Kind   string `json:"kind"`
				Thread string `json:"agent_thread_id"`
				Path   string `json:"agent_path"`
				Model  string `json:"model"`
				Effort string `json:"reasoning_effort"`
			} `json:"item"`
		}
		if json.Unmarshal(r.Payload, &ev) != nil || ev.Item.Type != "SubAgentActivity" || ev.Item.Thread == "" {
			continue
		}
		if i, known := p.seen[ev.Item.Thread]; known || ev.Item.Kind != "started" {
			// "completed" (and other ends) of a known sub-agent: its own
			// rollout, read below, has the details.
			if known {
				switch ev.Item.Kind {
				case "started", "interacted":
					p.agents[i].Status, p.agents[i].EndedAt, p.agents[i].Reason = "running", "", ""
				case "completed":
					p.agents[i].Status, p.agents[i].EndedAt = "completed", r.Timestamp
				case "errored", "failed":
					p.agents[i].Status, p.agents[i].EndedAt = "failed", r.Timestamp
				case "interrupted", "shutdown", "closed":
					p.agents[i].Status, p.agents[i].EndedAt = "stopped", r.Timestamp
				}
			}
			continue
		}
		p.seen[ev.Item.Thread] = len(p.agents)
		p.agents = append(p.agents, codexSubagent{CallID: ev.Item.ID, Thread: ev.Item.Thread, Path: ev.Item.Path, Model: ev.Item.Model,
			Effort: ev.Item.Effort, Status: "running", StartedAt: r.Timestamp})
	}
}

// codexSubagents lists the sub-agents the thread `threadID` spawned, in the
// order they started, with the state their own rollout shows.  Both files
// are followed from where the last call stopped.
func codexSubagents(home, threadID string) []codexSubagent {
	path := codexRolloutPath(home, threadID)
	if path == "" {
		return nil
	}
	p := codexParents.get(path, func() *codexParent { return &codexParent{tail: rolloutTail{path: path}} })
	p.mu.Lock()
	p.sync()
	out := append([]codexSubagent(nil), p.agents...)
	p.mu.Unlock()
	for i := range out {
		readCodexChild(home, &out[i])
	}
	return out
}

// readCodexChild fills in a sub-agent's state from its own rollout
// (codex_subagent_transcript.go reads it, without the parent's history a
// spawned thread starts with).
func readCodexChild(home string, a *codexSubagent) {
	path := codexRolloutPath(home, a.Thread)
	if path == "" {
		return
	}
	c := codexChildFor(path, a.Thread)
	c.mu.Lock()
	c.sync("")
	st := c.state()
	c.mu.Unlock()
	if st.Nickname != "" {
		a.Nickname = st.Nickname
	}
	if st.Status != "" {
		a.Status, a.Reason, a.EndedAt = st.Status, st.Reason, st.EndedAt
	}
	if st.LastMessage != "" {
		a.LastMessage = st.LastMessage
	}
	a.LastAt = st.LastAt
}

// codexSubagentLine is the session-log line for one sub-agent: a Codex
// `collab_tool_call` item (transcript_codex.go).  `live` marks a line
// written while the turn runs; the others are written when it ended, so a
// "running" in them is stale (transcript_codex.go reads it as stopped).
func codexSubagentLine(a codexSubagent, live bool) string {
	label := strings.TrimPrefix(a.Path, "/root/")
	if label == "" {
		label = a.Nickname
	}
	item := map[string]any{
		"id": a.CallID, "type": "collab_tool_call", "tool": "spawn_agent", "status": "completed",
		"receiver_thread_ids": []string{a.Thread}, "agent_path": a.Path, "agent_nickname": a.Nickname,
		"description": label, "model": a.Model, "reasoning_effort": a.Effort,
		"agent_status": a.Status, "agent_status_reason": a.Reason, "last_message": codexSummary(a.LastMessage),
		"started_at": a.StartedAt, "ended_at": a.EndedAt,
	}
	if live {
		item["live"] = true
	}
	raw, _ := json.Marshal(map[string]any{"type": "item.completed", "item": item})
	return string(raw)
}

// codexLiveState is the running Codex process of a session: when its
// thread started (codexEffectiveStatus) and whether its turn has ended.
type codexLiveState struct {
	mu     sync.Mutex
	proc   *process
	turnAt time.Time
	ended  bool
}

var codexLive sync.Map // *Session -> *codexLiveState

// codexLiveEvery is how often a running Codex turn's sub-agents are read.
var codexLiveEvery = 4 * time.Second

// observeCodexThread remembers each Codex thread the session runs (a fresh
// `codex exec` starts a new one; a resumed one repeats its id) and starts
// following its sub-agents.
func (m *Manager) observeCodexThread(s *Session, line string) {
	if !strings.Contains(line, `"thread.started"`) {
		return
	}
	id := NativeSessionIDFromLine(line)
	if id == "" {
		return
	}
	m.mu.Lock()
	known := false
	for _, t := range s.codexThreads {
		known = known || t == id
	}
	if !known {
		s.codexThreads = append(s.codexThreads, id)
	}
	p := s.proc
	m.mu.Unlock()
	if p == nil || m.isCodexApp(s) {
		// The app server reports its sub-agents itself (codex_app.go).
		return
	}
	if v, ok := codexLive.Load(s); ok && v.(*codexLiveState).proc == p {
		return
	}
	st := &codexLiveState{proc: p, turnAt: time.Now()}
	codexLive.Store(s, st)
	go m.watchCodexSubagents(s, st)
}

// watchCodexSubagents writes the sub-agents' state to the log while the
// Codex process runs, so the session panel lists them during the turn.
func (m *Manager) watchCodexSubagents(s *Session, st *codexLiveState) {
	defer func() { _ = recover() }()
	tick := time.NewTicker(codexLiveEvery)
	defer tick.Stop()
	for range tick.C {
		st.mu.Lock()
		if st.ended || !st.proc.running() {
			st.mu.Unlock()
			codexLive.CompareAndDelete(s, st)
			return
		}
		m.codexSubagentsScan(s, true, st.turnAt)
		st.mu.Unlock()
	}
}

// codexSubagentsAfterTurn writes the sub-agents of the session's Codex
// threads to its log when a turn ends (finish, process.go).  A line is
// written again only when the sub-agent's state changed.
func (m *Manager) codexSubagentsAfterTurn(s *Session) {
	if v, ok := codexLive.Load(s); ok {
		st := v.(*codexLiveState)
		st.mu.Lock()
		st.ended = true
		defer func() {
			st.mu.Unlock()
			codexLive.CompareAndDelete(s, st)
		}()
	}
	m.mu.Lock()
	platform := strings.ToLower(strOr(s.Meta.Value("platform")))
	m.mu.Unlock()
	if platform != "codex" {
		return
	}
	time.Sleep(codexRolloutSettle)
	m.codexSubagentsScan(s, false, time.Time{})
}

// codexSubagentsScan reads the sub-agents of the session's Codex threads
// and writes the lines that changed.  `live`: the turn runs (a line is
// written when a sub-agent's state changes); else the turn has ended and
// a sub-agent still running was stopped with it.
func (m *Manager) codexSubagentsScan(s *Session, live bool, turnAt time.Time) {
	m.mu.Lock()
	if isCodexAppLocked(s) {
		m.mu.Unlock()
		return // the app server writes its sub-agents to the log itself (codex_app.go)
	}
	platform := strings.ToLower(strOr(s.Meta.Value("platform")))
	threads := append([]string(nil), s.codexThreads...)
	if native := strOr(s.Meta.Value("native_session_id")); native != "" && len(threads) == 0 {
		threads = []string{native}
	}
	if s.codexAgentsSeen == nil {
		s.codexAgentsSeen = map[string]string{}
	}
	m.mu.Unlock()
	if platform != "codex" || len(threads) == 0 {
		return
	}
	home := codexHome(nil)
	for _, thread := range threads {
		for _, a := range codexSubagents(home, thread) {
			if st, reason := codexEffectiveStatus(a.Status, a.LastAt, live, turnAt); st != a.Status {
				a.Status, a.Reason = st, reason
				if a.EndedAt == "" {
					// Its last sign of life (stable, so the line repeats as is).
					a.EndedAt = a.LastAt
				}
			}
			line := codexSubagentLine(a, live)
			m.mu.Lock()
			var same bool
			if live {
				// While the turn runs, only a new state is worth a line.
				same = s.codexAgentsSeen["state:"+a.CallID] == a.Status
			} else {
				same = s.codexAgentsSeen[a.CallID] == line
			}
			s.codexAgentsSeen[a.CallID], s.codexAgentsSeen["state:"+a.CallID] = line, a.Status
			m.mu.Unlock()
			if !same {
				m.appendEvent(s, "stdout", line, "")
			}
		}
	}
}

// codexRolloutSettle: Codex writes its sub-agents' turn_aborted just after
// the parent's turn.completed; the process has exited by now, so a short
// wait is enough.
var codexRolloutSettle = 300 * time.Millisecond
