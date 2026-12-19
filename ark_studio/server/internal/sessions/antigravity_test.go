// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

// fakeAgy is a headless Antigravity CLI (agy -p) for the session tests: it
// reports its argv and the file-storage variable, and prints stream-json
// events the way agy 1.5.20 does.
//
//	"no auth"      the sign-in prompt of print mode, then an ERROR result
//	"quota"        an ERROR result with a Gemini API error
//	"tool"         a tool step before the answer
//	"mid error"    an API error after the model worked (ERROR result with usage)
//	--conversation gone-...   "conversation not found"
func fakeAgy() {
	in, _ := io.ReadAll(os.Stdin)
	prompt := ""
	conv := "6a1d0c55-2f47-4b8e-9f0e-000000000001"
	resumed := ""
	for i, a := range os.Args {
		if (a == "-p" || a == "--print" || a == "--prompt") && i+1 < len(os.Args) {
			prompt = os.Args[i+1]
		}
		if a == "--conversation" && i+1 < len(os.Args) {
			resumed = os.Args[i+1]
		}
	}
	if path := os.Getenv("ARK_FAKE_ARGS_FILE"); path != "" {
		b, _ := json.Marshal(map[string]any{"args": os.Args[1:], "stdin": string(in),
			"file_token": os.Getenv("AGY_CLI_FORCE_FILE_TOKEN_STORAGE"), "key": os.Getenv("GEMINI_API_KEY")})
		_ = os.WriteFile(path+".tmp", b, 0o644)
		_ = os.Rename(path+".tmp", path)
	}
	emit := func(v map[string]any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	usage := func(n int) map[string]any {
		return map[string]any{"input_tokens": n, "output_tokens": 2, "thinking_tokens": 1, "cache_read_tokens": 0, "total_tokens": n + 2}
	}
	fail := func(id, msg string) {
		emit(map[string]any{"event": "result", "result": map[string]any{"conversation_id": id, "status": "ERROR",
			"response": "", "error": msg, "num_turns": 0, "usage": usage(0)}})
		os.Exit(1)
	}
	if strings.Contains(prompt, "no auth") {
		fmt.Fprintln(os.Stderr, "Authentication required. Please visit the URL to log in:")
		fmt.Fprintln(os.Stderr, "  https://accounts.google.com/o/oauth2/auth?access_type=offline&client_id=x&state=y")
		fmt.Fprintln(os.Stderr, "Waiting for authentication (timeout 60s)...")
		fmt.Fprintln(os.Stderr, "Or, paste the authorization code here and press Enter:")
		fmt.Fprintln(os.Stderr, "error: authentication failed or timed out")
		fail("", "authentication failed or timed out")
	}
	if resumed != "" {
		if strings.HasPrefix(resumed, "gone-") {
			fmt.Fprintf(os.Stderr, "error: conversation %q not found\n", resumed)
			fail(resumed, fmt.Sprintf("conversation %q not found", resumed))
		}
		conv = resumed
	}
	step := func(i int, typ, state string, extra map[string]any) {
		st := map[string]any{"conversation_id": conv, "step_index": i, "state": state, "step_type": typ}
		for k, v := range extra {
			st[k] = v
		}
		emit(map[string]any{"event": "step_update", "step_update": st})
	}
	emit(map[string]any{"event": "init", "conversation_id": conv,
		"init": map[string]any{"cwd": ".", "tools": []string{"run_command"}, "permission_mode": "request-review"}})
	step(0, "user_input", "DONE", nil)
	last := fakeLastLine(prompt)
	if strings.Contains(last, "quota") {
		fmt.Fprintln(os.Stderr, "error: agent executor error: generating and executing: Error 429, Message: Resource has been exhausted (e.g. check quota)., Status: RESOURCE_EXHAUSTED, Details: []")
		fail(conv, "agent executor error: generating and executing: Error 429, Message: Resource has been exhausted (e.g. check quota)., Status: RESOURCE_EXHAUSTED, Details: []")
	}
	if strings.Contains(last, "mid error") {
		// agy 1.5.21: an API error after the model already worked.
		step(1, "agent_response", "DONE", map[string]any{"usage": usage(50)})
		step(2, "error_message", "DONE", nil)
		fmt.Fprintln(os.Stderr, "error: NOT_FOUND (code 404): Requested entity was not found.")
		emit(map[string]any{"event": "result", "result": map[string]any{"conversation_id": conv, "status": "ERROR",
			"response": "", "error": "NOT_FOUND (code 404): Requested entity was not found.", "num_turns": 1, "usage": usage(50)}})
		os.Exit(3)
	}
	if strings.Contains(last, "tool") {
		step(1, "tool", "ACTIVE", map[string]any{"tool_name": "run_command",
			"tool_info": map[string]any{"name": "run_command", "parameters": map[string]any{"CommandLine": "ls"}}})
		step(1, "tool", "DONE", map[string]any{"tool_name": "run_command",
			"tool_info": map[string]any{"name": "run_command", "parameters": map[string]any{"CommandLine": "ls"}, "output": "a.txt\n"}})
	}
	step(2, "agent_response", "ACTIVE", map[string]any{"text_delta": "agy "})
	step(2, "agent_response", "DONE", map[string]any{"text_delta": "echo: " + last, "usage": usage(10)})
	emit(map[string]any{"event": "result", "result": map[string]any{"conversation_id": conv, "status": "SUCCESS",
		"response": "agy echo: " + last, "num_turns": 1, "usage": usage(10)}})
}

type agyReport struct {
	Args      []string `json:"args"`
	Stdin     string   `json:"stdin"`
	FileToken string   `json:"file_token"`
	Key       string   `json:"key"`
}

func agyManager(t *testing.T) (*Manager, string) {
	t.Helper()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Relay = false
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", PlatformAntigravity, "label", "Antigravity CLI", "available", true,
		"command", []any{exe, "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false,
		"efforts", []any{"low", "medium", "high", "xhigh", "max"},
		"permission_modes", []any{"read_only", "plan", "full_access"})}
	report := filepath.Join(t.TempDir(), "report.json")
	t.Setenv("ARK_FAKE_AGY", "1")
	t.Setenv("ARK_FAKE_ARGS_FILE", report)
	t.Setenv("AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "")
	old := antigravityServerFileToken
	antigravityServerFileToken = func() bool { return false }
	t.Cleanup(func() { antigravityServerFileToken = old; killAll(m) })
	return m, report
}

func readAgyReport(t *testing.T, path string) agyReport {
	t.Helper()
	var r agyReport
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	return r
}

func TestAntigravityArgv(t *testing.T) {
	base := []string{"agy", "-p", "hi"}
	cases := []struct {
		name          string
		argv          []string
		model, effort string
		access        string
		acct          agyAccount
		want          string
	}{
		{"read only pins the default mode", base, "", "", "read_only", agyAccount{},
			`agy --output-format stream-json --settings {"agentMode":"","toolPermission":"request-review"} -p hi`},
		{"plan", base, "gemini-3.8-flash", "high", "plan", agyAccount{},
			`agy --output-format stream-json --model gemini-3.8-flash --effort high --mode plan --settings {"agentMode":"","toolPermission":"request-review"} -p hi`},
		{"full access, effort in the slug", base, "gemini-3.8-flash-medium", "high", "full_access", agyAccount{},
			`agy --output-format stream-json --model gemini-3.8-flash-medium --dangerously-skip-permissions -p hi`},
		{"api-key account", base, "", "low", "full_access", agyAccount{settings: map[string]any{"modelProvider": "gemini"}},
			`agy --output-format stream-json --effort low --dangerously-skip-permissions --settings {"modelProvider":"gemini"} -p hi`},
		{"sign-in account", base, "", "", "read_only", agyAccount{geminiDir: "/acc/ma_1"},
			`agy --gemini_dir=/acc/ma_1 --output-format stream-json --settings {"agentMode":"","toolPermission":"request-review"} -p hi`},
		{"own mode kept", []string{"agy", "--mode", "accept-edits", "-p", "hi"}, "", "", "read_only", agyAccount{},
			`agy --output-format stream-json --mode accept-edits -p hi`},
		{"own settings kept", []string{"agy", "--settings", "{}", "--output-format", "json", "-p", "hi"}, "", "", "plan", agyAccount{},
			`agy --settings {} --output-format json -p hi`},
		{"not headless", []string{"agy"}, "m", "", "full_access", agyAccount{}, `agy`},
	}
	for _, c := range cases {
		got := strings.Join(antigravityArgv(c.argv, c.model, c.effort, c.access, nil, c.acct), " ")
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	dirs := []string{"/a", "/b", "/c", "/d", "/e", "/f"}
	got := antigravityArgv(base, "", "", "full_access", dirs, agyAccount{})
	if n := strings.Count(strings.Join(got, " "), "--add-dir"); n != antigravityMaxAddDirs {
		t.Errorf("add-dir count %d: %q", n, got)
	}
}

func TestAntigravityAccount(t *testing.T) {
	if a := antigravityAccount(nil); a.geminiDir != "" || a.settings != nil {
		t.Errorf("no account: %+v", a)
	}
	sub := &modelaccounts.Launch{Harness: modelaccounts.HarnessAntigravity, Subscription: true, ConfigDir: "/acc/x"}
	if a := antigravityAccount(sub); a.geminiDir != "/acc/x" || a.settings != nil {
		t.Errorf("sign-in account: %+v", a)
	}
	key := &modelaccounts.Launch{Harness: modelaccounts.HarnessAntigravity, Method: modelaccounts.MethodAPIKey}
	if a := antigravityAccount(key); a.geminiDir != "" || a.settings["modelProvider"] != "gemini" {
		t.Errorf("key account: %+v", a)
	}
	other := &modelaccounts.Launch{Harness: modelaccounts.HarnessCodex, Subscription: true, ConfigDir: "/c"}
	if a := antigravityAccount(other); a.geminiDir != "" {
		t.Errorf("codex account: %+v", a)
	}
}

func TestAntigravityStderrKind(t *testing.T) {
	cases := map[string]string{
		"Authentication required. Please visit the URL to log in:":       "signin",
		"  https://accounts.google.com/o/oauth2/auth?client_id=x":        "drop",
		"Waiting for authentication (timeout 60s)...":                    "drop",
		"Or, paste the authorization code here and press Enter:":         "drop",
		"error: authentication failed or timed out":                      "signin",
		`AGY_ERROR: {"short_error":"x"}`:                                 "drop",
		`error: conversation "abc" not found`:                            "error",
		"warning: ignoring unsupported stream input message event \"x\"": "warning",
		"": "drop",
	}
	for line, want := range cases {
		if got := antigravityStderrKind(line); got != want {
			t.Errorf("%q: %s, want %s", line, got, want)
		}
	}
	if got := antigravityErrorText("error: agent executor error: generating and executing: Error 400, Message: API key not valid. Please pass a valid API key., Status: INVALID_ARGUMENT, Details: []"); got != "Gemini API error 400 (INVALID_ARGUMENT): API key not valid. Please pass a valid API key." {
		t.Errorf("api error text: %q", got)
	}
	if got := antigravityErrorText("authentication failed or timed out"); got != antigravitySignInHint {
		t.Errorf("sign-in text: %q", got)
	}
}

func TestAntigravityTurnEnd(t *testing.T) {
	code := func(n int) *int { return &n }
	cases := []struct {
		turn antigravityTurn
		code *int
		want string
	}{
		{antigravityTurn{outcome: "done"}, code(0), ""},
		{antigravityTurn{outcome: "error", reason: "boom"}, code(0), "boom"},
		{antigravityTurn{lastErr: "bad flag"}, code(2), "bad flag"},
		{antigravityTurn{}, code(130), "interrupted (exit code 130)"},
		{antigravityTurn{}, code(1), ""},
	}
	for _, c := range cases {
		if got := c.turn.failure(c.code); got != c.want {
			t.Errorf("%+v: %q, want %q", c.turn, got, c.want)
		}
	}
	for status, want := range map[string]string{"SUCCESS": "done", "CANCELED": "error", "ERROR": "error"} {
		if got, _ := antigravityResult(pyjson.NewObject("status", status, "error", "x")); got != want {
			t.Errorf("%s: %s", status, got)
		}
	}
}

func TestAntigravityTranscriptTools(t *testing.T) {
	items := transcriptItems(t, PlatformAntigravity, fixtureRows(t, "antigravity_stream_tools.jsonl"), nil)
	assertClean(t, items)
	var kinds []string
	for _, it := range items {
		kinds = append(kinds, strOr(it.Value("type"))+":"+strOr(or(it.Value("level"), or(it.Value("role"), it.Value("name")))))
	}
	want := "message:assistant tool:run_command tool:write_to_file message:assistant"
	if got := strings.Join(kinds, " "); got != want {
		t.Fatalf("blocks:\n %s\nwant %s", got, want)
	}
	if txt := strOr(items[0].Value("text")); txt != "我先运行一个命令。\n" {
		t.Errorf("first message: %q", txt)
	}
	tools := byType(items, "tool")
	if strOr(toolInput(tools[0]).Value("CommandLine")) != "echo hello_headless_demo" || tools[0].Value("status") != "ok" ||
		strings.TrimSpace(strOr(tools[0].Value("output"))) != "hello_headless_demo" {
		t.Errorf("run_command: %v", tools[0])
	}
	if tools[1].Value("status") != "error" || !strings.Contains(strOr(tools[1].Value("output")), "needs approval") {
		t.Errorf("refused tool: %v", tools[1])
	}
	got := BuildTranscript(TranscriptInput{SessionID: "s_a", Status: "stopped", Platform: PlatformAntigravity,
		Stdout: fixtureRows(t, "antigravity_stream_tools.jsonl")})
	usage := got.Value("usage").(*pyjson.Object)
	// The result's numbers only (the steps' usage is part of them).
	if usage.Value("source") != "reported" || usage.Value("total_tokens") != int64(11007) ||
		usage.Value("cache_read_input_tokens") != int64(8113) || usage.Value("input_tokens") != int64(10418) {
		t.Errorf("usage: %v", usage)
	}
}

func TestAntigravityTranscriptAPIError(t *testing.T) {
	got := BuildTranscript(TranscriptInput{SessionID: "s_a", Status: "errored", Platform: PlatformAntigravity,
		Stdout: fixtureRows(t, "antigravity_api_error.jsonl"), Stderr: fixtureRows(t, "antigravity_api_error_stderr.txt")})
	items := objects(got.Value("items"))
	assertClean(t, items)
	// Recorded with agy 1.5.20 and an invalid key: the error shows once,
	// shortened to the API's message; AGY_ERROR is dropped.
	if len(items) != 1 || items[0].Value("type") != "error" ||
		strOr(items[0].Value("text")) != "Gemini API error 400 (INVALID_ARGUMENT): API key not valid. Please pass a valid API key." {
		var dump []string
		for _, it := range items {
			dump = append(dump, strOr(it.Value("type"))+": "+strOr(it.Value("text")))
		}
		t.Fatalf("items:\n%s", strings.Join(dump, "\n"))
	}
}

func TestAntigravityTranscriptPlainText(t *testing.T) {
	// A slash command agy answers itself prints text, not events.
	rows := []*pyjson.Object{pyjson.NewObject("t", "2026-11-30T10:00:00+00:00", "line", "Current model: Gemini 3.8 Flash (High)")}
	items := transcriptItems(t, PlatformAntigravity, rows, nil)
	if len(items) != 1 || items[0].Value("role") != "assistant" || !strings.Contains(strOr(items[0].Value("text")), "Gemini 3.8 Flash") {
		t.Fatalf("items: %v", items)
	}
}

func TestAntigravitySessionTurns(t *testing.T) {
	m, report := agyManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "hello there", "model", "gemini-3.8-flash",
		"effort", "high", "access_mode", "full_access"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return !m.IsActive(s) })
	r := readAgyReport(t, report)
	if argAfter(r.Args, "--output-format") != "stream-json" || argAfter(r.Args, "--model") != "gemini-3.8-flash" ||
		argAfter(r.Args, "--effort") != "high" || !contains(r.Args, "--dangerously-skip-permissions") ||
		argAfter(r.Args, "--conversation") != "" || r.FileToken != "" {
		t.Fatalf("first run: %q file=%q", r.Args, r.FileToken)
	}
	if native := strOr(metaOf(m, s, "native_session_id")); native != "6a1d0c55-2f47-4b8e-9f0e-000000000001" {
		t.Fatalf("native id %q", native)
	}
	if f := finishByID(m, s.ID); f.Outcome != "done" {
		t.Fatalf("first finish: %+v", f)
	}
	// The next message continues the conversation: only the new text goes.
	if _, err := m.ContinueSession(nil, s.ID, "now run a tool", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second turn", func() bool { return !m.IsActive(s) })
	r = readAgyReport(t, report)
	if argAfter(r.Args, "--conversation") != "6a1d0c55-2f47-4b8e-9f0e-000000000001" || argAfter(r.Args, "-p") != "now run a tool" {
		t.Fatalf("second run: %q", r.Args)
	}
	tr, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, it := range objects(tr.Value("items")) {
		texts = append(texts, strOr(it.Value("type"))+"/"+strOr(or(it.Value("role"), it.Value("name")))+": "+strOr(it.Value("text")))
	}
	want := "message/user: hello there | message/assistant: agy echo: hello there | message/user: now run a tool | " +
		"tool/run_command:  | message/assistant: agy echo: now run a tool"
	if got := strings.Join(texts, " | "); got != want {
		t.Fatalf("transcript:\n %s\nwant %s", got, want)
	}
	usage := tr.Value("usage").(*pyjson.Object)
	if usage.Value("total_tokens") != int64(24) {
		t.Errorf("usage over two turns: %v", usage)
	}
	// A failed turn: the result's message is the reason, shortened.
	if _, err := m.ContinueSession(nil, s.ID, "use up the quota", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failed turn", func() bool { return !m.IsActive(s) })
	wantErr := "Gemini API error 429 (RESOURCE_EXHAUSTED): Resource has been exhausted (e.g. check quota)."
	if f := finishByID(m, s.ID); f.Outcome != "error" || f.Reason != wantErr {
		t.Fatalf("failed finish: %+v", f)
	}
	tr, _ = m.Transcript(s.ID)
	if errs := byType(objects(tr.Value("items")), "error"); len(errs) != 1 || strOr(errs[0].Value("text")) != wantErr {
		t.Fatalf("errors shown: %v", errs)
	}
	// The conversation id survives a failed turn.
	if native := strOr(metaOf(m, s, "native_session_id")); native != "6a1d0c55-2f47-4b8e-9f0e-000000000001" {
		t.Fatalf("native id after a failed turn %q", native)
	}
}

func TestAntigravityReadOnlyAndFileToken(t *testing.T) {
	m, report := agyManager(t)
	antigravityServerFileToken = func() bool { return true }
	s, err := m.Start(nil, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "look around", "model", "gemini-3.8-flash-low",
		"effort", "high"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "run", func() bool { return !m.IsActive(s) })
	r := readAgyReport(t, report)
	if contains(r.Args, "--dangerously-skip-permissions") || contains(r.Args, "--mode") || argAfter(r.Args, "--effort") != "" ||
		argAfter(r.Args, "--settings") != `{"agentMode":"","toolPermission":"request-review"}` {
		t.Fatalf("read-only run: %q", r.Args)
	}
	if r.FileToken != "1" {
		t.Fatalf("file token storage not forced for a file sign-in: %q", r.FileToken)
	}
}

func TestAntigravitySignInFailure(t *testing.T) {
	m, report := agyManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "no auth here"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "run", func() bool { return !m.IsActive(s) })
	readAgyReport(t, report)
	f := finishByID(m, s.ID)
	if f.Outcome != "error" || f.Reason != antigravitySignInHint {
		t.Fatalf("finish: %+v", f)
	}
	tr, _ := m.Transcript(s.ID)
	items := objects(tr.Value("items"))
	errs := byType(items, "error")
	if len(errs) != 1 || strOr(errs[0].Value("text")) != antigravitySignInHint || len(byType(items, "notice")) != 0 {
		t.Fatalf("items: %v", items)
	}
	for _, it := range items {
		if strings.Contains(strOr(it.Value("text")), "accounts.google.com") {
			t.Fatalf("sign-in link shown: %v", it)
		}
	}
	if native := metaOf(m, s, "native_session_id"); native != nil {
		t.Fatalf("id kept after a failed first turn: %v", native)
	}
}

func TestAntigravityConversationGone(t *testing.T) {
	m, report := agyManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "first"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn", func() bool { return !m.IsActive(s) })
	readAgyReport(t, report)
	m.mu.Lock()
	s.Meta.Set("native_session_id", "gone-7f3e9c1a")
	m.mu.Unlock()
	if _, err := m.ContinueSession(nil, s.ID, "second", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second turn", func() bool { return !m.IsActive(s) })
	if r := readAgyReport(t, report); argAfter(r.Args, "--conversation") != "gone-7f3e9c1a" {
		t.Fatalf("second run: %q", r.Args)
	}
	if native := metaOf(m, s, "native_session_id"); native != nil {
		t.Fatalf("a missing conversation is kept: %v", native)
	}
	// The next message starts a new conversation with the earlier output.
	if _, err := m.ContinueSession(nil, s.ID, "third", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "third turn", func() bool { return !m.IsActive(s) })
	r := readAgyReport(t, report)
	if argAfter(r.Args, "--conversation") != "" || !strings.Contains(argAfter(r.Args, "-p"), "third") {
		t.Fatalf("third run: %q", r.Args)
	}
	if strOr(metaOf(m, s, "native_session_id")) == "" {
		t.Fatal("no id after a successful turn")
	}
}

func TestAntigravityAccountSessions(t *testing.T) {
	m, report := agyManager(t)
	h := &Hooks{ModelAccount: func(actor, platform, id string, isolated bool) (*modelaccounts.Launch, error) {
		if id == "ma_a9e000001" {
			return &modelaccounts.Launch{ID: id, Label: "Google", Harness: platform, Method: modelaccounts.MethodSubscription,
				Subscription: true, ConfigDir: "/acc/ma_a9e000001", Env: [][2]string{{"AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "1"}}}, nil
		}
		return &modelaccounts.Launch{ID: id, Label: "Key", Harness: platform, Method: modelaccounts.MethodAPIKey,
			Env: [][2]string{{"GEMINI_API_KEY", "AIzaTestOnly"}}}, nil
	}}
	s, err := m.Start(h, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "hi", "access_mode", "full_access",
		"model_account", "ma_a9e000001"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sign-in account", func() bool { return !m.IsActive(s) })
	r := readAgyReport(t, report)
	if !contains(r.Args, "--gemini_dir=/acc/ma_a9e000001") || r.FileToken != "1" || argAfter(r.Args, "--settings") != "" {
		t.Fatalf("sign-in account run: %q file=%q", r.Args, r.FileToken)
	}
	s, err = m.Start(h, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "hi", "access_mode", "full_access",
		"model_account", "ma_a9e000002"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "key account", func() bool { return !m.IsActive(s) })
	r = readAgyReport(t, report)
	if argAfter(r.Args, "--settings") != `{"modelProvider":"gemini"}` || r.Key != "AIzaTestOnly" ||
		strings.Contains(strings.Join(r.Args, " "), "--gemini_dir") {
		t.Fatalf("key account run: %q key=%q", r.Args, r.Key)
	}
}

func TestAntigravityToolOutputHeader(t *testing.T) {
	// agy 1.5.21: a header before the output; a failed command has only its
	// exit code, no error object.
	cases := []struct {
		output string
		want   string
		failed bool
	}{
		{"Created At: 2026-12-01T20:36:55+08:00\nCompleted At: 2026-12-01T20:36:56+08:00\nCommand exited with code 1.\n\nCommand output:\nHTTPError 422\n",
			"HTTPError 422\nexit code 1", true},
		{"Created At: 2026-12-01T20:36:55+08:00\nCompleted At: 2026-12-01T20:36:56+08:00\nCommand exited with code 0.\n\nCommand output:\nok\n", "ok", false},
		{"Created At: 2026-12-01T20:38:35+08:00\nCompleted At: 2026-12-01T20:38:41+08:00\nOK", "OK", false},
		{"Command exited with code 2.\n", "exit code 2", true},
		{"hello_headless_demo\r\n", "hello_headless_demo", false}, // agy 1.5.20
	}
	for _, c := range cases {
		got, failed := agyToolOutput(pyjson.NewObject("name", "run_command", "output", c.output))
		if strings.TrimSpace(got) != c.want || failed != c.failed {
			t.Errorf("%q: %q %v, want %q %v", c.output, got, failed, c.want, c.failed)
		}
	}
}

func TestAntigravityResumedUsage(t *testing.T) {
	// agy 1.5.21: a turn run with --conversation reports the usage of the
	// whole conversation; ARK counts what each turn adds.
	conv := "bd270905-0000-4000-8000-000000000001"
	line := func(v map[string]any) *pyjson.Object {
		b, _ := json.Marshal(v)
		return pyjson.NewObject("t", "2026-12-01T13:00:00+00:00", "line", string(b))
	}
	result := func(id string, in, out, cache int) *pyjson.Object {
		return line(map[string]any{"event": "result", "result": map[string]any{"conversation_id": id, "status": "SUCCESS", "response": "ok",
			"usage": map[string]any{"input_tokens": in, "output_tokens": out, "thinking_tokens": 0, "cache_read_tokens": cache, "total_tokens": in + out}}})
	}
	init := func(id string) *pyjson.Object {
		return line(map[string]any{"event": "init", "conversation_id": id, "init": map[string]any{}})
	}
	rows := []*pyjson.Object{init(conv), result(conv, 24839, 1744, 57416),
		init(conv), result(conv, 69701, 11598, 557765),
		init(conv), result(conv, 143942, 19326, 930819),
		init("other"), result("other", 100, 10, 0)}
	got := BuildTranscript(TranscriptInput{SessionID: "s_a", Status: "stopped", Platform: PlatformAntigravity, Stdout: rows})
	usage := got.Value("usage").(*pyjson.Object)
	if usage.Value("input_tokens") != int64(143942+100) || usage.Value("output_tokens") != int64(19326+10) ||
		usage.Value("total_tokens") != int64(163268+110) || usage.Value("cache_read_input_tokens") != int64(930819) {
		t.Errorf("usage: %v", usage)
	}
}

func TestAntigravityFailedTurnContinues(t *testing.T) {
	// A turn that failed after the model worked keeps its conversation: the
	// next message continues it (agy keeps the conversation), so the work
	// before the error is not lost.
	m, report := agyManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", PlatformAntigravity, "prompt", "mid error please", "access_mode", "full_access"),
		"http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "failed turn", func() bool { return !m.IsActive(s) })
	readAgyReport(t, report)
	if f := finishByID(m, s.ID); f.Outcome != "error" || !strings.Contains(f.Reason, "NOT_FOUND") {
		t.Fatalf("finish: %+v", f)
	}
	if native := strOr(metaOf(m, s, "native_session_id")); native != "6a1d0c55-2f47-4b8e-9f0e-000000000001" {
		t.Fatalf("native id after a failed turn that ran: %q", native)
	}
	if _, err := m.ContinueSession(nil, s.ID, "go on", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second turn", func() bool { return !m.IsActive(s) })
	if r := readAgyReport(t, report); argAfter(r.Args, "--conversation") != "6a1d0c55-2f47-4b8e-9f0e-000000000001" || argAfter(r.Args, "-p") != "go on" {
		t.Fatalf("second run: %q", r.Args)
	}
}

func TestAntigravityRefusedStep(t *testing.T) {
	// agy 1.5.21 in read-only mode: the refused command ends with state ERROR.
	line := func(v string) *pyjson.Object { return pyjson.NewObject("t", "2026-12-01T13:38:53+00:00", "line", v) }
	rows := []*pyjson.Object{
		line(`{"event":"init","conversation_id":"c1","init":{}}`),
		line(`{"event":"step_update","step_update":{"conversation_id":"c1","step_index":5,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"ls -la"}}}}`),
		line(`{"event":"step_update","step_update":{"conversation_id":"c1","step_index":5,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"ls -la"},"error":{"type":"TOOL_ERROR","message":"permission check failed for unsandboxed \"ls -la\": user denied permission to run command"}}}}`),
		line(`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"","num_turns":1,"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12},"denied_actions":[{"action":"command","display_name":"Bash"}]}}`),
	}
	items := transcriptItems(t, PlatformAntigravity, rows, nil)
	tools := byType(items, "tool")
	if len(tools) != 1 || tools[0].Value("status") != "error" || !strings.Contains(strOr(tools[0].Value("output")), "user denied permission") {
		t.Fatalf("refused tool: %v", tools)
	}
}
