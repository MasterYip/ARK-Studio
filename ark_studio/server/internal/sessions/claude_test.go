// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestClaudeChoosesPermission(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want bool
	}{
		{"plain", []string{"claude", "-p", "hi"}, false},
		{"dangerously-skip", []string{"claude", "--dangerously-skip-permissions", "-p", "hi"}, true},
		{"allow-dangerously-skip", []string{"claude", "--allow-dangerously-skip-permissions", "-p", "hi"}, true},
		{"permission-mode separate", []string{"claude", "--permission-mode", "auto", "-p", "hi"}, true},
		{"permission-mode equals", []string{"claude", "--permission-mode=plan", "-p", "hi"}, true},
		{"similar unrelated flag", []string{"claude", "--permission-prompt-tool", "stdio", "-p", "hi"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := claudeChoosesPermission(tc.argv); got != tc.want {
				t.Fatalf("claudeChoosesPermission(%v) = %v, want %v", tc.argv, got, tc.want)
			}
		})
	}
}

func TestClaudeCanBypassPermissions(t *testing.T) {
	orig := claudeGeteuid
	t.Cleanup(func() { claudeGeteuid = orig })

	claudeGeteuid = func() int { return 1000 }
	if !claudeCanBypassPermissions("", nil) {
		t.Fatal("non-root should allow bypass")
	}

	claudeGeteuid = func() int { return 0 }
	if claudeCanBypassPermissions("", nil) {
		t.Fatal("root without linuxAccount or IS_SANDBOX=1 must not allow bypass")
	}
	if claudeCanBypassPermissions("   ", map[string]string{"IS_SANDBOX": "0"}) {
		t.Fatal("root with blank linuxAccount and IS_SANDBOX=0 must not allow bypass")
	}
	if !claudeCanBypassPermissions("alice", nil) {
		t.Fatal("root with linuxAccount should allow bypass")
	}
	if !claudeCanBypassPermissions("", map[string]string{"IS_SANDBOX": "1"}) {
		t.Fatal("root with IS_SANDBOX=1 should allow bypass")
	}
	if !claudeCanBypassPermissions("", map[string]string{"IS_SANDBOX": " 1 "}) {
		t.Fatal("root with trimmed IS_SANDBOX=1 should allow bypass")
	}
}

func TestClaudePermissionArgs(t *testing.T) {
	base := []string{"claude", "-p", "hello"}
	cases := []struct {
		name           string
		access         string
		argv           []string
		canBypass      bool
		wantArgs       []string
		wantDowngraded bool
	}{
		{"full_access bypass allowed", "full_access", base, true, []string{"--dangerously-skip-permissions"}, false},
		{"full_access uppercase trimmed", "  FULL_ACCESS ", base, true, []string{"--dangerously-skip-permissions"}, false},
		{"full_access root downgraded", "full_access", base, false, []string{"--permission-mode", "acceptEdits"}, true},
		{"accept_edits", "accept_edits", base, true, []string{"--permission-mode", "acceptEdits"}, false},
		{"workspace_write", "workspace_write", base, true, []string{"--permission-mode", "acceptEdits"}, false},
		{"plan", "plan", base, true, []string{"--permission-mode", "plan"}, false},
		{"read_only", "read_only", base, true, []string{"--permission-mode", "plan"}, false},
		{"empty", "", base, true, nil, false},
		{"unknown", "ask", base, true, nil, false},
		{"suppressed by dangerously-skip", "full_access", []string{"claude", "--dangerously-skip-permissions", "-p", "hi"}, true, nil, false},
		{"suppressed by allow-dangerously-skip", "full_access", []string{"claude", "--allow-dangerously-skip-permissions", "-p", "hi"}, true, nil, false},
		{"suppressed by permission-mode", "full_access", []string{"claude", "--permission-mode", "auto", "-p", "hi"}, true, nil, false},
		{"suppressed by permission-mode=", "read_only", []string{"claude", "--permission-mode=plan", "-p", "hi"}, true, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, downgraded := claudePermissionArgs(tc.access, tc.argv, tc.canBypass)
			if !reflect.DeepEqual(got, tc.wantArgs) || downgraded != tc.wantDowngraded {
				t.Fatalf("claudePermissionArgs(%q, %v, %v) = (%v, %v), want (%v, %v)",
					tc.access, tc.argv, tc.canBypass, got, downgraded, tc.wantArgs, tc.wantDowngraded)
			}
		})
	}
}

func readFakeClaudeArgs(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read args file %s: %v", path, err)
	}
	var args []string
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatalf("unmarshal args %q: %v", string(raw), err)
	}
	return args
}

func hasFlagPair(args []string, flag, val string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == val {
			return true
		}
	}
	return false
}

func claudeLaunchManager(t *testing.T, command []any) (*Manager, string) {
	t.Helper()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killAll(m) })
	argsFile := filepath.Join(t.TempDir(), "claude-args.json")
	t.Setenv("ARK_FAKE_CLAUDE", "1")
	t.Setenv("ARK_FAKE_ARGS_FILE", argsFile)
	if command == nil {
		exe, _ := os.Executable()
		command = []any{exe, "-p", "{prompt}"}
	}
	m.Presets = []*pyjson.Object{pyjson.NewObject(
		"id", "claude", "label", "Claude Code", "available", true,
		"command", command, "prompt_mode", "arg", "followup", false,
		"permission_modes", []any{"read_only", "plan", "full_access"},
	)}
	return m, argsFile
}

func TestClaudeLaunchPermissionFlagsStreamAndOneShot(t *testing.T) {
	origUID := claudeGeteuid
	t.Cleanup(func() { claudeGeteuid = origUID })
	claudeGeteuid = func() int { return 1000 }

	t.Run("stream full_access", func(t *testing.T) {
		m, argsFile := claudeLaunchManager(t, nil)
		s, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "full_access",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "stream waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
		args := readFakeClaudeArgs(t, argsFile)
		if !contains(args, "--dangerously-skip-permissions") {
			t.Fatalf("expected --dangerously-skip-permissions in %v", args)
		}
		if hasFlag(args, "--permission-mode") {
			t.Fatalf("unexpected --permission-mode in %v", args)
		}
		if !hasFlagPair(args, "--input-format", "stream-json") {
			t.Fatalf("expected stream-json input in %v", args)
		}
		if preview := strOr(metaOf(m, s, "command_preview")); !strings.Contains(preview, "--input-format stream-json") {
			t.Fatalf("command_preview lost --input-format stream-json: %q", preview)
		}
	})

	t.Run("stream read_only", func(t *testing.T) {
		m, argsFile := claudeLaunchManager(t, nil)
		s, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "read_only",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "stream waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
		args := readFakeClaudeArgs(t, argsFile)
		if !hasFlagPair(args, "--permission-mode", "plan") {
			t.Fatalf("expected --permission-mode plan in %v", args)
		}
		if contains(args, "--dangerously-skip-permissions") {
			t.Fatalf("unexpected --dangerously-skip-permissions in %v", args)
		}
	})

	t.Run("stream root full_access downgrades without IS_SANDBOX", func(t *testing.T) {
		claudeGeteuid = func() int { return 0 }
		t.Cleanup(func() { claudeGeteuid = func() int { return 1000 } })
		t.Setenv("IS_SANDBOX", "")
		m, argsFile := claudeLaunchManager(t, nil)
		s, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "full_access",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "stream waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
		args := readFakeClaudeArgs(t, argsFile)
		if !hasFlagPair(args, "--permission-mode", "acceptEdits") {
			t.Fatalf("expected root downgrade to --permission-mode acceptEdits in %v", args)
		}
		if contains(args, "--dangerously-skip-permissions") {
			t.Fatalf("root without IS_SANDBOX must not pass --dangerously-skip-permissions: %v", args)
		}
	})

	t.Run("stream root full_access with IS_SANDBOX=1 allows bypass", func(t *testing.T) {
		claudeGeteuid = func() int { return 0 }
		t.Cleanup(func() { claudeGeteuid = func() int { return 1000 } })
		t.Setenv("IS_SANDBOX", "1")
		m, argsFile := claudeLaunchManager(t, nil)
		s, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "full_access",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "stream waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
		args := readFakeClaudeArgs(t, argsFile)
		if !contains(args, "--dangerously-skip-permissions") {
			t.Fatalf("root with IS_SANDBOX=1 should pass --dangerously-skip-permissions: %v", args)
		}
	})

	t.Run("explicit user permission flag is preserved", func(t *testing.T) {
		exe, _ := os.Executable()
		m, argsFile := claudeLaunchManager(t, []any{exe, "-p", "--permission-mode=auto", "{prompt}"})
		s, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "full_access",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "stream waiting", func() bool { return metaOf(m, s, "turn_state") == "waiting" })
		args := readFakeClaudeArgs(t, argsFile)
		if !contains(args, "--permission-mode=auto") {
			t.Fatalf("expected user --permission-mode=auto in %v", args)
		}
		if contains(args, "--dangerously-skip-permissions") {
			t.Fatalf("must not inject --dangerously-skip-permissions when user chose permission mode: %v", args)
		}
	})

	t.Run("one-shot full_access and read_only", func(t *testing.T) {
		t.Setenv("ARK_CLAUDE_STREAM", "0")
		m, argsFile := claudeLaunchManager(t, nil)
		sFull, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "full_access",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "one-shot full exits", func() bool { return !m.IsActive(sFull) })
		fullArgs := readFakeClaudeArgs(t, argsFile)
		if isStream(sFull) || hasFlag(fullArgs, "--input-format") {
			t.Fatalf("expected one-shot turn, got stream=%v args=%v", isStream(sFull), fullArgs)
		}
		if !contains(fullArgs, "--dangerously-skip-permissions") {
			t.Fatalf("one-shot full_access missing --dangerously-skip-permissions: %v", fullArgs)
		}

		sRO, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "hello", "access_mode", "read_only",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "one-shot ro exits", func() bool { return !m.IsActive(sRO) })
		roArgs := readFakeClaudeArgs(t, argsFile)
		if !hasFlagPair(roArgs, "--permission-mode", "plan") || contains(roArgs, "--dangerously-skip-permissions") {
			t.Fatalf("one-shot read_only args = %v", roArgs)
		}
	})

	t.Run("mid-session access_mode switch recycles waiting Claude stream", func(t *testing.T) {
		m, argsFile := claudeLaunchManager(t, nil)
		s, err := m.Start(nil, pyjson.NewObject(
			"platform", "claude", "prompt", "turn one", "access_mode", "read_only",
		), "http://127.0.0.1:1", "alice")
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "turn 1 waiting", func() bool { return m.IsActive(s) && m.streamTurnState(s) == "waiting" })
		args1 := readFakeClaudeArgs(t, argsFile)
		if !hasFlagPair(args1, "--permission-mode", "plan") {
			t.Fatalf("turn 1 args = %v, want --permission-mode plan", args1)
		}
		if _, err := m.ContinueSession(nil, s.ID, "turn two", ContinueOptions{
			Actor:      "alice",
			Platform:   "claude",
			AccessMode: "full_access",
		}); err != nil {
			t.Fatalf("ContinueSession access_mode change: %v", err)
		}
		waitFor(t, "turn 2 waiting", func() bool {
			return m.IsActive(s) && m.streamTurnState(s) == "waiting" && strOr(metaOf(m, s, "access_mode")) == "full_access"
		})
		args2 := readFakeClaudeArgs(t, argsFile)
		if !contains(args2, "--dangerously-skip-permissions") || !hasFlag(args2, "--resume") {
			t.Fatalf("turn 2 args = %v, want --dangerously-skip-permissions and --resume", args2)
		}
		if hasFlag(args2, "--permission-mode") {
			t.Fatalf("turn 2 should not keep --permission-mode: %v", args2)
		}
	})
}
