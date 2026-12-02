package sessions

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// fakeAgyACP is an in-process fake `agy acp --stdio` server for tests.
// It speaks JSON-RPC 2.0 matching agy 1.5.21's empirically verified ACP protocol:
//   - initialize -> capabilities
//   - session/new / session/resume -> sessionId + availableModels
//   - session/set_model / session/set_mode -> {}
//   - session/prompt:
//     * "slow …" runs a simulated 4s tool call; if a second session/prompt
//       arrives while it runs, the first prompt resolves immediately (~5ms)
//       with stopReason="end_turn" WITHOUT killing the tool, the tool completes,
//       and the second prompt replies with "STEER_ACK: <text>".
//     * "perm" sends `session/request_permission` and records the client's answer.
//     * "subagent" emits an `invoke_subagent` tool_call + completed tool_call_update
//       with conversationId + logAbsoluteUri.
//   - session/cancel cancels an active slow prompt with stopReason="cancelled"
//     while keeping the ACP server alive.
//   - ARK_FAKE_AGY_ACP_FAIL_INIT=1 makes initialize return an error and exit
//     (testing automatic fallback to `agy -p`).
func fakeAgyACP() {
	if os.Getenv("ARK_FAKE_AGY_ACP_FAIL_INIT") == "1" {
		if path := os.Getenv("ARK_FAKE_AGY_ACP_FALLBACK_FLAG"); path != "" {
			// Only fail when invoked as `acp`, succeed when retried as `-p`.
			if len(os.Args) > 1 && os.Args[1] == "acp" {
				fmt.Fprintln(os.Stderr, "error: acp not supported")
				os.Exit(2)
			}
			fakeAgy()
			return
		}
		fmt.Fprintln(os.Stderr, "error: acp not supported")
		os.Exit(2)
	}
	if len(os.Args) > 1 && os.Args[1] != "acp" {
		fakeAgy()
		return
	}
	var outMu sync.Mutex
	send := func(v map[string]any) {
		outMu.Lock()
		defer outMu.Unlock()
		v["jsonrpc"] = "2.0"
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	var stateMu sync.Mutex
	var (
		sid            = "ac123456-7890-4abc-8def-000000000001"
		activePromptID any
		activeCancelCh chan string // "steer" | "cancel"
		permCh         = map[string]chan string{}
		setModels      []string
		setModes       []string
	)
	recordState := func() {
		if path := os.Getenv("ARK_FAKE_ACP_LOG"); path != "" {
			stateMu.Lock()
			b, _ := json.Marshal(map[string]any{"args": os.Args[1:], "models": setModels, "modes": setModes})
			stateMu.Unlock()
			_ = os.WriteFile(path+".tmp", b, 0o644)
			_ = os.Rename(path+".tmp", path)
		}
	}
	recordState()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		method, _ := msg["method"].(string)
		id, hasID := msg["id"]
		if method == "" && hasID {
			// Client response to a server request (e.g., session/request_permission).
			key := fmt.Sprint(id)
			opt := ""
			if res, ok := msg["result"].(map[string]any); ok {
				if out, ok := res["outcome"].(map[string]any); ok {
					opt, _ = out["optionId"].(string)
				}
			}
			stateMu.Lock()
			ch := permCh[key]
			delete(permCh, key)
			stateMu.Unlock()
			if ch != nil {
				ch <- opt
			}
			continue
		}
		params, _ := msg["params"].(map[string]any)
		switch method {
		case "initialize":
			send(map[string]any{"id": id, "result": map[string]any{
				"protocolVersion": 1,
				"agentInfo":       map[string]any{"name": "Fake Antigravity ACP", "version": "1.5.21"},
			}})
		case "session/new", "session/resume":
			if method == "session/resume" {
				if reqID, _ := params["sessionId"].(string); reqID != "" {
					sid = reqID
				}
			}
			send(map[string]any{"id": id, "result": map[string]any{
				"sessionId": sid,
				"models": map[string]any{
					"availableModels": []any{
						map[string]any{"modelId": "gemini-4-carbon-low", "name": "Gemini 4 Carbon (Low)"},
						map[string]any{"modelId": "gemini-4-carbon-high", "name": "Gemini 4 Carbon (High)"},
					},
				},
			}})
		case "session/set_model":
			stateMu.Lock()
			if m, _ := params["modelId"].(string); m != "" {
				setModels = append(setModels, m)
			}
			stateMu.Unlock()
			recordState()
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/set_mode":
			stateMu.Lock()
			if m, _ := params["modeId"].(string); m != "" {
				setModes = append(setModes, m)
			}
			stateMu.Unlock()
			recordState()
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/set_config_option":
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/cancel":
			stateMu.Lock()
			ch := activeCancelCh
			stateMu.Unlock()
			if ch != nil {
				select {
				case ch <- "cancel":
				default:
				}
			}
		case "session/prompt":
			text := ""
			if blocks, ok := params["prompt"].([]any); ok {
				for _, b := range blocks {
					if m, ok := b.(map[string]any); ok && m["type"] == "text" {
						if t, _ := m["text"].(string); t != "" {
							text += t
						}
					}
				}
			}
			stateMu.Lock()
			prevCh := activeCancelCh
			prevID := activePromptID
			ch := make(chan string, 1)
			activePromptID = id
			activeCancelCh = ch
			stateMu.Unlock()

			// If a previous prompt is running, resolve it immediately (~5ms)
			// with end_turn while letting its in-flight tool complete!
			steered := false
			if prevCh != nil && prevID != nil {
				steered = true
				select {
				case prevCh <- "steer":
				default:
				}
			}
			go func(promptID any, promptText string, cancelCh chan string, isSteer bool) {
				if isSteer {
					// Wait briefly for the in-flight tool to finish, then answer.
					time.Sleep(120 * time.Millisecond)
					send(map[string]any{"method": "session/update", "params": map[string]any{
						"sessionId": sid,
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": "STEER_ACK: " + promptText},
						},
					}})
					send(map[string]any{"id": promptID, "result": map[string]any{
						"stopReason": "end_turn",
						"usage":      map[string]any{"inputTokens": 30, "outputTokens": 10, "totalTokens": 40},
					}})
					stateMu.Lock()
					if activePromptID == promptID {
						activePromptID, activeCancelCh = nil, nil
					}
					stateMu.Unlock()
					return
				}
				if strings.Contains(promptText, "slow") {
					callID := "call_slow_" + fmt.Sprint(promptID)
					send(map[string]any{"method": "session/update", "params": map[string]any{
						"sessionId": sid,
						"update": map[string]any{
							"sessionUpdate": "tool_call",
							"toolCallId":    callID,
							"name":          "run_command",
							"args":          map[string]any{"CommandLine": "sleep 5"},
							"status":        "in_progress",
							"kind":          "execute",
						},
					}})
					select {
					case reason := <-cancelCh:
						if reason == "steer" {
							// Mimic agy 1.5.21: resolve previous prompt in ~5ms, tool STILL finishes!
							send(map[string]any{"id": promptID, "result": map[string]any{
								"stopReason": "end_turn",
								"usage":      map[string]any{"inputTokens": 20, "outputTokens": 5, "totalTokens": 25},
							}})
							time.Sleep(40 * time.Millisecond)
							send(map[string]any{"method": "session/update", "params": map[string]any{
								"sessionId": sid,
								"update": map[string]any{
									"sessionUpdate": "tool_call_update",
									"toolCallId":    callID,
									"name":          "run_command",
									"status":        "completed",
									"rawOutput":     map[string]any{"output": "SLOW_DONE\n", "exit_code": 0},
								},
							}})
							return
						}
						// session/cancel: fail tool and return cancelled
						send(map[string]any{"method": "session/update", "params": map[string]any{
							"sessionId": sid,
							"update": map[string]any{
								"sessionUpdate": "tool_call_update",
								"toolCallId":    callID,
								"name":          "run_command",
								"status":        "failed",
								"rawOutput":     map[string]any{"output": "canceled", "exit_code": -1},
							},
						}})
						send(map[string]any{"id": promptID, "result": map[string]any{"stopReason": "cancelled"}})
						stateMu.Lock()
						if activePromptID == promptID {
							activePromptID, activeCancelCh = nil, nil
						}
						stateMu.Unlock()
						return
					case <-time.After(4 * time.Second):
						send(map[string]any{"method": "session/update", "params": map[string]any{
							"sessionId": sid,
							"update": map[string]any{
								"sessionUpdate": "tool_call_update",
								"toolCallId":    callID,
								"name":          "run_command",
								"status":        "completed",
								"rawOutput":     map[string]any{"output": "SLOW_DONE\n", "exit_code": 0},
							},
						}})
					}
				}
				if strings.Contains(promptText, "perm") {
					reqID := 901
					pCh := make(chan string, 1)
					stateMu.Lock()
					permCh[fmt.Sprint(reqID)] = pCh
					stateMu.Unlock()
					send(map[string]any{"id": reqID, "method": "session/request_permission", "params": map[string]any{
						"sessionId": sid,
						"toolCall": map[string]any{
							"toolCallId": "call_perm_1",
							"title":      "rm -rf /tmp/x",
							"kind":       "execute",
							"rawInput":   map[string]any{"CommandLine": "rm -rf /tmp/x"},
						},
						"options": []any{
							map[string]any{"optionId": "allow_once", "name": "Allow", "kind": "allow_once"},
							map[string]any{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
						},
					}})
					decision := <-pCh
					send(map[string]any{"method": "session/update", "params": map[string]any{
						"sessionId": sid,
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": "PERM_DECISION=" + decision},
						},
					}})
				}
				if strings.Contains(promptText, "subagent") {
					logPath := os.Getenv("ARK_FAKE_ACP_SUBAGENT_LOG")
					raw := map[string]any{
						"conversationId": "sub-acp-0001",
						"logAbsoluteUri": "file://" + logPath,
					}
					rawBytes, _ := json.Marshal(raw)
					send(map[string]any{"method": "session/update", "params": map[string]any{
						"sessionId": sid,
						"update": map[string]any{
							"sessionUpdate": "tool_call",
							"toolCallId":    "call_sa_1",
							"name":          "invoke_subagent",
							"args":          map[string]any{"TypeName": "research", "Role": "ACP Subagent", "Prompt": "check repo"},
							"status":        "in_progress",
						},
					}})
					send(map[string]any{"method": "session/update", "params": map[string]any{
						"sessionId": sid,
						"update": map[string]any{
							"sessionUpdate": "tool_call_update",
							"toolCallId":    "call_sa_1",
							"name":          "invoke_subagent",
							"status":        "completed",
							"rawOutput":     raw,
							"content":       []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": string(rawBytes)}}},
						},
					}})
				}
				send(map[string]any{"method": "session/update", "params": map[string]any{
					"sessionId": sid,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]any{"type": "text", "text": "acp echo: " + promptText},
					},
				}})
				send(map[string]any{"id": promptID, "result": map[string]any{
					"stopReason": "end_turn",
					"usage":      map[string]any{"inputTokens": 15, "outputTokens": 5, "totalTokens": 20},
				}})
				stateMu.Lock()
				if activePromptID == promptID {
					activePromptID, activeCancelCh = nil, nil
				}
				stateMu.Unlock()
			}(id, text, ch, steered)
		}
	}
}

func agyACPManager(t *testing.T) (*Manager, string) {
	t.Helper()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", PlatformAntigravity, "label", "Antigravity CLI", "available", true,
		"command", []any{exe, "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false,
		"efforts", []any{"low", "medium", "high", "xhigh", "max"},
		"permission_modes", []any{"read_only", "plan", "full_access"})}
	logPath := filepath.Join(t.TempDir(), "acp.json")
	t.Setenv("ARK_FAKE_AGY_ACP", "1")
	t.Setenv("ARK_FAKE_ACP_LOG", logPath)
	t.Setenv("ARK_ANTIGRAVITY_ACP", "")
	oldVer := AntigravityVersion
	AntigravityVersion = func(string) [3]int { return [3]int{1, 5, 21} }
	oldTok := antigravityServerFileToken
	antigravityServerFileToken = func() bool { return false }
	t.Cleanup(func() { AntigravityVersion = oldVer; antigravityServerFileToken = oldTok; killAll(m) })
	return m, logPath
}

func TestAntigravityACPWantedAndArgv(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldVer := AntigravityVersion
	AntigravityVersion = func(string) [3]int { return [3]int{1, 5, 21} }
	t.Cleanup(func() { AntigravityVersion = oldVer })

	base := []string{"agy", "-p", "hi"}
	if !m.antigravityACPWanted(base, agyAccount{}) {
		t.Fatal("expected ACP wanted for agy 1.5.21")
	}
	if !m.antigravityACPWanted(base, agyAccount{geminiDir: "/acc/sub"}) {
		t.Fatal("expected ACP wanted for subscription account")
	}
	if m.antigravityACPWanted(base, agyAccount{settings: map[string]any{"modelProvider": modelaccounts.AntigravityModelProvider}}) {
		t.Fatal("API-key account with --settings must stay on agy -p")
	}
	if m.antigravityACPWanted([]string{"agy", "--mode", "auto", "-p", "hi"}, agyAccount{}) {
		t.Fatal("custom --mode must stay on agy -p")
	}
	t.Setenv("ARK_ANTIGRAVITY_ACP", "0")
	if m.antigravityACPWanted(base, agyAccount{}) {
		t.Fatal("ARK_ANTIGRAVITY_ACP=0 must disable ACP")
	}
	t.Setenv("ARK_ANTIGRAVITY_ACP", "")
	AntigravityVersion = func(string) [3]int { return [3]int{1, 4, 0} }
	if m.antigravityACPWanted(base, agyAccount{}) {
		t.Fatal("old agy version must stay on agy -p")
	}

	got := strings.Join(antigravityACPArgv(base, "full_access", agyAccount{geminiDir: "/acc/sub"}), " ")
	want := "agy acp --stdio --gemini_dir=/acc/sub --dangerously-skip-permissions"
	if got != want {
		t.Fatalf("acp argv = %q, want %q", got, want)
	}
	gotRO := strings.Join(antigravityACPArgv(base, "read_only", agyAccount{}), " ")
	if gotRO != "agy acp --stdio" {
		t.Fatalf("read-only acp argv = %q", gotRO)
	}
}

func TestAntigravityACPLiveSteerAndCancel(t *testing.T) {
	m, logPath := agyACPManager(t)
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", PlatformAntigravity,
		"prompt", "run slow task",
		"model", "gemini-4-carbon",
		"effort", "low",
		"access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	// Wait until ACP session is ready and the slow tool is running.
	waitFor(t, "acp ready & running", func() bool {
		if strOr(metaOf(m, s, "native_session_id")) == "" {
			return false
		}
		tr, err := m.Transcript(s.ID)
		if err != nil {
			return false
		}
		return len(byType(objects(tr.Value("items")), "tool")) > 0
	})
	pub := m.Public(s, false)
	caps := pub.Value("capabilities").(*pyjson.Object)
	if !pyjson.Truthy(caps.Value("live_steer")) {
		t.Fatalf("expected capabilities.live_steer=true, got %v", caps)
	}
	// Send mid-turn steer while the slow tool is running!
	res, err := m.Steer(nil, s.ID, "change plan now", nil)
	if err != nil {
		t.Fatalf("Steer: %v", err)
	}
	steerItem := res.Value("steer").(*pyjson.Object)
	if strOr(steerItem.Value("status")) != "delivered" || strOr(steerItem.Value("channel")) != "steer" {
		t.Fatalf("expected delivered via steer, got %v", steerItem)
	}
	// Wait for the steered turn to finish cleanly (turn_state == waiting).
	waitFor(t, "steered turn finishes", func() bool {
		return m.streamTurnState(s) == "waiting"
	})
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	items := objects(tr.Value("items"))
	foundToolDone, foundSteerAck := false, false
	for _, it := range items {
		if it.Value("type") == "tool" && it.Value("name") == "run_command" && it.Value("status") == "ok" &&
			strings.Contains(strOr(it.Value("output")), "SLOW_DONE") {
			foundToolDone = true
		}
		if it.Value("type") == "message" && it.Value("role") == "assistant" &&
			strings.Contains(strOr(it.Value("text")), "STEER_ACK: change plan now") {
			foundSteerAck = true
		}
	}
	if !foundToolDone {
		t.Fatalf("running tool was killed instead of completing non-destructively: %v", items)
	}
	if !foundSteerAck {
		t.Fatalf("missing STEER_ACK assistant response: %v", items)
	}
	// Verify model+effort resolved to gemini-4-carbon-low via session/set_model.
	rawLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawLog), "gemini-4-carbon-low") {
		t.Fatalf("expected session/set_model gemini-4-carbon-low, log=%s", rawLog)
	}

	// Now start a second slow turn and cancel it via RequestStop -> session/cancel.
	if _, err := m.ContinueSession(nil, s.ID, "another slow command", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second slow tool running", func() bool {
		tr, _ := m.Transcript(s.ID)
		return len(byType(objects(tr.Value("items")), "tool")) >= 2 && m.streamTurnState(s) == "running"
	})
	if _, err := m.RequestStop(s.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancel returns to waiting without killing process", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting"
	})
	// Follow-up turn still runs on the exact same ACP process!
	if _, err := m.ContinueSession(nil, s.ID, "after cancel", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn after cancel completes", func() bool {
		if m.streamTurnState(s) != "waiting" {
			return false
		}
		tr, _ := m.Transcript(s.ID)
		for _, it := range objects(tr.Value("items")) {
			if strings.Contains(strOr(it.Value("text")), "acp echo: after cancel") {
				return true
			}
		}
		return false
	})
}

func TestAntigravityACPPermissionAndSubagent(t *testing.T) {
	m, _ := agyACPManager(t)
	subLog := filepath.Join(t.TempDir(), "transcript.jsonl")
	_ = os.WriteFile(subLog, []byte(`{"step_index":1,"type":"PLANNER_RESPONSE","content":"subagent acp finding"}`+"\n"), 0o644)
	t.Setenv("ARK_FAKE_ACP_SUBAGENT_LOG", subLog)

	// read_only mode: permission request must be auto-denied with reject_once.
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", PlatformAntigravity,
		"prompt", "test perm and subagent",
		"access_mode", "read_only",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn finishes", func() bool {
		return m.streamTurnState(s) == "waiting"
	})
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundPermReject := false
	subItemID := ""
	for _, it := range objects(tr.Value("items")) {
		if strings.Contains(strOr(it.Value("text")), "PERM_DECISION=reject_once") {
			foundPermReject = true
		}
		if it.Value("type") == "tool" && it.Value("name") == "invoke_subagent" {
			subItemID = strOr(it.Value("id"))
		}
	}
	if !foundPermReject {
		t.Fatalf("expected read_only to auto-reject permission, items=%v", tr.Value("items"))
	}
	if subItemID == "" {
		t.Fatalf("expected invoke_subagent tool item from ACP, items=%v", tr.Value("items"))
	}
	child, err := m.AgentTranscript(s.ID, subItemID, TranscriptOptions{})
	if err != nil {
		t.Fatalf("AgentTranscript for ACP subagent: %v", err)
	}
	foundChildText := false
	for _, it := range objects(child.Value("items")) {
		if strings.Contains(strOr(it.Value("text")), "subagent acp finding") {
			foundChildText = true
		}
	}
	if !foundChildText {
		t.Fatalf("missing child transcript text: %v", child.Value("items"))
	}
}

func TestAntigravityACPFallbackToPrint(t *testing.T) {
	m, _ := agyACPManager(t)
	report := filepath.Join(t.TempDir(), "report.json")
	t.Setenv("ARK_FAKE_ARGS_FILE", report)
	t.Setenv("ARK_FAKE_AGY_ACP_FAIL_INIT", "1")
	t.Setenv("ARK_FAKE_AGY_ACP_FALLBACK_FLAG", "1")

	s, err := m.Start(nil, pyjson.NewObject(
		"platform", PlatformAntigravity,
		"prompt", "hello fallback",
		"access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "fallback print turn finishes", func() bool {
		return !m.IsActive(s) && m.antigravityACPOff.Load()
	})
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range objects(tr.Value("items")) {
		if strings.Contains(strOr(it.Value("text")), "agy echo: hello fallback") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected fallback to agy -p, items=%v", tr.Value("items"))
	}
}

func TestAntigravityPrintInitPersistsNativeID(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:   "s_agy_init",
		Meta: pyjson.NewObject("id", "s_agy_init", "platform", PlatformAntigravity),
	}
	s.Folder = t.TempDir()
	// Simulate receiving init before an abrupt SIGINT (no result event).
	m.observeAntigravity(s, "stdout", `{"event":"init","conversation_id":"7241d0bd-52d8-427c-947d-6404e78e4be1","init":{}}`)
	if got := strOr(s.Meta.Value("native_session_id")); got != "7241d0bd-52d8-427c-947d-6404e78e4be1" {
		t.Fatalf("native_session_id not persisted on init: %q", got)
	}
}
