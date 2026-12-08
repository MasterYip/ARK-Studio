// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

// A member's own Linux account for terminals (Go only; server/
// terminal_account.go). A member links an account by name; the terminal
// then signs in to it with the account's password, which the operating
// system asks for in the terminal (linuxacct/signin.go). ARK stores only
// the name, never a password.
//
// The link lives in user_settings (scope "terminal_account"):
// {account, status, linked_at, approved_by}. status is "linked", or
// "pending" when the account is already another member's (their own
// account, or an isolation account an admin assigned): an organization
// admin then approves or rejects it.

import (
	"context"
	"sort"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
)

// Link states and the settings scope.
const (
	TerminalAccountScope = "terminal_account"
	TerminalLinked       = "linked"
	TerminalPending      = "pending"
)

// TerminalLink is one member's own account.
type TerminalLink struct {
	UserID, Username string
	Account          string // "" = none
	Status           string // TerminalLinked or TerminalPending
	LinkedAt         string
	ApprovedBy       string // the admin who approved a claimed account
	ClaimedBy        []string
}

// Public is the JSON of a link.
func (l TerminalLink) Public() *pyjson.Object {
	claimed := make([]any, len(l.ClaimedBy))
	for i, c := range l.ClaimedBy {
		claimed[i] = c
	}
	return pyjson.NewObject("username", l.Username, "account", l.Account, "status", l.Status,
		"linked_at", l.LinkedAt, "approved_by", l.ApprovedBy, "claimed_by", claimed)
}

func terminalLinkFrom(userID, username, raw string) TerminalLink {
	l := TerminalLink{UserID: userID, Username: username}
	data, _ := pyjson.LoadsObject(raw)
	if data == nil {
		return l
	}
	l.Account = pytext.Strip(strArg(data.Value("account")))
	l.Status = strArg(data.Value("status"))
	l.LinkedAt = strArg(data.Value("linked_at"))
	l.ApprovedBy = strArg(data.Value("approved_by"))
	if l.Account == "" {
		return TerminalLink{UserID: userID, Username: username}
	}
	if l.Status != TerminalPending {
		l.Status = TerminalLinked
	}
	return l
}

// TerminalLinkFor is username's link (Account "" when none; a disabled or
// unknown user has none).
func (m *Manager) TerminalLinkFor(ctx context.Context, username string) (TerminalLink, error) {
	user, ok, err := m.UserByName(ctx, username)
	if err != nil || !ok || pyjson.Truthy(user.Get("disabled")) {
		return TerminalLink{}, err
	}
	row, found, err := m.row(ctx, "SELECT data_json FROM user_settings WHERE user_id=? AND scope=?", user.Str("id"), TerminalAccountScope)
	if err != nil {
		return TerminalLink{}, err
	}
	if !found {
		return TerminalLink{UserID: user.Str("id"), Username: user.Str("username")}, nil
	}
	return terminalLinkFrom(user.Str("id"), user.Str("username"), row.Str("data_json")), nil
}

// TerminalLinks are every member's links, by username.
func (m *Manager) TerminalLinks(ctx context.Context) ([]TerminalLink, error) {
	rows, err := m.rows(ctx, "SELECT us.user_id AS user_id, u.username AS username, us.data_json AS data_json "+
		"FROM user_settings us JOIN users u ON u.id=us.user_id WHERE us.scope=? AND COALESCE(u.disabled,0)=0", TerminalAccountScope)
	if err != nil {
		return nil, err
	}
	out := []TerminalLink{}
	for _, r := range rows {
		if l := terminalLinkFrom(r.Str("user_id"), r.Str("username"), r.Str("data_json")); l.Account != "" {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	for i := range out {
		if out[i].Status == TerminalPending {
			if out[i].ClaimedBy, err = m.terminalAccountClaims(ctx, out[i].Account, out[i].UserID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// terminalAccountClaims are the other members who already use account:
// as their linked own account, or as an assigned isolation account.
func (m *Manager) terminalAccountClaims(ctx context.Context, account, exceptUserID string) ([]string, error) {
	seen := map[string]bool{}
	rows, err := m.rows(ctx, "SELECT u.username AS username FROM linux_accounts la JOIN users u ON u.id=la.user_id "+
		"WHERE la.account=? AND la.user_id<>? AND COALESCE(u.disabled,0)=0", account, exceptUserID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		seen[r.Str("username")] = true
	}
	links, err := m.rows(ctx, "SELECT us.user_id AS user_id, u.username AS username, us.data_json AS data_json "+
		"FROM user_settings us JOIN users u ON u.id=us.user_id WHERE us.scope=? AND us.user_id<>? AND COALESCE(u.disabled,0)=0",
		TerminalAccountScope, exceptUserID)
	if err != nil {
		return nil, err
	}
	for _, r := range links {
		if l := terminalLinkFrom(r.Str("user_id"), r.Str("username"), r.Str("data_json")); l.Account == account && l.Status == TerminalLinked {
			seen[l.Username] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (m *Manager) saveTerminalLink(ctx context.Context, l TerminalLink) error {
	if l.Account == "" {
		return m.exec(ctx, "DELETE FROM user_settings WHERE user_id=? AND scope=?", l.UserID, TerminalAccountScope)
	}
	return m.SaveSettings(ctx, l.UserID, TerminalAccountScope, pyjson.NewObject("account", l.Account, "status", l.Status,
		"linked_at", l.LinkedAt, "approved_by", l.ApprovedBy), nil)
}

// LinkTerminalAccount links account (already checked by the caller with
// linuxacct.ValidateOwn) as username's own. It is pending when another
// member already uses it. Audited as personal.terminal_account.link.
func (m *Manager) LinkTerminalAccount(ctx context.Context, username, account string) (TerminalLink, error) {
	uid, err := m.personalUser(ctx, username)
	if err != nil {
		return TerminalLink{}, err
	}
	current, err := m.TerminalLinkFor(ctx, username)
	if err != nil {
		return TerminalLink{}, err
	}
	claims, err := m.terminalAccountClaims(ctx, account, uid)
	if err != nil {
		return TerminalLink{}, err
	}
	l := TerminalLink{UserID: uid, Username: current.Username, Account: account, Status: TerminalLinked,
		LinkedAt: clock.UTCNow(), ClaimedBy: claims}
	if current.Account == account && current.Status == TerminalLinked {
		return current, nil // unchanged; keeps an admin's approval
	}
	if len(claims) > 0 {
		l.Status = TerminalPending
	}
	if err := m.saveTerminalLink(ctx, l); err != nil {
		return TerminalLink{}, err
	}
	if err := m.Log(ctx, uid, "personal.terminal_account.link", "", pyjson.NewObject("account", account,
		"status", l.Status, "previous", current.Account)); err != nil {
		return TerminalLink{}, err
	}
	return l, nil
}

// UnlinkTerminalAccount removes username's own account (audited).
func (m *Manager) UnlinkTerminalAccount(ctx context.Context, username string) error {
	uid, err := m.personalUser(ctx, username)
	if err != nil {
		return err
	}
	current, err := m.TerminalLinkFor(ctx, username)
	if err != nil || current.Account == "" {
		return err
	}
	if err := m.saveTerminalLink(ctx, TerminalLink{UserID: uid}); err != nil {
		return err
	}
	return m.Log(ctx, uid, "personal.terminal_account.unlink", "", pyjson.NewObject("account", current.Account))
}

// DecideTerminalLink approves or rejects a pending link, or removes a
// linked one (approve false). Organization admin; audited.
func (m *Manager) DecideTerminalLink(ctx context.Context, actor, username, account string, approve bool) (TerminalLink, error) {
	if _, err := m.requireOrgAdmin(ctx, actor); err != nil {
		return TerminalLink{}, err
	}
	current, err := m.TerminalLinkFor(ctx, username)
	if err != nil {
		return TerminalLink{}, err
	}
	if current.Account == "" || (account != "" && current.Account != account) {
		return TerminalLink{}, orgErr(404, "This member has not linked that Linux account.", "TERMINAL_LINK_NOT_FOUND")
	}
	actorID := m.userIDFor(ctx, actor)
	action := "org.terminal_account.remove"
	next := TerminalLink{UserID: current.UserID, Username: current.Username}
	if approve {
		action = "org.terminal_account.approve"
		next = current
		next.Status, next.ApprovedBy = TerminalLinked, actor
	}
	if err := m.saveTerminalLink(ctx, next); err != nil {
		return TerminalLink{}, err
	}
	if err := m.Log(ctx, actorID, action, "", pyjson.NewObject("user", current.Username, "account", current.Account)); err != nil {
		return TerminalLink{}, err
	}
	return next, nil
}
