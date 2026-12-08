// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"runtime"

	"arkstudio/go/internal/api"
	wsapi "arkstudio/go/internal/api/workspace"
	"arkstudio/go/internal/compat/pyjson"
)

// workspacePorted are the contract routes this file answers (router.go registers them).
var workspacePorted = []PortedRoute{
	{"exact:/api/workspace", "GET,HEAD,POST"},
	{"exact:/api/workspace/changes", "GET,HEAD"},
	{"exact:/api/workspace/create", "POST"},
	{"exact:/api/workspace/delete", "POST"},
	{"exact:/api/workspace/diff", "GET,HEAD"},
	{"exact:/api/workspace/file", "GET,HEAD,POST"},
	{"exact:/api/workspace/grep", "GET,HEAD"},
	{"exact:/api/workspace/info", "GET,HEAD"},
	{"exact:/api/workspace/raw", "GET,HEAD"},
	{"exact:/api/workspace/rename", "POST"},
	{"exact:/api/workspace/search", "GET,HEAD"},
	{"exact:/api/workspace/terminals", "GET,HEAD,POST"},
	{"exact:/api/workspace/tree", "GET,HEAD"},
	{"prefix:/api/workspace/", "GET,HEAD,POST"},
	{"regex:^/api/workspace/terminals/([^/]+)$", "GET,HEAD"},
	{"regex:^/api/workspace/terminals/([^/]+)/cancel$", "POST"},
	{"regex:^/api/workspace/terminals/([^/]+)/resize$", "POST"},
	{"regex:^/api/workspace/terminals/([^/]+)/stdin$", "POST"},
	{"regex:^/api/workspace/terminals/([^/]+)/stream$", "GET,HEAD"},
}

// The workspace handlers live in internal/api/workspace.

func isWorkspacePath(path string) bool { return wsapi.IsPath(path) }

// rejectTaskAgentReadToken is Handler._reject_task_agent_read_token.
func (c *reqCtx) rejectTaskAgentReadToken(message string) error {
	if token := c.readToken(); token != "" && c.app.Sessions != nil && c.app.Sessions.ForReadToken(token) != nil {
		return apiErr(403, message, "")
	}
	return nil
}

func (c *reqCtx) workspaceHandlers() *wsapi.Handlers {
	return &wsapi.Handlers{
		Terminals:  c.app.Terminals,
		Done:       c.app.Streams.Done,
		GuessType:  guessType,
		RequireCap: func(_ api.Ctx, cap string) error { return c.requireCap(cap) },
	}
}

func (c *reqCtx) workspaceGet(path string) error {
	if err := c.personalTerminalGuard(path); err != nil { // remote_access.go
		return err
	}
	if isShellPath(path) { // interactive terminals (routes_shells.go)
		return c.shellsGet(path)
	}
	return c.workspaceHandlers().Get(c, path)
}

func (c *reqCtx) workspacePost(path string, body *pyjson.Object) error {
	if err := c.personalTerminalGuard(path); err != nil { // remote_access.go
		return err
	}
	if isShellPath(path) { // interactive terminals (routes_shells.go)
		return c.shellsPost(path)
	}
	if path == "/api/workspace/terminals" {
		settings, err := c.terminalEnabledCheck() // terminal_settings.go
		if err != nil {
			return err
		}
		if err := c.oneCommandTerminalAccount(settings); err != nil {
			return err
		}
	}
	return c.workspaceHandlers().Post(c, path, body)
}

func (c *reqCtx) terminalDelete(id string) error {
	if err := c.personalHostGuard(); err != nil { // remote_access.go
		return err
	}
	return c.workspaceHandlers().Delete(c, id)
}

// pyBoolArg is server._bool (api.BoolArg).
func pyBoolArg(v any) bool { return api.BoolArg(v) }

// oneCommandTerminalAccount: the one-command terminal runs as the server's
// account, so under session isolation (D-0044) it is refused to anyone
// whose agent sessions would run under their own Linux account, and when
// the server set a terminal account, runs as root, or can use sudo
// without a password (except for the organization owner); the interactive
// terminal (routes_shells.go) runs as the right account instead.
func (c *reqCtx) oneCommandTerminalAccount(settings terminalSettings) error {
	linux, err := c.app.sessionLinuxFor(c.ctx, c.actor())
	if err != nil {
		return err
	}
	if linux.Account == "" && settings.Account != "" && runtime.GOOS == "linux" {
		linux.Account = settings.Account
	}
	if linux.Account != "" {
		return apiErr(403, "Commands here would run as the server's account. Use the Terminal panel, which runs as your Linux account ("+
			linux.Account+").", "TERMINAL_LINUX_ACCOUNT")
	}
	return c.serverAccountCheck() // terminal_account.go: never root, sudo only for the owner
}
