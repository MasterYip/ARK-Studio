// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Controlled Assistant Shell + PTY execution (T-0597 / D-0420 Option A2 + D-0421).
//
// Enforces:
//   - Server terminal feature switch (terminal_enabled == "1", terminal_settings.go)
//   - Live caller terminal authorization (no agent/task tokens, no mobile read_only,
//     no viewer, live project admin + manage_project capability, personal host guard,
//     server account guard)
//   - Strict Option A2 read-only command classifier (isReadOnlyShellCommand)
//   - Assistant permission_mode (read_only | read_write | full_access)
//   - Bounded timeout (default 120s, clamped 1..600s), process-group / PTY cleanup,
//     64 KiB output cap, secret redaction, and Org audit logging ("assistant.shell")

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/workspace"
)

const (
	assistantShellProposalPath   = "/api/assistant/shell"
	maxAssistantShellOutputBytes = workspace.DefaultAssistantShellMaxOutput
)

var readOnlySimpleCommands = map[string]bool{
	"ls":       true,
	"ll":       true,
	"pwd":      true,
	"stat":     true,
	"file":     true,
	"wc":       true,
	"head":     true,
	"tail":     true,
	"cat":      true,
	"tree":     true,
	"du":       true,
	"df":       true,
	"realpath": true,
	"readlink": true,
	"which":    true,
	"uname":    true,
	"date":     true,
	"rg":       true,
	"grep":     true,
}

var findForbiddenFlags = map[string]bool{
	"-exec":    true,
	"-execdir": true,
	"-ok":      true,
	"-okdir":   true,
	"-delete":  true,
	"-fprint":  true,
	"-fprint0": true,
	"-fprintf": true,
	"-fls":     true,
}

// isReadOnlyShellCommand implements the strict Option A2 read-only classifier.
// Any PTY command, shell metacharacter/chaining/redirection/substitution, or
// non-allowlisted command returns false (classified as Tier2Confirm).
func isReadOnlyShellCommand(command string, usePTY bool) bool {
	_, ok := parseReadOnlyShellCommand(command, usePTY)
	return ok
}

// parseReadOnlyShellCommand validates a Tier0Read command and returns the exact
// argv slice to execute directly without invoking /bin/sh -c.
func parseReadOnlyShellCommand(command string, usePTY bool) ([]string, bool) {
	if usePTY {
		return nil, false
	}
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return nil, false
	}
	if strings.ContainsAny(cmd, "|&;><`$\n\r\x00") {
		return nil, false
	}
	tokens, ok := splitShellTokens(cmd)
	if !ok || len(tokens) == 0 {
		return nil, false
	}
	bin := tokens[0]
	if bin == "" || strings.ContainsAny(bin, "/\\=") {
		return nil, false
	}
	args := tokens[1:]

	if readOnlySimpleCommands[bin] {
		switch bin {
		case "rg":
			for _, a := range args {
				if a == "--pre" || strings.HasPrefix(a, "--pre=") {
					return nil, false
				}
			}
		case "tree":
			for _, a := range args {
				if a == "-o" || a == "--output" || strings.HasPrefix(a, "--output=") ||
					(strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'o')) {
					return nil, false
				}
			}
		case "date":
			for _, a := range args {
				if a == "-s" || a == "--set" || strings.HasPrefix(a, "--set=") ||
					(strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 's')) {
					return nil, false
				}
			}
		}
		return tokens, true
	}
	switch bin {
	case "find":
		if isReadOnlyFindArgs(args) {
			return tokens, true
		}
		return nil, false
	case "git":
		if isReadOnlyGitArgs(args) {
			return tokens, true
		}
		return nil, false
	default:
		return nil, false
	}
}

// splitShellTokens parses a single command without shell operators, rejecting
// unclosed quotes, trailing escapes, and unquoted subshell parentheses.
func splitShellTokens(s string) ([]string, bool) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if inDouble {
			if ch == '\\' {
				if i+1 >= len(s) {
					return nil, false
				}
				i++
				cur.WriteByte(s[i])
				continue
			}
			if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case ' ', '\t':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		case '\\':
			if i+1 >= len(s) {
				return nil, false
			}
			i++
			cur.WriteByte(s[i])
			inToken = true
		case '(', ')':
			return nil, false
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inSingle || inDouble {
		return nil, false
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, true
}

func isReadOnlyFindArgs(args []string) bool {
	for _, a := range args {
		if findForbiddenFlags[a] {
			return false
		}
		if strings.HasPrefix(a, "-fprint") || strings.HasPrefix(a, "-fls") {
			return false
		}
	}
	return true
}

func isReadOnlyGitArgs(args []string) bool {
	i := 0
	for i < len(args) {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			break
		}
		switch {
		case a == "-C" || a == "--git-dir" || a == "--work-tree":
			if i+1 >= len(args) {
				return false
			}
			i += 2
		case a == "--no-pager" || a == "-P" ||
			strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree="):
			i++
		default:
			// Reject -c, --config-env, or unknown global flags.
			return false
		}
	}
	if i >= len(args) {
		return false
	}
	sub := args[i]
	rest := args[i+1:]
	switch sub {
	case "status", "rev-parse", "ls-files":
		return true
	case "log", "diff", "show":
		for _, a := range rest {
			if a == "--ext-diff" || a == "--output" || strings.HasPrefix(a, "--output=") {
				return false
			}
		}
		return true
	case "branch":
		return isReadOnlyGitBranchArgs(rest)
	case "remote":
		if len(rest) == 0 {
			return true
		}
		return len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose")
	case "worktree":
		if len(rest) == 0 || rest[0] != "list" {
			return false
		}
		for _, a := range rest[1:] {
			if a != "--porcelain" && a != "-v" && a != "--verbose" && a != "-z" {
				return false
			}
		}
		return true
	case "tag":
		return isReadOnlyGitTagArgs(rest)
	default:
		return false
	}
}

func isReadOnlyGitBranchArgs(args []string) bool {
	explicitList := false
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if a == "--" {
			return explicitList
		}
		if strings.HasPrefix(a, "--") {
			switch {
			case a == "--list":
				explicitList = true
			case a == "--all" || a == "--remotes" || a == "--verbose" || a == "--show-current" ||
				a == "--no-color" || a == "--color" || strings.HasPrefix(a, "--color=") ||
				strings.HasPrefix(a, "--sort=") || strings.HasPrefix(a, "--format=") ||
				strings.HasPrefix(a, "--contains=") || strings.HasPrefix(a, "--no-contains=") ||
				strings.HasPrefix(a, "--merged=") || strings.HasPrefix(a, "--no-merged=") ||
				strings.HasPrefix(a, "--points-at=") || strings.HasPrefix(a, "--abbrev=") ||
				a == "--merged" || a == "--no-merged" || a == "--abbrev":
			case a == "--contains" || a == "--no-contains" || a == "--points-at" || a == "--sort" || a == "--format":
				skipNext = true
			default:
				// Reject --delete, --move, --copy, --force, --set-upstream-to, etc.
				return false
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'a', 'r', 'v':
				case 'l':
					explicitList = true
				default:
					// Reject -d, -D, -m, -M, -c, -C, -f, -u, etc.
					return false
				}
			}
			continue
		}
		// Positional argument without --list/-l would create a branch.
		if !explicitList {
			return false
		}
	}
	return !skipNext
}

func isReadOnlyGitTagArgs(args []string) bool {
	if len(args) == 0 {
		return true
	}
	explicitList := false
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			continue
		}
		if a == "--" {
			return explicitList
		}
		if strings.HasPrefix(a, "--") {
			switch {
			case a == "--list":
				explicitList = true
			case strings.HasPrefix(a, "--sort=") || strings.HasPrefix(a, "--format=") ||
				strings.HasPrefix(a, "--contains=") || strings.HasPrefix(a, "--no-contains=") ||
				strings.HasPrefix(a, "--merged=") || strings.HasPrefix(a, "--no-merged=") ||
				strings.HasPrefix(a, "--points-at=") || a == "--merged" || a == "--no-merged":
			case a == "--contains" || a == "--no-contains" || a == "--points-at" || a == "--sort" || a == "--format":
				skipNext = true
			default:
				return false
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'l':
					explicitList = true
				case 'n':
				default:
					return false
				}
			}
			continue
		}
		if !explicitList {
			return false
		}
	}
	return !skipNext && explicitList
}

// checkAssistantShellAccess enforces server terminal enablement and live
// caller terminal authorization (mirroring routes_shells.go & routes_workspace.go),
// safely supporting both live HTTP requests and detached streaming contexts where c.r == nil.
func (c *reqCtx) checkAssistantShellAccess(projectID string, trustedLocal bool) (int, string, string) {
	if c.token != nil || c.task != nil {
		return http.StatusForbidden, "TERMINAL_TOKEN", "Terminals are for people in the ARK window; agent tokens cannot open them."
	}
	if c.r != nil {
		if err := c.shellAccessCheck(); err != nil {
			return apiErrParts(err)
		}
	}
	if c.mobileSession != nil && c.mobileSession.Permission == "read_only" {
		return http.StatusForbidden, "MOBILE_READ_ONLY", "This paired device has read-only access and cannot run shell commands."
	}
	if c.app.personalOn() && !trustedLocal {
		isOwner := false
		if actor := c.actor(); actor != "" && c.mobileSession == nil && c.token == nil && c.app.Org != nil {
			if role, ok, err := c.app.Org.RoleFor(c.ctx, actor); err != nil {
				return http.StatusInternalServerError, "", err.Error()
			} else if ok && role == "owner" {
				isOwner = true
			}
		}
		if !isOwner {
			return http.StatusForbidden, "HOST_ACCESS_OWNER_ONLY", "Only the owner of this computer can open terminals or files on it."
		}
	}
	if c.app.Auth() != nil {
		if c.actor() == "" {
			return http.StatusUnauthorized, "AUTH_REQUIRED", "Sign in with an ARK account to run shell commands."
		}
		if orgRole, ok, _ := c.app.Org.RoleFor(c.ctx, c.actor()); ok && orgRole == "viewer" {
			return http.StatusForbidden, "PROJECT_FORBIDDEN", "Read-only viewer accounts cannot run shell commands."
		}
		role, err := c.assistantRole(projectID)
		if err != nil {
			return http.StatusInternalServerError, "", err.Error()
		}
		if role != "admin" {
			return http.StatusForbidden, "PROJECT_FORBIDDEN", "Running shell commands requires admin access to the project."
		}
		if !c.projectCapsFor(projectID).Has(org.CapManageProject) {
			return http.StatusForbidden, codeCapabilityForbidden, capabilityDeniedMessage(org.CapManageProject)
		}
	}
	settings, err := c.terminalEnabledCheck()
	if err != nil {
		return apiErrParts(err)
	}
	if err := c.oneCommandTerminalAccount(settings); err != nil {
		return apiErrParts(err)
	}
	return 0, "", ""
}

func apiErrParts(err error) (int, string, string) {
	if err == nil {
		return 0, "", ""
	}
	var ae *ApiError
	if errors.As(err, &ae) {
		return ae.Status, ae.Code, ae.Message
	}
	return http.StatusForbidden, "", err.Error()
}

func resolveAssistantShellCwd(p *project.Project, rawCwd string) (string, error) {
	base := ""
	if p != nil {
		base = strings.TrimSpace(p.Path)
	}
	cwd := strings.TrimSpace(rawCwd)
	if strings.ContainsRune(cwd, 0) || strings.ContainsAny(cwd, "\r\n") {
		return "", errors.New("cwd contains invalid control characters")
	}
	if cwd == "" {
		cwd = base
	} else if !filepath.IsAbs(cwd) && base != "" {
		cwd = filepath.Join(base, cwd)
	}
	if cwd == "" {
		return "", errors.New("cwd could not be resolved")
	}
	cwd = filepath.Clean(cwd)
	info, err := os.Stat(cwd)
	if err != nil {
		return "", fmt.Errorf("cwd does not exist: %s", cwd)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("cwd is not a directory: %s", cwd)
	}
	return cwd, nil
}

func clampShellTimeoutSec(n int) int {
	if n <= 0 {
		return chat.DefaultShellTimeoutSec
	}
	if n < chat.MinShellTimeoutSec {
		return chat.MinShellTimeoutSec
	}
	if n > chat.MaxShellTimeoutSec {
		return chat.MaxShellTimeoutSec
	}
	return n
}

// RunShell implements chat.APIBridge.RunShell (run_shell_command).
func (b *assistantAPIBridge) RunShell(ctx context.Context, req chat.ShellReq) (*pyjson.Object, bool, error) {
	rc := b.reqFor(ctx)
	command := strings.TrimSpace(req.Command)
	if command == "" {
		return pyjson.NewObject("ok", false, "code", "INVALID_COMMAND", "error", "command is required"), false, nil
	}
	if strings.ContainsRune(command, 0) {
		return pyjson.NewObject("ok", false, "code", "INVALID_COMMAND", "error", "command contains null byte"), false, nil
	}

	pid, pname, p, err := b.resolveProject(rc, req.Project)
	if err != nil {
		return nil, false, err
	}
	if status, code, msg := rc.checkAssistantShellAccess(pid, b.trustedLocal); status != 0 {
		return pyjson.NewObject("ok", false, "status", int64(status), "code", code, "error", msg), false, nil
	}
	cwd, err := resolveAssistantShellCwd(p, req.Cwd)
	if err != nil {
		return pyjson.NewObject("ok", false, "code", "INVALID_CWD", "error", err.Error()), false, nil
	}

	timeoutSec := clampShellTimeoutSec(req.TimeoutSec)
	tier := Tier2Confirm
	var directArgv []string
	if tokens, ok := parseReadOnlyShellCommand(command, req.PTY); ok {
		tier = Tier0Read
		directArgv = tokens
	}
	permMode := b.permissionMode(rc)

	if tier != Tier0Read && permMode == assistcfg.PermissionReadOnly {
		return pyjson.NewObject(
			"ok", false,
			"code", chat.CodePermissionModeDenied,
			"permission_mode", permMode,
			"tier", int64(tier),
			"error", "Blocked by Assistant permission_mode (read_only): only strict non-PTY read-only shell commands are allowed.",
		), false, nil
	}

	if tier == Tier2Confirm && permMode != assistcfg.PermissionFullAccess {
		extraSecrets := rc.app.assistantExtraSecrets()
		redactedCmd, _ := secretredact.Text(command, extraSecrets)
		summary := strings.TrimSpace(req.Summary)
		if summary == "" {
			if req.PTY {
				summary = "Run PTY shell command"
			} else {
				summary = "Run shell command"
			}
			if pname != "" {
				summary += " in " + pname
			}
		}
		summary, _ = secretredact.Text(summary, extraSecrets)
		preview := pyjson.NewObject(
			"kind", chat.ProposalKindShell,
			"command", truncateRunes(redactedCmd, 1200),
			"cwd", cwd,
			"timeout_sec", int64(timeoutSec),
			"pty", req.PTY,
		)
		if pid != "" {
			preview.Set("project", pid)
		}
		if pname != "" {
			preview.Set("project_name", pname)
		}
		body := pyjson.NewObject(
			"command", command,
			"cwd", cwd,
			"timeout_sec", int64(timeoutSec),
			"pty", req.PTY,
			"summary", summary,
		)
		prop := rc.app.Proposals.Create(chat.ActionProposal{
			Kind:        chat.ProposalKindShell,
			User:        rc.actor(),
			Project:     pid,
			ProjectName: pname,
			Method:      http.MethodPost,
			Path:        assistantShellProposalPath,
			Body:        body,
			Preview:     preview,
			Summary:     summary,
		})
		return prop.ToolResultObject(), false, nil
	}

	resObj := rc.executeAssistantShell(ctx, pid, permMode, tier, false, command, directArgv, cwd, timeoutSec, req.PTY)
	return resObj, false, nil
}

func (c *reqCtx) executeAssistantShell(
	ctx context.Context,
	projectID, permMode string,
	tier AssistantTier,
	confirmed bool,
	command string,
	directArgv []string,
	cwd string,
	timeoutSec int,
	usePTY bool,
) *pyjson.Object {
	extraSecrets := c.app.assistantExtraSecrets()
	redactedCmd, _ := secretredact.Text(command, extraSecrets)

	var execArgv []string
	if tier == Tier0Read && !usePTY && len(directArgv) > 0 {
		execArgv = directArgv
	}
	execRes, err := workspace.RunAssistantShell(ctx, workspace.ExecShellOptions{
		Command:   command,
		Argv:      execArgv,
		Cwd:       cwd,
		Timeout:   time.Duration(timeoutSec) * time.Second,
		PTY:       usePTY,
		MaxOutput: maxAssistantShellOutputBytes,
	})
	if err != nil {
		c.app.auditShell(ctx, "assistant.shell", c.actor(), projectID, pyjson.NewObject(
			"command", truncateRunes(redactedCmd, 500),
			"cwd", cwd,
			"pty", usePTY,
			"tier", int64(tier),
			"permission_mode", permMode,
			"confirmed", confirmed,
			"error", truncateRunes(err.Error(), 240),
		))
		return pyjson.NewObject(
			"ok", false,
			"code", "SHELL_EXEC_FAILED",
			"pty", usePTY,
			"cwd", cwd,
			"error", err.Error(),
		)
	}

	stdoutRed, redOut := secretredact.Text(execRes.Stdout, extraSecrets)
	stderrRed, redErr := secretredact.Text(execRes.Stderr, extraSecrets)
	redactedN := redOut + redErr

	c.app.auditShell(ctx, "assistant.shell", c.actor(), projectID, pyjson.NewObject(
		"command", truncateRunes(redactedCmd, 500),
		"cwd", execRes.Cwd,
		"pty", execRes.PTY,
		"tier", int64(tier),
		"permission_mode", permMode,
		"confirmed", confirmed,
		"exit_code", int64(execRes.ExitCode),
		"timed_out", execRes.TimedOut,
		"duration_ms", execRes.DurationMs,
		"truncated", execRes.Truncated,
	))

	out := pyjson.NewObject(
		"ok", execRes.ExitCode == 0 && !execRes.TimedOut,
		"exit_code", int64(execRes.ExitCode),
		"timed_out", execRes.TimedOut,
		"pty", execRes.PTY,
		"cwd", execRes.Cwd,
		"duration_ms", execRes.DurationMs,
		"stdout", stdoutRed,
		"stderr", stderrRed,
		"truncated", execRes.Truncated,
	)
	if redactedN > 0 {
		out.Set("redacted_secrets", int64(redactedN))
	}
	return out
}

// confirmShellProposal executes a confirmed Tier 2 run_shell_command proposal
// under this HTTP request's live authentication and terminal authorization.
func (c *reqCtx) confirmShellProposal(prop *chat.ActionProposal) error {
	if prop.Project != "" && c.app.Auth() != nil {
		role, rerr := c.assistantRole(prop.Project)
		if rerr != nil {
			c.app.Proposals.AbortExecute(prop.ID)
			return rerr
		}
		if role == "" {
			c.app.Proposals.AbortExecute(prop.ID)
			return apiErr(http.StatusForbidden, "Project access has been revoked for this account.", "PROJECT_FORBIDDEN")
		}
	}
	trustedLocal := c.r != nil && c.trustedLocal()
	if status, code, msg := c.checkAssistantShellAccess(prop.Project, trustedLocal); status != 0 {
		c.app.Proposals.AbortExecute(prop.ID)
		return apiErr(status, msg, code)
	}
	body := prop.Body
	if body == nil {
		c.app.Proposals.AbortExecute(prop.ID)
		return apiErr(http.StatusBadRequest, "Shell proposal is missing execution payload.", "INVALID_PROPOSAL")
	}
	command := strings.TrimSpace(strOrEmpty(body.Value("command")))
	rawCwd := strings.TrimSpace(strOrEmpty(body.Value("cwd")))
	usePTY := pyjson.Truthy(body.Value("pty"))
	timeoutSec := chat.DefaultShellTimeoutSec
	if v, ok := body.Get("timeout_sec"); ok && v != nil {
		if n, err := assistcfg.PyInt(v); err == nil {
			timeoutSec = clampShellTimeoutSec(int(n))
		}
	}
	var p *project.Project
	if prop.Project != "" {
		p, _ = c.projectByID(prop.Project)
	}
	cwd, err := resolveAssistantShellCwd(p, rawCwd)
	if err != nil {
		resObj := pyjson.NewObject("ok", false, "code", "INVALID_CWD", "error", err.Error())
		doneProp, perr := c.app.Proposals.CompleteExecute(prop.ID, http.StatusBadRequest, resObj, truncateRunes(err.Error(), 200))
		if perr != nil {
			return mapProposalErr(perr)
		}
		c.sendJSON(http.StatusBadRequest, pyjson.NewObject(
			"ok", false,
			"proposal", doneProp.CardObject(),
			"result", resObj,
			"error", pyjson.NewObject("status", int64(http.StatusBadRequest), "message", err.Error(), "code", "INVALID_CWD"),
		), nil)
		return nil
	}

	permMode := assistcfg.DefaultPermissionMode
	if cfg, cerr := c.effectiveAssistant(); cerr == nil && cfg != nil {
		permMode = assistcfg.NormalizePermissionMode(strOrEmpty(cfg.Value("permission_mode")))
	}
	resObj := c.executeAssistantShell(c.ctx, prop.Project, permMode, Tier2Confirm, true, command, nil, cwd, timeoutSec, usePTY)
	statusCode := http.StatusOK
	summary := fmt.Sprintf("Exit %d (%dms)", resObj.Value("exit_code"), resObj.Value("duration_ms"))
	if pyjson.Truthy(resObj.Value("timed_out")) {
		summary = fmt.Sprintf("Timed out (%dms)", resObj.Value("duration_ms"))
	} else if errText := strings.TrimSpace(strOrEmpty(resObj.Value("error"))); errText != "" {
		statusCode = http.StatusInternalServerError
		summary = truncateRunes(errText, 200)
	}
	doneProp, perr := c.app.Proposals.CompleteExecute(prop.ID, statusCode, resObj, summary)
	if perr != nil {
		return mapProposalErr(perr)
	}
	c.ok(pyjson.NewObject("proposal", doneProp.CardObject(), "result", resObj))
	return nil
}
