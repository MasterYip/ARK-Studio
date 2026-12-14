// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// Explicit fine-grained project member capability names (T-0495, D-0297).
const (
	CapEditGraph     = "edit_graph"
	CapEditFiles     = "edit_files"
	CapRunAgents     = "run_agents"
	CapUseGPU        = "use_gpu"
	CapManageProject = "manage_project"
	CapManageMembers = "manage_members"
)

// KnownCapabilities lists all valid boolean capability names in canonical order.
var KnownCapabilities = []string{
	CapEditGraph,
	CapEditFiles,
	CapRunAgents,
	CapUseGPU,
	CapManageProject,
	CapManageMembers,
}

// Capabilities is the resolved effective capability set of a member on one project.
type Capabilities struct {
	EditGraph         bool     `json:"edit_graph"`
	EditFiles         bool     `json:"edit_files"`
	RunAgents         bool     `json:"run_agents"`
	UseGPU            bool     `json:"use_gpu"`
	ManageProject     bool     `json:"manage_project"`
	ManageMembers     bool     `json:"manage_members"`
	AllowedGPUServers []string `json:"allowed_gpu_servers,omitempty"`
}

// CapabilityOverrides stores explicit per-grant overrides in capabilities_json.
// Nil fields inherit from the grant's base permission default.
type CapabilityOverrides struct {
	EditGraph         *bool     `json:"edit_graph,omitempty"`
	EditFiles         *bool     `json:"edit_files,omitempty"`
	RunAgents         *bool     `json:"run_agents,omitempty"`
	UseGPU            *bool     `json:"use_gpu,omitempty"`
	ManageProject     *bool     `json:"manage_project,omitempty"`
	ManageMembers     *bool     `json:"manage_members,omitempty"`
	AllowedGPUServers *[]string `json:"allowed_gpu_servers,omitempty"`
}

// AllCapabilities returns a Capabilities set with all 6 capabilities enabled
// and no GPU server allowlist restriction.
func AllCapabilities() Capabilities {
	return Capabilities{
		EditGraph:     true,
		EditFiles:     true,
		RunAgents:     true,
		UseGPU:        true,
		ManageProject: true,
		ManageMembers: true,
	}
}

// NoneCapabilities returns a Capabilities set with all 6 capabilities disabled.
func NoneCapabilities() Capabilities {
	return Capabilities{}
}

// DefaultCapabilities returns the default capability set for a project permission level.
// Decision 2A (D-0297): write grants edit_graph, edit_files, run_agents, but use_gpu
// defaults to false and must be explicitly enabled (or granted via admin/org admin).
func DefaultCapabilities(permission string) Capabilities {
	switch permission {
	case "admin":
		return AllCapabilities()
	case "write":
		return Capabilities{
			EditGraph: true,
			EditFiles: true,
			RunAgents: true,
			UseGPU:    false,
		}
	default:
		return NoneCapabilities()
	}
}

// Has reports whether the named boolean capability is enabled.
func (c Capabilities) Has(name string) bool {
	switch name {
	case CapEditGraph:
		return c.EditGraph
	case CapEditFiles:
		return c.EditFiles
	case CapRunAgents:
		return c.RunAgents
	case CapUseGPU:
		return c.UseGPU
	case CapManageProject:
		return c.ManageProject
	case CapManageMembers:
		return c.ManageMembers
	default:
		return false
	}
}

// Object converts Capabilities into the JSON object returned by API endpoints.
func (c Capabilities) Object() *pyjson.Object {
	servers := make([]any, len(c.AllowedGPUServers))
	for i, s := range c.AllowedGPUServers {
		servers[i] = s
	}
	return pyjson.NewObject(
		CapEditGraph, c.EditGraph,
		CapEditFiles, c.EditFiles,
		CapRunAgents, c.RunAgents,
		CapUseGPU, c.UseGPU,
		CapManageProject, c.ManageProject,
		CapManageMembers, c.ManageMembers,
		"allowed_gpu_servers", servers,
	)
}

func normalizeServerList(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, raw := range items {
		name := pytext.Strip(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ValidateCapabilitiesInput validates a JSON capabilities object from a grant or invite
// request and returns the parsed overrides and canonical JSON string.
func ValidateCapabilitiesInput(v any) (CapabilityOverrides, string, error) {
	if v == nil {
		return CapabilityOverrides{}, "{}", nil
	}
	obj, ok := v.(*pyjson.Object)
	if !ok {
		return CapabilityOverrides{}, "", orgErr(400, "capabilities must be an object", "CAPABILITY_INVALID")
	}
	var ov CapabilityOverrides
	for _, key := range obj.Keys() {
		val := obj.Value(key)
		if val == nil {
			continue
		}
		if key == "allowed_gpu_servers" {
			list, ok := val.([]any)
			if !ok {
				return CapabilityOverrides{}, "", orgErr(400, "allowed_gpu_servers must be an array of server names", "CAPABILITY_INVALID")
			}
			names := make([]string, 0, len(list))
			for _, item := range list {
				s, isStr := item.(string)
				if !isStr {
					return CapabilityOverrides{}, "", orgErr(400, "allowed_gpu_servers entries must be strings", "CAPABILITY_INVALID")
				}
				trimmed := pytext.Strip(s)
				if trimmed == "" || pytext.Len(trimmed) > 120 {
					return CapabilityOverrides{}, "", orgErr(400, "allowed_gpu_servers entries must be non-empty strings up to 120 characters", "CAPABILITY_INVALID")
				}
				names = append(names, trimmed)
			}
			norm := normalizeServerList(names)
			if norm == nil {
				norm = []string{}
			}
			ov.AllowedGPUServers = &norm
			continue
		}
		b, isBool := val.(bool)
		if !isBool {
			return CapabilityOverrides{}, "", orgErr(400, fmt.Sprintf("capability %q must be true or false", key), "CAPABILITY_INVALID")
		}
		bval := b
		switch key {
		case CapEditGraph:
			ov.EditGraph = &bval
		case CapEditFiles:
			ov.EditFiles = &bval
		case CapRunAgents:
			ov.RunAgents = &bval
		case CapUseGPU:
			ov.UseGPU = &bval
		case CapManageProject:
			ov.ManageProject = &bval
		case CapManageMembers:
			ov.ManageMembers = &bval
		default:
			return CapabilityOverrides{}, "", orgErr(400, fmt.Sprintf("unknown capability %q", key), "CAPABILITY_INVALID")
		}
	}
	return ov, MarshalCapabilityOverrides(ov), nil
}

// ResolveCapabilitiesPatch distinguishes an omitted "capabilities" key
// (explicit == false: preserve existing capabilities_json on update, default
// "{}" on create) from an explicitly present key (explicit == true: validate
// and overwrite, where explicit {} or explicit null resets overrides to "{}").
func ResolveCapabilitiesPatch(body *pyjson.Object) (capsJSON string, explicit bool, err error) {
	raw, ok := body.Get("capabilities")
	if !ok {
		return "", false, nil
	}
	_, capsJSON, err = ValidateCapabilitiesInput(raw)
	if err != nil {
		return "", true, err
	}
	return capsJSON, true, nil
}

// MarshalCapabilityOverrides serializes CapabilityOverrides to compact JSON ("{}" when empty).
func MarshalCapabilityOverrides(ov CapabilityOverrides) string {
	if ov.EditGraph == nil && ov.EditFiles == nil && ov.RunAgents == nil &&
		ov.UseGPU == nil && ov.ManageProject == nil && ov.ManageMembers == nil &&
		ov.AllowedGPUServers == nil {
		return "{}"
	}
	b, err := json.Marshal(ov)
	if err != nil || len(b) == 0 {
		return "{}"
	}
	return string(b)
}

// ParseCapabilityOverrides parses a stored capabilities_json column safely.
func ParseCapabilityOverrides(raw string) CapabilityOverrides {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return CapabilityOverrides{}
	}
	var ov CapabilityOverrides
	if err := json.Unmarshal([]byte(trimmed), &ov); err != nil {
		return CapabilityOverrides{}
	}
	if ov.AllowedGPUServers != nil {
		norm := normalizeServerList(*ov.AllowedGPUServers)
		if norm == nil {
			norm = []string{}
		}
		ov.AllowedGPUServers = &norm
	}
	return ov
}

// ApplyOverrides merges explicit overrides onto a base capability set.
func ApplyOverrides(base Capabilities, ov CapabilityOverrides) Capabilities {
	if ov.EditGraph != nil {
		base.EditGraph = *ov.EditGraph
	}
	if ov.EditFiles != nil {
		base.EditFiles = *ov.EditFiles
	}
	if ov.RunAgents != nil {
		base.RunAgents = *ov.RunAgents
	}
	if ov.UseGPU != nil {
		base.UseGPU = *ov.UseGPU
	}
	if ov.ManageProject != nil {
		base.ManageProject = *ov.ManageProject
	}
	if ov.ManageMembers != nil {
		base.ManageMembers = *ov.ManageMembers
	}
	if ov.AllowedGPUServers != nil {
		if len(*ov.AllowedGPUServers) == 0 {
			base.AllowedGPUServers = nil
		} else {
			base.AllowedGPUServers = append([]string(nil), (*ov.AllowedGPUServers)...)
		}
	}
	if !base.UseGPU {
		base.AllowedGPUServers = nil
	}
	return base
}

// EffectiveGrantCapabilities computes a single grant's effective capabilities
// from its permission level and capabilities_json overrides.
func EffectiveGrantCapabilities(permission, rawJSON string) Capabilities {
	return ApplyOverrides(DefaultCapabilities(permission), ParseCapabilityOverrides(rawJSON))
}

type grantSpec struct {
	permission string
	capsJSON   string
}

// resolveCapabilities computes deterministic effective capabilities from org role,
// optional direct user grant, and zero or more team grants:
//   - org owner/admin -> all capabilities enabled
//   - org viewer      -> hard ceiling: all capabilities disabled (read-only)
//   - team grants     -> union of enabled capabilities across team grants
//   - direct grant    -> union with team grants, except explicit direct overrides
//     (including explicit false) take precedence over team grants.
func resolveCapabilities(role string, direct *grantSpec, teams []grantSpec) Capabilities {
	if role == "owner" || role == "admin" {
		return AllCapabilities()
	}
	if role == "viewer" {
		return NoneCapabilities()
	}
	if direct == nil && len(teams) == 0 {
		return NoneCapabilities()
	}
	teamCaps := NoneCapabilities()
	anyTeamGPU := false
	teamGPUUnrestricted := false
	teamGPUServers := map[string]bool{}
	for _, tg := range teams {
		eff := EffectiveGrantCapabilities(tg.permission, tg.capsJSON)
		teamCaps.EditGraph = teamCaps.EditGraph || eff.EditGraph
		teamCaps.EditFiles = teamCaps.EditFiles || eff.EditFiles
		teamCaps.RunAgents = teamCaps.RunAgents || eff.RunAgents
		teamCaps.UseGPU = teamCaps.UseGPU || eff.UseGPU
		teamCaps.ManageProject = teamCaps.ManageProject || eff.ManageProject
		teamCaps.ManageMembers = teamCaps.ManageMembers || eff.ManageMembers
		if eff.UseGPU {
			anyTeamGPU = true
			if len(eff.AllowedGPUServers) == 0 {
				teamGPUUnrestricted = true
			} else {
				for _, s := range eff.AllowedGPUServers {
					teamGPUServers[s] = true
				}
			}
		}
	}
	if anyTeamGPU && !teamGPUUnrestricted && len(teamGPUServers) > 0 {
		list := make([]string, 0, len(teamGPUServers))
		for s := range teamGPUServers {
			list = append(list, s)
		}
		sort.Strings(list)
		teamCaps.AllowedGPUServers = list
	}
	if direct == nil {
		if !teamCaps.UseGPU {
			teamCaps.AllowedGPUServers = nil
		}
		return teamCaps
	}
	ov := ParseCapabilityOverrides(direct.capsJSON)
	directEff := ApplyOverrides(DefaultCapabilities(direct.permission), ov)
	res := Capabilities{
		EditGraph:     teamCaps.EditGraph || directEff.EditGraph,
		EditFiles:     teamCaps.EditFiles || directEff.EditFiles,
		RunAgents:     teamCaps.RunAgents || directEff.RunAgents,
		UseGPU:        teamCaps.UseGPU || directEff.UseGPU,
		ManageProject: teamCaps.ManageProject || directEff.ManageProject,
		ManageMembers: teamCaps.ManageMembers || directEff.ManageMembers,
	}
	// Explicit direct overrides (including explicit false) win over team grants.
	if ov.EditGraph != nil {
		res.EditGraph = *ov.EditGraph
	}
	if ov.EditFiles != nil {
		res.EditFiles = *ov.EditFiles
	}
	if ov.RunAgents != nil {
		res.RunAgents = *ov.RunAgents
	}
	if ov.UseGPU != nil {
		res.UseGPU = *ov.UseGPU
	}
	if ov.ManageProject != nil {
		res.ManageProject = *ov.ManageProject
	}
	if ov.ManageMembers != nil {
		res.ManageMembers = *ov.ManageMembers
	}
	if !res.UseGPU {
		res.AllowedGPUServers = nil
	} else if ov.AllowedGPUServers != nil {
		if len(*ov.AllowedGPUServers) > 0 {
			res.AllowedGPUServers = append([]string(nil), (*ov.AllowedGPUServers)...)
		}
	} else if directEff.UseGPU {
		res.AllowedGPUServers = nil
	} else {
		res.AllowedGPUServers = teamCaps.AllowedGPUServers
	}
	return res
}

// ensureCapabilitiesColumns idempotently adds capabilities_json to project_grants,
// team_grants, and project_invites for existing SQLite org databases.
func ensureCapabilitiesColumns(ctx context.Context, db *sqlitedb.DB) error {
	return db.Write(ctx, func(q sqlitedb.Querier) error {
		for _, table := range []string{"project_grants", "team_grants", "project_invites"} {
			rows, err := sqlitedb.Query(ctx, q, "PRAGMA table_info("+table+")")
			if err != nil {
				return err
			}
			have := false
			for _, r := range rows {
				if r.Str("name") == "capabilities_json" {
					have = true
					break
				}
			}
			if !have {
				if _, err := q.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN capabilities_json TEXT NOT NULL DEFAULT '{}'"); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil)
}

// ProjectCapabilities resolves the effective Capabilities of userRef (user ID or
// username) on projectID.
func (m *Manager) ProjectCapabilities(ctx context.Context, userRef, projectID string) (Capabilities, error) {
	e, err := m.cached("caps|"+pytext.Strip(userRef)+"|"+projectID, func() (memoEntry, error) {
		caps, err := m.projectCapabilities(ctx, userRef, projectID)
		return memoEntry{caps: caps}, err
	})
	return e.caps, err
}

func (m *Manager) projectCapabilities(ctx context.Context, userRef, projectID string) (Capabilities, error) {
	var result Capabilities
	err := m.DB.Read(ctx, func(q sqlitedb.Querier) error {
		text := pytext.Strip(userRef)
		if text == "" || projectID == "" {
			return nil
		}
		user, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM users WHERE id=?", text)
		if err != nil {
			return err
		}
		if !ok {
			user, ok, err = sqlitedb.QueryOne(ctx, q, "SELECT * FROM users WHERE username=? COLLATE NOCASE", text)
			if err != nil {
				return err
			}
		}
		if !ok || pyjson.Truthy(user.Get("disabled")) {
			return nil
		}
		orgID := DefaultOrgID
		if o, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM orgs ORDER BY created_at LIMIT 1"); err != nil {
			return err
		} else if ok {
			orgID = o.Str("id")
		}
		mem, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM memberships WHERE org_id=? AND user_id=?", orgID, user.Str("id"))
		if err != nil || !ok {
			return err
		}
		if _, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT * FROM projects WHERE id=?", projectID); err != nil || !ok {
			return err
		}
		role := mem.Str("role")
		if role == "owner" || role == "admin" {
			result = AllCapabilities()
			return nil
		}
		if role == "viewer" {
			result = NoneCapabilities()
			return nil
		}
		var direct *grantSpec
		if row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT permission, capabilities_json FROM project_grants WHERE project_id=? AND user_id=?",
			projectID, user.Str("id")); err != nil {
			return err
		} else if ok {
			direct = &grantSpec{permission: row.Str("permission"), capsJSON: row.Str("capabilities_json")}
		}
		trows, err := sqlitedb.Query(ctx, q, "SELECT g.permission, g.capabilities_json FROM team_grants g JOIN team_members tm "+
			"ON tm.team_id=g.team_id WHERE g.project_id=? AND tm.user_id=?", projectID, user.Str("id"))
		if err != nil {
			return err
		}
		teams := make([]grantSpec, len(trows))
		for i, r := range trows {
			teams[i] = grantSpec{permission: r.Str("permission"), capsJSON: r.Str("capabilities_json")}
		}
		result = resolveCapabilities(role, direct, teams)
		return nil
	})
	return result, err
}

// SetProjectGrantWithCapabilities upserts a user project grant with capabilities_json.
func (m *Manager) SetProjectGrantWithCapabilities(ctx context.Context, projectID, userID, permission, capsJSON, grantedBy string) error {
	if strings.TrimSpace(capsJSON) == "" {
		capsJSON = "{}"
	}
	return m.exec(ctx, "INSERT INTO project_grants(project_id,user_id,permission,capabilities_json,granted_by,created_at)"+
		" VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,user_id) DO UPDATE SET "+
		"permission=excluded.permission, capabilities_json=excluded.capabilities_json, granted_by=excluded.granted_by",
		projectID, userID, permission, capsJSON, grantedBy, clock.UTCNow())
}

// SetTeamGrantWithCapabilities upserts a team project grant with capabilities_json.
func (m *Manager) SetTeamGrantWithCapabilities(ctx context.Context, projectID, teamID, permission, capsJSON, grantedBy string) error {
	if strings.TrimSpace(capsJSON) == "" {
		capsJSON = "{}"
	}
	return m.exec(ctx, "INSERT INTO team_grants(project_id,team_id,permission,capabilities_json,granted_by,created_at)"+
		" VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,team_id) DO UPDATE SET "+
		"permission=excluded.permission, capabilities_json=excluded.capabilities_json, granted_by=excluded.granted_by",
		projectID, teamID, permission, capsJSON, grantedBy, clock.UTCNow())
}

// SetTeamGrant upserts a team project grant without overwriting existing capabilities_json.
func (m *Manager) SetTeamGrant(ctx context.Context, projectID, teamID, permission, grantedBy string) error {
	return m.exec(ctx, "INSERT INTO team_grants(project_id,team_id,permission,granted_by,created_at)"+
		" VALUES(?,?,?,?,?) ON CONFLICT(project_id,team_id) DO UPDATE SET "+
		"permission=excluded.permission, granted_by=excluded.granted_by",
		projectID, teamID, permission, grantedBy, clock.UTCNow())
}

// upsertGrant atomically checks capability ceilings and upserts a user or team grant.
// When explicit is false ("capabilities" key omitted from the request), an existing
// row's capabilities_json is preserved and checked against guard; a brand-new row
// defaults to "{}". When explicit is true, capabilities_json is overwritten.
func (m *Manager) upsertGrant(ctx context.Context, table, targetCol, projectID, targetID, permission, explicitCapsJSON string, explicit bool, guard grantActor, actorID string) (string, error) {
	finalCaps := "{}"
	if explicit {
		if strings.TrimSpace(explicitCapsJSON) != "" {
			finalCaps = explicitCapsJSON
		}
	}
	err := m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		if !explicit {
			row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT capabilities_json FROM "+table+" WHERE project_id=? AND "+targetCol+"=?", projectID, targetID)
			if err != nil {
				return err
			}
			if ok && strings.TrimSpace(row.Str("capabilities_json")) != "" {
				finalCaps = row.Str("capabilities_json")
			}
		}
		if err := guard.checkCapabilities(permission, finalCaps); err != nil {
			return err
		}
		now := clock.UTCNow()
		if explicit {
			_, err := q.ExecContext(ctx, "INSERT INTO "+table+"(project_id,"+targetCol+",permission,capabilities_json,granted_by,created_at)"+
				" VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,"+targetCol+") DO UPDATE SET "+
				"permission=excluded.permission, capabilities_json=excluded.capabilities_json, granted_by=excluded.granted_by",
				projectID, targetID, permission, finalCaps, actorID, now)
			return err
		}
		_, err := q.ExecContext(ctx, "INSERT INTO "+table+"(project_id,"+targetCol+",permission,capabilities_json,granted_by,created_at)"+
			" VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,"+targetCol+") DO UPDATE SET "+
			"permission=excluded.permission, granted_by=excluded.granted_by",
			projectID, targetID, permission, finalCaps, actorID, now)
		return err
	}, nil)
	return finalCaps, err
}

// GrantTeam grants a team access (and optional capabilities) to a project.
// It delegates to GrantProject, which handles both user and team grant bodies.
func (m *Manager) GrantTeam(ctx context.Context, actor, projectID string, body *pyjson.Object) (*pyjson.Object, error) {
	return m.GrantProject(ctx, actor, projectID, body)
}

// checkPermission: a project admin who is not an org admin grants at most
// their own permission.
func (g grantActor) checkPermission(permission string) error {
	if g.orgAdmin || PermissionRank[permission] <= PermissionRank[g.perm] {
		return nil
	}
	return orgErr(403, "you can grant at most your own access ("+g.perm+")", "GRANT_ABOVE_OWN")
}

// grantActor is who changes a project's grants and through which door:
// an organization admin or owner (Settings › Organization, any grant) or a
// project admin / member with manage_members on that project (D-0048, D-0297).
type grantActor struct {
	perm     string // the actor's own permission on the project
	orgAdmin bool
	caps     Capabilities
}

func (g grantActor) via() string {
	if g.orgAdmin {
		return "org_admin"
	}
	return "project_admin"
}

// grantGuard admits org admins/owners and project members with manage_members.
func (m *Manager) grantGuard(ctx context.Context, actor, projectID string) (grantActor, error) {
	perm, err := m.ProjectPermission(ctx, actor, projectID)
	if err != nil {
		return grantActor{}, err
	}
	if perm == "" {
		return grantActor{}, orgErr(404, "project not found or your account is not authorized for it", "PROJECT_NOT_ACCESSIBLE")
	}
	caps, err := m.ProjectCapabilities(ctx, actor, projectID)
	if err != nil {
		return grantActor{}, err
	}
	if !caps.ManageMembers {
		return grantActor{}, orgErr(403, "this action needs admin access to the project (your access is "+perm+")", "PROJECT_FORBIDDEN")
	}
	role, ok, err := m.RoleFor(ctx, actor)
	if err != nil {
		return grantActor{}, err
	}
	rank, known := RoleRank[role]
	return grantActor{perm: perm, orgAdmin: ok && known && rank >= RoleRank["admin"], caps: caps}, nil
}

// checkCapabilities verifies a non-org-admin actor does not grant capabilities
// or GPU servers they do not hold themselves.
func (g grantActor) checkCapabilities(permission, capsJSON string) error {
	if g.orgAdmin {
		return nil
	}
	eff := EffectiveGrantCapabilities(permission, capsJSON)
	for _, capName := range KnownCapabilities {
		if eff.Has(capName) && !g.caps.Has(capName) {
			return orgErr(403, "you cannot grant capability "+capName+" without holding it yourself", "GRANT_ABOVE_OWN")
		}
	}
	if eff.UseGPU && g.caps.UseGPU && len(g.caps.AllowedGPUServers) > 0 {
		if len(eff.AllowedGPUServers) == 0 {
			return orgErr(403, "you cannot grant unrestricted GPU access beyond your own allowed servers", "GRANT_ABOVE_OWN")
		}
		allowed := make(map[string]bool, len(g.caps.AllowedGPUServers))
		for _, s := range g.caps.AllowedGPUServers {
			allowed[s] = true
		}
		for _, s := range eff.AllowedGPUServers {
			if !allowed[s] {
				return orgErr(403, "you cannot grant GPU server "+s+" without holding access to it yourself", "GRANT_ABOVE_OWN")
			}
		}
	}
	return nil
}

// grantRowObject formats a project_grants or team_grants row, replacing the raw
// capabilities_json column with the resolved capabilities object.
func grantRowObject(r sqlitedb.Row) *pyjson.Object {
	out := pyjson.NewObject()
	for i, col := range r.Cols {
		if col == "capabilities_json" {
			continue
		}
		out.Set(col, r.Vals[i])
	}
	out.Set("capabilities", EffectiveGrantCapabilities(r.Str("permission"), r.Str("capabilities_json")).Object())
	return out
}

func grantRowObjects(rows []sqlitedb.Row) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = grantRowObject(r)
	}
	return out
}

// ListTeamsFor lists teams with team_grants filtered to projects the caller can read.
// Org admins and owners receive all team grants; non-admins never see inaccessible project IDs.
func (m *Manager) ListTeamsFor(ctx context.Context, username string) ([]any, error) {
	roleText, hasRole, err := m.RoleFor(ctx, username)
	if err != nil {
		return nil, err
	}
	orgAdmin := hasRole && RoleRank[roleText] >= RoleRank["admin"]
	var visible map[string]bool
	if !orgAdmin {
		visible, err = m.VisibleProjectIDs(ctx, username)
		if err != nil {
			return nil, err
		}
	}
	teams, err := m.rows(ctx, "SELECT * FROM teams WHERE org_id=? ORDER BY name COLLATE NOCASE", m.OrgID(ctx))
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, t := range teams {
		members, err := m.teamMembers(ctx, t.Str("id"))
		if err != nil {
			return nil, err
		}
		grants, err := m.rows(ctx, "SELECT * FROM team_grants WHERE team_id=?", t.Str("id"))
		if err != nil {
			return nil, err
		}
		filtered := []any{}
		for _, g := range grants {
			if orgAdmin || visible[g.Str("project_id")] {
				filtered = append(filtered, grantRowObject(g))
			}
		}
		out = append(out, rowObject(t).Set("members", members).Set("grants", filtered))
	}
	return out, nil
}

// projectMemberUsers returns UserPublic rows for actual members of projectID
// (org owners/admins plus users with direct or team grants on projectID).
func (m *Manager) projectMemberUsers(ctx context.Context, projectID string) ([]any, error) {
	rows, err := m.rows(ctx, `SELECT u.*, m.role AS role FROM users u
		JOIN memberships m ON m.user_id=u.id AND m.org_id=?
		WHERE u.disabled=0 AND (
		      m.role IN ('owner', 'admin')
		   OR EXISTS(SELECT 1 FROM project_grants g WHERE g.project_id=? AND g.user_id=u.id)
		   OR EXISTS(SELECT 1 FROM team_grants tg JOIN team_members tm ON tm.team_id=tg.team_id
		             WHERE tg.project_id=? AND tm.user_id=u.id))
		ORDER BY u.username COLLATE NOCASE`, m.OrgID(ctx), projectID, projectID)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, r := range rows {
		out = append(out, UserPublic(r, r.Get("role")))
	}
	return out, nil
}

// userOwnProjectGrants returns only caller's own direct grant and caller's own
// team grants/teams on projectID (for non-admin ProjectDetail responses).
func (m *Manager) userOwnProjectGrants(ctx context.Context, username, projectID string) (grants []any, tgrants []any, teams []any, err error) {
	grants, tgrants, teams = []any{}, []any{}, []any{}
	user, ok, err := m.UserByName(ctx, username)
	if err != nil || !ok {
		return grants, tgrants, teams, err
	}
	uid := user.Str("id")
	grows, err := m.rows(ctx, "SELECT g.user_id, u.username, u.display_name, g.permission, g.capabilities_json, g.created_at "+
		"FROM project_grants g JOIN users u ON u.id=g.user_id "+
		"WHERE g.project_id=? AND g.user_id=?", projectID, uid)
	if err != nil {
		return nil, nil, nil, err
	}
	grants = grantRowObjects(grows)
	tgrows, err := m.rows(ctx, "SELECT g.team_id, t.name, g.permission, g.capabilities_json, g.created_at FROM team_grants g "+
		"JOIN teams t ON t.id=g.team_id JOIN team_members tm ON tm.team_id=g.team_id "+
		"WHERE g.project_id=? AND tm.user_id=? ORDER BY t.name", projectID, uid)
	if err != nil {
		return nil, nil, nil, err
	}
	tgrants = grantRowObjects(tgrows)
	trows, err := m.rows(ctx, "SELECT t.* FROM teams t "+
		"JOIN team_grants g ON g.team_id=t.id JOIN team_members tm ON tm.team_id=t.id "+
		"WHERE t.org_id=? AND g.project_id=? AND tm.user_id=? ORDER BY t.name COLLATE NOCASE",
		m.OrgID(ctx), projectID, uid)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, t := range trows {
		members, err := m.teamMembers(ctx, t.Str("id"))
		if err != nil {
			return nil, nil, nil, err
		}
		teams = append(teams, rowObject(t).Set("members", members))
	}
	return grants, tgrants, teams, nil
}
