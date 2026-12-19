// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Replies to a person's comments, and comments that mention them
// ("@name", mentions.go), for Needs you and the notification feed
// (server/project_reviews.go GET /api/needs/replies, server/notifications.go).
//
// A reply waits for the person who wrote the comment it answers while
//   - its author is someone else (a person or an agent),
//   - the reply is not resolved, and the comment it answers is not resolved
//     by the person (an agent that answers and resolves the comment in one
//     go still reaches them),
//   - the person has not answered it on the thread since, and
//   - it is younger than ReplyWindow.
// Its seen key is "c:<comment id>" with the reply's time as since; it is
// read one by one, like an assignment ("c:" rows survive the list
// watermark), and cleared with "x:c:<id>".  Replies to agents' comments are
// not listed here: agentwatch routes them to the agent's session.

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// ReplyWindow: older replies are left out of Needs you.
const ReplyWindow = 30 * 24 * time.Hour

// ReplyCard is one reply that waits for To (the author of the comment it answers).
type ReplyCard struct {
	ID, ParentID            int64
	UID, Title, Type        string // the unit
	Author, To              string // who replied, whose comment it answers (or who is mentioned)
	Body, ParentBody, Since string
	Mention                 bool // the comment mentions To ("@name") rather than answers them
	// Action: cross-owner human action notice ("accepted" | "sent_back" |
	// "decided", owner_notices.go); "" for normal replies/mentions.
	// NoComment is true when the action was status-only (no unit_comments row).
	Action    string
	NoComment bool
	// ReviewKind: what the person's Assistant accepted ("approval" |
	// "acceptance"); "" for anything else.
	ReviewKind string
	// Agent: an agent's reply to To's message (agent_messages, agentconv.go):
	// ID is the message id, ParentBody the message, Target its conversation.
	Agent  bool
	Target string
	// Writer: the agent session that wrote it (agents only; agentwriter.go).
	Writer Writer
}

// Key is the seen-mark key of the notice: "c:<id>" for a reply, "m:<id>"
// for a unit mention, "rgm:<id>" for a review group mention, "op:<id>" for
// a cross-owner action notice, and "am:<id>" for an agent's reply to a message.
func (r ReplyCard) Key() string {
	if r.Action != "" {
		return OwnerNoticePrefix + strconv.FormatInt(r.ID, 10)
	}
	if r.Agent {
		return AgentReplyPrefix + strconv.FormatInt(r.ID, 10)
	}
	if r.Mention {
		if r.Type == "review_group" {
			return ReviewGroupMentionPrefix + strconv.FormatInt(r.ID, 10)
		}
		return "m:" + strconv.FormatInt(r.ID, 10)
	}
	return "c:" + strconv.FormatInt(r.ID, 10)
}

// Mark is the reply's seen mark.
func (r ReplyCard) Mark() NeedsMark {
	return NeedsMark{Key: r.Key(), Since: r.Since, By: r.Author, Assignee: r.To}
}

// ReplyCards lists the open replies to people's comments, newest first (any
// read connection, like NeedsCards).
func ReplyCards(ctx context.Context, q sqlitedb.Querier) ([]ReplyCard, error) {
	cutoff := clock.Format(clock.Now().Add(-ReplyWindow))
	rows, err := sqlitedb.Query(ctx, q, `SELECT c.id, c.unit_id, c.author, c.body, c.created_at, p.id AS parent_id,
            p.author AS parent_author, p.body AS parent_body, u.uid, u.title, u.type
        FROM unit_comments c
        JOIN unit_comments p ON p.id=c.reply_to AND p.unit_id=c.unit_id
        JOIN units u ON u.id=c.unit_id
        WHERE c.resolved_at IS NULL AND u.archived=0
          AND (p.resolved_at IS NULL OR (p.resolved_at>=c.created_at
                AND COALESCE(p.resolved_by,'')<>'' AND p.resolved_by<>p.author COLLATE NOCASE))
          AND p.author NOT LIKE 'agent:%' AND p.author<>''
          AND c.author<>p.author COLLATE NOCASE
          AND c.created_at>=?
          AND NOT EXISTS (SELECT 1 FROM unit_comments l WHERE l.unit_id=c.unit_id AND l.id>c.id
                AND l.author=p.author COLLATE NOCASE AND l.reply_to IN (c.id, p.id))
        ORDER BY c.created_at DESC, c.id DESC LIMIT 500`, cutoff)
	if err != nil {
		return nil, err
	}
	out := make([]ReplyCard, 0, len(rows))
	for _, r := range rows {
		w, err := writerNear(ctx, q, r.Str("author"), r.Int("unit_id"), r.Str("created_at"))
		if err != nil {
			return nil, err
		}
		out = append(out, ReplyCard{ID: r.Int("id"), ParentID: r.Int("parent_id"), UID: r.Str("uid"), Title: r.Str("title"),
			Type: r.Str("type"), Author: r.Str("author"), To: r.Str("parent_author"), Body: r.Str("body"),
			ParentBody: r.Str("parent_body"), Since: markTime(r.Get("created_at")), Writer: w})
	}
	mentions, err := mentionCards(ctx, q, cutoff)
	if err != nil {
		return nil, err
	}
	agents, err := agentReplyCards(ctx, q, cutoff)
	if err != nil {
		return nil, err
	}
	combined := out
	if len(mentions) > 0 {
		combined = append(combined, mentions...)
	}
	owners, err := ownerNoticeCards(ctx, q, cutoff, combined)
	if err != nil {
		return nil, err
	}
	if len(mentions) == 0 && len(agents) == 0 && len(owners) == 0 {
		return out, nil
	}
	out = append(append(combined, agents...), owners...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Since != out[j].Since {
			return out[i].Since > out[j].Since
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// BranchLines is every live unit's lines of work ("branch:" tags without the
// prefix), by uid: the message board files replies, assignments and
// sessions under the lines of the unit they are about.
func BranchLines(ctx context.Context, q sqlitedb.Querier) (map[string][]string, error) {
	rows, err := sqlitedb.Query(ctx, q, `SELECT u.uid, t.tag FROM unit_tags t JOIN units u ON u.id=t.unit_id
        WHERE t.tag LIKE 'branch:%' AND u.archived=0 ORDER BY u.uid, t.tag`)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, r := range rows {
		if line := strings.TrimPrefix(r.Str("tag"), "branch:"); line != "" {
			out[r.Str("uid")] = append(out[r.Str("uid")], line)
		}
	}
	return out, nil
}

// RepliesTo is the replies of cards that wait for user, without the ones
// the person cleared from Needs you.
func RepliesTo(cards []ReplyCard, user string, seen NeedsSeen) []ReplyCard {
	var out []ReplyCard
	for _, c := range cards {
		if user != "" && sameUsername(c.To, user) && !seen.Cleared(c.Key(), c.Since) {
			out = append(out, c)
		}
	}
	return out
}

// ReplyKeys are the seen keys of every open reply to user (the marks worth keeping).
func ReplyKeys(cards []ReplyCard, user string) map[string]bool {
	out := map[string]bool{}
	for _, c := range cards {
		if sameUsername(c.To, user) {
			out[c.Key()] = true
		}
	}
	return out
}

// AgentReplyPrefix is the seen key prefix of an agent's reply to a message.
const AgentReplyPrefix = "am:"

// ReviewGroupMentionPrefix is the seen key prefix of an @-mention inside a
// review group comment.
const ReviewGroupMentionPrefix = "rgm:"

// OwnerNoticePrefix is the seen key prefix of a cross-owner human action
// notice (accepted / sent_back / decided by a collaborator on another
// assignee's unit, owner_notices.go).
const OwnerNoticePrefix = "op:"

// agentReplyCards are the agents' replies to people's messages newer than
// cutoff, one per message (its latest reply; a new reply makes it unread
// again).  Projects without messages have no table: none.
func agentReplyCards(ctx context.Context, q sqlitedb.Querier, cutoff string) ([]ReplyCard, error) {
	return agentReplyCardsOf(ctx, q, cutoff, "", "")
}

// agentReplyCardsOf: agentReplyCards of one conversation (owner and target
// set) or all.
func agentReplyCardsOf(ctx context.Context, q sqlitedb.Querier, cutoff, owner, target string) ([]ReplyCard, error) {
	if ok, err := hasMessagesTable(ctx, q); err != nil || !ok {
		return nil, err
	}
	where, args := "m.answered_at IS NOT NULL AND m.answered_at>=?", []any{cutoff}
	if owner != "" {
		where, args = where+" AND m.owner=? AND m.target=?", append(args, owner, target)
	}
	rows, err := sqlitedb.Query(ctx, q, `SELECT m.id, m.owner, m.target, m.body, m.answered_at, m.thread_json,
            COALESCE(u.uid, '') uid, COALESCE(u.title, '') title, COALESCE(u.type, '') type
        FROM agent_messages m LEFT JOIN units u ON u.id=m.unit_id AND u.archived=0
        WHERE `+where+`
        ORDER BY m.answered_at DESC, m.id DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	var out []ReplyCard
	for _, r := range rows {
		thread := threadEntries(r.Str("thread_json"))
		if len(thread) == 0 {
			continue
		}
		last := thread[len(thread)-1]
		out = append(out, ReplyCard{ID: r.Int("id"), UID: r.Str("uid"), Title: r.Str("title"), Type: r.Str("type"),
			Author: pyjson.Str(last.Value("by")), To: r.Str("owner"), Body: pyjson.Str(last.Value("body")),
			ParentBody: r.Str("body"), Since: markTime(last.Value("at")), Agent: true, Target: r.Str("target"), Writer: WriterOf(last)})
	}
	return out, nil
}

// IsReplyKey: a reply, mention, cross-owner action notice, or agent reply key:
// "c:<digits>", "m:<digits>", "rgm:<digits>", "op:<digits>", or "am:<digits>".
func IsReplyKey(key string) bool {
	rest, ok := strings.CutPrefix(key, "c:")
	if !ok {
		rest, ok = strings.CutPrefix(key, "m:")
	}
	if !ok {
		rest, ok = strings.CutPrefix(key, ReviewGroupMentionPrefix)
	}
	if !ok {
		rest, ok = strings.CutPrefix(key, OwnerNoticePrefix)
	}
	if !ok {
		rest, ok = strings.CutPrefix(key, AgentReplyPrefix)
	}
	if !ok || rest == "" || len(rest) > 18 {
		return false
	}
	_, err := strconv.ParseInt(rest, 10, 64)
	return err == nil
}

// ConversationReplyMarks are the seen marks of the agents' replies in one
// conversation (Needs you, the board and the feed list them as "am:<id>"):
// reading the conversation reads them.
func (s *Store) ConversationReplyMarks(ctx context.Context, owner, target string) ([]NeedsMark, error) {
	var out []NeedsMark
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		cards, err := agentReplyCardsOf(ctx, q, clock.Format(clock.Now().Add(-ReplyWindow)), owner, target)
		for _, c := range cards {
			out = append(out, c.Mark())
		}
		return err
	})
	return out, err
}
