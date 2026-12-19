// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// Steer uptake (T-0733, D-0600).  A steer written into a running Claude Code
// stream-json turn is "delivered" the moment it reaches stdin, but Claude
// Code only takes it in at its next API call: then it is "received mid-turn"
// (folded into the running turn), or, when the turn ends first, it starts
// the next turn ("received as a new turn").  The steer record keeps
//
//   uptake         "pending" (written mid-turn, not yet known), "mid_turn"
//                  or "new_turn"; absent where uptake cannot be observed
//                  (other harnesses): "delivered" keeps its old meaning
//   uptake_source  "transcript" (Claude Code's own transcript says so) or
//                  "stream" (inferred from the stream-json output)
//   uptake_at      when ARK learnt it
//
// Detection, at the end of the turn the steer was written into:
//
//  1. Claude Code's transcript (<config>/projects/<cwd slug>/<session>.jsonl)
//     records each stdin message as queue-operation lines: "enqueue" when
//     read, then "remove" with reason "absorbed_mid_turn" (and the text as
//     content) when a running turn took it in, or "dequeue" when it started
//     a turn (Claude Code 2.1.328 writes no content on enqueue / dequeue).
//     A steer with a matching absorbed remove is mid_turn; one without it
//     when its turn ends starts the next turn (new_turn).  The transcript
//     counts only when it has queue operations from the steer's time on.
//  2. Without such a transcript: the stream output.  Claude Code reports
//     each API request of the main conversation as a system status
//     "requesting" line (older CLIs: a new assistant message id, from
//     stream_event message_start or the assistant line).  A request that
//     starts after the steer was written takes it in (mid_turn); with none
//     before the turn's `result` it starts the next turn.  Verified with a
//     real `claude -p` stream-json process (2.1.328): a steer written while
//     a request was in flight was taken in by the next request.

const (
	uptakePending = "pending"
	uptakeMidTurn = "mid_turn"
	uptakeNewTurn = "new_turn"
	// uptakeHeadRunes is how much of a steer's text identifies it in the
	// transcript's queue-operation content.
	uptakeHeadRunes = 80
	// transcriptTailBytes is how much of the transcript's end is read.
	transcriptTailBytes = 4 << 20
)

// steerTrack is what ARK follows of one Claude Code stream process (in
// memory: a restarted server starts again with the next turn).
type steerTrack struct {
	mu         sync.Mutex
	cwd, sid   string
	transcript string // the resolved transcript path ("" not found yet)
	apiCalls   int64  // assistant message ids of the main conversation seen so far
	requests   int64  // status "requesting" lines of the main conversation seen so far
	lastMsgID  string
	streamText map[int]string // partial stream text block: the unterminated current line
}

// uptakeMark is what a steer written now is compared with at its turn's end.
type uptakeMark struct{ calls, requests int64 }

var steerTracks sync.Map // *Session -> *steerTrack

func trackOf(s *Session) *steerTrack {
	if t, ok := steerTracks.Load(s); ok {
		return t.(*steerTrack)
	}
	t, _ := steerTracks.LoadOrStore(s, &steerTrack{})
	return t.(*steerTrack)
}

func (t *steerTrack) mark() uptakeMark {
	t.mu.Lock()
	defer t.mu.Unlock()
	return uptakeMark{t.apiCalls, t.requests}
}

// takenIn reports a new API request after a steer written at item's mark:
// counted by status lines when the CLI writes them, else by message ids.
func (now uptakeMark) takenIn(item *pyjson.Object) bool {
	if now.requests > 0 && item.Has("uptake_mark_req") {
		return now.requests > int64Of(item.Value("uptake_mark_req"))
	}
	return now.calls > int64Of(item.Value("uptake_mark"))
}

// noteMessage counts a new API call when the main conversation's assistant
// message id changes.
func (t *steerTrack) noteMessage(id string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	if id != t.lastMsgID {
		t.lastMsgID = id
		t.apiCalls++
	}
	t.mu.Unlock()
}

// subAgentLine reports a stream line that mentions a parent_tool_use_id.
func subAgentLine(text string) bool {
	return strings.Contains(text, `"parent_tool_use_id":"`) || strings.Contains(text, `"parent_tool_use_id": "`)
}

// mainLine reports a stream line of the main conversation: the fast
// parent_tool_use_id substring check, then JSON when it only appeared inside
// a text value (e.g. the agent discussing a sub-agent event).
func mainLine(text string) bool {
	if !subAgentLine(text) {
		return true
	}
	obj, ok := jsonLineObject(text)
	return ok && !pyjson.Truthy(obj.Value("parent_tool_use_id"))
}

// resetStreamText forgets the partial text blocks of the previous message.
func (t *steerTrack) resetStreamText() {
	t.mu.Lock()
	t.streamText = nil
	t.mu.Unlock()
}

// appendStreamText adds a streamed text_delta chunk and returns the complete
// lines it finished (the current unterminated line stays buffered, so a
// quoted steer marker is never scanned before its closing bracket arrives).
func (t *steerTrack) appendStreamText(index int, text string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.streamText == nil {
		t.streamText = map[int]string{}
	}
	buf := t.streamText[index] + text
	if i := strings.LastIndexByte(buf, '\n'); i >= 0 {
		t.streamText[index] = buf[i+1:]
		return buf[:i]
	}
	t.streamText[index] = buf
	return ""
}

// flushStreamText returns the remainder of a finished text block.
func (t *steerTrack) flushStreamText(index int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.streamText[index]
	delete(t.streamText, index)
	return out
}

// messageID reads the assistant message id of a stream line without
// decoding it (these lines can be large and come often): the first "id"
// after "message":{ (Claude Code writes the id first).
func messageID(text string) string {
	i := strings.Index(text, `"message":{`)
	if i < 0 {
		if i = strings.Index(text, `"message": {`); i < 0 {
			return ""
		}
	}
	rest := text[i:]
	if len(rest) > 400 {
		rest = rest[:400]
	}
	for _, key := range []string{`"id":"`, `"id": "`} {
		if j := strings.Index(rest, key); j >= 0 {
			id := rest[j+len(key):]
			if k := strings.IndexByte(id, '"'); k > 0 {
				return id[:k]
			}
		}
	}
	return ""
}

// observeSteerStreamEvent follows partial stream events (process.go: they
// never reach observeStreamLine): message_start is a new API call, and
// streamed main-conversation text_delta lines are scanned for the steer
// confirmation tag too (T-0783: Opus 5.5 may echo the marker only in the
// streamed text even when the aggregated assistant/result summary omits it).
func (m *Manager) observeSteerStreamEvent(s *Session, text string) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") || !mainLine(trimmed) {
		return
	}
	if strings.Contains(trimmed, `"type":"message_start"`) || strings.Contains(trimmed, `"type": "message_start"`) {
		trackOf(s).noteMessage(messageID(trimmed))
		trackOf(s).resetStreamText()
		m.awaitPendingConfirms(s) // after a hot restart, rebuild pending tags
		return
	}
	t, ok := steerConfirms.Load(s)
	if !ok || !t.(*steerConfirmTrack).waiting() {
		return
	}
	textDelta := strings.Contains(trimmed, `"content_block_delta"`) && strings.Contains(trimmed, `"text_delta"`)
	blockStart := strings.Contains(trimmed, `"content_block_start"`)
	blockStop := strings.Contains(trimmed, `"content_block_stop"`)
	if !textDelta && !blockStart && !blockStop {
		return
	}
	obj, ok := jsonLineObject(trimmed)
	if !ok || strOr(obj.Value("type")) != "stream_event" || pyjson.Truthy(obj.Value("parent_tool_use_id")) {
		return
	}
	ev := objOr(obj.Value("event"))
	if ev == nil {
		return
	}
	index := int(int64Of(ev.Value("index")))
	switch strOr(ev.Value("type")) {
	case "content_block_start":
		if cb := objOr(ev.Value("content_block")); cb != nil && strOr(cb.Value("type")) == "text" {
			if chunk := trackOf(s).appendStreamText(index, strOr(cb.Value("text"))); chunk != "" {
				m.observeSteerConfirmText(s, chunk)
			}
		}
	case "content_block_delta":
		if delta := objOr(ev.Value("delta")); delta != nil && strOr(delta.Value("type")) == "text_delta" {
			if chunk := trackOf(s).appendStreamText(index, strOr(delta.Value("text"))); chunk != "" {
				m.observeSteerConfirmText(s, chunk)
			}
		}
	case "content_block_stop":
		if chunk := trackOf(s).flushStreamText(index); chunk != "" {
			m.observeSteerConfirmText(s, chunk)
		}
	}
}

// observeSteerLine follows the stream-json lines ARK keeps: init (the
// session id and cwd that name the transcript) and assistant messages.
func (m *Manager) observeSteerLine(s *Session, text string) {
	if !strings.HasPrefix(text, "{") || !mainLine(text) {
		return
	}
	switch {
	case strings.HasPrefix(text, `{"type":"assistant"`) || strings.HasPrefix(text, `{"type": "assistant"`):
		trackOf(s).noteMessage(messageID(text))
		m.observeSteerConfirm(s, text) // "done: steer <tag>" (steer_confirm.go)
	case strings.Contains(text, `"type":"result"`) || strings.Contains(text, `"type": "result"`):
		m.observeSteerConfirm(s, text) // the turn's final text (decoded: type checked)
	case strings.Contains(text, `"requesting"`) && (strings.Contains(text, `"subtype":"status"`) || strings.Contains(text, `"subtype": "status"`)):
		obj, ok := jsonLineObject(text)
		if ok && obj.Value("type") == "system" && obj.Value("status") == "requesting" {
			t := trackOf(s)
			t.mu.Lock()
			t.requests++
			t.mu.Unlock()
		}
	case strings.Contains(text, `"subtype":"init"`) || strings.Contains(text, `"subtype": "init"`):
		obj, ok := jsonLineObject(text)
		if !ok || obj.Value("type") != "system" || obj.Value("subtype") != "init" {
			return
		}
		sid, cwd := strOr(obj.Value("session_id")), strOr(obj.Value("cwd"))
		t := trackOf(s)
		t.mu.Lock()
		if sid != "" && sid != t.sid {
			t.sid, t.transcript = sid, ""
		}
		if cwd != "" {
			t.cwd = cwd
		}
		t.mu.Unlock()
	}
}

// queueOp is one queue-operation line of a Claude Code transcript.
type queueOp struct {
	op, reason, content string
	at                  time.Time // zero when unknown
}

// readQueueOps reads the queue-operation lines at the end of a transcript.
func readQueueOps(path string) ([]queueOp, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > transcriptTailBytes {
		if _, err := f.Seek(fi.Size()-transcriptTailBytes, io.SeekStart); err != nil {
			return nil, err
		}
	}
	var out []queueOp
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 32<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, []byte(`"queue-operation"`)) {
			continue
		}
		obj, ok := jsonLineObject(string(line))
		if !ok || obj.Value("type") != "queue-operation" {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, strOr(obj.Value("timestamp")))
		out = append(out, queueOp{op: strOr(obj.Value("operation")), reason: strOr(obj.Value("reason")),
			content: contentText(obj.Value("content")), at: at})
	}
	return out, sc.Err()
}

// contentText is the text of a queue-operation's content (a string, or
// message content blocks).
func contentText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, c := range objects(x) {
			if c.Value("type") == "text" {
				b.WriteString(strOr(c.Value("text")))
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
	return ""
}

var spaceRun = regexp.MustCompile(`\s+`)

// uptakeHead is the normalized beginning of a steer's own text.
func uptakeHead(text string) string {
	norm := strings.TrimSpace(spaceRun.ReplaceAllString(text, " "))
	if r := []rune(norm); len(r) > uptakeHeadRunes {
		norm = string(r[:uptakeHeadRunes])
	}
	return norm
}

// uptakeSlack covers the clock and second rounding between a steer's
// delivered_at and Claude Code's timestamps.
const uptakeSlack = 5 * time.Second

// transcriptUptake classifies steers (in the order they were written, with
// their write times; zero = unknown) from the transcript's queue
// operations; "" = the transcript has nothing from that time on.
func transcriptUptake(ops []queueOp, heads []string, written []time.Time) []string {
	out := make([]string, len(heads))
	used := map[int]bool{}
	after := func(op queueOp, w time.Time) bool {
		return op.at.IsZero() || w.IsZero() || !op.at.Before(w.Add(-uptakeSlack))
	}
	for i, head := range heads {
		var w time.Time
		if i < len(written) {
			w = written[i]
		}
		known := false
		for _, op := range ops {
			known = known || after(op, w)
		}
		if head == "" || !known {
			continue
		}
		out[i] = uptakeNewTurn // not taken into the turn: the next turn takes it
		for j, op := range ops {
			if used[j] || op.op != "remove" || op.reason != "absorbed_mid_turn" || !after(op, w) ||
				!strings.Contains(spaceRun.ReplaceAllString(op.content, " "), head) {
				continue
			}
			used[j], out[i] = true, uptakeMidTurn
			break
		}
	}
	return out
}

// transcriptPath finds the session's Claude Code transcript (cached).
func (m *Manager) transcriptPath(s *Session) string {
	t := trackOf(s)
	t.mu.Lock()
	path, sid, cwd := t.transcript, t.sid, t.cwd
	t.mu.Unlock()
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	if sid == "" {
		m.mu.Lock()
		sid = strOr(s.Meta.Value("native_id"))
		m.mu.Unlock()
	}
	if sid == "" || strings.ContainsAny(sid, `/\`) {
		return ""
	}
	if cwd == "" {
		cwd = s.Workspace()
	}
	m.mu.Lock()
	pid := 0
	if s.proc != nil {
		pid = s.proc.pid()
	}
	m.mu.Unlock()
	for _, root := range claudeConfigRoots(pid) {
		cands := []string{filepath.Join(root, "projects", claudeProjectSlug(cwd), sid+".jsonl")}
		if more, _ := filepath.Glob(filepath.Join(root, "projects", "*", sid+".jsonl")); len(more) > 0 {
			cands = append(cands, more...)
		}
		for _, c := range cands {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				t.mu.Lock()
				t.transcript = c
				t.mu.Unlock()
				return c
			}
		}
	}
	return ""
}

var slugRe = regexp.MustCompile(`[^A-Za-z0-9]`)

// claudeProjectSlug is Claude Code's folder name for a working directory.
func claudeProjectSlug(cwd string) string { return slugRe.ReplaceAllString(cwd, "-") }

// claudeConfigRoots are the folders the process may keep its transcripts
// in: its own CLAUDE_CONFIG_DIR or ~/.claude (from /proc on Linux), then
// the server's.
var claudeConfigRoots = func(pid int) []string {
	var roots []string
	add := func(p string) {
		if p = strings.TrimSpace(p); p == "" {
			return
		}
		for _, r := range roots {
			if r == p {
				return
			}
		}
		roots = append(roots, p)
	}
	if pid > 0 {
		if raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ"); err == nil {
			env := map[string]string{}
			for _, kv := range bytes.Split(raw, []byte{0}) {
				if k, v, ok := strings.Cut(string(kv), "="); ok {
					env[k] = v
				}
			}
			add(env["CLAUDE_CONFIG_DIR"])
			if home := env["HOME"]; home != "" {
				add(filepath.Join(home, ".claude"))
			}
		}
	}
	add(os.Getenv("CLAUDE_CONFIG_DIR"))
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".claude"))
	}
	return roots
}

// pendingUptakeLocked lists the steers still waiting for their uptake.
func pendingUptakeLocked(s *Session) []*pyjson.Object {
	var out []*pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if e.Value("uptake") == uptakePending {
			out = append(out, e)
		}
	}
	return out
}

// turnUptake reads what the transcript knows of the pending steers, before
// the turn's end is handled under m.mu (file reads stay outside the lock).
// nil: nothing pending, or no transcript.
func (m *Manager) turnUptake(s *Session) map[string]string {
	m.mu.Lock()
	pending := pendingUptakeLocked(s)
	ids, heads, written := make([]string, len(pending)), make([]string, len(pending)), make([]time.Time, len(pending))
	for i, e := range pending {
		ids[i], heads[i] = strOr(e.Value("id")), strOr(e.Value("uptake_head"))
		written[i], _ = parseISO(e.Value("delivered_at"))
	}
	m.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	path := m.transcriptPath(s)
	if path == "" {
		return nil
	}
	ops, err := readQueueOps(path)
	if err != nil {
		return nil
	}
	got := transcriptUptake(ops, heads, written)
	out := map[string]string{}
	for i, id := range ids {
		if got[i] != "" {
			out[id] = got[i]
		}
	}
	return out
}

// classifyUptakeLocked settles every pending steer at the end of a turn:
// from the transcript when it knows, else from the stream.  It returns the
// person's steers taken in mid-turn and the steers classified as starting the
// next turn (caller holds m.mu).
func classifyUptakeLocked(s *Session, fromTranscript map[string]string, seen uptakeMark) (mid, newTurns []*pyjson.Object) {
	now := NowISO()
	for _, e := range pendingUptakeLocked(s) {
		uptake, source := fromTranscript[strOr(e.Value("id"))], "transcript"
		if uptake == "" {
			source, uptake = "stream", uptakeNewTurn
			if seen.takenIn(e) {
				uptake = uptakeMidTurn
			}
		}
		e.Set("uptake", uptake).Set("uptake_source", source).Set("uptake_at", now)
		if uptake == uptakeMidTurn {
			if e.Value("source") == "user" {
				mid = append(mid, e)
			}
		} else {
			newTurns = append(newTurns, e)
		}
	}
	return mid, newTurns
}

func int64Of(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

// uptakeNow stamps a steer that starts a turn of a waiting stream session.
func uptakeNow(item *pyjson.Object) {
	item.Set("uptake", uptakeNewTurn).Set("uptake_source", "stream").Set("uptake_at", NowISO())
}

// settleUptakeOnExit forgets the uptake of steers whose turn never ended
// (the process exited): they stay "delivered", and the held injections are
// queued for the next turn.
func (m *Manager) settleUptakeOnExit(s *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := false
	for _, e := range pendingUptakeLocked(s) {
		e.Delete("uptake")
		e.Delete("uptake_mark")
		e.Delete("uptake_mark_req")
		changed = true
	}
	if s.Meta.Has("held_injections") {
		releaseInjectionsLocked(s)
		changed = true
	}
	if forgetConfirmsLocked(s) { // steer_confirm.go
		changed = true
	}
	if changed {
		m.saveLocked(s)
	}
}
