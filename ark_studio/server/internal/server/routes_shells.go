// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Interactive terminals of the Editor's Terminal panel (Go only; the
// interactive shell lives in internal/workspace/shell.go).
//
//   GET  /api/workspace/terminals/shells                 my terminals in this project, the shells on offer
//   POST /api/workspace/terminals/shells                 {cwd, shell, cols, rows, title} -> a new terminal
//   POST /api/workspace/terminals/shells/{id}/ticket     a one-time ticket for the WebSocket
//   POST /api/workspace/terminals/shells/{id}/rename     {title}
//   POST /api/workspace/terminals/shells/{id}/kill       hang up (an ended one is forgotten)
//   GET  /api/workspace/terminals/shells/{id}/ws?ticket=&offset=   WebSocket: the terminal's bytes
//
// Terminals are off until the server switch is on (terminal_settings.go,
// GET /api/org/terminal); the list then answers {enabled: false} and the
// rest TERMINAL_DISABLED.
//
// Who: the same as the one-command terminal: project admins, and on a
// personal server only the computer's owner (personalTerminalGuard). Agent
// and read tokens cannot open terminals; each terminal belongs to the
// person who opened it and only they can attach to it. The Linux account:
//  1. the account the person linked as their own (terminal_account.go):
//     the terminal signs in with su, and the OS asks for its password;
//  2. with session isolation (session_isolation.go, D-0044) the person's
//     isolation account, exactly like their agent sessions; refused when
//     they have none, never falling back to the server account;
//  3. the server's terminal account when one is set (terminal_settings.go);
//  4. the server's own account, but never as root (TERMINAL_ROOT), and when
//     it can use sudo without a password only for the organization owner
//     (TERMINAL_SERVER_PRIVILEGED).
//
// The WebSocket is authorised by a ticket: a POST (same-origin, CSRF
// checked, with the tab's project header) issues it for one terminal and
// one person; it is good once, for a minute. The upgrade also checks the
// Origin. Opening and ending a terminal go to the audit log; what is typed
// is never logged.
//
// Messages: the server sends {"type":"hello","terminal":{...},"offset":N,
// "reset":bool} first, then binary frames of output (contiguous from
// offset), and {"type":"exit","code":N,"reason":"..."} at the end. The
// client sends binary frames of input and {"type":"resize","cols","rows"}.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/linuxacct"
	"arkstudio/go/internal/workspace"
	"arkstudio/go/internal/wsock"
)

const shellsPath = "/api/workspace/terminals/shells"

var (
	reShell       = pyRe(`^/api/workspace/terminals/shells/([A-Za-z0-9_]+)/(ticket|rename|kill)$`, false)
	reShellSocket = pyRe(`^/api/workspace/terminals/shells/([A-Za-z0-9_]+)/ws$`, false)
)

var shellRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + shellsPath, "GET,HEAD,POST"},
	{`goonly:regex:^/api/workspace/terminals/shells/([A-Za-z0-9_]+)/(ticket|rename|kill)$`, "POST"},
	{`goonly:regex:^/api/workspace/terminals/shells/([A-Za-z0-9_]+)/ws$`, "GET"},
}

const shellTicketTTL = time.Minute

type shellTicket struct {
	shellID, actor string
	expires        time.Time
}

type shellTickets struct {
	mu sync.Mutex
	m  map[string]shellTicket
}

func (t *shellTickets) issue(shellID, actor string) string {
	b := make([]byte, 24)
	rand.Read(b) //nolint:errcheck
	token := hex.EncodeToString(b)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]shellTicket{}
	}
	now := time.Now()
	for k, v := range t.m {
		if now.After(v.expires) {
			delete(t.m, k)
		}
	}
	t.m[token] = shellTicket{shellID, actor, now.Add(shellTicketTTL)}
	return token
}

// take consumes a ticket.
func (t *shellTickets) take(token string) (shellTicket, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.m[token]
	delete(t.m, token)
	if !ok || time.Now().After(v.expires) {
		return shellTicket{}, false
	}
	return v, true
}

func isShellPath(path string) bool {
	return path == shellsPath || strings.HasPrefix(path, shellsPath+"/")
}

// shellAccessCheck: people in an ARK window only, never an agent or read token.
func (c *reqCtx) shellAccessCheck() error {
	if err := c.rejectTaskAgentReadToken("task-agent read tokens cannot open terminals"); err != nil {
		return err
	}
	if c.token != nil || c.taskReadSession() != nil || c.agentToken() != "" {
		return apiErr(403, "Terminals are for people in the ARK window; agent tokens cannot open them.", "TERMINAL_TOKEN")
	}
	return nil
}

// shellOptions are the shells the New Terminal menu offers.
func shellOptions() []any {
	if runtime.GOOS == "windows" {
		return []any{"pwsh", "powershell", "cmd"}
	}
	return []any{}
}

func (c *reqCtx) shellsGet(path string) error {
	if reShellSocket.MatchString(path) {
		return c.shellSocket(reShellSocket.FindStringSubmatch(path)[1])
	}
	if path != shellsPath {
		return apiErr(404, "Unknown workspace endpoint: "+path, "")
	}
	if err := c.shellAccessCheck(); err != nil {
		return err
	}
	p, err := c.require("admin")
	if err != nil {
		return err
	}
	settings, err := c.app.terminalSettings(c.ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		c.ok(pyjson.NewObject("enabled", false, "terminals", []any{}, "shells", []any{}, "platform", runtime.GOOS,
			"message", msgTerminalDisabled, "can_enable", c.canChangeTerminalSettings() == nil))
		return nil
	}
	out := c.app.Shells.List(p.ID(), c.actor())
	out.Set("enabled", true).Set("shells", shellOptions()).Set("platform", runtime.GOOS)
	c.ok(out)
	return nil
}

func (c *reqCtx) shellsPost(path string) error {
	if err := c.shellAccessCheck(); err != nil {
		return err
	}
	p, err := c.require("admin")
	if err != nil {
		return err
	}
	settings, err := c.terminalEnabledCheck()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	if path == shellsPath {
		return c.shellCreate(p.ID(), p.Path, settings, body)
	}
	m := reShell.FindStringSubmatch(path)
	if m == nil {
		return apiErr(404, "Unknown workspace endpoint: "+path, "")
	}
	s, err := c.app.Shells.Get(m[1], p.ID(), c.actor())
	if err != nil {
		return err
	}
	switch m[2] {
	case "ticket":
		ticket := c.app.shellTickets.issue(s.ID, c.actor())
		c.ok(pyjson.NewObject("ticket", ticket, "expires_in", int64(shellTicketTTL/time.Second),
			"url", shellsPath+"/"+s.ID+"/ws", "terminal", s.Public()))
	case "rename":
		if err := s.Rename(pyjson.Str(body.Value("title"))); err != nil {
			return err
		}
		c.ok(pyjson.NewObject("terminal", s.Public()))
	case "kill":
		c.app.Shells.Close(s)
		c.ok(pyjson.NewObject("terminal", s.Public(), "closed", true))
	}
	return nil
}

func (c *reqCtx) shellCreate(projectID, projectPath string, settings terminalSettings, body *pyjson.Object) error {
	actor := c.actor()
	spec := workspace.ShellSpec{ProjectID: projectID, ProjectPath: projectPath, Cwd: body.Value("cwd"),
		Creator: actor, Shell: pyjson.Str(orEmpty(body.Value("shell"))), Cols: body.Value("cols"), Rows: body.Value("rows"),
		Title: pyjson.Str(orEmpty(body.Value("title")))}
	// The member's own account first: the terminal signs in with its
	// password (terminal_account.go).
	own, err := c.ownTerminalSpec(actor, &spec)
	if err != nil {
		return err
	}
	var linux sessionLinux
	if own {
		linux = sessionLinux{Account: spec.Account, Reason: "own"}
	} else if linux, err = c.app.sessionLinuxFor(c.ctx, actor); err != nil {
		return err
	}
	if linux.Account == "" && settings.Account != "" && runtime.GOOS == "linux" {
		linux = sessionLinux{Account: settings.Account, Reason: "terminal_account"}
	}
	if linux.Account == "" {
		if err := c.serverAccountCheck(); err != nil {
			return err
		}
	}
	if linux.Account != "" && !own {
		info, err := linuxacct.Preflight(linux.Account, projectPath)
		if err != nil {
			var le *linuxacct.Error
			if errors.As(err, &le) {
				return apiErr(le.Status, le.Message, le.Code)
			}
			return err
		}
		spec.Account, spec.AccountHome = linux.Account, info.Home
	}
	s, err := c.app.Shells.Create(spec)
	if err != nil {
		return err
	}
	c.auditShell("terminal.open", actor, projectID, pyjson.NewObject("terminal", s.ID, "cwd", s.Cwd,
		"shell", s.Public().Value("shell"), "account", s.Account, "linux", linux.Reason, "ip", c.clientIP()))
	c.ok(pyjson.NewObject("terminal", s.Public()))
	return nil
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// auditShell records a terminal event in the organization audit log
// (best effort; a standby cannot write it).
func (c *reqCtx) auditShell(action, actor, projectID string, detail *pyjson.Object) {
	c.app.auditShell(c.ctx, action, actor, projectID, detail)
}

func (a *App) auditShell(ctx context.Context, action, actor, projectID string, detail *pyjson.Object) {
	if a.Cfg.ReadOnly || a.Org == nil || actor == "" {
		return
	}
	id, err := a.Org.UserIDFor(ctx, actor)
	if err != nil || id == "" {
		return
	}
	_ = a.Org.Log(ctx, id, action, projectID, detail)
}

// onShellEvent audits the end of a terminal and own-account sign-ins.
func (a *App) onShellEvent(e workspace.ShellEvent) {
	if e.Action == "open" {
		return
	}
	s := e.Shell
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a.onSignInEvent(ctx, e)
	if e.Action != "close" {
		return
	}
	a.auditShell(ctx, "terminal.close", s.Creator, s.ProjectID, pyjson.NewObject("terminal", s.ID,
		"reason", e.Reason, "exit_code", int64(e.ExitCode), "seconds", int64(time.Since(s.Created)/time.Second)))
}

type shellControl struct {
	Type string `json:"type"`
	Cols any    `json:"cols"`
	Rows any    `json:"rows"`
}

// shellSocket is the WebSocket of one terminal.
func (c *reqCtx) shellSocket(id string) error {
	if err := c.shellAccessCheck(); err != nil {
		return err
	}
	// Any attempt uses the ticket up, also a refused one.
	ticket, ok := c.app.shellTickets.take(c.query.First("ticket", ""))
	if _, err := c.terminalEnabledCheck(); err != nil {
		return err
	}
	if !c.sameOrigin() || c.header("Origin") == "" {
		return apiErr(403, "Cross-origin terminal connections are rejected", "")
	}
	if !ok || ticket.shellID != id || !strings.EqualFold(ticket.actor, c.actor()) {
		return apiErr(403, "The terminal ticket is missing, used or expired. Reconnect.", "TERMINAL_TICKET")
	}
	s := c.app.Shells.Lookup(id)
	if s == nil {
		return apiErr(404, "terminal not found", "")
	}
	if !wsock.IsUpgrade(c.r) {
		return apiErr(426, "a WebSocket handshake is required", "")
	}
	offset := c.qInt("offset", 0, 0, 1<<62)
	c.detachFromRequestLimits()
	conn, err := wsock.Accept(c.w, c.r)
	if err != nil {
		return nil // Accept answered
	}
	c.app.serveShell(conn, s, offset)
	return nil
}

const shellChunk = 64 * 1024

const msgTerminalRoot = "This server runs as root and terminals never do. Link your own Linux account in Settings › Profile & account, " +
	"or ask an organization admin for a terminal account."

func (a *App) serveShell(conn *wsock.Conn, s *workspace.Shell, offset int64) {
	wake, detach := s.Attach()
	defer detach()
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			op, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if op == wsock.OpBinary {
				if len(data) > 0 && s.Write(data) != nil {
					return
				}
				continue
			}
			var msg shellControl
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "resize":
				s.Resize(jsonNumber(msg.Cols), jsonNumber(msg.Rows)) //nolint:errcheck // a bad size is ignored
			case "ping":
				conn.WriteMessage(wsock.OpText, []byte(`{"type":"pong"}`)) //nolint:errcheck
			}
		}
	}()
	send := func(v *pyjson.Object) bool { return conn.WriteMessage(wsock.OpText, pyjson.Dumps(v)) == nil }
	data, next, reset := s.ReadFrom(offset, shellChunk)
	if !send(pyjson.NewObject("type", "hello", "terminal", s.Public(), "offset", next-int64(len(data)), "reset", reset)) {
		conn.Close(wsock.CloseGoingAway, "")
		return
	}
	offset = next
	if len(data) > 0 && conn.WriteMessage(wsock.OpBinary, data) != nil {
		conn.Close(wsock.CloseGoingAway, "")
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		// Everything there is, in chunks.
		for {
			data, next, _ := s.ReadFrom(offset, shellChunk)
			if len(data) == 0 {
				break
			}
			if conn.WriteMessage(wsock.OpBinary, data) != nil {
				conn.Close(wsock.CloseGoingAway, "")
				return
			}
			offset = next
		}
		if !s.Running() && offset >= s.Offset() {
			code, _ := s.ExitCode()
			send(pyjson.NewObject("type", "exit", "code", int64(code), "reason", s.Public().Value("reason")))
			conn.Close(wsock.CloseNormal, "exited")
			return
		}
		select {
		case <-wake:
		case <-s.Done():
		case <-ping.C:
			if conn.Ping() != nil {
				conn.Close(wsock.CloseGoingAway, "")
				return
			}
		case <-readerDone:
			conn.Close(wsock.CloseNormal, "")
			return
		case <-a.Streams.Done():
			conn.Close(wsock.CloseGoingAway, "server shutting down")
			return
		}
	}
}

// jsonNumber turns a decoded JSON number into the int64 terminalSize expects.
func jsonNumber(v any) any {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return v
}
