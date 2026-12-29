// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// Single source of truth for classifying sub-agent and background-task tool
// calls across all four providers (Claude Code, Codex, Gemini CLI, Antigravity).
// Kept in lockstep with ark_studio/web/js/session-activity-model.js.

var (
	activityAgentTools = set(
		"task", "agent", // Claude Code
		"spawn_agent",                // Codex
		"subagent", "dispatch_agent", // generic / legacy
		"invoke_subagent", "run_workflow", // Antigravity
		"invoke_agent", "delegate_to_agent", // Gemini CLI generic
		"codebase_investigator", "generalist", "cli_help", "browser_agent", // Gemini CLI built-ins
	)
	geminiSubagentTools = set(
		"invoke_agent", "delegate_to_agent",
		"codebase_investigator", "generalist", "cli_help", "browser_agent",
	)
	activityCommandTool = set(
		"bash", "shell", "command", "exec", "execute", "terminal", "powershell",
		"monitor", "exec_command",
		"run_command", "schedule", // Antigravity
		"run_shell_command", // Gemini CLI
	)
	activityOtherTools = set(
		"killshell", "killbash", "taskstop", "kill_shell", "stop_task", "close_agent", "codex.close_agent",
		"bashoutput", "taskoutput", "bash_output", "task_output",
		"manage_task", "manage_subagents", "job_kill",
		"send_message", "sendmessage", "codex.send_input", "send_input", "codex.resume_agent", "resume_agent",
	)
	killTools = set("killshell", "killbash", "taskstop", "kill_shell", "stop_task", "close_agent", "codex.close_agent", "job_kill")

	// agyDirectBgOutputRe matches Antigravity's actual background-launch tool
	// output (at the beginning of the output, after optional Created/Completed At
	// headers) so quoted text inside read_file or foreground stdout never triggers
	// a false positive.
	agyDirectBgOutputRe = regexp.MustCompile(`(?i)^(?:(?:Created|Completed) At:[^\n]*\n)*Tool is running as a background task with task id:\s*([^\s"'<>]+)`)
	geminiBgPIDsRe      = regexp.MustCompile(`(?im)^Background PIDs:\s*(.+)$`)
)

func hasGeminiBackgroundPIDs(output string) bool {
	m := geminiBgPIDsRe.FindStringSubmatch(output)
	if m == nil {
		return false
	}
	v := strings.TrimSpace(strings.ToLower(m[1]))
	v = strings.Trim(v, "[]()")
	v = strings.TrimSpace(v)
	return v != "" && v != "none" && v != "null" && v != "-"
}

func isSwarmAdd(name string, input *pyjson.Object) bool {
	return name == "swarm" && pytext.Lower(firstString(input, "action", "Action")) == "add"
}

func isSwarmKill(name string, input *pyjson.Object) bool {
	return name == "swarm" && pytext.Lower(firstString(input, "action", "Action")) == "kill"
}

func swarmWorkerTaskID(input *pyjson.Object, fallback string) string {
	if worker := firstString(input, "name", "Name"); worker != "" {
		return "swarm:" + worker
	}
	return fallback
}

func isBackgroundInput(input *pyjson.Object) bool {
	if input == nil {
		return false
	}
	return pyjson.Truthy(input.Value("run_in_background")) ||
		pyjson.Truthy(input.Value("IsDaemon")) ||
		pyjson.Truthy(input.Value("is_daemon")) ||
		pyjson.Truthy(input.Value("is_background"))
}

func isAsyncMeta(it *pyjson.Object) bool {
	if it == nil {
		return false
	}
	meta, _ := it.Value("meta").(*pyjson.Object)
	return meta != nil && pyjson.Truthy(meta.Value("isAsync"))
}

// isSubagentToolItem reports whether a transcript item represents a sub-agent.
func isSubagentToolItem(it *pyjson.Object) bool {
	if it == nil {
		return false
	}
	if task, ok := it.Value("task").(*pyjson.Object); ok && task != nil {
		if pytext.Lower(strOr(task.Value("type"))) == "agent" {
			return true
		}
	}
	name := pytext.Lower(strOr(it.Value("name")))
	if activityAgentTools[name] {
		return true
	}
	input, _ := it.Value("input").(*pyjson.Object)
	return isSwarmAdd(name, input)
}

// isBackgroundToolItem reports whether a tool transcript item represents a
// background command/timer (never matching arbitrary non-command tools on
// incidental stdout substrings).
func isBackgroundToolItem(it *pyjson.Object) bool {
	if it == nil {
		return false
	}
	name := pytext.Lower(strOr(it.Value("name")))
	if task, ok := it.Value("task").(*pyjson.Object); ok && task != nil && pyjson.Truthy(task.Value("background")) {
		return true
	}
	input, _ := it.Value("input").(*pyjson.Object)
	if isBackgroundInput(input) || name == "schedule" {
		return true
	}
	if meta, ok := it.Value("meta").(*pyjson.Object); ok && meta != nil && pyjson.Truthy(meta.Value("isAsync")) {
		return true
	}
	if !activityCommandTool[name] {
		return false
	}
	output := strings.TrimSpace(strOr(it.Value("output")))
	if agyDirectBgOutputRe.MatchString(output) {
		return true
	}
	if name == "run_shell_command" && hasGeminiBackgroundPIDs(output) {
		return true
	}
	return false
}

// toolActivityKindGo classifies a tool item as "subagent", "background", or "".
func toolActivityKindGo(it *pyjson.Object) string {
	if isSubagentToolItem(it) {
		return "subagent"
	}
	if isBackgroundToolItem(it) {
		return "background"
	}
	return ""
}
