// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Model account switching and the server's own setup (D-0064,
// modelaccounts/switching.go, sessions/account_switch.go): the session
// hooks that pick the next account after a usage limit, pick the account
// of a new session (round robin, least used) and add the proxy of the
// server's own setup.

import (
	"math"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/providers"
	"arkstudio/go/internal/sessions"
)

// serverSetupReady reports whether the server's own setup of harness can
// start sessions: its CLI is signed in or a key variable it reads is set.
func serverSetupReady(harness string) bool {
	login, _ := providers.DefaultLogin(harness, pyos.Home())
	if login.SignedIn() {
		return true
	}
	spec, _ := modelaccounts.SpecOf(harness)
	for _, name := range spec.SetupKeys {
		if !strings.HasSuffix(name, "_BASE_URL") && strings.TrimSpace(modelAccountEnv(name)) != "" {
			return true
		}
	}
	return false
}

// accountUsable returns the check of a switching candidate for actor on
// harness: one actor may use here, ready, and not cooling down.
func (c *reqCtx) accountUsable(d modelaccounts.Data, actor, harness string) func(id string) bool {
	isolated := false
	if got, err := c.app.sessionLinuxFor(c.ctx, actor); err == nil && got.Account != "" {
		isolated = true
	}
	allowed := map[string]modelaccounts.Account{}
	for _, a := range c.usableAccounts(d, actor, c.projectIDForAccounts(), harness) {
		allowed[a.ID] = a
	}
	projectEnabled := c.projectHarnessEnabled(harness)
	root := modelaccounts.Root()
	return func(id string) bool {
		if modelaccounts.CoolingDown(modelaccounts.CooldownKey(harness, id)) {
			return false
		}
		if id == modelaccounts.AccountServer {
			if !projectEnabled {
				return false
			}
			// A sign-in harness switches to its host entry instead (D-0390).
			return !modelaccounts.HostHarness(harness) && serverSetupReady(harness)
		}
		a, ok := allowed[id]
		if !ok || (isolated && a.Subscription() && !a.Host) {
			return false
		}
		if !projectEnabled && a.EffectiveScope() != modelaccounts.ScopePersonal {
			return false
		}
		if a.EffectiveScope() == modelaccounts.ScopePersonal {
			return personalAccountLogin(root, a).Ready(a)
		}
		return modelaccounts.LoginOf(root, a, modelAccountEnv).Ready(a)
	}
}

// modelAccountSwitch is Hooks.ModelAccountSwitch.
func (c *reqCtx) modelAccountSwitch(actor, platform, current string, tried []string) (string, string, string) {
	if actor == "" {
		actor = c.actor()
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return modelaccounts.SwitchAsk, "", ""
	}
	p := d.SwitchFor(platform)
	if p.Mode != modelaccounts.SwitchAuto {
		return p.Mode, "", ""
	}
	candidates := d.Candidates(platform)
	baseUsable := c.accountUsable(d, actor, platform)
	skip := map[string]bool{}
	cur := current
	if cur == "" {
		cur = modelaccounts.AccountServer
	}
	skip[cur] = true
	for _, id := range tried {
		if id == "" {
			id = modelaccounts.AccountServer
		}
		skip[id] = true
	}
	eligible := make([]string, 0, len(candidates))
	for _, id := range candidates {
		if !skip[id] {
			eligible = append(eligible, id)
		}
	}
	usable := modelaccounts.PreferHealthyCandidates(platform, eligible, baseUsable, p.AvoidLowQuota, modelaccounts.EffectiveLowQuotaThreshold(p))
	next := modelaccounts.NextAfter(candidates, current, tried, usable)
	label := ""
	if a, ok := d.Find(next); ok {
		label = a.Label
	}
	return p.Mode, next, label
}

// modelAccountPick is Hooks.ModelAccountPick.
func (c *reqCtx) modelAccountPick(actor, platform string) string {
	if actor == "" {
		actor = c.actor()
	}
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return ""
	}
	p := d.SwitchFor(platform)
	if p.NewSessions == "" {
		return ""
	}
	candidates := d.Candidates(platform)
	// A pick stands in for a default: personal and project accounts only,
	// never a server-wide one (D-0390).
	anyUsable := c.accountUsable(d, actor, platform)
	usable := func(id string) bool {
		if a, ok := d.Find(id); ok && a.EffectiveScope() == modelaccounts.ScopeServer {
			return false
		}
		return anyUsable(id)
	}
	usable = modelaccounts.PreferHealthyCandidates(platform, candidates, usable, p.AvoidLowQuota, modelaccounts.EffectiveLowQuotaThreshold(p))
	switch p.NewSessions {
	case modelaccounts.PickRoundRobin:
		return modelaccounts.PickRoundRobinOf(platform, candidates, usable)
	case modelaccounts.PickLeastUsed:
		usage := map[string]int64{}
		if c.app.Sessions != nil {
			for id, u := range c.app.Sessions.AccountUsage() {
				usage[id] = u.Total
			}
		}
		return modelaccounts.PickLeastUsedOf(candidates, usable, func(id string) int64 {
			if id == modelaccounts.AccountServer {
				return usage[sessions.ServerUsageKey(platform)]
			}
			return usage[id]
		})
	}
	return ""
}

// modelAccountServer is Hooks.ModelAccountServer.
func (c *reqCtx) modelAccountServer(platform string) *modelaccounts.Launch {
	d, err := c.app.modelAccountStore().Load(c.ctx)
	if err != nil {
		return nil
	}
	return modelaccounts.ServerLaunch(d, platform)
}

// ---------------------------------------------------------------- payload

func policyPublic(p modelaccounts.SwitchPolicy) *pyjson.Object {
	return pyjson.NewObject("mode", p.Mode, "order", anyStrings(p.Order), "exclude", anyStrings(p.Exclude),
		"new_sessions", p.NewSessions, "avoid_low_quota", p.AvoidLowQuota, "low_quota_threshold", int64(p.LowQuotaThreshold))
}

func anyStrings(in []string) []any {
	out := []any{}
	for _, s := range in {
		out = append(out, s)
	}
	return out
}

// switchingPublic is the switching settings: the server-wide default and,
// per harness, its own values, what applies and the ordered candidates.
func switchingPublic(d modelaccounts.Data) *pyjson.Object {
	out := pyjson.NewObject("default", policyPublic(d.SwitchDefault))
	for _, h := range modelaccounts.Harnesses {
		eff := d.SwitchFor(h)
		out.Set(h, policyPublic(d.Switching[h]).Set("effective_mode", eff.Mode).
			Set("effective_new_sessions", eff.NewSessions).
			Set("effective_avoid_low_quota", eff.AvoidLowQuota).
			Set("effective_low_quota_threshold", int64(modelaccounts.EffectiveLowQuotaThreshold(eff))).
			Set("candidates", anyStrings(d.Candidates(h))))
	}
	return out
}

// cooldownPublic is when key may be used again ("" = now).
func cooldownPublic(harness, id string) string {
	if t := modelaccounts.CooldownUntil(modelaccounts.CooldownKey(harness, id)); !t.IsZero() {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

// quotaOf is the remaining-quota answer of an account or the server's own
// setup (Antigravity), read in the background when old.
func quotaOf(harness, id, dir, proxy string, direct bool) any {
	key := modelaccounts.QuotaKey(harness, id)
	q, ok := modelaccounts.CachedQuota(key)
	modelaccounts.EnsureQuota(key, dir, proxy, direct)
	return modelaccounts.QuotaPublic(q, ok)
}

// serverProxy splits a server setup proxy into (proxy, direct).
func serverProxy(d modelaccounts.Data, harness string) (string, bool) {
	p := modelaccounts.ServerProxy(d, harness)
	if p == modelaccounts.ProxyDirect {
		return "", true
	}
	if p == "" {
		return d.Proxy, false
	}
	return p, false
}

// ---------------------------------------------------------------- settings

// applySwitching applies {default?: policy, <harness>?: policy} (a policy
// is {mode, order, exclude, new_sessions, avoid_low_quota, low_quota_threshold}; null clears it).
func applySwitching(d *modelaccounts.Data, wanted *pyjson.Object) error {
	for _, key := range wanted.Keys() {
		raw := wanted.Value(key)
		var p modelaccounts.SwitchPolicy
		if obj, ok := raw.(*pyjson.Object); ok {
			p.Mode = pyjson.Str(orEmpty(obj.Value("mode")))
			p.NewSessions = pyjson.Str(orEmpty(obj.Value("new_sessions")))
			p.Order = stringsFrom(obj.Value("order"))
			p.Exclude = stringsFrom(obj.Value("exclude"))
			if v, ok := obj.Get("avoid_low_quota"); ok {
				p.AvoidLowQuota = pyBoolArg(v)
			}
			if v, ok := obj.Get("low_quota_threshold"); ok && v != nil {
				n, okNum := pytext.FloatValue(v)
				if !okNum || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) {
					return &modelaccounts.Error{Message: "Low-quota threshold must be an integer between 0 and 50.", Status: 400, Code: "MODEL_ACCOUNT_SWITCH"}
				}
				p.LowQuotaThreshold = int(n)
			}
		} else if raw != nil {
			return &modelaccounts.Error{Message: "A switching policy is an object.", Status: 400, Code: "MODEL_ACCOUNT_SWITCH"}
		}
		p, err := modelaccounts.CheckSwitchPolicy(p)
		if err != nil {
			return err
		}
		if key == "default" {
			p.Order, p.Exclude = nil, nil
			d.SwitchDefault = p
			continue
		}
		if !modelaccounts.Supports(key) {
			return &modelaccounts.Error{Message: "This agent has no model accounts.", Status: 400, Code: "MODEL_ACCOUNT_HARNESS"}
		}
		if d.Switching == nil {
			d.Switching = map[string]modelaccounts.SwitchPolicy{}
		}
		if p.Mode == "" && p.NewSessions == "" && len(p.Order) == 0 && len(p.Exclude) == 0 && !p.AvoidLowQuota && p.LowQuotaThreshold == 0 {
			delete(d.Switching, key)
		} else {
			d.Switching[key] = p
		}
	}
	if len(d.Switching) == 0 {
		d.Switching = nil
	}
	return nil
}

// applyServerProxies applies {<harness>: proxy | "" | "direct"}.
func applyServerProxies(d *modelaccounts.Data, wanted *pyjson.Object) error {
	for _, h := range wanted.Keys() {
		if !modelaccounts.Supports(h) {
			return &modelaccounts.Error{Message: "This agent has no model accounts.", Status: 400, Code: "MODEL_ACCOUNT_HARNESS"}
		}
		proxy, err := modelaccounts.CheckProxy(pyjson.Str(orEmpty(wanted.Value(h))), true)
		if err != nil {
			return err
		}
		if d.ServerProxies == nil {
			d.ServerProxies = map[string]string{}
		}
		if proxy == "" {
			delete(d.ServerProxies, h)
		} else {
			d.ServerProxies[h] = proxy
		}
	}
	if len(d.ServerProxies) == 0 {
		d.ServerProxies = nil
	}
	return nil
}

// refreshServerQuota reads the quota of the server's own setup of harness now.
func refreshServerQuota(d modelaccounts.Data, harness string) {
	hostAcct := modelaccounts.Account{
		Harness: harness,
		Method:  modelaccounts.MethodSubscription,
		Host:    true,
		Proxy:   modelaccounts.ServerProxy(d, harness),
	}
	if !modelaccounts.QuotaCapabilities(hostAcct).CanRefresh {
		return
	}
	modelaccounts.RefreshAccountQuota(d, hostAcct, "", modelAccountEnv)
}
