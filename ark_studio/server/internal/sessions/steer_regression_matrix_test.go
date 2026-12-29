// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// T-0785: ten isolated, deterministic steer scenarios driven through the
// recorded-shape Claude Code stream-json fixtures / the same fake-stream
// harness as steer_turn_test.go.  Each row checks the acceptance state
// (delivered, uptake, confirm, resend) and logs it for the task report.
// These are simulated Claude Code event streams, not live Opus sessions.

func matrixWorkSteer(t *testing.T, text string) (*Manager, *Session, *pyjson.Object) {
	t.Helper()
	m, s := mutedClaude(t)
	work := fixtureLines(t, "claude_opus_5_5_work_no_confirm.jsonl")
	cut := fixtureIndex(t, work, `"msg_opus_work_2"`)
	start := len(stdinLog(s))
	if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
		t.Fatal(err)
	}
	waitLog(t, s, start+1)
	play(m, s, work[:cut]...)
	st := userSteer(t, m, s, text, SteerOptions{})
	waitLog(t, s, start+2)
	play(m, s, work[cut:]...)
	waitResend := start + 3 // first automatic resend
	waitLog(t, s, waitResend)
	return m, s, st
}

func matrixLimitFlow(t *testing.T, text string) (*Manager, *Session, *pyjson.Object) {
	t.Helper()
	m, s, st := matrixWorkSteer(t, text)
	before := len(stdinLog(s))
	play(m, s, fixtureLines(t, "claude_opus_5_5_resend_no_confirm_1.jsonl")...)
	waitLog(t, s, before+1)
	play(m, s, fixtureLines(t, "claude_opus_5_5_resend_no_confirm_2.jsonl")...)
	return m, s, st
}

func matrixRow(t *testing.T, n int, scenario string, got *pyjson.Object, wantConfirm, wantReason, wantUptake string, wantResends int64, note string) {
	t.Helper()
	status := strOr(got.Value("status"))
	uptake, confirm, reason := strOr(got.Value("uptake")), strOr(got.Value("confirm")), strOr(got.Value("confirm_reason"))
	resends := int64Of(got.Value("resends"))
	t.Logf("REGRESSION_ROW | %02d | %s | delivered=%s | uptake=%s | confirm=%s | reason=%s | resends=%d | %s",
		n, scenario, status, uptake, confirm, reason, resends, note)
	if status != "delivered" || uptake != wantUptake || confirm != wantConfirm || reason != wantReason || resends != wantResends {
		t.Fatalf("row %d (%s): want delivered/uptake=%s/confirm=%s/reason=%s/resends=%d, got status=%s uptake=%s confirm=%s reason=%s resends=%d (%v)",
			n, scenario, wantUptake, wantConfirm, wantReason, wantResends, status, uptake, confirm, reason, resends, got)
	}
}

func TestSteerRegressionMatrix(t *testing.T) {
	t.Parallel()
	// 01: Opus never echoes the marker -> exactly 2 auto resends, then not_confirmed.
	t.Run("01_opus_no_marker_limit_two", func(t *testing.T) {
		m, s, st := matrixLimitFlow(t, "use the cache")
		log := stdinLog(s)
		if len(log) != 4 || countPrefix(log, resendHead) != 2 {
			t.Fatalf("want 2 auto resends, got %q", log)
		}
		matrixRow(t, 1, "opus_no_marker_limit", confirmOf(m, s, st), confirmNot, "limit", uptakeMidTurn, 2,
			fmt.Sprintf("auto_resends=%d", countPrefix(log, resendHead)))
	})

	// 02: Opus confirms in the aggregated assistant text before the result.
	t.Run("02_opus_confirm_assistant", func(t *testing.T) {
		m, s := mutedClaude(t)
		startTurn(t, m, s, "work")
		st := midSteer(t, m, s, "confirm in assistant")
		play(m, s, say("m-confirm-a", "Handled. done: steer s1"), resultLine(false, "done"))
		if n := len(stdinLog(s)); n != 2 {
			t.Fatalf("confirmed steer must not resend, got %q", stdinLog(s))
		}
		matrixRow(t, 2, "opus_confirm_assistant", confirmOf(m, s, st), confirmDone, "", uptakeMidTurn, 0, "no_resend")
	})

	// 03: Opus confirms only in the result summary (assistant text omits it).
	t.Run("03_opus_confirm_result", func(t *testing.T) {
		m, s := mutedClaude(t)
		startTurn(t, m, s, "work")
		st := midSteer(t, m, s, "confirm in result")
		play(m, s, say("m-confirm-r", "Handled."), resultLine(false, "Handled.\ndone: steer s1"))
		if n := len(stdinLog(s)); n != 2 {
			t.Fatalf("confirmed steer must not resend, got %q", stdinLog(s))
		}
		matrixRow(t, 3, "opus_confirm_result_only", confirmOf(m, s, st), confirmDone, "", uptakeMidTurn, 0, "no_resend")
	})

	// 04: confirmation only in the partial stream_event text_delta stream.
	t.Run("04_partial_stream_confirm", func(t *testing.T) {
		m, s := mutedClaude(t)
		lines := fixtureLines(t, "claude_opus_5_5_partial_confirm.jsonl")
		cut := fixtureIndex(t, lines, `"msg_opus_partial_confirm"`)
		start := len(stdinLog(s))
		if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
			t.Fatal(err)
		}
		waitLog(t, s, start+1)
		play(m, s, lines[:cut]...)
		st := userSteer(t, m, s, "confirm in partial text", SteerOptions{})
		waitLog(t, s, start+2)
		play(m, s, lines[cut:]...)
		if n := len(stdinLog(s)); n != start+2 {
			t.Fatalf("confirmed steer must not resend, got %q", stdinLog(s))
		}
		matrixRow(t, 4, "partial_stream_confirm", confirmOf(m, s, st), confirmDone, "", uptakeMidTurn, 0, "no_resend")
	})

	// 05: person presses Resend after the automatic limit (session waiting).
	t.Run("05_manual_resend_after_limit", func(t *testing.T) {
		m, s, st := matrixLimitFlow(t, "rename the field")
		if got := confirmOf(m, s, st); got.Value("confirm") != confirmNot {
			t.Fatalf("limit first, got %v", got)
		}
		n := len(stdinLog(s))
		res, err := m.SendSteerNow(nil, s.ID, strOr(st.Value("id")), "alice")
		if err != nil || res.Value("mode") != "resend_stdin" {
			t.Fatalf("manual resend after limit, got %v %v", res, err)
		}
		waitLog(t, s, n+1)
		play(m, s, msgStart("m-manual-1"), say("m-manual-1", "Renamed. done: steer s1"), resultLine(false, "ok"))
		matrixRow(t, 5, "manual_resend_after_limit", confirmOf(m, s, st), confirmDone, "", uptakeMidTurn, 2, "manual_resend_stdin=1")
	})

	// 06: person presses Resend while another turn runs (queued for its end).
	t.Run("06_manual_resend_while_running", func(t *testing.T) {
		m, s, st := matrixLimitFlow(t, "rename while busy")
		startTurn(t, m, s, "other work")
		n := len(stdinLog(s))
		res, err := m.SendSteerNow(nil, s.ID, strOr(st.Value("id")), "alice")
		if err != nil || res.Value("mode") != "resend_next_turn" || confirmOf(m, s, st).Value("confirm") != confirmQueued {
			t.Fatalf("queued manual resend, got %v %v / %v", res, err, confirmOf(m, s, st))
		}
		play(m, s, resultLine(false, "ok"))
		log := waitLog(t, s, n+1)
		if !strings.Contains(log[n], "[steer s1]\n> rename while busy") {
			t.Fatalf("queued resend after the running turn, got %q", log[n])
		}
		play(m, s, msgStart("m-manual-2"), say("m-manual-2", "done: steer s1"), resultLine(false, "ok"))
		matrixRow(t, 6, "manual_resend_while_running", confirmOf(m, s, st), confirmDone, "", uptakeMidTurn, 2, "manual_resend_next_turn=1")
	})

	// 07: Stop before the steer is taken in (new_turn) -> no resend.
	t.Run("07_stop_before_uptake", func(t *testing.T) {
		m, s := mutedClaude(t)
		lines := fixtureLines(t, "claude_opus_5_5_stopped_before_uptake.jsonl")
		start := len(stdinLog(s))
		if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
			t.Fatal(err)
		}
		waitLog(t, s, start+1)
		play(m, s, lines[:len(lines)-1]...)
		st := userSteer(t, m, s, "stopped before uptake", SteerOptions{})
		waitLog(t, s, start+2)
		m.mu.Lock()
		s.Meta.Set("turn_state", "interrupting")
		m.mu.Unlock()
		play(m, s, lines[len(lines)-1])
		if n := len(stdinLog(s)); n != start+2 {
			t.Fatalf("stopped steer must not resend, got %q", stdinLog(s))
		}
		matrixRow(t, 7, "stop_before_uptake", confirmOf(m, s, st), confirmNot, "stopped", uptakeNewTurn, 0, "no_resend")
	})

	// 08: API failure before the steer is taken in (new_turn) -> no resend.
	t.Run("08_fail_before_uptake", func(t *testing.T) {
		m, s := mutedClaude(t)
		lines := fixtureLines(t, "claude_opus_5_5_failed_before_uptake.jsonl")
		start := len(stdinLog(s))
		if _, err := m.SendInput(nil, s.ID, "work", nil); err != nil {
			t.Fatal(err)
		}
		waitLog(t, s, start+1)
		play(m, s, lines[:len(lines)-1]...)
		st := userSteer(t, m, s, "failed before uptake", SteerOptions{})
		waitLog(t, s, start+2)
		play(m, s, lines[len(lines)-1])
		if n := len(stdinLog(s)); n != start+2 {
			t.Fatalf("failed-turn steer must not resend, got %q", stdinLog(s))
		}
		matrixRow(t, 8, "fail_before_uptake", confirmOf(m, s, st), confirmNot, "failed", uptakeNewTurn, 0, "no_resend")
	})

	// 09: server hot restart, agent still writes the tag -> confirmed.
	t.Run("09_restart_confirm_after", func(t *testing.T) {
		m, s := mutedClaude(t)
		startTurn(t, m, s, "work")
		st := midSteer(t, m, s, "confirm after restart")
		steerConfirms.Delete(s)
		steerTracks.Delete(s)
		play(m, s, say("m-restart-c", "Handled after restart. done: steer s1"), resultLine(false, "ok"))
		if n := len(stdinLog(s)); n != 2 {
			t.Fatalf("confirmed after restart must not resend, got %q", stdinLog(s))
		}
		matrixRow(t, 9, "restart_confirm_after", confirmOf(m, s, st), confirmDone, "", uptakeMidTurn, 0, "no_resend")
	})

	// 10: server hot restart, no tag ever -> explicit not_confirmed, no resend.
	t.Run("10_restart_no_tag", func(t *testing.T) {
		m, s := mutedClaude(t)
		startTurn(t, m, s, "work")
		st := midSteer(t, m, s, "no tag after restart")
		steerConfirms.Delete(s)
		steerTracks.Delete(s)
		play(m, s, say("m-restart-n", "Handled but forgot the marker."), resultLine(false, "ok"))
		if n := len(stdinLog(s)); n != 2 {
			t.Fatalf("restart without tag must not auto resend, got %q", stdinLog(s))
		}
		matrixRow(t, 10, "restart_no_tag", confirmOf(m, s, st), confirmNot, "restarted", uptakeNewTurn, 0, "no_resend")
	})
}
