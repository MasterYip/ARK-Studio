// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// The project's roadmap (Go only; store/roadmap.go), drawn by the "Roadmap"
// graph layout:
//
//	GET  /api/project/roadmap     read access; ?scope=topic:<uid> or line:<line>
//	GET  /api/agent/v1/roadmap    the same, for agents
//	POST /api/agent/v1/roadmap    {base_revision, roadmap, scope}: write access
//
// Without scope it is the project's roadmap.  A topic or line without one of
// its own reads the part of the project's that comes from its units (own
// false, store.ScopedRoadmap).
//
// A write replaces the document, so it names the revision it was based on:
// 409 ROADMAP_CHANGED when someone else wrote in between.  A roadmap larger
// than the project's budget (limits) is saved and answered with warnings.

import (
	"errors"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const (
	roadmapPath      = "/api/project/roadmap"
	agentRoadmapPath = "/api/agent/v1/roadmap"
)

var roadmapGoOnly = []PortedRoute{
	{"goonly:exact:" + roadmapPath, "GET,HEAD"},
	{"goonly:exact:" + agentRoadmapPath, "GET,HEAD,POST"},
}

// agentProjectGets are Go-only agent reads of the current project (agentGet).
var agentProjectGets = map[string]func(*reqCtx, *project.Project) error{
	promptsAgentPath: (*reqCtx).agentPromptsGet, // routes_prompts.go
	agentRoadmapPath: (*reqCtx).roadmapReply,
}

func (c *reqCtx) roadmapGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	return c.roadmapReply(p)
}

func (c *reqCtx) roadmapReply(p *project.Project) error {
	out, err := p.Store.ScopedRoadmap(c.ctx, c.query.First("scope", ""))
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// agentRoadmapPost answers POST /api/agent/v1/roadmap (the caller checked the
// agent's write access).
func (c *reqCtx) agentRoadmapPost(s *store.Store, body *pyjson.Object, actor string) error {
	doc, ok := body.Value("roadmap").(*pyjson.Object)
	if !ok {
		return apiErr(400, "roadmap is required: {goal, lanes, points}", "")
	}
	base, ok := body.Value("base_revision").(int64)
	if !ok {
		return apiErr(400, "base_revision is required: the revision from GET "+agentRoadmapPath+" (0 when there is no roadmap yet)", "")
	}
	scope, _ := body.Value("scope").(string)
	saved, err := s.SaveScopedRoadmap(c.ctx, scope, doc, base, actor)
	if errors.Is(err, store.ErrRoadmapStale) {
		return apiErr(409, err.Error(), "ROADMAP_CHANGED")
	}
	if err != nil {
		return err
	}
	out := pyjson.NewObject("revision", saved.Revision, "scope", saved.Scope)
	if len(saved.Warnings) > 0 {
		out.Set("warnings", roadmapWarnings(saved.Warnings))
	}
	c.ok(out)
	return nil
}

func roadmapWarnings(list []string) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, s)
	}
	return out
}
