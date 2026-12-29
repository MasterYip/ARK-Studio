// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

type parallelProbeRunner struct {
	delay     time.Duration
	arrived   atomic.Int32
	inFlight  atomic.Int32
	maxFlight atomic.Int32
	release   chan struct{}
	once      sync.Once
	target    int32
}

func (r *parallelProbeRunner) track() {
	cur := r.inFlight.Add(1)
	for {
		prev := r.maxFlight.Load()
		if cur <= prev || r.maxFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer r.inFlight.Add(-1)
	if r.arrived.Add(1) >= r.target {
		r.once.Do(func() { close(r.release) })
	}
	select {
	case <-r.release:
	case <-time.After(2 * time.Second):
	}
	if r.delay > 0 {
		time.Sleep(r.delay)
	}
}

func (r *parallelProbeRunner) Version(program string) RunResult {
	r.track()
	return RunResult{ReturnCode: intp(0), Stdout: "1.0.0"}
}

func (r *parallelProbeRunner) List(argv []string) RunResult {
	switch filepath.Base(argv[0]) {
	case "codex":
		return RunResult{ReturnCode: intp(0), Stdout: `{"models":[{"slug":"codex-m"}]}`}
	case "gemini":
		return RunResult{ReturnCode: intp(0), Stdout: `[{"id":"gemini-m","displayName":"Gemini M"}]`}
	case "agy":
		return RunResult{ReturnCode: intp(0), Stdout: "gemini-3.8-flash-high\tGemini 3.8 Flash High\n"}
	default:
		return RunResult{ReturnCode: intp(0), Stdout: "provider/model-a\n"}
	}
}

func (r *parallelProbeRunner) HTTPGet(string, [][2]string) HTTPResult {
	return HTTPResult{Status: intp(200), Body: `{"data":[{"id":"remote-m"}]}`}
}

func TestSnapshotUncachedProbesConcurrentlyAndDeterministically(t *testing.T) {
	home := t.TempDir()
	private := dshTestEnv(t)
	writeDSHAssistant(t, private, `{"base_url":"https://relay.example/v1","api_key":"sk-parallel-key","model":"dsh-m"}`)
	t.Setenv("ANTHROPIC_API_KEY", "sk-claude-key")

	ids := []string{"claude", "codex", "dsh", "opencode", "gemini", AntigravityID}
	presets := make([]*pyjson.Object, 0, len(ids))
	for _, id := range ids {
		name := id
		if id == AntigravityID {
			name = "agy"
		}
		exe := filepath.Join(home, name)
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		presets = append(presets, pyjson.NewObject("id", id, "label", strings.ToUpper(id), "command", []string{exe}))
	}

	runner := &parallelProbeRunner{
		delay:   120 * time.Millisecond,
		release: make(chan struct{}),
		target:  int32(len(ids)),
	}
	c := &Catalog{Presets: presets, Home: home, TTL: DefaultTTL, Runner: runner}

	started := time.Now()
	snap := c.Snapshot(false)
	elapsed := time.Since(started)

	if got := runner.maxFlight.Load(); got != int32(len(ids)) {
		t.Fatalf("maxFlight=%d, want %d (all probes should execute concurrently)", got, len(ids))
	}
	if elapsed >= time.Duration(len(ids))*runner.delay {
		t.Fatalf("elapsed=%v, expected well below serial duration %v", elapsed, time.Duration(len(ids))*runner.delay)
	}
	if snap.Value("total") != int64(len(ids)) {
		t.Fatalf("total=%v, want %d", snap.Value("total"), len(ids))
	}
	list := snap.Value("providers").([]any)
	var gotIDs []string
	var agyStatus string
	for _, raw := range list {
		item := raw.(*pyjson.Object)
		id := pyjson.Str(item.Value("id"))
		gotIDs = append(gotIDs, id)
		if id == AntigravityID {
			agyStatus = pyjson.Str(item.Value("status"))
		}
	}
	if agyStatus != "ready" {
		t.Fatalf("antigravity status=%q, want ready (antigravityListed should propagate)", agyStatus)
	}
	// Sorted by status (ready < unknown < unauthenticated < missing) then label.
	// Note: claude (env key), dsh (assistant key), antigravity (agy models ok) are ready.
	for i := 1; i < len(list); i++ {
		prev := list[i-1].(*pyjson.Object)
		curr := list[i].(*pyjson.Object)
		po := statusOrder[pyjson.Str(prev.Value("status"))]
		co := statusOrder[pyjson.Str(curr.Value("status"))]
		if po > co || (po == co && strings.ToLower(pyjson.Str(prev.Value("label"))) > strings.ToLower(pyjson.Str(curr.Value("label")))) {
			t.Fatalf("providers not sorted deterministically: %v", gotIDs)
		}
	}
}
