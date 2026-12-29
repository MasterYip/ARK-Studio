// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Needs you cards for the project picker's "new for review" badges
// (internal/server/project_reviews.go).  The cards are the ones the Needs you
// list shows: every open review group, every automatic group of review units
// (needsgroups.go, one card however many members), every other unit in
// review and every open decision.
//
// A card holds the seen-mark keys of what it shows, each with the time it
// entered its current state:
//   rg:<RG-n>  review group  opened_at (a resubmission opens it again)
//   u:<uid>    unit          review: when its open round began (stateOf);
//                            decision: when it was created
// A card counts as new for a person while one of its items entered that
// state after the person last looked (NewCards).  An automatic group is new
// when any member is: a unit joining it is something new to look at.
//
// The function only reads the database (any read connection), so the server
// can run it on a short-lived read-only connection for a project that is not
// open.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/sqlitedb"
)

// NeedsMark is one seen-mark key of a card and when that item entered its
// current state (MarkLayout; "" when unknown).  By is who put it in that
// state (the review round's opener or the group's author; "" unknown) and
// Assignee the unit's own assignee, for the notification feed
// (server/notifications.go), which leaves out what the person did themselves
// and what is assigned to someone else.
type NeedsMark struct {
	Key, Since   string
	By, Assignee string
	Writer       Writer // the agent session behind By (agents only; agentwriter.go)
}

// NeedsCardMember summarizes one unit belonging to an auto_group card so
// cross-project boards and reading/waterfall feeds can display all grouped
// members (e.g. a task + its artifact) without hiding child deliverables.
type NeedsCardMember struct {
	UID        string
	Type       string
	Title      string
	Status     string
	ReviewKind string
	ReviewNote string
	Excerpt    string
	Assignee   string
	MediaCount int64
	Comments   int64
}

// NeedsCard is one Needs you card.  Kind is "review_group", "auto_group",
// "review" or "decision"; Ref the group (RG-n) or unit uid it opens (an
// automatic group's primary unit), RefType that unit's type and Title what
// the card is called.
type NeedsCard struct {
	Items              []NeedsMark
	Kind, Ref, RefType string
	ReviewKind         string
	Title              string
	// For the message board (server/myboard.go): the ref unit's lines of
	// work ("branch:" tags without the prefix), a plain excerpt of its body
	// and its own assignee; a decision also the start of its body (Body,
	// for the quick picks of its options).
	Lines      []string
	Excerpt    string
	Body       string
	Assignee   string
	MediaCount int64
	Comments   int64
	Members    []NeedsCardMember
	Media      []*pyjson.Object
	// RoadmapProposal is the meta.roadmap_proposal of a scheduled roadmap
	// suggestion review unit (T-0818), so Home/Needs cards can open Map > Roadmap.
	RoadmapProposal *pyjson.Object
}

// roadmapProposalMetaJSON reads meta_json of a unit row and returns its
// roadmap_proposal object (nil when absent).
func roadmapProposalMetaJSON(raw any) *pyjson.Object {
	text, ok := raw.(string)
	if !ok || text == "" {
		return nil
	}
	meta, ok := pyjson.LoadsObject(text)
	if !ok {
		return nil
	}
	p, _ := meta.Value("roadmap_proposal").(*pyjson.Object)
	return p
}

// attachRoadmapProposal adds meta.roadmap_proposal to a needs item when present.
func attachRoadmapProposal(item *pyjson.Object, rawMeta any) *pyjson.Object {
	if rp := roadmapProposalMetaJSON(rawMeta); rp != nil {
		item.Set("roadmap_proposal", rp)
	}
	return item
}

// NeedsCards lists the Needs you cards of the database, groups first.
func NeedsCards(ctx context.Context, q sqlitedb.Querier) ([]NeedsCard, error) {
	var cards []NeedsCard
	groupSummaries := map[string]string{}
	if has, err := hasReviewTables(ctx, q); err != nil {
		return nil, err
	} else if has {
		groups, err := sqlitedb.Query(ctx, q, "SELECT * FROM review_groups WHERE status='review' ORDER BY opened_at DESC, id DESC")
		if err != nil {
			return nil, err
		}
		for _, g := range groups {
			ref := groupRef(g.Int("id"))
			sum := strings.TrimSpace(g.Str("summary"))
			if sum == "" {
				sum = strings.TrimSpace(g.Str("note"))
			}
			groupSummaries[ref] = sum
			cards = append(cards, NeedsCard{Kind: "review_group", Ref: ref, ReviewKind: normalizeReviewKind(g.Str("kind")), Title: g.Str("title"),
				Items: []NeedsMark{{Key: "rg:" + ref, Since: markTime(g.Get("opened_at")), By: g.Str("created_by")}}})
		}
	}
	rows, err := sqlitedb.Query(ctx, q, "SELECT id, uid, type, status, title, body, assignee, created_at, updated_at, meta_json FROM units WHERE "+
		needsYouWhere+needsYouOrder)
	if err != nil {
		return cards, err
	}
	if len(rows) > 0 && len(cards) > 0 {
		inGroup, err := openReviewGroupPendingUnitIDs(ctx, q)
		if err != nil {
			return nil, err
		}
		if len(inGroup) > 0 {
			filtered := rows[:0]
			for _, r := range rows {
				if r.Str("status") == "review" && inGroup[r.Int("id")] {
					continue
				}
				filtered = append(filtered, r)
			}
			rows = filtered
		}
	}
	if len(rows) == 0 {
		if len(cards) == 0 {
			return cards, nil
		}
		return withCardDetails(ctx, q, cards, rows, groupSummaries, nil, nil)
	}
	var reviewIDs []int64
	var nonReviewIDs []int64
	for _, r := range rows {
		if r.Str("status") == "review" {
			reviewIDs = append(reviewIDs, r.Int("id"))
		} else {
			nonReviewIDs = append(nonReviewIDs, r.Int("id"))
		}
	}
	idArgs := sqlitedb.Args(reviewIDs)
	rounds, err := reviewRoundsFor(ctx, q, idArgs)
	if err != nil {
		return nil, err
	}
	legacy, err := legacySince(ctx, q, idArgs)
	if err != nil {
		return nil, err
	}
	// Open decisions (status != 'review') have no review round: look up who
	// created them (actor + agent Writer) so the board labels them
	// "Person/SessionName" just like review items.
	type creatorInfo struct {
		actor  string
		writer Writer
	}
	creators := map[int64]creatorInfo{}
	if len(nonReviewIDs) > 0 {
		actRows, err := groupRows(ctx, q, `SELECT unit_id, actor, detail_json, action
			FROM activity
			WHERE unit_id IN ({marks}) AND actor != ''
			ORDER BY CASE WHEN action='unit.create' THEN 0 ELSE 1 END, id ASC`, sqlitedb.Args(nonReviewIDs))
		if err != nil {
			return nil, err
		}
		for _, ar := range actRows {
			uid := ar.Int("unit_id")
			if _, exists := creators[uid]; exists {
				continue
			}
			creators[uid] = creatorInfo{
				actor:  ar.Str("actor"),
				writer: WriterOf(parseDetail(ar.Get("detail_json"))),
			}
		}
	}
	parents, links, err := needsRelations(ctx, q, rows)
	if err != nil {
		return nil, err
	}
	cands := make([]*needsCandidate, len(rows))
	marks := make([]NeedsMark, len(rows))
	kinds := make([]string, len(rows))
	reviewNotes := map[string]string{}
	reviewKinds := map[string]string{}
	for i, r := range rows {
		id := r.Int("id")
		uid := r.Str("uid")
		since := r.Get("created_at")
		by := ""
		var w Writer
		if r.Str("status") == "review" {
			st := stateOf(r, rounds[id], legacy[id])
			since = st.since
			by, _ = st.openedBy.(string)
			kinds[i] = normalizeReviewKind(st.kind)
			reviewNotes[uid] = strings.TrimSpace(st.note)
			reviewKinds[uid] = kinds[i]
		} else if c, ok := creators[id]; ok {
			by = c.actor
			w = c.writer
		}
		cands[i] = needsCandidateOf(r, since, deliveryOf(r.Str("title"), r.Str("body")), parents[id], links[id])
		assignee, _ := r.Get("assignee").(string)
		if !w.Known() && by != "" {
			if w, err = writerNear(ctx, q, by, id, pyjson.Str(since)); err != nil {
				return nil, err
			}
		}
		marks[i] = NeedsMark{Key: "u:" + uid, Since: markTime(since), By: by, Assignee: assignee, Writer: w}
	}
	grouped := needsAutoGroups(cands)
	at := map[any]int{} // card object -> index in cards
	for i := range rows {
		if card, ok := grouped[i]; ok && cands[i].kind == "review" {
			if j, seen := at[card]; seen {
				cards[j].Items = append(cards[j].Items, marks[i])
				continue
			}
			at[card] = len(cards)
			primary, _ := card.Value("primary").(string)
			title, _ := card.Value("title").(string)
			refType := rows[i].Str("type")
			refKind := kinds[i]
			for k := range rows {
				if rows[k].Str("uid") == primary {
					refType = rows[k].Str("type")
					refKind = kinds[k]
				}
			}
			cards = append(cards, NeedsCard{Kind: "auto_group", Ref: primary, RefType: refType, ReviewKind: refKind, Title: title,
				Items: []NeedsMark{marks[i]}})
			continue
		}
		kind := "review"
		if cands[i].kind == "decision" {
			kind = "decision"
		}
		cards = append(cards, NeedsCard{Kind: kind, Ref: rows[i].Str("uid"), RefType: rows[i].Str("type"), ReviewKind: kinds[i],
			Title: rows[i].Str("title"), Items: []NeedsMark{marks[i]}})
	}
	return withCardDetails(ctx, q, cards, rows, groupSummaries, reviewNotes, reviewKinds)
}

// reviewGroupAssignee infers a review group's assignee from its member units'
// assignees (in member order), falling back to stripping "agent:" / "human:"
// from createdBy when it names a real user (not "api", "ui", or "system").
func reviewGroupAssignee(memberAssignees []string, createdBy string) string {
	for _, a := range memberAssignees {
		if a = strings.TrimSpace(a); a != "" {
			return a
		}
	}
	by := strings.TrimSpace(createdBy)
	lower := strings.ToLower(by)
	for _, prefix := range []string{"agent:", "human:"} {
		if strings.HasPrefix(lower, prefix) {
			cand := strings.TrimSpace(by[len(prefix):])
			cl := strings.ToLower(cand)
			if cand != "" && cl != "api" && cl != "ui" && cl != "system" && !strings.HasPrefix(cl, "plugin:") {
				return cand
			}
			return ""
		}
	}
	return ""
}

// withCardDetails fills Lines, Excerpt, Assignee, and auto_group Members of
// unit cards and review_group cards from rows, review_group_members and their
// "branch:" tags.
func withCardDetails(ctx context.Context, q sqlitedb.Querier, cards []NeedsCard, rows []sqlitedb.Row, groupSummaries map[string]string, reviewNotes map[string]string, reviewKinds map[string]string) ([]NeedsCard, error) {
	byUID := map[string]sqlitedb.Row{}
	ids := make([]int64, 0, len(rows))
	idSeen := map[int64]bool{}
	for _, r := range rows {
		byUID[r.Str("uid")] = r
		id := r.Int("id")
		if !idSeen[id] {
			idSeen[id] = true
			ids = append(ids, id)
		}
	}
	groupIDs := make([]int64, 0)
	groupCardIdx := map[int64]int{}
	for i := range cards {
		if cards[i].Kind != "review_group" {
			continue
		}
		if gid, err := parseGroupRef(cards[i].Ref); err == nil {
			groupIDs = append(groupIDs, gid)
			groupCardIdx[gid] = i
		}
	}
	groupMemberAssignees := map[int64][]string{}
	groupMemberUnitIDs := map[int64][]int64{}
	if len(groupIDs) > 0 {
		mrows, err := groupRows(ctx, q, `SELECT m.group_id, u.id AS unit_id, u.assignee
			FROM review_group_members m JOIN units u ON u.id = m.unit_id
			WHERE m.group_id IN ({marks}) AND u.archived = 0
			ORDER BY m.position, m.unit_id`, sqlitedb.Args(groupIDs))
		if err != nil {
			return nil, err
		}
		for _, mr := range mrows {
			gid := mr.Int("group_id")
			uid := mr.Int("unit_id")
			if a := strings.TrimSpace(mr.Str("assignee")); a != "" {
				groupMemberAssignees[gid] = append(groupMemberAssignees[gid], a)
			}
			groupMemberUnitIDs[gid] = append(groupMemberUnitIDs[gid], uid)
			if !idSeen[uid] {
				idSeen[uid] = true
				ids = append(ids, uid)
			}
		}
	}
	lines := map[int64][]string{}
	mediaCounts := map[int64]int64{}
	unitComments := map[int64][2]int64{}
	if len(ids) > 0 {
		idArgs := sqlitedb.Args(ids)
		tags, err := groupRows(ctx, q, "SELECT unit_id, tag FROM unit_tags WHERE tag LIKE 'branch:%' AND unit_id IN ({marks}) ORDER BY tag",
			idArgs)
		if err != nil {
			return nil, err
		}
		for _, t := range tags {
			lines[t.Int("unit_id")] = append(lines[t.Int("unit_id")], strings.TrimPrefix(t.Str("tag"), "branch:"))
		}
		mcounts, err := groupRows(ctx, q, "SELECT unit_id, COUNT(*) AS n FROM unit_media WHERE unit_id IN ({marks}) GROUP BY unit_id", idArgs)
		if err != nil {
			return nil, err
		}
		for _, mc := range mcounts {
			mediaCounts[mc.Int("unit_id")] = mc.Int("n")
		}
		unitComments, err = commentCounts(ctx, q, idArgs)
		if err != nil {
			return nil, err
		}
	}
	groupComments := map[int64]int64{}
	groupWriters := map[string]Writer{}
	if len(groupIDs) > 0 {
		gcounts, err := groupRows(ctx, q, "SELECT group_id, COUNT(*) AS n FROM review_group_comments WHERE group_id IN ({marks}) GROUP BY group_id",
			sqlitedb.Args(groupIDs))
		if err != nil {
			return nil, err
		}
		for _, gc := range gcounts {
			groupComments[gc.Int("group_id")] += gc.Int("n")
		}
		refs := make([]any, 0, len(groupIDs))
		for _, gid := range groupIDs {
			refs = append(refs, groupRef(gid))
		}
		ucounts, uerr := groupRows(ctx, q,
			"SELECT review_group_id, COUNT(*) AS n FROM unit_comments WHERE review_group_id IN ({marks}) AND kind != 'accepted' GROUP BY review_group_id",
			refs)
		if uerr != nil && !isMissingReviewGroupColErr(uerr) {
			return nil, uerr
		}
		for _, uc := range ucounts {
			if gid, perr := parseGroupRef(uc.Str("review_group_id")); perr == nil {
				groupComments[gid] += uc.Int("n")
			}
		}
		wrows, werr := groupRows(ctx, q,
			`SELECT action, detail_json FROM activity
			 WHERE unit_id IS NULL
			   AND action IN ('review.group.create', 'review.group.resubmit', 'review.group.update', 'review.group.open', 'review.group.reopen')
			   AND json_extract(detail_json, '$.review') IN ({marks})
			 ORDER BY CASE WHEN action IN ('review.group.resubmit', 'review.group.reopen', 'review.group.open', 'review.group.create') THEN 0 ELSE 1 END, id DESC`,
			refs)
		if werr != nil {
			return nil, werr
		}
		for _, wr := range wrows {
			d := parseDetail(wr.Get("detail_json"))
			ref := pyjson.Str(d.Value("review"))
			if ref == "" {
				continue
			}
			if _, exists := groupWriters[ref]; exists {
				continue
			}
			if w := WriterOf(d); w.Known() {
				groupWriters[ref] = w
			}
		}
	}
	for gid, idx := range groupCardIdx {
		ref := cards[idx].Ref
		createdBy := ""
		if len(cards[idx].Items) > 0 {
			createdBy = cards[idx].Items[0].By
		}
		assignee := reviewGroupAssignee(groupMemberAssignees[gid], createdBy)
		cards[idx].Assignee = assignee
		if len(cards[idx].Items) > 0 {
			cards[idx].Items[0].Assignee = assignee
			w := groupWriters[ref]
			if !w.Known() && createdBy != "" && len(groupMemberUnitIDs[gid]) > 0 {
				if nw, err := writerNear(ctx, q, createdBy, groupMemberUnitIDs[gid][0], cards[idx].Items[0].Since); err != nil {
					return nil, err
				} else {
					w = nw
				}
			}
			cards[idx].Items[0].Writer = w
		}
		if sum := groupSummaries[ref]; sum != "" {
			cards[idx].Excerpt = pytext.Excerpt(pytext.NoteLineRe.ReplaceAllString(sum, ""), 600)
		}
		cards[idx].Comments = groupComments[gid]
		seenLine := map[string]bool{}
		var memberMedia int64
		for _, uid := range groupMemberUnitIDs[gid] {
			memberMedia += mediaCounts[uid]
			for _, ln := range lines[uid] {
				if !seenLine[ln] {
					seenLine[ln] = true
					cards[idx].Lines = append(cards[idx].Lines, ln)
				}
			}
		}
		cards[idx].MediaCount = memberMedia
	}
	for i := range cards {
		r, ok := byUID[cards[i].Ref]
		if !ok {
			continue
		}
		uid := r.Int("id")
		cards[i].Lines = lines[uid]
		cards[i].MediaCount = mediaCounts[uid]
		cards[i].Comments = unitComments[uid][0]
		cards[i].Excerpt = pytext.Excerpt(pytext.NoteLineRe.ReplaceAllString(r.Str("body"), ""), 600)
		cards[i].Assignee, _ = r.Get("assignee").(string)
		if rp := roadmapProposalMetaJSON(r.Get("meta_json")); rp != nil {
			cards[i].RoadmapProposal = rp
		}
		if cards[i].Kind == "auto_group" && len(cards[i].Items) > 1 {
			memberUIDs := make([]string, 0, len(cards[i].Items))
			seenUID := map[string]bool{}
			if cards[i].Ref != "" {
				memberUIDs = append(memberUIDs, cards[i].Ref)
				seenUID[cards[i].Ref] = true
			}
			for _, m := range cards[i].Items {
				muid := strings.TrimPrefix(m.Key, "u:")
				if muid != "" && !seenUID[muid] {
					seenUID[muid] = true
					memberUIDs = append(memberUIDs, muid)
				}
			}
			seenLine := map[string]bool{}
			cards[i].Lines = nil
			var totalMedia, totalComments int64
			members := make([]NeedsCardMember, 0, len(memberUIDs))
			for _, muid := range memberUIDs {
				mr, exists := byUID[muid]
				if !exists {
					continue
				}
				mid := mr.Int("id")
				mAssignee, _ := mr.Get("assignee").(string)
				if cards[i].Assignee == "" && mAssignee != "" {
					cards[i].Assignee = mAssignee
				}
				for _, ln := range lines[mid] {
					if !seenLine[ln] {
						seenLine[ln] = true
						cards[i].Lines = append(cards[i].Lines, ln)
					}
				}
				totalMedia += mediaCounts[mid]
				totalComments += unitComments[mid][0]
				members = append(members, NeedsCardMember{
					UID:        muid,
					Type:       mr.Str("type"),
					Title:      mr.Str("title"),
					Status:     mr.Str("status"),
					ReviewKind: reviewKinds[muid],
					ReviewNote: reviewNotes[muid],
					Excerpt:    pytext.Excerpt(pytext.NoteLineRe.ReplaceAllString(mr.Str("body"), ""), 240),
					Assignee:   mAssignee,
					MediaCount: mediaCounts[mid],
					Comments:   unitComments[mid][0],
				})
			}
			cards[i].MediaCount = totalMedia
			cards[i].Comments = totalComments
			cards[i].Members = members
			if totalMedia > 0 {
				mUnitIDs := make([]int64, 0, len(memberUIDs))
				for _, muid := range memberUIDs {
					if mr, exists := byUID[muid]; exists {
						mUnitIDs = append(mUnitIDs, mr.Int("id"))
					}
				}
				if len(mUnitIDs) > 0 {
					mrows, err := groupRows(ctx, q, "SELECT id, unit_id, url, kind, caption FROM unit_media WHERE unit_id IN ({marks}) ORDER BY created_at DESC, id DESC LIMIT 4", sqlitedb.Args(mUnitIDs))
					if err != nil {
						return nil, err
					}
					for _, mr := range mrows {
						mid := mr.Int("id")
						kind := mr.Str("kind")
						url := mr.Str("url")
						pk := mediaPreviewKind(kind, url, false)
						mo := pyjson.NewObject("id", mid, "url", url, "kind", kind, "caption", mr.Str("caption"),
							"raw_url", fmt.Sprintf("/api/media/%d/raw", mid), "is_image", pk == "image")
						if pk != "" {
							mo.Set("preview_kind", pk)
						}
						if pk == "image" {
							mo.Set("thumb_url", fmt.Sprintf("/api/media/%d/thumb", mid))
						}
						cards[i].Media = append(cards[i].Media, mo)
					}
				}
			}
		}
		if cards[i].Kind == "decision" {
			if body := []rune(r.Str("body")); len(body) > 2000 {
				cards[i].Body = string(body[:2000])
			} else {
				cards[i].Body = string(body)
			}
		}
	}
	return cards, nil
}

// MarkLayout is the form seen marks are kept in: UTC with a fixed number of
// digits, so the database can compare them as text.
const MarkLayout = "2006-01-02T15:04:05.000000Z"

// MarkTimeOf is t in MarkLayout.
func MarkTimeOf(t time.Time) string { return t.UTC().Format(MarkLayout) }

// markTime is a stored timestamp in MarkLayout ("" when unknown).
func markTime(v any) string {
	t := parseNeedsTime(v)
	if t.IsZero() {
		return ""
	}
	return MarkTimeOf(t)
}

// NeedsSeen is what one person has looked at in one project: Watermark is
// when they last opened the Needs you list, to the second (everything that
// entered review before is seen), Items the items opened one by one since then (key ->
// the item's since at that time).
type NeedsSeen struct {
	Watermark string
	Items     map[string]string
	// Viewer (Go only): who looks, and whether items assigned to someone
	// else count for them (prefs.highlight_others_reviews).  With a User
	// and Others false, another person's items count as seen.
	User   string
	Others bool
}

// Pending: the item counts as new for the viewer (not opened, and theirs
// unless they asked to see everyone's).
func (s NeedsSeen) Pending(m NeedsMark) bool {
	if !s.Others && s.User != "" && m.Assignee != "" && !strings.EqualFold(m.Assignee, s.User) {
		return false
	}
	return !s.Opened(m)
}

// itemNew: the item entered its current state after the person last saw it.
func (s NeedsSeen) itemNew(m NeedsMark) bool {
	since := parseNeedsTime(m.Since)
	if since.IsZero() {
		// Unknown time: new until the list or the item was opened once.
		return s.Watermark == "" && s.Items[m.Key] == ""
	}
	// Stored times have whole seconds: an item that entered review in the
	// second the list was opened may not have been on it, so it stays new
	// unless it was marked one by one (the list sends what it showed).
	if w := parseNeedsTime(s.Watermark); !w.IsZero() && since.Before(w) {
		return false
	}
	if seen, ok := s.Items[m.Key]; ok {
		if t := parseNeedsTime(seen); seen == "" || !since.After(t) {
			return false
		}
	}
	return true
}

// ItemNew: the item entered its current state after the person last saw it
// (the notification feed lists exactly these).
func (s NeedsSeen) ItemNew(m NeedsMark) bool { return s.itemNew(m) }

// ParseTime reads a stored timestamp (zero time when unknown).
func ParseTime(v any) time.Time { return parseNeedsTime(v) }

// OpenedPrefix marks an item the person opened in the node details
// (inspector): "o:u:T-12" -> the item's since when opened.  Only opening
// counts as having seen it (the user, 2026-11-26: "看过：在属性栏点开过");
// showing the list does not.  A new review round (a later since) makes the
// item unseen again.
const OpenedPrefix = "o:"

// Opened reports whether the person opened the item in its current state.
func (s NeedsSeen) Opened(m NeedsMark) bool {
	v, ok := s.Items[OpenedPrefix+m.Key]
	if !ok {
		return false
	}
	since := parseNeedsTime(m.Since)
	if since.IsZero() || v == "" {
		return true
	}
	t := parseNeedsTime(v)
	return !t.IsZero() && !since.After(t)
}

// NewKeys lists the item keys of the cards the person has not opened yet.
func NewKeys(cards []NeedsCard, seen NeedsSeen) []string {
	out := []string{}
	for _, c := range cards {
		for _, m := range c.Items {
			if seen.Pending(m) {
				out = append(out, m.Key)
			}
		}
	}
	return out
}

// NewCards counts the cards with something new for the person, and all cards.
func NewCards(cards []NeedsCard, seen NeedsSeen) (fresh, total int) {
	for _, c := range cards {
		total++
		// New: an item the person has not opened yet (Opened).
		for _, m := range c.Items {
			if seen.Pending(m) {
				fresh++
				break
			}
		}
	}
	return fresh, total
}

// CardMarks is the current since of every item key of the cards (for
// recording what an opened item looked like).
func CardMarks(cards []NeedsCard) map[string]string {
	out := map[string]string{}
	for _, c := range cards {
		for _, m := range c.Items {
			out[m.Key] = m.Since
		}
	}
	return out
}

// ValidNeedsKey: a seen-mark key as NeedsCards, AssignedCards and
// ReplyCards write them.
func ValidNeedsKey(key string) bool {
	if len(key) > 120 {
		return false
	}
	return IsReplyKey(key) || ((strings.HasPrefix(key, "u:") || strings.HasPrefix(key, "a:")) && len(key) > 2) || (strings.HasPrefix(key, "rg:"+ReviewGroupPrefix) && len(key) > 3+len(ReviewGroupPrefix))
}
