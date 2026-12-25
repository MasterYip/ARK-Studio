// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// New projects start with the server's accounts (T-0586, D-0391/D-0392;
// modelaccounts/project_seed.go).  createProjectRecord (POST /api/projects,
// with or without a template, and POST /api/desktop/projects) and the
// first-run demo project add every server account of a sign-in harness the
// creator may use in the project, and set the first per harness as the
// project's default where it has none.  Existing projects are not
// backfilled.  POST /api/project/model-accounts {accounts: [id, ...]}
// replaces the list (project managers), GET shows it as "project_accounts".

import (
	"context"
	"log"
	"sort"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/sessions"
)

const auditModelAccountProjectSeed = "model_account.project_seed"

// seedAllowed: the server accounts creator may use in projectID (the
// member and project filters; every one on a server without sign-in).
func (a *App) seedAllowed(projectID, creator string) func(modelaccounts.Account) bool {
	local := a.Auth() == nil
	return func(acc modelaccounts.Account) bool {
		return modelaccounts.Allowed(acc, creator, projectID, false, local)
	}
}

// seedProjectAccounts adds the server's accounts to a new project (one
// audit entry when anything changed).  A failure is logged: the project is
// made either way, and its manager can add accounts in its settings.
func (a *App) seedProjectAccounts(ctx context.Context, projectID, creator string) {
	store := a.modelAccountStore()
	d, err := store.Load(ctx)
	if err != nil {
		log.Printf("model accounts: seeding project %s: %v", projectID, err)
		return
	}
	allowed := a.seedAllowed(projectID, creator)
	if added, _ := d.SeedProject(projectID, allowed); len(added) == 0 {
		return
	}
	actor := creator
	if actor == "" {
		actor = "ark"
	}
	var added []string
	var set map[string]string
	if _, err := store.Update(ctx, actor, auditModelAccountProjectSeed, pyjson.NewObject("project", projectID),
		func(d *modelaccounts.Data) error {
			added, set = d.SeedProject(projectID, allowed)
			return nil
		}); err != nil {
		log.Printf("model accounts: seeding project %s: %v", projectID, err)
		return
	}
	if len(added) > 0 {
		log.Printf("model accounts: project %s starts with %d server account(s), defaults %v", projectID, len(added), set)
	}
}

// projectAccountsPublic is the server accounts added to projectID that are
// still server accounts.
func projectAccountsPublic(d modelaccounts.Data, projectID string) []any {
	out := []any{}
	for _, id := range d.ProjectAccountIDs(projectID) {
		if acc, ok := d.Find(id); ok && acc.EffectiveScope() == modelaccounts.ScopeServer {
			out = append(out, pyjson.NewObject("id", acc.ID, "label", acc.Label, "harness", acc.Harness, "host", acc.Host))
		}
	}
	return out
}

// applyProjectAccounts applies {accounts: [id, ...]} of
// POST /api/project/model-accounts.
func (c *reqCtx) applyProjectAccounts(d *modelaccounts.Data, projectID string, raw any) error {
	if _, ok := raw.([]any); !ok && raw != nil {
		return &modelaccounts.Error{Message: "accounts must be a list of account ids.", Status: 400, Code: "MODEL_ACCOUNT_PROJECT_ACCOUNT"}
	}
	alreadyBound := map[string]bool{}
	for _, id := range d.ProjectAccountIDs(projectID) {
		alreadyBound[id] = true
	}
	actor := c.actor()
	ownerID := c.personalOwnerID(actor)
	admin := c.app.orgAdmin(c.ctx, actor)
	local := c.app.Auth() == nil
	return d.SetProjectAccounts(projectID, stringsFrom(raw), func(acc modelaccounts.Account) bool {
		if !modelaccounts.Allowed(acc, "", projectID, true, false) {
			return false
		}
		return alreadyBound[acc.ID] || modelaccounts.AllowedFor(acc, ownerID, actor, projectID, admin, local)
	})
}

func (c *reqCtx) projectModelAccountsPayload() (*pyjson.Object, error) {
	p, err := c.require("read")
	if err != nil {
		return nil, err
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return nil, err
	}
	pid := p.ID()
	actor := c.actor()
	ownerID := c.personalOwnerID(actor)
	admin := c.app.orgAdmin(c.ctx, actor)
	local := c.app.Auth() == nil
	canEdit := c.refuseArchivedWrite(p, "write") == nil && c.projectCapsFor(pid).ManageProject
	isolated := false
	if got, err := c.app.sessionLinuxFor(c.ctx, actor); err == nil && got.Account != "" {
		isolated = true
	}
	usage := map[string]*sessions.AccountUsage{}
	if c.app.Sessions != nil {
		usage = c.app.Sessions.AccountUsage()
	}
	root := modelaccounts.Root()

	accounts := []any{}
	for _, a := range c.usableAccounts(d, actor, pid, "") {
		var login modelaccounts.Login
		if a.EffectiveScope() == modelaccounts.ScopePersonal {
			login = personalAccountLogin(root, a)
		} else {
			login = modelaccounts.LoginOf(root, a, modelAccountEnv)
		}
		opt := a.Option(login, isolated)
		if a.Budget != nil && a.Budget.LimitTokens > 0 {
			var daily, monthly, total int64
			if u := usage[a.ID]; u != nil {
				daily, monthly, total = u.DailyTokens, u.MonthlyTokens, u.Total
			}
			modelaccounts.AttachOptionBudget(opt, a, daily, monthly, total)
		}
		accounts = append(accounts, opt)
	}

	// Project-owned pool (scope="project" && ProjectID==pid).
	projectOwned := []any{}
	for _, a := range d.Accounts {
		if a.EffectiveScope() == modelaccounts.ScopeProject && a.ProjectID == pid {
			item := c.enrichAccountDTO(d, a, root, usage, modelAccountEnv, false).
				Set("is_default", d.Default(pid, a.Harness) == a.ID)
			projectOwned = append(projectOwned, item)
		}
	}

	// Server accounts explicitly bound to this project.
	boundSet := map[string]bool{}
	boundServer := []any{}
	for _, id := range d.ProjectAccountIDs(pid) {
		if acc, ok := d.Find(id); ok && acc.EffectiveScope() == modelaccounts.ScopeServer {
			boundSet[id] = true
			if canEdit || modelaccounts.AllowedFor(acc, ownerID, actor, pid, admin, local) {
				item := c.enrichAccountDTO(d, acc, root, usage, modelAccountEnv, false).
					Set("is_default", d.Default(pid, acc.Harness) == acc.ID)
				boundServer = append(boundServer, item)
			}
		}
	}

	// Server accounts the server admin allows for this project (before binding filter),
	// used by the "+ Bind server account" picker.
	availableServer := []any{}
	if canEdit {
		for _, a := range d.Accounts {
			if a.EffectiveScope() == modelaccounts.ScopeServer &&
				modelaccounts.AllowedFor(a, ownerID, actor, pid, admin, local) {
				item := c.enrichAccountDTO(d, a, root, usage, modelAccountEnv, false).
					Set("bound", boundSet[a.ID]).
					Set("is_default", d.Default(pid, a.Harness) == a.ID)
				availableServer = append(availableServer, item)
			}
		}
	}

	// Caller's own personal accounts eligible for quick-import into this project's
	// project-owned pool (T-0984; strictly caller-only, never plaintext secrets).
	importablePersonal := []any{}
	if canEdit {
		for _, a := range d.Accounts {
			if a.EffectiveScope() == modelaccounts.ScopePersonal &&
				modelaccounts.AllowedFor(a, ownerID, actor, "", false, local) {
				login := personalAccountLogin(root, a)
				firstModel := ""
				modelsList := make([]any, 0, len(a.Models))
				for _, m := range a.Models {
					if firstModel == "" {
						firstModel = m
					}
					modelsList = append(modelsList, m)
				}
				importablePersonal = append(importablePersonal, pyjson.NewObject(
					"id", a.ID,
					"label", a.Label,
					"harness", a.Harness,
					"method", a.Method,
					"scope", modelaccounts.ScopePersonal,
					"provider", login.Provider,
					"base_url", a.BaseURL,
					"model", firstModel,
					"models", modelsList,
					"key_kind", a.KeyKind,
					"has_api_key", a.APIKeySealed != "",
					"api_key_hint", a.APIKeyHint,
					"key_hint", a.APIKeyHint,
					"host", a.Host,
					"login", login.Public(a),
					"signed_in", login.Ready(a),
					"who", accountWho(a, login),
					"kind", modelaccounts.Kind(a, login),
				))
			}
		}
	}

	// Defaults a project manager may choose from: bound server accounts (or all
	// admin-allowed server accounts on a legacy unconfigured project) AND
	// project-owned accounts for this project.
	choices := []any{}
	if canEdit {
		for _, a := range d.Accounts {
			if d.AllowedFor(a, "", "", pid, true, false) {
				choices = append(choices, pyjson.NewObject("id", a.ID, "label", a.Label, "harness", a.Harness, "method", a.Method,
					"scope", a.EffectiveScope(), "host", a.Host))
			}
		}
	}

	defaults := pyjson.NewObject()
	keys := []string{}
	for h := range d.Defaults[pid] {
		keys = append(keys, h)
	}
	sort.Strings(keys)
	for _, h := range keys {
		defaults.Set(h, d.Defaults[pid][h])
	}

	harnesses, info := []any{}, []any{}
	for _, h := range modelaccounts.Harnesses {
		harnesses = append(harnesses, h)
		info = append(info, modelaccounts.SpecPublic(h))
	}

	return pyjson.NewObject(
		"accounts", accounts,
		"choices", choices,
		"defaults", defaults,
		"project_accounts", projectAccountsPublic(d, pid),
		"project_accounts_configured", d.ProjectAccountsRestricted(pid),
		"project_owned_accounts", projectOwned,
		"bound_server_accounts", boundServer,
		"available_server_accounts", availableServer,
		"importable_personal_accounts", importablePersonal,
		"effective_resolution", c.effectiveResolutionPublic(d, actor, pid),
		"can_edit", canEdit,
		"isolated", isolated,
		"harnesses", harnesses,
		"harness_info", info,
		"proxy", d.Proxy,
	), nil
}
