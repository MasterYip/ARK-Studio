// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// POST /api/agent-sessions: once per launch request (launch_once.go) and
// child sessions started by agents (D-0067, 2026-11-30).
//
// An agent may start an ARK session with its own personal token.  When the
// request comes from an ARK session (that session's own token, or a token
// of the same person with an X-ARK-Session header, agent_session.go), the
// new session is that session's child unless parent_id names another one:
// it shows in the parent's 子智能体 tab, its access never exceeds the
// parent's, it stays in the parent's project, and it runs as the parent's
// owner (so only model accounts that person may use).  An external agent
// with a personal token starts a top-level session within the token
// owner's rights.  A parent runs at most maxRunningChildren children.

import (
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/project"
)

const (
	maxRunningChildren = 8
	agentProvidersPath = "/api/agent/v1/providers"
)

var agentSessionLaunchGoOnly = []PortedRoute{
	{"goonly:exact:" + agentProvidersPath, "GET,HEAD"},
	{"goonly:exact:" + agentSessionsListPath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, agentSessionLaunchGoOnly...) }

// accessRank orders access modes from least to most; a child is clamped to
// its parent's rank.
var accessRank = map[string]int{"read_only": 0, "plan": 1, "ask": 2, "accept_edits": 3, "full_access": 4}

func accessToken(v any) string {
	return strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(pytext.Strip(pyjson.Str(v))))
}

// childLaunch checks parent_id (filled in from the calling ARK session for
// an agent) and clamps the requested access to the parent's.
func (c *reqCtx) childLaunch(p *project.Project, body *pyjson.Object) error {
	m := c.app.Sessions
	parentID := pytext.Strip(strOrEmpty(body.Value("parent_id")))
	if parentID == "" && c.token != nil {
		if id, _ := c.agentSessionLink(); id != "" {
			parentID = id
			body.Set("parent_id", id)
		}
	}
	if parentID == "" {
		return nil
	}
	parent, err := m.Get(parentID)
	if err != nil {
		return err
	}
	if m.ProjectID(parent) != p.ID() {
		return apiErr(400, "The parent session belongs to another project.", "PARENT_OTHER_PROJECT")
	}
	if c.token != nil && c.app.Auth() != nil {
		if owner, _ := m.Owner(parent); owner == "" || owner != c.actor() {
			return apiErr(403, "An agent can start child sessions only under its own person's sessions.", "PARENT_NOT_YOURS")
		}
	}
	running := 0
	for _, s := range m.Sessions() {
		if pyjson.Str(m.MetaValue(s, "parent_id")) == parentID && m.IsActive(s) {
			running++
		}
	}
	if running >= maxRunningChildren {
		return apiErr(429, "The parent session already runs 8 child sessions; wait for one to finish.", "TOO_MANY_CHILDREN")
	}
	parentAccess := accessToken(m.MetaValue(parent, "access_mode"))
	if _, ok := accessRank[parentAccess]; !ok {
		parentAccess = "read_only"
	}
	asked := body.Value("access_mode")
	if asked == nil || pytext.Strip(pyjson.Str(asked)) == "" {
		if c.token != nil {
			body.Set("access_mode", parentAccess) // an agent's child works like its parent
		}
		return nil
	}
	if rank, ok := accessRank[accessToken(asked)]; !ok || rank > accessRank[parentAccess] {
		body.Set("access_mode", parentAccess)
	}
	return nil
}

// prepareSessionLaunch applies the user's preferred default access mode (when
// omitted by a human caller), parent permissions and pre-agent snapshot to
// normal launches and launches seeded from the session library.
func (c *reqCtx) prepareSessionLaunch(p *project.Project, body *pyjson.Object) error {
	if err := c.requireShellPresetAllowed(strOrEmpty(body.Value("platform"))); err != nil {
		return err
	}
	if c.token == nil && (body.Value("access_mode") == nil || pytext.Strip(pyjson.Str(body.Value("access_mode"))) == "") && c.app.Org != nil {
		if actor := pytext.Strip(c.actor()); actor != "" && actor != "local" {
			if profile, err := c.app.Org.Profile(c.ctx, actor); err == nil && profile != nil {
				if prefs, _ := profile.Value("prefs").(*pyjson.Object); prefs != nil {
					if v, ok := prefs.Value("default_session_access").(string); ok && (v == "full_access" || v == "read_only") {
						body.Set("access_mode", v)
					}
				}
			}
		}
	}
	if err := c.childLaunch(p, body); err != nil {
		return err
	}
	if accessToken(body.Value("access_mode")) == "full_access" && c.app.Blackbox != nil {
		func() {
			defer func() { _ = recover() }()
			_, _ = c.app.Blackbox.Snapshot(c.ctx, bbProject{c.app, p}, "pre-agent", false)
		}()
	}
	return nil
}

// launchOnceKey is the de-duplication key of a launch request, "" when the
// request sent no usable client_request_id.
func (c *reqCtx) launchOnceKey(p *project.Project, body *pyjson.Object) string {
	id := pytext.Strip(strOrEmpty(body.Value("client_request_id")))
	if !reClientRequestID.MatchString(id) {
		return ""
	}
	return p.ID() + "\x00" + c.actor() + "\x00" + id
}

// startSessionOnce runs start once per launch key: a repeated request gets
// the session the first one started (deduplicated: true).
func (c *reqCtx) startSessionOnce(key string, start func() (string, *pyjson.Object, error)) (*pyjson.Object, error) {
	if key == "" {
		_, out, err := start()
		return out, err
	}
	for {
		entry, first := c.app.launches.claim(key, time.Now())
		if first {
			id, out, err := start()
			c.app.launches.finish(key, entry, id, time.Now())
			return out, err
		}
		select {
		case <-entry.done:
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		}
		if entry.id == "" {
			continue // the first attempt failed: this one starts
		}
		s, err := c.app.Sessions.Get(entry.id)
		if err != nil {
			return nil, err
		}
		return pyjson.NewObject("session", c.app.Sessions.Public(s, true), "deduplicated", true), nil
	}
}

func stripSessionLaunchDetails(out *pyjson.Object) {
	if out == nil {
		return
	}
	if s, ok := out.Value("session").(*pyjson.Object); ok && s != nil {
		for _, k := range []string{"prompt", "read_token", "command_preview", "workspace", "read_env"} {
			s.Delete(k)
		}
	}
}

// launchSession handles POST /api/agent-sessions and POST /api/agent/v1/sessions
// with identical auth, launch-once idempotency, child clamping, and quota checks.
func (c *reqCtx) launchSession(body *pyjson.Object, detail bool) error {
	if body == nil {
		return apiErr(400, "JSON body is required.", "BAD_REQUEST")
	}
	p, err := c.requireSessionLaunch() // write access and a Linux account (session_isolation.go)
	if err != nil {
		return err
	}
	if p.ID() == demoID {
		return apiErr(403, "Coding agents are disabled in the demo project. Chat and Assistant are still available.", "DEMO_AGENTS_DISABLED")
	}
	m := c.app.Sessions
	h := c.sessionHooks()
	out, err := c.startSessionOnce(c.launchOnceKey(p, body), func() (string, *pyjson.Object, error) {
		c.clampSessionProjectManage(p, body)
		if err := c.prepareSessionLaunch(p, body); err != nil {
			return "", nil, err
		}
		s, err := c.startProjectSession(h, body)
		if err != nil {
			return "", nil, err
		}
		return s.ID, pyjson.NewObject("session", m.Public(s, detail)), nil
	})
	if err != nil {
		return err
	}
	if !detail {
		stripSessionLaunchDetails(out)
	}
	c.ok(out)
	return nil
}

// agentLaunchSessionPost answers POST /api/agent/v1/sessions.
func (c *reqCtx) agentLaunchSessionPost(path string, body *pyjson.Object) (bool, error) {
	if path != agentSessionsListPath {
		return false, nil
	}
	if c.app.Sessions == nil {
		return true, apiErr(503, "Agent sessions are not available on this server.", "SESSIONS_UNAVAILABLE")
	}
	return true, c.launchSession(body, false)
}

func sanitizeStringList(v any) []any {
	switch list := v.(type) {
	case []any:
		out := make([]any, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		out := make([]any, 0, len(list))
		for _, s := range list {
			out = append(out, s)
		}
		return out
	default:
		return []any{}
	}
}

func sanitizeModelOptions(v any) []any {
	rawList, ok := v.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(rawList))
	for _, raw := range rawList {
		o, ok := raw.(*pyjson.Object)
		if !ok || o == nil {
			continue
		}
		id := pytext.Strip(strOrEmptyAny(o.Value("id")))
		if id == "" {
			continue
		}
		item := pyjson.NewObject("id", id)
		for _, k := range []string{"label", "default_effort", "description"} {
			if s := pytext.Strip(strOrEmptyAny(o.Value(k))); s != "" {
				item.Set(k, s)
			}
		}
		if o.Has("efforts") {
			item.Set("efforts", sanitizeStringList(o.Value("efforts")))
		}
		if o.Has("default") {
			item.Set("default", pyjson.Truthy(o.Value("default")))
		}
		out = append(out, item)
	}
	return out
}

// agentSessionDiscoveryGet dispatches GET /api/agent/v1/providers and
// GET /api/agent/v1/sessions so routes_views.go stays under its size ratchet.
func (c *reqCtx) agentSessionDiscoveryGet(path string) (bool, error) {
	if handled, err := c.agentProvidersGet(path); handled {
		return true, err
	}
	return c.agentPeerSessionsGet(path)
}

// agentProvidersGet answers GET /api/agent/v1/providers with a strictly
// allow-listed, read-only catalog of launchable harnesses, models, efforts,
// and access modes (never returning credentials, env vars, or account details).
func (c *reqCtx) agentProvidersGet(path string) (bool, error) {
	if path != agentProvidersPath {
		return false, nil
	}
	p, err := c.require("read")
	if err != nil {
		return true, err
	}
	c.noteAgentSeen(p)
	list := []any{}
	if c.app.Sessions != nil {
		presets := c.app.Sessions.PresetsPublic(c.sessionHooks(), c.actor())
		c.filterShellPresetPublic(presets)
		for _, preset := range presets {
			if preset == nil {
				continue
			}
			prov, _ := preset.Value("provider").(*pyjson.Object)
			caps, _ := preset.Value("provider_capabilities").(*pyjson.Object)
			available := pyjson.Truthy(preset.Value("available"))
			installed := available
			var authenticated any
			status, authState, version := "", "", ""
			if prov != nil {
				installed = pyjson.Truthy(prov.Value("installed"))
				authenticated = prov.Value("authenticated")
				status = strOrEmptyAny(prov.Value("status"))
				authState = strOrEmptyAny(prov.Value("auth_state"))
				version = strOrEmptyAny(prov.Value("version"))
			}
			models := sanitizeStringList(preset.Value("models"))
			modelOpts := []any{}
			if caps != nil {
				if len(models) == 0 {
					models = sanitizeStringList(caps.Value("models"))
				}
				modelOpts = sanitizeModelOptions(caps.Value("model_options"))
			}
			entry := pyjson.NewObject(
				"id", strOrEmptyAny(preset.Value("id")),
				"label", strOrEmptyAny(preset.Value("label")),
				"description", strOrEmptyAny(preset.Value("description")),
				"available", available,
				"installed", installed,
				"authenticated", authenticated,
				"status", status,
				"auth_state", authState,
				"version", version,
				"models", models,
				"model_options", modelOpts,
				"efforts", sanitizeStringList(preset.Value("efforts")),
				"access_modes", sanitizeStringList(preset.Value("access_modes")),
				"default_permission_mode", strOrEmptyAny(preset.Value("default_permission_mode")),
				"supports_approval", pyjson.Truthy(preset.Value("supports_approval")),
				"approval_modes", sanitizeStringList(preset.Value("approval_modes")),
				"project_enabled", pyjson.Truthy(preset.Value("project_enabled")),
				"personal_available", pyjson.Truthy(preset.Value("personal_available")),
				"availability_source", strOrEmptyAny(preset.Value("availability_source")),
			)
			if d := strOrEmptyAny(preset.Value("disabled")); d != "" {
				entry.Set("disabled", d)
			}
			if reason := strOrEmptyAny(preset.Value("unavailable_reason")); reason != "" {
				entry.Set("unavailable_reason", reason)
			}
			list = append(list, entry)
		}
	}
	c.ok(pyjson.NewObject(
		"providers", list,
		"max_running_children", int64(maxRunningChildren),
		"launch", c.sessionLaunchState(),
	))
	return true, nil
}
