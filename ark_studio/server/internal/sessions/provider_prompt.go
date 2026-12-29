// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"

	"arkstudio/go/internal/compat/pytext"
)

const crossHarnessChildGuidance = "- Cross-harness child sessions: For long-running, independent, or cross-model subtasks, discover available harnesses/models via ark_providers_list (or GET /api/agent/v1/providers) and spawn an ARK child session via ark_session_spawn (or POST /api/agent/v1/sessions; legacy POST /api/agent-sessions works too, while GET /api/agent-sessions is user-only — use ark_sessions_list or GET /api/agent/v1/sessions to list sessions)."

// providerProfileGuidance returns concise, provider-adapted execution bullets
// composed automatically into the ARK session block (preamble.go) so each
// provider uses its native, ARK-observable sub-agent and background primitives.
func providerProfileGuidance(platform, model, access string) []string {
	p := pytext.Lower(pytext.Strip(platform))
	m := pytext.Lower(pytext.Strip(model))
	_ = access
	switch p {
	case PlatformAntigravity:
		lines := []string{
			"- Provider workflow (Antigravity): Proactively parallelize independent subtasks or backlogged tasks by spawning multiple invoke_subagent calls concurrently (avoid working serially in one thread or using ad-hoc detached shells as makeshift sub-agents); wait for all in-turn sub-agents to report back before ending your turn.",
			"- Use run_command (IsDaemon / WaitMsBeforeAsync) for background commands, schedule for timers (never shell sleep polling), and manage_task / manage_subagents to inspect or clean them up.",
			crossHarnessChildGuidance,
		}
		if strings.Contains(m, "gemini") {
			lines = append(lines, "- Model note (Gemini on Antigravity): Keep status summaries concise and verify edits or test outcomes directly with tools.")
		}
		return lines
	case "gemini":
		return []string{
			"- Provider workflow (Gemini CLI): Proactively parallelize independent research or multi-step subtasks via native sub-agent tools (e.g. codebase_investigator, generalist) instead of serial single-threaded work or hidden subshells, and collect all results before finishing the turn.",
			"- Use run_shell_command with is_background: true for background processes instead of untrackable detached `&` daemons; keep replies concise and verify edits with tools.",
			crossHarnessChildGuidance,
		}
	case "claude":
		return []string{
			"- Provider workflow (Claude Code): Proactively parallelize independent subtasks or backlogged items by issuing concurrent Agent/Task tool calls instead of working serially, and wait for in-turn sub-agents to finish before ending your turn. Run long-lived background commands with Bash (run_in_background: true) or Monitor instead of raw detached `nohup ... &` subshells so ARK tracks their status accurately.",
			crossHarnessChildGuidance,
		}
	case "codex":
		return []string{
			"- Provider workflow (Codex): Proactively spawn parallel sub-agents via spawn_agent whenever multiple independent subtasks or backlogged items can run concurrently instead of working serially; collect and verify their results before ending your turn, avoid orphaned background daemons, and summarize verification results concisely.",
			crossHarnessChildGuidance,
		}
	case "dsh":
		return []string{
			"- Provider workflow (DeepSeek Harness): Proactively parallelize independent subtasks or backlogged work by launching concurrent native subagent calls instead of working serially in a single thread; collect all subagent results before ending your turn and avoid untracked detached background shells.",
			crossHarnessChildGuidance,
		}
	case "opencode":
		return []string{
			"- Provider workflow (OpenCode): Proactively parallelize independent subtasks or backlogged work via native subagent/task calls instead of working serially; collect and verify all results before ending your turn and avoid orphaned background shells.",
			crossHarnessChildGuidance,
		}
	case "":
		return nil
	default:
		return []string{
			"- Provider workflow: Proactively parallelize independent subtasks or backlogged work by spawning native sub-agents concurrently instead of working serially; wait for and verify all in-turn results before ending your turn.",
			crossHarnessChildGuidance,
		}
	}
}
