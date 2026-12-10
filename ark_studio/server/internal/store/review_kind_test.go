// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

// Dual-stage review (T-0228 / T-0229): distinguish plan approval
// (review_kind: "approval", accept -> active, send_back -> open) from
// delivery acceptance (review_kind: "acceptance", default, accept -> done,
// send_back -> active), both inside the unified review queue.

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/sqlitedb"
)

func TestReviewKindSingleUnitLifecycle(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	agent := "agent:local/planner"
	human := "human:ui"

	// Validation: invalid review_kind rejected.
	if _, err := st.CreateUnit(ctx, pyjson.NewObject(
		"type", "task", "title", "Bad kind", "status", "review",
		"review_kind", "invalid", "review_note", "Check the plan scope.",
	), agent, Who{}); err == nil || !strings.Contains(err.Error(), "review_kind") {
		t.Fatalf("expected invalid review_kind error, got %v", err)
	}

	// Validation: review_kind without status review rejected.
	tOpen := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Plan task", "body", "# Plan\nstep 1"), agent)
	if _, err := st.UpdateUnit(ctx, tOpen, pyjson.NewObject("review_kind", "approval"), agent, Who{}); err == nil ||
		!strings.Contains(err.Error(), "needs status review") {
		t.Fatalf("expected review_kind requires review error, got %v", err)
	}

	// Stage 1: Submit plan for approval.
	patch(t, st, tOpen, pyjson.NewObject(
		"status", "review",
		"review_kind", "approval",
		"review_note", "Approve [Plan](#plan) before starting implementation.",
	), agent)

	u, err := st.GetUnit(ctx, tOpen)
	if err != nil {
		t.Fatal(err)
	}
	if u.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("GetUnit review_kind = %v, want approval", u.Value("review_kind"))
	}
	it := needsItem(t, st, tOpen)
	if it == nil || it.Value("kind") != "review" || it.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("needsItem approval = %v", it)
	}
	info, err := st.ReviewInfo(ctx, tOpen)
	if err != nil {
		t.Fatal(err)
	}
	if info.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("ReviewInfo review_kind = %v", info.Value("review_kind"))
	}

	// Human approves plan -> active.
	patch(t, st, tOpen, pyjson.NewObject("status", "active"), human)
	u, _ = st.GetUnit(ctx, tOpen)
	if u.Value("status") != "active" {
		t.Fatalf("after approval status = %v, want active", u.Value("status"))
	}
	if _, has := u.Get("review_kind"); has {
		t.Fatalf("active unit should not carry review_kind, got %v", u.Value("review_kind"))
	}
	assertUnitNeedsTag(t, u, "accepted")
	info, err = st.ReviewInfo(ctx, tOpen)
	if err != nil {
		t.Fatal(err)
	}
	assertLastRoundOutcome(t, info, ReviewKindApproval, "accepted")

	// Stage 2: Submit delivery for acceptance (default when omitted).
	patch(t, st, tOpen, pyjson.NewObject(
		"status", "review",
		"body", "# Plan\nstep 1\n\n# Delivery\nimplemented and tested",
		"review_note", "Verify [Delivery](#delivery) results.",
	), agent)
	it = needsItem(t, st, tOpen)
	if it == nil || it.Value("review_round") != int64(2) || it.Value("review_kind") != ReviewKindAcceptance {
		t.Fatalf("round 2 default acceptance: %v", it)
	}
	if prev, _ := it.Value("review_prev").(*pyjson.Object); prev == nil || prev.Value("outcome") != "accepted" || prev.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("round 2 review_prev = %v, want approval/accepted", it.Value("review_prev"))
	}

	// Can also flip review_kind while already in review.
	patch(t, st, tOpen, pyjson.NewObject("review_kind", "approval"), agent)
	if it = needsItem(t, st, tOpen); it.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("updated review_kind = %v, want approval", it.Value("review_kind"))
	}
	patch(t, st, tOpen, pyjson.NewObject("review_kind", "acceptance"), agent)
	if it = needsItem(t, st, tOpen); it.Value("review_kind") != ReviewKindAcceptance {
		t.Fatalf("restored review_kind = %v, want acceptance", it.Value("review_kind"))
	}

	// Human accepts delivery -> done.
	patch(t, st, tOpen, pyjson.NewObject("status", "done"), human)
	u, _ = st.GetUnit(ctx, tOpen)
	if u.Value("status") != "done" {
		t.Fatalf("after acceptance status = %v, want done", u.Value("status"))
	}

	// CreateUnit directly in review with review_kind: approval.
	tDirect := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Direct approval task", "status", "review",
		"review_kind", "approval", "body", "# Scope\nproposal",
		"review_note", "Approve [Scope](#scope).",
	), agent)
	if it = needsItem(t, st, tDirect); it == nil || it.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("direct create approval: %v", it)
	}
}

func TestReviewKindGroupApprovalAndAcceptance(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	agent := "agent:local/planner"
	human := "human:ui"

	// Create two planned tasks (one in review, one open) for an approval group.
	t1 := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Subtask 1", "status", "review",
		"review_kind", "approval", "body", "# Design\ndesign 1", "review_note", "Check [Design](#design)."), agent)
	t2 := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Subtask 2", "status", "open",
		"body", "# Design\ndesign 2"), agent)

	g, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Plan approval batch",
		"review_kind", "approval",
		"review_note", "Review [Subtask 1]("+t1+"#design) and [Subtask 2]("+t2+"#design).",
		"members", []any{t1, t2},
	), agent)
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(g.Value("id"))
	if g.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("group review_kind = %v, want approval", g.Value("review_kind"))
	}
	if it := needsItem(t, st, ref); it == nil || it.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("needsItem group = %v", it)
	}

	// Send back t1 while approving t2: t1 -> open, t2 -> active!
	out, err := st.DecideReviewGroup(ctx, ref, pyjson.NewObject(
		"action", "accept",
		"note", "Clarify subtask 1 scope before starting.",
		"members", pyjson.NewObject(t1, "send_back"),
	), "owner", human, Who{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Value("status") != "sent-back" || out.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("after partial send_back: %v", out)
	}
	u1, _ := st.GetUnit(ctx, t1)
	u2, _ := st.GetUnit(ctx, t2)
	if u1.Value("status") != "open" {
		t.Fatalf("sent-back approval member t1 status = %v, want open", u1.Value("status"))
	}
	if u2.Value("status") != "active" {
		t.Fatalf("approved open member t2 status = %v, want active", u2.Value("status"))
	}

	// Agent revises t1 back to review and resubmits the approval group.
	patch(t, st, t1, pyjson.NewObject("status", "review", "review_kind", "approval",
		"review_note", "Updated [Design](#design) scope."), agent)
	if _, err := st.UpdateReviewGroup(ctx, ref, pyjson.NewObject(
		"status", "review",
		"review_note", "Clarified [Subtask 1]("+t1+"#design) scope.",
	), agent); err != nil {
		t.Fatal(err)
	}

	// Approve remaining member -> group closes, t1 becomes active (NOT done!).
	res, err := st.DecideReviewGroup(ctx, ref, pyjson.NewObject("action", "accept", "note", "Go ahead"), "owner", human, Who{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Value("closed") != true || res.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("closed approval group = %v", res)
	}
	u1, _ = st.GetUnit(ctx, t1)
	if u1.Value("status") != "active" {
		t.Fatalf("approved t1 status = %v, want active", u1.Value("status"))
	}

	// Delivery acceptance group (omitted review_kind defaults to acceptance):
	// accept -> done, send_back -> active.
	patch(t, st, t1, pyjson.NewObject("status", "review", "review_note", "Done [Design](#design)."), agent)
	patch(t, st, t2, pyjson.NewObject("status", "review", "review_note", "Done [Design](#design)."), agent)
	g2, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Delivery acceptance batch",
		"review_note", "Accept [Subtask 1]("+t1+"#design) and [Subtask 2]("+t2+"#design).",
		"members", []any{t1, t2},
	), agent)
	if err != nil {
		t.Fatal(err)
	}
	ref2 := pyjson.Str(g2.Value("id"))
	if g2.Value("review_kind") != ReviewKindAcceptance {
		t.Fatalf("default group review_kind = %v, want acceptance", g2.Value("review_kind"))
	}
	if _, err := st.DecideReviewGroup(ctx, ref2, pyjson.NewObject(
		"action", "accept",
		"note", "t2 needs one more test",
		"members", pyjson.NewObject(t2, "send_back"),
	), "owner", human, Who{}); err != nil {
		t.Fatal(err)
	}
	u1, _ = st.GetUnit(ctx, t1)
	u2, _ = st.GetUnit(ctx, t2)
	if u1.Value("status") != "done" {
		t.Fatalf("accepted delivery t1 status = %v, want done", u1.Value("status"))
	}
	if u2.Value("status") != "active" {
		t.Fatalf("sent-back delivery t2 status = %v, want active", u2.Value("status"))
	}
}

func TestLegacyReviewTablesAutoMigrateKindColumn(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	agent := "agent:local/dev"

	// Simulate pre-T-0228 tables without the `kind` column.
	err := st.write(ctx, func(w *wtx) error {
		stmts := []string{
			`CREATE TABLE review_rounds(
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				unit_id INTEGER NOT NULL REFERENCES units(id) ON DELETE CASCADE,
				round INTEGER NOT NULL,
				opened_at TEXT NOT NULL,
				opened_by TEXT NOT NULL DEFAULT '',
				note TEXT NOT NULL DEFAULT '',
				note_by TEXT NOT NULL DEFAULT '',
				base_kind TEXT NOT NULL DEFAULT 'entered',
				base_at TEXT NOT NULL DEFAULT '',
				base_body TEXT NOT NULL DEFAULT '',
				base_media INTEGER NOT NULL DEFAULT 0,
				closed_at TEXT,
				closed_by TEXT,
				outcome TEXT,
				close_body TEXT,
				close_media INTEGER
			)`,
			`CREATE TABLE review_groups(
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				title TEXT NOT NULL,
				summary TEXT NOT NULL DEFAULT '',
				note TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'review',
				round INTEGER NOT NULL DEFAULT 1,
				created_by TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				opened_at TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				closed_at TEXT,
				closed_by TEXT,
				outcome TEXT
			)`,
		}
		for _, q := range stmts {
			if _, err := w.q.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	uid := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Migrated", "body", "# Plan\nok",
		"status", "review", "review_kind", "approval", "review_note", "Approve [Plan](#plan)."), agent)
	it := needsItem(t, st, uid)
	if it == nil || it.Value("review_kind") != ReviewKindApproval {
		t.Fatalf("migrated unit review_kind = %v", it)
	}

	// Confirm column exists in sqlite pragma.
	var hasKind bool
	if err := st.read(ctx, func(q sqlitedb.Querier) error {
		rows, err := sqlitedb.Query(ctx, q, "PRAGMA table_info(review_groups)")
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Str("name") == "kind" {
				hasKind = true
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !hasKind {
		t.Fatal("review_groups missing migrated kind column")
	}
}

func assertUnitNeedsTag(t *testing.T, u *pyjson.Object, want string) {
	t.Helper()
	var tags []string
	switch raw := u.Value("tags").(type) {
	case []string:
		tags = raw
	case []any:
		for _, item := range raw {
			if s, ok := item.(string); ok {
				tags = append(tags, s)
			}
		}
	}
	got := ""
	for _, s := range tags {
		if strings.HasPrefix(s, "needs:") {
			if got != "" {
				t.Fatalf("multiple needs: tags on unit %v: %v", u.Value("uid"), tags)
			}
			got = strings.TrimPrefix(s, "needs:")
		}
	}
	if got != want {
		t.Fatalf("unit %v needs tag = %q, want %q (tags=%v)", u.Value("uid"), got, want, tags)
	}
}

func assertLastRoundOutcome(t *testing.T, info *pyjson.Object, wantKind, wantOutcome string) {
	t.Helper()
	rounds, _ := info.Value("rounds").([]any)
	if len(rounds) == 0 {
		t.Fatalf("ReviewInfo has no rounds: %v", info)
	}
	last, _ := rounds[len(rounds)-1].(*pyjson.Object)
	if last == nil {
		t.Fatalf("last round not an object: %v", rounds[len(rounds)-1])
	}
	if last.Value("review_kind") != wantKind || last.Value("outcome") != wantOutcome {
		t.Fatalf("last round = (kind=%v, outcome=%v), want (%s, %s)", last.Value("review_kind"), last.Value("outcome"), wantKind, wantOutcome)
	}
}

func assertLastNeedsActivity(t *testing.T, u *pyjson.Object, wantFrom, wantTo string) {
	t.Helper()
	acts, _ := u.Value("activity").([]any)
	for _, a := range acts {
		ao, _ := a.(*pyjson.Object)
		if ao == nil || ao.Value("action") != "unit.needs" {
			continue
		}
		detail, _ := ao.Value("detail").(*pyjson.Object)
		if detail == nil {
			t.Fatalf("unit.needs activity missing detail: %v", ao)
		}
		if detail.Value("from") != wantFrom || detail.Value("to") != wantTo {
			t.Fatalf("latest unit.needs activity = (%v -> %v), want (%s -> %s)", detail.Value("from"), detail.Value("to"), wantFrom, wantTo)
		}
		return
	}
	t.Fatalf("no unit.needs activity found on unit %v", u.Value("uid"))
}

// TestReviewKindTransitionOutcomes covers all 4 dual-stage review transitions
// (approval approve/send-back, acceptance accept/send-back) for unit tags,
// review_rounds history outcome, and unit.needs activity logs (T-0528).
func TestReviewKindTransitionOutcomes(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	agent := "agent:local/dev"
	human := "human:ui"

	cases := []struct {
		name        string
		reviewKind  string
		target      string
		wantOutcome string
	}{
		{"approval_approve", ReviewKindApproval, "active", "accepted"},
		{"approval_send_back", ReviewKindApproval, "open", "sent-back"},
		{"acceptance_accept", ReviewKindAcceptance, "done", "accepted"},
		{"acceptance_send_back", ReviewKindAcceptance, "active", "sent-back"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uid := mkUnit(t, st, pyjson.NewObject(
				"type", "task", "title", tc.name, "status", "review",
				"review_kind", tc.reviewKind, "body", "# Spec\ncontent",
				"review_note", "Inspect [Spec](#spec).",
			), agent)

			patch(t, st, uid, pyjson.NewObject("status", tc.target), human)

			u, err := st.GetUnit(ctx, uid)
			if err != nil {
				t.Fatal(err)
			}
			if u.Value("status") != tc.target {
				t.Fatalf("status = %v, want %s", u.Value("status"), tc.target)
			}
			assertUnitNeedsTag(t, u, tc.wantOutcome)
			assertLastNeedsActivity(t, u, "review", tc.wantOutcome)

			info, err := st.ReviewInfo(ctx, uid)
			if err != nil {
				t.Fatal(err)
			}
			assertLastRoundOutcome(t, info, tc.reviewKind, tc.wantOutcome)
		})
	}

	// Approval group member approved -> active gets needs:accepted and round outcome accepted,
	// while sent-back approval group member -> open gets needs:sent-back and round outcome sent-back.
	tApprove := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Group approve", "status", "review",
		"body", "# Plan\nA", "review_note", "Check [Plan](#plan)."), agent) // default acceptance round overridden by approval group
	tBack := mkUnit(t, st, pyjson.NewObject("type", "task", "title", "Group send back", "status", "review",
		"review_kind", "approval", "body", "# Plan\nB", "review_note", "Check [Plan](#plan)."), agent)
	g, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Approval group outcomes",
		"review_kind", "approval",
		"review_note", "Check [A]("+tApprove+"#plan) and [B]("+tBack+"#plan).",
		"members", []any{tApprove, tBack},
	), agent)
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(g.Value("id"))
	if _, err := st.DecideReviewGroup(ctx, ref, pyjson.NewObject(
		"action", "accept",
		"note", "Fix B scope",
		"members", pyjson.NewObject(tBack, "send_back"),
	), "owner", human, Who{}); err != nil {
		t.Fatal(err)
	}

	uApprove, _ := st.GetUnit(ctx, tApprove)
	assertUnitNeedsTag(t, uApprove, "accepted")
	assertLastNeedsActivity(t, uApprove, "review", "accepted")
	infoApprove, err := st.ReviewInfo(ctx, tApprove)
	if err != nil {
		t.Fatal(err)
	}
	assertLastRoundOutcome(t, infoApprove, ReviewKindApproval, "accepted")

	uBack, _ := st.GetUnit(ctx, tBack)
	assertUnitNeedsTag(t, uBack, "sent-back")
	assertLastNeedsActivity(t, uBack, "review", "sent-back")
	infoBack, err := st.ReviewInfo(ctx, tBack)
	if err != nil {
		t.Fatal(err)
	}
	assertLastRoundOutcome(t, infoBack, ReviewKindApproval, "sent-back")
}

func TestReviewGroupAcceptanceSendBackOnApprovalRound(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	agent := "agent:local/planner"
	human := "human:ui"

	// A unit waiting in an approval round, decided inside an acceptance group.
	u := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Plan awaiting approval", "status", "review",
		"review_kind", "approval", "body", "# Plan\nstep 1",
		"review_note", "Approve [Plan](#plan).",
	), agent)
	u2 := mkUnit(t, st, pyjson.NewObject(
		"type", "task", "title", "Second plan awaiting approval", "status", "review",
		"review_kind", "approval", "body", "# Plan\nstep 1",
		"review_note", "Approve [Plan](#plan).",
	), agent)
	g, err := st.CreateReviewGroup(ctx, pyjson.NewObject(
		"title", "Acceptance delivery sent back",
		"review_note", "Check [Plan]("+u+"#plan) and [Plan]("+u2+"#plan).",
		"members", []any{u, u2},
	), agent)
	if err != nil {
		t.Fatal(err)
	}
	ref := pyjson.Str(g.Value("id"))
	if g.Value("review_kind") != ReviewKindAcceptance {
		t.Fatalf("group kind = %v, want acceptance", g.Value("review_kind"))
	}
	if _, err := st.DecideReviewGroup(ctx, ref, pyjson.NewObject(
		"action", "accept", "note", "needs one more test",
		"members", pyjson.NewObject(u, "send_back", u2, "accept"),
	), "owner", human, Who{}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetUnit(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if got.Value("status") != "active" {
		t.Fatalf("sent-back unit status = %v, want active", got.Value("status"))
	}
	assertUnitNeedsTag(t, got, "sent-back")
	info, err := st.ReviewInfo(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	assertLastRoundOutcome(t, info, ReviewKindAcceptance, "sent-back")
}
