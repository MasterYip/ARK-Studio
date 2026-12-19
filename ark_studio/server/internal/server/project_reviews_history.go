// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

// serializeReviewGroupHistory shapes ReviewGroupHistoryEntry slices into the
// backward-compatible top-level "review_groups" field of GET /api/needs/history.
func (c *reqCtx) serializeReviewGroupHistory(projectID string, entries []store.ReviewGroupHistoryEntry, lines map[string][]string) []any {
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		members := make([]any, 0, len(e.Members))
		lineSet := map[string]bool{}
		var groupLines []string
		for _, m := range e.Members {
			mo := pyjson.NewObject(
				"uid", m.UID,
				"title", m.Title,
				"type", m.Type,
				"status", m.Status,
				"outcome", m.Outcome,
			)
			if m.Archived {
				mo.Set("archived", true)
			}
			members = append(members, mo)
			for _, ln := range lines[m.UID] {
				if ln != "" && !lineSet[ln] {
					lineSet[ln] = true
					groupLines = append(groupLines, ln)
				}
			}
		}
		who := e.CreatedBy
		whoName := c.displayNameOf(who)
		if a, ok := strings.CutPrefix(who, "agent:"); ok {
			whoName = a
		}
		decidedName := c.displayNameOf(e.DecidedBy)
		if a, ok := strings.CutPrefix(e.DecidedBy, "assistant:"); ok {
			decidedName = a
		}
		o := pyjson.NewObject(
			"key", e.Key,
			"id", e.ID,
			"review_group_id", e.ID,
			"title", e.Title,
			"review_kind", e.ReviewKind,
			"action", e.Action,
			"state", e.State,
			"outcome", e.State,
			"round", e.Round,
			"note", excerptText(e.Note, 240),
			"at", e.At,
			"action_at", e.At,
			"who", who,
			"who_name", whoName,
			"decided_by", e.DecidedBy,
			"decided_by_name", decidedName,
			"members", members,
			"lines", boardStrings(groupLines),
		)
		if who != "" {
			c.labelRow(projectID, o, who, "who_label", e.Writer)
		}
		out = append(out, o)
	}
	return out
}
