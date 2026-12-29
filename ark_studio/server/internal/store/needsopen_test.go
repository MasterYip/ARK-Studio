// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"sort"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// A decision or review unit whose status is closed (done, abandoned,
// archived) leaves Needs you, the project picker cards and the automatic
// groups alike, whether it was created closed or closed later.
func TestNeedsYouSkipsClosedStatuses(t *testing.T) {
	st := reviewStore(t)
	ctx := context.Background()
	want := map[string]bool{}
	decisions := map[string]string{}
	for _, status := range KnownStatuses {
		uid := mkUnit(t, st, pyjson.NewObject("type", "decision", "title", "Decide "+status, "status", status), "agent")
		decisions[uid] = status
		want[uid] = status == "review" || IsOpenDecision("decision", status)
	}
	// Closed after the fact, the way the user archived D-0007 and friends.
	for _, status := range ClosedStatuses {
		uid := mkUnit(t, st, pyjson.NewObject("type", "decision", "title", "Later "+status, "status", "open"), "agent")
		patch(t, st, uid, pyjson.NewObject("status", status), "user")
		decisions[uid] = status
		want[uid] = false
	}
	// Two review units of one delivery form an automatic group; once both
	// are archived or abandoned, neither they nor the group show.
	task := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Delivery", "status", "active"), "agent")
	head := "D1（agent/needs-closed @ abc1234）。\n\n# Results\n"
	var reviews []string
	for i, closed := range []string{"archived", "abandoned"} {
		uid := mkUnit(t, st, pyjson.NewObject("type", "evidence", "title", "Result "+string(rune('a'+i)), "status", "review",
			"body", head+closed, "links", []any{pyjson.NewObject("target", task, "relation", "part_of")}), "agent")
		reviews = append(reviews, uid)
	}
	if item := needsItem(t, st, reviews[0]); item == nil || item.Value("auto_group") == nil {
		t.Fatalf("review %s not grouped while open: %v", reviews[0], item)
	}
	for i, closed := range []string{"archived", "abandoned"} {
		patch(t, st, reviews[i], pyjson.NewObject("status", closed), "user")
		want[reviews[i]] = false
	}

	payload, err := st.ProjectPayload(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, it := range payload.Value("needs_you").([]any) {
		o := it.(*pyjson.Object)
		listed[pyjson.Str(o.Value("uid"))] = true
		if g, _ := o.Value("auto_group").(*pyjson.Object); g != nil {
			t.Fatalf("auto group left behind: %v", g)
		}
	}
	var cardKeys []string
	err = st.read(ctx, func(q sqlitedb.Querier) error {
		cards, err := NeedsCards(ctx, q)
		for _, c := range cards {
			for _, m := range c.Items {
				cardKeys = append(cardKeys, m.Key)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	carded := map[string]bool{}
	for _, k := range cardKeys {
		carded[strings.TrimPrefix(k, "u:")] = true
	}
	var bad []string
	for uid, in := range want {
		if listed[uid] != in || carded[uid] != in {
			bad = append(bad, uid+" ("+decisions[uid]+")")
		}
		u, err := st.GetUnit(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		pending := needsPending(pyjson.Str(u.Value("type")), pyjson.Str(u.Value("status")), false) != ""
		if pending != in {
			bad = append(bad, uid+" needsPending")
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("Needs you, cards and needsPending disagree with the closed statuses: %v (listed %v, cards %v)", bad, listed, cardKeys)
	}
}

func TestOpenDecisionHelpers(t *testing.T) {
	for _, s := range KnownStatuses {
		closed := s == "done" || s == "abandoned" || s == "archived"
		if IsClosedStatus(s) != closed || IsOpenDecision("decision", s) == closed || IsOpenDecision("task", s) {
			t.Fatalf("status %s: closed %v open decision %v", s, IsClosedStatus(s), IsOpenDecision("decision", s))
		}
	}
	if got := needsYouCond("u."); !strings.Contains(got, "u.status NOT IN ('done','abandoned','archived')") {
		t.Fatalf("cond %s", got)
	}
}

func TestNeedsCardsReviewGroupInheritsAssigneeAndLines(t *testing.T) {
	st := reviewStore(t)
	ctx := context.Background()
	u1 := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Member 1", "status", "review",
		"assignee", "MasterYip", "tags", []any{"branch:桌面端"},
		"body", "# Result\nok", "review_note", "Check [Result](#result).",
	), "agent")
	u2 := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Member 2", "status", "review",
		"tags", []any{"branch:安卓与手机端"},
		"body", "# Result\nok", "review_note", "Check [Result](#result).",
	), "agent")
	rg, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Delivery RG",
		"summary", "Combined delivery summary",
		"review_note", "Check [Member 1]("+u1+"#result).",
		"members", []any{u1, u2},
	), "agent:MasterYip")
	if err != nil {
		t.Fatal(err)
	}
	rgID := pyjson.Str(rg.Value("id"))
	if got := pyjson.Str(rg.Value("assignee")); got != "MasterYip" {
		t.Fatalf("groupObject assignee = %q, want MasterYip", got)
	}
	var found *NeedsCard
	if err := st.read(ctx, func(q sqlitedb.Querier) error {
		cards, err := NeedsCards(ctx, q)
		for i := range cards {
			if cards[i].Kind == "review_group" && cards[i].Ref == rgID {
				c := cards[i]
				found = &c
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if found == nil {
		t.Fatalf("review_group card %s not found in NeedsCards", rgID)
	}
	if found.Assignee != "MasterYip" || len(found.Items) == 0 || found.Items[0].Assignee != "MasterYip" {
		t.Fatalf("expected review_group Assignee=MasterYip on card and mark, got %+v", found)
	}
	if len(found.Lines) != 2 {
		t.Fatalf("expected 2 inherited branch lines, got %v", found.Lines)
	}
	if !strings.Contains(found.Excerpt, "Combined delivery summary") {
		t.Fatalf("expected review_group Excerpt from summary, got %q", found.Excerpt)
	}
	// Fallback when members have no assignee: infer from created_by "agent:<user>".
	if got := reviewGroupAssignee(nil, "agent:Alice"); got != "Alice" {
		t.Fatalf("fallback assignee from agent:Alice = %q", got)
	}
	if got := reviewGroupAssignee(nil, "agent:api"); got != "" {
		t.Fatalf("agent:api must not become an assignee, got %q", got)
	}
}

func TestNeedsCardsReviewGroupWriterSession(t *testing.T) {
	st := reviewStore(t)
	ctx := WithActivitySession(context.Background(), func() (string, string) { return "s_rg_creator", "header" })
	u1 := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "RG Member 1", "status", "review",
		"body", "# Result\nok", "review_note", "Check [Result](#result).",
	), "agent:MasterYip")
	u1b := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "RG Member 1b", "status", "review",
		"body", "# Result\nok", "review_note", "Check [Result](#result).",
	), "agent:MasterYip")
	rg, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Session RG",
		"review_note", "Check [M1]("+u1+"#result).",
		"members", []any{u1, u1b},
	), "agent:MasterYip")
	if err != nil {
		t.Fatal(err)
	}
	rgID := pyjson.Str(rg.Value("id"))

	findRG := func() NeedsCard {
		t.Helper()
		var found *NeedsCard
		if err := st.read(context.Background(), func(q sqlitedb.Querier) error {
			cards, rerr := NeedsCards(context.Background(), q)
			for i := range cards {
				if cards[i].Kind == "review_group" && cards[i].Ref == rgID {
					c := cards[i]
					found = &c
				}
			}
			return rerr
		}); err != nil {
			t.Fatal(err)
		}
		if found == nil {
			t.Fatalf("review_group card %s not found", rgID)
		}
		return *found
	}

	c := findRG()
	if len(c.Items) == 0 || c.Items[0].Writer.Session != "s_rg_creator" {
		t.Fatalf("expected review_group Writer.Session=s_rg_creator, got %+v", c.Items)
	}

	// A review.group.reopen activity row (or resubmit) with a newer session updates Writer.Session.
	if err := st.write(context.Background(), func(w *wtx) error {
		return w.log("agent:MasterYip", "review.group.reopen", nil, pyjson.NewObject(
			"review", rgID, "session", "s_rg_reopener",
		))
	}); err != nil {
		t.Fatal(err)
	}
	c2 := findRG()
	if len(c2.Items) == 0 || c2.Items[0].Writer.Session != "s_rg_reopener" {
		t.Fatalf("expected reopened review_group Writer.Session=s_rg_reopener, got %+v", c2.Items)
	}

	// Legacy group without session on review.group.* falls back to member unit's writerNear.
	u2 := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Legacy RG Member", "status", "review",
		"body", "# Result\nok", "review_note", "Check [Result](#result).",
	), "agent:MasterYip")
	u2b := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Legacy RG Member b", "status", "review",
		"body", "# Result\nok", "review_note", "Check [Result](#result).",
	), "agent:MasterYip")
	rgLegacy, err := st.CreateReviewGroup(context.Background(), pyjson.NewObject(
		"title", "Legacy RG",
		"review_note", "Check [M2]("+u2+"#result).",
		"members", []any{u2, u2b},
	), "agent:MasterYip")
	if err != nil {
		t.Fatal(err)
	}
	rgLegacyID := pyjson.Str(rgLegacy.Value("id"))
	// Attach session only to the member unit's activity row (no session on review.group.create).
	if err := st.write(context.Background(), func(w *wtx) error {
		row, err := unitRow(context.Background(), w.q, u2)
		if err != nil {
			return err
		}
		return w.log("agent:MasterYip", "unit.needs", row.Int("id"), pyjson.NewObject(
			"uid", u2, "to", "review", "session", "s_member_fallback",
		))
	}); err != nil {
		t.Fatal(err)
	}
	var legacyCard *NeedsCard
	if err := st.read(context.Background(), func(q sqlitedb.Querier) error {
		cards, rerr := NeedsCards(context.Background(), q)
		for i := range cards {
			if cards[i].Kind == "review_group" && cards[i].Ref == rgLegacyID {
				c := cards[i]
				legacyCard = &c
			}
		}
		return rerr
	}); err != nil {
		t.Fatal(err)
	}
	if legacyCard == nil || len(legacyCard.Items) == 0 || legacyCard.Items[0].Writer.Session != "s_member_fallback" {
		t.Fatalf("expected legacy review_group Writer.Session=s_member_fallback, got %+v", legacyCard)
	}
}
