// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Several signed-in accounts per browser (Go only): the account menu lists
// the accounts that signed in on this browser and switches between them with
// one click.  The browser keeps the other accounts' session tokens in the
// HttpOnly ark_accounts cookie (internal/auth/accounts.go); every token is
// authenticated on each use, so an expired, signed-out or revoked session
// (password change, disabled account) drops out of the list by itself.
//
//	GET  /api/auth/accounts  the signed-in accounts, the active one first
//	POST /api/auth/switch    {"username"}: make another signed-in account active
//	POST /api/auth/logout    {"all": true} signs out every account of the browser
//
// Signing in while another account is signed in (the login page with ?add=1)
// keeps both.  Mobile pairings (ark_mobile) are separate and unaffected.

import (
	"strings"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/org"
)

const (
	authAccountsPath = "/api/auth/accounts"
	authSwitchPath   = "/api/auth/switch"
)

// authSwitchGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var authSwitchGoOnly = []PortedRoute{
	{"goonly:exact:" + authAccountsPath, "GET,HEAD"},
	{"goonly:exact:" + authSwitchPath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, authSwitchGoOnly...) }

// browserAccount is one valid session of this browser.
type browserAccount struct {
	token   string
	session *auth.Session
}

// browserAccounts returns this browser's valid sessions, one per account:
// the active one (ark_session) first when it is valid, then the remembered
// ones, most recent first.  active reports whether the first is ark_session.
func (c *reqCtx) browserAccounts() (list []browserAccount, active bool, err error) {
	cookie := c.header("Cookie")
	current := auth.ParseCookie(cookie, auth.CookieName)
	tokens := c.app.Auth().AccountTokens(auth.ParseCookie(cookie, auth.AccountsCookieName))
	if current != "" {
		tokens = append([]string{current}, tokens...)
	}
	seen := map[string]bool{}
	for i, token := range tokens {
		if i > 0 && token == current {
			continue
		}
		s, err := c.app.Auth().Authenticate(c.ctx, token)
		if err != nil {
			return nil, false, err
		}
		if s == nil || seen[s.Username] {
			continue
		}
		seen[s.Username] = true
		if i == 0 && token == current {
			active = true
		}
		list = append(list, browserAccount{token, s})
	}
	return list, active, nil
}

func (c *reqCtx) hasAccountsCookie() bool {
	return auth.ParseCookie(c.header("Cookie"), auth.AccountsCookieName) != ""
}

// accountCookies makes list[0] the active session and remembers the rest;
// an empty list signs the browser out.
func (c *reqCtx) accountCookies(list []browserAccount) headerList {
	a, secure := c.app.Auth(), c.secure()
	var headers headerList
	if len(list) == 0 {
		headers = headerList{{"Set-Cookie", a.ClearCookieHeader(secure)}}
	} else {
		headers = headerList{{"Set-Cookie", a.CookieHeader(list[0].token, secure)}}
	}
	if len(list) > 1 {
		tokens := make([]string, len(list))
		for i, acc := range list {
			tokens[i] = acc.token
		}
		headers = append(headers, [2]string{"Set-Cookie", a.AccountsCookieHeader(tokens, secure)})
	} else if c.hasAccountsCookie() {
		headers = append(headers, [2]string{"Set-Cookie", a.ClearAccountsCookieHeader(secure)})
	}
	return headers
}

// loginCookies is the Set-Cookie of a successful sign-in: the new session
// is active and the browser's other signed-in accounts stay remembered.  An
// older session of the same account is signed out; past MaxAccounts the
// least recently used account is signed out.
func (c *reqCtx) loginCookies(token string, s *auth.Session) (headerList, error) {
	prev, _, err := c.browserAccounts()
	if err != nil {
		return nil, err
	}
	list := []browserAccount{{token, s}}
	for _, acc := range prev {
		if acc.session.Username == s.Username {
			c.app.Auth().Revoke(acc.token)
			continue
		}
		list = append(list, acc)
	}
	for len(list) > auth.MaxAccounts {
		c.app.Auth().Revoke(list[len(list)-1].token)
		list = list[:len(list)-1]
	}
	if len(list) > 1 {
		c.auditAccount("auth.account.add", s.Username, pyjson.NewObject("signed_in", int64(len(list))))
	}
	return c.accountCookies(list), nil
}

// signOutCookies signs out the active account (all: every account of this
// browser) and returns the cookies plus the account that is active next ("").
func (c *reqCtx) signOutCookies(all bool) (headerList, bool, string, error) {
	current := auth.ParseCookie(c.header("Cookie"), auth.CookieName)
	list, active, err := c.browserAccounts()
	if err != nil {
		return nil, false, "", err
	}
	revoked := c.app.Auth().Revoke(current)
	if active {
		list = list[1:]
	}
	if all {
		for _, acc := range list {
			c.app.Auth().Revoke(acc.token)
		}
		list = nil
	}
	next := ""
	if len(list) > 0 {
		next = list[0].session.Username
	}
	return c.accountCookies(list), revoked, next, nil
}

// auditAccount records a sign-in with several accounts or a switch in the
// organization audit log (best effort: a standby cannot write it).
func (c *reqCtx) auditAccount(action, user string, detail *pyjson.Object) {
	if c.app.Cfg.ReadOnly || c.app.Org == nil {
		return
	}
	id, err := c.app.Org.UserIDFor(c.ctx, user)
	if err != nil || id == "" {
		return
	}
	if detail == nil {
		detail = pyjson.NewObject()
	}
	detail.Set("ip", c.clientIP())
	_ = c.app.Org.Log(c.ctx, id, action, "", detail)
}

// accountCards are the public profile cards of list (no tokens).
func (c *reqCtx) accountCards(list []browserAccount, active bool) ([]any, error) {
	out := []any{}
	for i, acc := range list {
		row, ok, err := c.app.Org.UserByName(c.ctx, acc.session.Username)
		if err != nil {
			return nil, err
		}
		var card *pyjson.Object
		if ok {
			card = org.UserCard(row)
		} else {
			card = pyjson.NewObject("username", acc.session.Username, "display_name", acc.session.Username)
		}
		card.Set("current", i == 0 && active)
		out = append(out, card)
	}
	return out, nil
}

// authAccountsGet is GET /api/auth/accounts.
func (c *reqCtx) authAccountsGet() error {
	if c.app.Auth() == nil {
		c.ok(pyjson.NewObject("enabled", false, "accounts", []any{}, "max", int64(auth.MaxAccounts)))
		return nil
	}
	list, active, err := c.browserAccounts()
	if err != nil {
		return err
	}
	if !active {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	cards, err := c.accountCards(list, active)
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("enabled", true, "accounts", cards, "max", int64(auth.MaxAccounts)))
	return nil
}

// authSwitchPost is POST /api/auth/switch {"username"}.
func (c *reqCtx) authSwitchPost() error {
	if !c.sameOrigin() {
		return apiErr(403, "Cross-origin account switches are rejected", "AUTH_CSRF")
	}
	if c.app.Auth() == nil {
		return apiErr(404, "This server has no accounts to switch between.", "AUTH_DISABLED")
	}
	// A JSON body cannot be sent cross-site without a CORS preflight.
	if ctype := strings.ToLower(pytext.Strip(strings.SplitN(c.header("Content-Type"), ";", 2)[0])); ctype != "application/json" {
		return apiErr(415, "Send the account switch as JSON.", "AUTH_CSRF")
	}
	body, err := c.readLoginForm()
	if err != nil {
		return err
	}
	target := pytext.Strip(body["username"])
	list, active, err := c.browserAccounts()
	if err != nil {
		return err
	}
	index := -1
	for i, acc := range list {
		if acc.session.Username == target {
			index = i
			break
		}
	}
	if target == "" || index < 0 {
		return apiErr(404, "That account is not signed in on this browser any more. Sign in again.", "AUTH_ACCOUNT_NOT_SIGNED_IN")
	}
	from := ""
	if active {
		from = list[0].session.Username
	}
	chosen := list[index]
	order := append([]browserAccount{chosen}, list[:index]...)
	order = append(order, list[index+1:]...)
	if index > 0 || !active {
		c.auditAccount("auth.account.switch", target, pyjson.NewObject("from", from))
	}
	project, err := c.accountProject(chosen)
	if err != nil {
		return err
	}
	cards, err := c.accountCards(order, true)
	if err != nil {
		return err
	}
	var projectID any
	if project != "" {
		projectID = project
	}
	c.sendJSON(200, pyjson.NewObject("ok", true, "user", target, "project_id", projectID, "accounts", cards),
		c.accountCookies(order))
	return nil
}

// accountProject is the project the switched-to account opens: the tab's
// project when it may read it, else its session's or last project, else the
// first project it can see ("" lets the app choose).
func (c *reqCtx) accountProject(acc browserAccount) (string, error) {
	user := acc.session.Username
	if p, err := c.readableProject(c.tabProjectID(), user); err != nil || p != nil {
		if p != nil {
			return p.ID(), nil
		}
		return "", err
	}
	if p, err := c.rememberedProjectFor(user, acc.session); err != nil || p != nil {
		if p != nil {
			return p.ID(), nil
		}
		return "", err
	}
	visible, err := c.app.Org.VisibleProjectIDs(c.ctx, user)
	if err != nil {
		return "", err
	}
	for _, summary := range c.app.Projects.ListProjects() {
		if id, _ := summary.Value("id").(string); visible[id] {
			return id, nil
		}
	}
	return "", nil
}
