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

// testHome records the scratch HOME created by Run so per-test helpers can tell
// whether HOME is still the shared process-level scratch directory.
var testHome string

// Home returns the scratch HOME directory established by Run (empty if Run was
// not called).
func Home() string { return testHome }

// unsetKeys are host environment variables cleared by Run so tests never scan
// real host CLI folders, read real provider API keys, or inherit an enclosing
// ARK agent session's wake/session variables.
var unsetKeys = []string{
	"ARK_ORG_DB", "ARK_GPU_QUEUE_DB", "ARK_GPU_SERVERS_CONFIG", "ARK_GPU_PROBE",
	"ARK_SESSION_ID", "ARK_WAKE", "ARK_AGENT_SESSION", "ARK_CODEX_THREAD", "ARK_OWNER_PID",
	"ARK_TOKEN", "ARK_AGENT_TOKEN", "ARK_READ_TOKEN", "ARK_TOKEN_FILE",
	"ARK_URL", "ARK_PROJECT", "ARK_PROJECT_PATH", "ARK_HOST", "ARK_ALLOWED_HOSTS", "ARK_TRUST_PROXY", "ARKT",
	"CLAUDECODE",
	"CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME", "OPENCODE_CONFIG",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME",
	"OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_BASE_URL",
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_BASE_URL",
	"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_CLOUD_PROJECT",
	"OPENROUTER_API_KEY", "DEEPSEEK_API_KEY", "ARK_DEEPSEEK_API_KEY",
	"TENCENTHUB_API_KEY", "DSH_API_KEY", "GROQ_API_KEY", "CURSOR_API_KEY",
}

// Run scopes a server test binary (and any subprocesses it launches) to scratch
// storage and an isolated HOME/XDG profile with external provider CLI probing
// disabled. Without the overrides, Org.DefaultPath places each database beside
// the fixture's own project root, GPU storage defaults under ARK_PRIVATE_DIR,
// and NewApp scans host CLI folders under $HOME.
func Run(tests func() int) int {
	private, err := os.MkdirTemp("", "ark-server-test-private-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(private)
	home, err := os.MkdirTemp("", "ark-server-test-home-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	testHome = home
	for _, key := range unsetKeys {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	for k, v := range map[string]string{
		"ARK_PRIVATE_DIR":             private,
		"ARK_DISABLE_PROVIDER_PROBES": "1",
		"ARK_SQLITE_SYNC_OFF":         "1",
		"ARK_SQLITE_TEMPLATE_CACHE":   "1",
		"HOME":                        home,
		"USERPROFILE":                 home,
		"APPDATA":                     filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":                filepath.Join(home, "AppData", "Local"),
	} {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
	use()
	return tests()
}
