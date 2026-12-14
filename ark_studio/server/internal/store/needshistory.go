// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only: the replies, mentions and assignments a person has dealt with,
// for the History tab of Research › Review (server/project_reviews.go
// GET /api/needs/history).  Decisions and reviews keep their own record
// (the needs: outcome tags); this is the rest of what Needs you listed.
//
// Read from the project database; the server adds what only the person's
// seen marks know (read or cleared, and when, org/reviewseen.go) and leaves
// out what still waits for them.
//   reply     a comment answering one of user's comments (window: ReplyWindow)
//   mention   a comment naming user ("@name") that does not answer them
//   assigned  a unit others assigned to user (unit_assignments keeps the
//             current assignment of each unit)
// State from the database: "answered" (user wrote on the thread since),
// "resolved" (the comment or the one it answers was resolved), "done"
// (the assigned unit is closed); "" when only the seen marks can tell.

import (
	"context"
	"sort"
	"strings"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// HistoryEntry is one reply, mention or assignment of user.
type HistoryEntry struct {
	Kind             string // reply | mention | assigned
	Key              string // the seen-mark key ("c:<id>", "m:<id>", "a:<uid>")
	ID               int64  // the comment (replies, mentions)
	UID, Title, Type string // the unit
	Status           string // the unit's status
	Who              string // who replied / mentioned / assigned
	Actor            string // the assignment's activity actor (assigned)
	Body             string // the comment (replies, mentions)
	Since            string // when it reached user
	State            string // answered | resolved | done | ""
	At               string // when State happened ("" when State is "")
	Writer           Writer // the agent session behind Who (agents only; agentwriter.go)
}

// NeedsHistory lists user's replies, mentions and assignments, newest first
// (at most limit of each kind).
func NeedsHistory(ctx context.Context, q sqlitedb.Querier, user string, limit int) ([]HistoryEntry, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return nil, nil
	}
	cutoff := clock.Format(clock.Now().Add(-ReplyWindow))
	var out []HistoryEntry
	// Replies to user's comments, with user's latest answer on the thread since.
	rows, err := sqlitedb.Query(ctx, q, `SELECT c.id, c.unit_id, c.author, c.body, c.created_at, u.uid, u.title, u.type, u.status,
            COALESCE(c.resolved_at, p.resolved_at, '') AS resolved_at,
            COALESCE((SELECT MAX(l.created_at) FROM unit_comments l WHERE l.unit_id=c.unit_id AND l.id>c.id
                AND l.author=p.author COLLATE NOCASE AND l.reply_to IN (c.id, p.id)), '') AS answered_at
        FROM unit_comments c
        JOIN unit_comments p ON p.id=c.reply_to AND p.unit_id=c.unit_id
        JOIN units u ON u.id=c.unit_id
        WHERE p.author=? COLLATE NOCASE AND c.author<>p.author COLLATE NOCASE AND u.archived=0 AND c.created_at>=?
        ORDER BY c.created_at DESC, c.id DESC LIMIT ?`, user, cutoff, limit)
	if err != nil {
		return nil, err
	}
	replied := map[int64]bool{}
	for _, r := range rows {
		e, err := commentHistory(ctx, q, r, "reply")
		if err != nil {
			return nil, err
		}
		e.Key = ReplyCard{ID: e.ID}.Key()
		replied[e.ID] = true
		out = append(out, e)
	}
	// Comments naming user that are not replies to them.
	rows, err = sqlitedb.Query(ctx, q, `SELECT c.id, c.unit_id, c.author, c.body, c.created_at, u.uid, u.title, u.type, u.status,
            COALESCE(p.author, '') AS parent_author, COALESCE(c.resolved_at, '') AS resolved_at,
            COALESCE((SELECT MAX(l.created_at) FROM unit_comments l WHERE l.unit_id=c.unit_id AND l.id>c.id
                AND l.author=? COLLATE NOCASE AND l.reply_to=c.id), '') AS answered_at
        FROM unit_comments c
        JOIN units u ON u.id=c.unit_id
        LEFT JOIN unit_comments p ON p.id=c.reply_to AND p.unit_id=c.unit_id
        WHERE instr(c.body, '@')>0 AND u.archived=0 AND c.created_at>=? AND c.author<>? COLLATE NOCASE
        ORDER BY c.created_at DESC, c.id DESC LIMIT ?`, user, cutoff, user, limit*4)
	if err != nil {
		return nil, err
	}
	mentions := 0
	for _, r := range rows {
		if mentions >= limit || replied[r.Int("id")] || sameUsername(r.Str("parent_author"), user) {
			continue
		}
		named := false
		for _, name := range ParseMentions(r.Str("body")) {
			named = named || sameUsername(name, user)
		}
		if !named {
			continue
		}
		e, err := commentHistory(ctx, q, r, "mention")
		if err != nil {
			return nil, err
		}
		e.Key = ReplyCard{ID: e.ID, Mention: true}.Key()
		out = append(out, e)
		mentions++
	}
	// Units assigned to user by others.
	if has, err := hasAssignmentTable(ctx, q); err != nil {
		return nil, err
	} else if has {
		rows, err = sqlitedb.Query(ctx, q, `SELECT a.assigned_by, a.actor, a.assigned_at, u.uid, u.title, u.type, u.status, u.updated_at,
                CASE WHEN u.status IN (`+closedStatusSQL()+`) THEN 1 ELSE 0 END AS closed
            FROM unit_assignments a JOIN units u ON u.id=a.unit_id
            WHERE a.assignee=? COLLATE NOCASE AND u.archived=0
            ORDER BY a.assigned_at DESC, u.id DESC LIMIT ?`, user, limit)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			e := HistoryEntry{Kind: "assigned", Key: AssignedUnit{UID: r.Str("uid")}.Key(), UID: r.Str("uid"), Title: r.Str("title"),
				Type: r.Str("type"), Status: r.Str("status"), Who: r.Str("assigned_by"), Actor: r.Str("actor"), Since: r.Str("assigned_at")}
			if e.Writer, err = writerNearUID(ctx, q, r.Str("actor"), e.UID, e.Since); err != nil {
				return nil, err
			}
			if r.Int("closed") != 0 {
				e.State, e.At = "done", markTime(r.Get("updated_at"))
			}
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Since > out[j].Since })
	return out, nil
}

func commentHistory(ctx context.Context, q sqlitedb.Querier, r sqlitedb.Row, kind string) (HistoryEntry, error) {
	e := HistoryEntry{Kind: kind, ID: r.Int("id"), UID: r.Str("uid"), Title: r.Str("title"), Type: r.Str("type"),
		Status: r.Str("status"), Who: r.Str("author"), Body: r.Str("body"), Since: markTime(r.Get("created_at"))}
	if at := r.Str("answered_at"); at != "" {
		e.State, e.At = "answered", markTime(at)
	} else if at := r.Str("resolved_at"); at != "" {
		e.State, e.At = "resolved", markTime(at)
	}
	var err error
	e.Writer, err = writerNear(ctx, q, e.Who, r.Int("unit_id"), r.Str("created_at"))
	return e, err
}
