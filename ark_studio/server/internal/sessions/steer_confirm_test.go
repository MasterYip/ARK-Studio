// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// T-0741 (D-0619): steer tags, confirmation and resend.  Same fake Claude
// Code as steer_turn_test.go: the test plays the stream-json output.

func say(id, text string) string {
	return `{"type":"assistant","message":{"id":"` + id + `","content":[{"type":"text","text":` + jsonQuote(text) + `}]}}`
}

// midSteer writes a person's steer into the running turn and lets the next
// API request take it in.
func midSteer(t *testing.T, m *Manager, s *Session, text string) *pyjson.Object {
	t.Helper()
	n := len(stdinLog(s))
	st := userSteer(t, m, s, text, SteerOptions{})
	waitLog(t, s, n+1)
	play(m, s, msgStart("m-after-"+text))
	return st
}

func confirmOf(m *Manager, s *Session, st *pyjson.Object) *pyjson.Object {
	return steerItem(m, s, strOr(st.Value("id")))
}

func TestSteerConfirmTagNoResend(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "use the cache")
	if log := stdinLog(s); log[1] != `[User steer s1 — handle this before finishing the turn, then write "done: steer s1"]`+"\nuse the cache" {
		t.Fatalf("marker with the tag, got %q", log[1])
	}
	play(m, s, say("m-x", "Switched to the cache. **Done: steer S1.**"), resultLine(false, "finished"))
	got := confirmOf(m, s, a)
	if got.Value("confirm") != confirmDone || got.Value("confirmed_at") == nil || got.Value("tag") != "s1" {
		t.Fatalf("confirmed, got %v", got)
	}
	if len(stdinLog(s)) != 2 || metaOf(m, s, "turn_state") != "waiting" {
		t.Fatalf("a confirmed steer causes no extra turn, got %q", stdinLog(s))
	}
}

func TestSteerConfirmResendOnlyUnconfirmed(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "first steer")
	b := midSteer(t, m, s, "second steer")
	play(m, s, say("m-x", "done: steer s2"), resultLine(false, "finished"))
	log := waitLog(t, s, 4)
	if !strings.HasPrefix(log[3], resendHead) || !strings.Contains(log[3], "[steer s1]\n> first steer") || strings.Contains(log[3], "second steer") {
		t.Fatalf("resend lists only the unconfirmed steer, got %q", log[3])
	}
	if confirmOf(m, s, b).Value("confirm") != confirmDone || confirmOf(m, s, a).Value("resends") != int64(1) {
		t.Fatalf("b confirmed, a resent once: %v / %v", confirmOf(m, s, a), confirmOf(m, s, b))
	}
	// The resend's turn confirms it: nothing more.
	play(m, s, msgStart("m-r"), say("m-r", "Already done.\ndone: steer s1"), resultLine(false, "ok"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmDone || len(stdinLog(s)) != 4 {
		t.Fatalf("confirmed by the resend's turn, got %v, %q", got, stdinLog(s))
	}
}

func TestSteerConfirmIgnoresSubAgentsQuotesAndToolResults(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "check the logs")
	play(m, s,
		// a sub-agent writes the tag
		`{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"id":"m-sub","content":[{"type":"text","text":"done: steer s1"}]}}`,
		// a tool result carries it
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"done: steer s1"}]}}`,
		// the agent quotes the marker, or the steer as a quote
		say("m-q", "You asked: "+steerMarker("s1")+"\n> done: steer s1"),
		// the tool input mentions it
		`{"type":"assistant","message":{"id":"m-t","content":[{"type":"tool_use","id":"toolu_2","input":{"command":"echo done: steer s1"}}]}}`,
		resultLine(false, "finished"))
	log := waitLog(t, s, 3)
	if !strings.HasPrefix(log[2], resendHead) || confirmOf(m, s, a).Value("confirm") != confirmPending {
		t.Fatalf("not confirmed: resent, got %q / %v", log[2], confirmOf(m, s, a))
	}
}

func TestSteerConfirmResendLimitAndManualResend(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "please rename it")
	play(m, s, resultLine(false, "finished"))
	waitLog(t, s, 3) // resend 1
	play(m, s, msgStart("m-r1"), say("m-r1", "Looking."), resultLine(false, "ok"))
	waitLog(t, s, 4) // resend 2
	play(m, s, msgStart("m-r2"), say("m-r2", "Still looking."), resultLine(false, "ok"))
	got := confirmOf(m, s, a)
	if got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "limit" || got.Value("resends") != int64(steerResendLimit) {
		t.Fatalf("not confirmed after %d resends, got %v", steerResendLimit, got)
	}
	if log := stdinLog(s); len(log) != 4 || countPrefix(log, resendHead) != 2 {
		t.Fatalf("no third resend, got %q", log)
	}
	// The person presses Resend: the resend turn now (the session waits).
	res, err := m.SendSteerNow(nil, s.ID, strOr(a.Value("id")), "alice")
	if err != nil || res.Value("mode") != "resend_stdin" {
		t.Fatalf("manual resend, got %v %v", res, err)
	}
	if log := waitLog(t, s, 5); !strings.Contains(log[4], "[steer s1]\n> please rename it") {
		t.Fatalf("the resend turn, got %q", log[4])
	}
	// Unconfirmed again: back to not confirmed, no automatic resend.
	play(m, s, msgStart("m-r3"), resultLine(false, "ok"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmNot || len(stdinLog(s)) != 5 {
		t.Fatalf("manual resend unconfirmed, got %v / %q", got, stdinLog(s))
	}
	// Resend while a turn runs: queued for that turn's end, then confirmed.
	startTurn(t, m, s, "other work")
	if res, err := m.SendSteerNow(nil, s.ID, strOr(a.Value("id")), "alice"); err != nil || res.Value("mode") != "resend_next_turn" {
		t.Fatalf("queued resend, got %v %v", res, err)
	}
	play(m, s, resultLine(false, "ok"))
	log := waitLog(t, s, 7)
	if !strings.Contains(log[6], "[steer s1]") {
		t.Fatalf("queued resend at the turn's end, got %q", log[6])
	}
	play(m, s, msgStart("m-r4"), say("m-r4", "Renamed. done: steer s1"), resultLine(false, "ok"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmDone || len(stdinLog(s)) != 7 {
		t.Fatalf("confirmed, got %v / %q", got, stdinLog(s))
	}
}

func TestSteerConfirmNoResendAfterStopOrFailure(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "stopped steer")
	m.mu.Lock()
	s.Meta.Set("turn_state", "interrupting")
	m.mu.Unlock()
	play(m, s, resultLine(true, "interrupted"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "stopped" || len(stdinLog(s)) != 2 {
		t.Fatalf("Stop: no resend, got %v / %q", got, stdinLog(s))
	}
	startTurn(t, m, s, "again")
	b := midSteer(t, m, s, "failed steer")
	play(m, s, resultLine(true, "Reached max turns (10)"))
	if got := confirmOf(m, s, b); got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "failed" || len(stdinLog(s)) != 4 {
		t.Fatalf("failed turn: no resend, got %v / %q", got, stdinLog(s))
	}
}

func TestSteerConfirmNewTurn(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	// Written mid-turn, but the turn ends before taking it in: a new turn.
	a := userSteer(t, m, s, "new turn confirmed", SteerOptions{})
	waitLog(t, s, 2)
	play(m, s, resultLine(false, "done"))
	if got := confirmOf(m, s, a); got.Value("uptake") != uptakeNewTurn || got.Value("confirm") != confirmPending || len(stdinLog(s)) != 2 {
		t.Fatalf("decided at the end of its own turn, got %v", got)
	}
	play(m, s, msgStart("m-own"), say("m-own", "done: steer s1"), resultLine(false, "ok"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmDone || len(stdinLog(s)) != 2 {
		t.Fatalf("confirmed in its own turn, got %v", got)
	}
	startTurn(t, m, s, "more")
	b := userSteer(t, m, s, "new turn unconfirmed", SteerOptions{})
	waitLog(t, s, 4)
	play(m, s, resultLine(false, "done"))
	play(m, s, msgStart("m-own2"), say("m-own2", "ok"), resultLine(false, "ok"))
	log := waitLog(t, s, 5)
	if !strings.Contains(log[4], "[steer s2]\n> new turn unconfirmed") || confirmOf(m, s, b).Value("resends") != int64(1) {
		t.Fatalf("unconfirmed new-turn steer resent, got %q", log[4])
	}
}

func TestSteerConfirmForgottenOnRestart(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "before restart")
	steerConfirms.Delete(s) // a restarted server knows no pending tags
	play(m, s, resultLine(false, "finished"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "restarted" || len(stdinLog(s)) != 2 {
		t.Fatalf("no resend after a restart, explicit not_confirmed/restarted, got %v / %q", got, stdinLog(s))
	}
	// ARK's own messages get no tag.
	startTurn(t, m, s, "next")
	if _, err := m.Steer(nil, s.ID, "agent note", nil); err != nil {
		t.Fatal(err)
	}
	if log := waitLog(t, s, 4); strings.Contains(log[3], "[User steer") {
		t.Fatalf("an agent's steer is not tagged, got %q", log[3])
	}
}

func TestConfirmTags(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"done: steer s3":                                  "s3",
		"Done — steer S12.":                               "s12",
		"**done:steer s4**":                               "s4",
		"done : steer  s5, and done: steer s6":            "s5,s6",
		"> done: steer s7":                                "",
		steerMarker("s8"):                                 "",
		steerMarker("s8") + " Done: steer s8":             "s8",
		steerMarker("s1") + " " + steerMarker("s2"):       "",
		strings.Repeat("Ⱥ", 80) + " " + steerMarker("s1"): "",
		strings.Repeat("Ⱦ", 80) + " " + steerMarker("s1") + " done: steer s1": "s1",
		"İK " + steerMarker("s2"):                     "",
		"İK " + steerMarker("s2") + " done: steer s2": "s2",
		"I will write \"done: steer s9\" later":       "s9",
		"undone steer s1":                             "",
		"done: steer s10x":                            "",
	} {
		if got := strings.Join(confirmTags(text), ","); got != want {
			t.Fatalf("confirmTags(%q) = %q, want %q", text, got, want)
		}
	}
}

// Regression for F-0266 Finding 1: UTF-8 case-expanding runes (U+023A Ⱥ, U+023E Ⱦ)
// before an echoed steer marker must neither panic nor leave tr.mu deadlocked.
func TestSteerConfirmUnicodeNoPanicOrDeadlock(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "unicode safety check")
	payload := strings.Repeat("Ⱥ", 80) + " " + steerMarker("s1")
	play(m, s, say("m-u1", payload), resultLine(false, "finished"))
	// If observeSteerConfirm panicked while holding tr.mu, settleConfirmsLocked
	// would deadlock on tr.state() and never emit the resend turn.
	log := waitLog(t, s, 3)
	if !strings.HasPrefix(log[2], resendHead) || confirmOf(m, s, a).Value("confirm") != confirmPending {
		t.Fatalf("expected unconfirmed steer to resend without panic/deadlock, got %q / %v", log[2], confirmOf(m, s, a))
	}
	// Confirmed on the resend turn even with shrinking/expanding runes before the marker.
	play(m, s, msgStart("m-u2"), say("m-u2", strings.Repeat("Ⱦ", 40)+" İK "+steerMarker("s1")+" done: steer s1"), resultLine(false, "ok"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmDone {
		t.Fatalf("expected steer confirmed after unicode line, got %v", got)
	}
}

// Two Resend presses that both passed SendSteerNow's check send it once.
func TestSteerConfirmManualResendOnce(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "please rename it")
	play(m, s, resultLine(false, "finished"))
	waitLog(t, s, 3)
	play(m, s, msgStart("m-r1"), say("m-r1", "Looking."), resultLine(false, "ok"))
	waitLog(t, s, 4)
	play(m, s, msgStart("m-r2"), say("m-r2", "Still looking."), resultLine(false, "ok"))
	if got := confirmOf(m, s, a); got.Value("confirm") != confirmNot {
		t.Fatalf("not confirmed after the limit, got %v", got)
	}
	m.mu.Lock()
	var item *pyjson.Object
	for _, e := range objects(s.Meta.Value("steer_queue")) {
		if strOr(e.Value("id")) == strOr(a.Value("id")) {
			item = e
		}
	}
	m.mu.Unlock()
	if res, err := m.resendSteer(s, item); err != nil || res.Value("mode") != "resend_stdin" {
		t.Fatalf("first resend, got %v %v", res, err)
	}
	if _, err := m.resendSteer(s, item); err == nil {
		t.Fatalf("second resend must be refused")
	}
	if log := waitLog(t, s, 5); len(log) != 5 || countPrefix(log, resendHead) != 3 {
		t.Fatalf("one resend turn, got %q", log)
	}
}

// Regression for T-0800: hot-restarting ark-server while a cgroup-backed
// Claude Code session survives clears in-memory steerConfirms and steerTracks.
// Confirmations emitted afterward must still settle as confirmed, and steers
// without a tag must settle explicitly rather than staying stuck in
// uptake=new_turn / confirm=pending.
func TestSteerConfirmSurvivesHotRestart(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	// Advance pre-restart apiCalls so post-restart mark.calls < uptake_mark.
	play(m, s, msgStart("m-pre-1"), msgStart("m-pre-2"), msgStart("m-pre-3"))
	a := userSteer(t, m, s, "first steer before restart", SteerOptions{})
	b := userSteer(t, m, s, "second steer before restart", SteerOptions{})
	waitLog(t, s, 3)

	// Simulate server hot-restart: both in-memory maps are wiped while the
	// running process keeps streaming lines.
	steerConfirms.Delete(s)
	steerTracks.Delete(s)

	// Agent confirms s1 in assistant text across a restarted server, does not confirm s2.
	play(m, s, msgStart("m-post-1"), say("m-post-1", "Handled first. done: steer s1"), resultLine(false, "finished"))
	gotA := confirmOf(m, s, a)
	gotB := confirmOf(m, s, b)
	if gotA.Value("confirm") != confirmDone || gotA.Value("uptake") != uptakeMidTurn {
		t.Fatalf("confirmed tag after restart must settle as confirmed/mid_turn, got %v", gotA)
	}
	if gotB.Value("confirm") != confirmNot || gotB.Value("confirm_reason") != "restarted" {
		t.Fatalf("unseen steer after restart must settle as not_confirmed/restarted (not stuck pending), got %v", gotB)
	}
	if len(stdinLog(s)) != 3 {
		t.Fatalf("no resend after restart, got %q", stdinLog(s))
	}
}

// Regression for T-0800: if stream uptake classifies a steer as new_turn even
// though the agent already wrote its confirmation tag in the finishing turn,
// settle it as confirmed/mid_turn immediately.
func TestSteerConfirmEarlyTagPromotesNewTurn(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := userSteer(t, m, s, "quick note", SteerOptions{})
	waitLog(t, s, 2)
	// No new msgStart between steer delivery and result, yet agent confirms s1.
	play(m, s, say("m-same", "Got it. done: steer s1"), resultLine(false, "ok"))
	got := confirmOf(m, s, a)
	if got.Value("confirm") != confirmDone || got.Value("uptake") != uptakeMidTurn || len(stdinLog(s)) != 2 {
		t.Fatalf("expected immediate confirmation and mid_turn promotion, got %v / %q", got, stdinLog(s))
	}
}

// T-0783 audit item 2: a turn with both a mid_turn steer (A) and a new_turn
// steer (B).  The resend of A waits until B's own turn ends (avoiding a
// resend overlapping Claude Code's automatic next turn), then A is resent
// once and confirmed; neither stays pending.
func TestSteerConfirmMixedMidTurnAndNewTurn(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := userSteer(t, m, s, "absorbed mid-turn", SteerOptions{})
	waitLog(t, s, 2)
	play(m, s, msgStart("m-take-a")) // A's API request takes it in
	b := userSteer(t, m, s, "late new turn", SteerOptions{})
	waitLog(t, s, 3)
	play(m, s, resultLine(false, "done"))
	gotA, gotB := confirmOf(m, s, a), confirmOf(m, s, b)
	if gotA.Value("uptake") != uptakeMidTurn || gotB.Value("uptake") != uptakeNewTurn {
		t.Fatalf("uptakes: want A mid_turn B new_turn, got %v / %v", gotA, gotB)
	}
	if gotA.Value("confirm") != confirmPending || gotB.Value("confirm") != confirmPending || len(stdinLog(s)) != 3 {
		t.Fatalf("B starts its own turn first, A waits: got %v / %v log=%q", gotA, gotB, stdinLog(s))
	}
	// B's own turn: B confirms, A is resent once.
	play(m, s, msgStart("m-b"), say("m-b", "done: steer s2"), resultLine(false, "ok"))
	log := waitLog(t, s, 4)
	if !strings.Contains(log[3], "[steer s1]") || strings.Contains(log[3], "[steer s2]") {
		t.Fatalf("A resent after B's turn, got %q", log[3])
	}
	// A's resend turn confirms it.
	play(m, s, msgStart("m-ra"), say("m-ra", "done: steer s1"), resultLine(false, "ok"))
	if confirmOf(m, s, a).Value("confirm") != confirmDone || confirmOf(m, s, b).Value("confirm") != confirmDone ||
		len(stdinLog(s)) != 4 {
		t.Fatalf("both confirmed, got %v / %v log=%q", confirmOf(m, s, a), confirmOf(m, s, b), stdinLog(s))
	}
}
