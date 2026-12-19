// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessionnudge"
)

// T-0530: Claude Code stream sessions expose live_steer=true, deliver steer
// immediately into a running turn by default, and still honor explicit
// SteerOptions{Queue: true} when the user prefers queuing until turn end.
func TestClaudeStreamSteerImmediateByDefaultAndExplicitQueue(t *testing.T) {
	t.Parallel()
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "first turn done", func() bool { return metaOf(m, s, "turn_state") == "waiting" })

	// Capability flag live_steer must be true for Claude Code stream sessions.
	pub := m.Public(s, false)
	caps, _ := pub.Value("capabilities").(*pyjson.Object)
	if caps == nil || !pyjson.Truthy(caps.Value("stream_input")) || !pyjson.Truthy(caps.Value("live_steer")) {
		t.Fatalf("expected stream_input=true and live_steer=true, got %v", caps)
	}

	// Start a slow turn so turn_state == "running".
	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn active", func() bool {
		return metaOf(m, s, "turn_state") == "running" && strings.Contains(logText(m, s), "echo: slow work")
	})
	if !m.CanLiveSteer(s) {
		t.Fatal("expected running Claude Code stream session to report CanLiveSteer=true")
	}

	// (a) Default Steer delivers immediately mid-turn via stdin.
	direct, err := m.Steer(nil, s.ID, "steer immediately", nil)
	if err != nil {
		t.Fatalf("default Steer failed: %v", err)
	}
	directSteer, _ := direct.Value("steer").(*pyjson.Object)
	if directSteer == nil || directSteer.Value("status") != "delivered" || directSteer.Value("channel") != "stdin" {
		t.Fatalf("expected immediate stdin delivery, got %v", directSteer)
	}
	waitFor(t, "mid-turn direct steer received", func() bool {
		return strings.Contains(logText(m, s), "mid-turn: steer immediately")
	})

	// (b) Explicit Queue mode queues until the turn ends.
	queued, err := m.SteerWithOptions(nil, s.ID, "wait for turn end", nil, SteerOptions{Queue: true})
	if err != nil {
		t.Fatalf("explicit queue Steer failed: %v", err)
	}
	queuedSteer, _ := queued.Value("steer").(*pyjson.Object)
	if queuedSteer == nil || queuedSteer.Value("status") != "queued" || queuedSteer.Value("channel") != "next_turn" {
		t.Fatalf("expected queued next_turn steer, got %v", queuedSteer)
	}
	if strings.Contains(logText(m, s), "mid-turn: wait for turn end") || strings.Contains(logText(m, s), "echo: wait for turn end") {
		t.Fatal("explicitly queued steer must not be injected mid-turn")
	}

	// Once the slow turn finishes, the queued message runs as the next turn.
	waitFor(t, "queued steer drained after turn end", func() bool {
		return strings.Contains(logText(m, s), "echo: wait for turn end")
	})
}

// T-0530: ARK nudge/update delivery sends directly into a running Claude Code
// stream session without waiting for the turn to finish, while still waiting
// for harnesses that cannot accept mid-turn input.
func TestARKNudgeDeliversDirectlyWhileClaudeStreamRunning(t *testing.T) {
	t.Parallel()
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "first turn done", func() bool { return metaOf(m, s, "turn_state") == "waiting" })

	if _, err := m.Steer(nil, s.ID, "slow work", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "slow turn running", func() bool {
		return metaOf(m, s, "turn_state") == "running" && strings.Contains(logText(m, s), "echo: slow work")
	})

	rows := []int64{1}
	n := &sessionnudge.Nudger{D: sessionnudge.Deps{
		Sessions: func() []sessionnudge.Session {
			pub := m.Public(s, false)
			status := strOr(pub.Value("status"))
			return []sessionnudge.Session{{
				ID:        s.ID,
				ProjectID: "prj_test",
				User:      "alice",
				Idle:      status == "idle",
				Accepts:   true,
				LiveSteer: status == "running" && m.CanLiveSteer(s),
			}}
		},
		Top: func(context.Context, string) (string, int64, error) {
			return "e1", rows[len(rows)-1], nil
		},
		Since: func(_ context.Context, _ sessionnudge.Session, after int64) (sessionnudge.Batch, error) {
			b := sessionnudge.Batch{Epoch: "e1", Top: after}
			for _, r := range rows {
				if r > after {
					b.Items = append(b.Items, pyjson.NewObject("summary", "alice replied on T-0530"))
					b.Top = r
				}
			}
			return b, nil
		},
		Send: func(ns sessionnudge.Session, text string) error {
			_, err := m.SendInput(nil, ns.ID, text, nil)
			return err
		},
	}}

	ctx := context.Background()
	if got := n.Tick(ctx); len(got) != 0 {
		t.Fatalf("first sight should only record cursor, got %v", got)
	}
	rows = append(rows, 2)
	if got := n.Tick(ctx); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("expected direct mid-turn ARK update delivery, got %v", got)
	}
	waitFor(t, "mid-turn ARK update received by running Claude session", func() bool {
		return strings.Contains(logText(m, s), "mid-turn: ARK UPDATE for ARK session "+s.ID)
	})
}
