// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T-0783: deterministic reproduction from recorded-shape Claude Code
// stream-json events (claude-opus-5-5).  The fixtures are raw stream-json
// lines under testdata/claude_opus_5_5_*.jsonl; the test plays them exactly
// as process.go does (stream_event lines go to observeSteerStreamEvent,
// everything else to observeStreamLine) and injects a person's steer between
// the recorded events.

func fixtureLines(t *testing.T, name string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func fixtureIndex(t *testing.T, lines []string, substr string) int {
	t.Helper()
	for i, line := range lines {
		if strings.Contains(line, substr) {
			return i
		}
	}
	t.Fatalf("fixture line %q not found", substr)
	return -1
}

// T-0783 reproduction 1: Claude Code ends the turn with a stopped result
// after the steer was written but before any API request took it in (so its
// uptake is new_turn).  It must not stay confirm=pending forever; the stop
// settles it explicitly as not_confirmed/stopped and sends no resend.
func TestClaudeOpusFixtureStopBeforeUptakeSettlesNotConfirmed(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	lines := fixtureLines(t, "claude_opus_5_5_stopped_before_uptake.jsonl")
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, lines[:len(lines)-1]...)
	st := userSteer(t, m, s, "stop this before you take it in", SteerOptions{})
	waitLog(t, s, start+2)
	m.mu.Lock()
	s.Meta.Set("turn_state", "interrupting")
	m.mu.Unlock()
	play(m, s, lines[len(lines)-1])
	got := confirmOf(m, s, st)
	if got.Value("uptake") != uptakeNewTurn || got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "stopped" {
		t.Fatalf("stopped new_turn steer: want uptake=new_turn confirm=not_confirmed/stopped, got %v", got)
	}
	if int64Of(got.Value("resends")) != 0 || len(stdinLog(s)) != start+2 {
		t.Fatalf("stop must not resend, got resends=%v log=%q", got.Value("resends"), stdinLog(s))
	}
}

// T-0783 reproduction 2: a failed (API error) turn ends before the steer is
// taken in: not_confirmed/failed, no automatic resend, no permanent pending.
func TestClaudeOpusFixtureFailureBeforeUptakeSettlesNotConfirmed(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	lines := fixtureLines(t, "claude_opus_5_5_failed_before_uptake.jsonl")
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, lines[:len(lines)-1]...)
	st := userSteer(t, m, s, "fail before taking this in", SteerOptions{})
	waitLog(t, s, start+2)
	play(m, s, lines[len(lines)-1])
	got := confirmOf(m, s, st)
	if got.Value("uptake") != uptakeNewTurn || got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "failed" {
		t.Fatalf("failed new_turn steer: want uptake=new_turn confirm=not_confirmed/failed, got %v", got)
	}
	if int64Of(got.Value("resends")) != 0 || len(stdinLog(s)) != start+2 {
		t.Fatalf("failed turn must not resend, got resends=%v log=%q", got.Value("resends"), stdinLog(s))
	}
}

// T-0783 reproduction 3: Opus writes its confirmation in the partial
// stream_event text_delta stream only (no aggregated assistant line, and the
// result summary does not repeat the marker).  The partial stream must be
// parsed so the steer becomes confirmed instead of being resent.
func TestClaudeOpusFixturePartialStreamConfirmOnly(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	lines := fixtureLines(t, "claude_opus_5_5_partial_confirm.jsonl")
	cut := fixtureIndex(t, lines, `"msg_opus_partial_confirm"`)
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, lines[:cut]...)
	st := userSteer(t, m, s, "confirm in streamed text", SteerOptions{})
	waitLog(t, s, start+2)
	play(m, s, lines[cut:]...)
	got := confirmOf(m, s, st)
	if got.Value("confirm") != confirmDone || got.Value("uptake") != uptakeMidTurn || int64Of(got.Value("resends")) != 0 {
		t.Fatalf("partial stream confirmation: want confirmed/mid_turn/0 resends, got %v", got)
	}
	if len(stdinLog(s)) != start+2 {
		t.Fatalf("confirmed steer must not be resent, got %q", stdinLog(s))
	}
}

// T-0783 reproduction 4: after a server hot restart (in-memory confirm and
// uptake maps wiped) the partial stream still carries the confirmation tag;
// it must settle as confirmed, not linger pending or become unconfirmed.
func TestClaudeOpusFixtureRestartPartialConfirm(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	lines := fixtureLines(t, "claude_opus_5_5_partial_confirm.jsonl")
	cut := fixtureIndex(t, lines, `"msg_opus_partial_confirm"`)
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, lines[:cut]...)
	st := userSteer(t, m, s, "persist across restart", SteerOptions{})
	waitLog(t, s, start+2)
	steerConfirms.Delete(s)
	steerTracks.Delete(s)
	play(m, s, lines[cut:]...)
	got := confirmOf(m, s, st)
	if got.Value("confirm") != confirmDone || int64Of(got.Value("resends")) != 0 {
		t.Fatalf("restart + partial stream confirmation: want confirmed/0 resends, got %v", got)
	}
	if len(stdinLog(s)) != start+2 {
		t.Fatalf("confirmed steer after restart must not be resent, got %q", stdinLog(s))
	}
}

// T-0785 acceptance: an Opus turn that never echoes the marker is resent
// automatically at most twice, then reaches not_confirmed/limit (never
// pending), and its Resend is available.
func TestClaudeOpusFixtureNoConfirmLimitTwo(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	work := fixtureLines(t, "claude_opus_5_5_work_no_confirm.jsonl")
	cut := fixtureIndex(t, work, `"msg_opus_work_2"`)
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, work[:cut]...)
	st := userSteer(t, m, s, "use the cache", SteerOptions{})
	waitLog(t, s, start+2)
	play(m, s, work[cut:]...)
	log := waitLog(t, s, start+3) // automatic resend 1
	if !strings.HasPrefix(log[start+2], resendHead) || !strings.Contains(log[start+2], "> use the cache") {
		t.Fatalf("first automatic resend, got %q", log[start+2])
	}
	if got := confirmOf(m, s, st); got.Value("confirm") != confirmPending || int64Of(got.Value("resends")) != 1 {
		t.Fatalf("after resend 1: want pending/resends=1, got %v", got)
	}
	play(m, s, fixtureLines(t, "claude_opus_5_5_resend_no_confirm_1.jsonl")...)
	waitLog(t, s, start+4) // automatic resend 2
	if got := confirmOf(m, s, st); got.Value("confirm") != confirmPending || int64Of(got.Value("resends")) != 2 {
		t.Fatalf("after resend 2: want pending/resends=2, got %v", got)
	}
	play(m, s, fixtureLines(t, "claude_opus_5_5_resend_no_confirm_2.jsonl")...)
	got := confirmOf(m, s, st)
	if got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "limit" || int64Of(got.Value("resends")) != 2 {
		t.Fatalf("after the limit: want not_confirmed/limit/resends=2, got %v", got)
	}
	if log := stdinLog(s); len(log) != start+4 || countPrefix(log, resendHead) != 2 {
		t.Fatalf("exactly two automatic resends, got %q", log)
	}
}

// T-0785: Opus echoes the steer marker and confirms on the same line; the
// quoted marker must not hide the real confirmation.
func TestClaudeOpusFixtureEchoMarkerAndConfirmSameLine(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	lines := fixtureLines(t, "claude_opus_5_5_echo_marker_confirm.jsonl")
	cut := fixtureIndex(t, lines, `"msg_opus_echo_confirm"`)
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, lines[:cut]...)
	st := userSteer(t, m, s, "same line confirm", SteerOptions{})
	waitLog(t, s, start+2)
	play(m, s, lines[cut:]...)
	got := confirmOf(m, s, st)
	if got.Value("confirm") != confirmDone || int64Of(got.Value("resends")) != 0 {
		t.Fatalf("echoed marker + confirmation: want confirmed/0 resends, got %v", got)
	}
	if len(stdinLog(s)) != start+2 {
		t.Fatalf("confirmed steer must not be resent, got %q", stdinLog(s))
	}
}

// T-0783 reproduction 5: when writing the automatic resend turn fails, the
// steer must settle as not_confirmed/send_failed instead of staying pending
// forever with the resend consumed.
func TestSteerAutoResendWriteFailureSettlesNotConfirmed(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	startTurn(t, m, s, "work")
	a := midSteer(t, m, s, "please rename it")
	m.mu.Lock()
	s.proc.closeStdin()
	m.mu.Unlock()
	play(m, s, resultLine(false, "finished"))
	got := confirmOf(m, s, a)
	if got.Value("confirm") != confirmNot || got.Value("confirm_reason") != "send_failed" {
		t.Fatalf("failed auto resend write: want not_confirmed/send_failed, got %v", got)
	}
	if int64Of(got.Value("resends")) != 0 {
		t.Fatalf("a resend that was never written must not consume the automatic limit, got resends=%v", got.Value("resends"))
	}
}

// T-0785 security regression: the partial stream scanner must not confirm
// from an echoed steer marker, a thinking_delta, or a sub-agent's
// text_delta.  Only the main conversation's own text_delta counts.
func TestClaudeOpusFixturePartialIgnoresMarkerEchoThinkingAndSubagents(t *testing.T) {
	t.Parallel()
	m, s := mutedClaude(t)
	lines := fixtureLines(t, "claude_opus_5_5_partial_not_confirm.jsonl")
	cut := fixtureIndex(t, lines, `"msg_opus_partial_nc_confirm"`)
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, lines[:cut]...)
	st := userSteer(t, m, s, "do not false-confirm", SteerOptions{})
	waitLog(t, s, start+2)
	play(m, s, lines[cut:]...)
	got := confirmOf(m, s, st)
	if got.Value("confirm") != confirmPending || int64Of(got.Value("resends")) != 1 {
		t.Fatalf("marker echo/thinking/subagent must not confirm: want pending/resends=1, got %v", got)
	}
	if log := stdinLog(s); len(log) != start+3 || !strings.HasPrefix(log[start+2], resendHead) {
		t.Fatalf("one automatic resend after the unconfirmed turn, got %q", log)
	}
}
