package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

const (
	testAgyParent = "11111111-2222-4333-8444-555555555555"
	testAgyChild1 = "aaaa1111-bbbb-4ccc-8ddd-eeeeeeee0001"
	testAgyChild2 = "aaaa1111-bbbb-4ccc-8ddd-eeeeeeee0002"
)

func agyLogLine(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func agyRow(at string, v map[string]any) *pyjson.Object {
	return pyjson.NewObject("t", at, "line", agyLogLine(v))
}

func writeAgyTranscript(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAntigravityFileURIPathAndFallback(t *testing.T) {
	if got := agyFileURIPath("file:///home/user/.gemini/antigravity-cli/brain/abc/transcript.jsonl"); got != "/home/user/.gemini/antigravity-cli/brain/abc/transcript.jsonl" {
		t.Fatalf("plain file URI: %q", got)
	}
	if got := agyFileURIPath("file://localhost/tmp/my%20dir/transcript.jsonl"); got != "/tmp/my dir/transcript.jsonl" {
		t.Fatalf("encoded localhost URI: %q", got)
	}
	for _, bad := range []string{"", "https://example.com/a", "file://evil.example/etc/passwd", "relative/path", "file:///tmp/a%00b"} {
		if got := agyFileURIPath(bad); got != "" {
			t.Errorf("expected rejection for %q, got %q", bad, got)
		}
	}
	gemDir := t.TempDir()
	want := filepath.Join(gemDir, "antigravity-cli", "brain", testAgyChild1, ".system_generated", "logs", "transcript.jsonl")
	if got := agyFallbackTranscriptPath(gemDir, testAgyChild1); got != want {
		t.Fatalf("fallback path: %q want %q", got, want)
	}
	if got := agyFallbackTranscriptPath(gemDir, "../escape-123456"); got != "" {
		t.Fatalf("traversal must be rejected, got %q", got)
	}
}

func TestAntigravityInvokeSubagentTranscript(t *testing.T) {
	at1 := "2026-12-02T01:00:00Z"
	at2 := "2026-12-02T01:00:01Z"
	at3 := "2026-12-02T01:00:02Z"
	logURI := "file:///home/user/.gemini/antigravity-cli/brain/" + testAgyChild1 + "/.system_generated/logs/transcript.jsonl"

	rows := []*pyjson.Object{
		agyRow(at1, map[string]any{"event": "init", "conversation_id": testAgyParent, "init": map[string]any{}}),
		// ACTIVE launch (no conversation_id / log_uri yet)
		agyRow(at1, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 71, "state": "ACTIVE",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{
					"subagents": []any{map[string]any{
						"type_name":      "apk-engineer",
						"role":           "GPU & Resource Graph Engineer",
						"initial_prompt": "Inspect the render graph and run tests.",
					}},
				},
			},
		}),
		// DONE returned immediately after async launch: subagent is STILL running!
		agyRow(at2, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 71, "state": "DONE",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{
					"subagents": []any{map[string]any{
						"type_name":       "apk-engineer",
						"role":            "GPU & Resource Graph Engineer",
						"initial_prompt":  "Inspect the render graph and run tests.",
						"conversation_id": testAgyChild1,
						"log_uri":         logURI,
						"workspace_uris":  []string{"file:///work"},
					}},
				},
			},
		}),
		// Failed subagent launch (ERROR)
		agyRow(at3, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 72, "state": "ERROR",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{
					"subagents": []any{map[string]any{
						"type_name": "qa-bot",
					}},
				},
			},
		}),
		// Foreground run_command (should NOT appear in activityItems)
		agyRow(at3, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 73, "state": "DONE",
				"step_type": "tool", "tool_name": "run_command",
				"tool_info": map[string]any{
					"name":       "run_command",
					"parameters": map[string]any{"CommandLine": "ls", "toolSummary": "List files"},
					"output":     "a.txt\n",
				},
			},
		}),
		// Daemon run_command (should appear in activityItems with slim fields)
		agyRow(at3, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 74, "state": "DONE",
				"step_type": "tool", "tool_name": "run_command",
				"tool_info": map[string]any{
					"name":       "run_command",
					"parameters": map[string]any{"CommandLine": "npm run dev", "toolSummary": "Dev server", "IsDaemon": true},
					"output":     "started\n",
				},
			},
		}),
	}

	got := BuildTranscript(TranscriptInput{SessionID: "s_agy", Status: "running", Platform: PlatformAntigravity, Stdout: rows})
	items := objects(got.Value("items"))
	tools := byType(items, "tool")
	if len(tools) != 4 {
		t.Fatalf("want 4 tools, got %d", len(tools))
	}

	// First subagent: DONE launch keeps task running
	sub1 := tools[0]
	if sub1.Value("id") != "agy-"+testAgyParent+"-71" || sub1.Value("status") != "ok" {
		t.Fatalf("sub1 tool: %v", pyjson.Str(sub1))
	}
	in1 := objOr(sub1.Value("input"))
	if strOr(in1.Value("description")) != "GPU & Resource Graph Engineer" ||
		strOr(in1.Value("subagent_type")) != "apk-engineer" ||
		strOr(in1.Value("prompt")) != "Inspect the render graph and run tests." ||
		strOr(in1.Value("conversation_id")) != testAgyChild1 ||
		strOr(in1.Value("log_uri")) != logURI {
		t.Fatalf("sub1 input: %v", pyjson.Str(in1))
	}
	task1, _ := sub1.Value("task").(*pyjson.Object)
	if task1 == nil || task1.Value("id") != testAgyChild1 || task1.Value("type") != "agent" ||
		task1.Value("status") != "running" || task1.Value("background") != true ||
		task1.Value("started_at") != at1 || task1.Value("log_uri") != logURI ||
		task1.Value("description") != "GPU & Resource Graph Engineer" || task1.Value("subagent_type") != "apk-engineer" {
		t.Fatalf("sub1 task: %v", pyjson.Str(task1))
	}

	// Second subagent: ERROR -> failed, description falls back to type_name
	sub2 := tools[1]
	task2, _ := sub2.Value("task").(*pyjson.Object)
	if sub2.Value("status") != "error" || task2 == nil || task2.Value("status") != "failed" ||
		task2.Value("description") != "qa-bot" || task2.Value("ended_at") != at3 {
		t.Fatalf("sub2 failed task: %v", pyjson.Str(task2))
	}

	// Check activityItems filtering and slim input fields
	act := activityItems(items)
	if len(act) != 3 { // sub1, sub2, daemon run_command (NOT foreground run_command)
		t.Fatalf("want 3 activity items, got %d: %v", len(act), pyjson.Str(act))
	}
	a0 := act[0].(*pyjson.Object)
	a0In := objOr(a0.Value("input"))
	if strOr(a0In.Value("conversation_id")) != testAgyChild1 || strOr(a0In.Value("log_uri")) != logURI ||
		strOr(a0In.Value("role")) != "GPU & Resource Graph Engineer" || strOr(a0In.Value("type_name")) != "apk-engineer" {
		t.Fatalf("activity slim input missing subagent fields: %v", pyjson.Str(a0In))
	}
	a2 := act[2].(*pyjson.Object)
	a2In := objOr(a2.Value("input"))
	if strOr(a2In.Value("CommandLine")) != "npm run dev" || strOr(a2In.Value("toolSummary")) != "Dev server" || !pyjson.Truthy(a2In.Value("IsDaemon")) {
		t.Fatalf("activity slim input missing daemon fields: %v", pyjson.Str(a2In))
	}
}

func TestAntigravityManageSubagentsListAndKill(t *testing.T) {
	at1 := "2026-12-02T01:00:00Z"
	at2 := "2026-12-02T01:01:00Z"
	at3 := "2026-12-02T01:02:00Z"
	at4 := "2026-12-02T01:03:00Z"

	listPayload, _ := json.Marshal([]map[string]any{
		{
			"role":           "GPU Engineer",
			"type":           "apk-engineer",
			"conversationId": testAgyChild1,
			"transcript":     "file:///tmp/c1.jsonl",
			"state":          "running",
			"stateDetail":    "run_command: go test ./...",
			"lastStepTime":   at2,
		},
		{
			"role":           "Doc Writer",
			"type":           "writer",
			"conversationId": testAgyChild2,
			"transcript":     "file:///tmp/c2.jsonl",
			"state":          "completed",
			"stateDetail":    "wrote docs",
			"lastStepTime":   at2,
		},
	})

	rows := []*pyjson.Object{
		agyRow(at1, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 1, "state": "DONE",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{"subagents": []any{map[string]any{
					"type_name": "apk-engineer", "role": "GPU Engineer", "conversation_id": testAgyChild1,
				}}},
			},
		}),
		agyRow(at1, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 2, "state": "DONE",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{"subagents": []any{map[string]any{
					"type_name": "writer", "role": "Doc Writer", "conversation_id": testAgyChild2,
				}}},
			},
		}),
		// manage_subagents list
		agyRow(at2, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 3, "state": "DONE",
				"step_type": "tool", "tool_name": "manage_subagents",
				"tool_info": map[string]any{
					"name":       "manage_subagents",
					"parameters": map[string]any{"Action": "list"},
					"output":     "Created At: " + at2 + "\nCompleted At: " + at2 + "\n" + string(listPayload),
				},
			},
		}),
	}

	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	b.feed(transcriptRows(rows, nil, 0, 0))

	t1 := b.tools["agy-"+testAgyParent+"-1"].Value("task").(*pyjson.Object)
	t2 := b.tools["agy-"+testAgyParent+"-2"].Value("task").(*pyjson.Object)
	if t1.Value("status") != "running" || t1.Value("last") != "run_command: go test ./..." || t1.Value("log_uri") != "file:///tmp/c1.jsonl" {
		t.Fatalf("after list t1: %v", pyjson.Str(t1))
	}
	if t2.Value("status") != "completed" || t2.Value("last") != "wrote docs" || t2.Value("ended_at") != at2 {
		t.Fatalf("after list t2: %v", pyjson.Str(t2))
	}

	// manage_subagents kill child1
	killRow := agyRow(at3, map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 4, "state": "DONE",
			"step_type": "tool", "tool_name": "manage_subagents",
			"tool_info": map[string]any{
				"name":       "manage_subagents",
				"parameters": map[string]any{"Action": "kill", "ConversationIds": []any{testAgyChild1}},
				"output":     "killed",
			},
		},
	})
	b.feed(transcriptRows([]*pyjson.Object{killRow}, nil, len(rows), 0))
	if t1.Value("status") != "stopped" || t1.Value("ended_at") != at3 || t1.Value("reason") != "killed" {
		t.Fatalf("after kill t1: %v", pyjson.Str(t1))
	}
	if t2.Value("status") != "completed" {
		t.Fatalf("kill should not alter t2: %v", pyjson.Str(t2))
	}

	// Verify kill_all stops any still-running subagent
	b.feed(transcriptRows([]*pyjson.Object{
		agyRow(at3, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 5, "state": "DONE",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{"subagents": []any{map[string]any{
					"type_name": "helper", "conversation_id": "aaaa1111-bbbb-4ccc-8ddd-eeeeeeee0003",
				}}},
			},
		}),
		agyRow(at4, map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": testAgyParent, "step_index": 6, "state": "DONE",
				"step_type": "tool", "tool_name": "manage_subagents",
				"tool_info": map[string]any{
					"name":       "manage_subagents",
					"parameters": map[string]any{"Action": "kill_all"},
					"output":     "killed all",
				},
			},
		}),
	}, nil, len(rows)+1, 0))
	t3 := b.tools["agy-"+testAgyParent+"-5"].Value("task").(*pyjson.Object)
	if t3.Value("status") != "stopped" || t3.Value("ended_at") != at4 {
		t.Fatalf("after kill_all t3: %v", pyjson.Str(t3))
	}
}

func TestAntigravityChildIncrementalTranscript(t *testing.T) {
	dir := t.TempDir()
	path := writeAgyTranscript(t, dir, "transcript.jsonl",
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-02T01:10:00Z","content":"Initial system prompt wrapper"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:10:02Z","model":"gemini-4-neon-high","input_tokens":7249,"cache_read_tokens":1200,"output_tokens":540,"thinking":"Let me inspect the workspace first.","content":"Checking files now.","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"echo hello\"","WaitMsBeforeAsync":"5000","IsDaemon":"false","toolSummary":"\"Echo greeting\""}},{"name":"run_command","args":{"CommandLine":"\"cat missing.txt\"","toolSummary":"\"Read missing\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:10:03Z","content":"Created At: 2026-12-02T01:10:02Z\nCompleted At: 2026-12-02T01:10:03Z\nCommand exited with code 0.\n\nCommand output:\nhello\n"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"ERROR","error":"command failed","created_at":"2026-12-02T01:10:04Z","content":"Created At: 2026-12-02T01:10:03Z\nCompleted At: 2026-12-02T01:10:04Z\nCommand exited with code 1.\n\nCommand output:\ncat: missing.txt: No such file\n"}`,
	)

	c := agyChildFor(path, testAgyChild1)
	c.mu.Lock()
	c.sync("Inspect the render graph")
	st := c.state()
	data := c.b.finalize(TranscriptInput{SessionID: "s_test", Status: "running", Platform: PlatformAntigravity})
	off1 := c.tail.off
	c.mu.Unlock()

	if st.Status != "running" || st.Model != "gemini-4-neon-high" || st.TotalTokens != 7789 || st.StartedAt != "2026-12-02T01:10:00Z" || st.LastAt != "2026-12-02T01:10:04Z" {
		t.Fatalf("phase 1 state: %+v", st)
	}
	if st.Last != "run_command: Read missing" {
		t.Fatalf("phase 1 last: %q", st.Last)
	}

	items := objects(data.Value("items"))
	// Expected: user prompt (NOT duplicated by step 0 SYSTEM_MESSAGE), reasoning notice, assistant message, tool 0, tool 1
	msgs := byType(items, "message")
	if len(msgs) != 2 || msgs[0].Value("role") != "user" || msgs[0].Value("text") != "Inspect the render graph" ||
		msgs[1].Value("role") != "assistant" || msgs[1].Value("text") != "Checking files now." {
		t.Fatalf("phase 1 messages: %v", pyjson.Str(msgs))
	}
	notices := byType(items, "notice")
	if len(notices) != 1 || notices[0].Value("level") != "reasoning" || notices[0].Value("text") != "Let me inspect the workspace first." {
		t.Fatalf("phase 1 reasoning: %v", pyjson.Str(notices))
	}
	tools := byType(items, "tool")
	if len(tools) != 2 {
		t.Fatalf("phase 1 tools count: %d", len(tools))
	}
	// Verify unquoted args and paired GENERIC outputs
	t0In := objOr(tools[0].Value("input"))
	if t0In.Value("CommandLine") != "echo hello" || t0In.Value("WaitMsBeforeAsync") != int64(5000) || t0In.Value("IsDaemon") != false {
		t.Fatalf("unquoted args: %v", pyjson.Str(t0In))
	}
	if tools[0].Value("status") != "ok" || strings.TrimSpace(strOr(tools[0].Value("output"))) != "hello" {
		t.Fatalf("tool 0 result: %v", pyjson.Str(tools[0]))
	}
	if tools[1].Value("status") != "error" || !strings.Contains(strOr(tools[1].Value("output")), "cat: missing.txt") ||
		!strings.Contains(strOr(tools[1].Value("output")), "exit code 1") || !strings.Contains(strOr(tools[1].Value("output")), "command failed") {
		t.Fatalf("tool 1 error result: %v", pyjson.Str(tools[1]))
	}
	usage := data.Value("usage").(*pyjson.Object)
	if usage.Value("source") != "reported" || usage.Value("total_tokens") != int64(7789) || usage.Value("cache_read_input_tokens") != int64(1200) {
		t.Fatalf("phase 1 usage: %v", pyjson.Str(usage))
	}

	// Phase 2: final PLANNER_RESPONSE with no tool_calls -> completed!
	appendLines(t, path, []string{
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:10:10Z","model":"gemini-4-neon-high","input_tokens":8000,"cache_read_tokens":7000,"output_tokens":200,"thinking":"Done checking.","content":"All checks completed."}`,
	})
	c.mu.Lock()
	c.sync("Inspect the render graph")
	st = c.state()
	off2 := c.tail.off
	c.mu.Unlock()
	if off2 <= off1 || st.Status != "completed" || st.EndedAt != "2026-12-02T01:10:10Z" ||
		st.LastMessage != "All checks completed." || st.TotalTokens != 7789+8200 {
		t.Fatalf("phase 2 state: %+v (off %d -> %d)", st, off1, off2)
	}

	// Phase 3: follow-up USER_INPUT starts a new turn -> running again!
	appendLines(t, path, []string{
		`{"step_index":5,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-02T01:10:20Z","content":"Also check shader cache."}`,
	})
	c.mu.Lock()
	c.sync("Inspect the render graph")
	st = c.state()
	data = c.b.finalize(TranscriptInput{SessionID: "s_test", Status: "running", Platform: PlatformAntigravity})
	c.mu.Unlock()
	if st.Status != "running" || st.EndedAt != "" {
		t.Fatalf("phase 3 after USER_INPUT: %+v", st)
	}
	msgs = byType(objects(data.Value("items")), "message")
	if len(msgs) != 4 || msgs[3].Value("role") != "user" || msgs[3].Value("text") != "Also check shader cache." {
		t.Fatalf("phase 3 user input message missing: %v", pyjson.Str(msgs))
	}

	// Phase 4: complete again, then later SYSTEM_MESSAGE re-opens turn
	appendLines(t, path, []string{
		`{"step_index":6,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:10:25Z","content":"Shader cache OK."}`,
		`{"step_index":7,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-02T01:10:30Z","content":"Wakeup notification"}`,
	})
	c.mu.Lock()
	c.sync("Inspect the render graph")
	st = c.state()
	c.mu.Unlock()
	if st.Status != "running" || st.EndedAt != "" {
		t.Fatalf("phase 4 after later SYSTEM_MESSAGE: %+v", st)
	}
}

func TestAntigravityEffectiveStatus(t *testing.T) {
	turn := time.Date(2026, 12, 2, 1, 10, 0, 0, time.UTC)
	cases := []struct {
		status, lastAt string
		alive          bool
		want, reason   string
	}{
		{"completed", "", false, "completed", ""},
		{"failed", "", false, "failed", ""},
		{"running", "2026-12-02T01:10:30Z", true, "running", ""},
		{"running", "2026-12-02T01:10:30Z", false, "stopped", "interrupted"},
		{"running", "2026-12-02T01:05:00Z", true, "stopped", "interrupted"},
		{"", "", true, "running", ""},
		{"", "", false, "stopped", "interrupted"},
	}
	for _, tc := range cases {
		got, reason := agyEffectiveStatus(tc.status, tc.lastAt, tc.alive, turn)
		if got != tc.want || reason != tc.reason {
			t.Errorf("%+v: got (%q, %q), want (%q, %q)", tc, got, reason, tc.want, tc.reason)
		}
	}
}

func TestAgentTranscriptAntigravitySubagent(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	childPath := writeAgyTranscript(t, dir, "transcript.jsonl",
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+now+`","content":"wrapper"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+now+`","model":"gemini-4-neon-high","input_tokens":500,"output_tokens":100,"thinking":"Analyzing graph.","content":"Running check.","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"uname -s\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"`+now+`","content":"Created At: `+now+`\nCompleted At: `+now+`\nCommand exited with code 0.\n\nCommand output:\nLinux\n"}`,
	)
	logURI := "file://" + filepath.ToSlash(childPath)

	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261202011500abcdef"
	liveProc := &process{} // running() == true (exited == false)
	s := &Session{
		ID: id, Folder: t.TempDir(), m: m, proc: liveProc,
		Meta: pyjson.NewObject("id", id, "status", "running", "platform", PlatformAntigravity, "prompt", "Run subagents"),
	}
	m.sessions[id] = s
	callID := "agy-" + testAgyParent + "-71"

	launchEntry := agyRow(now, map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 71, "state": "DONE",
			"step_type": "subagent", "tool_name": "invoke_subagent",
			"subagent_info": map[string]any{"subagents": []any{map[string]any{
				"type_name":       "apk-engineer",
				"role":            "GPU Engineer",
				"initial_prompt":  "Check kernel",
				"conversation_id": testAgyChild1,
				"log_uri":         logURI,
			}}},
		},
	})
	if err := os.WriteFile(filepath.Join(s.Folder, "stdout.jsonl"), append(pyjson.Dumps(launchEntry), '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Parent process alive -> sub-agent transcript shows running
	data, err := m.AgentTranscript(id, callID, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	agent := data.Value("agent").(*pyjson.Object)
	if agent.Value("status") != "running" || agent.Value("model") != "gemini-4-neon-high" ||
		agent.Value("conversation_id") != testAgyChild1 || agent.Value("description") != "GPU Engineer" {
		t.Fatalf("alive agent meta: %v", pyjson.Str(agent))
	}
	task := agent.Value("task").(*pyjson.Object)
	if task.Value("total_tokens") != int64(600) || task.Value("status") != "running" {
		t.Fatalf("alive agent task: %v", pyjson.Str(task))
	}
	items := objects(data.Value("items"))
	if len(byType(items, "message")) != 2 || len(byType(items, "notice")) != 1 || len(byType(items, "tool")) != 1 {
		t.Fatalf("alive agent items: %v", pyjson.Str(items))
	}
	// Known signature unchanged check
	again, err := m.AgentTranscript(id, callID, TranscriptOptions{Tail: 50, Known: strOr(data.Value("signature"))})
	if err != nil || !pyjson.Truthy(again.Value("unchanged")) {
		t.Fatalf("expected unchanged: %v %v", err, pyjson.Str(again))
	}
	// Single tool item lookup
	one, err := m.AgentTranscript(id, callID, TranscriptOptions{Item: "agy-step-1-0"})
	if err != nil {
		t.Fatal(err)
	}
	if item, _ := one.Value("item").(*pyjson.Object); item == nil || strings.TrimSpace(strOr(item.Value("output"))) != "Linux" {
		t.Fatalf("item lookup: %v", pyjson.Str(one))
	}

	// 2. Parent process exits -> still-running sub-agent reports stopped/interrupted
	liveProc.exited.Store(true)
	s.Meta.Set("status", "stopped")
	stopped, err := m.AgentTranscript(id, callID, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	stoppedAgent := stopped.Value("agent").(*pyjson.Object)
	if stoppedAgent.Value("status") != "stopped" || stoppedAgent.Value("reason") != "interrupted" {
		t.Fatalf("exited parent agent: %v", pyjson.Str(stoppedAgent))
	}

	// 3. Fallback path via AGY_GEMINI_DIR when log_uri is missing
	gemDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", gemDir)
	fbPath := agyFallbackTranscriptPath(gemDir, testAgyChild2)
	writeAgyTranscript(t, filepath.Dir(fbPath), filepath.Base(fbPath),
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+now+`","content":"w"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+now+`","model":"gemini-4-neon-high","content":"Fallback worked."}`,
	)
	fbEntry := agyRow(now, map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 72, "state": "DONE",
			"step_type": "subagent", "tool_name": "invoke_subagent",
			"subagent_info": map[string]any{"subagents": []any{map[string]any{
				"type_name": "fallback-agent", "conversation_id": testAgyChild2,
			}}},
		},
	})
	appendLog(t, s.Folder, []*pyjson.Object{fbEntry})
	fbData, err := m.AgentTranscript(id, "agy-"+testAgyParent+"-72", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	fbAgent := fbData.Value("agent").(*pyjson.Object)
	if fbAgent.Value("status") != "completed" || fbAgent.Value("output") != "Fallback worked." {
		t.Fatalf("fallback agent: %v", pyjson.Str(fbAgent))
	}
}

func TestAntigravityLiveScannerAndAfterTurn(t *testing.T) {
	oldEvery := setAgyLiveEvery(20 * time.Millisecond)
	oldSettle := agyRolloutSettle
	agyRolloutSettle = 0
	t.Cleanup(func() {
		setAgyLiveEvery(oldEvery)
		agyRolloutSettle = oldSettle
	})

	dir := t.TempDir()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	p1 := writeAgyTranscript(t, dir, "c1.jsonl",
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+now+`","content":"w"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+now+`","model":"gemini-4-neon-high","input_tokens":1000,"output_tokens":200,"tool_calls":[{"name":"run_command","args":{"CommandLine":"\"sleep 60\"","toolSummary":"\"Long command\""}}]}`,
	)
	p2 := writeAgyTranscript(t, dir, "c2.jsonl",
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+now+`","content":"w"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+now+`","model":"gemini-3.8-flash","input_tokens":300,"output_tokens":50,"content":"Finished task two."}`,
	)

	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261202012000abcdef"
	proc := &process{}
	s := &Session{
		ID: id, Folder: t.TempDir(), m: m, proc: proc,
		Meta: pyjson.NewObject("id", id, "status", "running", "platform", PlatformAntigravity),
	}
	m.sessions[id] = s

	initLine := agyLogLine(map[string]any{"event": "init", "conversation_id": testAgyParent, "init": map[string]any{}})
	launch1 := agyLogLine(map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 10, "state": "DONE",
			"step_type": "subagent", "tool_name": "invoke_subagent",
			"subagent_info": map[string]any{"subagents": []any{map[string]any{
				"type_name": "worker", "role": "Worker 1", "conversation_id": testAgyChild1, "log_uri": "file://" + filepath.ToSlash(p1),
			}}},
		},
	})
	launch2 := agyLogLine(map[string]any{
		"event": "step_update",
		"step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 11, "state": "DONE",
			"step_type": "subagent", "tool_name": "invoke_subagent",
			"subagent_info": map[string]any{"subagents": []any{map[string]any{
				"type_name": "worker", "role": "Worker 2", "conversation_id": testAgyChild2, "log_uri": "file://" + filepath.ToSlash(p2),
			}}},
		},
	})

	for _, line := range []string{initLine, launch1, launch2} {
		m.appendEvent(s, "stdout", line, "")
		m.observeAntigravityActivity(s, line)
	}

	// Wait for at least one live scan tick to append ark_agy_subagent lines
	waitFor(t, "live ark_agy_subagent events", func() bool {
		raw, _ := os.ReadFile(filepath.Join(s.Folder, "stdout.jsonl"))
		txt := string(raw)
		return strings.Contains(txt, "ark_agy_subagent") &&
			strings.Contains(txt, testAgyChild1) &&
			strings.Contains(txt, "Finished task two.")
	})

	// Check live transcript state before turn ends
	trLive, err := m.TranscriptPage(id, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	findTool := func(tr *pyjson.Object, tid string) *pyjson.Object {
		for _, it := range objects(tr.Value("items")) {
			if strOr(it.Value("id")) == tid {
				return it
			}
		}
		return nil
	}
	c1Live := findTool(trLive, "agy-"+testAgyParent+"-10")
	c2Live := findTool(trLive, "agy-"+testAgyParent+"-11")
	if c1Live == nil || c2Live == nil {
		t.Fatalf("missing subagent tools in live transcript")
	}
	t1Live := c1Live.Value("task").(*pyjson.Object)
	t2Live := c2Live.Value("task").(*pyjson.Object)
	if t1Live.Value("status") != "running" || t1Live.Value("model") != "gemini-4-neon-high" ||
		t1Live.Value("total_tokens") != int64(1200) || t1Live.Value("last") != "run_command: Long command" ||
		objOr(c1Live.Value("input")).Value("model") != "gemini-4-neon-high" {
		t.Fatalf("c1 live task: %v input: %v", pyjson.Str(t1Live), pyjson.Str(c1Live.Value("input")))
	}
	if t2Live.Value("status") != "completed" || t2Live.Value("summary") != "Finished task two." ||
		t2Live.Value("total_tokens") != int64(350) || t2Live.Value("model") != "gemini-3.8-flash" {
		t.Fatalf("c2 live task: %v", pyjson.Str(t2Live))
	}

	// End turn -> antigravityAfterTurn settles c1 to stopped/interrupted while c2 stays completed
	proc.exited.Store(true)
	m.antigravityAfterTurn(s)
	m.mu.Lock()
	s.Meta.Set("status", "stopped")
	m.mu.Unlock()

	trEnd, err := m.TranscriptPage(id, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	t1End := findTool(trEnd, "agy-"+testAgyParent+"-10").Value("task").(*pyjson.Object)
	t2End := findTool(trEnd, "agy-"+testAgyParent+"-11").Value("task").(*pyjson.Object)
	if t1End.Value("status") != "stopped" || t1End.Value("reason") != "interrupted" || !pyjson.Truthy(t1End.Value("ended_at")) {
		t.Fatalf("c1 after turn: %v", pyjson.Str(t1End))
	}
	if t2End.Value("status") != "completed" || t2End.Value("summary") != "Finished task two." {
		t.Fatalf("c2 after turn: %v", pyjson.Str(t2End))
	}
}

func TestAntigravityACPSubagentWithoutRawOutputResolvesFromParentTranscript(t *testing.T) {
	dir := t.TempDir()
	geminiDir := filepath.Join(dir, ".gemini")
	t.Setenv("AGY_GEMINI_DIR", geminiDir)

	parentConv := "6670d8c5-f314-422f-b2f6-d17da4ef57ee"
	child1Conv := "d76f8fba-e4d2-42ed-bbc4-962b97c0e546"
	child2Conv := "1747fe7d-0000-4000-8000-000000000002"

	parentLog := agyFallbackTranscriptPath(geminiDir, parentConv)
	child1Log := agyFallbackTranscriptPath(geminiDir, child1Conv)
	child2Log := agyFallbackTranscriptPath(geminiDir, child2Conv)
	for _, p := range []string{parentLog, child1Log, child2Log} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Write child 1 transcript (completed cleanly with final answer)
	child1Lines := []string{
		`{"step_index":0,"source":"USER","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-02T05:33:42Z","content":"Reorganize ARK_Develop map"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T06:06:28Z","model":"gemini-4-neon-high","input_tokens":2400,"output_tokens":120,"total_tokens":2520,"content":"Finished reorganizing 438 nodes into 7 research lines."}`,
	}
	if err := os.WriteFile(child1Log, []byte(strings.Join(child1Lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Write child 2 transcript (still running on disk, later killed by manage_subagents)
	child2Lines := []string{
		`{"step_index":0,"source":"USER","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-02T05:35:00Z","content":"Audit CSS"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T05:35:10Z","model":"gemini-4-neon-high","total_tokens":800,"tool_calls":[{"name":"run_command","args":{"CommandLine":"\"ls\""}}]}`,
	}
	if err := os.WriteFile(child2Log, []byte(strings.Join(child2Lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Parent transcript.jsonl contains the 1-to-1 PLANNER_RESPONSE -> GENERIC
	// invoke_subagent result JSON that agy acp omits on stdout tool_call_update.
	parentLines := []string{
		agyLogLine(map[string]any{
			"step_index": 10, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": "2026-12-02T05:33:33Z",
			"tool_calls": []any{
				map[string]any{"name": "invoke_subagent", "args": map[string]any{
					"Role":     `"Map & Research-Line Organizer"`,
					"TypeName": `"self"`,
					"Prompt":   `"Reorganize ARK_Develop research lines"`,
				}},
				map[string]any{"name": "invoke_subagent", "args": map[string]any{
					"Role":     `"CSS Typography Engineer"`,
					"TypeName": `"typography-engineer"`,
					"Prompt":   `"Normalize app.css tokens"`,
				}},
			},
		}),
		agyLogLine(map[string]any{
			"step_index": 11, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": "2026-12-02T05:33:42Z",
			"content": "Created the following subagent:\n" + agyLogLine(map[string]any{
				"conversationId": child1Conv,
				"logAbsoluteUri": "file://" + filepath.ToSlash(child1Log),
			}),
		}),
		agyLogLine(map[string]any{
			"step_index": 12, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": "2026-12-02T05:35:00Z",
			"content": "Created the following subagent:\n" + agyLogLine(map[string]any{
				"conversationId": child2Conv,
				"logAbsoluteUri": "file://" + filepath.ToSlash(child2Log),
			}),
		}),
	}
	if err := os.WriteFile(parentLog, []byte(strings.Join(parentLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261202013000abcdef"
	s := &Session{
		ID: id, Folder: t.TempDir(), m: m,
		Meta: pyjson.NewObject("id", id, "status", "idle", "platform", PlatformAntigravity, "native_id", parentConv),
	}
	m.sessions[id] = s

	// Simulate an ACP session log where invoke_subagent had NO subagent_info or rawOutput
	// (only PascalCase Role/TypeName/Prompt), plus manage_subagents killing child 2.
	for _, line := range []string{
		agyLogLine(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": parentConv, "step_index": 31, "state": "DONE",
				"step_type": "tool", "tool_name": "invoke_subagent",
				"tool_info": map[string]any{
					"name": "invoke_subagent",
					"parameters": map[string]any{
						"Role":     "Map & Research-Line Organizer",
						"TypeName": "self",
						"Prompt":   "Reorganize ARK_Develop research lines",
					},
				},
			},
		}),
		agyLogLine(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": parentConv, "step_index": 32, "state": "DONE",
				"step_type": "tool", "tool_name": "invoke_subagent",
				"tool_info": map[string]any{
					"name": "invoke_subagent",
					"parameters": map[string]any{
						"Role":     "CSS Typography Engineer",
						"TypeName": "typography-engineer",
						"Prompt":   "Normalize app.css tokens",
					},
				},
			},
		}),
		agyLogLine(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": parentConv, "step_index": 33, "state": "DONE",
				"step_type": "tool", "tool_name": "manage_subagents",
				"tool_info": map[string]any{
					"name": "manage_subagents",
					"parameters": map[string]any{
						"Action":          "kill",
						"ConversationIds": []any{child2Conv},
					},
				},
			},
		}),
	} {
		m.appendEvent(s, "stdout", line, "")
	}

	tr, err := m.TranscriptPage(id, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	findTool := func(page *pyjson.Object, tid string) *pyjson.Object {
		for _, it := range objects(page.Value("items")) {
			if it.Value("type") == "tool" && strOr(it.Value("id")) == tid {
				return it
			}
		}
		return nil
	}
	call1 := findTool(tr, "agy-"+parentConv+"-31")
	call2 := findTool(tr, "agy-"+parentConv+"-32")
	if call1 == nil || call2 == nil {
		t.Fatalf("missing invoke_subagent tools in transcript")
	}
	// 1. Names & descriptions must reflect Role (NOT bare "invoke_subagent")
	in1 := objOr(call1.Value("input"))
	tk1 := objOr(call1.Value("task"))
	if strOr(in1.Value("description")) != "Map & Research-Line Organizer" || strOr(tk1.Value("description")) != "Map & Research-Line Organizer" {
		t.Fatalf("call1 description not populated from Role: input=%v task=%v", pyjson.Str(in1), pyjson.Str(tk1))
	}
	if strOr(in1.Value("conversation_id")) != child1Conv || strOr(tk1.Value("status")) != "completed" || intOr(tk1.Value("total_tokens"), 0) != 2520 {
		t.Fatalf("call1 not reconciled from parent/child transcript: input=%v task=%v", pyjson.Str(in1), pyjson.Str(tk1))
	}

	// 2. Child 2 killed via manage_subagents even before conversation_id was known -> stopped/killed
	in2 := objOr(call2.Value("input"))
	tk2 := objOr(call2.Value("task"))
	if strOr(in2.Value("description")) != "CSS Typography Engineer" || strOr(in2.Value("conversation_id")) != child2Conv {
		t.Fatalf("call2 not resolved: input=%v", pyjson.Str(in2))
	}
	if strOr(tk2.Value("status")) != "stopped" || strOr(tk2.Value("reason")) != "killed" {
		t.Fatalf("call2 kill status not applied: task=%v", pyjson.Str(tk2))
	}

	// 3. Clicking into child 1 loads its real transcript items immediately (not stuck waiting!)
	subTr, err := m.AgentTranscript(id, "agy-"+parentConv+"-31", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatalf("AgentTranscript child 1: %v", err)
	}
	agentMeta := objOr(subTr.Value("agent"))
	if strOr(agentMeta.Value("status")) != "completed" || strOr(agentMeta.Value("description")) != "Map & Research-Line Organizer" {
		t.Fatalf("subagent meta: %v", pyjson.Str(agentMeta))
	}
	foundAnswer := false
	for _, it := range objects(subTr.Value("items")) {
		if strings.Contains(strOr(it.Value("text")), "438 nodes into 7 research lines") {
			foundAnswer = true
		}
	}
	if !foundAnswer {
		t.Fatalf("child 1 transcript items missing final answer: %v", pyjson.Str(subTr.Value("items")))
	}
}

func TestAntigravityACPResetStepIndexAndTranscriptFullResolution(t *testing.T) {
	gemDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", gemDir)

	parentConv := "6670d8c5-f314-422f-b2f6-d17da4ef57ee"
	child1Conv := "aaaa1111-2222-4333-8444-555555550001"
	child2Conv := "aaaa1111-2222-4333-8444-555555550002"

	// Child 1 finishes by sending a final send_message (no trailing text PLANNER_RESPONSE).
	child1Path := filepath.Join(gemDir, "antigravity-cli", "brain", child1Conv, ".system_generated", "logs", "transcript.jsonl")
	writeAgyTranscript(t, filepath.Dir(child1Path), "transcript.jsonl",
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:20:00Z","tool_calls":[{"name":"send_message","args":{"Recipient":"\"`+parentConv+`\"","Message":"\"All done\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:20:05Z","content":"Message delivered."}`,
	)
	// Child 2 finishes with a final PLANNER_RESPONSE text.
	child2Path := filepath.Join(gemDir, "antigravity-cli", "brain", child2Conv, ".system_generated", "logs", "transcript.jsonl")
	writeAgyTranscript(t, filepath.Dir(child2Path), "transcript.jsonl",
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T03:55:00Z","content":"Completed typography pass."}`,
	)

	// Compact parent transcript.jsonl has truncated GENERIC outputs ("Crea"), while
	// transcript_full.jsonl has the full JSON PLUS trailing prose after "}".
	parentLogs := filepath.Join(gemDir, "antigravity-cli", "brain", parentConv, ".system_generated", "logs")
	writeAgyTranscript(t, parentLogs, "transcript.jsonl",
		`{"step_index":204,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:13:20Z","tool_calls":[{"name":"invoke_subagent","args":{"Role":"\"Track C1\"","TypeName":"\"agy-engineer\"","Prompt":"\"Probe steering\""}}]}`,
		`{"step_index":205,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:13:23Z","content":"Created At: 2026-12-02\nCompleted At: 2026-12-02\nCrea"}`,
	)
	writeAgyTranscript(t, parentLogs, "transcript_full.jsonl",
		`{"step_index":204,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:13:20Z","tool_calls":[{"name":"invoke_subagent","args":{"Role":"\"Track C1\"","TypeName":"\"agy-engineer\"","Prompt":"\"Probe steering\""}}]}`,
		`{"step_index":205,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:13:23Z","content":"Created At: 2026-12-02\nCreated the following subagent:\n{\n  \"conversationId\": \"`+child1Conv+`\",\n  \"logAbsoluteUri\": \"file://`+child1Path+`\"\n}\nThe subagent will send you a message when it has completed its task."}`,
		`{"step_index":1116,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T03:50:50Z","tool_calls":[{"name":"invoke_subagent","args":{"Role":"\"Typography Normalizer\"","TypeName":"\"typography-engineer\"","Prompt":"\"Normalize app.css\""}}]}`,
		`{"step_index":1119,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T03:50:54Z","content":"Created At: 2026-12-02\nCreated the following subagent:\n{\n  \"conversationId\": \"`+child2Conv+`\",\n  \"logAbsoluteUri\": \"file://`+child2Path+`\"\n}\nThe subagent will send you a message when it has completed its task."}`,
	)

	// Verify agyConvFromToolID handles both legacy and epoch-scoped tool IDs.
	if got := agyConvFromToolID("agy-" + parentConv + "-205"); got != parentConv {
		t.Fatalf("agyConvFromToolID legacy = %q, want %q", got, parentConv)
	}
	if got := agyConvFromToolID("agy-" + parentConv + "-r2-30"); got != parentConv {
		t.Fatalf("agyConvFromToolID epoch = %q, want %q", got, parentConv)
	}

	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261203000001abcdef"
	s := &Session{
		ID: id, Folder: t.TempDir(), m: m,
		Meta: pyjson.NewObject("platform", PlatformAntigravity, "native_session_id", parentConv),
	}
	m.sessions[id] = s

	// Epoch 0: step 205 launches Track C1.
	// New init starts epoch 1 and resets step_index back to 30 (Typography Normalizer),
	// AND later reuses step_index 205 for manage_task (must NOT overwrite Track C1!).
	for _, line := range []string{
		agyLogLine(map[string]any{"event": "init", "conversation_id": parentConv, "init": map[string]any{}}),
		agyLogLine(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": parentConv, "step_index": 205, "state": "DONE",
				"step_type": "subagent", "tool_name": "invoke_subagent",
				"subagent_info": map[string]any{
					"subagents": []any{map[string]any{
						"role": "Track C1", "type_name": "agy-engineer",
						"conversation_id": child1Conv, "log_uri": "file://" + child1Path,
					}},
				},
			},
		}),
		// New ACP process init settles prior running agents to stopped, then resets step_index.
		agyLogLine(map[string]any{"event": "init", "conversation_id": parentConv, "init": map[string]any{}}),
		agyLogLine(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": parentConv, "step_index": 30, "state": "DONE",
				"step_type": "tool", "tool_name": "invoke_subagent",
				"tool_info": map[string]any{
					"name": "invoke_subagent",
					"parameters": map[string]any{
						"Role": "Typography Normalizer", "TypeName": "typography-engineer", "Prompt": "Normalize app.css",
					},
				},
			},
		}),
		// Step 205 reused in epoch 1 for manage_task — must NOT collide with Track C1!
		agyLogLine(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": parentConv, "step_index": 205, "state": "DONE",
				"step_type": "tool", "tool_name": "manage_task",
				"tool_info": map[string]any{"name": "manage_task", "parameters": map[string]any{"Action": "list"}},
			},
		}),
	} {
		m.appendEvent(s, "stdout", line, "")
	}

	tr, err := m.TranscriptPage(id, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	subs := map[string]*pyjson.Object{}
	for _, it := range objects(tr.Value("items")) {
		if it.Value("type") == "tool" && strOr(it.Value("name")) == "invoke_subagent" {
			role := firstString(objOr(it.Value("input")), "role", "Role")
			subs[role] = it
		}
	}
	if len(subs) != 2 {
		t.Fatalf("want 2 preserved invoke_subagent items, got %d: %v", len(subs), subs)
	}
	// Track C1 survived step_index=205 reuse AND upgraded stopped -> completed via send_message!
	c1Task := objOr(subs["Track C1"].Value("task"))
	if strOr(c1Task.Value("status")) != "completed" {
		t.Fatalf("Track C1 status = %q, want completed (task=%v)", strOr(c1Task.Value("status")), pyjson.Str(c1Task))
	}
	// Typography Normalizer resolved via transcript_full.jsonl despite trailing prose AND completed!
	c2In := objOr(subs["Typography Normalizer"].Value("input"))
	c2Task := objOr(subs["Typography Normalizer"].Value("task"))
	if strOr(c2In.Value("conversation_id")) != child2Conv || strOr(c2Task.Value("status")) != "completed" {
		t.Fatalf("Typography Normalizer not resolved/completed: input=%v task=%v", pyjson.Str(c2In), pyjson.Str(c2Task))
	}
}

func TestAntigravityChildTranscriptErrorStepsFailImmediately(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
	}{
		{
			name: "EXECUTION_ERROR step type",
			line: `{"step_index":2,"source":"SYSTEM","type":"EXECUTION_ERROR","status":"ERROR","created_at":"2026-12-03T10:00:05Z","error":"transport error (NotFound, HTTP 404)"}`,
			want: "transport error (NotFound, HTTP 404)",
		},
		{
			name: "ERROR step type with content",
			line: `{"step_index":2,"source":"SYSTEM","type":"ERROR","status":"ERROR","created_at":"2026-12-03T10:00:05Z","content":"stream aborted"}`,
			want: "stream aborted",
		},
		{
			name: "FAILED step type",
			line: `{"step_index":2,"source":"SYSTEM","type":"FAILED","status":"FAILED","created_at":"2026-12-03T10:00:05Z","content":"model call failed"}`,
			want: "model call failed",
		},
		{
			name: "PLANNER_RESPONSE with FAILED status",
			line: `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"FAILED","created_at":"2026-12-03T10:00:05Z","error":"HTTP 500"}`,
			want: "HTTP 500",
		},
		{
			name: "unknown step type with EXECUTION_ERROR status",
			line: `{"step_index":2,"source":"SYSTEM","type":"TURN_STATUS","status":"EXECUTION_ERROR","created_at":"2026-12-03T10:00:05Z","content":"connection reset"}`,
			want: "connection reset",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := writeAgyTranscript(t, dir, "transcript.jsonl",
				`{"step_index":0,"source":"USER","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-03T10:00:00Z","content":"Do work"}`,
				`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-03T10:00:01Z","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"ls\""}}]}`,
				tc.line,
			)
			c := &agyChild{tail: rolloutTail{path: p}, convID: "test-child"}
			c.sync("Do work")
			st := c.state()
			if st.Status != "failed" {
				t.Fatalf("status = %q, want failed (state=%+v)", st.Status, st)
			}
			if !strings.Contains(st.Reason, tc.want) {
				t.Fatalf("reason = %q, want substring %q", st.Reason, tc.want)
			}
		})
	}
}

func TestAntigravityManageSubagentsListReconcilesErroredIdleKilled(t *testing.T) {
	gemDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", gemDir)

	parentConv := "6670d8c5-f314-422f-b2f6-d17da4ef57ee"
	cErrored := "22d73086-1111-4222-8333-444444440001"
	cIdle := "22d73086-1111-4222-8333-444444440002"
	cKilled := "22d73086-1111-4222-8333-444444440003"
	cRunning := "22d73086-1111-4222-8333-444444440004"

	now := time.Now().UTC()
	tStart := now.Add(-20 * time.Second).Format(time.RFC3339)
	tStep := now.Add(-15 * time.Second).Format(time.RFC3339)
	tList := now.Add(-10 * time.Second).Format(time.RFC3339)

	// All 4 children have disk transcripts that still look "running" (no final
	// PLANNER_RESPONSE, e.g. crashed mid-turn before flushing a final step).
	for _, cid := range []string{cErrored, cIdle, cKilled, cRunning} {
		p := agyFallbackTranscriptPath(gemDir, cid)
		writeAgyTranscript(t, filepath.Dir(p), filepath.Base(p),
			`{"step_index":0,"source":"USER","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+tStart+`","content":"work"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+tStep+`","tool_calls":[{"name":"read_file","args":{"Path":"\"a.go\""}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"`+tStep+`","content":"ok"}`,
		)
	}

	// Parent transcript_full.jsonl holds manage_subagents(Action="list") output
	// (ACP mode omits rawOutput on stdout, so the parent disk transcript is authoritative).
	listJSON, _ := json.Marshal([]map[string]any{
		{
			"conversationId": cErrored,
			"state":          "errored",
			"stateDetail":    "execution error: transport error (NotFound, HTTP 404)",
			"lastStepTime":   tStep,
		},
		{
			"conversationId": cIdle,
			"state":          "idle",
			"stateDetail":    "waiting for input",
			"lastStepTime":   tStep,
		},
		{
			"conversationId": cKilled,
			"state":          "killed",
			"lastStepTime":   tStep,
		},
		{
			"conversationId": cRunning,
			"state":          "running",
			"stateDetail":    "running tests",
			"lastStepTime":   tList,
		},
	})
	parentLogs := filepath.Join(gemDir, "antigravity-cli", "brain", parentConv, ".system_generated", "logs")
	writeAgyTranscript(t, parentLogs, "transcript_full.jsonl",
		agyLogLine(map[string]any{
			"step_index": 50, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE",
			"created_at": tList,
			"tool_calls": []any{
				map[string]any{"name": "manage_subagents", "args": map[string]any{"Action": `"list"`}},
			},
		}),
		agyLogLine(map[string]any{
			"step_index": 51, "source": "MODEL", "type": "GENERIC", "status": "DONE",
			"created_at": tList,
			"content":    "Created At: " + tList + "\n" + string(listJSON),
		}),
	)

	// Simulate a LIVE parent Antigravity process so agyEffectiveStatus would
	// otherwise keep every stuck child as "running".
	liveProc := &process{done: make(chan struct{})}
	m := &Manager{sessions: map[string]*Session{}}
	s := &Session{
		ID:     "s_20261203120000abcdef",
		Folder: t.TempDir(),
		m:      m,
		proc:   liveProc,
		Meta: pyjson.NewObject(
			"id", "s_20261203120000abcdef",
			"status", "running",
			"turn_state", "running",
			"started_at", tStart,
			"platform", PlatformAntigravity,
			"native_session_id", parentConv,
		),
	}
	m.sessions[s.ID] = s

	b := newTranscriptBuilder(TranscriptInput{SessionID: s.ID, Platform: PlatformAntigravity})
	makeSub := func(step int, cid, role string) {
		b.agyStep(pyjson.NewObject(
			"conversation_id", parentConv, "step_index", int64(step), "state", "DONE",
			"step_type", "subagent", "tool_name", "invoke_subagent",
			"subagent_info", pyjson.NewObject("subagents", []any{
				pyjson.NewObject("role", role, "type_name", "self", "conversation_id", cid),
			}),
		), tStart)
	}
	makeSub(1, cErrored, "Crashed Worker")
	makeSub(2, cIdle, "Idle Worker")
	makeSub(3, cKilled, "Killed Worker")
	makeSub(4, cRunning, "Active Worker")

	if !m.antigravityReconcileTranscript(s, b) {
		t.Fatalf("expected antigravityReconcileTranscript to reconcile manage_subagents list states")
	}

	gotByID := map[string]*pyjson.Object{}
	for _, it := range b.items {
		if it.Value("type") == "tool" && strOr(it.Value("name")) == "invoke_subagent" {
			tk := objOr(it.Value("task"))
			gotByID[strOr(tk.Value("id"))] = tk
		}
	}
	if st := strOr(gotByID[cErrored].Value("status")); st != "failed" {
		t.Fatalf("errored child status = %q, want failed (task=%v)", st, pyjson.Str(gotByID[cErrored]))
	}
	if reason := strOr(gotByID[cErrored].Value("reason")); !strings.Contains(reason, "HTTP 404") {
		t.Fatalf("errored child reason = %q, want HTTP 404 detail", reason)
	}
	if st := strOr(gotByID[cIdle].Value("status")); st != "completed" {
		t.Fatalf("idle child status = %q, want completed (task=%v)", st, pyjson.Str(gotByID[cIdle]))
	}
	if st := strOr(gotByID[cKilled].Value("status")); st != "stopped" {
		t.Fatalf("killed child status = %q, want stopped (task=%v)", st, pyjson.Str(gotByID[cKilled]))
	}
	if st := strOr(gotByID[cRunning].Value("status")); st != "running" {
		t.Fatalf("running child status = %q, want running (task=%v)", st, pyjson.Str(gotByID[cRunning]))
	}
	if busy := busyFromItems(b.items); busy.Subagents != 1 {
		t.Fatalf("busyFromItems.Subagents = %d, want 1", busy.Subagents)
	}
}

func TestAntigravityScheduleWorkflowSwarmAndACPEpoch(t *testing.T) {
	at1 := "2026-12-05T08:00:00Z"
	at2 := "2026-12-05T08:01:00Z"
	at3 := "2026-12-05T08:02:00Z"

	// 1. schedule: attaches type="command", background=true; kept in activityItems;
	// ERROR marks failed; "Wait cancelled" marks stopped; init settles remaining running.
	rows := []*pyjson.Object{
		agyRow(at1, map[string]any{"event": "init", "conversation_id": testAgyParent, "init": map[string]any{}}),
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 10, "state": "ACTIVE", "step_type": "tool", "tool_name": "schedule",
			"tool_info": map[string]any{"name": "schedule", "parameters": map[string]any{"DurationSeconds": 600, "Prompt": "Check training job"}},
		}}),
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 10, "state": "DONE", "step_type": "tool", "tool_name": "schedule",
			"tool_info": map[string]any{"name": "schedule", "parameters": map[string]any{"DurationSeconds": 600, "Prompt": "Check training job"}},
		}}),
		// schedule that errored
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 11, "state": "ERROR", "step_type": "tool", "tool_name": "schedule",
			"tool_info": map[string]any{"name": "schedule", "parameters": map[string]any{"DurationSeconds": 60, "Prompt": "Bad timer"}, "error": map[string]any{"message": "invalid"}},
		}}),
		// schedule immediately cancelled
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 12, "state": "DONE", "step_type": "tool", "tool_name": "schedule",
			"tool_info": map[string]any{"name": "schedule", "parameters": map[string]any{"DurationSeconds": 15, "Prompt": "Quick check"}, "output": "Wait cancelled (agent already has undelivered messages)."},
		}}),
		// run_workflow running + swarm add/kill/status
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 13, "state": "ACTIVE", "step_type": "tool", "tool_name": "run_workflow",
			"tool_info": map[string]any{"name": "run_workflow", "parameters": map[string]any{"Description": "Fan-out review"}},
		}}),
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 14, "state": "DONE", "step_type": "tool", "tool_name": "swarm",
			"tool_info": map[string]any{"name": "swarm", "parameters": map[string]any{"action": "add", "name": "eng-1", "brief": "Fix bugs"}},
		}}),
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 15, "state": "DONE", "step_type": "tool", "tool_name": "swarm",
			"tool_info": map[string]any{"name": "swarm", "parameters": map[string]any{"action": "add", "name": "eng-2", "brief": "Write tests"}},
		}}),
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 16, "state": "DONE", "step_type": "tool", "tool_name": "swarm",
			"tool_info": map[string]any{"name": "swarm", "parameters": map[string]any{"action": "kill", "name": "eng-2"}},
		}}),
		agyRow(at1, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 17, "state": "DONE", "step_type": "tool", "tool_name": "swarm",
			"tool_info": map[string]any{"name": "swarm", "parameters": map[string]any{"action": "status"}},
		}}),
	}
	mid := BuildTranscript(TranscriptInput{SessionID: "s_agy_sched", Status: "running", Platform: PlatformAntigravity, Stdout: rows})
	midItems := objects(mid.Value("items"))
	bMid := busyFromItems(midItems)
	// Running: schedule#10 (1 bg), run_workflow#13 + swarm eng-1#14 (2 subagents).
	if bMid.Background != 1 || bMid.Subagents != 2 {
		t.Fatalf("mid busy = %+v, want Background=1 Subagents=2", bMid)
	}
	// Verify schedule#10 is present in activityItems (was previously dropped!).
	actMid := activityItems(midItems)
	foundSched10 := false
	for _, raw := range actMid {
		if strOr(raw.(*pyjson.Object).Value("id")) == agyToolKey(testAgyParent, 10) {
			foundSched10 = true
		}
	}
	if !foundSched10 {
		t.Fatalf("schedule#10 missing from activityItems")
	}

	// 2. Second init (ACP restart) settles running schedule/workflow/swarm, then
	// epoch-tagged invoke_subagent ("agy-<conv>-r1-49") matches epoch-less ark_agy_subagent ("agy-<conv>-49").
	rows2 := append(rows,
		agyRow(at2, map[string]any{"event": "init", "conversation_id": testAgyParent, "init": map[string]any{}}),
		agyRow(at2, map[string]any{"event": "step_update", "step_update": map[string]any{
			"conversation_id": testAgyParent, "step_index": 5, "state": "DONE", "step_type": "tool", "tool_name": "invoke_subagent",
			"tool_info": map[string]any{"name": "invoke_subagent", "parameters": map[string]any{"Role": "Epoch Worker", "TypeName": "self"}},
		}}),
		// observeAntigravityActivity emits epoch-less call_id "agy-<conv>-5"
		agyRow(at3, map[string]any{
			"event": "ark_agy_subagent", "call_id": agyToolKey(testAgyParent, 5),
			"conversation_id": testAgyChild1, "role": "Epoch Worker", "type_name": "self",
			"status": "completed", "ended_at": at3, "live": true,
		}),
	)
	after := BuildTranscript(TranscriptInput{SessionID: "s_agy_sched", Status: "running", Platform: PlatformAntigravity, Stdout: rows2})
	afterItems := objects(after.Value("items"))
	if bAfter := busyFromItems(afterItems); bAfter.Any() {
		t.Fatalf("after restart + completion busy = %+v, want zero", bAfter)
	}
	subCount := 0
	for _, it := range afterItems {
		if it.Value("type") == "tool" && strOr(it.Value("name")) == "invoke_subagent" {
			subCount++
		}
	}
	if subCount != 1 {
		t.Fatalf("expected epoch-less ark_agy_subagent to match existing invoke_subagent without duplicating; got %d items", subCount)
	}

	// 3. ACP waiting session (meta status="running", turn_state="waiting", active_prompt_id=0)
	// must NOT be treated as live-turn alive by antigravityProcessAlive.
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_acp_wait",
		Folder: t.TempDir(),
		proc:   &process{}, // non-nil stub
		Meta: pyjson.NewObject(
			"id", "s_acp_wait", "platform", PlatformAntigravity,
			"status", "running", "turn_state", "waiting", "stream_input", true,
			"antigravity_acp", pyjson.NewObject("phase", "ready", "session_id", testAgyParent, "active_prompt_id", int64(0)),
		),
	}
	if alive, _ := m.antigravityProcessAlive(s); alive {
		t.Fatal("ACP session waiting between turns (active_prompt_id=0, turn_state=waiting) must not be reported alive")
	}
}
