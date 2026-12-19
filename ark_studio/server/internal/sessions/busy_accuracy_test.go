// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func seedCachedItems(m *Manager, s *Session, items []*pyjson.Object) {
	in := transcriptInputLocked(s)
	c := m.transcriptCacheFor(s.ID)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.key = strings.Join([]string{in.SessionID, in.Prompt, pyjson.Str(in.PromptAt), in.Platform}, "\x00")
	c.b = newTranscriptBuilder(in)
	c.b.items = items
	c.last = nil
	c.lastKey = ""
	c.busyValid = false
	c.truncated = false
}

func TestBusyGhostCountReplayZero(t *testing.T) {
	items := make([]*pyjson.Object, 0, 100)
	// Replay the exact s_2026120701424136ccde failure mode:
	// 12 completed Bash(run_in_background: true, status: "ok") without task objects,
	// plus 2 completed Agent(run_in_background: true, status: "ok") without task objects,
	// plus 75 completed structured tasks.
	for i := 0; i < 12; i++ {
		items = append(items, pyjson.NewObject(
			"id", fmt.Sprintf("bash-ghost-%d", i),
			"type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "go test ./...", "run_in_background", true),
		))
	}
	for i := 0; i < 2; i++ {
		items = append(items, pyjson.NewObject(
			"id", fmt.Sprintf("agent-ghost-%d", i),
			"type", "tool", "name", "Agent", "status", "ok",
			"input", pyjson.NewObject("description", "Done subagent", "run_in_background", true),
		))
	}
	for i := 0; i < 75; i++ {
		items = append(items, pyjson.NewObject(
			"id", fmt.Sprintf("done-task-%d", i),
			"type", "task",
			"task", pyjson.NewObject("id", fmt.Sprintf("t-%d", i), "type", "command", "background", true, "status", "completed"),
		))
	}
	b := busyFromItems(items)
	if b.Subagents != 0 || b.NativeSubagents != 0 || b.Background != 0 {
		t.Fatalf("ghost replay busy = %+v, want all zero", b)
	}
}

func TestBusySettledTaskClearsAsyncMeta(t *testing.T) {
	items := []*pyjson.Object{
		pyjson.NewObject(
			"id", "tool-bg-1", "type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "pytest -q", "run_in_background", true),
			"meta", pyjson.NewObject("isAsync", true, "backgroundTaskId", "bg-settled-1"),
		),
		pyjson.NewObject(
			"id", "tool-sub-1", "type", "tool", "name", "Agent", "status", "ok",
			"input", pyjson.NewObject("description", "Audit", "run_in_background", true),
			"meta", pyjson.NewObject("isAsync", true, "agentId", "ag-settled-1"),
		),
		pyjson.NewObject(
			"id", "evt-bg-done", "type", "task",
			"task", pyjson.NewObject("id", "bg-settled-1", "type", "command", "background", true, "status", "completed"),
		),
		pyjson.NewObject(
			"id", "evt-sub-done", "type", "task",
			"task", pyjson.NewObject("id", "ag-settled-1", "type", "agent", "background", true, "status", "completed"),
		),
	}
	if b := busyFromItems(items); b.Any() {
		t.Fatalf("settled task records must clear prior meta.isAsync items, got %+v", b)
	}
}

func TestBusyPlumbingProcessFilter(t *testing.T) {
	plumbingCases := []struct {
		comm, cmd string
	}{
		{"ark-server", "/usr/local/bin/ark-server agent watch --until-update"},
		{"ark-server", "/usr/local/bin/ark-server mcp"},
		{"ark-server", "/usr/local/bin/ark-server session-relay --sock /tmp/r.sock"},
		{"ark-server.exe", `"C:\Program Files\ARK Studio\ark-server.exe" agent watch --until-update`},
		{"ark-server.exe", `"C:\Program Files\ARK Studio\ark-server.exe" mcp`},
		{"ark-server.exe", `"C:\Program Files\ARK Studio\ark-server.exe" session-relay --pipe r`},
		{"conhost.exe", `\??\C:\WINDOWS\system32\conhost.exe 0x4`},
		{"OpenConsole.exe", `C:\Program Files\WindowsApps\OpenConsole.exe`},
		{"node", "node /opt/dsh_stream_bridge.mjs --stdin"},
		{"node", "node /usr/lib/node_modules/@anthropic-ai/claude-code/bin/claude"},
		{"node.exe", `node.exe C:\work\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\cli.js`},
		{"node", "node /opt/mcp-server/index.js"},
		{"gopls", "gopls serve"},
		{"gopls.exe", `C:\work\go\bin\gopls.exe serve`},
		{"pyright", "pyright-langserver --stdio"},
		{"claude", "claude --input-format stream-json"},
		{"claude.exe", `"C:\work\.local\bin\claude.exe" --input-format stream-json`},
	}
	for _, tc := range plumbingCases {
		if !isPlumbingProcess(tc.comm, tc.cmd) {
			t.Errorf("expected plumbing=true for comm=%q cmd=%q", tc.comm, tc.cmd)
		}
	}
	realCases := []struct {
		comm, cmd string
	}{
		{"sleep", "sleep 30"},
		{"python3", "python3 train.py --epochs 10"},
		{"python.exe", `C:\Python312\python.exe train.py --epochs 10`},
		{"go", "go test ./..."},
		{"go.exe", `go.exe test ./...`},
		{"pytest", "pytest -q tests/"},
		{"node", "node scripts/dev-server.js"},
		{"node.exe", `node.exe scripts\dev-server.js`},
		{"powershell.exe", `powershell.exe -NoProfile -Command "Start-Sleep 30"`},
	}
	for _, tc := range realCases {
		if isPlumbingProcess(tc.comm, tc.cmd) {
			t.Errorf("expected plumbing=false for real job comm=%q cmd=%q", tc.comm, tc.cmd)
		}
	}
}

func TestBusyProctreeRealChildSpawnAndExit(t *testing.T) {
	// Spawn a root process in its own process group that launches a nested
	// wrapper shell around a real background child. Wrapper deduplication must
	// report exactly 1 live background process, and killing it must drop the
	// count to 0 immediately.
	cmd, expectedSubstr, cleanup := spawnNestedBgChild(t)
	defer cleanup()

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID: "s_proctree_real", Folder: t.TempDir(), m: m,
		proc: &process{cmd: cmd},
		Meta: pyjson.NewObject(
			"id", "s_proctree_real", "status", "running", "platform", "claude",
			"stream_input", true, "turn_state", "waiting",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	m.sessions[s.ID] = s
	m.order = append(m.order, s.ID)

	var got Busy
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got = m.Busy(s)
		if got.Background == 1 && len(got.Processes) == 1 && strings.Contains(strings.ToLower(got.Processes[0].Command), expectedSubstr) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if got.Background != 1 || len(got.Processes) != 1 || !strings.Contains(strings.ToLower(got.Processes[0].Command), expectedSubstr) {
		t.Fatalf("expected 1 deduplicated %s process, got %+v", expectedSubstr, got)
	}
	// Verify public() serializes processes cleanly.
	pub := got.public()
	procs, _ := pub.Value("processes").([]any)
	if len(procs) != 1 {
		t.Fatalf("public().processes = %v, want 1 entry", pub.Value("processes"))
	}

	// Kill the background child directly and confirm it disappears.
	childPID := got.Processes[0].PID
	killProcessForTest(childPID)

	dropped := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := inspectSessionProcessTree(cmd.Process.Pid)
		if !snap.Supported || len(snap.Procs) == 0 {
			dropped = true
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !dropped {
		t.Fatalf("expected child PID %d to disappear from proctree", childPID)
	}
	if bAfter := m.Busy(s); bAfter.Background != 0 || len(bAfter.Processes) != 0 {
		t.Fatalf("after child exit, Busy = %+v, want Background=0", bAfter)
	}
}

func TestBusyForegroundCommandNotMiscounted(t *testing.T) {
	oldInspect := inspectProcTree
	defer func() { inspectProcTree = oldInspect }()

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID: "s_fg_check", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject(
			"id", "s_fg_check", "status", "running", "platform", "claude",
			"stream_input", true, "turn_state", "running",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	m.sessions[s.ID] = s
	m.order = append(m.order, s.ID)

	// 1 active foreground Bash tool call + 1 OS child process -> 0 background!
	seedCachedItems(m, s, []*pyjson.Object{
		pyjson.NewObject("id", "fg-1", "type", "tool", "name", "Bash", "status", "running",
			"input", pyjson.NewObject("command", "go test ./...")),
	})
	inspectProcTree = func(int) proctreeSnapshot {
		return proctreeSnapshot{
			Supported: true,
			Procs:     []LiveBgProcess{{PID: 5001, PPID: 5000, Command: "go test ./..."}},
		}
	}
	if b := m.Busy(s); b.Background != 0 || len(b.Processes) != 0 {
		t.Fatalf("active foreground command miscounted as background: %+v", b)
	}

	// 1 active foreground command + 2 OS child processes -> 1 background!
	inspectProcTree = func(int) proctreeSnapshot {
		return proctreeSnapshot{
			Supported: true,
			Procs: []LiveBgProcess{
				{PID: 5001, PPID: 5000, Command: "go test ./..."},
				{PID: 5002, PPID: 5000, Command: "python3 train.py"},
			},
		}
	}
	if b := m.Busy(s); b.Background != 1 {
		t.Fatalf("1 foreground + 1 background: got %+v, want Background=1", b)
	}

	// Once turn_state switches to waiting, any surviving OS child is background.
	m.mu.Lock()
	s.Meta.Set("turn_state", "waiting")
	m.mu.Unlock()
	inspectProcTree = func(int) proctreeSnapshot {
		return proctreeSnapshot{
			Supported: true,
			Procs:     []LiveBgProcess{{PID: 5002, PPID: 5000, Command: "python3 train.py"}},
		}
	}
	if b := m.Busy(s); b.Background != 1 || len(b.Processes) != 1 {
		t.Fatalf("waiting turn with 1 live child: got %+v, want Background=1", b)
	}
}

func TestBusyWaitingStaleGuardAndLiveChildPreservation(t *testing.T) {
	oldInspect := inspectProcTree
	oldBgGrace := busyStaleGrace
	oldSubGrace := busySubagentStaleGrace
	defer func() {
		inspectProcTree = oldInspect
		busyStaleGrace = oldBgGrace
		busySubagentStaleGrace = oldSubGrace
	}()

	busyStaleGrace = 45 * time.Second
	busySubagentStaleGrace = 5 * time.Minute
	inspectProcTree = func(int) proctreeSnapshot {
		return proctreeSnapshot{Supported: true, Procs: nil}
	}

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := &Session{
		ID: "s_stale_parent", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject(
			"id", "s_stale_parent", "status", "running", "platform", "claude",
			"stream_input", true, "turn_state", "waiting",
			"last_activity_at", time.Now().UTC().Add(-10*time.Second).Format(time.RFC3339),
		),
	}
	child := &Session{
		ID: "s_live_ark_child", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject(
			"id", "s_live_ark_child", "parent_id", parent.ID, "status", "running",
			"platform", "claude", "stream_input", true, "turn_state", "running",
		),
	}
	m.sessions[parent.ID] = parent
	m.sessions[child.ID] = child
	m.order = append(m.order, parent.ID, child.ID)

	seedCachedItems(m, parent, []*pyjson.Object{
		// Dangling background Bash task (no live OS child)
		pyjson.NewObject("id", "bg-dangle", "type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "make build", "run_in_background", true),
			"task", pyjson.NewObject("id", "bg-1", "type", "command", "background", true, "status", "running")),
		// In-process schedule timer (must survive stale guard)
		pyjson.NewObject("id", "sched-1", "type", "tool", "name", "schedule", "status", "ok",
			"input", pyjson.NewObject("DurationSeconds", int64(600), "Prompt", "Check"),
			"task", pyjson.NewObject("id", "sched-t1", "type", "command", "background", true, "status", "running")),
		// Dangling native subagent
		pyjson.NewObject("id", "sub-dangle", "type", "tool", "name", "Agent", "status", "ok",
			"input", pyjson.NewObject("description", "Explore", "run_in_background", true),
			"task", pyjson.NewObject("id", "sub-1", "type", "agent", "background", true, "status", "running")),
	})

	// 1. Fresh (10s old): dangling bg + schedule = 2, native subagent + live ARK child = 2.
	if b := m.Busy(parent); b.Background != 2 || b.NativeSubagents != 1 || b.Subagents != 2 {
		t.Fatalf("fresh waiting session: got %+v, want Background=2 NativeSubagents=1 Subagents=2", b)
	}

	// 2. Idle 2 minutes (> 45s bg grace, < 5m subagent grace):
	// dangling bg self-heals (only schedule timer remains = 1), native subagent still kept.
	m.mu.Lock()
	parent.Meta.Set("last_activity_at", time.Now().UTC().Add(-2*time.Minute).Format(time.RFC3339))
	m.mu.Unlock()
	if b := m.Busy(parent); b.Background != 1 || b.NativeSubagents != 1 || b.Subagents != 2 {
		t.Fatalf("2m idle waiting session: got %+v, want Background=1 NativeSubagents=1 Subagents=2", b)
	}

	// 3. Remove schedule timer and advance idle to 10 minutes (> 5m subagent grace):
	// dangling native subagent self-heals to 0, while live ARK child session stays 1!
	seedCachedItems(m, parent, []*pyjson.Object{
		pyjson.NewObject("id", "bg-dangle", "type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "make build", "run_in_background", true),
			"task", pyjson.NewObject("id", "bg-1", "type", "command", "background", true, "status", "running")),
		pyjson.NewObject("id", "sub-dangle", "type", "tool", "name", "Agent", "status", "ok",
			"input", pyjson.NewObject("description", "Explore", "run_in_background", true),
			"task", pyjson.NewObject("id", "sub-1", "type", "agent", "background", true, "status", "running")),
	})
	m.mu.Lock()
	parent.Meta.Set("last_activity_at", time.Now().UTC().Add(-10*time.Minute).Format(time.RFC3339))
	m.mu.Unlock()
	if b := m.Busy(parent); b.Background != 0 || b.NativeSubagents != 0 || b.Subagents != 1 {
		t.Fatalf("10m idle waiting session: got %+v, want Background=0 NativeSubagents=0 Subagents=1 (live ARK child)", b)
	}
}

func TestBusyDSHInternalSubagentForegroundProcessesNotCounted(t *testing.T) {
	oldInspect := inspectProcTree
	defer func() { inspectProcTree = oldInspect }()
	inspectCalls := 0
	inspectProcTree = func(int) proctreeSnapshot {
		inspectCalls++
		// Foreground preflight processes of internal DSH sub-agents: children of
		// the root DSH process, but not represented in the parent transcript.
		return proctreeSnapshot{Supported: true, Procs: []LiveBgProcess{
			{PID: 7001, PPID: 1216930, Command: "bash -c preflight.py | tee /tmp/out | tail"},
			{PID: 7002, PPID: 7001, Command: "python3 scripts/dev/preflight.py --push --base main"},
			{PID: 7003, PPID: 7001, Command: "tee /tmp/out"},
			{PID: 7004, PPID: 7001, Command: "tail"},
			{PID: 7005, PPID: 7001, Command: "go test ./internal/sessions"},
			{PID: 7006, PPID: 7005, Command: "compile"},
		}}
	}
	at := "2026-12-19T08:00:00Z"
	rows := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-dsh-busy","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"sub1","tool":"subagent","input":{"name":"roadmap-accept","description":"Run preflight","prompt":"preflight"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"sub1","status":"completed","result":"started subagent roadmap-accept"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"list1","tool":"list_agents","input":{}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"list1","status":"completed","result":"lead [running] — root agent\nroadmap-accept [running] — Run preflight"}`),
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_sub_fg", Status: "running", Platform: "dsh", Stdout: rows})
	items := objects(tr.Value("items"))

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID: "s_dsh_sub_fg", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject(
			"id", "s_dsh_sub_fg", "status", "running", "platform", "dsh",
			"stream_input", true, "turn_state", "running",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	m.sessions[s.ID] = s
	m.order = append(m.order, s.ID)
	seedCachedItems(m, s, items)

	b := m.Busy(s)
	if b.Background != 0 || len(b.Processes) != 0 {
		t.Fatalf("DSH subagent foreground processes counted as background: %+v", b)
	}
	if b.Subagents != 1 || b.NativeSubagents != 1 {
		t.Fatalf("DSH running subagent count = %+v, want Subagents=1 NativeSubagents=1", b)
	}
	if inspectCalls != 0 {
		t.Fatalf("DSH Busy called inspectProcTree %d times, want 0 (structured job lifecycle is authoritative)", inspectCalls)
	}
}

func TestBusyDSHBackgroundJobCountedAndSettled(t *testing.T) {
	oldInspect := inspectProcTree
	defer func() { inspectProcTree = oldInspect }()
	inspectProcTree = func(int) proctreeSnapshot {
		t.Fatal("inspectProcTree must not be called for DSH sessions")
		return proctreeSnapshot{}
	}
	lines := fixtureLines(t, dshJobLifecycleFixture)
	idx := func(substr string) int { return fixtureIndex(t, lines, substr) }
	rowsOf := func(indices ...int) []*pyjson.Object {
		rows := make([]*pyjson.Object, 0, len(indices))
		for _, i := range indices {
			rows = append(rows, pyjson.NewObject("t", "2026-12-19T08:00:00Z", "line", lines[i]))
		}
		return rows
	}
	runningRows := rowsOf(0, 1, 2, idx(`"phase":"registered","jobId":"bash-5b1adc4231da44d5"`), idx(`"callId":"call_bg_1","status":"completed"`))
	settledRows := append(append([]*pyjson.Object{}, runningRows...), rowsOf(idx(`"phase":"settled","jobId":"bash-5b1adc4231da44d5"`))...)

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID: "s_dsh_bg_busy", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject(
			"id", "s_dsh_bg_busy", "status", "running", "platform", "dsh",
			"stream_input", true, "turn_state", "running",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	m.sessions[s.ID] = s
	m.order = append(m.order, s.ID)

	seedCachedItems(m, s, objects(BuildTranscript(TranscriptInput{
		SessionID: s.ID, Status: "running", Platform: "dsh", Stdout: runningRows,
	}).Value("items")))
	if b := m.Busy(s); b.Background != 1 || len(b.Processes) != 0 {
		t.Fatalf("DSH running background job: Busy = %+v, want Background=1", b)
	}

	// A genuine background job can outlive the turn while the stream process
	// idles: neither waiting state nor the stale grace may clear it.
	m.mu.Lock()
	s.Meta.Set("turn_state", "waiting").Set("last_activity_at", time.Now().UTC().Add(-10*time.Minute).Format(time.RFC3339))
	m.mu.Unlock()
	if b := m.Busy(s); b.Background != 1 {
		t.Fatalf("DSH waiting idle background job: Busy = %+v, want Background=1", b)
	}

	seedCachedItems(m, s, objects(BuildTranscript(TranscriptInput{
		SessionID: s.ID, Status: "running", Platform: "dsh", Stdout: settledRows,
	}).Value("items")))
	if b := m.Busy(s); b.Background != 0 {
		t.Fatalf("DSH settled background job: Busy = %+v, want Background=0", b)
	}
}
