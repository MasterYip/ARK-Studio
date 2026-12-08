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
