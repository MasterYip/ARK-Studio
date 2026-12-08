// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

// access_policy.go: server-level GPU access policy evaluation (T-0495 / D-0297).
//
// gpu_servers.yaml is the authoritative upper bound for which configured servers
// a caller may see, discover, probe, dispatch to, or submit jobs on. Project
// Setup registrations can only enable servers explicitly scoped as "project"
// (and never widen "owner", "users", or "projects" restrictions).

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// AccessContext captures the caller and project context used to evaluate
// ServerAccessAllowed against gpu_servers.yaml.
type AccessContext struct {
	Actor                  string
	IsOrgAdmin             bool
	UserTeams              []string
	ProjectID              string
	ProjectSetupRegistered bool
	AuthRequired           bool
	CanUseGPU              bool
	AllowedGPUServers      []string
}

func inFoldList(target string, list []string) bool {
	want := strings.ToLower(strings.TrimSpace(target))
	if want == "" {
		return false
	}
	for _, item := range list {
		if strings.ToLower(strings.TrimSpace(item)) == want {
			return true
		}
	}
	return false
}

func anyInFoldList(candidates, allowlist []string) bool {
	if len(candidates) == 0 || len(allowlist) == 0 {
		return false
	}
	for _, c := range candidates {
		if inFoldList(c, allowlist) {
			return true
		}
	}
	return false
}

// ServerAccessAllowed evaluates whether server is accessible under cfg's policy
// for ac. Disabled servers and worker_tunnel entries (handled separately by the
// worker hub) return false.
func ServerAccessAllowed(cfg, server *pyjson.Object, ac AccessContext) bool {
	if server == nil || !serverEnabled(server) {
		return false
	}
	if ServerBackend(server) == "worker_tunnel" {
		return false
	}
	name := strings.TrimSpace(pyjson.Str(server.Value("name")))
	scope := ServerEffectiveScopeFor(server, cfg, ac.AuthRequired)
	actor := strings.ToLower(strings.TrimSpace(ac.Actor))
	owner := strings.ToLower(strings.TrimSpace(ServerOwner(server)))

	userServerAllowed := func() bool {
		if !ac.AuthRequired || ac.IsOrgAdmin {
			return true
		}
		if !ac.CanUseGPU {
			return false
		}
		if len(ac.AllowedGPUServers) > 0 && !inFoldList(name, ac.AllowedGPUServers) {
			return false
		}
		return true
	}

	switch scope {
	case "owner":
		return !ac.AuthRequired || ac.IsOrgAdmin || (owner != "" && actor != "" && owner == actor)
	case "users":
		if !ac.AuthRequired || ac.IsOrgAdmin {
			return true
		}
		if owner != "" && actor != "" && owner == actor {
			return true
		}
		if actor != "" && inFoldList(actor, ServerAllowedUsers(server)) {
			return true
		}
		if anyInFoldList(ac.UserTeams, ServerAllowedTeams(server)) {
			return true
		}
		return false
	case "projects":
		projects := ServerProjects(server)
		if len(projects) == 0 || !inFoldList(ac.ProjectID, projects) {
			return false
		}
		return userServerAllowed()
	case "project":
		if !ac.ProjectSetupRegistered {
			return false
		}
		return userServerAllowed()
	case "all":
		return userServerAllowed()
	default:
		return false
	}
}

// AllowedConfiguredServers returns the names of enabled servers in
// gpu_servers.yaml that pass ServerAccessAllowed for ac.
//
// setupRegistered is the set of server names confirmed/eligible from Setup for
// this caller (confirmed project layer for non-admins; project layer + caller's
// own user layer for org admins or local mode). It is ONLY consulted for
// servers whose effective scope is "project" — it can NEVER bypass "owner",
// "users", or "projects" restrictions.
func (s *Service) AllowedConfiguredServers(ac AccessContext, setupRegistered []string) []string {
	st := s.inspect()
	if st.fatal != nil || st.config == nil || !s.enabled(st.config) {
		return nil
	}
	regSet := make(map[string]bool, len(setupRegistered))
	for _, r := range setupRegistered {
		if k := scopeKey(r); k != "" {
			regSet[k] = true
		}
	}
	servers, _ := st.config.Value("servers").([]any)
	var out []string
	for _, item := range servers {
		srv, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		name := strings.TrimSpace(pyjson.Str(srv.Value("name")))
		if name == "" {
			continue
		}
		srvCtx := ac
		srvCtx.ProjectSetupRegistered = regSet[scopeKey(name)]
		if ServerAccessAllowed(st.config, srv, srvCtx) {
			out = append(out, name)
		}
	}
	return out
}

// DiscoverableServers returns the server names that Setup discovery/verify may
// expose to ac. For org admins and local mode, "project"-scoped servers are
// discoverable so admins can register them; for non-admins, only servers
// already allowed by policy (and confirmed project registration) are returned.
func (s *Service) DiscoverableServers(ac AccessContext, setupRegistered []string) []string {
	st := s.inspect()
	if st.fatal != nil || st.config == nil || !s.enabled(st.config) {
		return nil
	}
	regSet := make(map[string]bool, len(setupRegistered))
	for _, r := range setupRegistered {
		if k := scopeKey(r); k != "" {
			regSet[k] = true
		}
	}
	servers, _ := st.config.Value("servers").([]any)
	var out []string
	for _, item := range servers {
		srv, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		name := strings.TrimSpace(pyjson.Str(srv.Value("name")))
		if name == "" {
			continue
		}
		srvCtx := ac
		if !ac.AuthRequired || ac.IsOrgAdmin {
			srvCtx.ProjectSetupRegistered = true
		} else {
			srvCtx.ProjectSetupRegistered = regSet[scopeKey(name)]
		}
		if ServerAccessAllowed(st.config, srv, srvCtx) {
			out = append(out, name)
		}
	}
	return out
}

// serverListItem formats one configured server for ServersFor, attaching a safe
// visibility badge ("owner" | "users" | "projects" | "project" | "all") without
// leaking other users' names or SSH connection details to non-admins.
func serverListItem(srv, cfg *pyjson.Object, sc Scope) *pyjson.Object {
	vis := ServerEffectiveScopeFor(srv, cfg, sc.AuthRequired)
	if !sc.Admin {
		out := memberServer(PublicServer(srv))
		out.Set("visibility", vis)
		return out
	}
	out := PublicServer(srv)
	out.Set("visibility", vis)
	return out
}

func errSubmitForbidden() error {
	return &Error{403, "GPU job submission is not permitted for your account.", CodeForbidden}
}

func (sc Scope) checkSubmitBody(body *pyjson.Object) error {
	if !sc.MaySubmit() {
		return errSubmitForbidden()
	}
	if body != nil && !sc.All {
		if name := strings.TrimSpace(strField(body, "server")); name != "" && !sc.Allows(name) {
			return errNotRegistered(name)
		}
	}
	return nil
}

func (sc Scope) checkSubmitWorkflow(payload *pyjson.Object) error {
	if !sc.MaySubmit() {
		return errSubmitForbidden()
	}
	if payload == nil || sc.All {
		return nil
	}
	if name := strings.TrimSpace(strField(payload, "server")); name != "" && !sc.Allows(name) {
		return errNotRegistered(name)
	}
	if steps, ok := payload.Value("steps").([]any); ok {
		for _, item := range steps {
			if step, isObj := item.(*pyjson.Object); isObj && step != nil {
				if name := strings.TrimSpace(strField(step, "server")); name != "" && !sc.Allows(name) {
					return errNotRegistered(name)
				}
			}
		}
	}
	return nil
}
