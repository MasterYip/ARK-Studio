// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

// T-0530: POST /api/agent-sessions/{id}/steer sends immediately by default on
// running Claude Code stream sessions, queues on explicit mode:"queue" (or
// queue:true / immediate:false), and skips the queue on now:true.
func TestClaudeSteerHTTPDefaultImmediateAndExplicitQueue(t *testing.T) {
	app, _ := localGPUApp(t)
	p, err := (&reqCtx{app: app, ctx: context.Background()}).currentProject()
	if err != nil || p == nil {
		t.Fatal(err)
	}
	m := app.Sessions
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false,
	)}
	t.Setenv("ARK_FAKE_CLAUDE_STREAM", "1")
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello"), "http://127.0.0.1:1", org.LocalUsername)
	if err != nil {
		t.Fatal(err)
	}
	m.SetMeta(s, "project", pyjson.NewObject("id", p.ID(), "name", "Steer test"))
	t.Cleanup(func() {
		_, _ = m.Close(s.ID)
		waitUntil(t, "session closed", func() bool { return !m.IsActive(s) })
	})
	waitUntil(t, "first turn done", func() bool { return m.MetaValue(s, "turn_state") == "waiting" })

	// Start a slow turn so the session is running mid-turn.
	if _, err := m.SendInput(nil, s.ID, "slow turn", nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "slow turn active", func() bool {
		return m.MetaValue(s, "turn_state") == "running" && strings.Contains(stdoutOf(t, app, s.ID), "echo: slow turn")
	})

	// 1. Default POST /steer delivers immediately (stdin) instead of queueing.
	rDirect := gpuCall(t, app, "POST", "/api/agent-sessions/"+s.ID+"/steer", map[string]any{"text": "direct steer"}, nil)
	if rDirect.code != 200 {
		t.Fatalf("direct steer: %d %s", rDirect.code, rDirect.raw)
	}
	stDirect, _ := rDirect.body["steer"].(map[string]any)
	if stDirect["status"] != "delivered" || stDirect["channel"] != "stdin" {
		t.Fatalf("expected immediate delivered/stdin steer, got %v", stDirect)
	}
	sessDirect, _ := rDirect.body["session"].(map[string]any)
	caps, _ := sessDirect["capabilities"].(map[string]any)
	if caps["live_steer"] != true {
		t.Fatalf("expected live_steer=true capability, got %v", caps)
	}

	// 2. Explicit mode:"queue" queues until turn end.
	rQueue := gpuCall(t, app, "POST", "/api/agent-sessions/"+s.ID+"/steer", map[string]any{"text": "queued steer", "mode": "queue"}, nil)
	if rQueue.code != 200 {
		t.Fatalf("queued steer: %d %s", rQueue.code, rQueue.raw)
	}
	stQueue, _ := rQueue.body["steer"].(map[string]any)
	if stQueue["status"] != "queued" || stQueue["channel"] != "next_turn" {
		t.Fatalf("expected queued/next_turn steer, got %v", stQueue)
	}

	// 3. Explicit immediate:false also queues.
	rImmFalse := gpuCall(t, app, "POST", "/api/agent-sessions/"+s.ID+"/steer", map[string]any{"text": "queued steer 2", "immediate": false}, nil)
	if rImmFalse.code != 200 {
		t.Fatalf("immediate:false steer: %d %s", rImmFalse.code, rImmFalse.raw)
	}
	stImmFalse, _ := rImmFalse.body["steer"].(map[string]any)
	if stImmFalse["status"] != "queued" {
		t.Fatalf("expected immediate:false to queue, got %v", stImmFalse)
	}

	// 4. Ctrl+Enter (now:true) sends immediately even if paired with queue preference.
	rNow := gpuCall(t, app, "POST", "/api/agent-sessions/"+s.ID+"/steer", map[string]any{"text": "ctrl enter steer", "now": true}, nil)
	if rNow.code != 200 {
		t.Fatalf("now steer: %d %s", rNow.code, rNow.raw)
	}
	stNow, _ := rNow.body["steer"].(map[string]any)
	if stNow["status"] != "delivered" || stNow["channel"] != "stdin" {
		t.Fatalf("expected now:true delivered/stdin steer, got %v", stNow)
	}
}
