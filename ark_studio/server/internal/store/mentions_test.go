// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"reflect"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

func TestParseMentions(t *testing.T) {
	cases := map[string][]string{
		"@ana please check":                       {"ana"},
		"thanks @Bob.":                            {"Bob"},
		"cc @ana, @bob and @ANA again":            {"ana", "bob"},
		"mail ana@example.com":                    nil,
		"code `@ana` and\n```\n@bob\n```\n@carol": {"carol"},
		"(@dave) [@eve]":                          {"dave", "eve"},
		"@":                                       nil,
		"@first.last-2 ok":                        {"first.last-2"},
	}
	for body, want := range cases {
		if got := ParseMentions(body); !reflect.DeepEqual(got, want) {
			t.Errorf("ParseMentions(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestReplyKeys(t *testing.T) {
	for key, want := range map[string]bool{
		"c:12": true, "m:12": true, "rgm:12": true, "am:5": true,
		"m:": false, "rgm:": false, "x:12": false, "m:1a": false, "rgm:1a": false,
	} {
		if IsReplyKey(key) != want || ValidNeedsKey(key) != want {
			t.Errorf("%s: %v", key, !want)
		}
	}
}

// T-0366 / T-0997: review group comments land on members[0] in unit_comments
// with review_group_id set, emit comment.create carrying review + author +
// review group owner Writers, surface in ReplyCards ("m:<id>"), and drop once
// answered in the same review group thread (even without reply_to).
func TestReviewGroupMentionsAndWriters(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	sessCtx := WithActivitySession(ctx, func() (string, string) { return "s_20261206120000abcdef", "header" })
	u1, err := st.CreateUnit(sessCtx, pyjson.NewObject("type", "task", "title", "Unit 1", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateUnit(sessCtx, pyjson.NewObject("type", "task", "title", "Unit 2", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	rg, err := st.CreateReviewGroup(sessCtx, pyjson.NewObject(
		"title", "Delivery Batch",
		"summary", "Two units",
		"review_note", "See [Summary](#summary)",
		"members", []any{u1.Value("uid"), u2.Value("uid")},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(rg.Value("id"))
	u1UID := pyjson.Str(u1.Value("uid"))
	_, top, err := st.ActivityHead(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.AddReviewGroupComment(ctx, ref, "@bob please double-check this bundle", "alice", "human:alice"); err != nil {
		t.Fatal(err)
	}

	// 1. UpdatesSince emits a single comment.create on members[0] carrying review + author + owner Writers.
	batch, err := st.UpdatesSince(ctx, top, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Rows) != 1 || batch.Rows[0].Action != "comment.create" {
		t.Fatalf("expected 1 comment.create row, got %+v", batch.Rows)
	}
	row := batch.Rows[0]
	if row.UID != u1UID {
		t.Fatalf("expected comment landed on members[0]=%s, got %s", u1UID, row.UID)
	}
	if pyjson.Str(row.Detail.Value("review")) != ref {
		t.Fatalf("expected review=%s in comment.create detail, got %v", ref, row.Detail.Value("review"))
	}
	if pyjson.Str(row.Detail.Value("author")) != "alice" {
		t.Fatalf("expected author=alice in comment.create detail, got %v", row.Detail.Value("author"))
	}
	if row.Writers == nil || row.Writers.Review.Session != "s_20261206120000abcdef" {
		t.Fatalf("expected review group owner session on UpdateRow.Writers, got %+v", row.Writers)
	}

	// 2. ReplyCards surfaces the @bob mention on members[0] with key "m:<id>".
	readReplies := func() []ReplyCard {
		var out []ReplyCard
		if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
			var rerr error
			out, rerr = ReplyCards(ctx, q)
			return rerr
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	cards := readReplies()
	bobCards := RepliesTo(cards, "bob", NeedsSeen{})
	if len(bobCards) != 1 {
		t.Fatalf("expected 1 review group mention card for bob, got %+v", bobCards)
	}
	c := bobCards[0]
	if !c.Mention || c.UID != u1UID || c.Type != "task" || !IsReplyKey(c.Key()) || c.Key()[:2] != "m:" {
		t.Fatalf("unexpected RG mention card: %+v key=%q", c, c.Key())
	}

	// 3. Once bob replies flat in the same review group (no reply_to), the mention card drops.
	if _, err := st.AddReviewGroupComment(ctx, ref, "Checked, looks good!", "bob", "human:bob"); err != nil {
		t.Fatal(err)
	}
	if after := RepliesTo(readReplies(), "bob", NeedsSeen{}); len(after) != 0 {
		t.Fatalf("answered RG mention should drop for bob, got %+v", after)
	}
}
