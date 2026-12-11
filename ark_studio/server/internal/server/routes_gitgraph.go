// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Git Graph (Go only, T-0559): a read-only view of the current project's
// registered Git repositories, task spaces and their linked worktrees.
//
//   GET /api/project/git-graph[?limit=50..500]
//   {
//     generated_at, limit,
//     repos: [{
//       name, path, root, kind, sources, ok, error,
//       branch, detached, head,
//       branches: [{name, tip, short, current}],
//       tags: [{name, tip, short}],
//       commits: [{hash, short, parents, author, author_email, date, subject,
//                  refs: [{name, kind}]}]
//     }]
//   }
//
// Discovery and inspection live in internal/gitgraph.  One bad or non-Git
// path answers ok=false in place; it never fails the other repositories.
// Nothing here writes, checks out or runs a hook.

import "arkstudio/go/internal/gitgraph"

const gitGraphPath = "/api/project/git-graph"

// gitGraphGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var gitGraphGoOnly = []PortedRoute{
	{"goonly:exact:" + gitGraphPath, "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, gitGraphGoOnly...) }

// gitGraphGet is GET /api/project/git-graph.
func (c *reqCtx) gitGraphGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	limit := int(c.qInt("limit", gitgraph.DefaultLimit, gitgraph.MinLimit, gitgraph.MaxLimit))
	out, err := gitgraph.Build(p.Path, limit)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}
