// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Who may start or feed an agent session, and under which Linux account
// (D-0043 and D-0044, 2026-11-28; docs/operations/agent-sessions.md
// "Accounts and isolation").
//
//   - Starting, continuing, steering, forking, relaunching a session, or
//     sending it input, needs write access to the project. Viewers keep
//     the read-only views of the sessions they may see.
//   - With sign-in, a member's sessions run under their own Linux account.
//     A member without one cannot start or feed a session, except the
//     organization owner, a member an admin mapped to the server's own
//     account, the only member of a single-member server, or everyone when
//     an admin turned the switch off (Settings > Admin). Local mode (the
//     desktop app, `ark-server serve` without accounts) is unaffected.
//   - A lookup that fails refuses the launch; a session never falls back to
//     the server account silently.
//
//   GET  /api/org/session-isolation   the switch and every member's state (org admin)
//   POST /api/org/session-isolation   {enforced: bool} | {username, server_account: bool}

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/linuxacct"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const sessionIsolationPath = "/api/org/session-isolation"

var sessionIsolationGoOnly = []PortedRoute{
	{"goonly:exact:" + sessionIsolationPath, "GET,HEAD,POST"},
}

// Error codes and messages of the launch checks.
const (
	codeSessionWrite   = "SESSION_WRITE_REQUIRED"
	codeLinuxRequired  = "LINUX_ACCOUNT_REQUIRED"
	codeLinuxUnusable  = "LINUX_ACCOUNT_UNAVAILABLE"
	msgSessionWrite    = "Starting or steering an agent session needs write access to this project."
	msgLinuxRequired   = "This server runs agent sessions under each member's own Linux account, and none is assigned to you. Ask an organization admin to assign one in Settings › Admin."
	msgLinuxNoSelected = "This server runs agent sessions under each member's own Linux account. Choose one of your accounts (%s) in Settings › Profile."
)

// sessionLinux is how one member's sessions run.
type sessionLinux struct {
	Account string // the Linux account; "" = the server's own account
	Reason  string // isolated, local, off, owner, mapped, single
}

// sessionLinuxFor decides the Linux account of actor's next session
// process. It returns an *ApiError when the launch must be refused.
func (a *App) sessionLinuxFor(ctx context.Context, actor string) (sessionLinux, error) {
	if a.Org == nil || actor == "" {
		return sessionLinux{Reason: "local"}, nil
	}
	choice, err := a.Org.SessionLinuxChoice(ctx, actor)
	if err != nil {
		return sessionLinux{}, apiErr(503, fmt.Sprintf("Could not look up the Linux account of %s: %v. "+
			"The session was not started; it never falls back to the server account.", actor, err), codeLinuxUnusable)
	}
	if choice.Stale != "" {
		return sessionLinux{}, apiErr(409, fmt.Sprintf("The selected Linux account '%s' is no longer assigned to %s. "+
			"Choose another one in Settings › Profile or ask an organization admin.", choice.Stale, actor), codeLinuxUnusable)
	}
	if choice.Selected != "" {
		return sessionLinux{Account: choice.Selected, Reason: "isolated"}, nil
	}
	if a.Auth() == nil {
		return sessionLinux{Reason: "local"}, nil // the desktop app and `serve` without accounts
	}
	exempt, err := a.sessionServerAccountReason(ctx, actor, choice.UserID)
	if err != nil {
		return sessionLinux{}, apiErr(503, fmt.Sprintf("Could not read the session isolation settings: %v. "+
			"The session was not started.", err), codeLinuxUnusable)
	}
	if exempt != "" {
		return sessionLinux{Reason: exempt}, nil
	}
	switch len(choice.Assigned) {
	case 0:
		return sessionLinux{}, apiErr(403, msgLinuxRequired, codeLinuxRequired)
	case 1:
		return sessionLinux{Account: choice.Assigned[0], Reason: "isolated"}, nil
	}
	return sessionLinux{}, apiErr(403, fmt.Sprintf(msgLinuxNoSelected, strings.Join(choice.Assigned, ", ")), codeLinuxRequired)
}

// sessionServerAccountReason is why a member without a Linux account may
// still run sessions as the server account ("" = they may not).
func (a *App) sessionServerAccountReason(ctx context.Context, actor, userID string) (string, error) {
	enforced, err := a.Org.SessionIsolationEnforced(ctx)
	if err != nil {
		return "", err
	}
	if !enforced {
		return "off", nil
	}
	role, _, err := a.Org.RoleFor(ctx, actor)
	if err != nil {
		return "", err
	}
	if role == "owner" {
		return "owner", nil
	}
	mapped, err := a.Org.ServerAccountUsers(ctx)
	if err != nil {
		return "", err
	}
	if userID != "" && mapped[userID] {
		return "mapped", nil
	}
	n, err := a.Org.ActiveMemberCount(ctx)
	if err != nil {
		return "", err
	}
	if n <= 1 {
		return "single", nil
	}
	return "", nil
}

// linuxAccountHook is Hooks.LinuxAccount: the account of the next process
// of actor's session, or an error that refuses the launch.
func (c *reqCtx) linuxAccountHook(actor string) (string, error) {
	if actor == "" {
		actor = c.actor()
	}
	got, err := c.app.sessionLinuxFor(c.ctx, actor)
	if err != nil {
		return "", err
	}
	return got.Account, nil
}

// isSessionFeedPath reports a POST route that starts a session or runs or
// feeds the process of one.
func isSessionFeedPath(path string) bool {
	if path == "/api/agent-sessions" {
		return true
	}
	for _, re := range []interface{ MatchString(string) bool }{reSessInput, reSessContinue, reSessSteerPost, reSteer,
		reSessFork, reSessRelaunch, reSessDecide, reCtxContinue} {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

// asWriteRequired turns a permission refusal into SESSION_WRITE_REQUIRED.
func asWriteRequired(err error) error {
	var api *ApiError
	if errors.As(err, &api) && api.Status == 403 &&
		(api.Code == "PROJECT_FORBIDDEN" || api.Code == "AGENT_TOKEN_SCOPE" || api.Code == "") {
		return apiErr(403, msgSessionWrite, codeSessionWrite)
	}
	return err
}

// tokenBelow reports whether the request's personal agent token has less
// than level scope.
func (c *reqCtx) tokenBelow(level string) bool {
	if c.token == nil {
		return false
	}
	scope := pyjson.Str(c.token.row.Get("scope"))
	rank, ok := org.PermissionRank[scope]
	if !ok {
		rank = 1
	}
	return rank < org.PermissionRank[level]
}

// requireSessionLaunch guards starting a new session: write access to the
// current project, no task read token, and a usable Linux account.
func (c *reqCtx) requireSessionLaunch() (*project.Project, error) {
	if err := c.rejectTaskReadToken("start agent sessions"); err != nil {
		return nil, asWriteRequired(err)
	}
	p, err := c.require("write")
	if err != nil {
		return nil, asWriteRequired(err)
	}
	if err := c.requireCap(org.CapRunAgents); err != nil {
		return nil, err
	}
	if _, err := c.app.sessionLinuxFor(c.ctx, c.actor()); err != nil {
		return nil, err
	}
	return p, nil
}

// guardSessionFeed guards a route that runs or feeds the process of an
// existing session (continue, input, steer, send now, fork, relaunch,
// approvals).
func (c *reqCtx) guardSessionFeed(id string) error {
	if err := c.rejectTaskReadToken("steer agent sessions"); err != nil {
		return asWriteRequired(err)
	}
	if c.tokenBelow("write") {
		return apiErr(403, msgSessionWrite, codeSessionWrite)
	}
	if err := c.guardSessionAccess(id, "write"); err != nil {
		return asWriteRequired(err)
	}
	if _, err := c.app.sessionLinuxFor(c.ctx, c.actor()); err != nil {
		return err
	}
	return nil
}

// sessionLaunchState is the "launch" block of GET /api/agent-sessions/presets:
// the Run button and the composer are disabled up front when it is false.
func (c *reqCtx) sessionLaunchState() *pyjson.Object {
	out := pyjson.NewObject("allowed", true, "code", "", "message", "", "runs_as", "")
	deny := func(code, message string) *pyjson.Object {
		return out.Set("allowed", false).Set("code", code).Set("message", message)
	}
	p, err := c.currentProject()
	if err != nil || p == nil {
		return out
	}
	if c.rejectTaskReadToken("start agent sessions") != nil || c.tokenBelow("write") {
		return deny(codeSessionWrite, msgSessionWrite)
	}
	if c.app.Auth() != nil && c.checkProjectAccess(p, "write") != nil {
		return deny(codeSessionWrite, msgSessionWrite)
	}
	if !c.hasCap(org.CapRunAgents) {
		return deny(codeCapabilityForbidden, capabilityDeniedMessage(org.CapRunAgents))
	}
	if p.Store.Archived() { // routes_projectarchive.go
		return deny(store.ArchivedCode, projectArchivedMessage)
	}
	got, err := c.app.sessionLinuxFor(c.ctx, c.actor())
	if err != nil {
		var api *ApiError
		if errors.As(err, &api) {
			return deny(api.Code, api.Message)
		}
		return deny(codeLinuxUnusable, err.Error())
	}
	if got.Account != "" {
		return out.Set("runs_as", "linux")
	}
	return out.Set("runs_as", "server")
}

// ------------------------------------------------------------ admin route

func (c *reqCtx) sessionIsolationGuard() (string, error) {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" {
		return "", apiErr(403, "Agent and task tokens cannot change session isolation.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return "", apiErr(403, "A paired device cannot change session isolation.", "MOBILE_ADMIN_BLOCKED")
	}
	if c.app.Auth() == nil {
		return "", apiErr(404, "Session isolation applies to servers with sign-in.", "SESSION_ISOLATION_LOCAL")
	}
	if c.session == nil || c.actor() == "" {
		return "", apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	if err := c.app.Org.RequireOrgAdmin(c.ctx, c.actor()); err != nil {
		return "", orgErr(err)
	}
	return c.actor(), nil
}

// sessionIsolationPayload is the switch and how each member's sessions run.
func (c *reqCtx) sessionIsolationPayload() (*pyjson.Object, error) {
	o := c.app.Org
	enforced, err := o.SessionIsolationEnforced(c.ctx)
	if err != nil {
		return nil, err
	}
	rows, err := o.Members(c.ctx)
	if err != nil {
		return nil, err
	}
	mapped, err := o.ServerAccountUsers(c.ctx)
	if err != nil {
		return nil, err
	}
	members := []any{}
	var serverAccount, blocked int64
	for _, r := range rows {
		if pyjson.Truthy(r.Get("disabled")) {
			continue
		}
		name := r.Str("username")
		item := pyjson.NewObject("username", name, "role", r.Get("role"), "linux_account", "",
			"server_account", mapped[r.Str("id")], "runs_as", "server", "reason", "", "message", "")
		got, err := c.app.sessionLinuxFor(c.ctx, name)
		switch {
		case err != nil:
			msg := err.Error()
			var api *ApiError
			if errors.As(err, &api) {
				msg = api.Message
			}
			item.Set("runs_as", "blocked").Set("reason", "blocked").Set("message", msg)
			blocked++
		case got.Account != "":
			item.Set("runs_as", "linux").Set("linux_account", got.Account).Set("reason", got.Reason)
		default:
			item.Set("reason", got.Reason)
			serverAccount++
		}
		members = append(members, item)
	}
	return pyjson.NewObject("enforced", enforced, "default_enforced", true, "members", members,
		"server_account_count", serverAccount, "blocked_count", blocked,
		"capability", linuxacct.Available()), nil
}

func (c *reqCtx) sessionIsolationGet() error {
	if _, err := c.sessionIsolationGuard(); err != nil {
		return err
	}
	out, err := c.sessionIsolationPayload()
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("isolation", out))
	return nil
}

func (c *reqCtx) sessionIsolationPost() error {
	actor, err := c.sessionIsolationGuard()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	if v, ok := body.Get("enforced"); ok {
		b, isBool := v.(bool)
		if !isBool {
			return apiErr(400, "enforced must be true or false.", "SESSION_ISOLATION_INVALID")
		}
		if err := c.app.Org.SetSessionIsolation(c.ctx, actor, b); err != nil {
			return orgErr(err)
		}
	} else if v, ok := body.Get("server_account"); ok {
		b, isBool := v.(bool)
		name := pytext.Strip(strOrEmpty(body.Value("username")))
		if !isBool || name == "" {
			return apiErr(400, "Send username and server_account (true or false).", "SESSION_ISOLATION_INVALID")
		}
		if err := c.app.Org.SetServerAccountUser(c.ctx, actor, name, b); err != nil {
			return orgErr(err)
		}
	} else {
		return apiErr(400, "Send enforced, or username and server_account.", "SESSION_ISOLATION_INVALID")
	}
	out, err := c.sessionIsolationPayload()
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("isolation", out))
	return nil
}
