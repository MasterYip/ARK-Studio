// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// Claude Code permission-mode flags for sessions ARK launches (T-0515).
// Without an explicit permission flag on argv, Claude Code falls back to
// ~/.claude/settings.json (e.g. defaultMode="auto"), which triggers its safety
// classifier even when the user granted full_access in ARK.
//
//   full_access                     --dangerously-skip-permissions
//                                   (downgraded to --permission-mode acceptEdits
//                                    when running as root without a Linux
//                                    isolation account or IS_SANDBOX=1, because
//                                    Claude Code refuses bypassPermissions as root)
//   accept_edits, workspace_write   --permission-mode acceptEdits
//   plan, read_only                 --permission-mode plan
//
// A command that already chooses its own permission flag
// (--dangerously-skip-permissions, --allow-dangerously-skip-permissions,
// --permission-mode or --permission-mode=...) is left alone.

import (
	"log"
	"os"
	"strings"
)

// claudeGeteuid reports the effective UID of the server process.
// Package variable so tests can mock root (UID 0) cleanly.
var claudeGeteuid = os.Geteuid

// claudeChoosesPermission reports whether argv already carries an explicit
// Claude Code permission flag.
func claudeChoosesPermission(argv []string) bool {
	return hasFlag(argv,
		"--dangerously-skip-permissions",
		"--allow-dangerously-skip-permissions",
		"--permission-mode",
	)
}

// claudeCanBypassPermissions reports whether Claude Code is allowed to run
// with --dangerously-skip-permissions. Claude Code rejects bypassPermissions
// when running directly as root (euid 0) unless IS_SANDBOX=1 is set; when ARK
// wraps the launch under a non-root linuxAccount, the child runs as that user.
func claudeCanBypassPermissions(linuxAccount string, env map[string]string) bool {
	if claudeGeteuid() != 0 {
		return true
	}
	if strings.TrimSpace(linuxAccount) != "" {
		return true
	}
	return strings.TrimSpace(env["IS_SANDBOX"]) == "1"
}

// claudePermissionArgs maps an ARK access_mode onto Claude Code CLI flags.
// The second return value is true when full_access was downgraded to
// acceptEdits because bypassPermissions is unavailable (root without
// linuxAccount or IS_SANDBOX=1).
func claudePermissionArgs(accessMode string, argv []string, canBypass bool) ([]string, bool) {
	if claudeChoosesPermission(argv) {
		return nil, false
	}
	switch strings.ToLower(strings.TrimSpace(accessMode)) {
	case "full_access":
		if canBypass {
			return []string{"--dangerously-skip-permissions"}, false
		}
		return []string{"--permission-mode", "acceptEdits"}, true
	case "accept_edits", "workspace_write":
		return []string{"--permission-mode", "acceptEdits"}, false
	case "plan", "read_only":
		return []string{"--permission-mode", "plan"}, false
	default:
		return nil, false
	}
}

func envSliceToMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			out[k] = v
		}
	}
	return out
}

// claudeArgv injects ARK's model, effort, agent, permission-mode, and system
// prompt arguments into a Claude Code command line before stream-json wrapping.
func claudeArgv(sessionID string, argv []string, model, effort, access, linuxAccount string, env []string, agentFlag []string, preamble, workspace string) []string {
	if len(argv) <= 1 {
		return argv
	}
	var extra []string
	if model != "" && !contains(argv, "--model") {
		extra = append(extra, "--model", model)
	}
	if effort != "" && !contains(argv, "--effort") {
		extra = append(extra, "--effort", effort)
	}
	extra = append(extra, agentFlag...)
	if permArgs, downgraded := claudePermissionArgs(access, argv, claudeCanBypassPermissions(linuxAccount, envSliceToMap(env))); len(permArgs) > 0 {
		if downgraded {
			log.Printf("session %s: claude full_access downgraded from --dangerously-skip-permissions to --permission-mode acceptEdits (running as root without linux_account or IS_SANDBOX=1)", sessionID)
		}
		extra = append(extra, permArgs...)
	}
	if len(extra) > 0 {
		argv = insertAt(argv, 1, extra...)
	}
	if preamble != "" && !contains(argv, "--append-system-prompt") && !contains(argv, "--append-system-prompt-file") {
		argv = append(argv, systemPromptArgs(preamble, workspace)...)
	}
	return argv
}
