// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// fakeDSHStream is an in-process fake `dsh headless` binary for dsh_stream tests.
// When invoked with `--patch`, it speaks the NDJSON stream bridge protocol:
//   - emits `session` immediately (unless ARK_FAKE_DSH_STREAM_FAIL_BOOT=1 or
//     ARK_FAKE_DSH_STREAM_MISSING_SESSION=1)
//   - `{"type":"prompt","text":"..."}`:
//     * "slow …" runs a simulated step/tool; mid-turn `{"type":"steer","text":"..."}`
//       is incorporated into the next step of the SAME turn without killing the
//       process; `{"type":"cancel"}` aborts the turn and emits `final` with
//       `reason: {kind:"aborted", reason:{kind:"user"}}` while staying alive.
//     * other prompts emit thinking + text + step_end usage + turn_end + final.
//   - stdin EOF waits for any active turn and exits 0 cleanly.
// When invoked WITHOUT `--patch` (one-shot fallback), it reads stdin to EOF and
// emits one complete NDJSON turn.
func fakeDSHStream() {
	logPath := os.Getenv("ARK_FAKE_DSH_LOG")
	logLine := func(line string) {
		if logPath == "" {
			return
		}
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = fmt.Fprintln(f, line)
			_ = f.Close()
		}
	}
	hasPatch := false
	sessID := "session-dsh-stream-1"
	for i := 1; i < len(os.Args); i++ {
		if os.Args[i] == "--patch" || strings.HasPrefix(os.Args[i], "--patch=") {
			hasPatch = true
		}
		if os.Args[i] == "--session-id" && i+1 < len(os.Args) {
			sessID = os.Args[i+1]
		}
	}
	argsJSON, _ := json.Marshal(os.Args[1:])
	logLine("ARGS " + string(argsJSON))

	if !hasPatch {
		raw, _ := io.ReadAll(os.Stdin)
		prompt := strings.TrimSpace(string(raw))
		logLine("ONESHOT " + prompt)
		cwd, _ := os.Getwd()
		emit := func(v map[string]any) {
			b, _ := json.Marshal(v)
			fmt.Println(string(b))
		}
		emit(map[string]any{"type": "session", "sessionId": sessID, "cwd": cwd})
		emit(map[string]any{"type": "status", "phase": "turn_start", "turn": 1})
		emit(map[string]any{"type": "text", "text": "oneshot: " + prompt})
		emit(map[string]any{"type": "status", "phase": "step_end", "turn": 1, "step": 1,
			"usage": map[string]any{"inputTokens": 40, "outputTokens": 10, "totalTokens": 50}})
		emit(map[string]any{"type": "status", "phase": "turn_end", "turn": 1, "reason": map[string]any{"kind": "completed"}})
		emit(map[string]any{"type": "final", "sessionId": sessID, "reason": map[string]any{"kind": "completed"}, "text": "oneshot: " + prompt})
		return
	}

	if os.Getenv("ARK_FAKE_DSH_STREAM_FAIL_BOOT") == "1" {
		fmt.Fprintln(os.Stderr, "dsh: unknown option '--patch'")
		os.Exit(2)
	}
	if os.Getenv("ARK_FAKE_DSH_STREAM_MISSING_SESSION") == "1" {
		msg := fmt.Sprintf(`session "%s" does not exist; omit --session-id to start a new Session`, sessID)
		b, _ := json.Marshal(map[string]any{"type": "error", "message": msg})
		fmt.Println(string(b))
		fmt.Fprintln(os.Stderr, "dsh: "+msg)
		os.Exit(1)
	}

	var outMu sync.Mutex
	emit := func(v map[string]any) {
		b, _ := json.Marshal(v)
		outMu.Lock()
		fmt.Println(string(b))
		outMu.Unlock()
	}

	cwd, _ := os.Getwd()
	emit(map[string]any{"type": "session", "sessionId": sessID, "cwd": cwd})

	var mu sync.Mutex
	var (
		turnNum   int
		steerCh   chan string
		cancelCh  chan struct{}
		activeWG  sync.WaitGroup
		turnAlive bool
	)

	startTurn := func(text string) {
		mu.Lock()
		turnNum++
		tn := turnNum
		stCh := make(chan string, 8)
		caCh := make(chan struct{}, 1)
		steerCh = stCh
		cancelCh = caCh
		turnAlive = true
		activeWG.Add(1)
		mu.Unlock()

		go func() {
			defer func() {
				mu.Lock()
				turnAlive = false
				mu.Unlock()
				activeWG.Done()
			}()
			emit(map[string]any{"type": "status", "phase": "turn_start", "turn": tn})
			emit(map[string]any{"type": "status", "phase": "step_start", "turn": tn, "step": 1})
			if strings.Contains(text, "slow") {
				callID := fmt.Sprintf("call_%d", tn)
				emit(map[string]any{"type": "tool_call", "callId": callID, "tool": "bash", "input": map[string]any{"cmd": "sleep"}})
				// Wait for steer, cancel, or timeout.
				var steered []string
				cancelled := false
				timer := time.NewTimer(5 * time.Second)
				defer timer.Stop()
				select {
				case st := <-stCh:
					steered = append(steered, st)
					// Drain any additional buffered steers immediately.
					time.Sleep(40 * time.Millisecond)
					for {
						select {
						case more := <-stCh:
							steered = append(steered, more)
						default:
							goto toolDone
						}
					}
				case <-caCh:
					cancelled = true
				case <-timer.C:
				}
			toolDone:
				if cancelled {
					emit(map[string]any{"type": "tool_result", "callId": callID, "status": "error", "result": "aborted"})
					emit(map[string]any{"type": "status", "phase": "step_end", "turn": tn, "step": 1,
						"usage": map[string]any{"inputTokens": 20, "outputTokens": 5, "totalTokens": 25}})
					reason := map[string]any{"kind": "aborted", "reason": map[string]any{"kind": "user"}}
					emit(map[string]any{"type": "status", "phase": "turn_end", "turn": tn, "reason": reason})
					emit(map[string]any{"type": "final", "sessionId": sessID, "reason": reason, "text": ""})
					return
				}
				emit(map[string]any{"type": "tool_result", "callId": callID, "status": "completed", "result": "tool_ok"})
				emit(map[string]any{"type": "status", "phase": "step_end", "turn": tn, "step": 1,
					"usage": map[string]any{"inputTokens": 60, "outputTokens": 15, "totalTokens": 75}})
				reply := "slow_done"
				if len(steered) > 0 {
					emit(map[string]any{"type": "status", "phase": "step_start", "turn": tn, "step": 2})
					reply = "STEER_ACK: " + strings.Join(steered, " | ")
					emit(map[string]any{"type": "text", "text": reply})
					emit(map[string]any{"type": "status", "phase": "step_end", "turn": tn, "step": 2,
						"usage": map[string]any{"inputTokens": 80, "outputTokens": 20, "totalTokens": 100}})
				} else {
					emit(map[string]any{"type": "text", "text": reply})
				}
				reason := map[string]any{"kind": "completed"}
				emit(map[string]any{"type": "status", "phase": "turn_end", "turn": tn, "reason": reason})
				emit(map[string]any{"type": "final", "sessionId": sessID, "reason": reason, "text": reply})
				return
			}
			reply := fmt.Sprintf("reply %d: %s", tn, text)
			emit(map[string]any{"type": "thinking", "text": fmt.Sprintf("thought %d", tn)})
			emit(map[string]any{"type": "text", "text": reply})
			emit(map[string]any{"type": "status", "phase": "step_end", "turn": tn, "step": 1,
				"usage": map[string]any{"inputTokens": 100, "outputTokens": 25, "totalTokens": 125}})
			reason := map[string]any{"kind": "completed"}
			emit(map[string]any{"type": "status", "phase": "turn_end", "turn": tn, "reason": reason})
			emit(map[string]any{"type": "final", "sessionId": sessID, "reason": reason, "text": reply})
		}()
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		logLine("CMD " + line)
		var cmd struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(line), &cmd); err != nil {
			continue
		}
		switch cmd.Type {
		case "prompt":
			startTurn(cmd.Text)
		case "steer":
			mu.Lock()
			alive := turnAlive
			ch := steerCh
			mu.Unlock()
			if alive && ch != nil {
				ch <- cmd.Text
			} else {
				startTurn(cmd.Text)
			}
		case "cancel":
			mu.Lock()
			alive := turnAlive
			ch := cancelCh
			mu.Unlock()
			if alive && ch != nil {
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}
	}
	activeWG.Wait()
}

func dshStreamTestManager(t *testing.T, extraEnv ...string) (*Manager, string) {
	t.Helper()
	t.Setenv("ARK_FAKE_DSH_STREAM", "1")
	logPath := filepath.Join(t.TempDir(), "dsh-stream.log")
	t.Setenv("ARK_FAKE_DSH_LOG", logPath)
	for i := 0; i+1 < len(extraEnv); i += 2 {
		t.Setenv(extraEnv[i], extraEnv[i+1])
	}
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Relay = false
	t.Cleanup(func() { killAll(m) })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "dsh", "label", "DeepSeek Harness", "available", true,
		"command", []any{exe, "headless", "-"},
		"prompt_mode", "stdin", "followup", false,
		"permission_modes", []any{"read_only", "plan", "full_access"},
	)}
	return m, logPath
}

func TestDSHStreamArgvAndMaterialize(t *testing.T) {
	// Patch placed right after `headless` (and after existing launcher flags),
	// ahead of app flags and `-`.
	got := dshStreamArgv([]string{"dsh", "headless", "-"}, "/sess/dsh-stream/dsh_stream_patch.yml", "full_access", nil, "")
	want := "dsh headless --patch /sess/dsh-stream/dsh_stream_patch.yml --json --permission-mode danger-full-access --approval-policy never -"
	if strings.Join(got, " ") != want {
		t.Fatalf("dshStreamArgv:\n got  %q\n want %q", strings.Join(got, " "), want)
	}

	gotUserPatch := dshStreamArgv(
		[]string{"dsh", "--profile", "headless", "--patch", "./custom.yml", "-"},
		"/sess/dsh-stream/dsh_stream_patch.yml", "read_only", nil, "session-abc12345",
	)
	wantUserPatch := "dsh --profile headless --patch ./custom.yml --patch /sess/dsh-stream/dsh_stream_patch.yml --json --permission-mode read-only --session-id session-abc12345 -"
	if strings.Join(gotUserPatch, " ") != wantUserPatch {
		t.Fatalf("dshStreamArgv with existing --patch:\n got  %q\n want %q", strings.Join(gotUserPatch, " "), wantUserPatch)
	}

	// Non-headless commands stay untouched and dshStreamWanted returns false.
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if m.dshStreamWanted([]string{"custom-wrapper", "arg"}) {
		t.Fatal("dshStreamWanted should be false for non-headless commands")
	}
	if !m.dshStreamWanted([]string{"dsh", "headless", "-"}) {
		t.Fatal("dshStreamWanted should be true by default for dsh headless")
	}
	t.Setenv("ARK_DSH_STREAM", "0")
	if m.dshStreamWanted([]string{"dsh", "headless", "-"}) {
		t.Fatal("dshStreamWanted should respect ARK_DSH_STREAM=0")
	}

	// Materialize into session dir with world-readable perms for linuxacct.Wrap.
	sessDir := t.TempDir()
	patchPath, err := materializeDSHStream(sessDir)
	if err != nil {
		t.Fatal(err)
	}
	bridgePath := filepath.Join(filepath.Dir(patchPath), "dsh_stream_bridge.mjs")
	patchBytes, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	bridgeBytes, err := os.ReadFile(bridgePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patchBytes), "headless-runner") || !strings.Contains(string(patchBytes), "ark-dsh-stream") {
		t.Fatalf("unexpected patch content:\n%s", patchBytes)
	}
	if !strings.Contains(string(bridgeBytes), "agent.steer(") || !strings.Contains(string(bridgeBytes), "agent.followup(") ||
		!strings.Contains(string(bridgeBytes), "agent.cancel(") {
		t.Fatalf("bridge missing expected agent methods")
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Dir(patchPath)); err != nil || fi.Mode().Perm()&0o755 != 0o755 {
			t.Fatalf("dsh-stream dir perms = %o, want 0755", fi.Mode().Perm())
		}
		for _, p := range []string{patchPath, bridgePath} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o644 != 0o644 {
				t.Fatalf("%s perms = %o, want 0644", filepath.Base(p), fi.Mode().Perm())
			}
		}
	}
}

func TestDSHStreamMultiTurnPersistence(t *testing.T) {
	m, logPath := dshStreamTestManager(t)
	hooks := rulesHooks(testRulesVersion)

	s, err := m.Start(hooks, pyjson.NewObject(
		"platform", "dsh", "prompt", "hello turn 1", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})

	pub := m.Public(s, true)
	caps := pub.Value("capabilities").(*pyjson.Object)
	if !pyjson.Truthy(caps.Value("stream_input")) || !pyjson.Truthy(caps.Value("followup")) || !pyjson.Truthy(caps.Value("live_steer")) {
		t.Fatalf("unexpected capabilities: %s", pyjson.Dumps(caps))
	}
	if !pyjson.Truthy(metaOf(m, s, "dsh_stream")) {
		t.Fatal("expected meta.dsh_stream = true")
	}
	if native := strOr(metaOf(m, s, "native_session_id")); native != "session-dsh-stream-1" {
		t.Fatalf("native_session_id = %q, want session-dsh-stream-1", native)
	}
	pid1 := intOr(metaOf(m, s, "pid"), 0)
	if pid1 <= 0 {
		t.Fatalf("invalid pid1: %d", pid1)
	}

	// Turn 2 via ContinueSession goes to the SAME live process (no respawn!).
	if _, err := m.ContinueSession(hooks, s.ID, "hello turn 2", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 2 waiting", func() bool {
		tr, err := m.Transcript(s.ID)
		if err != nil {
			return false
		}
		if m.streamTurnState(s) != "waiting" {
			return false
		}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("role") == "assistant" && strings.Contains(strOr(it.Value("text")), "reply 2:") {
				return true
			}
		}
		return false
	})

	pid2 := intOr(metaOf(m, s, "pid"), 0)
	if pid2 != pid1 {
		t.Fatalf("process respawned between turns: pid1=%d pid2=%d", pid1, pid2)
	}
	rawLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawLog), "--patch") || !strings.Contains(string(rawLog), "dsh_stream_patch.yml") {
		t.Fatalf("missing --patch in argv log:\n%s", rawLog)
	}
	if !strings.Contains(string(rawLog), "ARK RULES REMINDER") {
		t.Fatalf("expected rules reminder on turn 2:\n%s", rawLog)
	}
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	usage := tr.Value("usage").(*pyjson.Object)
	if usage.Value("source") != "reported" || usage.Value("total_tokens") != int64(250) {
		t.Fatalf("usage across 2 turns = %s, want total_tokens=250", pyjson.Dumps(usage))
	}
}

func TestDSHStreamMidTurnSteerAndSendSteerNow(t *testing.T) {
	m, logPath := dshStreamTestManager(t)

	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "dsh", "prompt", "slow task 1", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	// Wait until bridge is ready and Turn 1 tool call is running.
	waitFor(t, "turn 1 running tool", func() bool {
		tr, err := m.Transcript(s.ID)
		if err != nil {
			return false
		}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "tool" {
				return true
			}
		}
		return false
	})
	pid1 := intOr(metaOf(m, s, "pid"), 0)

	// 1. Mid-turn Steer() injects {"type":"steer"} WITHOUT killing the process!
	res, err := m.Steer(nil, s.ID, "pivot to plan B", nil)
	if err != nil {
		t.Fatal(err)
	}
	steerObj := res.Value("steer").(*pyjson.Object)
	if steerObj.Value("status") != "delivered" || steerObj.Value("channel") != "steer" {
		t.Fatalf("mid-turn Steer = %s, want delivered/steer", pyjson.Dumps(steerObj))
	}
	waitFor(t, "turn 1 steered completion", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	if pid := intOr(metaOf(m, s, "pid"), 0); pid != pid1 {
		t.Fatalf("mid-turn Steer killed/respawned process: pid=%d want %d", pid, pid1)
	}
	tr1, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundAck1 := false
	for _, it := range objects(tr1.Value("items")) {
		if it.Value("role") == "assistant" && strings.Contains(strOr(it.Value("text")), "STEER_ACK: pivot to plan B") {
			foundAck1 = true
		}
	}
	if !foundAck1 {
		t.Fatalf("turn 1 transcript missing STEER_ACK: %s", pyjson.Dumps(tr1.Value("items")))
	}

	// 2. Start slow Turn 2, insert a queued steer item, and deliver it via SendSteerNow()!
	if _, err := m.ContinueSession(nil, s.ID, "slow task 2", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 2 running tool", func() bool {
		tr, err := m.Transcript(s.ID)
		if err != nil {
			return false
		}
		tools := 0
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "tool" {
				tools++
			}
		}
		return tools >= 2 && m.streamTurnState(s) == "running"
	})
	m.mu.Lock()
	queuedItem := codexQueueLocked(s, "urgent send-now fix", "")
	steerID := strOr(queuedItem.Value("id"))
	m.saveLocked(s)
	m.mu.Unlock()

	nowRes, err := m.SendSteerNow(nil, s.ID, steerID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if nowRes.Value("mode") != "steer" {
		t.Fatalf("SendSteerNow mode = %v, want steer", nowRes.Value("mode"))
	}
	waitFor(t, "turn 2 steered completion", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	if pid := intOr(metaOf(m, s, "pid"), 0); pid != pid1 {
		t.Fatalf("SendSteerNow killed/respawned process: pid=%d want %d", pid, pid1)
	}
	rawLog, _ := os.ReadFile(logPath)
	if !strings.Contains(string(rawLog), `"type": "steer"`) || !strings.Contains(string(rawLog), "urgent send-now fix") {
		t.Fatalf("expected steer frames in log:\n%s", rawLog)
	}
}

func TestDSHStreamStopCancelKeepsProcessAliveAndCloseOnWaiting(t *testing.T) {
	m, logPath := dshStreamTestManager(t)

	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "dsh", "prompt", "slow cancellable task", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 running tool", func() bool {
		tr, err := m.Transcript(s.ID)
		if err != nil {
			return false
		}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "tool" {
				return true
			}
		}
		return false
	})
	pid1 := intOr(metaOf(m, s, "pid"), 0)

	// Stop during running turn sends {"type":"cancel"} and keeps process alive in waiting!
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled turn waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	if pid := intOr(metaOf(m, s, "pid"), 0); pid != pid1 {
		t.Fatalf("cancel killed process: pid=%d want %d", pid, pid1)
	}
	if te := metaOf(m, s, "turn_end"); te != nil {
		t.Fatalf("expected turn_end cleared after user cancel, got %v", te)
	}

	// Process can still take Turn 2 on the same PID!
	if _, err := m.ContinueSession(nil, s.ID, "after cancel", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 2 after cancel waiting", func() bool {
		tr, err := m.Transcript(s.ID)
		if err != nil || m.streamTurnState(s) != "waiting" {
			return false
		}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("role") == "assistant" && strings.Contains(strOr(it.Value("text")), "after cancel") {
				return true
			}
		}
		return false
	})
	if pid := intOr(metaOf(m, s, "pid"), 0); pid != pid1 {
		t.Fatalf("turn 2 after cancel respawned: pid=%d want %d", pid, pid1)
	}

	// Stop while ALREADY waiting closes stdin and stops the process cleanly.
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "process stopped on waiting stop", func() bool { return !m.IsActive(s) })
	if st := strOr(metaOf(m, s, "status")); st != "stopped" {
		t.Fatalf("status after waiting stop = %q, want stopped", st)
	}
	rawLog, _ := os.ReadFile(logPath)
	if !strings.Contains(string(rawLog), `"type": "cancel"`) {
		t.Fatalf("expected cancel frame in log:\n%s", rawLog)
	}
}

func TestDSHStreamIdleCloseAndResumeViaSessionID(t *testing.T) {
	m, logPath := dshStreamTestManager(t)

	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "dsh", "prompt", "initial question", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn 1 waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	pid1 := intOr(metaOf(m, s, "pid"), 0)

	// Simulate idle timeout closing the waiting process.
	m.closeIdle(s, "Closed after idle timeout; the next message resumes it.")
	waitFor(t, "idle process closed", func() bool { return !m.IsActive(s) })
	if st := strOr(metaOf(m, s, "status")); st != "stopped" {
		t.Fatalf("status after idle close = %q, want stopped", st)
	}

	// Next message spawns a new DSH stream process with --session-id.
	if _, err := m.ContinueSession(nil, s.ID, "resumed question", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed turn waiting", func() bool {
		tr, err := m.Transcript(s.ID)
		if err != nil || m.streamTurnState(s) != "waiting" {
			return false
		}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("role") == "assistant" && strings.Contains(strOr(it.Value("text")), "resumed question") {
				return true
			}
		}
		return false
	})
	pid2 := intOr(metaOf(m, s, "pid"), 0)
	if pid2 == 0 || pid2 == pid1 {
		t.Fatalf("expected new process on resume: pid1=%d pid2=%d", pid1, pid2)
	}
	rawLog, _ := os.ReadFile(logPath)
	if !strings.Contains(string(rawLog), `"--session-id","session-dsh-stream-1"`) {
		t.Fatalf("resumed launch missing --session-id:\n%s", rawLog)
	}
}

func TestDSHStreamAutomaticFallbackToOneShot(t *testing.T) {
	m, logPath := dshStreamTestManager(t, "ARK_FAKE_DSH_STREAM_FAIL_BOOT", "1")

	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "dsh", "prompt", "hello fallback", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "fallback one-shot completed", func() bool {
		return !m.IsActive(s) && m.dshStreamOff.Load() && strOr(metaOf(m, s, "status")) == "stopped"
	})
	if pyjson.Truthy(metaOf(m, s, "dsh_stream")) || pyjson.Truthy(metaOf(m, s, "stream_input")) {
		t.Fatalf("expected stream flags cleared after fallback: meta=%s", pyjson.Dumps(s.Meta))
	}
	if f := finishByID(m, s.ID); f.Outcome != "done" {
		t.Fatalf("fallback finish = %+v, want done", f)
	}
	rawLog, _ := os.ReadFile(logPath)
	if !strings.Contains(string(rawLog), "ONESHOT ") || !strings.Contains(string(rawLog), "hello fallback") {
		t.Fatalf("expected one-shot fallback execution in log:\n%s", rawLog)
	}
}

func TestDSHStreamMissingSessionDoesNotDisableStream(t *testing.T) {
	m, _ := dshStreamTestManager(t, "ARK_FAKE_DSH_STREAM_MISSING_SESSION", "1")

	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "dsh", "prompt", "hello", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "missing session errored", func() bool { return !m.IsActive(s) })
	if m.dshStreamOff.Load() {
		t.Fatal("missing session resume error should NOT disable DSH stream mode")
	}
	if st := strOr(metaOf(m, s, "status")); st != "errored" {
		t.Fatalf("status = %q, want errored", st)
	}
	if f := finishByID(m, s.ID); f.Outcome != "error" || !strings.Contains(f.Reason, "does not exist") {
		t.Fatalf("finish = %+v, want missing-session error", f)
	}
}
