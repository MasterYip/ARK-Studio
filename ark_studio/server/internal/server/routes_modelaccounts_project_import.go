// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Import caller's own personal model accounts into a project's dedicated
// project-owned pool (T-0984):
//
//   POST /api/project/model-accounts/owned/import-personal
//
// Clones each selected personal account into an independent scope="project"
// account (re-sealing API keys under the new project AAD, safely deep-copying
// subscription credential folders, keeping original personal accounts intact).

import (
	"fmt"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

const (
	projectModelAccountsOwnedImportPersonalPath = "/api/project/model-accounts/owned/import-personal"
	auditProjectModelAccountImportPersonal      = "project.model_account.import_personal"
)

func uniqueProjectCloneLabel(base string, used map[string]bool) string {
	clean := strings.Join(strings.Fields(base), " ")
	if clean == "" {
		clean = "Imported account"
	}
	if !used[strings.ToLower(clean)] {
		used[strings.ToLower(clean)] = true
		return clean
	}
	const maxRunes = 60
	for n := 2; n < 1000; n++ {
		suffix := fmt.Sprintf(" (%d)", n)
		r := []rune(clean)
		maxBase := maxRunes - len([]rune(suffix))
		if maxBase < 1 {
			maxBase = 1
		}
		if len(r) > maxBase {
			r = r[:maxBase]
		}
		candidate := strings.TrimSpace(string(r)) + suffix
		key := strings.ToLower(candidate)
		if !used[key] {
			used[key] = true
			return candidate
		}
	}
	return clean
}

func clonePersonalAccountForProject(
	src modelaccounts.Account,
	pid, actor, label, root string,
	allowKeyEnv bool,
) (modelaccounts.Account, bool, error) {
	newID := modelaccounts.NewID()
	cloned := modelaccounts.Account{
		ID:          newID,
		Label:       label,
		Harness:     src.Harness,
		Method:      src.Method,
		BaseURL:     src.BaseURL,
		KeyKind:     src.KeyKind,
		Proxy:       src.Proxy,
		Models:      append([]string(nil), src.Models...),
		Scope:       modelaccounts.ScopeProject,
		ProjectID:   pid,
		OwnerUserID: "",
		AllMembers:  true,
		Members:     nil,
		AllProjects: false,
		Projects:    []string{pid},
		Host:        false,
		ConfigDir:   "",
		CreatedAt:   modelaccounts.Now().Format(time.RFC3339),
		CreatedBy:   actor,
	}
	if src.Budget != nil {
		b := *src.Budget
		cloned.Budget = &b
	}
	if src.SteerHold != nil {
		v := *src.SteerHold
		cloned.SteerHold = &v
	}

	switch cloned.Method {
	case modelaccounts.MethodAPIKey:
		if strings.TrimSpace(src.APIKeySealed) != "" {
			plain, err := modelaccounts.OpenAPIKey(src)
			if err != nil {
				return modelaccounts.Account{}, false, modelAccountErr(err)
			}
			sealed, hint, err := modelaccounts.SealAPIKey(newID, "", plain)
			if err != nil {
				return modelaccounts.Account{}, false, modelAccountErr(err)
			}
			cloned.APIKeySealed = sealed
			cloned.APIKeyHint = hint
			cloned.KeyEnv = ""
		} else if keyEnv := strings.TrimSpace(src.KeyEnv); keyEnv != "" {
			if !allowKeyEnv {
				return modelaccounts.Account{}, false, apiErr(
					403,
					"Only organization admins can reference a server environment variable. Send api_key instead.",
					"MODEL_ACCOUNT_KEY_ENV_ADMIN",
				)
			}
			cloned.KeyEnv = keyEnv
			cloned.APIKeySealed = ""
			cloned.APIKeyHint = ""
		}
	case modelaccounts.MethodSubscription:
		// Directory is created and copied after Normalize succeeds.
	}

	var err error
	cloned, err = modelaccounts.Normalize(cloned)
	if err != nil {
		return modelaccounts.Account{}, false, modelAccountErr(err)
	}
	if cloned.Subscription() {
		dstDir, err := modelaccounts.EnsureDir(root, cloned.ID)
		if err != nil {
			return modelaccounts.Account{}, false, apiErr(500, "Could not create the account's folder: "+err.Error(), "")
		}
		if err := modelaccounts.CopyAccountDir(root, src, dstDir); err != nil {
			_ = modelaccounts.RemoveDir(root, cloned.ID)
			return modelaccounts.Account{}, false, modelAccountErr(err)
		}
		return cloned, true, nil
	}
	return cloned, false, nil
}

func (c *reqCtx) projectModelAccountOwnedImportPersonal() error {
	p, err := c.canManageProjectModelAccounts()
	if err != nil {
		return err
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	rawIDs, hasIDs := body.Get("account_ids")
	if !hasIDs {
		return apiErr(400, "Choose at least one personal model account to import.", "MODEL_ACCOUNT_IMPORT_EMPTY")
	}
	if _, ok := rawIDs.([]any); !ok {
		return apiErr(400, "account_ids must be a list of account ids.", "MODEL_ACCOUNT_IMPORT_INVALID")
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range stringsFrom(rawIDs) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return apiErr(400, "Choose at least one personal model account to import.", "MODEL_ACCOUNT_IMPORT_EMPTY")
	}

	setDefaultIfEmpty := true
	if v, ok := body.Get("set_default_if_empty"); ok {
		setDefaultIfEmpty = pyBoolArg(v)
	}

	pid := p.ID()
	actor := c.actor()
	ownerID := c.personalOwnerID(actor)
	local := c.app.Auth() == nil
	allowKeyEnv := c.app.orgAdmin(c.ctx, actor)
	root := modelaccounts.Root()
	store := c.app.modelAccountStore()

	d, err := store.Load(c.ctx)
	if err != nil {
		return err
	}

	sources := make([]modelaccounts.Account, 0, len(ids))
	for _, id := range ids {
		src, ok := d.Find(id)
		if !ok || src.EffectiveScope() != modelaccounts.ScopePersonal ||
			!modelaccounts.AllowedFor(src, ownerID, actor, "", false, local) {
			return apiErr(404, "That personal model account was not found.", "MODEL_ACCOUNT_NOT_FOUND")
		}
		sources = append(sources, src)
	}
	if len(d.Accounts)+len(sources) > modelaccounts.MaxAccounts {
		return apiErr(409, "This server already has the most model accounts it keeps.", "MODEL_ACCOUNTS_FULL")
	}

	usedLabels := map[string]bool{}
	for _, a := range d.Accounts {
		if a.EffectiveScope() == modelaccounts.ScopeProject && a.ProjectID == pid {
			usedLabels[strings.ToLower(strings.TrimSpace(a.Label))] = true
		}
	}

	createdDirs := []string{}
	committed := false
	defer func() {
		if committed {
			return
		}
		for _, id := range createdDirs {
			_ = modelaccounts.RemoveDir(root, id)
		}
	}()

	clones := make([]modelaccounts.Account, 0, len(sources))
	auditItems := make([]any, 0, len(sources))
	for _, src := range sources {
		label := uniqueProjectCloneLabel(src.Label, usedLabels)
		cloned, dirCreated, err := clonePersonalAccountForProject(src, pid, actor, label, root, allowKeyEnv)
		if err != nil {
			return err
		}
		if dirCreated {
			createdDirs = append(createdDirs, cloned.ID)
		}
		clones = append(clones, cloned)
		auditItems = append(auditItems, pyjson.NewObject(
			"source_id", src.ID,
			"source_account", src.ID,
			"id", cloned.ID,
			"account", cloned.ID,
			"harness", cloned.Harness,
			"method", cloned.Method,
			"label", cloned.Label,
		))
	}

	_, err = store.Update(
		c.ctx,
		actor,
		auditProjectModelAccountImportPersonal,
		pyjson.NewObject("project", pid, "imported", auditItems),
		func(d *modelaccounts.Data) error {
			for _, src := range sources {
				cur, ok := d.Find(src.ID)
				if !ok || cur.EffectiveScope() != modelaccounts.ScopePersonal ||
					!modelaccounts.AllowedFor(cur, ownerID, actor, "", false, local) {
					return &modelaccounts.Error{
						Message: "That personal model account was not found.",
						Status:  404,
						Code:    "MODEL_ACCOUNT_NOT_FOUND",
					}
				}
			}
			if len(d.Accounts)+len(clones) > modelaccounts.MaxAccounts {
				return &modelaccounts.Error{
					Message: "This server already has the most model accounts it keeps.",
					Status:  409,
					Code:    "MODEL_ACCOUNTS_FULL",
				}
			}
			for _, cloned := range clones {
				d.Accounts = append(d.Accounts, cloned)
				if setDefaultIfEmpty && d.Default(pid, cloned.Harness) == "" {
					if d.Defaults == nil {
						d.Defaults = map[string]map[string]string{}
					}
					if d.Defaults[pid] == nil {
						d.Defaults[pid] = map[string]string{}
					}
					d.Defaults[pid][cloned.Harness] = cloned.ID
				}
			}
			return nil
		},
	)
	if err != nil {
		return modelAccountErr(err)
	}
	committed = true

	importedIDs := make([]any, 0, len(clones))
	for _, cloned := range clones {
		importedIDs = append(importedIDs, cloned.ID)
	}
	firstID := ""
	if len(clones) > 0 {
		firstID = clones[0].ID
	}
	return c.okProjectOwnedAccount(firstID, "imported_ids", importedIDs, "imported_count", len(clones))
}
