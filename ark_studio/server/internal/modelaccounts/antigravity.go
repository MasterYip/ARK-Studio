// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

// Antigravity CLI accounts (agy 1.5.20).  agy keeps everything in a "gemini
// dir" (~/.gemini by default) that the hidden flag --gemini_dir=<abs>
// replaces; there is no environment variable for it, so an account's folder
// travels as an argument (sessions/antigravity.go) instead of a *_HOME
// variable:
//
//	subscription  a Google sign-in; the folder is the account's gemini dir,
//	              the sign-in the file antigravity-cli/antigravity-oauth-token
//	              in it.  AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1 keeps it there
//	              (without it agy prefers the OS keyring when it is not run
//	              over SSH, which would share one sign-in between folders).
//	              The login terminal runs `agy acp --login --gemini_dir=<dir>`:
//	              it prints a Google link and asks for the code the page shows.
//	api_key       GEMINI_API_KEY plus the setting "modelProvider": "gemini",
//	              passed per run with --settings (never written to a file);
//	              the session keeps the server's gemini dir.
//
// harness.go registers it (no HomeEnv: launchFor and LoginCommand call the
// functions below).  An API-key account's models come from `agy models`.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"

	"arkstudio/go/internal/platform/procx"
	"runtime"
	"strings"
	"time"

	"arkstudio/go/internal/providers"
)

// HarnessAntigravity is Antigravity CLI.
const HarnessAntigravity = providers.AntigravityID

// AntigravityDefaultDir is the server's own gemini dir, relative to home.
const AntigravityDefaultDir = ".gemini"

// AntigravitySignInFiles are what sign-out removes, relative to the folder.
var AntigravitySignInFiles = []string{providers.AntigravityTokenFile}

// antigravityKeyEnvs are removed from an account's sessions: other
// sign-ins that would win, and the file-storage switch the account sets.
var antigravityKeyEnvs = []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE"}

// AntigravityModelProvider is the modelProvider setting of an API-key account.
const AntigravityModelProvider = "gemini"

// AntigravityLoginOf is the sign-in of an account folder (no secret).
func AntigravityLoginOf(dir string) providers.LoginInfo {
	if dir == "" {
		return providers.LoginInfo{State: providers.LoginSignedOut}
	}
	return providers.AntigravityLogin(dir)
}

// AntigravityLaunch fills the launch of an Antigravity account (what launchFor
// does for Codex and Claude Code; proxy settings are added by LaunchFor).
func AntigravityLaunch(l *Launch, root string, a Account, getenv func(string) string) error {
	l.Unset = append(l.Unset, antigravityKeyEnvs...)
	if a.Subscription() {
		dir := AccountDir(root, a)
		if !AntigravityLoginOf(dir).SignedIn() {
			return errf(409, "MODEL_ACCOUNT_SIGNED_OUT",
				"%s is not signed in. An organization admin can sign it in under Settings › Agent providers.", a.Label)
		}
		l.ConfigDir = dir
		l.Env = append(l.Env, [2]string{"AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "1"})
		return nil
	}
	value, err := ResolveAPIKey(a, getenv)
	if err != nil {
		return err
	}
	if value == "" {
		return errf(409, "MODEL_ACCOUNT_KEY_MISSING", "The key variable %s of %s is not set on the server.", a.KeyEnv, a.Label)
	}
	if a.KeyEnv != "" && a.KeyEnv != "GEMINI_API_KEY" {
		l.Unset = append(l.Unset, a.KeyEnv) // passed on under the name agy reads
	}
	l.Env = append(l.Env, [2]string{"GEMINI_API_KEY", value})
	if base := strings.TrimSpace(a.BaseURL); base != "" {
		l.Env = append(l.Env, [2]string{"GOOGLE_GEMINI_BASE_URL", base})
	}
	return nil
}

// AntigravityLoginCommand is the sign-in of an account folder: agy's
// arguments, the environment to add and the variables to remove.
// headless: no graphical session on the server (agy also starts the
// system browser; BROWSER=false keeps a text browser out of the terminal).
func AntigravityLoginCommand(dir string, headless bool) (args, env, unset []string) {
	args = []string{"acp", "--login", "--gemini_dir=" + filepath.Clean(dir)}
	env = []string{"AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1"}
	if headless && runtime.GOOS == "linux" {
		env = append(env, "BROWSER=false")
	}
	return args, env, []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}
}

// headlessServer: a Linux server without a graphical session.
func headlessServer() bool {
	return runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

// agyListTimeout bounds `agy models` (it starts agy's language server).
const agyListTimeout = 40 * time.Second

// AgyModels lists an API-key account's models with `agy models` (the key
// as GEMINI_API_KEY, modelProvider gemini for this run only, the account's
// proxy).  Tests replace it.
var AgyModels = func(key, proxy string, direct bool) ([]ListedModel, string) {
	program := providers.ResolveProgram("agy")
	if program == "" {
		return nil, "agy is not installed on the server."
	}
	ctx, cancel := context.WithTimeout(context.Background(), agyListTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--settings", `{"modelProvider":"gemini"}`, "models")
	procx.HideWindow(cmd)
	unset, extra := proxyEnv(proxy, direct)
	drop := map[string]bool{"GEMINI_API_KEY": true, "GOOGLE_API_KEY": true}
	for _, k := range unset {
		drop[k] = true
	}
	for _, kv := range extra {
		drop[kv[0]] = true
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			env = append(env, kv)
		}
	}
	for _, kv := range extra {
		env = append(env, kv[0]+"="+kv[1])
	}
	cmd.Env = append(env, "GEMINI_API_KEY="+key)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var out []ListedModel
	for _, m := range providers.AntigravityModelLines(stdout.String()) {
		out = append(out, ListedModel{ID: m[0], Label: m[1]})
	}
	if len(out) > 0 {
		return out, ""
	}
	msg := strings.TrimSpace(stderr.String() + "\n" + stdout.String())
	if err != nil && msg == "" {
		msg = err.Error()
	}
	if msg == "" {
		msg = "agy models listed no models."
	}
	return nil, redact(shortText(msg), key)
}
