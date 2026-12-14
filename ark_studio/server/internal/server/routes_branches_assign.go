// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Research-line branch assign endpoint & Agent API mirrors (T-0597):
//
//   POST /api/project/branches/assign           assign/replace/remove branch:<name> on units or part_of subtrees
//   GET  /api/agent/v1/project/branches/suggest mirror of GET /api/project/branches/suggest
//   POST /api/agent/v1/project/branches/rename  mirror of POST /api/project/branches/rename
//   POST /api/agent/v1/project/branches/assign  mirror of POST /api/project/branches/assign

import (
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/store"
)

const (
	branchAssignPath        = "/api/project/branches/assign"
	agentBranchSuggestPath  = "/api/agent/v1/project/branches/suggest"
	agentBranchRenamePath   = "/api/agent/v1/project/branches/rename"
	agentBranchAssignPath   = "/api/agent/v1/project/branches/assign"
)

var branchAssignRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + branchAssignPath, "POST"},
	{"goonly:exact:" + agentBranchSuggestPath, "GET,HEAD"},
	{"goonly:exact:" + agentBranchRenamePath, "POST"},
	{"goonly:exact:" + agentBranchAssignPath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, branchAssignRoutesGoOnly...) }

// branchAssignPost handles POST /api/project/branches/assign and
// POST /api/agent/v1/project/branches/assign.
func (c *reqCtx) branchAssignPost(body *pyjson.Object, actorOverride string) error {
	p, err := c.require("write")
	if err != nil {
		return err
	}
	if err := c.requireCap(org.CapEditGraph); err != nil {
		return err
	}
	if body == nil {
		body = pyjson.NewObject()
	}
	var units []string
	if list, ok := body.Value("units").([]any); ok {
		for _, u := range list {
			if s, ok := u.(string); ok && s != "" {
				units = append(units, s)
			}
		}
	}
	actor := actorOverride
	if actor == "" {
		actor = c.writeActor()
	}
	out, err := p.Store.AssignLine(c.ctx, store.AssignLineReq{
		Branch:  strOrEmpty(body.Value("branch")),
		Units:   units,
		Subtree: pyjson.Truthy(body.Value("subtree")),
		Mode:    strOrEmpty(body.Value("mode")),
		DryRun:  pyjson.Truthy(body.Value("dry_run")),
	}, actor, c.who(p))
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// agentBranchesGet answers GET /api/agent/v1/branches and
// GET /api/agent/v1/project/branches/suggest.
func (c *reqCtx) agentBranchesGet(path string) (bool, error) {
	switch path {
	case agentBranchesPath:
		return true, c.branchesGet()
	case agentBranchSuggestPath:
		return true, c.branchSuggestGet()
	}
	return false, nil
}

// agentBranchesPost answers POST /api/agent/v1/project/branches(/rename|/assign).
func (c *reqCtx) agentBranchesPost(path string, body *pyjson.Object, actor string) (bool, error) {
	switch path {
	case agentBranchPrefix:
		return true, c.agentBranchPrefixPost(body, actor)
	case agentBranchRenamePath:
		p, err := c.requireManage()
		if err != nil {
			return true, err
		}
		var units []string
		if list, ok := body.Value("units").([]any); ok {
			for _, u := range list {
				if s, ok := u.(string); ok && s != "" {
					units = append(units, s)
				}
			}
		}
		out, err := p.Store.RenameLine(c.ctx, strOrEmpty(body.Value("from")), strOrEmpty(body.Value("to")), units,
			pyjson.Truthy(body.Value("dry_run")), agentActor(actor), c.who(p))
		if err != nil {
			return true, err
		}
		c.ok(out)
		return true, nil
	case agentBranchAssignPath:
		return true, c.branchAssignPost(body, agentActor(actor))
	}
	return false, nil
}
