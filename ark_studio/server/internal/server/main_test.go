// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/demoagent"
	"arkstudio/go/internal/platform/testpath"
	"arkstudio/go/internal/providers"
	"arkstudio/go/internal/sessions"
)

// isolateTestEnv guarantees HOME / XDG / Windows profile paths are scoped away
// from the real host user profile and external provider CLI/HTTP probing is
// disabled. When TestMain already isolated the process via testpath.Run and
// HOME still points to that scratch directory, isolateTestEnv avoids calling
// t.Setenv so callers may safely use t.Parallel().
func isolateTestEnv(t *testing.T) {
	t.Helper()
	if testpath.Home() != "" && os.Getenv("HOME") == testpath.Home() && os.Getenv(providers.DisableProbesEnv) == "1" {
		return
	}
	t.Setenv(providers.DisableProbesEnv, "1")
	curHome := os.Getenv("HOME")
	if curHome == "" || curHome == testpath.Home() {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
		t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
		t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
		for _, k := range []string{"CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME", "OPENCODE_CONFIG"} {
			t.Setenv(k, "")
		}
	}
}

// TestMain turns the background size measuring off for the route tests
// (it writes into their temporary projects); locsizes_test.go turns it on
// for its own service.  PATH keeps only the tools the tests run (see testpath).
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "session-relay" { // the relay of a relayed session
		os.Exit(sessions.RelayMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "demo-agent" { // the echo preset's agent (providers.EchoCommand)
		os.Exit(demoagent.Main(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if os.Getenv("ARK_FAKE_CLAUDE_STREAM") == "1" { // a session's agent (fakeclaude_test.go)
		fakeClaudeStream()
		return
	}
	for _, a := range os.Args[1:] {
		if a == "fake-claude-stream" {
			fakeClaudeStream()
			return
		}
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-test.") {
		// Guard against accidental recursive test binary invocation.
		os.Exit(3)
	}
	auth.Iterations = 1000
	os.Setenv("ARK_LOCATION_SIZES", "off")
	os.Exit(testpath.Run(m.Run))
}
