// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// A member's own Linux account for terminals (Go only; docs/operations/
// accounts-and-access.md "Your own Linux account").
//
//   GET  /api/personal/terminal-account   my linked account and whether it can be used
//   POST /api/personal/terminal-account   {account: "bob"} links it, {account: ""} unlinks
//
// A member links an existing account of the server by name; ARK never
// asks for, sends or keeps its password. Each terminal then signs in to
// it: su asks for the password inside the terminal and starts the
// account's shell only when the operating system accepts it
// (linuxacct/signin.go); a wrong password ends the terminal. A server
// that runs as root asks from the unprivileged nobody account, so su
// cannot skip the password.
//
// Rules: root, system accounts (uid below 1000) and the account ARK runs
// as are refused. An account another member already uses (their own, or
// an isolation account assigned to them) waits for an organization admin
// (POST /api/org/terminal {link: {username, approve}}). Five failed
// sign-ins in 15 minutes, per member and per account, pause sign-ins; one
// sign-in at a time per member; ten link changes an hour per member.
// Linking, unlinking, approvals and every sign-in and failed sign-in go to
// the audit log, never a password.
//
// The own account comes first when a member opens a terminal; then any legacy
// isolation account still present in the org DB's retired `linux_accounts`
// table (kept read-only for backward compatibility with pre-existing DBs —
// session-level Linux isolation assignment UI is retired; new accounts are
// linked via /api/personal/terminal-account), then the server's terminal
// account, and last the server's own account (terminal_settings.go), which is
// refused when the server runs as root or can use sudo without a password,
// except for the organization owner.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/linuxacct"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/workspace"
)

const terminalAccountPath = "/api/personal/terminal-account"

var terminalAccountGoOnly = []PortedRoute{
	{"goonly:exact:" + terminalAccountPath, "GET,HEAD,POST"},
}

// Limits of sign-ins and link changes.
const (
	signInMaxFailures = 5
	signInWindow      = 15 * time.Minute
	linkMaxChanges    = 10
	linkWindow        = time.Hour
)

// Test seams: su (and setpriv for a root server), the account checks, and
// whether this host links own accounts at all (Linux only).
var (
	lookupSignInTools   = linuxacct.LookupSignInTools
	validateOwnAccount  = linuxacct.ValidateOwn
	ownAccountsPossible = func() bool { return runtime.GOOS == "linux" }
)

// attemptLimiter counts events per key in a sliding window.
type attemptLimiter struct {
	mu     sync.Mutex
	events map[string][]time.Time
	now    func() time.Time
}

func (l *attemptLimiter) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

func (l *attemptLimiter) recent(key string, window time.Duration, now time.Time) []time.Time {
	if l.events == nil {
		l.events = map[string][]time.Time{}
	}
	ev := l.events[key]
	for len(ev) > 0 && now.Sub(ev[0]) >= window {
		ev = ev[1:]
	}
	if len(ev) == 0 {
		delete(l.events, key)
	} else {
		l.events[key] = ev
	}
	return ev
}

// wait is how long until key is below limit again (0 = it is).
func (l *attemptLimiter) wait(limit int, window time.Duration, keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	var longest time.Duration
	for _, k := range keys {
		ev := l.recent(k, window, now)
		if len(ev) >= limit {
			longest = max(longest, ev[len(ev)-limit].Add(window).Sub(now))
		}
	}
	return longest
}

func (l *attemptLimiter) add(window time.Duration, keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	for _, k := range keys {
		l.events[k] = append(l.recent(k, window, now), now)
	}
}

func (l *attemptLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.events, key)
}

// terminalSignIns is the server's memory of sign-in failures and link changes.
type terminalSignIns struct {
	failures attemptLimiter
	links    attemptLimiter
}

func signInKeys(actor, account string) []string {
	return []string{"member:" + strings.ToLower(actor), "account:" + account}
}

// waitMinutes rounds d up to whole minutes.
func waitMinutes(d time.Duration) int { return max(1, int((d+time.Minute-1)/time.Minute)) }

// signInWaitErr refuses a sign-in after too many failures.
func (a *App) signInWaitErr(actor, account string) error {
	if d := a.signIns.failures.wait(signInMaxFailures, signInWindow, signInKeys(actor, account)...); d > 0 {
		return apiErr(429, fmt.Sprintf("Too many failed sign-ins to '%s'. Try again in %d min.", account, waitMinutes(d)),
			"TERMINAL_SIGNIN_LOCKED")
	}
	return nil
}

// ------------------------------------------------- the server's own account

// serverCanSudo reports whether the server's account can use sudo without
// a password (a test seam; probed at most every few minutes).
var serverCanSudo = func() bool { return sudoProbe.get() }

type cachedProbe struct {
	mu  sync.Mutex
	at  time.Time
	val bool
}

var sudoProbe cachedProbe

func (p *cachedProbe) get() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.at.IsZero() && time.Since(p.at) < 5*time.Minute {
		return p.val
	}
	p.val, p.at = probePasswordlessSudo(), time.Now()
	return p.val
}

// probePasswordlessSudo runs `sudo -n true`: it succeeds only when the
// server's account may use sudo without a password.
func probePasswordlessSudo() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	sudo := linuxacct.SudoBinary()
	if sudo == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, sudo, "-n", "true").Run() == nil
}

const msgTerminalPrivileged = "This server's account can use sudo without a password, so a terminal as that account " +
	"would have full control of the server; only the organization owner may open one. Link your own Linux account " +
	"in Settings › Profile & account, or ask an organization admin for a terminal account."

// serverAccountCheck: may actor get a shell (or a command) as the
// server's own account? Never on a root server; on a server whose account
// can use sudo without a password only the organization owner, or the
// person at the computer in local mode.
func (c *reqCtx) serverAccountCheck() error {
	if serverIsRoot() {
		return apiErr(403, msgTerminalRoot, "TERMINAL_ROOT")
	}
	if c.app.Auth() == nil || c.app.Org == nil || !serverCanSudo() {
		return nil
	}
	role, _, err := c.app.Org.RoleFor(c.ctx, c.actor())
	if err != nil {
		return err
	}
	if role == "owner" {
		return nil
	}
	return apiErr(403, msgTerminalPrivileged, "TERMINAL_SERVER_PRIVILEGED")
}

// ------------------------------------------------- personal API

func linuxAPIErr(err error) error {
	var le *linuxacct.Error
	if errors.As(err, &le) {
		return apiErr(le.Status, le.Message, le.Code)
	}
	return err
}

// terminalAccountGuard: a signed-in person in an ARK window.
func (c *reqCtx) terminalAccountGuard() (string, error) {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" || c.taskReadSession() != nil {
		return "", apiErr(403, "Agent and task tokens cannot change Linux accounts.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return "", apiErr(403, "A paired device cannot change Linux accounts.", "MOBILE_ADMIN_BLOCKED")
	}
	if c.app.Auth() == nil || c.app.Org == nil {
		return "", apiErr(400, "Your own Linux account is for servers with sign-in.", "TERMINAL_ACCOUNT_LOCAL")
	}
	if c.session == nil || c.actor() == "" {
		return "", apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	return c.actor(), nil
}

func (c *reqCtx) terminalAccountPayload(actor string) (*pyjson.Object, error) {
	link, err := c.app.Org.TerminalLinkFor(c.ctx, actor)
	if err != nil {
		return nil, err
	}
	settings, err := c.app.terminalSettings(c.ctx)
	if err != nil {
		return nil, err
	}
	out := link.Public().Set("supported", ownAccountsPossible()).Set("terminal_enabled", settings.Enabled).
		Set("server_is_root", serverIsRoot())
	available, reason := true, ""
	if _, err := lookupSignInTools(serverIsRoot()); err != nil {
		available, reason = false, err.Error()
	}
	out.Set("signin_available", available).Set("signin_unavailable", reason)
	var wait time.Duration
	if link.Account != "" {
		wait = c.app.signIns.failures.wait(signInMaxFailures, signInWindow, signInKeys(actor, link.Account)...)
	}
	out.Set("locked_seconds", int64(wait/time.Second))
	return out, nil
}

func (c *reqCtx) terminalAccountGet() error {
	actor, err := c.terminalAccountGuard()
	if err != nil {
		return err
	}
	out, err := c.terminalAccountPayload(actor)
	if err != nil {
		return orgErr(err)
	}
	c.ok(pyjson.NewObject("terminal_account", out))
	return nil
}

func (c *reqCtx) terminalAccountPost() error {
	actor, err := c.terminalAccountGuard()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	raw, ok := body.Get("account")
	if !ok {
		return apiErr(400, "account is required (an empty name unlinks).", "LINUX_ACCOUNT_REQUIRED")
	}
	account := pytext.Strip(pyjson.Str(orEmpty(raw)))
	key := "member:" + strings.ToLower(actor)
	if c.app.signIns.links.wait(linkMaxChanges, linkWindow, key) > 0 {
		return apiErr(429, "Too many Linux account changes. Try again later.", "TERMINAL_ACCOUNT_RATE_LIMITED")
	}
	c.app.signIns.links.add(linkWindow, key)
	if account == "" {
		if err := c.app.Org.UnlinkTerminalAccount(c.ctx, actor); err != nil {
			return orgErr(err)
		}
	} else {
		if !ownAccountsPossible() {
			return apiErr(400, "Linux accounts can only be linked on a Linux server.", "TERMINAL_ACCOUNT_UNSUPPORTED")
		}
		info, err := validateOwnAccount(account)
		if err != nil {
			return linuxAPIErr(err)
		}
		if _, err := c.app.Org.LinkTerminalAccount(c.ctx, actor, info.Account); err != nil {
			return orgErr(err)
		}
	}
	out, err := c.terminalAccountPayload(actor)
	if err != nil {
		return orgErr(err)
	}
	c.ok(pyjson.NewObject("terminal_account", out))
	return nil
}

// terminalLinksPayload lists every member's own account (org admin view).
func (c *reqCtx) terminalLinksPayload() ([]any, error) {
	links, err := c.app.Org.TerminalLinks(c.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(links))
	for i, l := range links {
		out[i] = l.Public()
	}
	return out, nil
}

// terminalLinkDecision is POST /api/org/terminal {link: {username, account?, approve}}.
func (c *reqCtx) terminalLinkDecision(v any) error {
	obj, ok := v.(*pyjson.Object)
	if !ok {
		return apiErr(400, "link must be an object {username, approve}.", "INVALID_LINK")
	}
	username := pytext.Strip(pyjson.Str(orEmpty(obj.Value("username"))))
	if username == "" {
		return apiErr(400, "username is required.", "INVALID_LINK")
	}
	account := pytext.Strip(pyjson.Str(orEmpty(obj.Value("account"))))
	approve := pyBoolArg(obj.Value("approve"))
	if approve {
		link, err := c.app.Org.TerminalLinkFor(c.ctx, username)
		if err != nil {
			return orgErr(err)
		}
		if link.Account != "" {
			if _, err := validateOwnAccount(link.Account); err != nil {
				return linuxAPIErr(err)
			}
		}
	}
	if _, err := c.app.Org.DecideTerminalLink(c.ctx, c.actor(), username, account, approve); err != nil {
		return orgErr(err)
	}
	return nil
}

// ------------------------------------------------- opening a terminal

// ownTerminalSpec fills spec for a terminal that signs in to actor's own
// account. ok is false when actor has no linked account.
func (c *reqCtx) ownTerminalSpec(actor string, spec *workspace.ShellSpec) (bool, error) {
	if c.app.Auth() == nil || c.app.Org == nil || actor == "" || !ownAccountsPossible() {
		return false, nil
	}
	link, err := c.app.Org.TerminalLinkFor(c.ctx, actor)
	if err != nil {
		return false, orgErr(err)
	}
	if link.Account == "" || link.Status != org.TerminalLinked {
		return false, nil
	}
	info, err := validateOwnAccount(link.Account)
	if err != nil {
		return false, linuxAPIErr(err)
	}
	tools, err := lookupSignInTools(serverIsRoot())
	if err != nil {
		return false, linuxAPIErr(err)
	}
	if err := c.app.signInWaitErr(actor, info.Account); err != nil {
		return false, err
	}
	if c.app.Shells.PendingSignIns(actor) > 0 {
		return false, apiErr(409, "Another terminal is waiting for your password. Finish or close it first.",
			"TERMINAL_SIGNIN_PENDING")
	}
	spec.Account, spec.AccountHome, spec.SignIn = info.Account, info.Home, &tools
	return true, nil
}

// onSignInEvent audits sign-ins and counts failures.
func (a *App) onSignInEvent(ctx context.Context, e workspace.ShellEvent) {
	s := e.Shell
	switch {
	case e.Action == "signin":
		a.signIns.failures.reset("member:" + strings.ToLower(s.Creator))
		a.auditShell(ctx, "terminal.signin", s.Creator, s.ProjectID, pyjson.NewObject("terminal", s.ID, "account", s.Account))
	case e.Action == "close" && e.Reason == "signin_failed":
		a.signIns.failures.add(signInWindow, signInKeys(s.Creator, s.Account)...)
		a.auditShell(ctx, "terminal.signin_failed", s.Creator, s.ProjectID, pyjson.NewObject("terminal", s.ID,
			"account", s.Account, "exit_code", int64(e.ExitCode)))
	}
}
