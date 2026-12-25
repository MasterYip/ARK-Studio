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

const maxRunningChildren = 8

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
