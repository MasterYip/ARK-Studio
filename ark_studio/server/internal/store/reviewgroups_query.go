// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// ReviewGroupsOptions configures filtering, slim projection, and pagination for
// listing review groups (T-0956 / D-0795).
type ReviewGroupsOptions struct {
	Status string
	Unit   string
	Query  string
	Slim   bool
	Limit  int
	Offset int
}

// ReviewGroupsPage is the result of ReviewGroupsQuery.
type ReviewGroupsPage struct {
	Groups  []any
	Total   int
	HasMore bool
	Offset  int
	Limit   int
}

// ReviewGroupsQuery lists review groups with optional status/unit/q filtering,
// slim summary mode (skipping media, diffs, anchors, and comment bodies), and
// offset/limit pagination.
func (s *Store) ReviewGroupsQuery(ctx context.Context, opts ReviewGroupsOptions) (ReviewGroupsPage, error) {
	page := ReviewGroupsPage{Groups: []any{}, Offset: opts.Offset, Limit: opts.Limit}
	if page.Offset < 0 {
		page.Offset = 0
	}
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		if has, err := hasReviewTables(ctx, q); err != nil || !has {
			return err
		}
		conds := []string{}
		args := []any{}
		if st := strings.TrimSpace(opts.Status); st != "" {
			conds = append(conds, "status=?")
			args = append(args, st)
		}
		if unit := strings.TrimSpace(opts.Unit); unit != "" {
			conds = append(conds, `EXISTS (
				SELECT 1 FROM review_group_members m
				JOIN units u ON u.id=m.unit_id
				WHERE m.group_id=review_groups.id AND u.archived=0 AND LOWER(u.uid)=LOWER(?)
			)`)
			args = append(args, unit)
		}
		if kw := strings.TrimSpace(opts.Query); kw != "" {
			pat := "%" + strings.ToLower(kw) + "%"
			conds = append(conds, `(
				LOWER(title) LIKE ? OR LOWER(summary) LIKE ? OR LOWER('rg-' || id) LIKE ?
				OR EXISTS (
					SELECT 1 FROM review_group_members m
					JOIN units u ON u.id=m.unit_id
					WHERE m.group_id=review_groups.id AND u.archived=0
					  AND (LOWER(u.uid) LIKE ? OR LOWER(u.title) LIKE ?)
				)
			)`)
			args = append(args, pat, pat, pat, pat, pat)
		}
		query := "SELECT * FROM review_groups"
		if len(conds) > 0 {
			query += " WHERE " + strings.Join(conds, " AND ")
		}
		query += " ORDER BY opened_at DESC, id DESC"
		rows, err := sqlitedb.Query(ctx, q, query, args...)
		if err != nil {
			return err
		}
		page.Total = len(rows)
		if page.Offset >= len(rows) {
			rows = nil
		} else {
			rows = rows[page.Offset:]
			if opts.Limit > 0 && len(rows) > opts.Limit {
				rows = rows[:opts.Limit]
				page.HasMore = true
			}
		}
		for _, g := range rows {
			var o *pyjson.Object
			if opts.Slim {
				o, err = s.slimGroupObject(ctx, q, g)
			} else {
				o, err = s.groupObject(ctx, q, g, true)
			}
			if err != nil {
				return err
			}
			page.Groups = append(page.Groups, o)
		}
		return nil
	})
	return page, err
}

func (s *Store) slimGroupObject(ctx context.Context, q sqlitedb.Querier, g sqlitedb.Row) (*pyjson.Object, error) {
	id := g.Int("id")
	members, err := sqlitedb.Query(ctx, q, `SELECT m.outcome, u.uid, u.title, u.type, u.status, u.assignee
                   FROM review_group_members m JOIN units u ON u.id=m.unit_id
                   WHERE m.group_id=? AND u.archived=0 ORDER BY m.position`, id)
	if err != nil {
		return nil, err
	}
	list := make([]any, 0, len(members))
	memberUIDs := make([]any, 0, len(members))
	memberAssignees := make([]string, 0, len(members))
	pending := int64(0)
	for _, m := range members {
		if ma := strings.TrimSpace(m.Str("assignee")); ma != "" {
			memberAssignees = append(memberAssignees, ma)
		}
		if m.Str("outcome") == "" {
			pending++
		}
		uid := m.Str("uid")
		memberUIDs = append(memberUIDs, uid)
		list = append(list, pyjson.NewObject(
			"uid", uid,
			"title", m.Get("title"),
			"type", m.Get("type"),
			"status", m.Get("status"),
			"assignee", nilIfEmpty(strings.TrimSpace(m.Str("assignee"))),
			"outcome", nilIfEmpty(m.Str("outcome")),
		))
	}
	openCount := int64(0)
	crows, err := sqlitedb.Query(ctx, q, `SELECT COUNT(*) AS n FROM review_group_comments
                   WHERE group_id=? AND (resolved_at IS NULL OR resolved_at='') AND kind!='agent_reply'`, id)
	if err != nil {
		return nil, err
	}
	if len(crows) > 0 {
		openCount += crows[0].Int("n")
	}
	ucrows, uerr := sqlitedb.Query(ctx, q, `WITH RECURSIVE rg_thread(id) AS (
			SELECT id FROM unit_comments WHERE review_group_id=?
			UNION
			SELECT c.id FROM unit_comments c JOIN rg_thread t ON c.reply_to=t.id
		)
		SELECT COUNT(*) AS n FROM unit_comments c JOIN rg_thread t ON t.id=c.id
		WHERE (c.resolved_at IS NULL OR c.resolved_at='') AND c.kind NOT IN ('agent_reply','accepted')`, groupRef(id))
	if uerr != nil && !isMissingReviewGroupColErr(uerr) {
		return nil, uerr
	}
	if len(ucrows) > 0 {
		openCount += ucrows[0].Int("n")
	}
	groupAssignee := reviewGroupAssignee(memberAssignees, g.Str("created_by"))
	return pyjson.NewObject(
		"id", groupRef(id),
		"kind", "review_group",
		"review_kind", normalizeReviewKind(g.Str("kind")),
		"title", g.Get("title"),
		"status", g.Get("status"),
		"round", g.Get("round"),
		"assignee", nilIfEmpty(groupAssignee),
		"assignee_effective", nilIfEmpty(groupAssignee),
		"opened_at", g.Get("opened_at"),
		"updated_at", g.Get("updated_at"),
		"pending", pending,
		"comments_open", openCount,
		"member_uids", memberUIDs,
		"members", list,
	), nil
}
