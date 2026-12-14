// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// The server's own sign-ins as account entries, and accounts made personal
// (T-0586, D-0390; modelaccounts/host.go).
//
//   POST /api/server/model-accounts/settings      {host_accounts: [<harness>, ...]}: add the entry of the
//                                                 server's own sign-in of each harness again (after a delete)
//   POST /api/server/model-accounts/{id}/personal {owner}: the account becomes owner's personal
//                                                 account (same id and folder, no new sign-in)
//
// Both are for organization admins (canManageModelAccounts) and go to the
// audit log.  NewApp creates the missing entries once (ensureHostAccounts).
// A session without an account of a sign-in harness is refused unless the
// member has a personal or project default (modelAccountFallback).

import (
	"context"
	"fmt"
	"os"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
)

const (
	auditModelAccountToPersonal = "model_account.to_personal"
	auditModelAccountHostEnsure = "model_account.host_ensure"
)

// EnsureHostAccounts creates the missing entries of the server's own
// sign-ins (harnesses nil = all; force: also ones deleted before) and drops
// the legacy server-wide defaults, with one audit entry when anything
// changed.  Shared by the server start, the settings route and the CLI.
func EnsureHostAccounts(ctx context.Context, store *modelaccounts.Store, actor string, harnesses []string, force bool,
	getenv func(string) string) ([]modelaccounts.Account, error) {
	home := pyos.Home()
	present := func(h string) bool { return modelaccounts.HostPresent(h, home, getenv) }
	d, err := store.Load(ctx)
	if err != nil {
		return nil, err
	}
	if _, _, changed := d.EnsureHost(harnesses, home, present, force); !changed {
		return nil, nil // nothing to do: no write, no audit entry (d is a throwaway copy)
	}
	var added []modelaccounts.Account
	detail := pyjson.NewObject()
	_, err = store.Update(ctx, actor, auditModelAccountHostEnsure, detail, func(d *modelaccounts.Data) error {
		var dropped map[string]string
		added, dropped, _ = d.EnsureHost(harnesses, home, present, force)
		HostEnsureDetail(detail, added, dropped)
		return nil
	})
	return added, err
}

// HostEnsureDetail is the audit detail of EnsureHost.
func HostEnsureDetail(detail *pyjson.Object, added []modelaccounts.Account, dropped map[string]string) *pyjson.Object {
	ids := []any{}
	for _, a := range added {
		ids = append(ids, pyjson.NewObject("id", a.ID, "harness", a.Harness, "config_dir", a.ConfigDir))
	}
	old := pyjson.NewObject()
	for h, id := range dropped {
		old.Set(h, id)
	}
	return detail.Set("added", ids).Set("dropped_server_defaults", old)
}

// ensureHostAccounts runs EnsureHostAccounts at start-up (errors are logged:
// the server still starts, and sign-in harnesses then simply have no entry).
func (a *App) ensureHostAccounts(ctx context.Context) {
	if a.Org == nil {
		return
	}
	added, err := EnsureHostAccounts(ctx, a.modelAccountStore(), "ark", nil, false, modelAccountEnv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "model accounts: the server's own sign-ins were not added as accounts: %v\n", err)
		return
	}
	for _, x := range added {
		fmt.Fprintf(os.Stderr, "model accounts: added %s (%s, %s)\n", x.Label, x.ID, x.ConfigDir)
	}
}

// applyHostAccounts is settings {host_accounts: [harness, ...]}.
func (c *reqCtx) applyHostAccounts(raw any) error {
	harnesses := stringsFrom(raw)
	for i, h := range harnesses {
		harnesses[i] = strings.ToLower(strings.TrimSpace(h))
		if !modelaccounts.HostHarness(harnesses[i]) {
			return apiErr(400, "This agent has no sign-in of the server's own.", "MODEL_ACCOUNT_HARNESS")
		}
	}
	if len(harnesses) == 0 {
		return nil
	}
	if _, err := EnsureHostAccounts(c.ctx, c.app.modelAccountStore(), c.actor(), harnesses, true, modelAccountEnv); err != nil {
		return modelAccountErr(err)
	}
	return nil
}

// modelAccountFallback is Hooks.ModelAccountFallback (D-0390).  Key-only
// harnesses keep the server's own setup.  A sign-in harness: a member's own
// Linux account (session isolation) uses its own CLI setup; the server's own
// setup asked for by name, and the person at the computer of a server
// without sign-in, get the harness's host entry when they may use it; every
// other start without an account is refused with the hint.
func (c *reqCtx) modelAccountFallback(actor, platform string, explicit bool) (string, error) {
	if !modelaccounts.HostHarness(platform) {
		return "", nil
	}
	if actor == "" {
		actor = c.actor()
	}
	if got, err := c.app.sessionLinuxFor(c.ctx, actor); err == nil && got.Account != "" {
		return "", nil
	}
	local := c.app.Auth() == nil
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return "", err
	}
	if explicit || local {
		if a, ok := d.HostAccountOf(platform); ok &&
			d.AllowedFor(a, c.personalOwnerID(actor), actor, c.projectIDForAccounts(), c.app.orgAdmin(c.ctx, actor), local) {
			return a.ID, nil
		}
		if local {
			return "", nil
		}
	}
	return "", modelaccounts.ErrNoAccount(platform)
}

// resolveUserRef maps a user id or username to the stable user id stored
// as an owner (the name itself on a server without sign-in).
func (c *reqCtx) resolveUserRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", apiErr(400, "Choose the user.", "MODEL_ACCOUNT_OWNER")
	}
	if c.app.Auth() == nil || c.app.Org == nil {
		return ref, nil
	}
	if _, ok, err := c.app.Org.UserByID(c.ctx, ref); err != nil {
		return "", err
	} else if ok {
		return ref, nil
	}
	if id, err := c.app.Org.UserIDFor(c.ctx, ref); err != nil {
		return "", err
	} else if id != "" {
		return id, nil
	}
	return "", apiErr(400, "There is no user "+ref+".", "MODEL_ACCOUNT_OWNER")
}

// userRefPublic is {id, username, name} of a user id (the id alone when
// it is not a known user).
func (c *reqCtx) userRefPublic(id string) *pyjson.Object {
	out := pyjson.NewObject("id", id, "username", id, "name", id)
	if id == "" || c.app.Org == nil {
		return out
	}
	if row, ok, err := c.app.Org.UserByID(c.ctx, id); err == nil && ok {
		name := row.Str("display_name")
		if name == "" {
			name = row.Str("username")
		}
		out.Set("username", row.Str("username")).Set("name", name)
	}
	return out
}

// usersPublic are the members an owner can be chosen from.
func (c *reqCtx) usersPublic() []any {
	out := []any{}
	if c.app.Auth() == nil || c.app.Org == nil {
		return out
	}
	users, err := c.app.Org.ListUsers(c.ctx)
	if err != nil {
		return out
	}
	for _, u := range users {
		if pyjson.Truthy(u.Get("disabled")) {
			continue
		}
		name := u.Str("display_name")
		if name == "" {
			name = u.Str("username")
		}
		out = append(out, pyjson.NewObject("id", u.Str("id"), "username", u.Str("username"), "name", name))
	}
	return out
}

// modelAccountToPersonal is POST /api/server/model-accounts/{id}/personal.
func (c *reqCtx) modelAccountToPersonal(a modelaccounts.Account, body *pyjson.Object) error {
	ref := pyjson.Str(orEmpty(body.Value("owner")))
	if strings.TrimSpace(ref) == "" {
		ref = pyjson.Str(orEmpty(body.Value("owner_user_id")))
	}
	owner, err := c.resolveUserRef(ref)
	if err != nil {
		return err
	}
	if c.app.Auth() == nil && owner == "" {
		owner = org.LocalUsername
	}
	detail := accountDetail(a).Set("owner_user_id", owner).Set("from_scope", a.EffectiveScope()).Set("host", a.Host)
	if _, err := c.app.modelAccountStore().Update(c.ctx, c.actor(), auditModelAccountToPersonal, detail,
		func(d *modelaccounts.Data) error {
			_, err := d.ToPersonal(a.ID, owner)
			return err
		}); err != nil {
		return modelAccountErr(err)
	}
	c.closeLoginShells(a.ID)
	out, err := c.modelAccountsPayload()
	if err != nil {
		return err
	}
	c.ok(out.Set("personal", pyjson.NewObject("id", a.ID, "label", a.Label, "owner", c.userRefPublic(owner))))
	return nil
}
