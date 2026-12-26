// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only: comments that mention a person ("@name"), listed with the
// replies to them (replies.go) in Needs you, Home and the message board.
//
// A mention waits for the named person while
//   - the comment is someone else's and not resolved,
//   - it is not also a reply to that person's comment (then the reply is
//     listed), and the person has not answered it on the thread since, and
//   - it is younger than ReplyWindow.
// Names are matched case-insensitively against whoever reads the list; a
// name nobody signs in with, or someone without access to the project,
// never sees it.  "@name" inside code (`...` or fenced blocks) or as part
// of an e-mail address does not count.  Its seen key is "m:<comment id>".

import (
	"context"
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

var (
	mentionRe     = regexp.MustCompile(`(^|[^A-Za-z0-9_.+@-])@([A-Za-z0-9][A-Za-z0-9._+-]{0,63})`)
	fencedCodeRe  = regexp.MustCompile("(?s)```.*?(```|$)")
	inlineCodeRe  = regexp.MustCompile("`[^`\n]*`")
	mentionMaxPer = 20
)

// ParseMentions is the usernames a comment body mentions, in order, once
// each (the case of the first time), without trailing sentence dots.
func ParseMentions(body string) []string {
	text := inlineCodeRe.ReplaceAllString(fencedCodeRe.ReplaceAllString(body, " "), " ")
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionRe.FindAllStringSubmatch(text, -1) {
		name := strings.TrimRight(m[2], ".-_+")
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
		if len(out) >= mentionMaxPer {
			break
		}
	}
	return out
}

// mentionCards lists the open mentions newer than cutoff (ReplyCards),
// covering both unit_comments ("m:<id>") and review_group_comments ("rgm:<id>").
func mentionCards(ctx context.Context, q sqlitedb.Querier, cutoff string) ([]ReplyCard, error) {
	var out []ReplyCard
	rows, err := sqlitedb.Query(ctx, q, `SELECT c.id, c.author, c.body, c.created_at, c.unit_id,
            COALESCE(c.review_group_id, '') AS review_group_id,
            COALESCE(p.author, '') AS parent_author, u.uid, u.title, u.type
        FROM unit_comments c
        JOIN units u ON u.id=c.unit_id
        LEFT JOIN unit_comments p ON p.id=c.reply_to AND p.unit_id=c.unit_id
        WHERE c.resolved_at IS NULL AND u.archived=0 AND instr(c.body, '@')>0 AND c.created_at>=?
        ORDER BY c.created_at DESC, c.id DESC LIMIT 500`, cutoff)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		// Who answered which comment since (reply_to), to drop answered mentions.
		answered := map[int64]map[string]bool{}
		ids := make([]any, 0, len(rows))
		marks := make([]string, 0, len(rows))
		rgRefs := make([]any, 0)
		seenRG := map[string]bool{}
		for _, r := range rows {
			ids = append(ids, r.Int("id"))
			marks = append(marks, "?")
			if rg := strings.TrimSpace(r.Str("review_group_id")); rg != "" && !seenRG[rg] {
				seenRG[rg] = true
				rgRefs = append(rgRefs, rg)
			}
		}
		later, err := sqlitedb.Query(ctx, q, `SELECT reply_to, author FROM unit_comments WHERE reply_to IN (`+strings.Join(marks, ",")+`)`, ids...)
		if err != nil {
			return nil, err
		}
		for _, r := range later {
			id := r.Int("reply_to")
			if answered[id] == nil {
				answered[id] = map[string]bool{}
			}
			answered[id][strings.ToLower(r.Str("author"))] = true
		}
		// For comments posted inside a review group (flat thread without
		// reply_to), any later comment by the mentioned person in the same
		// review_group_id also answers the mention.
		latestByRGAuthor := map[string]map[string]int64{}
		if len(rgRefs) > 0 {
			rgLater, err := sqlitedb.Query(ctx, q, `SELECT review_group_id, id, author FROM unit_comments WHERE review_group_id IN (`+sqlitedb.Marks(len(rgRefs))+`)`, rgRefs...)
			if err != nil {
				return nil, err
			}
			for _, r := range rgLater {
				rg := strings.TrimSpace(r.Str("review_group_id"))
				if latestByRGAuthor[rg] == nil {
					latestByRGAuthor[rg] = map[string]int64{}
				}
				key := strings.ToLower(strings.TrimSpace(r.Str("author")))
				if r.Int("id") > latestByRGAuthor[rg][key] {
					latestByRGAuthor[rg][key] = r.Int("id")
				}
			}
		}
		for _, r := range rows {
			author, parent := r.Str("author"), r.Str("parent_author")
			rg := strings.TrimSpace(r.Str("review_group_id"))
			cid := r.Int("id")
			var w Writer
			for _, name := range ParseMentions(r.Str("body")) {
				low := strings.ToLower(name)
				if sameUsername(name, author) || sameUsername(name, parent) || answered[cid][low] || (rg != "" && latestByRGAuthor[rg][low] > cid) {
					continue
				}
				if w == (Writer{}) {
					if w, err = writerNear(ctx, q, author, r.Int("unit_id"), r.Str("created_at")); err != nil {
						return nil, err
					}
				}
				out = append(out, ReplyCard{ID: cid, UID: r.Str("uid"), Title: r.Str("title"), Type: r.Str("type"),
					Author: author, To: name, Body: r.Str("body"), Since: markTime(r.Get("created_at")), Mention: true, Writer: w})
			}
		}
	}
	rgMentions, err := reviewGroupMentionCards(ctx, q, cutoff)
	if err != nil {
		return nil, err
	}
	out = append(out, rgMentions...)
	return out, nil
}

// reviewGroupMentionCards lists open @-mentions in review_group_comments
// newer than cutoff, dropping mentions the named person answered on the same
// group thread since.
func reviewGroupMentionCards(ctx context.Context, q sqlitedb.Querier, cutoff string) ([]ReplyCard, error) {
	has, err := hasReviewTables(ctx, q)
	if err != nil || !has {
		return nil, err
	}
	rows, err := sqlitedb.Query(ctx, q, `SELECT c.id, c.group_id, c.author, c.body, c.created_at, g.title
        FROM review_group_comments c
        JOIN review_groups g ON g.id=c.group_id
        WHERE c.resolved_at IS NULL AND instr(c.body, '@')>0 AND c.created_at>=?
        ORDER BY c.created_at DESC, c.id DESC LIMIT 500`, cutoff)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// Track each person's latest comment id per group to drop answered mentions.
	groupIDs := make([]any, 0, len(rows))
	seenGroup := map[int64]bool{}
	for _, r := range rows {
		gid := r.Int("group_id")
		if !seenGroup[gid] {
			seenGroup[gid] = true
			groupIDs = append(groupIDs, gid)
		}
	}
	latestByAuthor := map[int64]map[string]int64{}
	later, err := sqlitedb.Query(ctx, q, `SELECT group_id, id, author FROM review_group_comments WHERE group_id IN (`+sqlitedb.Marks(len(groupIDs))+`)`, groupIDs...)
	if err != nil {
		return nil, err
	}
	for _, r := range later {
		gid := r.Int("group_id")
		if latestByAuthor[gid] == nil {
			latestByAuthor[gid] = map[string]int64{}
		}
		key := strings.ToLower(strings.TrimSpace(r.Str("author")))
		if r.Int("id") > latestByAuthor[gid][key] {
			latestByAuthor[gid][key] = r.Int("id")
		}
	}
	var out []ReplyCard
	for _, r := range rows {
		author := r.Str("author")
		gid, cid := r.Int("group_id"), r.Int("id")
		ref := groupRef(gid)
		var w Writer
		var wLoaded bool
		for _, name := range ParseMentions(r.Str("body")) {
			if sameUsername(name, author) || latestByAuthor[gid][strings.ToLower(name)] > cid {
				continue
			}
			if !wLoaded {
				wLoaded = true
				if w, err = reviewGroupCommentWriter(ctx, q, author, cid, ref, r.Str("created_at")); err != nil {
					return nil, err
				}
			}
			out = append(out, ReplyCard{
				ID: cid, UID: ref, Title: r.Str("title"), Type: "review_group",
				Author: author, To: name, Body: r.Str("body"),
				Since: markTime(r.Get("created_at")), Mention: true, Writer: w,
			})
		}
	}
	return out, nil
}

// reviewGroupCommentWriter resolves the agent Writer of an agent-authored
// review group comment from the activity log.
func reviewGroupCommentWriter(ctx context.Context, q sqlitedb.Querier, actor string, commentID int64, ref, at string) (Writer, error) {
	if !isAgent(actor) {
		return Writer{}, nil
	}
	rows, err := sqlitedb.Query(ctx, q, `SELECT detail_json FROM activity
        WHERE unit_id IS NULL AND actor=? AND action='review.group.comment'
        ORDER BY abs(julianday(at)-julianday(?)), id DESC LIMIT 20`, actor, at)
	if err != nil {
		return Writer{}, err
	}
	for _, r := range rows {
		d := parseDetail(r.Get("detail_json"))
		if id, ok := d.Value("comment_id").(int64); ok && id == commentID {
			return WriterOf(d), nil
		}
		if pyjson.Str(d.Value("review")) == ref {
			if w := WriterOf(d); w.Known() {
				return w, nil
			}
		}
	}
	return Writer{}, nil
}
