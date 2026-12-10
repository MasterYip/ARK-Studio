// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

// Linux account isolation of agent sessions (D-0043, D-0044, 2026-11-28).
// On a server with sign-in, each member's agent sessions run under the
// member's own Linux account. The organization options below control it;
// the server decides per launch (server/session_isolation.go).

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// Organization option keys and audit actions.
const (
	SessionIsolationOption     = "session_linux_isolation"      // "0" (default) or "1"
	SessionServerAccountOption = "session_server_account_users" // JSON list of user ids
	SessionIsolationAction     = "org.session_isolation"
	SessionServerAccountAction = "org.session_server_account"
)

// SessionLinuxChoice is what the organization knows about one member's
// Linux accounts.
type SessionLinuxChoice struct {
	UserID   string
	Selected string   // the selected account, when it is still assigned
	Stale    string   // a selection that is no longer assigned
	Assigned []string // every assigned account
}

// SessionLinuxChoice reads username's Linux accounts. An unknown or
// disabled user has none. Database errors are returned, never hidden.
func (m *Manager) SessionLinuxChoice(ctx context.Context, username string) (*SessionLinuxChoice, error) {
	out := &SessionLinuxChoice{Assigned: []string{}}
	user, ok, err := m.UserByName(ctx, username)
	if err != nil {
		return nil, err
	}
	if !ok || pyjson.Truthy(user.Get("disabled")) {
		return out, nil
	}
	out.UserID = user.Str("id")
	rows, err := m.rows(ctx, "SELECT * FROM linux_accounts WHERE user_id=? ORDER BY account", out.UserID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out.Assigned = append(out.Assigned, r.Str("account"))
	}
	row, ok, err := m.row(ctx, "SELECT * FROM user_settings WHERE user_id=? AND scope=?", out.UserID, "environment")
	if err != nil {
		return nil, err
	}
	raw := "{}"
	if ok && row.Str("data_json") != "" {
		raw = row.Str("data_json")
	}
	data, _ := pyjson.LoadsObject(raw)
	selected := ""
	if data != nil {
		selected = pytext.Strip(strArg(data.Value("linux_account")))
	}
	if selected == "" {
		return out, nil
	}
	for _, a := range out.Assigned {
		if a == selected {
			out.Selected = selected
			return out, nil
		}
	}
	out.Stale = selected
	return out, nil
}

// migrateSessionIsolation disables the retired agent-session Linux-account
// isolation for organizations that still carry the old opt-in. Agent sessions
// now use the person's model account; only terminal shells link Linux
// accounts (terminal_account.go). Running it on every open keeps an upgraded
// server from blocking members with no Linux account.
func migrateSessionIsolation(ctx context.Context, db *sqlitedb.DB) error {
	return db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, "UPDATE org_options SET value='0', updated_at=?, updated_by='' "+
			"WHERE key=? AND value<>'0'", clock.UTCNow(), SessionIsolationOption)
		return err
	}, nil)
}

// SessionIsolationEnforced reports the switch "every member runs sessions
// under their own Linux account" (off by default unless an admin explicitly
// turns it on).
func (m *Manager) SessionIsolationEnforced(ctx context.Context) (bool, error) {
	v, ok, err := m.Option(ctx, SessionIsolationOption)
	if err != nil {
		return false, err
	}
	return ok && v == "1", nil
}

// SetSessionIsolation turns enforcement on or off (organization admin;
// audited).
func (m *Manager) SetSessionIsolation(ctx context.Context, actor string, enforced bool) error {
	if _, err := m.requireOrgAdmin(ctx, actor); err != nil {
		return err
	}
	value := "0"
	if enforced {
		value = "1"
	}
	return m.SetOption(ctx, actor, SessionIsolationOption, value, SessionIsolationAction,
		pyjson.NewObject("enforced", enforced))
}

// ServerAccountUsers are the ids of members an admin mapped to the
// server's own account: they keep launching without a Linux account.
func (m *Manager) ServerAccountUsers(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	raw, ok, err := m.Option(ctx, SessionServerAccountOption)
	if err != nil || !ok {
		return out, err
	}
	var ids []string
	if json.Unmarshal([]byte(raw), &ids) == nil {
		for _, id := range ids {
			if id = strings.TrimSpace(id); id != "" {
				out[id] = true
			}
		}
	}
	return out, nil
}

// SetServerAccountUser maps a member to the server's own account or
// removes the mapping (organization admin; audited).
func (m *Manager) SetServerAccountUser(ctx context.Context, actor, username string, enabled bool) error {
	if _, err := m.requireOrgAdmin(ctx, actor); err != nil {
		return err
	}
	user, ok, err := m.UserByName(ctx, username)
	if err != nil {
		return err
	}
	if !ok {
		return orgErr(404, "user not found", "USER_NOT_FOUND")
	}
	current, err := m.ServerAccountUsers(ctx)
	if err != nil {
		return err
	}
	if enabled {
		current[user.Str("id")] = true
	} else {
		delete(current, user.Str("id"))
	}
	ids := make([]string, 0, len(current))
	for id := range current {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	raw, _ := json.Marshal(ids)
	return m.SetOption(ctx, actor, SessionServerAccountOption, string(raw), SessionServerAccountAction,
		pyjson.NewObject("user", user.Get("username"), "server_account", enabled))
}

// ActiveMemberCount is the number of organization members whose account
// is not disabled.
func (m *Manager) ActiveMemberCount(ctx context.Context) (int, error) {
	row, _, err := m.row(ctx, "SELECT COUNT(*) AS n FROM memberships ms JOIN users u ON u.id=ms.user_id "+
		"WHERE ms.org_id=? AND COALESCE(u.disabled,0)=0", m.OrgID(ctx))
	if err != nil {
		return 0, err
	}
	return int(row.Int("n")), nil
}
