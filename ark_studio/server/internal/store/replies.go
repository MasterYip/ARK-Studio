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
}

// Key is the seen-mark key of the notice: "c:<id>" for a reply, "m:<id>"
// for a mention (one comment may be both: then it is listed as the reply).
func (r ReplyCard) Key() string {
	if r.Mention {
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
	rows, err := sqlitedb.Query(ctx, q, `SELECT c.id, c.author, c.body, c.created_at, p.id AS parent_id,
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
		out = append(out, ReplyCard{ID: r.Int("id"), ParentID: r.Int("parent_id"), UID: r.Str("uid"), Title: r.Str("title"),
			Type: r.Str("type"), Author: r.Str("author"), To: r.Str("parent_author"), Body: r.Str("body"),
			ParentBody: r.Str("parent_body"), Since: markTime(r.Get("created_at"))})
	}
	mentions, err := mentionCards(ctx, q, cutoff)
	if err != nil {
		return nil, err
	}
	if len(mentions) == 0 {
		return out, nil
	}
	out = append(out, mentions...)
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

// IsReplyKey: a reply or mention notice key, "c:<digits>" or "m:<digits>".
func IsReplyKey(key string) bool {
	rest, ok := strings.CutPrefix(key, "c:")
	if !ok {
		rest, ok = strings.CutPrefix(key, "m:")
	}
	if !ok || rest == "" || len(rest) > 18 {
		return false
	}
	_, err := strconv.ParseInt(rest, 10, 64)
	return err == nil
}
