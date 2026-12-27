// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"testing"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/store"
)

func TestStaleShadowRecordClearedAndFilteredAcrossStages(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	p, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil {
		t.Fatal(err)
	}
	who := store.Who{}
	u, err := p.Store.CreateUnit(ctx, pyjson.NewObject(
		"type", "task",
		"title", "two-stage task",
		"status", "open",
	), "owner", who)
	if err != nil {
		t.Fatal(err)
	}
	uid := pyjson.Str(u.Value("uid"))
	// Move into plan approval.
	u, err = p.Store.UpdateUnit(ctx, uid, pyjson.NewObject(
		"status", "review",
		"review_kind", "approval",
		"review_note", "plan review",
	), "owner", who)
	if err != nil {
		t.Fatal(err)
	}
	// Seed a Stage 1 (approval) shadow redline record + an executed audit record.
	shadowRec := autoapprove.Record{
		ID:         "aa_shadow_approval",
		OwnerUser:  "owner",
		TargetRef:  uid,
		TargetKind: "unit",
		UnitType:   "task",
		ReviewKind: "approval",
		Status:     autoapprove.StatusShadow,
		Decision:   autoapprove.DecisionEscalateHuman,
		Rationale:  "hard redline",
	}
	execRec := autoapprove.Record{
		ID:         "aa_exec_audit",
		OwnerUser:  "owner",
		TargetRef:  uid,
		TargetKind: "unit",
		UnitType:   "task",
		ReviewKind: "approval",
		Status:     autoapprove.StatusExecuted,
		Decision:   autoapprove.DecisionAutoAct,
	}
	if _, err := app.AutoApprove.store.Mutate(p.Path, func(st *autoapprove.State) error {
		st.Records = append([]autoapprove.Record{shadowRec, execRec}, st.Records...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// While still in approval, shadow record matches live target.
	if !app.shadowRecordMatchesLiveTarget(ctx, p, shadowRec) {
		t.Fatalf("expected approval shadow to match live approval stage")
	}
	// Advance unit to acceptance stage: shadow must no longer match live target!
	u, err = p.Store.UpdateUnit(ctx, uid, pyjson.NewObject(
		"status", "review",
		"review_kind", "acceptance",
		"review_note", "delivery review",
	), "owner", who)
	if err != nil {
		t.Fatal(err)
	}
	if app.shadowRecordMatchesLiveTarget(ctx, p, shadowRec) {
		t.Fatalf("stale approval shadow must not match live acceptance stage")
	}
	// Calling onUnitNeedsReview clears stale approval shadow while preserving executed audit record.
	app.onUnitNeedsReview(p, u, "owner")
	st, err := app.AutoApprove.store.Load(p.Path)
	if err != nil {
		t.Fatal(err)
	}
	var gotShadow, gotExec bool
	for _, r := range st.Records {
		if r.ID == shadowRec.ID {
			gotShadow = true
		}
		if r.ID == execRec.ID && r.Status == autoapprove.StatusExecuted {
			gotExec = true
		}
	}
	if gotShadow {
		t.Fatalf("expected stale approval shadow to be cleared on acceptance transition")
	}
	if !gotExec {
		t.Fatalf("expected executed audit record to be preserved")
	}
	// Leaving review also clears active pending_cooldown safely (status -> cancelled).
	coolRec := autoapprove.Record{
		ID:         "aa_cool_acc",
		OwnerUser:  "owner",
		TargetRef:  uid,
		TargetKind: "unit",
		UnitType:   "task",
		ReviewKind: "acceptance",
		Status:     autoapprove.StatusPendingCooldown,
		Decision:   autoapprove.DecisionAutoAct,
	}
	if _, err := app.AutoApprove.store.UpsertRecord(p.Path, coolRec); err != nil {
		t.Fatal(err)
	}
	app.clearStaleAutoApprovalForTarget(p, uid, "")
	got, err := app.AutoApprove.store.GetRecord(p.Path, coolRec.ID)
	if err != nil || got.Status != autoapprove.StatusCancelled {
		t.Fatalf("expected pending_cooldown to be cancelled, got status=%q err=%v", got.Status, err)
	}
}
