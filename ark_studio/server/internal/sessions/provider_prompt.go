package sessions

import (
	"strings"

	"arkstudio/go/internal/compat/pytext"
)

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
			"- Provider workflow (Antigravity): Delegate independent subtasks via invoke_subagent (avoid ad-hoc detached shells as makeshift sub-agents).",
			"- Use run_command (IsDaemon / WaitMsBeforeAsync) for background commands, schedule for timers (never shell sleep polling), and manage_task / manage_subagents to inspect or clean them up.",
		}
		if strings.Contains(m, "gemini") {
			lines = append(lines, "- Model note (Gemini on Antigravity): Keep status summaries concise and verify edits or test outcomes directly with tools.")
		}
		return lines
	case "gemini":
		return []string{
			"- Provider workflow (Gemini CLI): Delegate isolated research or multi-step subtasks via native sub-agent tools (e.g. codebase_investigator, generalist) rather than hidden subshells.",
			"- Use run_shell_command with is_background: true for background processes instead of untrackable detached `&` daemons; keep replies concise and verify edits with tools.",
		}
	case "claude":
		return []string{
			"- Provider workflow (Claude Code): Delegate independent subtasks via Agent/Task and run long-lived background commands with Bash (run_in_background: true) or Monitor instead of raw detached `nohup ... &` subshells so ARK tracks their status accurately.",
		}
	case "codex":
		return []string{
			"- Provider workflow (Codex): Use spawn_agent for parallelizable subtasks when available, avoid orphaned background daemons, and summarize verification results concisely.",
		}
	default:
		return nil
	}
}
