// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// The server switch for terminals (Go only; docs/operations/accounts-and-access.md
// "Terminal").
//
//   GET  /api/org/terminal   {terminal: {enabled, account, ...}}
//   POST /api/org/terminal   {enabled?: bool, account?: string,
//                             link?: {username, account?, approve: bool}}
//
// Terminals (the interactive shells of routes_shells.go and the
// one-command terminal) are off until someone who runs the server turns
// them on: an organization admin on a server with sign-in, the person at
// the computer in local mode (the desktop app, `serve` without accounts).
// Turning them off hangs up every open terminal.
//
// account is a Linux account the shells of people without their own
// session-isolation account (session_isolation.go) run as, through the
// same passwordless sudo as agent sessions. A server that runs as root
// never opens a terminal as root: without an account for the person it
// refuses (TERMINAL_ROOT); one whose account can use sudo without a
// password opens one as that account for the organization owner only.
//
// links are the members' own Linux accounts (terminal_account.go); link
// approves one that waits because another member already uses it, or
// removes one (approve false).

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/linuxacct"
)

const terminalSettingsPath = "/api/org/terminal"

var terminalSettingsGoOnly = []PortedRoute{
	{"goonly:exact:" + terminalSettingsPath, "GET,HEAD,POST"},
}

// Org options and the audit action of the switch.
const (
	terminalEnabledOption  = "terminal_enabled" // "1" = on; absent or "0" = off
	terminalAccountOption  = "terminal_account" // Linux account; "" = none
	terminalSettingsAction = "org.terminal"
)

// serverIsRoot reports whether the server process runs as root (a test
// seam; always false on Windows, where Geteuid is -1).
var serverIsRoot = func() bool { return os.Geteuid() == 0 }

type terminalSettings struct {
	Enabled bool
	Account string
}

func (a *App) terminalSettings(ctx context.Context) (terminalSettings, error) {
	if a.Org == nil {
		return terminalSettings{}, nil
	}
	on, _, err := a.Org.Option(ctx, terminalEnabledOption)
	if err != nil {
		return terminalSettings{}, err
	}
	account, _, err := a.Org.Option(ctx, terminalAccountOption)
	if err != nil {
		return terminalSettings{}, err
	}
	return terminalSettings{Enabled: on == "1", Account: strings.TrimSpace(account)}, nil
}

const msgTerminalDisabled = "Terminals are turned off on this server."

// terminalEnabledCheck refuses terminal routes while the switch is off.
func (c *reqCtx) terminalEnabledCheck() (terminalSettings, error) {
	s, err := c.app.terminalSettings(c.ctx)
	if err != nil {
		return s, err
	}
	if !s.Enabled {
		return s, apiErr(403, msgTerminalDisabled, "TERMINAL_DISABLED")
	}
	return s, nil
}

// canChangeTerminalSettings: an organization admin with sign-in; the
// person at the computer in local mode. Never an agent, task or paired
// device token.
func (c *reqCtx) canChangeTerminalSettings() error {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" || c.taskReadSession() != nil {
		return apiErr(403, "Agent and task tokens cannot change the terminal settings.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return apiErr(403, "A paired device cannot change the terminal settings.", "MOBILE_ADMIN_BLOCKED")
	}
	if c.app.Auth() == nil {
		if !c.trustedLocal() {
			return apiErr(403, "Only the person at this computer can change the terminal settings.", "TERMINAL_SETTINGS_LOCAL_ONLY")
		}
		return nil
	}
	if c.session == nil || c.actor() == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	if err := c.app.Org.RequireOrgAdmin(c.ctx, c.actor()); err != nil {
		return orgErr(err)
	}
	return nil
}

func (c *reqCtx) terminalSettingsPayload(s terminalSettings) (*pyjson.Object, error) {
	links := []any{}
	if c.app.Auth() != nil && c.app.Org != nil {
		var err error
		if links, err = c.terminalLinksPayload(); err != nil {
			return nil, err
		}
	}
	return pyjson.NewObject("enabled", s.Enabled, "default_enabled", false, "account", s.Account,
		"platform", runtime.GOOS, "server_is_root", serverIsRoot(), "server_can_sudo", serverCanSudo(),
		"accounts_supported", runtime.GOOS == "linux", "capability", linuxacct.Available(), "links", links), nil
}

func (c *reqCtx) okTerminalSettings() error {
	s, err := c.app.terminalSettings(c.ctx)
	if err != nil {
		return err
	}
	out, err := c.terminalSettingsPayload(s)
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("terminal", out))
	return nil
}

func (c *reqCtx) terminalSettingsGet() error {
	if err := c.canChangeTerminalSettings(); err != nil {
		return err
	}
	return c.okTerminalSettings()
}

func (c *reqCtx) terminalSettingsPost() error {
	if err := c.canChangeTerminalSettings(); err != nil {
		return err
	}
	if c.app.Org == nil {
		return apiErr(503, "The organization database is not available.", "")
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	before, err := c.app.terminalSettings(c.ctx)
	if err != nil {
		return err
	}
	actor := c.actor()
	if v, ok := body.Get("account"); ok {
		account := strings.TrimSpace(pyjson.Str(orEmpty(v)))
		if account != "" {
			if runtime.GOOS != "linux" {
				return apiErr(400, "A terminal account can only be set on a Linux server.", "TERMINAL_ACCOUNT_UNSUPPORTED")
			}
			if _, err := linuxacct.Validate(account); err != nil {
				var le *linuxacct.Error
				if errors.As(err, &le) {
					return apiErr(le.Status, le.Message, le.Code)
				}
				return err
			}
		}
		if account != before.Account {
			if err := c.app.Org.SetOption(c.ctx, actor, terminalAccountOption, account, terminalSettingsAction,
				pyjson.NewObject("account", account)); err != nil {
				return err
			}
		}
	}
	if v, ok := body.Get("enabled"); ok {
		enabled := pyBoolArg(v)
		value := "0"
		if enabled {
			value = "1"
		}
		if enabled != before.Enabled {
			if err := c.app.Org.SetOption(c.ctx, actor, terminalEnabledOption, value, terminalSettingsAction,
				pyjson.NewObject("enabled", enabled)); err != nil {
				return err
			}
			if !enabled {
				c.app.Shells.KillAll("disabled")
			}
		}
	}
	if v, ok := body.Get("link"); ok {
		if err := c.terminalLinkDecision(v); err != nil {
			return err
		}
	}
	return c.okTerminalSettings()
}
