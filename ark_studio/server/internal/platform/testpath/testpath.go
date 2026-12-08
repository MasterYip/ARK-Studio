// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Package testpath trims PATH for test binaries.
//
// Every server App probes the agent CLIs (claude, codex, gemini ...) on PATH.
// With a long developer PATH those lookups put hundreds of thousands of
// entries into the test log, which the go command re-checks before it reuses
// a cached result (minutes on Windows), and the results depended on which
// CLIs the machine has installed.  Call Run from TestMain to isolate tools and runtime data.
package testpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// tools are the programs the tests run; their folders stay on PATH.
var tools = []string{"git", "sh", "python3", "python", "node", "ssh", "ffmpeg",
	"powershell", "pwsh", "cmd", "taskkill", "ps", "sleep"}

// use sets PATH to the folders that hold the tools the tests use (and, on
// Windows, PATHEXT to the executable extensions).
func use() {
	var dirs []string
	seen := map[string]bool{}
	for _, tool := range tools {
		p, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		dir := filepath.Dir(p)
		if key := strings.ToLower(dir); !seen[key] {
			seen[key] = true
			dirs = append(dirs, dir)
		}
	}
	os.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	if runtime.GOOS == "windows" {
		os.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	}
}

// Run scopes a server test binary (and any subprocesses it launches) to scratch
// storage. Without the overrides, Org.DefaultPath places each database beside
// the fixture's own project root. GPU storage defaults under ARK_PRIVATE_DIR.
func Run(tests func() int) int {
	private, err := os.MkdirTemp("", "ark-server-test-private-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(private)
	for _, key := range []string{"ARK_ORG_DB", "ARK_GPU_QUEUE_DB", "ARK_GPU_SERVERS_CONFIG"} {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	if err := os.Setenv("ARK_PRIVATE_DIR", private); err != nil {
		panic(err)
	}
	use()
	return tests()
}
