// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// enrichBoardSessionItem attaches recipient ("to"), unit branch lines,
// unit effective assignee ("assignee_effective"), and referenced decisions
// onto a /api/me/board session entry (T-0730 / D-0589).
func (c *reqCtx) enrichBoardSessionItem(item *pyjson.Object, ip *boardProject, user, owner string, decisionUIDs []string) {
	if item == nil {
		return
	}
	if to := strings.TrimSpace(user); to != "" {
		item.Set("to", to)
	} else if to := strings.TrimSpace(owner); to != "" {
		item.Set("to", to)
	}
	if ip == nil || ip.p.path == "" {
		return
	}
	e, ok := c.app.needsFor(c.ctx, ip.p.path)
	if !ok {
		return
	}
	if ref := strings.TrimSpace(pyjson.Str(item.Value("task_ref"))); ref != "" {
		item.Set("lines", boardStrings(e.lines[ref]))
		if a := strings.TrimSpace(e.assignees[ref]); a != "" {
			item.Set("assignee_effective", a)
		}
	}
	if len(decisionUIDs) > 0 {
		item.Set("decisions", boardDecisions(e.cards, decisionUIDs))
	}
}
