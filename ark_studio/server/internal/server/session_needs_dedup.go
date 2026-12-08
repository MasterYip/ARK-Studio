// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"regexp"
	"strings"
	"time"

	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

const (
	pendingHomeItemsMax  = 12
	turnNeedsCoverWindow = 15 * time.Minute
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

// collectPendingHomeItems selects open Needs-you cards from cards that were
// either submitted by sessionID or explicitly mentioned in answerText.
func collectPendingHomeItems(cards []store.NeedsCard, sessionID, answerText string) []sessions.PendingHomeItem {
	if len(cards) == 0 {
		return nil
	}
	mentioned := extractArkRefs(answerText)
	seen := map[string]bool{}
	var out []sessions.PendingHomeItem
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
		out = append(out, sessions.PendingHomeItem{
			Ref:        c.Ref,
			Kind:       c.Kind,
			ReviewKind: c.ReviewKind,
			Title:      c.Title,
			Since:      since,
			BySession:  bySession,
		})
		if len(out) >= pendingHomeItemsMax {
			break
		}
	}
	return out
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
