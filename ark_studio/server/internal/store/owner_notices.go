// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Go only (T-0376 / D-0181 Option A): cross-owner human action notifications
// when an authorized collaborator accepts, sends back, or decides a unit
// assigned to someone else.
//
// Notices flow through the existing reply channel (ReplyCards, GET
// /api/needs/replies, GET /api/me/board, GET /api/notifications) with seen
// key "op:<id>" (OwnerNoticePrefix) and Action set to "accepted", "sent_back",
// or "decided".
//
// Sources:
//   1. unit_comments rows with kind IN ('accepted', 'sent_back', 'decided')
//      authored by a human other than the unit's effective assignee, not
//      resolved by the assignee and not already answered by the assignee on
//      the thread.  Deduplicated against any reply ("c:<id>") or @mention
//      ("m:<id>") already emitted for the same (comment_id, recipient).
//   2. owner_action_notices (created lazily on first cross-owner status-only
//      accept/approve/send_back/decide with no backing unit_comments row,
//      like unit_assignments in assignments.go).  Its ReplyCard.ID is offset
//      by ownerNoticeActionIDOffset so "op:<id>" never collides with
//      unit_comments.id, and NoComment is true.
//
// What the person's own Assistant accepted or decided for them (actor
// "assistant:<user>", auto_approve_exec.go) reaches that person the same way,
// whoever the unit is assigned to (T-0717): the item leaves Needs you when it
// is decided, so the notice is where they see it.  It goes away once the unit
// waits for them again (undone or resubmitted).

import (
	"context"
	"strings"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

// ownerNoticeActionIDOffset separates synthetic status-only owner_action_notices
// row IDs from unit_comments.id in the shared "op:<id>" key space.
const ownerNoticeActionIDOffset int64 = 1_000_000_000

// ownerActionCommentDedupWindow: a status-only transition within this window of
// an identical (unit_id, actor, action) unit_comments row is treated as the
// same user action (the UI posts the comment and patches status back-to-back).
const ownerActionCommentDedupWindow = 60 * time.Second

const ownerActionSchema = `CREATE TABLE IF NOT EXISTS owner_action_notices(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  unit_id INTEGER NOT NULL REFERENCES units(id) ON DELETE CASCADE,
  assignee TEXT NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS owner_action_notices_at ON owner_action_notices(created_at);`

// assistantNoticesSince: older Assistant actions are not announced, so the
// first start with this version does not fill Needs you with past ones.
const assistantNoticesSince = "2026-12-17T00:00:00+00:00"

// AssistantOwner is the user whose personal Assistant wrote as actor
// ("assistant:<user>"), or "" for anyone else ("assistant:schedule:<id>" is
// the project's Assistant).
func AssistantOwner(actor string) string {
	user, ok := strings.CutPrefix(strings.TrimSpace(actor), "assistant:")
	if !ok || strings.Contains(user, ":") {
		return ""
	}
	return strings.TrimSpace(user)
}

// assistantNoticeOpen: the notice is recent enough and its unit does not wait
// for the person again.
func assistantNoticeOpen(r sqlitedb.Row) bool {
	status := r.Str("status")
	return !parseNeedsTime(r.Get("created_at")).Before(parseNeedsTime(assistantNoticesSince)) &&
		status != "review" && !(r.Str("type") == "decision" && status == "open")
}

// setAssistantReviewKinds fills ReviewKind of the Assistant's "accepted"
// notices from the latest accepted review round of their units.
func setAssistantReviewKinds(ctx context.Context, q sqlitedb.Querier, cards []ReplyCard) error {
	has, err := hasReviewTables(ctx, q)
	if err != nil {
		return err
	}
	for i := range cards {
		if cards[i].Action != "accepted" || AssistantOwner(cards[i].Author) == "" {
			continue
		}
		cards[i].ReviewKind = ReviewKindAcceptance
		if !has {
			continue
		}
		r, ok, err := sqlitedb.QueryOne(ctx, q, `SELECT r.kind FROM review_rounds r JOIN units u ON u.id=r.unit_id
            WHERE u.uid=? AND r.outcome='accepted' ORDER BY r.round DESC LIMIT 1`, cards[i].UID)
		if err != nil {
			return err
		}
		if ok {
			cards[i].ReviewKind = normalizeReviewKind(r.Str("kind"))
		}
	}
	return nil
}

func hasOwnerActionTable(ctx context.Context, q sqlitedb.Querier) (bool, error) {
	_, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='owner_action_notices'")
	return ok, err
}

// normalizeHumanActor strips a leading "human:" prefix and returns the human
// username, or "" for agents, system/migration actors, plugins, and generic
// non-user placeholders ("ui", "api", "user").
func normalizeHumanActor(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "agent:") || strings.HasPrefix(lower, "system") {
		return ""
	}
	if strings.HasPrefix(lower, "human:") {
		s = strings.TrimSpace(s[len("human:"):])
		lower = strings.ToLower(s)
	}
	if s == "" || strings.HasPrefix(lower, "plugin:") {
		return ""
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
		lower = strings.ToLower(s)
	}
	switch lower {
	case "", "ui", "api", "user", "system", "migration", "seed", "demo", "import", "assistant", "human", "agent":
		return ""
	}
	return s
}

// humanActionUser resolves the human account behind a write from its actor
// string and the authenticated request creator (Who.whoAssigns).  Returns ""
// for agent or system writes.
func humanActionUser(actor, creator string) string {
	a := strings.TrimSpace(actor)
	lower := strings.ToLower(a)
	if strings.HasPrefix(lower, "agent:") || strings.HasPrefix(lower, "system") {
		return ""
	}
	if u := normalizeHumanActor(creator); u != "" {
		return u
	}
	return normalizeHumanActor(a)
}

// effectiveAssigneeOfUnit returns a single unit's own assignee or nearest
// assigned part_of ancestor (same BFS order as Store.assigneeIndex).
func effectiveAssigneeOfUnit(ctx context.Context, q sqlitedb.Querier, unitID int64) (string, error) {
	row, ok, err := sqlitedb.QueryOne(ctx, q, "SELECT assignee, archived FROM units WHERE id=?", unitID)
	if err != nil || !ok || row.Int("archived") != 0 {
		return "", err
	}
	if own := strings.TrimSpace(strOrEmpty(row.Get("assignee"))); own != "" {
		return own, nil
	}
	visited := map[int64]bool{unitID: true}
	frontier := []int64{unitID}
	for len(frontier) > 0 {
		args := sqlitedb.Args(frontier)
		links, err := sqlitedb.Query(ctx, q, `SELECT l.source_id, l.target_id, COALESCE(u.assignee, '') AS assignee, u.archived
            FROM unit_links l JOIN units u ON u.id=l.target_id
            WHERE l.relation='part_of' AND l.source_id IN (`+sqlitedb.Marks(len(args))+`)
            ORDER BY l.id`, args...)
		if err != nil {
			return "", err
		}
		var next []int64
		for _, l := range links {
			tid := l.Int("target_id")
			if visited[tid] {
				continue
			}
			visited[tid] = true
			if a := strings.TrimSpace(l.Str("assignee")); a != "" {
				return a, nil
			}
			next = append(next, tid)
		}
		frontier = next
	}
	return "", nil
}

// effectiveAssignees computes unit_id -> effective assignee across the database
// on any read connection (mirrors Store.assigneeIndex in hydrate.go).
func effectiveAssignees(ctx context.Context, q sqlitedb.Querier) (map[int64]string, error) {
	byID, _, err := effectiveAssigneesWithUIDs(ctx, q)
	return byID, err
}

// UnitEffectiveAssignees returns uid -> effective assignee (own or inherited
// via part_of) for every non-archived unit on any read connection.
func UnitEffectiveAssignees(ctx context.Context, q sqlitedb.Querier) (map[string]string, error) {
	byID, uidByID, err := effectiveAssigneesWithUIDs(ctx, q)
	if err != nil || len(byID) == 0 {
		return map[string]string{}, err
	}
	out := make(map[string]string, len(byID))
	for id, assignee := range byID {
		if uid := uidByID[id]; uid != "" && assignee != "" {
			out[uid] = assignee
		}
	}
	return out, nil
}

func effectiveAssigneesWithUIDs(ctx context.Context, q sqlitedb.Querier) (map[int64]string, map[int64]string, error) {
	units, err := sqlitedb.Query(ctx, q, "SELECT id, uid, assignee, archived FROM units")
	if err != nil {
		return nil, nil, err
	}
	out := make(map[int64]string, len(units))
	uidByID := make(map[int64]string, len(units))
	own := map[int64]string{}
	var ownOrder []int64
	for _, r := range units {
		id := r.Int("id")
		if r.Int("archived") == 0 {
			if uid := strings.TrimSpace(strOrEmpty(r.Get("uid"))); uid != "" {
				uidByID[id] = uid
			}
		}
		if a := strings.TrimSpace(strOrEmpty(r.Get("assignee"))); a != "" {
			own[id] = a
			ownOrder = append(ownOrder, id)
		}
	}
	if len(own) == 0 {
		return out, uidByID, nil
	}
	links, err := sqlitedb.Query(ctx, q, "SELECT source_id, target_id FROM unit_links WHERE relation='part_of' ORDER BY id")
	if err != nil {
		return nil, nil, err
	}
	par := map[int64][]int64{}
	children := map[int64][]int64{}
	for _, l := range links {
		par[l.Int("source_id")] = append(par[l.Int("source_id")], l.Int("target_id"))
		children[l.Int("target_id")] = append(children[l.Int("target_id")], l.Int("source_id"))
	}
	distance := map[int64]int{}
	queue := append([]int64(nil), ownOrder...)
	for _, id := range ownOrder {
		distance[id] = 0
	}
	var ordered []int64
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		ordered = append(ordered, id)
		for _, child := range children[id] {
			if _, seen := distance[child]; !seen {
				distance[child] = distance[id] + 1
				queue = append(queue, child)
			}
		}
	}
	for _, id := range ordered {
		if name, ok := own[id]; ok {
			out[id] = name
			continue
		}
		for _, p := range par[id] {
			if d, ok := distance[p]; ok && d == distance[id]-1 {
				out[id] = out[p]
				break
			}
		}
	}
	return out, uidByID, nil
}

// recordOwnerAction records a status-only cross-owner human action (accepted /
// sent_back / decided) when no matching unit_comments row was just created by
// the same person.  Self-actions, unassigned units, and agent writes are no-ops
// and never create the table.
func recordOwnerAction(w *wtx, unitID int64, action, body, actor string, who Who) error {
	if w.skipOwnerAction {
		return nil
	}
	switch action {
	case "accepted", "sent_back", "decided":
	default:
		return nil
	}
	if user := AssistantOwner(actor); user != "" {
		if err := insertOwnerAction(w, unitID, user, strings.TrimSpace(actor), action, body); err != nil {
			return err
		}
	}
	by := humanActionUser(actor, who.whoAssigns())
	if by == "" {
		return nil
	}
	assignee, err := effectiveAssigneeOfUnit(w.ctx, w.q, unitID)
	if err != nil || assignee == "" || sameUsername(by, assignee) {
		return err
	}
	return insertOwnerAction(w, unitID, assignee, by, action, body)
}

// insertOwnerAction adds one status-only notice for assignee, unless the same
// actor just left a comment with the same action.
func insertOwnerAction(w *wtx, unitID int64, assignee, by, action, body string) error {
	now := clock.Now().UTC()
	recentCutoff := clock.Format(now.Add(-ownerActionCommentDedupWindow))
	if _, hasComment, err := sqlitedb.QueryOne(w.ctx, w.q, `SELECT 1 FROM unit_comments
        WHERE unit_id=? AND kind=? AND author=? COLLATE NOCASE AND created_at>=? LIMIT 1`,
		unitID, action, by, recentCutoff); err != nil {
		return err
	} else if hasComment {
		return nil
	}
	if _, err := w.q.ExecContext(w.ctx, ownerActionSchema); err != nil {
		return err
	}
	_, err := w.q.ExecContext(w.ctx, `INSERT INTO owner_action_notices(unit_id,assignee,actor,action,body,created_at)
        VALUES(?,?,?,?,?,?)`, unitID, assignee, by, action, strings.TrimSpace(body), clock.UTCNow())
	return err
}

type ownerActionKey struct {
	unitID int64
	actor  string
	action string
}

func withinActionDedupWindow(ts string, times []time.Time) bool {
	if len(times) == 0 {
		return false
	}
	t := parseNeedsTime(ts)
	if t.IsZero() {
		return false
	}
	for _, other := range times {
		if other.IsZero() {
			continue
		}
		d := t.Sub(other)
		if d < 0 {
			d = -d
		}
		if d <= ownerActionCommentDedupWindow {
			return true
		}
	}
	return false
}

// ownerNoticeCards lists recent cross-owner human action notices (accepted,
// sent_back, decided) newer than cutoff, deduplicating against reply/mention
// cards already emitted for the same comment and recipient.
func ownerNoticeCards(ctx context.Context, q sqlitedb.Querier, cutoff string, existing []ReplyCard) ([]ReplyCard, error) {
	commentRows, err := sqlitedb.Query(ctx, q, `SELECT c.id, c.unit_id, c.author, c.kind, c.body, c.created_at,
            COALESCE(c.resolved_at, '') AS resolved_at, COALESCE(c.resolved_by, '') AS resolved_by,
            u.uid, u.title, u.type, u.status
        FROM unit_comments c
        JOIN units u ON u.id=c.unit_id
        WHERE u.archived=0
          AND c.kind IN ('accepted', 'sent_back', 'decided')
          AND c.created_at>=?
        ORDER BY c.created_at DESC, c.id DESC LIMIT 500`, cutoff)
	if err != nil {
		return nil, err
	}
	var actionRows []sqlitedb.Row
	if has, err := hasOwnerActionTable(ctx, q); err != nil {
		return nil, err
	} else if has {
		actionRows, err = sqlitedb.Query(ctx, q, `SELECT n.id, n.unit_id, n.assignee, n.actor, n.action, n.body, n.created_at,
                u.uid, u.title, u.type, u.status
            FROM owner_action_notices n
            JOIN units u ON u.id=n.unit_id
            WHERE u.archived=0 AND n.created_at>=?
            ORDER BY n.created_at DESC, n.id DESC LIMIT 500`, cutoff)
		if err != nil {
			return nil, err
		}
	}
	if len(commentRows) == 0 && len(actionRows) == 0 {
		return nil, nil
	}

	// Track existing comment-backed reply/mention cards by (commentID, lower(To))
	// so we never emit a duplicate op:<id> for someone already notified via c:<id> or m:<id>.
	existingByComment := map[int64]map[string]bool{}
	for _, e := range existing {
		if e.Agent || e.Type == "review_group" || e.ID <= 0 || e.To == "" {
			continue
		}
		if existingByComment[e.ID] == nil {
			existingByComment[e.ID] = map[string]bool{}
		}
		existingByComment[e.ID][strings.ToLower(strings.TrimSpace(e.To))] = true
	}

	var assignees map[int64]string
	needAssignees := len(commentRows) > 0
	if !needAssignees {
		for _, r := range actionRows {
			if strings.TrimSpace(r.Str("assignee")) == "" {
				needAssignees = true
				break
			}
		}
	}
	if needAssignees {
		if assignees, err = effectiveAssignees(ctx, q); err != nil {
			return nil, err
		}
	}

	// Drop comment-backed notices once the assignee replied directly on that comment.
	answered := map[int64]map[string]bool{}
	if len(commentRows) > 0 {
		ids := make([]any, 0, len(commentRows))
		for _, r := range commentRows {
			ids = append(ids, r.Int("id"))
		}
		later, err := sqlitedb.Query(ctx, q, `SELECT reply_to, author FROM unit_comments
            WHERE reply_to IN (`+sqlitedb.Marks(len(ids))+`)`, ids...)
		if err != nil {
			return nil, err
		}
		for _, r := range later {
			rid := r.Int("reply_to")
			if answered[rid] == nil {
				answered[rid] = map[string]bool{}
			}
			answered[rid][strings.ToLower(strings.TrimSpace(r.Str("author")))] = true
		}
	}

	commentActions := map[ownerActionKey][]time.Time{}
	var out []ReplyCard
	assistantComments := map[ownerActionKey][]time.Time{}
	for _, r := range commentRows {
		if user := AssistantOwner(r.Str("author")); user != "" {
			k := ownerActionKey{unitID: r.Int("unit_id"), actor: strings.ToLower(user), action: r.Str("kind")}
			assistantComments[k] = append(assistantComments[k], parseNeedsTime(r.Get("created_at")))
			cid, lower := r.Int("id"), strings.ToLower(user)
			handled := r.Str("resolved_at") != "" && (r.Str("resolved_by") == "" || sameUsername(normalizeHumanActor(r.Str("resolved_by")), user))
			if assistantNoticeOpen(r) && !handled && !answered[cid][lower] && !existingByComment[cid][lower] {
				out = append(out, ReplyCard{ID: cid, UID: r.Str("uid"), Title: r.Str("title"), Type: r.Str("type"), Author: r.Str("author"),
					To: user, Body: r.Str("body"), Since: markTime(r.Get("created_at")), Action: r.Str("kind")})
			}
		}
		actor := normalizeHumanActor(r.Str("author"))
		if actor == "" {
			continue
		}
		unitID := r.Int("unit_id")
		assignee := assignees[unitID]
		if assignee == "" || sameUsername(actor, assignee) {
			continue
		}
		action := r.Str("kind")
		if t := parseNeedsTime(r.Get("created_at")); !t.IsZero() {
			k := ownerActionKey{unitID: unitID, actor: strings.ToLower(actor), action: action}
			commentActions[k] = append(commentActions[k], t)
		}
		if r.Str("resolved_at") != "" {
			rawResolvedBy := strings.TrimSpace(r.Str("resolved_by"))
			if rawResolvedBy == "" || sameUsername(normalizeHumanActor(rawResolvedBy), assignee) {
				continue
			}
		}
		cid := r.Int("id")
		toLower := strings.ToLower(strings.TrimSpace(assignee))
		if answered[cid][toLower] || existingByComment[cid][toLower] {
			continue
		}
		out = append(out, ReplyCard{
			ID:     cid,
			UID:    r.Str("uid"),
			Title:  r.Str("title"),
			Type:   r.Str("type"),
			Author: actor,
			To:     assignee,
			Body:   r.Str("body"),
			Since:  markTime(r.Get("created_at")),
			Action: action,
		})
	}

	for _, r := range actionRows {
		if user := AssistantOwner(r.Str("actor")); user != "" {
			k := ownerActionKey{unitID: r.Int("unit_id"), actor: strings.ToLower(user), action: r.Str("action")}
			if assistantNoticeOpen(r) && !withinActionDedupWindow(r.Str("created_at"), assistantComments[k]) {
				out = append(out, ReplyCard{ID: ownerNoticeActionIDOffset + r.Int("id"), UID: r.Str("uid"), Title: r.Str("title"), Type: r.Str("type"),
					Author: r.Str("actor"), To: user, Body: r.Str("body"), Since: markTime(r.Get("created_at")), Action: r.Str("action"), NoComment: true})
			}
			continue
		}
		actor := normalizeHumanActor(r.Str("actor"))
		if actor == "" {
			continue
		}
		unitID := r.Int("unit_id")
		assignee := strings.TrimSpace(r.Str("assignee"))
		if assignee == "" {
			assignee = assignees[unitID]
		}
		if assignee == "" || sameUsername(actor, assignee) {
			continue
		}
		action := r.Str("action")
		if action != "accepted" && action != "sent_back" && action != "decided" {
			continue
		}
		k := ownerActionKey{unitID: unitID, actor: strings.ToLower(actor), action: action}
		if withinActionDedupWindow(r.Str("created_at"), commentActions[k]) {
			continue
		}
		out = append(out, ReplyCard{
			ID:        ownerNoticeActionIDOffset + r.Int("id"),
			UID:       r.Str("uid"),
			Title:     r.Str("title"),
			Type:      r.Str("type"),
			Author:    actor,
			To:        assignee,
			Body:      r.Str("body"),
			Since:     markTime(r.Get("created_at")),
			Action:    action,
			NoComment: true,
		})
	}
	return out, setAssistantReviewKinds(ctx, q, out)
}
