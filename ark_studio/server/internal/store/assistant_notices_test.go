// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

func TestAssistantOwner(t *testing.T) {
	for actor, want := range map[string]string{
		"assistant:owner": "owner", "assistant:schedule:s1": "", "assistant:": "", "owner": "", "agent:owner": "", "human:owner": "",
	} {
		if got := AssistantOwner(actor); got != want {
			t.Errorf("AssistantOwner(%q) = %q, want %q", actor, got, want)
		}
	}
}

// T-0717: what the person's own Assistant decided or accepted stays in Needs
// you as an unread notice, and leaves it once the unit waits for them again.
func TestAssistantActionsNotifyTheirOwner(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)
	const bot = "assistant:owner"
	notices := func(user string) map[string]ReplyCard {
		t.Helper()
		var cards []ReplyCard
		if err := st.DB.Read(ctx, func(q sqlitedb.Querier) (err error) {
			cards, err = ReplyCards(ctx, q)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		out := map[string]ReplyCard{}
		for _, c := range RepliesTo(cards, user, NeedsSeen{}) {
			if _, dup := out[c.UID]; dup {
				t.Fatalf("two notices on %s for %s", c.UID, user)
			}
			out[c.UID] = c
		}
		return out
	}
	create := func(typ, status, kind string) string {
		t.Helper()
		data := pyjson.NewObject("type", typ, "title", typ, "body", "text", "status", status, "assignee", "owner")
		if status == "review" {
			data.Set("review_note", "Check [T-0001](T-0001): the whole text is new.")
		}
		if kind != "" {
			data.Set("review_kind", kind)
		}
		u, err := st.CreateUnit(ctx, data, "agent:coder", Who{})
		if err != nil {
			t.Fatal(err)
		}
		return pyjson.Str(u.Value("uid"))
	}
	act := func(uid, kind, body, status string) {
		t.Helper()
		if _, err := st.AddComment(ctx, uid, body, kind, nil, bot, bot); err != nil {
			t.Fatal(err)
		}
		if _, err := st.UpdateUnit(ctx, uid, pyjson.NewObject("status", status), bot, Who{}); err != nil {
			t.Fatal(err)
		}
	}
	decision, plan := create("decision", "open", ""), create("task", "review", "approval")
	act(decision, "decided", "Option A", "done")
	act(plan, "accepted", "Fine", "active")

	got := notices("owner")
	if len(got) != 2 || got[decision].Action != "decided" || got[plan].Action != "accepted" ||
		got[plan].ReviewKind != ReviewKindApproval || got[decision].ReviewKind != "" || got[decision].Author != bot || got[decision].Body != "Option A" {
		t.Fatalf("want one notice per item, got %+v", got)
	}
	if other := notices("ana"); len(other) != 0 {
		t.Fatalf("the notices are the owner's only, ana got %+v", other)
	}

	// A review group the Assistant accepted: per T-0997 a non-empty acceptance
	// note lands on members[0] as a persisted accepted comment (NoComment=false),
	// while remaining members still get a status-only notice (NoComment=true).
	member, other := create("artifact", "review", ""), create("artifact", "review", "")
	g, err := st.CreateReviewGroup(ctx, pyjson.NewObject("title", "Delivery", "members", []any{member, other}), "human:owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DecideReviewGroup(ctx, pyjson.Str(g.Value("id")), pyjson.NewObject("action", "accept", "note", "ok"), bot, bot, Who{}); err != nil {
		t.Fatal(err)
	}
	if c := notices("owner")[member]; c.Action != "accepted" || c.ReviewKind != ReviewKindAcceptance || c.NoComment || c.Body != "ok" || c.Author != bot {
		t.Fatalf("want persisted accepted-comment notice on members[0], got %+v", c)
	}
	if c := notices("owner")[other]; c.Action != "accepted" || c.ReviewKind != ReviewKindAcceptance || !c.NoComment || c.Author != bot {
		t.Fatalf("want a status-only notice for remaining group member, got %+v", c)
	}

	// Undone: the decision is open again, so it is in Needs you itself.
	if _, err := st.UpdateUnit(ctx, decision, pyjson.NewObject("status", "open"), "human:owner", Who{}); err != nil {
		t.Fatal(err)
	}
	if _, still := notices("owner")[decision]; still {
		t.Fatal("the notice of an undone decision must go")
	}

	// Actions from before this version are not announced.
	if err := st.DB.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, "UPDATE unit_comments SET created_at='2026-12-16T10:00:00+00:00' WHERE kind='accepted'")
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, old := notices("owner")[plan]; old {
		t.Fatal("an old Assistant action must not be announced")
	}
}
