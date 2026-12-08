// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (T-0044 follow-up): agent conversations.  The messages a person
// sent to one target ("mine", "token:<id>", "label:<label>",
// "actor:agent:..." or "host:<device id>") form one conversation: the
// person's messages, the agents' replies (the message threads) and the
// comments those agents left on the units the messages reference, in time
// order.  The Sessions sidebar shows it like a session
// (docs/development/agent-messaging.md, "Conversations").
//
// State kept for it: agent_messages.seen_at (the agent fetched updates or
// messages again after a message reached it) and agent_message_reads (when
// the person last looked at a conversation, for the unread count).

import (
	"context"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// Conversation limits.
const (
	MaxConversations      = 100
	ConversationPage      = 30
	MaxConversationPage   = 100
	maxConversationNotes  = 200
	agentMessageReadsDDL  = `CREATE TABLE IF NOT EXISTS agent_message_reads(owner TEXT NOT NULL, target TEXT NOT NULL, read_at TEXT NOT NULL, PRIMARY KEY(owner, target))`
	conversationExcerptAt = 160
)

func hasTable(ctx context.Context, q sqlitedb.Querier, name string) (bool, error) {
	_, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", name)
	return ok, err
}

func messageColumns(ctx context.Context, q sqlitedb.Querier) (map[string]bool, error) {
	rows, err := sqlitedb.Query(ctx, q, "PRAGMA table_info(agent_messages)")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[r.Str("name")] = true
	}
	return out, nil
}

func excerptText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func threadEntries(raw string) []*pyjson.Object {
	v, err := pyjson.Loads(jsonListText(raw))
	if err != nil {
		return nil
	}
	list, _ := v.([]any)
	out := make([]*pyjson.Object, 0, len(list))
	for _, x := range list {
		if o, ok := x.(*pyjson.Object); ok {
			out = append(out, o)
		}
	}
	return out
}

func readMarker(ctx context.Context, q sqlitedb.Querier, owner, target string) (string, error) {
	if ok, err := hasTable(ctx, q, "agent_message_reads"); err != nil || !ok {
		return "", err
	}
	r, _, err := sqlitedb.QueryOne(ctx, q, "SELECT read_at FROM agent_message_reads WHERE owner=? AND target=?", owner, target)
	return r.Str("read_at"), err
}

// Conversations lists owner's conversations (messages sent by sender), the
// latest first: target, count, the last entry (message or reply), the
// agents that took part and the replies the person has not looked at.
func (s *Store) Conversations(ctx context.Context, owner, sender string) ([]any, error) {
	out := []any{}
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		if ok, err := hasMessagesTable(ctx, q); err != nil || !ok {
			return err
		}
		groups, err := sqlitedb.Query(ctx, q, `SELECT target, COUNT(*) n, MAX(id) last_id,
              MAX(MAX(created_at), COALESCE(MAX(answered_at), '')) last_at
            FROM agent_messages WHERE owner=? AND sender=? GROUP BY target ORDER BY last_at DESC, last_id DESC LIMIT ?`,
			owner, sender, MaxConversations)
		if err != nil {
			return err
		}
		for _, g := range groups {
			target := g.Str("target")
			read, err := readMarker(ctx, q, owner, target)
			if err != nil {
				return err
			}
			rows, err := sqlitedb.Query(ctx, q, `SELECT id, body, status, created_at, delivered_to, answered_at, thread_json
                FROM agent_messages WHERE owner=? AND sender=? AND target=? ORDER BY id DESC LIMIT 200`,
				owner, sender, target)
			if err != nil {
				return err
			}
			var last *pyjson.Object
			lastAt := ""
			unread := int64(0)
			agents := map[string]bool{}
			for _, r := range rows {
				if r.Int("id") == g.Int("last_id") && r.Str("created_at") > lastAt {
					lastAt = r.Str("created_at")
					last = pyjson.NewObject("from", "person", "body", excerptText(r.Str("body"), conversationExcerptAt),
						"at", lastAt, "status", r.Get("status"), "message_id", r.Int("id"))
				}
				if d := r.Str("delivered_to"); d != "" {
					agents[d] = true
				}
				for _, e := range threadEntries(r.Str("thread_json")) {
					at, by := pyjson.Str(e.Value("at")), pyjson.Str(e.Value("by"))
					if by != "" {
						agents[by] = true
					}
					if at > read {
						unread++
					}
					if at >= lastAt {
						lastAt = at
						last = pyjson.NewObject("from", "agent", "by", by, "body", excerptText(pyjson.Str(e.Value("body")), conversationExcerptAt),
							"at", at, "message_id", r.Int("id"))
						copyWriter(last, e)
					}
				}
			}
			names := make([]string, 0, len(agents))
			for a := range agents {
				names = append(names, a)
			}
			sort.Strings(names)
			out = append(out, pyjson.NewObject("target", target, "count", g.Int("n"), "last_at", lastAt,
				"last", last, "agents", sqlitedb.Args(names), "unread", unread, "read_at", nilIfEmpty(read)))
		}
		return nil
	})
	return out, err
}

// ThreadQuery selects one page of a conversation.
type ThreadQuery struct {
	Owner, Sender, Target string
	Before                int64 // messages with a smaller id ("" page: the latest)
	Limit                 int
	Actor                 string // the conversation's agent actor (target "actor:..."), if any
}

// Thread returns a page of a conversation, oldest first: items (kind
// "message", "reply" or "comment"), more (older messages exist), before
// (the cursor for the older page), agents and version (changes whenever
// anything on the page changes: a poll sends it back as known).
func (s *Store) Thread(ctx context.Context, tq ThreadQuery) (*pyjson.Object, error) {
	limit := tq.Limit
	if limit <= 0 {
		limit = ConversationPage
	}
	limit = min(limit, MaxConversationPage)
	out := pyjson.NewObject("items", []any{}, "more", false, "before", nil, "agents", []any{}, "version", "0")
	err := s.read(ctx, func(q sqlitedb.Querier) error {
		if ok, err := hasMessagesTable(ctx, q); err != nil || !ok {
			return err
		}
		where := "owner=? AND sender=? AND target=?"
		args := []any{tq.Owner, tq.Sender, tq.Target}
		if tq.Before > 0 {
			where += " AND id<?"
			args = append(args, tq.Before)
		}
		rows, err := sqlitedb.Query(ctx, q, "SELECT * FROM agent_messages WHERE "+where+" ORDER BY id DESC LIMIT ?",
			append(args, limit+1)...)
		if err != nil {
			return err
		}
		more := len(rows) > limit
		if more {
			rows = rows[:limit]
		}
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
		type entry struct {
			at    string
			order int
			obj   *pyjson.Object
		}
		var entries []entry
		agents := map[string]bool{}
		if strings.HasPrefix(tq.Actor, "agent:") {
			agents[tq.Actor] = true
		}
		sig := fnv.New64a()
		for n, r := range rows {
			msg, err := messageObject(ctx, q, r)
			if err != nil {
				return err
			}
			msg.Set("kind", "message").Set("key", fmt.Sprintf("m%d", r.Int("id"))).Set("at", r.Get("created_at"))
			entries = append(entries, entry{r.Str("created_at"), n * 1000, msg})
			fmt.Fprintf(sig, "m%d:%s:%s:%s:%s;", r.Int("id"), r.Str("status"), r.Str("seen_at"), r.Str("read_at"), r.Str("answered_at"))
			if d := r.Str("delivered_to"); strings.HasPrefix(d, "agent:") {
				agents[d] = true
			}
			for k, e := range threadEntries(r.Str("thread_json")) {
				by := pyjson.Str(e.Value("by"))
				if strings.HasPrefix(by, "agent:") {
					agents[by] = true
				}
				reply := pyjson.NewObject("kind", "reply", "key", fmt.Sprintf("r%d.%d", r.Int("id"), k), "message_id", r.Int("id"),
					"by", by, "body", e.Value("body"), "at", e.Value("at"))
				copyWriter(reply, e)
				entries = append(entries, entry{pyjson.Str(e.Value("at")), n*1000 + k + 1, reply})
				fmt.Fprintf(sig, "r%d.%d;", r.Int("id"), k)
			}
		}
		actors := make([]string, 0, len(agents))
		for a := range agents {
			actors = append(actors, a)
		}
		sort.Strings(actors)
		// Units the conversation references up to the page end, each from
		// its first mention (a unit named on an older page still gets the
		// agent's comments), and the page bounds.
		refRows, err := sqlitedb.Query(ctx, q, "SELECT * FROM agent_messages WHERE owner=? AND sender=? AND target=? ORDER BY id",
			tq.Owner, tq.Sender, tq.Target)
		if err != nil {
			return err
		}
		firstRef := map[int64]noteFloor{}
		var start, end *noteFloor
		for _, r := range refRows {
			f := floorOf(r)
			if len(rows) > 0 && r.Int("id") == rows[0].Int("id") {
				start = &f
			}
			if tq.Before > 0 && r.Int("id") >= tq.Before {
				end = &f
				break
			}
			raw, _ := pyjson.Loads(jsonListText(r.Str("refs_json")))
			list, _ := raw.([]any)
			var refIDs []int64
			if id := r.Int("unit_id"); id != 0 {
				refIDs = append(refIDs, id)
			}
			for _, u := range list {
				if uid := pyjson.Str(u); uid != "" {
					ur, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT id FROM units WHERE uid=?", uid)
					if err != nil {
						return err
					}
					if ok {
						refIDs = append(refIDs, ur.Int("id"))
					}
				}
			}
			for _, id := range refIDs {
				if _, ok := firstRef[id]; !ok {
					firstRef[id] = f
				}
			}
		}
		if len(firstRef) > 0 && len(actors) > 0 && start != nil {
			unitIDs := make([]int64, 0, len(firstRef))
			for id := range firstRef {
				unitIDs = append(unitIDs, id)
			}
			inPage := func(id int64, at string, unit int64, link bool) bool {
				return start.after(id, at, link) && firstRef[unit].after(id, at, link) && (end == nil || !end.after(id, at, link))
			}
			cq := "SELECT c.id, c.unit_id, c.author, c.kind, c.body, c.created_at, u.uid, u.title, u.type FROM unit_comments c " +
				"JOIN units u ON u.id=c.unit_id WHERE c.unit_id IN (" + sqlitedb.Marks(len(unitIDs)) + ") AND c.author IN (" +
				sqlitedb.Marks(len(actors)) + ") AND c.created_at>=? ORDER BY c.id DESC LIMIT ?"
			comments, err := sqlitedb.Query(ctx, q, cq, append(append(sqlitedb.Args(unitIDs), sqlitedb.Args(actors)...),
				start.at, maxConversationNotes)...)
			if err != nil {
				return err
			}
			for _, c := range comments {
				if !inPage(c.Int("id"), c.Str("created_at"), c.Int("unit_id"), false) {
					continue // before the conversation named the unit, or on another page
				}
				note := pyjson.NewObject(
					"kind", "comment", "key", fmt.Sprintf("c%d", c.Int("id")), "comment_id", c.Int("id"),
					"by", c.Get("author"), "comment_kind", c.Get("kind"), "body", c.Get("body"), "at", c.Get("created_at"),
					"unit", pyjson.NewObject("uid", c.Get("uid"), "title", c.Get("title"), "type", c.Get("type")))
				w, err := writerNear(ctx, q, c.Str("author"), c.Int("unit_id"), c.Str("created_at"))
				if err != nil {
					return err
				}
				SetWriter(note, w)
				entries = append(entries, entry{c.Str("created_at"), 1<<30 + int(c.Int("id")), note})
				fmt.Fprintf(sig, "c%d;", c.Int("id"))
			}
			// The agent's questions (POST /api/agent/v1/ask: open decisions
			// linked part_of a referenced unit).
			aq := "SELECT l.id link_id, l.created_at, l.target_id, l.created_by, u.id, u.uid, u.title, u.status, u.type, t.uid task_uid FROM unit_links l " +
				"JOIN units u ON u.id=l.source_id JOIN units t ON t.id=l.target_id WHERE l.relation='part_of' AND u.type='decision' " +
				"AND l.target_id IN (" + sqlitedb.Marks(len(unitIDs)) + ") AND l.created_by IN (" + sqlitedb.Marks(len(actors)) +
				") AND l.created_at>=? ORDER BY l.id DESC LIMIT ?"
			asks, err := sqlitedb.Query(ctx, q, aq, append(append(sqlitedb.Args(unitIDs), sqlitedb.Args(actors)...),
				start.at, maxConversationNotes)...)
			if err != nil {
				return err
			}
			for _, a := range asks {
				if !inPage(a.Int("link_id"), a.Str("created_at"), a.Int("target_id"), true) {
					continue
				}
				ask := pyjson.NewObject(
					"kind", "ask", "key", fmt.Sprintf("a%d", a.Int("id")), "by", a.Get("created_by"), "at", a.Get("created_at"),
					"task", a.Get("task_uid"),
					"unit", pyjson.NewObject("uid", a.Get("uid"), "title", a.Get("title"), "type", a.Get("type"), "status", a.Get("status")))
				w, err := writerNear(ctx, q, a.Str("created_by"), a.Int("id"), a.Str("created_at"))
				if err != nil {
					return err
				}
				SetWriter(ask, w)
				entries = append(entries, entry{a.Str("created_at"), 1<<40 + int(a.Int("link_id")), ask})
				fmt.Fprintf(sig, "a%d:%s;", a.Int("id"), a.Str("status"))
			}
		}
		sort.SliceStable(entries, func(i, j int) bool {
			if entries[i].at != entries[j].at {
				return entries[i].at < entries[j].at
			}
			return entries[i].order < entries[j].order
		})
		items := make([]any, len(entries))
		for i, e := range entries {
			items[i] = e.obj
		}
		var before any
		if more && len(rows) > 0 {
			before = rows[0].Int("id")
		}
		out.Set("items", items).Set("more", more).Set("before", before).Set("agents", sqlitedb.Args(actors)).
			Set("version", fmt.Sprintf("%x", sig.Sum64()))
		return nil
	})
	return out, err
}

// MarkConversationRead records that the person looked at the conversation
// now (only when something arrived since the last mark: no write per poll).
func (s *Store) MarkConversationRead(ctx context.Context, owner, target string) error {
	need := false
	if err := s.read(ctx, func(q sqlitedb.Querier) error {
		if ok, err := hasMessagesTable(ctx, q); err != nil || !ok {
			return err
		}
		read, err := readMarker(ctx, q, owner, target)
		if err != nil {
			return err
		}
		_, need, err = sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM agent_messages WHERE owner=? AND target=? AND answered_at>? LIMIT 1",
			owner, target, read)
		return err
	}); err != nil || !need {
		return err
	}
	return s.write(ctx, func(w *wtx) error {
		w.noTouch = true
		if _, err := w.q.ExecContext(ctx, agentMessageReadsDDL); err != nil {
			return err
		}
		_, err := w.q.ExecContext(ctx, `INSERT INTO agent_message_reads(owner, target, read_at) VALUES(?,?,?)
              ON CONFLICT(owner, target) DO UPDATE SET read_at=excluded.read_at`, owner, target, clock.UTCNow())
		return err
	})
}

// MarkMessagesSeen: the agent `actor` is back for more (a new updates or
// messages request), so it has the messages delivered to it before.  It
// writes only when such a message is not marked yet.
func (s *Store) MarkMessagesSeen(ctx context.Context, actor string) error {
	if actor == "" {
		return nil
	}
	var ids []int64
	if err := s.read(ctx, func(q sqlitedb.Querier) error {
		if ok, err := hasMessagesTable(ctx, q); err != nil || !ok {
			return err
		}
		cols, err := messageColumns(ctx, q)
		if err != nil {
			return err
		}
		query := "SELECT id FROM agent_messages WHERE delivered_to=? AND status='delivered'"
		if cols["seen_at"] {
			query += " AND seen_at IS NULL"
		}
		rows, err := sqlitedb.Query(ctx, q, query+" LIMIT 200", actor)
		for _, r := range rows {
			ids = append(ids, r.Int("id"))
		}
		return err
	}); err != nil || len(ids) == 0 {
		return err
	}
	return s.write(ctx, func(w *wtx) error {
		w.noTouch = true
		if err := ensureMessagesTable(ctx, w.q); err != nil {
			return err
		}
		_, err := w.q.ExecContext(ctx, "UPDATE agent_messages SET seen_at=? WHERE seen_at IS NULL AND id IN ("+
			sqlitedb.Marks(len(ids))+")", append([]any{clock.UTCNow()}, sqlitedb.Args(ids)...)...)
		return err
	})
}

// noteFloor is where a message stands among comments and links: the largest
// unit_comments and unit_links ids when it was sent (time for messages
// stored before the columns existed).
type noteFloor struct {
	at         string
	comment    int64
	link       int64
	hasNumbers bool
}

func floorOf(r sqlitedb.Row) noteFloor {
	c, okC := r.Get("comment_floor").(int64)
	l, okL := r.Get("link_floor").(int64)
	return noteFloor{at: r.Str("created_at"), comment: c, link: l, hasNumbers: okC && okL}
}

// after reports whether a comment (link: a link) came after the message.
func (f noteFloor) after(id int64, at string, link bool) bool {
	if !f.hasNumbers {
		return at >= f.at
	}
	if link {
		return id > f.link
	}
	return id > f.comment
}
