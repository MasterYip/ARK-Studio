// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only: persistent review-group comments & acceptance notes (T-0997).
//
// Review group comments are stored directly on the group's first member unit
// (members[0], lowest position) in unit_comments with review_group_id = RG-<id>.
// This keeps discussions searchable, exportable, and permanently visible on
// members[0] even after closeGroup() deletes the review_groups row, while
// remaining backward-compatible with any pre-upgrade rows still sitting in
// review_group_comments.

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// isMissingReviewGroupColErr reports whether err is solely the expected
// pre-migration missing-column error on legacy read-only databases that have
// not run ensureCommentReviewGroupCol yet. All other SQL errors (locked DB,
// corrupt schema, missing table, I/O errors) must propagate to callers.
func isMissingReviewGroupColErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such column") && strings.Contains(msg, "review_group_id")
}

// firstGroupMember returns the first surviving member unit (by position) of a
// review group so group comments and acceptance notes can persist on it.
func firstGroupMember(ctx context.Context, q sqlitedb.Querier, groupID int64) (int64, string, string, bool, error) {
	r, ok, err := sqlitedb.QueryOne(ctx, q, `SELECT m.unit_id, u.uid, u.title
        FROM review_group_members m JOIN units u ON u.id=m.unit_id
        WHERE m.group_id=? ORDER BY m.position, m.unit_id LIMIT 1`, groupID)
	if err != nil || !ok {
		return 0, "", "", false, err
	}
	return r.Int("unit_id"), r.Str("uid"), r.Str("title"), true, nil
}

// migrateLegacyGroupComments copies any pre-T-0997 rows still stored in
// review_group_comments onto the group's first member unit before closeGroup
// deletes the group row (ON DELETE CASCADE).
func migrateLegacyGroupComments(w *wtx, groupID int64) error {
	legacy, err := sqlitedb.Query(w.ctx, w.q, "SELECT * FROM review_group_comments WHERE group_id=? ORDER BY created_at, id", groupID)
	if err != nil || len(legacy) == 0 {
		return err
	}
	m0ID, _, _, ok, err := firstGroupMember(w.ctx, w.q, groupID)
	if err != nil || !ok {
		return err
	}
	if err := ensureCommentReviewGroupCol(w.ctx, w.q); err != nil {
		return err
	}
	ref := groupRef(groupID)
	for _, c := range legacy {
		if _, err := w.q.ExecContext(w.ctx, `INSERT INTO unit_comments(unit_id,author,kind,body,created_at,resolved_at,resolved_by,review_group_id)
            VALUES(?,?,?,?,?,?,?,?)`, m0ID, c.Get("author"), c.Get("kind"), c.Get("body"),
			c.Get("created_at"), c.Get("resolved_at"), c.Get("resolved_by"), ref); err != nil {
			return err
		}
	}
	return nil
}

// persistGroupAcceptNote stores a non-empty review-group acceptance note on
// members[0] in unit_comments (without emitting a duplicate comment.create
// activity row, since DecideReviewGroup already logs review.group.decide).
func persistGroupAcceptNote(w *wtx, g sqlitedb.Row, members []sqlitedb.Row, action string, overrides map[string]string, note, author, now string) error {
	if note == "" || len(members) == 0 {
		return nil
	}
	m0Decision := action
	if v, ok := overrides[members[0].Str("uid")]; ok {
		m0Decision = v
	}
	if m0Decision == "send_back" {
		return nil
	}
	anyAccepted := false
	for _, m := range members {
		d := action
		if v, ok := overrides[m.Str("uid")]; ok {
			d = v
		}
		if m.Str("outcome") != "accepted" && d == "accept" {
			anyAccepted = true
			break
		}
	}
	if !anyAccepted {
		return nil
	}
	if err := ensureCommentReviewGroupCol(w.ctx, w.q); err != nil {
		return err
	}
	_, err := w.q.ExecContext(w.ctx,
		"INSERT INTO unit_comments(unit_id,author,kind,body,created_at,review_group_id) VALUES(?,?,?,?,?,?)",
		members[0].Int("unit_id"), author, "accepted", note, now, groupRef(g.Int("id")))
	return err
}

// AddReviewGroupComment adds a comment to a review group by persisting it on
// the group's first member unit (members[0]) in unit_comments tagged with
// review_group_id = RG-<id> (T-0997).
func (s *Store) AddReviewGroupComment(ctx context.Context, ref string, body any, author, actor string) (*pyjson.Object, error) {
	text, err := cleanText(body, "comment", maxComment)
	if err != nil {
		return nil, err
	}
	if text = pytext.Strip(text); text == "" {
		return nil, storeErr("comment text is required")
	}
	kind := "comment"
	if isAgent(actor) || author == "" {
		author = actor
	}
	if isAgent(actor) {
		kind = "agent_reply"
	}
	err = s.write(ctx, func(w *wtx) error {
		g, err := groupRow(ctx, w.q, ref)
		if err != nil {
			return err
		}
		if err := ensureCommentReviewGroupCol(ctx, w.q); err != nil {
			return err
		}
		m0ID, m0UID, m0Title, ok, err := firstGroupMember(ctx, w.q, g.Int("id"))
		if err != nil {
			return err
		}
		if !ok {
			return storeErr("review group %s has no member units", groupRef(g.Int("id")))
		}
		rgRef := groupRef(g.Int("id"))
		res, err := w.q.ExecContext(ctx, `INSERT INTO unit_comments(unit_id,author,kind,body,created_at,review_group_id)
                   VALUES(?,?,?,?,?,?)`, m0ID, author, kind, text, clock.UTCNow(), rgRef)
		if err != nil {
			return err
		}
		cid, _ := res.LastInsertId()
		w.units = append(w.units, m0ID)
		return w.log(actor, "comment.create", m0ID, pyjson.NewObject(
			"uid", m0UID, "title", m0Title, "comment_id", cid, "kind", kind,
			"reply_to", nil, "excerpt", pytext.Excerpt(text, 120),
			"review", rgRef, "review_title", g.Get("title"), "review_created_by", g.Get("created_by"),
			"author", author))
	})
	if err != nil {
		return nil, err
	}
	return s.ReviewGroup(ctx, ref)
}

// ResolveReviewGroupComment marks a group comment resolved (or open again).
// Checks unit_comments (T-0997) first and falls back to legacy
// review_group_comments for pre-upgrade rows.
func (s *Store) ResolveReviewGroupComment(ctx context.Context, ref string, commentID int64, resolved bool, actor string) (*pyjson.Object, error) {
	err := s.write(ctx, func(w *wtx) error {
		g, err := groupRow(ctx, w.q, ref)
		if err != nil {
			return err
		}
		if err := ensureCommentReviewGroupCol(ctx, w.q); err != nil {
			return err
		}
		rgRef := groupRef(g.Int("id"))
		if c, ok, err := sqlitedb.QueryOne(ctx, w.q, "SELECT id, unit_id, resolved_at FROM unit_comments WHERE id=? AND review_group_id=?", commentID, rgRef); err != nil {
			return err
		} else if ok {
			if pyjson.Truthy(c.Get("resolved_at")) != resolved {
				if resolved {
					_, err = w.q.ExecContext(ctx, "UPDATE unit_comments SET resolved_at=?, resolved_by=? WHERE id=?",
						clock.UTCNow(), actor, commentID)
				} else {
					_, err = w.q.ExecContext(ctx, "UPDATE unit_comments SET resolved_at=NULL, resolved_by=NULL WHERE id=?",
						commentID)
				}
				if err != nil {
					return err
				}
				unitID := c.Int("unit_id")
				w.units = append(w.units, unitID)
				action := "comment.reopen"
				if resolved {
					action = "comment.resolve"
				}
				u, _, err := sqlitedb.QueryOne(ctx, w.q, "SELECT uid, title FROM units WHERE id=?", unitID)
				if err != nil {
					return err
				}
				if err := w.log(actor, action, unitID, pyjson.NewObject(
					"uid", u.Get("uid"), "title", u.Get("title"), "comment_id", commentID, "review", rgRef)); err != nil {
					return err
				}
			}
			return nil
		}
		var res interface{ RowsAffected() (int64, error) }
		if resolved {
			res, err = w.q.ExecContext(ctx, "UPDATE review_group_comments SET resolved_at=?, resolved_by=? WHERE id=? AND group_id=?",
				clock.UTCNow(), actor, commentID, g.Int("id"))
		} else {
			res, err = w.q.ExecContext(ctx, "UPDATE review_group_comments SET resolved_at=NULL, resolved_by=NULL WHERE id=? AND group_id=?",
				commentID, g.Int("id"))
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return storeErr("comment not found on this review group: %d", commentID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ReviewGroup(ctx, ref)
}

// loadGroupComments merges unit_comments tagged with review_group_id and any
// legacy review_group_comments rows for group g, sorted by (created_at, id).
func loadGroupComments(ctx context.Context, q sqlitedb.Querier, g sqlitedb.Row) ([]any, int64, error) {
	id := g.Int("id")
	rgRef := groupRef(id)
	type rgCommentRow struct {
		createdAt string
		id        int64
		obj       *pyjson.Object
		open      bool
	}
	var merged []rgCommentRow
	crows, err := sqlitedb.Query(ctx, q, "SELECT * FROM review_group_comments WHERE group_id=? ORDER BY created_at, id", id)
	if err != nil {
		return nil, 0, err
	}
	for _, c := range crows {
		resolved := pyjson.Truthy(c.Get("resolved_at"))
		merged = append(merged, rgCommentRow{
			createdAt: c.Str("created_at"),
			id:        c.Int("id"),
			open:      !resolved && c.Str("kind") != "agent_reply",
			obj: pyjson.NewObject("id", c.Get("id"), "round", c.Get("round"), "author", c.Get("author"),
				"kind", c.Get("kind"), "body", c.Get("body"), "created_at", c.Get("created_at"), "resolved", resolved,
				"resolved_at", c.Get("resolved_at"), "review_group_id", rgRef),
		})
	}
	// Include descendant reply_to rows even if created before AddComment started
	// inheriting review_group_id (e.g. T-1022#1927 replying to #1926 on RG-360).
	ucrows, uerr := sqlitedb.Query(ctx, q, `WITH RECURSIVE rg_thread(id) AS (
			SELECT id FROM unit_comments WHERE review_group_id=?
			UNION
			SELECT c.id FROM unit_comments c JOIN rg_thread t ON c.reply_to=t.id
		)
		SELECT c.* FROM unit_comments c JOIN rg_thread t ON t.id=c.id
		WHERE c.kind!='accepted' ORDER BY c.created_at, c.id`, rgRef)
	if uerr != nil && !isMissingReviewGroupColErr(uerr) {
		return nil, 0, uerr
	}
	for _, c := range ucrows {
		resolved := pyjson.Truthy(c.Get("resolved_at"))
		merged = append(merged, rgCommentRow{
			createdAt: c.Str("created_at"),
			id:        c.Int("id"),
			open:      !resolved && c.Str("kind") != "agent_reply",
			obj: pyjson.NewObject("id", c.Get("id"), "unit_id", c.Get("unit_id"), "round", g.Get("round"),
				"author", c.Get("author"), "kind", c.Get("kind"), "body", c.Get("body"),
				"created_at", c.Get("created_at"), "reply_to", c.Get("reply_to"),
				"resolved", resolved, "resolved_at", c.Get("resolved_at"),
				"resolved_by", c.Get("resolved_by"), "review_group_id", rgRef),
		})
	}
	for i := 1; i < len(merged); i++ {
		for j := i; j > 0 && (merged[j].createdAt < merged[j-1].createdAt || (merged[j].createdAt == merged[j-1].createdAt && merged[j].id < merged[j-1].id)); j-- {
			merged[j], merged[j-1] = merged[j-1], merged[j]
		}
	}
	comments := make([]any, 0, len(merged))
	var open int64
	for _, mc := range merged {
		if mc.open {
			open++
		}
		comments = append(comments, mc.obj)
	}
	return comments, open, nil
}
