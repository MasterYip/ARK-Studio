// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Server-side hooks for the optional Plan B fallback-chain light plugin
// (T-0937 / D-1000). Reuses account-synced prefs.official_plugins and
// prefs.plugin_configs (no new tables) plus existing accountUsable() guards.

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sessions"
)

func (c *reqCtx) fallbackChainPolicy(actor string) *sessions.FallbackChainPolicy {
	if c.app.Org == nil {
		return nil
	}
	if actor == "" {
		actor = c.actor()
	}
	if actor == "" {
		return nil
	}
	profile, err := c.app.Org.Profile(c.ctx, actor)
	if err != nil || profile == nil {
		return nil
	}
	prefs, _ := profile.Value("prefs").(*pyjson.Object)
	if prefs == nil {
		return nil
	}
	official, _ := prefs.Value("official_plugins").(*pyjson.Object)
	configs, _ := prefs.Value("plugin_configs").(*pyjson.Object)
	return sessions.ParseFallbackChainPolicy(official, configs)
}

func (c *reqCtx) fallbackAccountUsable(actor, platform, accountID string) (bool, string) {
	if actor == "" {
		actor = c.actor()
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return false, ""
	}
	if !c.accountUsable(d, actor, platform)(accountID) {
		return false, ""
	}
	if a, ok := d.Find(accountID); ok {
		return true, a.Label
	}
	return true, accountID
}

// sessionsPatchTurnOptions handles optional per-session toggles on
// PATCH /api/agent-sessions/{id} (compliance_auto_correct, fallback_chain_mode).
func (c *reqCtx) sessionsPatchTurnOptions(id string, body *pyjson.Object) (bool, error) {
	if handled, err := c.sessionsPatchCompliance(id, body); handled || err != nil {
		return handled, err
	}
	v, ok := body.Get("fallback_chain_mode")
	if !ok {
		return false, nil
	}
	s, err := c.app.Sessions.SetFallbackChainMode(id, strOrEmpty(v))
	if err != nil {
		return true, err
	}
	c.ok(pyjson.NewObject("session", s, "updated", true))
	return true, nil
}
