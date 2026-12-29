// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bytes"
	"encoding/binary"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/compat/pyurl"
)

// The session transcript is rebuilt from the logs on every poll; a long
// stream-json session has megabytes of log, so each session keeps its
// builder and feeds it only the lines appended since the last request.  A
// log that shrank (or a different prompt) starts over.  Unlike a one-off
// BuildTranscript, the cached builder keeps every line (no MaxSourceLines
// window), so sub-agents and background tasks started early stay known.

const (
	transcriptCacheIdle = 15 * time.Minute
	transcriptCacheMax  = 64
	// Tool output sent with a transcript page; ?item=<id> returns the item
	// with its output as kept by the builder (maxToolOutputChars).
	transcriptPreviewChars    = 4000
	untailedItems             = 1500
	agyBusyReconcileTTL       = 1 * time.Second
	agyHistoricalReconcileTTL = 30 * time.Second
)

// transcriptLiveTailBytes bounds how much of an oversized stdout/stderr log the
// live transcript builder parses. A 150 MB session otherwise costs seconds on
// the first poll and hundreds of MB of builder memory; the full log stays on
// disk untouched, and the reply points at it (truncated/log_path). T-0541.
var transcriptLiveTailBytes int64 = 16 << 20

type transcriptCache struct {
	mu                    sync.Mutex
	key                   string
	b                     *transcriptBuilder
	outOff, errOff        int64
	outN, errN            int
	usedAt                time.Time
	lastKey               string
	last                  *pyjson.Object
	busyValid             bool
	busyOutOff            int64
	busyErrOff            int64
	busyItemsN            int
	busyStats             busyStats
	truncated             bool
	truncatedFrom         int64
	agyReconciled         bool
	agyReconciledAt       time.Time
	agyReconciledOutOff   int64
	agyReconciledPlatform string
	agyReconciledAlive    bool
	agyReconciledStamp    uint64
}

type transcriptCaches struct {
	mu sync.Mutex
	m  map[string]*transcriptCache
}

// cachedUsage returns the last parsed usage object for session id if already
// resident in memory (zero disk I/O), or nil otherwise.
func (m *Manager) cachedUsage(id string) *pyjson.Object {
	m.tcache.mu.Lock()
	c := m.tcache.m[id]
	m.tcache.mu.Unlock()
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last != nil {
		if u, ok := c.last.Value("usage").(*pyjson.Object); ok && u != nil {
			return u.Copy()
		}
	}
	return nil
}

func (m *Manager) transcriptCacheFor(id string) *transcriptCache {
	m.tcache.mu.Lock()
	defer m.tcache.mu.Unlock()
	if m.tcache.m == nil {
		m.tcache.m = map[string]*transcriptCache{}
	}
	now := time.Now()
	c := m.tcache.m[id]
	if c == nil {
		if len(m.tcache.m) >= transcriptCacheMax {
			var oldest string
			for k, v := range m.tcache.m {
				if now.Sub(v.usedAt) > transcriptCacheIdle || oldest == "" || v.usedAt.Before(m.tcache.m[oldest].usedAt) {
					oldest = k
				}
			}
			delete(m.tcache.m, oldest)
		}
		c = &transcriptCache{}
		m.tcache.m[id] = c
	}
	c.usedAt = now
	return c
}

// readNewEntries returns the log entries appended since `off` (complete
// lines only), the new offset, ok, and the offset a tail read started at
// (0 when the whole range was read).  An oversized log is read from its last
// transcriptLiveTailBytes only, on a line boundary, so one huge transcript
// cannot make every poll rebuild every line.  The full log stays on disk.
func readNewEntries(s *Session, stream string, off int64) ([]*pyjson.Object, int64, bool, int64) {
	path := filepath.Join(s.Folder, stream+".jsonl")
	s.logMu.Lock()
	defer s.logMu.Unlock()
	fh, err := os.Open(path)
	if err != nil {
		return nil, off, off == 0, 0
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, off, off == 0, 0
	}
	if fi.Size() < off {
		return nil, 0, false, 0
	}
	if fi.Size() == off {
		return nil, off, true, 0
	}
	start, tailFrom := off, int64(0)
	if start == 0 && fi.Size() > transcriptLiveTailBytes {
		start = fi.Size() - transcriptLiveTailBytes
		if start < 0 {
			start = 0
		}
		tailFrom = start
	}
	if _, err := fh.Seek(start, io.SeekStart); err != nil {
		return nil, off, false, 0
	}
	raw, err := io.ReadAll(fh)
	if err != nil {
		return nil, off, false, 0
	}
	if tailFrom > 0 {
		// Drop the partial first line the byte window may start in.
		if i := bytes.IndexByte(raw, '\n'); i >= 0 {
			raw = raw[i+1:]
			start += int64(i + 1)
		} else {
			return nil, fi.Size(), true, tailFrom
		}
	}
	end := bytes.LastIndexByte(raw, '\n')
	if end < 0 {
		return nil, start, true, tailFrom
	}
	raw = raw[:end+1]
	var out []*pyjson.Object
	endOffset := start
	for _, line := range bytes.SplitAfter(raw, []byte{'\n'}) {
		endOffset += int64(len(line))
		if o, ok := parseObject(pyurl.DecodeReplace(line)); ok {
			o.Set("_record_end", endOffset)
			out = append(out, o)
		}
	}
	return out, start + int64(len(raw)), true, tailFrom
}

// cachedTranscript is the session transcript through its cached builder.
// `item` (optional) is a tool item id to return as kept by the builder.
func (m *Manager) cachedTranscript(s *Session, in TranscriptInput, item string) (*pyjson.Object, *pyjson.Object) {
	return m.cachedTranscriptFor(s, in, item, "")
}

// cachedTranscriptFor is cachedTranscript, or with `agent` (a Task/Agent
// call id) the transcript of that sub-agent: its own messages and tools.
func (m *Manager) cachedTranscriptFor(s *Session, in TranscriptInput, item, agent string) (*pyjson.Object, *pyjson.Object) {
	cacheID := s.ID
	if agent != "" {
		cacheID += "#" + agent
	}
	c := m.transcriptCacheFor(cacheID)
	c.mu.Lock()
	defer c.mu.Unlock()
	m.syncCacheLocked(c, s, in, agent)
	if agent == "" && m.maybeReconcileAgyLocked(c, s, in, true) {
		c.last = nil
	}
	finalKey := strings.Join([]string{in.Status, in.Error, in.Notice, pyjson.Str(in.Waiting), pyjson.Str(in.Forkable)}, "\x00")
	if c.last == nil || c.lastKey != finalKey {
		c.last, c.lastKey = c.b.finalize(in), finalKey
		if in.Forkable {
			c.last = c.b.withForkPoints(c.last)
		}
		if c.truncated {
			c.last.Set("truncated", true)
			c.last.Set("truncated_from", c.truncatedFrom)
			c.last.Set("log_path", filepath.Join(s.Folder, "stdout.jsonl"))
		}
	}
	var found *pyjson.Object
	if item != "" && c.b.tools[item] != nil {
		found = c.b.tools[item].Copy()
		if urls := c.b.toolImages[item]; len(urls) > 0 {
			list := make([]any, len(urls))
			for i, u := range urls {
				list[i] = u
			}
			found.Set("image_data", list)
		}
	}
	return c.last, found
}

// maybeReconcileAgyLocked runs antigravityReconcileTranscript when the session
// is Antigravity or contains historical Antigravity turns, avoiding redundant
// multi-pass rescans over large non-Antigravity transcripts (e.g. Claude
// sessions switched from Antigravity) and short-burst polling in Busy() and
// cachedTranscriptFor().
func (m *Manager) maybeReconcileAgyLocked(c *transcriptCache, s *Session, in TranscriptInput, throttle bool) bool {
	if c == nil || c.b == nil {
		return false
	}
	isAgy := strings.EqualFold(in.Platform, PlatformAntigravity)
	if !isAgy && !c.b.seenAgy {
		return false
	}
	now := time.Now()
	var alive bool
	if !isAgy {
		// Historical Antigravity turns inside a non-Antigravity session: once
		// reconciled, skip unless platform changed or (after agyHistoricalReconcileTTL)
		// new stdout lines arrived.
		if c.agyReconciled && c.agyReconciledPlatform == in.Platform {
			if c.agyReconciledOutOff == c.outOff || now.Sub(c.agyReconciledAt) < agyHistoricalReconcileTTL {
				return false
			}
		}
	} else if throttle {
		// Active Antigravity session queried from Busy() or TranscriptPage():
		// throttle repeated polls when no new stdout bytes arrived and process
		// liveness has not changed. (Uses antigravityProcessAlive rather than
		// in.Status because Busy() leaves in.Status empty while TranscriptPage
		// populates it.)
		alive, _ = m.antigravityProcessAlive(s)
		stamp := m.agyReconcileStamp(s, c.b)
		if c.agyReconciled && c.agyReconciledPlatform == in.Platform &&
			c.agyReconciledAlive == alive &&
			c.agyReconciledOutOff == c.outOff &&
			c.agyReconciledStamp == stamp &&
			now.Sub(c.agyReconciledAt) < agyBusyReconcileTTL {
			return false
		}
	} else {
		alive, _ = m.antigravityProcessAlive(s)
	}
	changed := m.antigravityReconcileTranscript(s, c.b)
	c.agyReconciled = true
	c.agyReconciledAt = now
	c.agyReconciledOutOff = c.outOff
	c.agyReconciledPlatform = in.Platform
	c.agyReconciledAlive = alive
	if isAgy {
		c.agyReconciledStamp = m.agyReconcileStamp(s, c.b)
	} else {
		c.agyReconciledStamp = 0
	}
	if changed {
		c.busyValid = false
	}
	return changed
}

// agyReconcileStamp computes a stat-only fingerprint of the Antigravity parent
// and sub-agent transcript files referenced by b so in-place child writes
// bypass the 1s reconcile throttle immediately while unchanged polls stay fast.
func (m *Manager) agyReconcileStamp(s *Session, b *transcriptBuilder) uint64 {
	if s == nil || b == nil {
		return 0
	}
	h := fnv.New64a()
	var buf [8]byte
	writeU64 := func(v uint64) {
		binary.LittleEndian.PutUint64(buf[:], v)
		_, _ = h.Write(buf[:])
	}
	writeStr := func(v string) {
		_, _ = h.Write([]byte(v))
		_, _ = h.Write([]byte{0})
	}
	statFile := func(path string) {
		writeStr(path)
		if path == "" {
			writeU64(0)
			return
		}
		fi, err := os.Stat(path)
		if err != nil || !fi.Mode().IsRegular() {
			writeU64(0)
			return
		}
		writeU64(1)
		writeU64(uint64(fi.Size()))
		writeU64(uint64(fi.ModTime().UnixNano()))
	}

	m.mu.Lock()
	platform := pytext.Lower(strOr(s.Meta.Value("platform")))
	parentConv := s.antigravity.native
	if platform == PlatformAntigravity {
		parentConv = firstNonEmpty(strOr(s.Meta.Value("native_session_id")), s.antigravity.native, strOr(s.Meta.Value("native_id")))
	}
	m.mu.Unlock()
	geminiDir := agyGeminiDir()

	writeU64(uint64(len(b.items)))
	writeStr(parentConv)
	seenParents := map[string]bool{}
	statParent := func(conv string) {
		if conv == "" || seenParents[conv] {
			return
		}
		seenParents[conv] = true
		statFile(agyParentTranscriptPath(geminiDir, conv))
	}
	statParent(parentConv)

	seenChildren := map[string]bool{}
	for _, it := range b.items {
		if it == nil {
			continue
		}
		typ := it.Value("type")
		isInvoke := typ == "tool" && pytext.Lower(strOr(it.Value("name"))) == "invoke_subagent"
		isSynthTask := typ == "task" && func() bool {
			t, _ := it.Value("task").(*pyjson.Object)
			return t != nil && pytext.Lower(strOr(t.Value("type"))) == "agent" && strings.HasPrefix(strOr(it.Value("id")), "agy-subagent-")
		}()
		if !isInvoke && !isSynthTask {
			continue
		}
		if isInvoke {
			statParent(agyConvFromToolID(strOr(it.Value("id"))))
		}
		ref, _ := antigravityChildRef(PlatformAntigravity, it)
		writeStr(ref.convID)
		writeStr(ref.logURI)
		childPath := agyChildPath(ref.logURI, ref.convID)
		if childPath != "" && !seenChildren[childPath] {
			seenChildren[childPath] = true
			statFile(childPath)
		} else if childPath == "" {
			writeU64(0)
		}
	}
	return h.Sum64()
}

// syncCacheLocked feeds the cached builder the log lines appended since
// the last look (c.mu held).
func (m *Manager) syncCacheLocked(c *transcriptCache, s *Session, in TranscriptInput, agent string) {
	key := strings.Join([]string{in.SessionID, in.Prompt, pyjson.Str(in.PromptAt), in.Platform}, "\x00")
	for attempt := 0; attempt < 2; attempt++ {
		if c.b == nil || c.key != key {
			c.b, c.key, c.outOff, c.errOff, c.outN, c.errN, c.last = newTranscriptBuilder(in), key, 0, 0, 0, 0, nil
			c.busyValid = false
			c.truncated = false
			c.truncatedFrom = 0
			c.agyReconciled = false
			c.agyReconciledAt = time.Time{}
			c.agyReconciledOutOff = -1
			c.agyReconciledPlatform = ""
			c.agyReconciledAlive = false
			c.agyReconciledStamp = 0
			c.b.agent = agent
			if agent == "" {
				c.b.enableForkPoints(in)
			}
		}
		out, outOff, ok1, tail1 := readNewEntries(s, "stdout", c.outOff)
		errs, errOff, ok2, tail2 := readNewEntries(s, "stderr", c.errOff)
		if !ok1 || !ok2 {
			c.b = nil // a log was replaced: start over
			continue
		}
		if tail1 > 0 || tail2 > 0 {
			c.truncated = true
			if tail1 > 0 {
				c.truncatedFrom = tail1
			} else if c.truncatedFrom == 0 {
				c.truncatedFrom = tail2
			}
		}
		n, nErr := len(out), len(errs)
		if agent != "" {
			out, errs = agentLines(out, agent), nil
		}
		if len(out)+len(errs) > 0 {
			c.b.feed(transcriptRows(out, errs, c.outN, c.errN))
			c.last = nil
		}
		c.outN += n
		c.errN += nErr
		c.outOff, c.errOff = outOff, errOff
		break
	}
	if c.b == nil { // both attempts saw a replaced log
		c.b, c.key, c.outOff, c.errOff, c.outN, c.errN, c.last = newTranscriptBuilder(in), key, 0, 0, 0, 0, nil
		c.busyValid = false
		c.truncated = false
		c.truncatedFrom = 0
		c.agyReconciled = false
		c.agyReconciledAt = time.Time{}
		c.agyReconciledOutOff = -1
		c.agyReconciledPlatform = ""
		c.agyReconciledAlive = false
		c.agyReconciledStamp = 0
		c.b.agent = agent
	}
}

// TranscriptOptions shape a transcript reply for the web client.
type TranscriptOptions struct {
	Tail  int    // only the last Tail items (plus `activity`); 0 = all
	Known string // the signature the client has: an unchanged transcript replies {unchanged: true}
	Item  string // one tool item with its full kept output
	Image int    // with Item: only its n-th image (1-based) as a data URL
}

// activityItems are the items the sub-agent / background task model needs,
// without their outputs (a page of the transcript does not hold them all).
func activityItems(items []*pyjson.Object) []any {
	out := []any{}
	for _, it := range items {
		switch it.Value("type") {
		case "task":
			out = append(out, it)
			continue
		case "tool":
		default:
			continue
		}
		name := pytext.Lower(strOr(it.Value("name")))
		_, hasTask := it.Value("task").(*pyjson.Object)
		input, _ := it.Value("input").(*pyjson.Object)
		subagent := isSubagentToolItem(it)
		background := isBackgroundToolItem(it)
		other := activityOtherTools[name] || isSwarmKill(name, input)
		if !subagent && !background && !other && !hasTask {
			continue
		}
		if activityCommandTool[name] && !subagent && !background {
			continue // a foreground command (even if Claude attached a non-background task record)
		}
		c := pyjson.NewObject()
		for _, k := range []string{"id", "type", "name", "status", "at", "completed_at", "task", "meta", "children", "child_tool",
			"child_tokens", "last_output", "last_at"} {
			if v, ok := it.Get(k); ok {
				c.Set(k, v)
			}
		}
		if input != nil {
			slim := pyjson.NewObject()
			for _, k := range []string{"description", "Description", "subagent_type", "agent_type", "agent_name", "model", "Model",
				"run_in_background", "is_background", "command", "CommandLine", "toolSummary",
				"shell_id", "bash_id", "task_id", "taskId", "TaskId", "agent_id", "id",
				"receivers", "objective", "query",
				"prompt", "Prompt", "role", "Role", "type_name", "TypeName",
				"conversation_id", "conversationId", "ConversationId",
				"ConversationIds", "conversation_ids", "conversationIds",
				"Recipient", "recipient", "to", "resume",
				"log_uri", "IsDaemon", "is_daemon", "Action", "action",
				"name", "Name", "brief", "Brief", "tasks", "n", "ScriptPath",
				"CronExpression", "DurationSeconds", "TimerCondition"} {
				if v, ok := input.Get(k); ok {
					if str, isStr := v.(string); isStr {
						v = truncate(str, 300)
					}
					slim.Set(k, v)
				}
			}
			c.Set("input", slim)
		}
		if out, ok := it.Value("output").(string); ok {
			c.Set("output", lastChars(out, 600))
		}
		out = append(out, c)
	}
	return out
}

func lastChars(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}

// previewItem is a copy of a tool item whose output fits a transcript page.
func previewItem(it *pyjson.Object) *pyjson.Object {
	if it.Value("type") != "tool" {
		return it
	}
	out, ok := it.Value("output").(string)
	if !ok || pytext.Len(out) <= transcriptPreviewChars {
		return it
	}
	c := it.Copy()
	c.Set("output", pytext.Prefix(out, transcriptPreviewChars)).Set("output_preview", true)
	if !c.Has("output_chars") {
		c.Set("output_chars", int64(pytext.Len(out)))
	}
	return c
}

// shapeTranscript applies TranscriptOptions to a full transcript reply.
func shapeTranscript(data, item *pyjson.Object, o TranscriptOptions) *pyjson.Object {
	if o.Item != "" {
		var found any
		if item != nil {
			if o.Image > 0 {
				urls, _ := item.Value("image_data").([]any)
				if o.Image > len(urls) {
					return pyjson.NewObject("session", data.Value("session"), "image", nil)
				}
				return pyjson.NewObject("session", data.Value("session"), "image", urls[o.Image-1])
			}
			item.Delete("image_data")
			found = item
		}
		return pyjson.NewObject("session", data.Value("session"), "item", found)
	}
	if o.Known != "" && o.Known == strOr(data.Value("signature")) {
		reply := pyjson.NewObject("session", data.Value("session"), "status", data.Value("status"),
			"signature", data.Value("signature"), "unchanged", true)
		if tp := data.Value("throughput"); tp != nil {
			reply.Set("throughput", tp)
		}
		return reply
	}
	if o.Tail <= 0 {
		// Clients that do not page get the last untailedItems items (the
		// cached builder keeps a session's whole history).
		items := objects(data.Value("items"))
		if len(items) <= untailedItems {
			return data
		}
		out := data.Copy()
		page := make([]any, 0, untailedItems)
		for _, it := range items[len(items)-untailedItems:] {
			page = append(page, it)
		}
		return out.Set("items", page).Set("offset", int64(len(items)-untailedItems)).Set("total_items", int64(len(items)))
	}
	items := objects(data.Value("items"))
	start := 0
	if len(items) > o.Tail {
		start = len(items) - o.Tail
	}
	page := make([]any, 0, len(items)-start)
	for _, it := range items[start:] {
		page = append(page, previewItem(it))
	}
	out := data.Copy()
	out.Set("items", page).Set("offset", int64(start)).Set("total_items", int64(len(items))).Set("activity", activityItems(items))
	return out
}

// agentLines keeps the stream lines of one sub-agent (and of the agents it
// starts, which fold into their own calls).
func agentLines(entries []*pyjson.Object, agent string) []*pyjson.Object {
	var out []*pyjson.Object
	for _, e := range entries {
		line := strOr(e.Value("line"))
		if strings.Contains(line, `"parent_tool_use_id":"`+agent+`"`) || strings.Contains(line, `"parent_tool_use_id": "`+agent+`"`) {
			out = append(out, e)
		}
	}
	return out
}

// AgentTranscript is the transcript of one sub-agent of session `id`: the
// messages and tools of the Task/Agent call `agent`, its prompt first.
func (m *Manager) AgentTranscript(id, agent string, o TranscriptOptions) (*pyjson.Object, error) {
	s, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	payload := m.Public(s, true)
	m.mu.Lock()
	platform := strOr(s.Meta.Value("platform"))
	m.mu.Unlock()
	main, call := m.cachedTranscript(s, TranscriptInput{SessionID: s.ID, Status: pyjson.Str(payload.Value("status")),
		Prompt: strOr(payload.Value("prompt")), PromptAt: or(payload.Value("started_at"), payload.Value("created_at")),
		Error: strOr(payload.Value("error")), Platform: platform, Notice: strOr(payload.Value("notice"))}, agent)
	if call == nil {
		return nil, serr("sub-agent not found in this session", 404, "")
	}
	_ = main
	codexThread := codexChildThread(platform, call)
	if agyRef, ok := antigravityChildRef(platform, call); ok {
		return m.antigravityAgentTranscript(s, agent, agyRef, call, o)
	}
	if dshSubagentCall(platform, call) {
		return m.dshAgentTranscript(s, agent, call, o, strOr(payload.Value("status")))
	}
	input := objOr(call.Value("input"))
	status := "stopped"
	if call.Value("status") == "running" && activeStatuses[pyjson.Str(payload.Value("status"))] {
		status = "running"
	}
	if task, ok := call.Value("task").(*pyjson.Object); ok {
		if ts := pytext.Lower(strOr(task.Value("status"))); ts == "running" && activeStatuses[pyjson.Str(payload.Value("status"))] {
			status = "running"
		}
	}
	data, found := m.cachedTranscriptFor(s, TranscriptInput{SessionID: s.ID, Status: status, Platform: platform,
		PromptAt: call.Value("at")}, o.Item, agent) // the stream starts with the sub-agent's prompt
	if codexThread != "" && len(objects(data.Value("items"))) == 0 {
		// A Codex sub-agent the log has no items of (`codex exec`; the app
		// server writes them): its conversation is in its own rollout file.
		return m.codexAgentTranscript(s, agent, codexThread, call, o)
	}
	if o.Item != "" && found == nil {
		// Not one of the sub-agent's own tools: the session's.
		return m.TranscriptPage(id, TranscriptOptions{Item: o.Item, Image: o.Image})
	}
	out := data.Copy()
	out.Set("agent", pyjson.NewObject("id", agent, "name", call.Value("name"), "description", input.Value("description"),
		"subagent_type", input.Value("subagent_type"), "model", input.Value("model"), "status", call.Value("status"),
		"task", call.Value("task"), "output", lastChars(strOr(call.Value("output")), 4000)))
	return shapeTranscript(out, found, o), nil // o.Item: one tool of the sub-agent with its whole output
}
