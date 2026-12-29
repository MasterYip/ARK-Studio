// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

const (
	pendingHomeItemsMax  = 24
	turnNeedsCoverWindow = 15 * time.Minute
	recentHandledWindow  = 30 * time.Minute
	recentHandledMaxRows = 200
)

var arkRefMentionRe = regexp.MustCompile(`(?i)\b(?:RG-\d{1,6}|(?:T|D|F|X|Q|I|C|E|S|M|R|A|H|P|O|N|RW|TP|MS|RUN|SRC)-\d{2,6})\b`)

func extractArkRefs(texts ...string) map[string]bool {
	out := map[string]bool{}
	for _, text := range texts {
		if text == "" {
			continue
		}
		for _, m := range arkRefMentionRe.FindAllString(text, -1) {
			out[strings.ToUpper(m)] = true
		}
	}
	return out
}

func cardRefs(c store.NeedsCard) []string {
	seen := map[string]bool{}
	var out []string
	add := func(ref string) {
		ref = strings.ToUpper(strings.TrimSpace(ref))
		if ref == "" || seen[ref] {
			return
		}
		seen[ref] = true
		out = append(out, ref)
	}
	add(c.Ref)
	for _, m := range c.Members {
		add(m.UID)
	}
	for _, it := range c.Items {
		if after, ok := strings.CutPrefix(it.Key, "u:"); ok {
			add(after)
		} else if after, ok := strings.CutPrefix(it.Key, "rg:"); ok {
			add(after)
		}
	}
	return out
}

func cardLatestSinceForSession(c store.NeedsCard, sessionID string) (string, bool) {
	if sessionID == "" {
		return "", false
	}
	latest := ""
	matched := false
	for _, it := range c.Items {
		if it.Writer.Session == sessionID {
			matched = true
			if it.Since > latest {
				latest = it.Since
			}
		}
	}
	return latest, matched
}

func cardLatestSince(c store.NeedsCard) string {
	latest := ""
	for _, it := range c.Items {
		if it.Since > latest {
			latest = it.Since
		}
	}
	return latest
}

func sinceAfter(a, b string) bool {
	ta, tb := store.ParseTime(a), store.ParseTime(b)
	if !ta.IsZero() && !tb.IsZero() && !ta.Equal(tb) {
		return ta.After(tb)
	}
	return a > b
}

// collectPendingHomeItems selects open Needs-you cards that were either
// submitted by sessionID or explicitly mentioned in answerText, prioritizing
// (refHit desc, bySession desc, Since desc) before truncating at pendingHomeItemsMax.
func collectPendingHomeItems(cards []store.NeedsCard, sessionID, answerText string) []sessions.PendingHomeItem {
	if len(cards) == 0 {
		return nil
	}
	mentioned := extractArkRefs(answerText)
	type pendingCand struct {
		item   sessions.PendingHomeItem
		refHit bool
	}
	seen := map[string]bool{}
	var cands []pendingCand
	for _, c := range cards {
		since, bySession := cardLatestSinceForSession(c, sessionID)
		refHit := false
		for _, r := range cardRefs(c) {
			if mentioned[r] {
				refHit = true
				break
			}
		}
		if !bySession && !refHit {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(c.Ref))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if since == "" {
			since = cardLatestSince(c)
		}
		cands = append(cands, pendingCand{
			item: sessions.PendingHomeItem{
				Ref:        c.Ref,
				Kind:       c.Kind,
				ReviewKind: c.ReviewKind,
				Title:      c.Title,
				Since:      since,
				BySession:  bySession,
			},
			refHit: refHit,
		})
	}
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].refHit != cands[j].refHit {
			return cands[i].refHit
		}
		if cands[i].item.BySession != cands[j].item.BySession {
			return cands[i].item.BySession
		}
		if cands[i].item.Since != cands[j].item.Since {
			return sinceAfter(cands[i].item.Since, cands[j].item.Since)
		}
		return false
	})
	if len(cands) > pendingHomeItemsMax {
		cands = cands[:pendingHomeItemsMax]
	}
	out := make([]sessions.PendingHomeItem, len(cands))
	for i, cand := range cands {
		out[i] = cand.item
	}
	return out
}

type recentHandledEntry struct {
	item       sessions.PendingHomeItem
	memberRefs []string
	refHit     bool
}

type recentGroupDetail struct {
	Review     string `json:"review"`
	Title      string `json:"title"`
	ReviewKind string `json:"review_kind"`
	Action     string `json:"action"`
	Outcome    string `json:"outcome"`
	Members    []struct {
		UID string `json:"uid"`
	} `json:"members"`
}

func recentFloor(turnAt string, window time.Duration) time.Time {
	base := store.ParseTime(turnAt)
	if base.IsZero() {
		base = time.Now().UTC()
	}
	return base.UTC().Add(-window)
}

func filterCoverageRefs(refs map[string]bool) map[string]bool {
	out := map[string]bool{}
	for r := range refs {
		if strings.HasPrefix(r, "T-") || strings.HasPrefix(r, "RG-") || strings.HasPrefix(r, "D-") {
			out[r] = true
		}
	}
	return out
}

func recentHandledHomeItems(ctx context.Context, q sqlitedb.Querier, sessionID, turnAt, answerText string, window time.Duration) []recentHandledEntry {
	floor := recentFloor(turnAt, window)
	floorStr := floor.Format(time.RFC3339)
	mentioned := extractArkRefs(answerText)

	tables := map[string]bool{}
	if trows, err := sqlitedb.Query(ctx, q, "SELECT name FROM sqlite_master WHERE type='table' AND name IN ('review_rounds','review_groups')"); err == nil {
		for _, r := range trows {
			tables[r.Str("name")] = true
		}
	}

	sessionUnitIDs := map[int64]bool{}
	sessionGroupRefs := map[string]bool{}
	if sessionID != "" {
		if urows, err := sqlitedb.Query(ctx, q,
			`SELECT DISTINCT unit_id FROM activity
			 WHERE unit_id IS NOT NULL
			   AND json_extract(detail_json, '$.session') = ?
			   AND action IN ('unit.create', 'unit.update', 'unit.needs')`, sessionID); err == nil {
			for _, r := range urows {
				sessionUnitIDs[r.Int("unit_id")] = true
			}
		}
		if grows, err := sqlitedb.Query(ctx, q,
			`SELECT DISTINCT json_extract(detail_json, '$.review') AS ref FROM activity
			 WHERE unit_id IS NULL
			   AND json_extract(detail_json, '$.session') = ?
			   AND action IN ('review.group.create', 'review.group.resubmit', 'review.group.update', 'review.group.open', 'review.group.reopen')`, sessionID); err == nil {
			for _, r := range grows {
				if ref := strings.ToUpper(strings.TrimSpace(r.Str("ref"))); ref != "" {
					sessionGroupRefs[ref] = true
				}
			}
		}
	}

	byKey := map[string]recentHandledEntry{}
	add := func(key string, e recentHandledEntry, prio int) {
		prev, exists := byKey[key]
		if !exists || prio > entryPriority(prev.item.Outcome) || (prio == entryPriority(prev.item.Outcome) && sinceAfter(e.item.Since, prev.item.Since)) {
			if exists {
				if e.item.Title == "" {
					e.item.Title = prev.item.Title
				}
				if e.item.ReviewKind == "" {
					e.item.ReviewKind = prev.item.ReviewKind
				}
				if e.item.By == "" {
					e.item.By = prev.item.By
				}
				e.item.BySession = e.item.BySession || prev.item.BySession
				e.refHit = e.refHit || prev.refHit
				if len(e.memberRefs) == 0 {
					e.memberRefs = prev.memberRefs
				}
			}
			byKey[key] = e
		}
	}

	// 1. Closed review rounds (accepted / sent-back / etc.).
	if tables["review_rounds"] {
		if rows, err := sqlitedb.Query(ctx, q,
			`SELECT r.unit_id, r.kind, r.closed_at, r.closed_by, r.outcome, u.uid, u.title
			 FROM review_rounds r JOIN units u ON u.id = r.unit_id
			 WHERE r.closed_at IS NOT NULL AND julianday(r.closed_at) >= julianday(?)
			 ORDER BY julianday(r.closed_at) DESC, r.id DESC LIMIT ?`, floorStr, recentHandledMaxRows); err == nil {
			for _, r := range rows {
				ts := store.ParseTime(r.Str("closed_at"))
				if ts.IsZero() || ts.Before(floor) {
					continue
				}
				uid := strings.TrimSpace(r.Str("uid"))
				upper := strings.ToUpper(uid)
				bySession := sessionUnitIDs[r.Int("unit_id")]
				refHit := mentioned[upper]
				if !bySession && !refHit {
					continue
				}
				outcome := strings.TrimSpace(r.Str("outcome"))
				if outcome == "" {
					outcome = "closed"
				}
				add("review:"+upper, recentHandledEntry{
					item: sessions.PendingHomeItem{
						Ref:        uid,
						Kind:       "review",
						ReviewKind: strings.TrimSpace(r.Str("kind")),
						Title:      strings.TrimSpace(r.Str("title")),
						Since:      store.MarkTimeOf(ts),
						BySession:  bySession,
						Outcome:    outcome,
						By:         strings.TrimSpace(r.Str("closed_by")),
					},
					refHit: refHit,
				}, entryPriority(outcome))
			}
		}
	}

	// 2. Decided / closed review groups from activity (closeGroup deletes accepted rows from review_groups).
	if rows, err := sqlitedb.Query(ctx, q,
		`SELECT action, at, actor, detail_json FROM activity
		 WHERE unit_id IS NULL
		   AND action IN ('review.group.decide', 'review.group.close')
		   AND julianday(at) >= julianday(?)
		 ORDER BY julianday(at) DESC, id DESC LIMIT ?`, floorStr, recentHandledMaxRows); err == nil {
		for _, r := range rows {
			ts := store.ParseTime(r.Str("at"))
			if ts.IsZero() || ts.Before(floor) {
				continue
			}
			var d recentGroupDetail
			if err := json.Unmarshal([]byte(r.Str("detail_json")), &d); err != nil {
				continue
			}
			ref := strings.TrimSpace(d.Review)
			upper := strings.ToUpper(ref)
			if upper == "" {
				continue
			}
			var memberRefs []string
			refHit := mentioned[upper]
			for _, m := range d.Members {
				mref := strings.ToUpper(strings.TrimSpace(m.UID))
				if mref == "" {
					continue
				}
				memberRefs = append(memberRefs, mref)
				if mentioned[mref] {
					refHit = true
				}
			}
			bySession := sessionGroupRefs[upper]
			if !bySession && !refHit {
				continue
			}
			outcome := strings.TrimSpace(d.Outcome)
			if outcome == "" {
				switch strings.TrimSpace(d.Action) {
				case "accept":
					outcome = "accepted"
				case "send_back":
					outcome = "sent-back"
				default:
					outcome = "closed"
				}
			}
			add("review_group:"+upper, recentHandledEntry{
				item: sessions.PendingHomeItem{
					Ref:        ref,
					Kind:       "review_group",
					ReviewKind: strings.TrimSpace(d.ReviewKind),
					Title:      strings.TrimSpace(d.Title),
					Since:      store.MarkTimeOf(ts),
					BySession:  bySession,
					Outcome:    outcome,
					By:         strings.TrimSpace(r.Str("actor")),
				},
				memberRefs: memberRefs,
				refHit:     refHit,
			}, entryPriority(outcome))
		}
	}
	if tables["review_groups"] {
		if rows, err := sqlitedb.Query(ctx, q,
			`SELECT id, title, kind, status, updated_at FROM review_groups
			 WHERE status != 'review' AND julianday(updated_at) >= julianday(?)
			 ORDER BY julianday(updated_at) DESC, id DESC LIMIT ?`, floorStr, recentHandledMaxRows); err == nil {
			for _, r := range rows {
				ts := store.ParseTime(r.Str("updated_at"))
				if ts.IsZero() || ts.Before(floor) {
					continue
				}
				ref := store.ReviewGroupPrefix + strings.TrimSpace(r.Str("id"))
				upper := strings.ToUpper(ref)
				bySession := sessionGroupRefs[upper]
				refHit := mentioned[upper]
				if !bySession && !refHit {
					continue
				}
				outcome := strings.TrimSpace(r.Str("status"))
				if outcome == "" {
					outcome = "closed"
				}
				add("review_group:"+upper, recentHandledEntry{
					item: sessions.PendingHomeItem{
						Ref:        ref,
						Kind:       "review_group",
						ReviewKind: strings.TrimSpace(r.Str("kind")),
						Title:      strings.TrimSpace(r.Str("title")),
						Since:      store.MarkTimeOf(ts),
						BySession:  bySession,
						Outcome:    outcome,
					},
					refHit: refHit,
				}, entryPriority(outcome))
			}
		}
	}

	// 3. Resolved decisions (status in done/abandoned/archived).
	if rows, err := sqlitedb.Query(ctx, q,
		`SELECT u.id, u.uid, u.title, u.status, u.updated_at,
		        COALESCE((SELECT a.actor FROM activity a WHERE a.unit_id = u.id ORDER BY a.id DESC LIMIT 1), '') AS last_actor
		 FROM units u
		 WHERE u.type = 'decision'
		   AND u.status IN ('done', 'abandoned', 'archived')
		   AND julianday(u.updated_at) >= julianday(?)
		 ORDER BY julianday(u.updated_at) DESC, u.id DESC LIMIT ?`, floorStr, recentHandledMaxRows); err == nil {
		for _, r := range rows {
			ts := store.ParseTime(r.Str("updated_at"))
			if ts.IsZero() || ts.Before(floor) {
				continue
			}
			uid := strings.TrimSpace(r.Str("uid"))
			upper := strings.ToUpper(uid)
			bySession := sessionUnitIDs[r.Int("id")]
			refHit := mentioned[upper]
			if !bySession && !refHit {
				continue
			}
			outcome := strings.TrimSpace(r.Str("status"))
			add("decision:"+upper, recentHandledEntry{
				item: sessions.PendingHomeItem{
					Ref:       uid,
					Kind:      "decision",
					Title:     strings.TrimSpace(r.Str("title")),
					Since:     store.MarkTimeOf(ts),
					BySession: bySession,
					Outcome:   outcome,
					By:        strings.TrimSpace(r.Str("last_actor")),
				},
				refHit: refHit,
			}, entryPriority(outcome))
		}
	}

	// 4. unit.needs transitions leaving review (covers legacy DBs without review_rounds).
	if rows, err := sqlitedb.Query(ctx, q,
		`SELECT a.unit_id, a.at, a.actor, a.detail_json, u.uid, u.title
		 FROM activity a JOIN units u ON u.id = a.unit_id
		 WHERE a.action = 'unit.needs'
		   AND json_extract(a.detail_json, '$.from') = 'review'
		   AND COALESCE(json_extract(a.detail_json, '$.to'), '') != 'review'
		   AND julianday(a.at) >= julianday(?)
		 ORDER BY julianday(a.at) DESC, a.id DESC LIMIT ?`, floorStr, recentHandledMaxRows); err == nil {
		for _, r := range rows {
			ts := store.ParseTime(r.Str("at"))
			if ts.IsZero() || ts.Before(floor) {
				continue
			}
			uid := strings.TrimSpace(r.Str("uid"))
			upper := strings.ToUpper(uid)
			bySession := sessionUnitIDs[r.Int("unit_id")]
			refHit := mentioned[upper]
			if !bySession && !refHit {
				continue
			}
			if _, already := byKey["review:"+upper]; already {
				continue
			}
			outcome := "closed"
			var d struct {
				To string `json:"to"`
			}
			if err := json.Unmarshal([]byte(r.Str("detail_json")), &d); err == nil && strings.TrimSpace(d.To) != "" {
				outcome = "moved to " + strings.TrimSpace(d.To)
			}
			add("review:"+upper, recentHandledEntry{
				item: sessions.PendingHomeItem{
					Ref:       uid,
					Kind:      "review",
					Title:     strings.TrimSpace(r.Str("title")),
					Since:     store.MarkTimeOf(ts),
					BySession: bySession,
					Outcome:   outcome,
					By:        strings.TrimSpace(r.Str("actor")),
				},
				refHit: refHit,
			}, 0)
		}
	}

	if len(byKey) == 0 {
		return nil
	}
	entries := make([]recentHandledEntry, 0, len(byKey))
	for _, e := range byKey {
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].refHit != entries[j].refHit {
			return entries[i].refHit
		}
		if entries[i].item.BySession != entries[j].item.BySession {
			return entries[i].item.BySession
		}
		if entries[i].item.Since != entries[j].item.Since {
			return sinceAfter(entries[i].item.Since, entries[j].item.Since)
		}
		return entries[i].item.Ref < entries[j].item.Ref
	})
	if len(entries) > pendingHomeItemsMax {
		entries = entries[:pendingHomeItemsMax]
	}
	return entries
}

func entryPriority(outcome string) int {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case "accepted", "sent-back", "done", "abandoned", "archived":
		return 2
	case "closed":
		return 1
	default:
		return 0
	}
}

// sessionRecentHandledHomeItems loads Home items accepted/decided/sent-back/closed
// within recentHandledWindow (30m) relative to turnAt (through now) that were
// initiated by sessionID or referenced in answerText.
func (a *App) sessionRecentHandledHomeItems(ctx context.Context, projectID, sessionID, turnAt, answerText string) []sessions.PendingHomeItem {
	if a == nil || a.Projects == nil || projectID == "" {
		return nil
	}
	p, err := (&reqCtx{app: a, ctx: ctx}).projectByID(projectID)
	if err != nil || p == nil || p.Store == nil {
		return nil
	}
	var entries []recentHandledEntry
	if err := p.Store.DB.Read(ctx, func(q sqlitedb.Querier) error {
		entries = recentHandledHomeItems(ctx, q, sessionID, turnAt, answerText, recentHandledWindow)
		return nil
	}); err != nil || len(entries) == 0 {
		return nil
	}
	out := make([]sessions.PendingHomeItem, len(entries))
	for i, e := range entries {
		out[i] = e.item
	}
	return out
}

func coverageKindMatches(violationKind, itemKind string) bool {
	switch violationKind {
	case "unpushed_review":
		return itemKind == "review" || itemKind == "review_group" || itemKind == "auto_group"
	case "unpushed_question":
		return itemKind == "decision"
	default:
		return false
	}
}

// complianceCovered is wired into Sessions.ComplianceCoveredCheck. Before
// delivering an ARK COMPLIANCE CORRECTION for unpushed_review / unpushed_question,
// it checks the project store for any open or recently-handled (15m) review /
// review_group / decision matching sessionID (opened/handled >= turnAt - 15m) or
// any T-/RG-/D- UID explicitly mentioned in lastAnswer / questions.
func (a *App) complianceCovered(sessionID, projectID, kind, turnAt, lastAnswer string, questions []string) bool {
	if a == nil || a.Projects == nil || projectID == "" {
		return false
	}
	if kind != "unpushed_review" && kind != "unpushed_question" {
		return false
	}
	ctx := context.Background()
	p, err := (&reqCtx{app: a, ctx: ctx}).projectByID(projectID)
	if err != nil || p == nil || p.Store == nil {
		return false
	}
	floor := recentFloor(turnAt, turnNeedsCoverWindow)
	combined := lastAnswer
	if len(questions) > 0 {
		combined = combined + "\n" + strings.Join(questions, "\n")
	}
	targetRefs := filterCoverageRefs(extractArkRefs(combined))
	covered := false
	_ = p.Store.DB.Read(ctx, func(q sqlitedb.Querier) error {
		if cards, rerr := store.NeedsCards(ctx, q); rerr == nil {
			for _, c := range cards {
				if !coverageKindMatches(kind, c.Kind) {
					continue
				}
				for _, r := range cardRefs(c) {
					if targetRefs[r] {
						covered = true
						return nil
					}
				}
				if sessionID != "" {
					for _, it := range c.Items {
						if it.Writer.Session == sessionID {
							if ts := store.ParseTime(it.Since); !ts.IsZero() && !ts.Before(floor) {
								covered = true
								return nil
							}
						}
					}
				}
			}
		}
		for _, e := range recentHandledHomeItems(ctx, q, sessionID, turnAt, combined, turnNeedsCoverWindow) {
			if !coverageKindMatches(kind, e.item.Kind) {
				continue
			}
			if targetRefs[strings.ToUpper(strings.TrimSpace(e.item.Ref))] {
				covered = true
				return nil
			}
			for _, mref := range e.memberRefs {
				if targetRefs[mref] {
					covered = true
					return nil
				}
			}
			if sessionID != "" && e.item.BySession {
				if ts := store.ParseTime(e.item.Since); !ts.IsZero() && !ts.Before(floor) {
					covered = true
					return nil
				}
			}
		}
		return nil
	})
	return covered
}

// sessionPendingHomeItems loads open Needs-you cards for projectID and returns
// those relevant to sessionID / answerText so inspectSessionTurn knows what is
// already pushed to Home.
func (a *App) sessionPendingHomeItems(ctx context.Context, projectID, sessionID, answerText string) []sessions.PendingHomeItem {
	if a == nil || a.Projects == nil || projectID == "" {
		return nil
	}
	p, err := (&reqCtx{app: a, ctx: ctx}).projectByID(projectID)
	if err != nil || p == nil || p.Store == nil {
		return nil
	}
	var cards []store.NeedsCard
	if err := p.Store.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var rerr error
		cards, rerr = store.NeedsCards(ctx, q)
		return rerr
	}); err != nil {
		return nil
	}
	return collectPendingHomeItems(cards, sessionID, answerText)
}

// waitingCoveredByCards reports whether a regex-fallback waiting finish is
// already represented by an open Needs-you card on Home (either by explicit
// UID/RG reference or because the session pushed an open Needs-you card within
// turnNeedsCoverWindow of the turn's end). Assistant-verified waiting verdicts
// are never suppressed here because the Assistant already saw PendingHomeItems
// and confirmed an uncovered chat question/approval remains.
func waitingCoveredByCards(f sessions.Finish, cards []store.NeedsCard) bool {
	if f.Outcome != "waiting" || len(cards) == 0 {
		return false
	}
	if f.InspectedBy == "assistant" {
		return false
	}
	openRefs := map[string]bool{}
	var sessionSinces []time.Time
	for _, c := range cards {
		for _, r := range cardRefs(c) {
			openRefs[r] = true
		}
		for _, it := range c.Items {
			if f.ID != "" && it.Writer.Session == f.ID {
				if ts := store.ParseTime(it.Since); !ts.IsZero() {
					sessionSinces = append(sessionSinces, ts)
				}
			}
		}
	}
	for _, d := range f.Decisions {
		if openRefs[strings.ToUpper(strings.TrimSpace(d))] {
			return true
		}
	}
	texts := append([]string{f.Reason}, f.Questions...)
	for ref := range extractArkRefs(texts...) {
		if openRefs[ref] {
			return true
		}
	}
	turnAt := store.ParseTime(f.At)
	if !turnAt.IsZero() {
		floor := turnAt.Add(-turnNeedsCoverWindow)
		for _, ts := range sessionSinces {
			if !ts.Before(floor) {
				return true
			}
		}
	}
	return false
}

// filterWaitingCoveredByCards drops regex-fallback waiting notices that are
// already represented by open Home Needs-you cards in the same project.
func filterWaitingCoveredByCards(list []sessions.Finish, cardsByProject map[string][]store.NeedsCard) []sessions.Finish {
	if len(list) == 0 || len(cardsByProject) == 0 {
		return list
	}
	out := make([]sessions.Finish, 0, len(list))
	for _, f := range list {
		if f.Outcome == "waiting" && waitingCoveredByCards(f, cardsByProject[f.ProjectID]) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// filterWaitingCoveredByStore loads open Needs-you cards for projectID when
// list contains at least one non-assistant-verified waiting finish and drops
// those already covered by Home Needs-you cards.
func filterWaitingCoveredByStore(ctx context.Context, st *store.Store, projectID string, list []sessions.Finish) []sessions.Finish {
	if st == nil || len(list) == 0 {
		return list
	}
	needsCheck := false
	for _, f := range list {
		if f.Outcome == "waiting" && f.InspectedBy != "assistant" {
			needsCheck = true
			break
		}
	}
	if !needsCheck {
		return list
	}
	var cards []store.NeedsCard
	if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
		var err error
		cards, err = store.NeedsCards(ctx, q)
		return err
	}); err != nil || len(cards) == 0 {
		return list
	}
	out := make([]sessions.Finish, 0, len(list))
	for _, f := range list {
		if f.Outcome == "waiting" && waitingCoveredByCards(f, cards) {
			continue
		}
		out = append(out, f)
	}
	return out
}
