// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// T-0733 (D-0600): steer uptake, follow-up guard, hold option, marker,
// injection hold and the API-error notice.  The fake Claude Code goes silent
// after "mute" and logs what ARK writes (fake-stdin.log); the test plays
// Claude Code's stream-json output into observeStreamLine itself.

func mutedClaude(t *testing.T) (*Manager, *Session) {
	t.Helper()
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "mute"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killSession(m, s) })
	waitFor(t, "muted first turn done", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
	// A session id of its own: no real transcript can match it.
	play(m, s, fmt.Sprintf(`{"type":"system","subtype":"init","session_id":"t0733-%s","cwd":%q}`, rndID(t), s.Workspace()))
	return m, s
}

func rndID(t *testing.T) string {
	return strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
}

// stdinLog is every message ARK wrote after "mute".
func stdinLog(s *Session) []string {
	raw, _ := os.ReadFile(filepath.Join(s.Workspace(), "fake-stdin.log"))
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var text string
		if json.Unmarshal([]byte(line), &text) == nil {
			out = append(out, text)
		}
	}
	return out
}

func waitLog(t *testing.T, s *Session, n int) []string {
	t.Helper()
	waitFor(t, fmt.Sprintf("%d stdin messages", n), func() bool { return len(stdinLog(s)) >= n })
	return stdinLog(s)
}

// play feeds Claude Code stream-json lines the way process.go does.
func play(m *Manager, s *Session, lines ...string) {
	for _, l := range lines {
		if isClaudeStreamEventLine(l) {
			m.observeSteerStreamEvent(s, l)
		} else {
			m.observeStreamLine(s, l)
		}
	}
}

func msgStart(id string) string {
	return `{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"message_start","message":{"id":"` + id + `"}}}`
}

func resultLine(isError bool, text string) string {
	b, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "is_error": isError, "result": text})
	return string(b)
}

func steerItem(m *Manager, s *Session, id string) *pyjson.Object {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if strOr(e.Value("id")) == id {
			return deepCopy(e).(*pyjson.Object)
		}
	}
	return nil
}

func userSteer(t *testing.T, m *Manager, s *Session, text string, opts SteerOptions) *pyjson.Object {
	t.Helper()
	opts.User = true
	res, err := m.SteerWithOptions(nil, s.ID, text, nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	return res.Value("steer").(*pyjson.Object)
}

func startTurn(t *testing.T, m *Manager, s *Session, text string) {
	t.Helper()
	n := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, text, nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, n+1)
	play(m, s, msgStart("m-"+text))
}

func countPrefix(log []string, prefix string) int {
	n := 0
	for _, l := range log {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

const resendHead = "These messages from the person were not confirmed as handled:"

func TestSteerUptakeFromStreamAndOneFollowup(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")

	a := userSteer(t, m, s, "use the cache", SteerOptions{})
	log := waitLog(t, s, 2)
	if log[1] != steerMarker("s1")+"\nuse the cache" {
		t.Fatalf("a person's mid-turn steer carries the marker, got %q", log[1])
	}
	if a.Value("uptake") != uptakePending || !pyjson.Truthy(a.Value("marked")) || a.Value("source") != "user" {
		t.Fatalf("pending uptake, marked, from the user: %v", a)
	}
	// Claude Code makes another API call: the steer was taken in.
	play(m, s, msgStart("m-2"), resultLine(false, "done"))
	got := steerItem(m, s, strOr(a.Value("id")))
	if got.Value("uptake") != uptakeMidTurn || got.Value("uptake_source") != "stream" {
		t.Fatalf("taken in mid-turn (stream), got %v", got)
	}
	log = waitLog(t, s, 3)
	if !strings.HasPrefix(log[2], resendHead) || !strings.Contains(log[2], "[steer s1]\n> use the cache") ||
		!strings.HasSuffix(log[2], "otherwise handle it now and then write it.") {
		t.Fatalf("one follow-up quoting the steer, got %q", log[2])
	}
	if metaOf(m, s, "turn_state") != "running" {
		t.Fatal("the follow-up starts a turn")
	}
	// The resend's own turn confirms it: no second resend.
	play(m, s, msgStart("m-3"), resultLine(false, "All handled.\ndone: steer s1"))
	// A steer the turn ends before taking in starts the next turn: no follow-up.
	startTurn(t, m, s, "more")
	b := userSteer(t, m, s, "late steer", SteerOptions{})
	waitLog(t, s, 5)
	play(m, s, resultLine(false, "done"))
	if got := steerItem(m, s, strOr(b.Value("id"))); got.Value("uptake") != uptakeNewTurn {
		t.Fatalf("received as a new turn, got %v", got)
	}
	// Claude Code runs it by itself and confirms it; its end sends nothing either.
	play(m, s, `{"type":"assistant","message":{"id":"m-late","content":[{"type":"text","text":"ok, done: steer s2"}]}}`, resultLine(false, "ok"))
	log = stdinLog(s)
	if n := countPrefix(log, resendHead); n != 1 || len(log) != 5 {
		t.Fatalf("exactly one follow-up and nothing more, got %d in %q", n, log)
	}
	if metaOf(m, s, "turn_state") != "waiting" {
		t.Fatal("the session waits")
	}
}

func TestSteerUptakeFromTranscript(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := userSteer(t, m, s, "absorbed one", SteerOptions{})
	b := userSteer(t, m, s, "queued one", SteerOptions{})
	waitLog(t, s, 3)
	// Claude Code's transcript: both read, the first taken into the turn.
	path := filepath.Join(t.TempDir(), "session.jsonl")
	ts := time.Now().UTC().Format(time.RFC3339Nano)
	lines := []string{
		`{"type":"queue-operation","operation":"enqueue","timestamp":"` + ts + `"}`,
		`{"type":"queue-operation","operation":"enqueue","timestamp":"` + ts + `"}`,
		`{"type":"queue-operation","operation":"remove","timestamp":"` + ts + `","content":` + jsonQuote(steerMarker("s1")+"\nabsorbed one") + `,"reason":"absorbed_mid_turn"}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":[{"type":"text","text":"x"}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := trackOf(s)
	tr.mu.Lock()
	tr.transcript = path
	tr.mu.Unlock()
	// The stream alone would call both new turns (no API call after them).
	play(m, s, resultLine(false, "done"))
	ga, gb := steerItem(m, s, strOr(a.Value("id"))), steerItem(m, s, strOr(b.Value("id")))
	if ga.Value("uptake") != uptakeMidTurn || ga.Value("uptake_source") != "transcript" {
		t.Fatalf("transcript: absorbed mid-turn, got %v", ga)
	}
	if gb.Value("uptake") != uptakeNewTurn || gb.Value("uptake_source") != "transcript" {
		t.Fatalf("transcript: only enqueued, a new turn, got %v", gb)
	}
	// "queued one" starts the next turn by itself: the resend waits for its end.
	if len(stdinLog(s)) != 3 || steerItem(m, s, strOr(a.Value("id"))).Value("confirm") != confirmPending {
		t.Fatalf("follow-up deferred, got %q", stdinLog(s))
	}
	play(m, s, `{"type":"assistant","message":{"id":"m-q","content":[{"type":"text","text":"on it\nDone: steer s2."}]}}`, resultLine(false, "ok"))
	log := waitLog(t, s, 4)
	if !strings.HasPrefix(log[3], resendHead) || !strings.Contains(log[3], "> absorbed one") || strings.Contains(log[3], "queued one") {
		t.Fatalf("deferred follow-up lists only the absorbed steer, got %q", log[3])
	}
}

func jsonQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestSteerHoldQueuesAndSendNowBypasses(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	var asked []string
	m.SetSteerHoldResolver(func(id, harness string) (bool, bool) {
		asked = append(asked, harness)
		return true, true
	})
	startTurn(t, m, s, "work")
	held := userSteer(t, m, s, "wait for me", SteerOptions{})
	if held.Value("status") != "queued" || held.Value("channel") != "next_turn" || len(asked) == 0 || asked[0] != "claude" {
		t.Fatalf("the account holds the steer for the next turn, got %v (asked %v)", held, asked)
	}
	if len(stdinLog(s)) != 1 {
		t.Fatal("a held steer is not written")
	}
	// Send now bypasses the hold: written into the running turn, marked.
	if _, err := m.SendSteerNow(nil, s.ID, strOr(held.Value("id")), "alice"); err != nil {
		t.Fatal(err)
	}
	if log := waitLog(t, s, 2); log[1] != steerMarker("s1")+"\nwait for me" {
		t.Fatalf("send now writes the marked steer, got %q", log[1])
	}
	if got := steerItem(m, s, strOr(held.Value("id"))); got.Value("status") != "delivered" || got.Value("uptake") != uptakePending {
		t.Fatalf("delivered, uptake pending, got %v", got)
	}
	// Ctrl+Enter (Now) is never held; nor is a steer that is not the person's.
	if now := userSteer(t, m, s, "right now", SteerOptions{Now: true}); now.Value("status") != "delivered" {
		t.Fatalf("Now bypasses the hold, got %v", now)
	}
	res, err := m.Steer(nil, s.ID, "peer message", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := res.Value("steer").(*pyjson.Object); st.Value("status") != "delivered" {
		t.Fatalf("an agent's steer is not held, got %v", st)
	}
	// A session's own choice wins over the account.
	m.mu.Lock()
	s.Meta.Set("steer_hold", false)
	m.mu.Unlock()
	if st := userSteer(t, m, s, "session says no hold", SteerOptions{}); st.Value("status") != "delivered" {
		t.Fatalf("meta.steer_hold=false, got %v", st)
	}
}

func TestSteerMarkerOnlyOnUserSteersMidTurn(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	// Into a waiting session a person's steer starts the turn: no marker, a new turn.
	first := userSteer(t, m, s, "start please", SteerOptions{})
	if log := waitLog(t, s, 1); log[0] != "start please" {
		t.Fatalf("no marker when the steer starts a turn, got %q", log[0])
	}
	if first.Value("uptake") != uptakeNewTurn {
		t.Fatalf("a steer into a waiting session is a new turn, got %v", first)
	}
	play(m, s, msgStart("m-1"))
	if _, err := m.Steer(nil, s.ID, "agent peer note", nil); err != nil { // not the person's
		t.Fatal(err)
	}
	if _, err := m.SendInjection(nil, s.ID, "ARK UPDATE for ARK session x: 1 new update(s)"); err != nil {
		t.Fatal(err)
	}
	log := waitLog(t, s, 3)
	for _, l := range log[1:] {
		if strings.Contains(l, "[User steer") {
			t.Fatalf("only a person's steer is marked, got %q", l)
		}
	}
	userSteer(t, m, s, "mine", SteerOptions{})
	if log := waitLog(t, s, 4); log[3] != steerMarker("s1")+"\nmine" {
		t.Fatalf("the person's mid-turn steer is marked, got %q", log[3])
	}
}

func TestInjectionHeldWhileUserSteerPending(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	userSteer(t, m, s, "my steer", SteerOptions{})
	waitLog(t, s, 2)
	if _, err := m.SendInjection(nil, s.ID, "ARK UPDATE for ARK session x: held"); err != nil {
		t.Fatal(err)
	}
	if len(stdinLog(s)) != 2 || metaOf(m, s, "held_injections") == nil {
		t.Fatalf("the update waits while the person's steer is pending, got %q", stdinLog(s))
	}
	// The turn takes the steer in and ends: the follow-up goes first, the
	// update is queued for the turn after it.
	play(m, s, msgStart("m-2"), resultLine(false, "done"))
	log := waitLog(t, s, 3)
	if !strings.HasPrefix(log[2], resendHead) {
		t.Fatalf("resend first, got %q", log[2])
	}
	if metaOf(m, s, "held_injections") != nil {
		t.Fatal("held injections move to the queue")
	}
	play(m, s, msgStart("m-3"), resultLine(false, "handled\ndone: steer s1"))
	log = waitLog(t, s, 4)
	if log[3] != "ARK UPDATE for ARK session x: held" {
		t.Fatalf("the held update is the next turn, got %q", log[3])
	}
	// No user steer pending: an update goes straight in.
	if _, err := m.SendInjection(nil, s.ID, "ARK UPDATE for ARK session x: direct"); err != nil {
		t.Fatal(err)
	}
	if log := waitLog(t, s, 5); log[4] != "ARK UPDATE for ARK session x: direct" {
		t.Fatalf("got %q", log[4])
	}
}

func TestAPIErrorNoticeOnce(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	userSteer(t, m, s, "steer lost in the error", SteerOptions{})
	waitLog(t, s, 2)
	play(m, s, msgStart("m-2"), resultLine(true, "API Error: 429 {\"type\":\"error\",\"error\":{\"type\":\"rate_limit_error\"}}"))
	if len(stdinLog(s)) != 2 {
		t.Fatalf("no follow-up after a failed turn, got %q", stdinLog(s))
	}
	if _, err := m.SendInput(nil, s.ID, "try again", nil); err != nil {
		t.Fatal(err)
	}
	if log := waitLog(t, s, 3); log[2] != APIErrorNotice+"\n\ntry again" {
		t.Fatalf("the next message opens with the notice, got %q", log[2])
	}
	play(m, s, resultLine(false, "ok"))
	if _, err := m.SendInput(nil, s.ID, "and again", nil); err != nil {
		t.Fatal(err)
	}
	if log := waitLog(t, s, 4); log[3] != "and again" {
		t.Fatalf("the notice comes once, got %q", log[3])
	}
	// A turn the person stopped, or one that failed on the work, sets nothing.
	m.mu.Lock()
	s.Meta.Set("turn_state", "interrupting")
	m.mu.Unlock()
	play(m, s, resultLine(true, "API Error: 502 Bad Gateway"))
	play(m, s, resultLine(true, "Reached max turns"))
	if pyjson.Truthy(metaOf(m, s, "api_error_pending")) {
		t.Fatal("no notice after an interrupt or a non-API failure")
	}
}

func TestTranscriptUptakeAndQueueOps(t *testing.T) {
	t.Parallel()
	ops, err := readQueueOps(filepath.Join("testdata", "claude_queue_ops.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 10 || ops[0].at.IsZero() {
		t.Fatalf("queue operations, got %d", len(ops))
	}
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	heads := []string{uptakeHead("please also   run\nthe tests"), uptakeHead("switch to plan B"),
		uptakeHead("please also run the tests"), uptakeHead("written after the transcript ends"), uptakeHead("old absorbed one")}
	written := []time.Time{at("2026-12-16T10:00:05Z"), at("2026-12-16T10:00:20Z"), at("2026-12-16T10:00:21Z"), at("2026-12-16T11:00:00Z"), {}}
	got := transcriptUptake(ops, heads, written)
	// The second "please also run the tests" takes the second absorbed remove;
	// a steer newer than every line is unknown to the transcript.
	want := []string{uptakeMidTurn, uptakeNewTurn, uptakeMidTurn, "", uptakeNewTurn}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("steer %d: want %q, got %q (all %v)", i, want[i], got[i], got)
		}
	}
	for line, want := range map[string]string{
		`{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_1"}]}}`:             "msg_1",
		`{"type":"stream_event","event":{"type":"message_start","message":{"model":"m","id":"msg_2","usage":{}}}}`: "msg_2",
		`{"type":"assistant","message":{"content":[]}}`:                                                            "",
	} {
		if got := messageID(line); got != want {
			t.Fatalf("messageID(%s) = %q, want %q", line, got, want)
		}
	}
	if !subAgentLine(`{"type":"assistant","parent_tool_use_id":"toolu_9"}`) || subAgentLine(`{"parent_tool_use_id":null}`) {
		t.Fatal("sub-agent lines")
	}
	if slug := claudeProjectSlug("/data/x_y/ARK-Studio/s_1"); slug != "-data-x-y-ARK-Studio-s-1" {
		t.Fatalf("slug %q", slug)
	}
	text := steerResendText([]*pyjson.Object{pyjson.NewObject("tag", "s1", "text", "one"), pyjson.NewObject("tag", "s4", "text", "two\nlines")})
	if text != resendHead+"\n\n[steer s1]\n> one\n\n[steer s4]\n> two\n> lines\n\nIf a message is already handled, just write \"done: steer <id>\"; otherwise handle it now and then write it." {
		t.Fatalf("resend text %q", text)
	}
	for reason, want := range map[string]bool{"API Error: 529 overloaded": true, "Error: read ECONNRESET": true,
		"API Error: 502 Bad Gateway": true, "error max turns": false, "Reached max turns (10)": false} {
		if isAPIErrorReason(reason) != want {
			t.Fatalf("isAPIErrorReason(%q) != %v", reason, want)
		}
	}
}

func TestSteerUptakeSettledWhenProcessExits(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	st := userSteer(t, m, s, "pending at exit", SteerOptions{})
	waitLog(t, s, 2)
	if _, err := m.SendInjection(nil, s.ID, "ARK UPDATE for ARK session x: kept"); err != nil {
		t.Fatal(err)
	}
	killSession(m, s)
	got := steerItem(m, s, strOr(st.Value("id")))
	if got.Value("status") != "delivered" || got.Has("uptake") {
		t.Fatalf("a steer whose turn never ended stays plainly delivered, got %v", got)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.Meta.Has("held_injections") || hasPendingUserSteerLocked(s) {
		t.Fatal("nothing stays held after the process exits")
	}
	last := objects(s.Meta.Value("steer_queue"))
	if q := last[len(last)-1]; q.Value("source") != "ark" || q.Value("status") != "queued" || q.Value("text") != "ARK UPDATE for ARK session x: kept" {
		t.Fatalf("the held update waits in the queue, got %v", q)
	}
	if got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "process_exited" {
		t.Fatalf("the stopped user steer settles explicitly as not_confirmed/process_exited, got %v", got)
	}
}

// Claude Code reports each API request ("requesting"); a response that
// arrives after the write but was requested before it does not take the
// steer in (seen with a real claude -p 2.1.328 stream: TTFT ~20 s).
func TestSteerUptakeCountsRequestsNotLateResponses(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	const requesting = `{"type":"system","subtype":"status","status":"requesting","session_id":"x"}`
	startTurn(t, m, s, "work")
	play(m, s, requesting)
	a := userSteer(t, m, s, "written while the request is in flight", SteerOptions{})
	waitLog(t, s, 2)
	play(m, s, msgStart("m-late-response"), `{"type":"assistant","message":{"id":"m-late-response","content":[{"type":"text","text":"done"}]}}`,
		resultLine(false, "done"))
	if got := steerItem(m, s, strOr(a.Value("id"))); got.Value("uptake") != uptakeNewTurn || got.Value("uptake_source") != "stream" {
		t.Fatalf("no request after the write: a new turn, got %v", got)
	}
	// Claude Code runs it as its own turn; a steer into that turn is taken
	// in by the next request.
	play(m, s, requesting, msgStart("m-own"), `{"type":"assistant","message":{"id":"m-own","content":[{"type":"text","text":"done: steer s1"},{"type":"tool_use","id":"toolu_1"}]}}`)
	b := userSteer(t, m, s, "taken by the next request", SteerOptions{})
	waitLog(t, s, 3)
	play(m, s, `{"type":"user","message":{"content":[{"type":"tool_result"}]}}`, requesting, msgStart("m-next"), resultLine(false, "ok"))
	if got := steerItem(m, s, strOr(b.Value("id"))); got.Value("uptake") != uptakeMidTurn {
		t.Fatalf("a request after the write: mid-turn, got %v", got)
	}
	if log := waitLog(t, s, 4); !strings.HasPrefix(log[3], resendHead) || strings.Contains(log[3], "in flight") {
		t.Fatalf("the follow-up lists only the absorbed steer, got %q", log[3])
	}
}
