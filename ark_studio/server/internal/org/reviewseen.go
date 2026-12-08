// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

// Go only: what each person has seen of each project's Needs you list, for
// the project picker's "new for review" badges (internal/server/
// project_reviews.go, store/needscards.go).  Kept on the server so every
// device of the person agrees.
//
// review_seen has one row per (username, project, item):
//   item "*"        the list watermark: when the person last opened the
//                   project's Needs you list (since = seen_at = that time)
//   item "u:<uid>"  a unit (or "rg:RG-n" a review group) the person opened
//                   later, with the item's since at that time ("a:<uid>" an
//                   assignment, store/assignments.go)
//   item "x:a:<uid>" an assignment the person cleared from Needs you, with
//                   its since then ("c:<id>" / "x:c:<id>": a reply to the
//                   person's comment, store/replies.go, read or cleared;
//                   "m:<id>" / "x:m:<id>" the same for a mention,
//                   "op:<id>" / "x:op:<id>" for a cross-owner action notice,
//                   "am:<id>" / "x:am:<id>" for an agent's reply to a message)
// The watermark does not cover assignments, replies, mentions or owner action
// notices (they are read one by one), so it leaves the "a:", "c:", "m:", "rgm:",
// "op:", "am:" and "x:" rows alone; ForgetAssignments drops them once
// the assignment is gone.
// Opening the list moves the watermark and drops the item rows it covers,
// so the table holds at most one row per open item per person.
// tests/python/contract/statediff.py GO_ONLY_TABLES leaves the table out of
// the Python/Go state comparison.

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

const reviewSeenSchema = `CREATE TABLE IF NOT EXISTS review_seen(
  username TEXT NOT NULL,
  project_id TEXT NOT NULL,
  item TEXT NOT NULL,
  since TEXT NOT NULL DEFAULT '',
  seen_at TEXT NOT NULL,
  PRIMARY KEY(username, project_id, item)
)`

// reviewSeenWatermark is the item of the list watermark row.
const reviewSeenWatermark = "*"

// ReviewSeen is everything username has seen, by project id (one query).
func (m *Manager) ReviewSeen(ctx context.Context, username string) (map[string]store.NeedsSeen, error) {
	rows, err := m.rows(ctx, "SELECT project_id, item, since FROM review_seen WHERE username=?", strings.ToLower(username))
	if err != nil {
		return nil, err
	}
	out := map[string]store.NeedsSeen{}
	for _, r := range rows {
		id := r.Str("project_id")
		s, ok := out[id]
		if !ok {
			s = store.NeedsSeen{Items: map[string]string{}}
		}
		if item := r.Str("item"); item == reviewSeenWatermark {
			s.Watermark = r.Str("since")
		} else {
			s.Items[item] = r.Str("since")
		}
		out[id] = s
	}
	return out, nil
}

// ReviewSeenTimes is when username marked each item of the project
// (item -> seen_at): when a reply was read or an assignment cleared.
func (m *Manager) ReviewSeenTimes(ctx context.Context, username, projectID string) (map[string]string, error) {
	rows, err := m.rows(ctx, "SELECT item, seen_at FROM review_seen WHERE username=? AND project_id=? AND item<>?",
		strings.ToLower(username), projectID, reviewSeenWatermark)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Str("item")] = r.Str("seen_at")
	}
	return out, nil
}

// MarkReviewListSeen moves username's watermark of the project to at and
// forgets the item marks it covers.
func (m *Manager) MarkReviewListSeen(ctx context.Context, username, projectID, at string) error {
	user := strings.ToLower(username)
	return m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		if _, err := q.ExecContext(ctx, "INSERT INTO review_seen(username,project_id,item,since,seen_at) VALUES(?,?,?,?,?) "+
			"ON CONFLICT(username,project_id,item) DO UPDATE SET since=excluded.since, seen_at=excluded.seen_at "+
			"WHERE excluded.since >= review_seen.since", user, projectID, reviewSeenWatermark, at, at); err != nil {
			return err
		}
		// Assignments, replies, mentions and owner action notices are read one by one: the watermark leaves their marks.
		_, err := q.ExecContext(ctx, "DELETE FROM review_seen WHERE username=? AND project_id=? AND item<>? AND since<>'' AND since<? "+
			"AND item NOT LIKE ? AND item NOT LIKE ? AND item NOT LIKE ? AND item NOT LIKE ? AND item NOT LIKE ? AND item NOT LIKE ? AND item NOT LIKE ? AND item NOT LIKE ?", user, projectID, reviewSeenWatermark, at,
			store.ClearedPrefix+"%", "a:%", "c:%", "m:%", store.ReviewGroupMentionPrefix+"%", store.OwnerNoticePrefix+"%", store.AgentReplyPrefix+"%", store.OpenedPrefix+"%")
		return err
	}, nil)
}

// MarkReviewItemsSeen records the items (key -> the item's current since)
// as seen by username.
func (m *Manager) MarkReviewItemsSeen(ctx context.Context, username, projectID string, items map[string]string, at string) error {
	if len(items) == 0 {
		return nil
	}
	user := strings.ToLower(username)
	return m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		for key, since := range items {
			if _, err := q.ExecContext(ctx, "INSERT INTO review_seen(username,project_id,item,since,seen_at) VALUES(?,?,?,?,?) "+
				"ON CONFLICT(username,project_id,item) DO UPDATE SET since=excluded.since, seen_at=excluded.seen_at",
				user, projectID, key, since, at); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// ForgetAssignments drops username's read and cleared marks of assignments
// and replies ("a:", "c:") of the project that are not in keep (the ones
// still open).
func (m *Manager) ForgetAssignments(ctx context.Context, username, projectID string, keep map[string]bool) error {
	user := strings.ToLower(username)
	rows, err := m.rows(ctx, "SELECT item FROM review_seen WHERE username=? AND project_id=? AND (item LIKE ? OR item LIKE ? OR item LIKE ? OR item LIKE ? OR item LIKE ? OR item LIKE ? OR item LIKE ?)",
		user, projectID, store.ClearedPrefix+"%", "a:%", "c:%", "m:%", store.ReviewGroupMentionPrefix+"%", store.OwnerNoticePrefix+"%", store.AgentReplyPrefix+"%")
	if err != nil {
		return err
	}
	var gone []string
	for _, r := range rows {
		if item := r.Str("item"); !keep[strings.TrimPrefix(item, store.ClearedPrefix)] {
			gone = append(gone, item)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	return m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		for _, item := range gone {
			if _, err := q.ExecContext(ctx, "DELETE FROM review_seen WHERE username=? AND project_id=? AND item=?",
				user, projectID, item); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// ForgetReviewItems drops username's marks of these items of the project
// ("Mark as unread": the "o:" opened marks, store.OpenedPrefix).
func (m *Manager) ForgetReviewItems(ctx context.Context, username, projectID string, items []string) error {
	if len(items) == 0 {
		return nil
	}
	user := strings.ToLower(username)
	return m.DB.Write(ctx, func(q sqlitedb.Querier) error {
		for _, item := range items {
			if _, err := q.ExecContext(ctx, "DELETE FROM review_seen WHERE username=? AND project_id=? AND item=?", user, projectID, item); err != nil {
				return err
			}
		}
		return nil
	}, nil)
}

// HighlightOthers reports prefs.highlight_others_reviews of username:
// whether review items assigned to someone else count as new for them.
func (m *Manager) HighlightOthers(ctx context.Context, username string) bool {
	user, ok, err := m.UserByName(ctx, username)
	if err != nil || !ok {
		return false
	}
	prefs, _ := pyjson.Loads(user.Str("prefs_json"))
	o, _ := prefs.(*pyjson.Object)
	return o.Value("highlight_others_reviews") == true
}

// Viewer is seen[projectID] for username (the zero marks when there are
// none), with the viewer filled in (store.NeedsSeen.Pending).
func Viewer(seen map[string]store.NeedsSeen, projectID, username string, others bool) store.NeedsSeen {
	s := seen[projectID]
	s.User, s.Others = username, others
	return s
}
