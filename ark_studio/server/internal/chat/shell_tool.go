// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

// Controlled Assistant Shell execution tool schema & permission-mode prompt
// helpers (T-0597 / D-0420 Option A2 + D-0421).

import (
	"fmt"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

const (
	// CodePermissionModeDenied is returned when Assistant permission_mode blocks
	// a write or non-read-only shell invocation.
	CodePermissionModeDenied = "ASSISTANT_PERMISSION_MODE_DENIED"

	DefaultShellTimeoutSec = 120
	MinShellTimeoutSec     = 1
	MaxShellTimeoutSec     = 600
)

// ShellReq describes one run_shell_command invocation from the Assistant.
type ShellReq struct {
	Command    string
	Cwd        string
	TimeoutSec int
	PTY        bool
	Summary    string
	Project    string
}

// PermissionMode returns the effective Assistant permission_mode for this Env
// ("read_only", "read_write", or "full_access"; defaults to "read_write").
func (e *Env) PermissionMode() string {
	if e == nil || e.Config == nil {
		return assistcfg.DefaultPermissionMode
	}
	return assistcfg.NormalizePermissionMode(orEmpty(e.Config.Value("permission_mode")))
}

func permissionModeDeniedResult(mode, action string) *pyjson.Object {
	return pyjson.NewObject(
		"ok", false,
		"code", CodePermissionModeDenied,
		"permission_mode", mode,
		"error", fmt.Sprintf("Blocked by Assistant permission_mode (%s): %s is not allowed in read_only mode.", mode, action),
	)
}

// ShellToolSpec returns the OpenAI-style function tool schema for run_shell_command.
func ShellToolSpec(scoped bool) *pyjson.Object {
	props := pyjson.NewObject(
		"command", str(),
		"cwd", str(),
		"timeout_sec", integer(MinShellTimeoutSec, MaxShellTimeoutSec),
		"pty", boolean(),
		"summary", str(),
	)
	if scoped {
		props.Set("project", projectParam())
	}
	return fnSpec(
		"run_shell_command",
		"Run a controlled shell command on the server host when terminals are enabled and the caller has terminal permission. Strict read-only inspection commands (non-PTY, no pipes/redirects/chaining, allowlisted binaries like ls/cat/rg/grep/find/git status|log|diff|show) auto-execute as Tier 0. Mutating, piped, or PTY (pty=true) commands are Tier 2 (denied in read_only mode, confirmation proposal card in read_write mode, direct execution in full_access mode). Default timeout_sec=120 (1..600). Output is capped at 64 KiB and secrets are redacted.",
		params(props, "command"),
	)
}

func (e *Env) executeShellTool(args *pyjson.Object) (*pyjson.Object, bool, error) {
	if e.API == nil {
		return nil, false, valueErr("ARK API tools are not available in this Assistant context.")
	}
	command := pytext.Strip(orEmpty(args.Value("command")))
	if command == "" {
		return nil, false, valueErr("command is required")
	}
	timeoutSec := int64(DefaultShellTimeoutSec)
	if v, ok := args.Get("timeout_sec"); ok && v != nil && pyjson.Str(v) != "" {
		n, err := intArg(v, int64(DefaultShellTimeoutSec))
		if err != nil {
			return nil, false, err
		}
		timeoutSec = clampInt(n, MinShellTimeoutSec, MaxShellTimeoutSec)
	}
	res, didWrite, err := e.API.RunShell(e.Ctx, ShellReq{
		Command:    command,
		Cwd:        pytext.Strip(orEmpty(args.Value("cwd"))),
		TimeoutSec: int(timeoutSec),
		PTY:        pyjson.Truthy(args.Value("pty")),
		Summary:    pytext.Strip(orEmpty(args.Value("summary"))),
		Project:    projectArg(args),
	})
	return res, didWrite, err
}

// apiSystemPromptLines returns the Assistant API, permission_mode, and shell
// guidance injected into the interactive Assistant system prompt.
func (e *Env) apiSystemPromptLines() []string {
	mode := e.PermissionMode()
	var modeNote string
	switch mode {
	case assistcfg.PermissionReadOnly:
		modeNote = "Current Assistant permission_mode: read_only — ONLY Tier 0 reads and strict Tier 0 read-only shell probes are allowed; all write tools, Tier 1/2 APIs, and mutating/PTY shell commands are denied."
	case assistcfg.PermissionFullAccess:
		modeNote = "Current Assistant permission_mode: full_access — within the caller's live RBAC capabilities and hard Tier 3 denylist, Tier 0/1/2 APIs and controlled run_shell_command (including pty=true) execute directly without staging a confirmation card."
	default:
		modeNote = "Current Assistant permission_mode: read_write — Tier 0 reads, Tier 1 scoped writes, and strict read-only shell probes execute directly; Tier 2 high-impact APIs and mutating/PTY shell commands stage a confirmation proposal card (requires_confirmation=true) without executing."
	}
	return []string{
		modeNote,
		"Tiered ARK API access: you have shortcut tools (get_unit_comments, reply_comment, list_reviews, get_review, get_claim_checks, get_gpu_status, read_workspace_file, search_workspace, get_my_board, get_roadmap, propose_roadmap) plus ark_api_list, ark_api_call, and run_shell_command (when terminals are enabled and permitted). Roadmap changes are human-confirmed: propose_roadmap stages a special acceptance card and never writes the live roadmap; the Assistant cannot accept roadmap proposals.",
		"ALWAYS call ark_api_list first before claiming you lack a tool or endpoint for an ARK Studio operation; it returns every permitted endpoint (including research branches suggest/assign/rename, reviews, workspace, GPU, schedules, and more) filtered by the user's live capabilities.",
		"Large read responses (>64 KB) are returned as valid paginated JSON with truncated=true, next_offset, and content_fingerprint (never cut mid-JSON). Whenever next_offset is present, continue reading with page_offset=next_offset (and content_fingerprint) or narrow the query (e.g., list_reviews with unit=<UID>, status=review, or slim=1) before concluding an item does not exist; never claim something is absent while pages remain unread.",
		"Never retry a staged Tier 2 proposal (requires_confirmation=true); summarize the staged action clearly and tell the user to confirm or cancel it in the UI. Tier 3 endpoints (raw terminal sockets, auth, tokens, org admin, server config) are unconditionally blocked by policy regardless of permission_mode.",
	}
}
