// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessionstart"
)

func TestDSHArgv(t *testing.T) {
	base := []string{"dsh", "headless", "-"}

	// All permission modes: flags always placed after `headless` and before `-`.
	cases := []struct {
		access string
		mode   string
		policy string
		dirs   []string
		wantD  bool
	}{
		{"read_only", "read-only", "", []string{"/taskspace"}, false},
		{"plan", "read-only", "", []string{"/taskspace"}, false},
		{"ask", "workspace-write", "ask", []string{"/taskspace", "/repo"}, true},
		{"accept_edits", "workspace-write", "ask", []string{"/taskspace"}, true},
		{"full_access", "danger-full-access", "never", []string{"/taskspace"}, false},
		{"", "workspace-write", "", []string{"/taskspace"}, true},
	}
	for _, tc := range cases {
		got := dshArgv(base, tc.access, tc.dirs, "")
		if got[0] != "dsh" || got[1] != "headless" || got[len(got)-1] != "-" {
			t.Fatalf("%s: unexpected framing: %q", tc.access, got)
		}
		if !contains(got, "--json") {
			t.Errorf("%s: missing --json: %q", tc.access, got)
		}
		if m := argAfter(got, "--permission-mode"); m != tc.mode {
			t.Errorf("%s: --permission-mode=%q, want %q (%q)", tc.access, m, tc.mode, got)
		}
		if p := argAfter(got, "--approval-policy"); p != tc.policy {
			t.Errorf("%s: --approval-policy=%q, want %q (%q)", tc.access, p, tc.policy, got)
		}
		hasDir := contains(got, "--add-dir")
		if hasDir != tc.wantD {
			t.Errorf("%s: has --add-dir=%v, want %v (%q)", tc.access, hasDir, tc.wantD, got)
		}
		if tc.wantD {
			for _, d := range tc.dirs {
				if !contains(got, d) {
					t.Errorf("%s: missing dir %q in %q", tc.access, d, got)
				}
			}
		}
	}

	// `--profile headless` and `--profile=headless` forms place flags after headless, before `-`.
	prof := dshArgv([]string{"dsh", "--profile", "headless", "-"}, "full_access", nil, "session-abc12345")
	wantProf := "dsh --profile headless --json --permission-mode danger-full-access --approval-policy never --session-id session-abc12345 -"
	if strings.Join(prof, " ") != wantProf {
		t.Fatalf("--profile headless:\n got  %q\n want %q", strings.Join(prof, " "), wantProf)
	}
	profEq := dshArgv([]string{"dsh", "--profile=headless", "-"}, "read_only", nil, "session-abc12345")
	wantProfEq := "dsh --profile=headless --json --permission-mode read-only --session-id session-abc12345 -"
	if strings.Join(profEq, " ") != wantProfEq {
		t.Fatalf("--profile=headless:\n got  %q\n want %q", strings.Join(profEq, " "), wantProfEq)
	}

	// Resume via resumeArgv + dshArgv: no duplicate --session-id, all flags before `-`.
	resumed := resumeArgv(base, "dsh", "session-dsh-1", "")
	if strings.Join(resumed, " ") != "dsh headless --session-id session-dsh-1 -" {
		t.Fatalf("resumeArgv: %q", resumed)
	}
	fullResumed := dshArgv(resumed, "full_access", nil, "session-dsh-1")
	if fullResumed[len(fullResumed)-1] != "-" || strings.Count(strings.Join(fullResumed, " "), "--session-id") != 1 {
		t.Fatalf("resumed dshArgv: %q", fullResumed)
	}

	// User-supplied options are preserved and not duplicated.
	own := []string{"dsh", "headless", "--json", "--permission-mode", "auto", "--approval-policy", "never", "--session-id", "session-own-1", "-"}
	if got := dshArgv(own, "read_only", []string{"/taskspace"}, "session-other-2"); strings.Join(got, " ") != strings.Join(own, " ") {
		t.Errorf("own options modified: %q", got)
	}

	// Deduplicates existing --add-dir and ignores non-absolute paths.
	withDir := dshArgv([]string{"dsh", "headless", "--add-dir", "/taskspace", "-"}, "ask", []string{"/taskspace", "relative/dir", "/repo"}, "")
	if strings.Count(strings.Join(withDir, " "), "/taskspace") != 1 || !contains(withDir, "/repo") || contains(withDir, "relative/dir") {
		t.Errorf("--add-dir dedupe/filter failed: %q", withDir)
	}

	// Arbitrary custom non-headless commands are left untouched.
	custom := []string{"my-custom-dsh-wrapper", "--custom-flag", "arg"}
	if got := dshArgv(custom, "full_access", []string{"/taskspace"}, "session-12345678"); strings.Join(got, " ") != strings.Join(custom, " ") {
		t.Errorf("custom command changed: %q", got)
	}

	// Launcher options (`--patch`, `--patch=`, `--from-default-profile`, `--from-default-profile=`)
	// must stay immediately after `headless`; app flags (`--json`, `--session-id`, etc.) go after them and before `-`/prompt.
	launcherCases := []struct {
		name string
		argv []string
		want string
	}{
		{
			name: "--patch separate",
			argv: []string{"dsh", "headless", "--patch", "./ptc.yml", "-"},
			want: "dsh headless --patch ./ptc.yml --json --permission-mode danger-full-access --approval-policy never --session-id session-abc12345 -",
		},
		{
			name: "--patch=",
			argv: []string{"dsh", "headless", "--patch=./ptc.yml", "-"},
			want: "dsh headless --patch=./ptc.yml --json --permission-mode danger-full-access --approval-policy never --session-id session-abc12345 -",
		},
		{
			name: "--from-default-profile separate",
			argv: []string{"dsh", "headless", "--from-default-profile", "foo", "-"},
			want: "dsh headless --from-default-profile foo --json --permission-mode danger-full-access --approval-policy never --session-id session-abc12345 -",
		},
		{
			name: "--from-default-profile=",
			argv: []string{"dsh", "headless", "--from-default-profile=foo", "-"},
			want: "dsh headless --from-default-profile=foo --json --permission-mode danger-full-access --approval-policy never --session-id session-abc12345 -",
		},
		{
			name: "combined launcher flags with --profile headless",
			argv: []string{"dsh", "--profile", "headless", "--from-default-profile", "foo", "--patch=./ptc.yml", "prompt-arg"},
			want: "dsh --profile headless --from-default-profile foo --patch=./ptc.yml --json --permission-mode danger-full-access --approval-policy never --session-id session-abc12345 prompt-arg",
		},
	}
	for _, tc := range launcherCases {
		got := dshArgv(tc.argv, "full_access", nil, "session-abc12345")
		if strings.Join(got, " ") != tc.want {
			t.Fatalf("%s:\n got  %q\n want %q", tc.name, strings.Join(got, " "), tc.want)
		}
		// resumeArgv must also place --session-id after launcher flags and before `-`/prompt.
		res := resumeArgv(tc.argv, "dsh", "session-abc12345", "")
		resFull := dshArgv(res, "full_access", nil, "session-abc12345")
		if resFull[len(resFull)-1] != tc.argv[len(tc.argv)-1] {
			t.Fatalf("%s resume trailing arg changed: %q", tc.name, resFull)
		}
		idxJSON := indexOf(resFull, "--json")
		idxSess := indexOf(resFull, "--session-id")
		lastArgIdx := len(resFull) - 1
		if idxJSON < 0 || idxSess < 0 || idxJSON >= lastArgIdx || idxSess >= lastArgIdx {
			t.Fatalf("%s resume placement invalid: %q", tc.name, resFull)
		}
		for _, lf := range []string{"--patch", "--patch=./ptc.yml", "--from-default-profile", "--from-default-profile=foo"} {
			if idx := indexOf(resFull, lf); idx >= 0 {
				after := idx
				if lf == "--patch" || lf == "--from-default-profile" {
					after = idx + 1
				}
				if idxJSON <= after || idxSess <= after {
					t.Fatalf("%s: app flags placed before launcher option %q: %q", tc.name, lf, resFull)
				}
			}
		}
	}

	// DSH has no native fork.
	if _, ok := forkArgv(base, "dsh", "session-12345678", "hi"); ok {
		t.Error("DSH should not claim native fork")
	}
}

func TestDSHWritableDirs(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "s1", "workspace")
	wt := filepath.Join(root, "wt")
	task := filepath.Join(root, "tasks", "T-339")
	repo := filepath.Join(root, "repo")
	for _, d := range []string{ws, wt, task, repo} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Working in workspace with no task folder: nothing extra needed.
	if got := dshWritableDirs(ws, ws, nil); len(got) != 0 {
		t.Errorf("in workspace: %q", got)
	}
	// Working in a worktree: session workspace + registered writable dirs.
	got := dshWritableDirs(wt, ws, &sessionstart.Folder{
		Path:     task,
		Writable: []string{task, repo, filepath.Join(root, "missing")},
	})
	wantWS, wantTask, wantRepo := dshPhysicalDir(ws), dshPhysicalDir(task), dshPhysicalDir(repo)
	if len(got) != 3 || got[0] != wantWS || got[1] != wantTask || got[2] != wantRepo {
		t.Fatalf("worktree dirs = %q, want [%q %q %q]", got, wantWS, wantTask, wantRepo)
	}
}

func TestDSHNativeSessionIDFromLine(t *testing.T) {
	cases := []struct {
		line string
		want string
	}{
		{`{"type":"session","sessionId":"session-01abc234-5678-9def","cwd":"/tmp"}`, "session-01abc234-5678-9def"},
		{`{"type":"final","sessionId":"session-dsh-1","reason":{"kind":"completed"},"text":"Done"}`, "session-dsh-1"},
		// Non-session/final events must NOT match sessionId even if present.
		{`{"type":"custom","sessionId":"session-99999999"}`, ""},
		{`{"type":"tool_result","callId":"call_1","sessionId":"session-tool-1234","result":"ok"}`, ""},
		{`{"type":"status","phase":"step_end","sessionId":"session-stat-1234"}`, ""},
		{`{"sessionId":"session-notype-1234"}`, ""},
		{`{"type":"session","sessionId":"short"}`, ""},
		{`{"type":"session","sessionId":"bad id with spaces"}`, ""},
		// Existing formats remain untouched.
		{`{"type":"thread.started","thread_id":"019d5aa7-1111-2222-3333-444444444444"}`, "019d5aa7-1111-2222-3333-444444444444"},
		{`{"type":"init","session_id":"ac861928-2d1b-484d-ba44-fda26c35e438"}`, "ac861928-2d1b-484d-ba44-fda26c35e438"},
	}
	for _, tc := range cases {
		if got := NativeSessionIDFromLine(tc.line); got != tc.want {
			t.Errorf("NativeSessionIDFromLine(%s) = %q, want %q", tc.line, got, tc.want)
		}
	}

	// observeNativeID must skip DSH sessions; only observeDSH on stdout sets native_session_id.
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(m.Root, "s_dsh_obs")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_dsh_obs",
		Folder: folder,
		Meta:   pyjson.NewObject("id", "s_dsh_obs", "platform", "dsh"),
	}
	m.observeNativeID(s, `{"type":"session","sessionId":"session-from-generic-1"}`)
	m.observeNativeID(s, `session id: 019d5aa7-1111-2222-3333-444444444444`)
	m.observeDSH(s, "stderr", `{"type":"session","sessionId":"session-from-stderr-1"}`)
	if got := strOr(s.Meta.Value("native_session_id")); got != "" {
		t.Fatalf("expected empty native_session_id before stdout session event, got %q", got)
	}
	m.observeDSH(s, "stdout", `{"type":"session","sessionId":"session-from-stdout-1","cwd":"/tmp"}`)
	if got := strOr(s.Meta.Value("native_session_id")); got != "session-from-stdout-1" {
		t.Fatalf("native_session_id = %q, want session-from-stdout-1", got)
	}
}

func TestDSHSessionTokenBuckets(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := "s_dsh_buckets"
	folder := filepath.Join(m.Root, id)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	lines := []*pyjson.Object{
		pyjson.NewObject("t", base.Add(5*time.Second).Format(time.RFC3339), "line",
			`{"type":"session","sessionId":"session-dsh-buckets-1","cwd":"/work"}`),
		pyjson.NewObject("t", base.Add(10*time.Second).Format(time.RFC3339), "line",
			`{"type":"text","text":"Working on step 1 with enough text to produce a non-trivial byte estimate if fallback were used."}`),
		pyjson.NewObject("t", base.Add(15*time.Second).Format(time.RFC3339), "line",
			`{"type":"status","phase":"step_end","turn":1,"step":1,"usage":{"inputTokens":200,"outputTokens":50,"cacheReadTokens":80,"totalTokens":250}}`),
		pyjson.NewObject("t", base.Add(25*time.Second).Format(time.RFC3339), "line",
			`{"type":"status","phase":"STEP_END","turn":1,"step":2,"usage":{"inputTokens":300,"outputTokens":40,"cacheReadTokens":120,"totalTokens":340}}`),
		// Bucket 1 (base + 1m .. base + 2m): single step_end without explicit totalTokens (computed from in+out).
		pyjson.NewObject("t", base.Add(75*time.Second).Format(time.RFC3339), "line",
			`{"type":"status","phase":"step_end","turn":1,"step":3,"usage":{"inputTokens":120,"outputTokens":30,"cacheReadTokens":10}}`),
		pyjson.NewObject("t", base.Add(80*time.Second).Format(time.RFC3339), "line",
			`{"type":"final","sessionId":"session-dsh-buckets-1","reason":{"kind":"completed"},"text":"All done."}`),
	}
	var buf strings.Builder
	for _, entry := range lines {
		buf.Write(pyjson.Dumps(entry))
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(folder, "stdout.jsonl"), []byte(buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     id,
		Folder: folder,
		Meta: pyjson.NewObject(
			"id", id,
			"platform", "dsh",
			"created_at", base.Format(time.RFC3339),
			"last_activity_at", base.Add(80*time.Second).Format(time.RFC3339),
		),
	}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()

	buckets := m.SessionTokenBuckets(id, base, time.Minute, 2)
	if len(buckets) != 2 {
		t.Fatalf("len(buckets) = %d, want 2", len(buckets))
	}
	// Bucket 0: exact sum of step 1 (200/50/80/250) + step 2 (300/40/120/340), NOT byte estimates.
	if buckets[0].Input != 500 || buckets[0].Output != 90 || buckets[0].CacheRead != 200 || buckets[0].Total != 590 || buckets[0].Events != 2 {
		t.Fatalf("bucket[0] = %+v, want {Input:500 Output:90 CacheRead:200 Total:590 Events:2}", buckets[0])
	}
	// Bucket 1: exact step 3 (120/30/10/150), NOT byte estimate from `final`.
	if buckets[1].Input != 120 || buckets[1].Output != 30 || buckets[1].CacheRead != 10 || buckets[1].Total != 150 || buckets[1].Events != 1 {
		t.Fatalf("bucket[1] = %+v, want {Input:120 Output:30 CacheRead:10 Total:150 Events:1}", buckets[1])
	}
}

func TestDSHFinalOutcomeAndFailure(t *testing.T) {
	okObj := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1",
		"reason", pyjson.NewObject("kind", "completed"), "text", "all good")
	if o, r := dshFinalOutcome(okObj); o != "done" || r != "" {
		t.Errorf("completed: %s %q", o, r)
	}
	okStr := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1", "reason", "end_turn", "text", "Done 1")
	if o, r := dshFinalOutcome(okStr); o != "done" || r != "" {
		t.Errorf("end_turn: %s %q", o, r)
	}
	errObj := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1",
		"reason", pyjson.NewObject("kind", "error", "error", pyjson.NewObject("code", "RATE_LIMIT", "message", "429 too many requests")),
		"text", "")
	if o, r := dshFinalOutcome(errObj); o != "error" || r != "RATE_LIMIT: 429 too many requests" {
		t.Errorf("error reason: %s %q", o, r)
	}
	aborted := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1",
		"reason", pyjson.NewObject("kind", "aborted", "reason", pyjson.NewObject("kind", "user")))
	if o, r := dshFinalOutcome(aborted); o != "error" || r != "interrupted" {
		t.Errorf("aborted: %s %q", o, r)
	}
	nullReason := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1", "reason", nil, "text", "")
	if o, r := dshFinalOutcome(nullReason); o != "error" || r == "" {
		t.Errorf("null reason: %s %q", o, r)
	}
	blocked := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1", "reason", pyjson.NewObject("kind", "blocked"))
	if o, r := dshFinalOutcome(blocked); o != "error" || r != "DSH turn blocked" {
		t.Errorf("blocked: %s %q", o, r)
	}
	maxTok := pyjson.NewObject("type", "final", "sessionId", "session-dsh-1", "reason", pyjson.NewObject("kind", "max-tokens"))
	if o, r := dshFinalOutcome(maxTok); o != "error" || r != "DSH turn reached max tokens" {
		t.Errorf("max-tokens: %s %q", o, r)
	}

	code := func(n int) *int { return &n }
	for _, c := range []struct {
		turn dshTurn
		code *int
		want string
	}{
		{dshTurn{outcome: "done"}, code(0), ""},
		{dshTurn{outcome: "error", reason: "RATE_LIMIT: 429"}, code(1), "RATE_LIMIT: 429"},
		{dshTurn{outcome: "error", reason: "DSH turn blocked"}, code(0), "DSH turn blocked"},
		{dshTurn{lastErr: "session missing"}, code(1), "session missing"},
		{dshTurn{}, code(130), "interrupted (exit code 130)"},
		{dshTurn{}, code(2), ""},
		{dshTurn{lastErr: "x"}, nil, ""},
	} {
		if got := c.turn.failure(c.code); got != c.want {
			t.Errorf("%+v: %q, want %q", c.turn, got, c.want)
		}
	}
}

type dshMockRecord struct {
	Args    []string `json:"args"`
	Stdin   string   `json:"stdin"`
	Wake    string   `json:"wake"`
	PermEnv string   `json:"perm_env"`
}

func writeMockDSHScript(t *testing.T, recordDir string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "mock-dsh.sh")
	body := `#!/bin/sh
set -eu
stdin_content="$(cat)"
seq_file="` + recordDir + `/seq"
n=0
if [ -f "$seq_file" ]; then
  n="$(cat "$seq_file")"
fi
n=$((n + 1))
printf '%s' "$n" > "$seq_file"

# Write structured JSON record via python3 if available, else raw files.
args_file="` + recordDir + `/turn-${n}.args"
stdin_file="` + recordDir + `/turn-${n}.stdin"
env_file="` + recordDir + `/turn-${n}.env"
: > "$args_file"
for a in "$@"; do
  printf '%s\n' "$a" >> "$args_file"
done
printf '%s' "$stdin_content" > "$stdin_file"
printf 'ARK_WAKE=%s\nDSH_PERMISSION_MODE=%s\n' "${ARK_WAKE:-}" "${DSH_PERMISSION_MODE:-}" > "$env_file"

sess_id="session-dsh-1"
prev=""
for a in "$@"; do
  if [ "$prev" = "--session-id" ]; then
    sess_id="$a"
    prev=""
  else
    prev="$a"
  fi
done

case "$stdin_content" in
  *"TRIGGER_MISSING_SESSION"*)
    printf '{"type":"error","message":"session \"%s\" does not exist; omit --session-id to start a new Session"}\n' "$sess_id"
    printf 'dsh: session "%s" does not exist; omit --session-id to start a new Session\n' "$sess_id" >&2
    exit 1
    ;;
  *"TRIGGER_TURN_ERROR"*)
    printf '{"type":"session","sessionId":"%s","cwd":"%s"}\n' "$sess_id" "$(pwd)"
    printf '{"type":"status","phase":"turn_start","turn":1}\n'
    printf '{"type":"final","sessionId":"%s","reason":{"kind":"error","error":{"code":"MODEL_ERROR","message":"upstream 502"}},"text":""}\n' "$sess_id"
    printf 'dsh: MODEL_ERROR: upstream 502\n' >&2
    exit 1
    ;;
  *"TRIGGER_SLOW_TURN"*)
    printf '{"type":"session","sessionId":"%s","cwd":"%s"}\n' "$sess_id" "$(pwd)"
    sleep 0.4
    printf '{"type":"text","text":"Slow turn done"}\n'
    printf '{"type":"final","sessionId":"%s","reason":{"kind":"completed"},"text":"Slow turn done"}\n' "$sess_id"
    exit 0
    ;;
esac

printf '{"type":"session","sessionId":"%s","cwd":"%s"}\n' "$sess_id" "$(pwd)"
printf '{"type":"status","phase":"turn_start","turn":%s}\n' "$n"
printf '{"type":"thinking","text":"Checking turn %s"}\n' "$n"
printf '{"type":"tool_call","callId":"call_%s","tool":"read_file","input":{"path":"README.md"}}\n' "$n"
printf '{"type":"tool_result","callId":"call_%s","status":"completed","result":"ok"}\n' "$n"
printf '{"type":"text","text":"Done %s"}\n' "$n"
printf '{"type":"status","phase":"step_end","turn":%s,"step":1,"usage":{"inputTokens":100,"outputTokens":25,"totalTokens":125,"cacheReadTokens":40}}\n' "$n"
printf '{"type":"status","phase":"turn_end","turn":%s,"reason":{"kind":"completed"}}\n' "$n"
printf '{"type":"final","sessionId":"%s","reason":"end_turn","text":"Done %s"}\n' "$sess_id" "$n"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func readMockDSHTurn(t *testing.T, recordDir string, turn int) dshMockRecord {
	t.Helper()
	prefix := filepath.Join(recordDir, "turn-"+strconv.Itoa(turn))
	rawArgs, err := os.ReadFile(prefix + ".args")
	if err != nil {
		t.Fatal(err)
	}
	rawStdin, err := os.ReadFile(prefix + ".stdin")
	if err != nil {
		t.Fatal(err)
	}
	rawEnv, err := os.ReadFile(prefix + ".env")
	if err != nil {
		t.Fatal(err)
	}
	var rec dshMockRecord
	for _, line := range strings.Split(strings.TrimRight(string(rawArgs), "\n"), "\n") {
		if line != "" {
			rec.Args = append(rec.Args, line)
		}
	}
	rec.Stdin = string(rawStdin)
	for _, line := range strings.Split(string(rawEnv), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			switch k {
			case "ARK_WAKE":
				rec.Wake = v
			case "DSH_PERMISSION_MODE":
				rec.PermEnv = v
			}
		}
	}
	return rec
}

func TestDSHMockCLIEndToEndWakeAndResume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell mock script test runs on POSIX")
	}
	t.Setenv("ARK_DSH_STREAM", "0")
	recordDir := t.TempDir()
	script := writeMockDSHScript(t, recordDir)

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killAll(m) })
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "dsh", "label", "DeepSeek Harness", "available", true,
		"command", []any{script, "headless", "-"},
		"prompt_mode", "stdin", "followup", false,
		"permission_modes", []any{"read_only", "plan", "full_access"},
	)}

	hooks := rulesHooks(testRulesVersion)
	hooks.WakesIdle = func(projectID string) bool { return true }

	// Turn 1: fresh DSH run.
	s, err := m.Start(hooks, pyjson.NewObject(
		"platform", "dsh", "prompt", "Investigate T-0339", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "dsh turn 1", func() bool { return !m.IsActive(s) })

	if st := strOr(metaOf(m, s, "status")); st != "stopped" {
		t.Fatalf("turn 1 status = %q (error=%q), want stopped", st, strOr(metaOf(m, s, "error")))
	}
	if native := strOr(metaOf(m, s, "native_session_id")); native != "session-dsh-1" {
		t.Fatalf("native_session_id = %q, want session-dsh-1", native)
	}
	if !m.Resumable(s) {
		t.Fatal("expected DSH session to be Resumable after Turn 1")
	}
	if f := finishByID(m, s.ID); f.Outcome != "done" {
		t.Fatalf("turn 1 finish = %+v, want done", f)
	}

	r1 := readMockDSHTurn(t, recordDir, 1)
	if r1.Wake != "ark" {
		t.Fatalf("ARK_WAKE = %q, want ark", r1.Wake)
	}
	if r1.PermEnv != "danger-full-access" {
		t.Fatalf("DSH_PERMISSION_MODE = %q, want danger-full-access", r1.PermEnv)
	}
	if r1.Args[0] != "headless" || r1.Args[len(r1.Args)-1] != "-" ||
		!contains(r1.Args, "--json") ||
		argAfter(r1.Args, "--permission-mode") != "danger-full-access" ||
		argAfter(r1.Args, "--approval-policy") != "never" ||
		contains(r1.Args, "--session-id") {
		t.Fatalf("turn 1 args = %q", r1.Args)
	}
	if !strings.Contains(r1.Stdin, "ARK SESSION") || !strings.Contains(r1.Stdin, "ARK_WAKE=ark") ||
		!strings.Contains(r1.Stdin, "CORE RULES (rules "+testRulesVersion+")") ||
		strings.Contains(r1.Stdin, "ARK RULES REMINDER") {
		t.Fatalf("turn 1 stdin unexpected:\n%s", r1.Stdin)
	}

	// Verify Turn 1 transcript: no duplicate "Done 1", tool paired, usage reported.
	tr1, err := m.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	items1 := objects(tr1.Value("items"))
	var assistantTexts []string
	for _, it := range items1 {
		if it.Value("type") == "message" && it.Value("role") == "assistant" {
			assistantTexts = append(assistantTexts, strOr(it.Value("text")))
		}
	}
	if len(assistantTexts) != 1 || assistantTexts[0] != "Done 1" {
		t.Fatalf("turn 1 assistant messages = %q, want [Done 1]", assistantTexts)
	}
	usage1 := tr1.Value("usage").(*pyjson.Object)
	if usage1.Value("source") != "reported" || usage1.Value("total_tokens") != int64(125) {
		t.Fatalf("turn 1 usage = %s", pyjson.Dumps(usage1))
	}

	// Turn 2: simulate sessionnudge waking stopped DSH session on user acceptance / decision.
	nudgeMsg := "ARK UPDATE for ARK session " + s.ID + " (Demo): User accepted T-0339 and answered D-0100: proceed with release."
	if _, err := m.ContinueSession(hooks, s.ID, nudgeMsg, ContinueOptions{Resume: true, Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "dsh turn 2", func() bool { return !m.IsActive(s) })

	if st := strOr(metaOf(m, s, "status")); st != "stopped" {
		t.Fatalf("turn 2 status = %q (error=%q), want stopped", st, strOr(metaOf(m, s, "error")))
	}
	r2 := readMockDSHTurn(t, recordDir, 2)
	if r2.Args[0] != "headless" || r2.Args[len(r2.Args)-1] != "-" ||
		!contains(r2.Args, "--json") ||
		argAfter(r2.Args, "--session-id") != "session-dsh-1" ||
		argAfter(r2.Args, "--permission-mode") != "danger-full-access" ||
		argAfter(r2.Args, "--approval-policy") != "never" {
		t.Fatalf("turn 2 args = %q", r2.Args)
	}
	if !strings.HasPrefix(r2.Stdin, "ARK RULES REMINDER (rules "+testRulesVersion+")") ||
		!strings.Contains(r2.Stdin, nudgeMsg) ||
		strings.Contains(r2.Stdin, "ARK SESSION") {
		t.Fatalf("turn 2 stdin unexpected:\n%s", r2.Stdin)
	}

	// Turn 3: in-turn error via final.reason surfaces cleanly.
	if _, err := m.ContinueSession(hooks, s.ID, "TRIGGER_TURN_ERROR", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "dsh turn 3 error", func() bool { return !m.IsActive(s) })
	if st := strOr(metaOf(m, s, "status")); st != "errored" {
		t.Fatalf("turn 3 status = %q, want errored", st)
	}
	if f := finishByID(m, s.ID); f.Outcome != "error" || f.Reason != "MODEL_ERROR: upstream 502" {
		t.Fatalf("turn 3 finish = %+v, want MODEL_ERROR: upstream 502", f)
	}

	// Turn 4: adoption error clears stale native_session_id so Turn 5 can start fresh.
	if _, err := m.ContinueSession(hooks, s.ID, "TRIGGER_MISSING_SESSION", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "dsh turn 4 missing session", func() bool { return !m.IsActive(s) })
	if native := metaOf(m, s, "native_session_id"); native != nil {
		t.Fatalf("stale native_session_id not cleared: %v", native)
	}
	if f := finishByID(m, s.ID); f.Outcome != "error" || !strings.Contains(f.Reason, "does not exist") {
		t.Fatalf("turn 4 finish = %+v", f)
	}
}

func TestDSHSteerQueueAndPastedMedia(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell mock script test runs on POSIX")
	}
	t.Setenv("ARK_DSH_STREAM", "0")
	recordDir := t.TempDir()
	script := writeMockDSHScript(t, recordDir)

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killAll(m) })
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "dsh", "label", "DeepSeek Harness", "available", true,
		"command", []any{script, "headless", "-"},
		"prompt_mode", "stdin", "followup", false,
		"permission_modes", []any{"read_only", "plan", "full_access"},
	)}

	// Start a slow Turn 1 and queue a steer with a pasted image while it runs.
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "dsh", "prompt", "TRIGGER_SLOW_TURN", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "dsh session running with native id", func() bool {
		return m.IsActive(s) && strOr(metaOf(m, s, "native_session_id")) == "session-dsh-1"
	})
	if _, err := m.Steer(nil, s.ID, "check this screenshot", steerImage()); err != nil {
		t.Fatal(err)
	}
	// Turn 1 finishes -> queue_drain automatically starts Turn 2 with --session-id!
	waitFor(t, "queued steer turn 2 finished", func() bool {
		_, err := os.Stat(filepath.Join(recordDir, "turn-2.stdin"))
		return err == nil && !m.IsActive(s)
	})
	r2 := readMockDSHTurn(t, recordDir, 2)
	if argAfter(r2.Args, "--session-id") != "session-dsh-1" {
		t.Fatalf("drained steer turn 2 did not resume natively: %q", r2.Args)
	}
	if !strings.Contains(r2.Stdin, "check this screenshot") || !strings.Contains(r2.Stdin, "shot.png") {
		t.Fatalf("turn 2 stdin missing steer/media:\n%s", r2.Stdin)
	}
	if n := strings.Count(r2.Stdin, "## Attached context"); n != 1 {
		t.Fatalf("attached context duplicated (%d times) on resumed DSH turn:\n%s", n, r2.Stdin)
	}
}
