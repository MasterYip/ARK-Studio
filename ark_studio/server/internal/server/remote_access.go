// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Remote access and server mode for a personal ARK (Go only).
//
//   GET  /api/mobile/remote-access   accounts, tunnel and sign-in state (computer only)
//   POST /api/mobile/remote-access   {action: enable_accounts, username, password}
//                                    {action: disable_accounts}
//                                    {action: start, mode: quick|named, hostname, token}
//                                    {action: stop}
//
// A local ARK (the desktop app or `ark-server serve` on 127.0.0.1 without a
// public URL or accounts) can become a small server of its own:
//
//   - Server mode creates an owner account (username and password) with the
//     organization machinery (org.Bootstrap, auth.Manager) and switches the
//     server to account mode at runtime (App.SetAuth). Members, invite links
//     and project grants then work as on any server with sign-in.
//   - The computer's own window stays signed in: a trusted local request
//     (loopback peer and Host, or the desktop gate's cookie; never the tunnel
//     or a request carrying Cloudflare headers) acts as the owner. A browser
//     gets a remembered owner session cookie, other local clients (agent
//     CLIs, scripts) are bound to the owner for the request only.
//   - Remote access runs the Cloudflare Tunnel of mobile_tunnel.go: a quick
//     tunnel (random *.trycloudflare.com address, new on every start) or a
//     named tunnel (the user's token and hostname). Through the tunnel every
//     request needs a sign-in (tunnel_gate.go); /login is rate-limited there
//     and by auth.Manager's per-address and per-account lockout. Cookies are
//     Secure over the tunnel (requestScheme is https), invite links use the
//     tunnel address while it runs.
//   - Only the computer itself may read or change any of this (as for the
//     tunnel): a signed-in owner through the tunnel cannot turn it off or
//     lock the computer out.
//   - Turning server mode off stops the tunnel, signs every account out and
//     returns to local mode. The accounts stay in the organization database,
//     dormant: nobody can sign in while server mode is off, and turning it
//     on again restores the members and their grants. ark-server reads the
//     org option on start (cmd/ark-server/personal_server.go), so a dormant
//     organization starts in local mode instead of asking for a sign-in.
//
// A server started with accounts (--require-auth, ARK_AUTH_*, persisted
// owner without this option), a public URL, a non-loopback bind or a
// standby never offers any of this.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"arkstudio/go/internal/api/desktopgate"
	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/qr"
)

const (
	remoteAccessPath = "/api/mobile/remote-access"
	// PersonalServerOption is the org option holding server mode
	// ({"enabled", "owner"}); cmd/ark-server reads it before NewApp.
	PersonalServerOption = "personal_server"
	// PasswordMinLength is the shortest owner password server mode accepts.
	PasswordMinLength = 12
)

var remoteAccessGoOnly = []PortedRoute{{"goonly:exact:" + remoteAccessPath, "GET,HEAD,POST"}}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, remoteAccessGoOnly...) }

// PersonalServerSettings is the stored option.
type PersonalServerSettings struct {
	Enabled   bool   `json:"enabled"`
	Owner     string `json:"owner,omitempty"`
	ChangedAt string `json:"changed_at,omitempty"`
}

// ParsePersonalServer reads the option value ("" or malformed: off).
func ParsePersonalServer(raw string) (PersonalServerSettings, bool) {
	var s PersonalServerSettings
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &s) != nil {
		return PersonalServerSettings{}, false
	}
	s.Owner = pytext.Strip(s.Owner)
	return s, true
}

// personalServer is the App's server-mode state.
type personalServer struct {
	mu sync.Mutex  // serialises turning it on and off
	on atomic.Bool // account mode was switched on by server mode
}

func (a *App) personalSettings(ctx context.Context) PersonalServerSettings {
	raw, ok, err := a.Org.Option(ctx, PersonalServerOption)
	if err != nil || !ok {
		return PersonalServerSettings{}
	}
	s, _ := ParsePersonalServer(raw)
	return s
}

func (a *App) savePersonalSettings(ctx context.Context, actor string, s PersonalServerSettings) error {
	s.ChangedAt = clock.UTCNow()
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return a.Org.SetOption(ctx, actor, PersonalServerOption, string(raw), "org.personal_server",
		pyjson.NewObject("enabled", s.Enabled, "owner", s.Owner))
}

// localServer: loopback bind, no public URL, no proxy trust, not a standby.
func (a *App) localServer() (bool, string) {
	switch {
	case a.Cfg.ReadOnly:
		return false, "read_only"
	case !IsLoopbackHost(a.BindHost):
		return false, "not_loopback"
	case a.publicURL != "":
		return false, "public_url"
	case a.Cfg.TrustProxy:
		return false, "trust_proxy"
	}
	return true, ""
}

// personalAvailable reports whether this server may offer server mode: a
// local server in local mode, or one whose accounts server mode turned on.
func (a *App) personalAvailable() (bool, string) {
	if ok, reason := a.localServer(); !ok {
		return false, reason
	}
	if a.Auth() != nil && !a.personal.on.Load() {
		return false, "accounts"
	}
	return true, ""
}

// personalOn reports whether server mode is on (account mode on a local
// server, the computer's own window trusted as the owner).
func (a *App) personalOn() bool {
	if !a.personal.on.Load() || a.Auth() == nil {
		return false
	}
	ok, _ := a.localServer()
	return ok
}

// loadPersonalServer restores server mode on start (end of NewApp). When
// ark-server already built the owner's auth.Manager it is adopted; without
// one (tests, an embedding) it is built from the owner account.
func (a *App) loadPersonalServer(ctx context.Context) error {
	os.Remove(a.remoteAccessFile()) //nolint:errcheck // left by a server that did not stop cleanly
	s := a.personalSettings(ctx)
	if !s.Enabled || s.Owner == "" || a.Cfg.ReadOnly || a.publicURL != "" || a.Cfg.TrustProxy {
		return nil
	}
	if m := a.Auth(); m != nil {
		if strings.EqualFold(m.Username, s.Owner) {
			a.personal.on.Store(true)
		}
		return nil
	}
	if host := pytext.Strip(a.Cfg.Host); host != "" && !IsLoopbackHost(host) {
		return nil
	}
	row, ok, err := a.Org.Account(ctx, s.Owner)
	if err != nil || !ok {
		return err // no usable owner: stay in local mode
	}
	m, err := a.newPersonalAuth(row.Str("username"), row.Str("password_hash"))
	if err != nil {
		return err
	}
	a.personal.on.Store(true)
	a.SetAuth(m)
	return nil
}

func (a *App) newPersonalAuth(username, hash string) (*auth.Manager, error) {
	m, err := auth.NewManager(username, hash, auth.SessionTTLDefault)
	if err != nil {
		return nil, err
	}
	if err := m.EnablePersistence(a.Root); err != nil {
		return nil, err
	}
	m.SetAccounts(orgAccounts{a.Org})
	return m, nil
}

// PasswordProblem returns why password is too weak for an account that
// can be reached from the internet ("" when it is fine).
func PasswordProblem(username, password string) (string, string) {
	n := utf8.RuneCountInString(password)
	if n < PasswordMinLength {
		return "PASSWORD_TOO_SHORT", "Use at least 12 characters."
	}
	if len(password) > auth.PasswordMaxLength {
		return "PASSWORD_TOO_LONG", "The password is too long."
	}
	var lower, upper, digit, other bool
	distinct := map[rune]bool{}
	for _, r := range password {
		distinct[r] = true
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			other = true
		}
	}
	classes := 0
	for _, b := range []bool{lower, upper, digit, other} {
		if b {
			classes++
		}
	}
	if len(distinct) < 6 {
		return "PASSWORD_REPETITIVE", "The password repeats too few characters."
	}
	low := strings.ToLower(password)
	if u := strings.ToLower(pytext.Strip(username)); len(u) >= 3 && strings.Contains(low, u) {
		return "PASSWORD_HAS_USERNAME", "The password must not contain the username."
	}
	for _, common := range []string{"password", "passwort", "123456", "qwerty", "abcdef", "letmein", "arkstudio", "iloveyou"} {
		if strings.Contains(low, common) {
			return "PASSWORD_COMMON", "The password contains a common word or sequence."
		}
	}
	if classes < 3 && n < 16 {
		return "PASSWORD_WEAK", "Mix upper and lower case letters, digits and symbols, or use 16 characters or more."
	}
	return "", ""
}

// enablePersonal turns server mode on with username as the owner (created,
// or given this password when it exists from an earlier server mode).
func (a *App) enablePersonal(ctx context.Context, actor, username, password string) error {
	p := &a.personal
	p.mu.Lock()
	defer p.mu.Unlock()
	if ok, reason := a.personalAvailable(); !ok {
		return apiErr(409, "Server mode is only available on a local ARK ("+reason+").", "REMOTE_ACCESS_UNAVAILABLE")
	}
	if p.on.Load() {
		return apiErr(409, "Server mode is already on.", "SERVER_MODE_ON")
	}
	name, err := auth.ValidateUsername(username)
	if err != nil {
		return apiErr(400, "Usernames are 1-64 letters, digits or . _ @ + -", "INVALID_USERNAME")
	}
	if strings.EqualFold(name, org.LocalUsername) {
		return apiErr(400, "Choose a username other than \"local\".", "INVALID_USERNAME")
	}
	if code, msg := PasswordProblem(name, password); code != "" {
		return apiErr(400, msg, code)
	}
	if row, found, err := a.Org.UserByName(ctx, name); err != nil {
		return err
	} else if found {
		if pyjson.Truthy(row.Get("disabled")) {
			return apiErr(409, "This account is disabled. Choose another username.", "USERNAME_TAKEN")
		}
		role, _, err := a.Org.RoleFor(ctx, row.Str("username"))
		if err != nil {
			return err
		}
		if role != "owner" {
			return apiErr(409, "A member already uses this username. Choose another one.", "USERNAME_TAKEN")
		}
		name = row.Str("username")
	}
	hash, err := auth.HashPassword(password, auth.Iterations)
	if err != nil {
		return err
	}
	// The owner account and its grants: the same bootstrap as a server
	// started with --auth-user (sync: a returning owner gets this password).
	if err := a.Org.Bootstrap(ctx, name, hash, true, a.Projects.ListProjects()); err != nil {
		return err
	}
	m, err := a.newPersonalAuth(name, hash)
	if err != nil {
		return err
	}
	m.RevokeAll() // sessions saved by an earlier server mode do not come back
	if err := a.savePersonalSettings(ctx, actor, PersonalServerSettings{Enabled: true, Owner: name}); err != nil {
		return err
	}
	p.on.Store(true)
	a.SetAuth(m)
	a.noteRemoteAccess(a.mobilePublicURL()) // a phone tunnel may already run
	return nil
}

// disablePersonal stops remote access, signs everybody out and returns to
// local mode; the accounts stay, dormant.
func (a *App) disablePersonal(ctx context.Context, actor string) error {
	p := &a.personal
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.on.Load() {
		return nil
	}
	if err := a.applyTunnelSettings(ctx, actor, pyjson.NewObject("enabled", false)); err != nil {
		return err
	}
	s := a.personalSettings(ctx)
	m := a.Auth()
	if err := a.savePersonalSettings(ctx, actor, PersonalServerSettings{Enabled: false, Owner: s.Owner}); err != nil {
		return err
	}
	p.on.Store(false)
	a.SetAuth(nil)
	if m != nil {
		m.RevokeAll()
	}
	a.noteRemoteAccess("")
	return nil
}

// remoteAccessFile tells the desktop app's tray that remote access is on
// (ark_studio/desktop/src-tauri/src/remote_access.rs): {"on", "url"} while
// server mode is on and the tunnel has an address, absent otherwise.
func (a *App) remoteAccessFile() string {
	return filepath.Join(a.tunnelPrivateDir(), "remote-access.json")
}

// noteRemoteAccess writes or removes remoteAccessFile. It takes no tunnel
// lock (setTunnelURLLocked calls it).
func (a *App) noteRemoteAccess(url string) {
	path := a.remoteAccessFile()
	if url == "" || !a.personalOn() {
		os.Remove(path) //nolint:errcheck
		return
	}
	raw, err := json.Marshal(map[string]any{"on": true, "url": url})
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	os.WriteFile(path, raw, 0o600) //nolint:errcheck
}

// personalPublicURL is where remote people reach a personal server: the
// tunnel's address while it runs ("" otherwise).
func (a *App) personalPublicURL() string {
	if !a.personalOn() {
		return ""
	}
	u := pytext.Strip(a.mobilePublicURL())
	if u == "" {
		return ""
	}
	return strings.TrimRight(u, "/") + "/"
}

// -------------------------------------------------- the computer's window

// localBrowser: a browser page of this computer (the desktop window, or a
// same-origin page), not a script that merely connects from loopback.
func (c *reqCtx) localBrowser() bool {
	if desktopgate.Owner(c.r) {
		return true
	}
	site := strings.ToLower(pytext.Strip(c.header("Sec-Fetch-Site")))
	return site == "same-origin" || site == "none"
}

// personalLocalSession signs the computer's own browser window in as the
// owner while server mode is on (nil otherwise). The session is remembered
// and its cookie set on this response; one per request at most.
func (c *reqCtx) personalLocalSession(m *auth.Manager) *auth.Session {
	if c.localSession != nil {
		return c.localSession
	}
	if !c.app.personalOn() || !c.trustedLocal() || !c.localBrowser() {
		return nil
	}
	token, s := m.IssueSession(m.Username, true)
	c.w.Header().Add("Set-Cookie", m.CookieHeader(token, c.secure()))
	c.localSession = s
	return s
}

// personalLocalOwner binds a trusted local request without a session (an
// agent CLI, a script) to the owner for this request.
func (c *reqCtx) personalLocalOwner() bool {
	if !c.app.personalOn() || !c.trustedLocal() {
		return false
	}
	m := c.app.Auth()
	if m == nil {
		return false
	}
	c.user = m.Username
	return true
}

// personalHostGuard: on a personal server only the computer's own window and
// the owner may act on the computer itself (open files and links on it,
// terminals). Members reach the projects, not the computer.
func (c *reqCtx) personalHostGuard() error {
	if !c.app.personalOn() || c.trustedLocal() {
		return nil
	}
	if actor := c.actor(); actor != "" && c.mobileSession == nil && c.token == nil {
		if role, ok, err := c.app.Org.RoleFor(c.ctx, actor); err != nil {
			return err
		} else if ok && role == "owner" {
			return nil
		}
	}
	return apiErr(403, "Only the owner of this computer can open terminals or files on it.", "HOST_ACCESS_OWNER_ONLY")
}

func (c *reqCtx) personalTerminalGuard(path string) error {
	if !strings.Contains(path, "/terminals") {
		return nil
	}
	return c.personalHostGuard()
}

// ------------------------------------------------------------------ routes

func (c *reqCtx) remoteAccessGet() error {
	if viaTunnel(c.r) || c.mobileSession != nil || c.mobileToken() != "" || !c.trustedLocal() {
		c.ok(pyjson.NewObject("available", false, "reason", "not_local"))
		return nil
	}
	c.ok(c.app.remoteAccessStatus(c.ctx))
	return nil
}

func (a *App) remoteAccessStatus(ctx context.Context) *pyjson.Object {
	available, reason := a.personalAvailable()
	s := a.personalSettings(ctx)
	on := a.personalOn()
	accounts := pyjson.NewObject("enabled", on, "owner", nil, "dormant", !on && s.Owner != "", "previous_owner", nil,
		"sessions", int64(0), "signed_in", []any{})
	if s.Owner != "" {
		accounts.Set("previous_owner", s.Owner)
	}
	if m := a.Auth(); on && m != nil {
		accounts.Set("owner", m.Username)
		active := m.ActiveSessions()
		names := make([]string, 0, len(active))
		total := 0
		for name, n := range active {
			names = append(names, name)
			total += n
		}
		sort.Strings(names)
		accounts.Set("sessions", int64(total)).Set("signed_in", stringsToAny(names))
	}
	tunnel := a.tunnelStatus()
	if url, _ := tunnel.Value("url").(string); url != "" {
		if svg, err := qr.SVG(url); err == nil {
			tunnel.Set("qr_svg", svg)
		}
	}
	enabled, _ := tunnel.Value("enabled").(bool)
	return pyjson.NewObject("available", available, "reason", reason, "accounts", accounts, "tunnel", tunnel,
		"remote_access", on && enabled, "public_url", a.personalPublicURL(),
		"local_window_trusted", true, "password_min_length", int64(PasswordMinLength))
}

func (c *reqCtx) remoteAccessPost(body *pyjson.Object) error {
	if err := c.requireTunnelOwner(); err != nil {
		return err
	}
	a := c.app
	if ok, reason := a.personalAvailable(); !ok {
		return apiErr(409, "Remote access is only available on a local ARK ("+reason+").", "REMOTE_ACCESS_UNAVAILABLE")
	}
	actor := c.actor()
	switch action := pytext.Strip(strOrEmptyAny(body.Value("action"))); action {
	case "enable_accounts":
		password := strOrEmptyAny(body.Value("password"))
		if err := a.enablePersonal(c.ctx, actor, strOrEmptyAny(body.Value("username")), password); err != nil {
			return err
		}
		// This window stays signed in as the owner from now on.
		if m := a.Auth(); m != nil {
			c.personalLocalSession(m)
		}
	case "disable_accounts":
		if err := a.disablePersonal(c.ctx, actor); err != nil {
			return err
		}
	case "start":
		if !a.personalOn() {
			return apiErr(409, "Create the account first: remote access always needs a sign-in.", "ACCOUNT_REQUIRED")
		}
		mode := pytext.Strip(strOrEmptyAny(body.Value("mode")))
		if mode == "" {
			mode = "quick"
		}
		tb := pyjson.NewObject("enabled", true, "mode", mode, "restart", true)
		if mode == "named" {
			host := pytext.Strip(strOrEmptyAny(body.Value("hostname")))
			token := pytext.Strip(strOrEmptyAny(body.Value("token")))
			if host == "" {
				return apiErr(400, "Enter the tunnel's public hostname, such as ark.example.com.", "INVALID_TUNNEL_HOST")
			}
			if token == "" && a.readTunnelToken() == "" {
				return apiErr(400, "Paste the tunnel token from the Cloudflare dashboard.", "TUNNEL_TOKEN_REQUIRED")
			}
			tb.Set("hostname", host)
			if token != "" {
				tb.Set("token", token)
			}
		}
		if err := a.applyTunnelSettings(c.ctx, actor, tb); err != nil {
			return err
		}
	case "stop":
		if err := a.applyTunnelSettings(c.ctx, actor, pyjson.NewObject("enabled", false)); err != nil {
			return err
		}
	default:
		return apiErr(400, "action must be enable_accounts, disable_accounts, start or stop", "INVALID_ACTION")
	}
	c.ok(a.remoteAccessStatus(c.ctx))
	return nil
}
