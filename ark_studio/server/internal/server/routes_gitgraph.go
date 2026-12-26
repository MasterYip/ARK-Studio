// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Git Graph (Go only, T-0559 / T-1010 / T-1018): read-only views of the current
// project's registered Git repositories across devices, individual commit
// details (body, committer, changed files with +/- stats) and per-file unified
// diffs.
//
//   GET /api/project/git-graph[?limit=50..500&remotes=0|1]
//   GET /api/project/git-graph/commit?path=<repo-path>&hash=<commit-hash>
//   GET /api/project/git-graph/diff?path=<repo-path>&hash=<commit-hash>&file=<rel-path>[&old_file=<rel-path>]
//
// Discovery and inspection live in internal/gitgraph.  Remote device checkouts
// are never probed on the local filesystem; unreachable repositories are sorted
// at the bottom.  Nothing here writes, fetches, checks out or runs hooks.

import (
	"errors"

	"arkstudio/go/internal/gitgraph"
)

const (
	gitGraphPath       = "/api/project/git-graph"
	gitGraphCommitPath = "/api/project/git-graph/commit"
	gitGraphDiffPath   = "/api/project/git-graph/diff"
)

// gitGraphGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var gitGraphGoOnly = []PortedRoute{
	{"goonly:exact:" + gitGraphPath, "GET,HEAD"},
	{"goonly:exact:" + gitGraphCommitPath, "GET,HEAD"},
	{"goonly:exact:" + gitGraphDiffPath, "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, gitGraphGoOnly...) }

// gitGraphGet is GET /api/project/git-graph.
func (c *reqCtx) gitGraphGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	limit := int(c.qInt("limit", gitgraph.DefaultLimit, gitgraph.MinLimit, gitgraph.MaxLimit))
	remotesParam := c.query.First("remotes", "")
	includeRemotes := remotesParam != "0" && remotesParam != "false"
	out, err := gitgraph.BuildWithOptions(p.Path, limit, includeRemotes)
	if err != nil {
		return err
	}
	c.ok(out)
	return nil
}

// gitGraphCommitGet is GET /api/project/git-graph/commit?path=...&hash=...
func (c *reqCtx) gitGraphCommitGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	out, err := gitgraph.CommitDetail(p.Path, c.query.First("path", ""), c.query.First("hash", ""))
	if err != nil {
		var ce gitgraph.CommitError
		if errors.As(err, &ce) {
			return apiErr(ce.Status, ce.Message, "GITGRAPH_COMMIT_INVALID")
		}
		return err
	}
	c.ok(out)
	return nil
}

// gitGraphDiffGet is GET /api/project/git-graph/diff?path=...&hash=...&file=...[&old_file=...]
func (c *reqCtx) gitGraphDiffGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	out, err := gitgraph.CommitFileDiff(
		p.Path,
		c.query.First("path", ""),
		c.query.First("hash", ""),
		c.query.First("file", ""),
		c.query.First("old_file", ""),
	)
	if err != nil {
		var ce gitgraph.CommitError
		if errors.As(err, &ce) {
			return apiErr(ce.Status, ce.Message, "GITGRAPH_DIFF_INVALID")
		}
		return err
	}
	c.ok(out)
	return nil
}
