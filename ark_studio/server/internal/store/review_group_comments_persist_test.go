// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

// T-0997: Review group comments and non-empty acceptance notes persist on
// members[0] in unit_comments with review_group_id so they survive group
// closure, remain searchable, support resolve/reopen, and migrate legacy
// pre-upgrade review_group_comments rows without data loss.
func TestReviewGroupCommentsPersistOnFirstMember(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	// Agent session A creates u1 & u2; agent session B (never touched u1/u2)
	// submits the review group to verify owner-routing fallback to group creator.
	sessA := WithActivitySession(ctx, func() (string, string) { return "s_20261226010000aaaaaa", "header" })
	sessB := WithActivitySession(ctx, func() (string, string) { return "s_20261226010000bbbbbb", "header" })

	u1, err := st.CreateUnit(sessA, pyjson.NewObject("type", "task", "title", "First Member Task", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateUnit(sessA, pyjson.NewObject("type", "artifact", "title", "Second Member Artifact", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u1UID := pyjson.Str(u1.Value("uid"))
	u2UID := pyjson.Str(u2.Value("uid"))

	rg, err := st.CreateReviewGroup(sessB, pyjson.NewObject(
		"title", "T-0997 Delivery Group",
		"summary", "Two deliverables",
		"review_note", "Verify [Summary](#summary)",
		"members", []any{u1UID, u2UID},
	), "agent:bob")
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(rg.Value("id"))

	_, top, err := st.ActivityHead(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Human posts a comment on RG-1 -> persisted on u1 (members[0]) with review_group_id=RG-1.
	afterCmt, err := st.AddReviewGroupComment(ctx, ref, "Please archive hyperparam gamma=0.97", "masteryip", "human:masteryip")
	if err != nil {
		t.Fatal(err)
	}
	rgComments, _ := afterCmt.Value("comments").([]any)
	if len(rgComments) != 1 {
		t.Fatalf("expected 1 comment on review group, got %d", len(rgComments))
	}
	cid := rgComments[0].(*pyjson.Object).Value("id").(int64)
	if got := pyjson.Str(rgComments[0].(*pyjson.Object).Value("review_group_id")); got != ref {
		t.Fatalf("group comment review_group_id = %q, want %q", got, ref)
	}

	// Single comment.create activity row routed to sessB (group submitter).
	batch, err := st.UpdatesSince(ctx, top, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Rows) != 1 || batch.Rows[0].Action != "comment.create" {
		t.Fatalf("expected exactly 1 comment.create activity row, got %+v", batch.Rows)
	}
	if batch.Rows[0].Writers == nil || batch.Rows[0].Writers.Review.Session != "s_20261226010000bbbbbb" {
		t.Fatalf("expected review group submitter sessB on Writers.Review, got %+v", batch.Rows[0].Writers)
	}

	// 2. Agent replies and resolves the human comment via review group endpoints.
	if _, err := st.AddReviewGroupComment(sessB, ref, "Recorded gamma=0.97 in section 2.", "", "agent:bob"); err != nil {
		t.Fatal(err)
	}
	resolvedRG, err := st.ResolveReviewGroupComment(ctx, ref, cid, true, "human:masteryip")
	if err != nil {
		t.Fatal(err)
	}
	if resolvedRG.Value("comments_open").(int64) != 0 {
		t.Fatalf("expected comments_open=0 after resolve, got %v", resolvedRG.Value("comments_open"))
	}

	// 3. Accept the review group with a non-empty note -> group closes, comments + accept note survive on u1.
	_, beforeAccept, err := st.ActivityHead(ctx)
	if err != nil {
		t.Fatal(err)
	}
	decided, err := st.DecideReviewGroup(ctx, ref, pyjson.NewObject(
		"action", "accept",
		"note", "Ship it to production cluster",
	), "masteryip", "human:masteryip", Who{})
	if err != nil {
		t.Fatal(err)
	}
	if decided.Value("closed") != true {
		t.Fatalf("expected group closed on accept, got %v", decided)
	}
	// Verify DecideReviewGroup did NOT emit an extra comment.create row (avoids double wakeup).
	acceptBatch, err := st.UpdatesSince(ctx, beforeAccept, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range acceptBatch.Rows {
		if r.Action == "comment.create" {
			t.Fatalf("DecideReviewGroup accept should not emit duplicate comment.create row: %+v", r)
		}
	}

	// 4. u1 (members[0]) permanently holds all 3 comments (human comment, agent reply, accept note); u2 has 0.
	u1Comments, err := st.Comments(ctx, u1UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(u1Comments) != 3 {
		t.Fatalf("expected 3 persisted comments on members[0] (%s), got %d: %v", u1UID, len(u1Comments), u1Comments)
	}
	var sawHuman, sawAgent, sawAccepted bool
	for _, raw := range u1Comments {
		c := raw.(*pyjson.Object)
		if pyjson.Str(c.Value("review_group_id")) != ref {
			t.Fatalf("expected review_group_id=%s on comment %v", ref, c)
		}
		body := pyjson.Str(c.Value("body"))
		switch pyjson.Str(c.Value("kind")) {
		case "comment":
			if strings.Contains(body, "gamma=0.97") && c.Value("resolved") == true {
				sawHuman = true
			}
		case "agent_reply":
			if strings.Contains(body, "Recorded gamma=0.97") {
				sawAgent = true
			}
		case "accepted":
			if body == "Ship it to production cluster" {
				sawAccepted = true
			}
		}
	}
	if !sawHuman || !sawAgent || !sawAccepted {
		t.Fatalf("missing persisted comments on u1: human=%v agent=%v accepted=%v (%v)", sawHuman, sawAgent, sawAccepted, u1Comments)
	}
	u2Comments, err := st.Comments(ctx, u2UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(u2Comments) != 0 {
		t.Fatalf("expected 0 comments on members[1], got %d", len(u2Comments))
	}
}

// T-0997 upgrade safety: legacy rows sitting in review_group_comments from
// before the upgrade are read alongside new comments, still surface rgm:<id>
// mentions while open, and migrate losslessly onto members[0] on closeGroup().
func TestReviewGroupLegacyCommentsMigratedOnClose(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	u1, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "Legacy M0", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateUnit(ctx, pyjson.NewObject("type", "artifact", "title", "Legacy M1", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u1UID := pyjson.Str(u1.Value("uid"))
	rg, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Legacy Group",
		"summary", "Pre-upgrade comments",
		"review_note", "Check [Summary](#summary)",
		"members", []any{u1UID, pyjson.Str(u2.Value("uid"))},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(rg.Value("id"))
	gid, err := parseGroupRef(ref)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a pre-upgrade row directly in review_group_comments.
	if err := st.DB.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, `INSERT INTO review_group_comments(group_id,round,author,kind,body,created_at,resolved_at,resolved_by)
            VALUES(?,?,?,?,?,?,?,?)`, gid, 1, "alice", "comment", "Legacy discussion note pre-upgrade", "2026-12-25T10:00:00+00:00", "2026-12-25T10:05:00+00:00", "human:alice")
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Visible on open group read.
	loaded, err := st.ReviewGroup(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if cmts, _ := loaded.Value("comments").([]any); len(cmts) != 1 {
		t.Fatalf("expected 1 legacy comment on open group, got %v", cmts)
	}

	// Accepting closes the group and migrates the legacy comment onto u1.
	if _, err := st.DecideReviewGroup(ctx, ref, pyjson.NewObject("action", "accept"), "alice", "human:alice", Who{}); err != nil {
		t.Fatal(err)
	}
	u1Comments, err := st.Comments(ctx, u1UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(u1Comments) != 1 {
		t.Fatalf("expected 1 migrated comment on u1 after close, got %v", u1Comments)
	}
	c := u1Comments[0].(*pyjson.Object)
	if pyjson.Str(c.Value("body")) != "Legacy discussion note pre-upgrade" || c.Value("resolved") != true || pyjson.Str(c.Value("review_group_id")) != ref {
		t.Fatalf("unexpected migrated comment: %v", c)
	}
}

// T-1004 / F-0313 P2-1: real SQL failures when querying unit_comments for
// review groups must propagate as errors instead of being silently swallowed
// as 0 comments across ReviewGroup, ReviewGroupsSummary, and NeedsCards.
func TestReviewGroupCommentQueryErrorsPropagate(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	if !isMissingReviewGroupColErr(storeErr("no such column: review_group_id")) {
		t.Fatal("expected missing review_group_id column error to be recognized")
	}
	if isMissingReviewGroupColErr(storeErr("database is locked")) || isMissingReviewGroupColErr(storeErr("no such table: unit_comments")) {
		t.Fatal("real SQL errors must NOT be classified as missing-column fallback")
	}

	u1, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "Err M0", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateUnit(ctx, pyjson.NewObject("type", "artifact", "title", "Err M1", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	rg, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Error Propagation Group",
		"summary", "Verify SQL errors propagate",
		"review_note", "Check [Summary](#summary)",
		"members", []any{pyjson.Str(u1.Value("uid")), pyjson.Str(u2.Value("uid"))},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(rg.Value("id"))

	// Drop unit_comments to force a genuine SQL query failure on all three paths.
	if err := st.DB.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, "DROP TABLE unit_comments")
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := st.ReviewGroup(ctx, ref); err == nil {
		t.Fatal("ReviewGroup() silently swallowed unit_comments SQL error")
	}
	if _, err := st.ReviewGroupsQuery(ctx, ReviewGroupsOptions{Slim: true}); err == nil {
		t.Fatal("ReviewGroupsQuery(Slim: true) silently swallowed unit_comments SQL error")
	}
	if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
		_, rerr := NeedsCards(ctx, q)
		return rerr
	}); err == nil {
		t.Fatal("NeedsCards() silently swallowed unit_comments SQL error")
	}
	// Also exercise withCardDetails' review-group unit_comments query directly
	// (with empty member ids so commentCounts is bypassed).
	if err := st.DB.Read(ctx, func(q sqlitedb.Querier) error {
		_, rerr := withCardDetails(ctx, q, []NeedsCard{{Kind: "review_group", Ref: ref}}, nil, nil, nil, nil)
		return rerr
	}); err == nil {
		t.Fatal("withCardDetails() silently swallowed review-group unit_comments SQL error")
	}
}

// T-1023: Replies created via AddComment(..., reply_to=<rg-comment>) must
// inherit the parent's review_group_id so they appear in the review-group
// popup, AND loadGroupComments / ReviewGroupsQuery must include pre-fix
// descendant reply rows whose review_group_id is NULL.
func TestReviewGroupRepliesInheritIDAndLoadLegacyNullReplies(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	u1, err := st.CreateUnit(ctx, pyjson.NewObject("type", "task", "title", "RG Reply M0", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := st.CreateUnit(ctx, pyjson.NewObject("type", "artifact", "title", "RG Reply M1", "body", "## Summary\nok"), "agent:alice", Who{})
	if err != nil {
		t.Fatal(err)
	}
	u1UID := pyjson.Str(u1.Value("uid"))
	rg, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "T-1023 Reply Thread Group",
		"summary", "Verify replies appear in review-group modal",
		"review_note", "Check [Summary](#summary)",
		"members", []any{u1UID, pyjson.Str(u2.Value("uid"))},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(rg.Value("id"))

	// Human posts review-group comment on RG-x (persisted on u1 with review_group_id=ref).
	afterCmt, err := st.AddReviewGroupComment(ctx, ref, "Auto-dismiss on blur please", "masteryip", "human:masteryip")
	if err != nil {
		t.Fatal(err)
	}
	rootID := afterCmt.Value("comments").([]any)[0].(*pyjson.Object).Value("id").(int64)

	// 1. Agent replies via unit AddComment(..., reply_to=rootID): MUST inherit review_group_id.
	agentReply, err := st.AddComment(ctx, u1UID, "Done in 1e5c3cce", "agent_reply", rootID, "", "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	replyID := agentReply.Value("id").(int64)
	if got := pyjson.Str(agentReply.Value("review_group_id")); got != ref {
		t.Fatalf("agent reply review_group_id = %q, want %q", got, ref)
	}

	// 2. Human replies to the agent reply (depth 2): MUST also inherit review_group_id.
	humanFollowUp, err := st.AddComment(ctx, u1UID, "Looks good, thanks!", "comment", replyID, "masteryip", "human:masteryip")
	if err != nil {
		t.Fatal(err)
	}
	if got := pyjson.Str(humanFollowUp.Value("review_group_id")); got != ref {
		t.Fatalf("nested human reply review_group_id = %q, want %q", got, ref)
	}

	// 3. Simulate pre-fix historical rows with review_group_id = NULL at depth 1 and depth 2.
	var legacyR1, legacyR2 int64
	if err := st.DB.Write(ctx, func(q sqlitedb.Querier) error {
		u1ID := u1.Value("id").(int64)
		res1, err := q.ExecContext(ctx, `INSERT INTO unit_comments(unit_id,author,kind,body,created_at,reply_to,review_group_id)
			VALUES(?,?,?,?,?,?,NULL)`, u1ID, "agent:alice", "agent_reply", "legacy reply 1", "2026-12-26T13:50:00+00:00", rootID)
		if err != nil {
			return err
		}
		legacyR1, _ = res1.LastInsertId()
		res2, err := q.ExecContext(ctx, `INSERT INTO unit_comments(unit_id,author,kind,body,created_at,reply_to,review_group_id)
			VALUES(?,?,?,?,?,?,NULL)`, u1ID, "masteryip", "comment", "legacy nested human reply", "2026-12-26T13:51:00+00:00", legacyR1)
		if err != nil {
			return err
		}
		legacyR2, _ = res2.LastInsertId()
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}

	// ReviewGroup must return root + inherited replies + both legacy NULL-rg replies (5 total).
	gotRG, err := st.ReviewGroup(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	comments, _ := gotRG.Value("comments").([]any)
	seen := map[int64]bool{}
	for _, item := range comments {
		seen[item.(*pyjson.Object).Value("id").(int64)] = true
	}
	for _, want := range []int64{rootID, replyID, humanFollowUp.Value("id").(int64), legacyR1, legacyR2} {
		if !seen[want] {
			t.Fatalf("ReviewGroup(%s) missing comment %d in thread: %v", ref, want, comments)
		}
	}
	if len(comments) != 5 {
		t.Fatalf("ReviewGroup(%s) expected 5 thread comments, got %d", ref, len(comments))
	}
	// open count excludes the 2 agent_reply rows -> 3 open human comments (root + followUp + legacyR2).
	if gotOpen := gotRG.Value("comments_open").(int64); gotOpen != 3 {
		t.Fatalf("ReviewGroup(%s) comments_open = %d, want 3", ref, gotOpen)
	}
	slim, err := st.ReviewGroupsQuery(ctx, ReviewGroupsOptions{Slim: true})
	if err != nil {
		t.Fatal(err)
	}
	foundSlim := false
	for _, item := range slim.Groups {
		g := item.(*pyjson.Object)
		if pyjson.Str(g.Value("id")) == ref {
			foundSlim = true
			if got := g.Value("comments_open").(int64); got != 3 {
				t.Fatalf("ReviewGroupsQuery slim comments_open = %d, want 3", got)
			}
		}
	}
	if !foundSlim {
		t.Fatalf("ReviewGroupsQuery slim missing %s", ref)
	}
}

// T-1049: Sending back multiple members of a review group must persist only ONE
// sent_back comment — on the first sent-back member in position order — tagged
// with review_group_id so replies inherit it without fanning out duplicates.
func TestReviewGroupSendBackPersistsSingleCommentWithGroupID(t *testing.T) {
	ctx := context.Background()
	st := chatStore(t)

	mk := func(title string) string {
		u, err := st.CreateUnit(ctx, pyjson.NewObject(
			"type", "artifact", "title", title, "body", "## Summary\nok",
			"status", "review", "review_note", "Check [Summary](#summary)",
		), "agent:alice", Who{})
		if err != nil {
			t.Fatal(err)
		}
		return pyjson.Str(u.Value("uid"))
	}
	u1, u2, u3 := mk("M0"), mk("M1"), mk("M2")

	// 1. Full-group send_back: comment lands ONLY on u1 (members[0]) with review_group_id.
	rg1, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Full Send Back", "summary", "3 members",
		"review_note", "Check [Summary](#summary)", "members", []any{u1, u2, u3},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	ref1 := pyjson.Str(rg1.Value("id"))
	if _, err := st.DecideReviewGroup(ctx, ref1, pyjson.NewObject(
		"action", "send_back", "note", "stale draft",
	), "masteryip", "human:masteryip", Who{}); err != nil {
		t.Fatal(err)
	}
	c1, err := st.Comments(ctx, u1)
	if err != nil || len(c1) != 1 {
		t.Fatalf("u1 expected 1 sent_back comment, got %v (err=%v)", c1, err)
	}
	root := c1[0].(*pyjson.Object)
	if pyjson.Str(root.Value("kind")) != "sent_back" || pyjson.Str(root.Value("review_group_id")) != ref1 {
		t.Fatalf("unexpected u1 sent_back comment: %v", root)
	}
	for _, uid := range []string{u2, u3} {
		cm, err := st.Comments(ctx, uid)
		if err != nil || len(cm) != 0 {
			t.Fatalf("%s expected 0 duplicate sent_back comments, got %v (err=%v)", uid, cm, err)
		}
		uu, err := st.GetUnit(ctx, uid)
		if err != nil || pyjson.Str(uu.Value("status")) != "active" {
			t.Fatalf("%s expected status active after send_back, got %v (err=%v)", uid, uu.Value("status"), err)
		}
	}
	// Reply to the single sent_back comment inherits review_group_id.
	reply, err := st.AddComment(ctx, u1, "Replaced with RG-2", "agent_reply", root.Value("id").(int64), "", "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	if got := pyjson.Str(reply.Value("review_group_id")); got != ref1 {
		t.Fatalf("reply review_group_id = %q, want %q", got, ref1)
	}

	// 2. Partial send_back (u5 accepted, u6 & u7 sent back): single sent_back comment lands on u6 (first sent-back member).
	u5, u6, u7 := mk("P0"), mk("P1"), mk("P2")
	rg2, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Partial Send Back", "summary", "3 members",
		"review_note", "Check [Summary](#summary)", "members", []any{u5, u6, u7},
	), "agent:alice")
	if err != nil {
		t.Fatal(err)
	}
	ref2 := pyjson.Str(rg2.Value("id"))
	if _, err := st.DecideReviewGroup(ctx, ref2, pyjson.NewObject(
		"action", "send_back", "note", "fix charts",
		"members", pyjson.NewObject(u5, "accept"),
	), "masteryip", "human:masteryip", Who{}); err != nil {
		t.Fatal(err)
	}
	c5, _ := st.Comments(ctx, u5)
	c6, _ := st.Comments(ctx, u6)
	c7, _ := st.Comments(ctx, u7)
	if len(c5) != 1 || pyjson.Str(c5[0].(*pyjson.Object).Value("kind")) != "accepted" {
		t.Fatalf("u5 (accepted members[0]) expected 1 accepted note and 0 sent_back comments, got %v", c5)
	}
	if len(c6) != 1 || pyjson.Str(c6[0].(*pyjson.Object).Value("kind")) != "sent_back" || pyjson.Str(c6[0].(*pyjson.Object).Value("review_group_id")) != ref2 {
		t.Fatalf("u6 expected 1 sent_back comment with %s, got %v", ref2, c6)
	}
	if len(c7) != 0 {
		t.Fatalf("u7 expected 0 duplicate sent_back comments, got %v", c7)
	}
}
