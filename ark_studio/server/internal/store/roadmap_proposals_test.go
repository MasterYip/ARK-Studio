// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
)

func proposalTestDoc(goal, laneID, pointID, source string) *pyjson.Object {
	return pyjson.NewObject("goal", goal,
		"lanes", []any{pyjson.NewObject("id", laneID, "name", "Core", "question", "What next?", "now", "Now", "next", "Next")},
		"points", []any{pyjson.NewObject("id", pointID, "lane", laneID, "branch", int64(0), "date", "2026-12-19",
			"kind", "ok", "label", "Milestone", "note", "note", "sources", []any{source}, "from", []any{})})
}

func stageTestProposal(t *testing.T, st *Store, in RoadmapProposalStage) *RoadmapProposalStageResult {
	t.Helper()
	if in.UnitTitle == "" {
		in.UnitTitle = "Roadmap proposal test"
	}
	if in.UnitBody == "" {
		in.UnitBody = "## 改动摘要 {#changes}\n\nProposed change.\n"
	}
	if in.UnitNote == "" {
		in.UnitNote = "看 [改动摘要](#changes)：这是一条尚未写入的路线图修改建议，请在「地图 › 路线图」页确认。"
	}
	if in.Actor == "" {
		in.Actor = "agent:bot"
	}
	if in.Summary == "" {
		in.Summary = "建议更新路线图"
	}
	res, err := st.StageRoadmapProposal(context.Background(), in)
	if err != nil {
		t.Fatalf("stage proposal: %v", err)
	}
	return res
}

func TestRoadmapProposalStageDedupAndApply(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed", "tags", []any{"branch:x"}), "human:ui")
	doc1 := proposalTestDoc("Goal v1", "core", "p1", src)
	res := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_aaaaaaaaaaaa", SourceKind: RoadmapSourceAgent, SourceID: "session-1", SourceName: "agent session",
		Scope: "", BaseRevision: 0, Doc: doc1,
	})
	if !res.Created || res.Proposal.ID != "sr_aaaaaaaaaaaa" || !strings.HasPrefix(res.Proposal.ReviewUnit, "F-") {
		t.Fatalf("stage result: %+v", res.Proposal)
	}
	mapNow, err := st.ScopedRoadmap(ctx, "")
	if err != nil || mapNow.Value("revision") != int64(0) || mapNow.Value("roadmap") != nil {
		t.Fatalf("staging must not write live roadmap: %v %v", err, mapNow)
	}
	unit, err := st.GetUnit(ctx, res.Proposal.ReviewUnit)
	if err != nil || !strings.EqualFold(pyjson.Str(unit.Value("status")), "review") {
		t.Fatalf("review unit: %v %v", err, unit)
	}
	meta, _ := unit.Value("meta").(*pyjson.Object)
	rm, _ := meta.Value("roadmap_proposal").(*pyjson.Object)
	if rm == nil || pyjson.Str(rm.Value("run")) != "sr_aaaaaaaaaaaa" || pyjson.Str(rm.Value("scope")) != "" ||
		pyjson.Str(rm.Value("source_kind")) != RoadmapSourceAgent || rm.Value("base_revision") != int64(0) {
		t.Fatalf("unit meta: %v", unit)
	}
	foundTag := false
	switch tags := unit.Value("tags").(type) {
	case []any:
		for _, raw := range tags {
			if raw == AutoApproveNeverTag {
				foundTag = true
			}
		}
	case []string:
		for _, raw := range tags {
			if raw == AutoApproveNeverTag {
				foundTag = true
			}
		}
	}
	if !foundTag {
		t.Fatalf("proposal unit tags missing %s: %v", AutoApproveNeverTag, unit.Value("tags"))
	}
	// Same source + scope updates in place (same id/review unit).
	doc2 := proposalTestDoc("Goal v2", "core", "p1", src)
	res2 := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceAgent, SourceID: "session-1", SourceName: "agent session",
		Scope: "", BaseRevision: 0, Doc: doc2,
	})
	if res2.Created || res2.Proposal.ID != res.Proposal.ID || res2.Proposal.ReviewUnit != res.Proposal.ReviewUnit {
		t.Fatalf("dedup should update in place: %+v", res2.Proposal)
	}
	stored, ok, err := st.GetRoadmapProposal(ctx, res.Proposal.ID)
	if err != nil || !ok || pyjson.Str(stored.Doc.Value("goal")) != "Goal v2" {
		t.Fatalf("stored proposal after dedup: %v %v", err, stored)
	}
	// Different scope and different source stay independent.
	resLine := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceAgent, SourceID: "session-1", SourceName: "agent session",
		Scope: "line:x", BaseRevision: 0, Doc: proposalTestDoc("Line goal", "core", "l1", src),
	})
	if resLine.Proposal.ID == res.Proposal.ID || resLine.Proposal.Scope != "line:branch:x" || resLine.Proposal.ReviewUnit == res.Proposal.ReviewUnit {
		t.Fatalf("different scope proposal: %+v", resLine.Proposal)
	}
	resOther := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceAgent, SourceID: "session-2", SourceName: "other session",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Other goal", "core", "o1", src),
	})
	if resOther.Proposal.ID == res.Proposal.ID || resOther.Proposal.ReviewUnit == res.Proposal.ReviewUnit {
		t.Fatalf("different source proposal: %+v", resOther.Proposal)
	}
	// Apply writes revision 1, marks applied and closes the review unit.
	applied, err := st.ApplyRoadmapProposal(ctx, res.Proposal.ID, "human:ui", Who{})
	if err != nil || applied.Revision != 1 || applied.Scope != "" || applied.AlreadyApplied {
		t.Fatalf("apply: %v %+v", err, applied)
	}
	live, _ := st.ScopedRoadmap(ctx, "")
	if live.Value("revision") != int64(1) || pyjson.Str(live.Value("roadmap").(*pyjson.Object).Value("goal")) != "Goal v2" {
		t.Fatalf("live roadmap after apply: %v", live)
	}
	unitAfter, _ := st.GetUnit(ctx, res.Proposal.ReviewUnit)
	if !strings.EqualFold(pyjson.Str(unitAfter.Value("status")), "done") {
		t.Fatalf("review unit after apply: %v", unitAfter.Value("status"))
	}
	again, err := st.ApplyRoadmapProposal(ctx, res.Proposal.ID, "human:ui", Who{})
	if err != nil || !again.AlreadyApplied || again.Revision != 1 {
		t.Fatalf("idempotent apply: %v %+v", err, again)
	}
	// Stale staged base now fails.
	if _, err := st.StageRoadmapProposal(ctx, RoadmapProposalStage{
		SourceKind: RoadmapSourceAgent, SourceID: "session-1", Scope: "", BaseRevision: 0,
		Doc: proposalTestDoc("Stale", "core", "s1", src), UnitTitle: "x",
	}); !errors.Is(err, ErrRoadmapStale) {
		t.Fatalf("stale stage error = %v", err)
	}
}

func TestRoadmapProposalUnitGuardAndReject(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed"), "human:ui")
	res := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceAgent, SourceID: "s-guard", Scope: "", BaseRevision: 0,
		Doc: proposalTestDoc("Guard goal", "core", "p1", src),
	})
	uid := res.Proposal.ReviewUnit
	if _, err := st.UpdateUnit(ctx, uid, pyjson.NewObject("status", "done"), "human:ui", Who{}); err == nil {
		t.Fatal("generic done on unapplied roadmap proposal must be refused")
	} else {
		var rpe *RoadmapProposalError
		if !errors.As(err, &rpe) || rpe.Status != 409 || rpe.Code != RoadmapUseAcceptCardCode {
			t.Fatalf("done guard error = %v", err)
		}
	}
	if _, err := st.UpdateUnit(ctx, uid, pyjson.NewObject("meta", pyjson.NewObject("roadmap_proposal", pyjson.NewObject("run", "x"))), "human:ui", Who{}); err == nil {
		t.Fatal("meta tampering on roadmap proposal must be refused")
	}
	// Send back is allowed and marks the proposal rejected.
	if _, err := st.UpdateUnit(ctx, uid, pyjson.NewObject("status", "active"), "human:ui", Who{}); err != nil {
		t.Fatalf("send back: %v", err)
	}
	prop, ok, _ := st.GetRoadmapProposal(ctx, res.Proposal.ID)
	if !ok || prop.Status != RoadmapStatusRejected {
		t.Fatalf("proposal after send back: %v", prop)
	}
	if _, err := st.ApplyRoadmapProposal(ctx, res.Proposal.ID, "human:ui", Who{}); !errors.Is(err, ErrRoadmapProposalSupersededOrRejected) {
		t.Fatalf("apply rejected proposal error = %v", err)
	}
	// Archive also marks a pending proposal rejected.
	res2 := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceAgent, SourceID: "s-archive", Scope: "", BaseRevision: 0,
		Doc: proposalTestDoc("Archive goal", "core", "p1", src),
	})
	if _, err := st.ArchiveUnit(ctx, res2.Proposal.ReviewUnit, "human:ui"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if p2, _, _ := st.GetRoadmapProposal(ctx, res2.Proposal.ID); p2 == nil || p2.Status != RoadmapStatusRejected {
		t.Fatalf("proposal after archive: %v", p2)
	}
}

func TestRoadmapProposalMultiScopeAtomicAndStaleRollback(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed", "tags", []any{"branch:x"}), "human:ui")
	if _, err := st.SaveRoadmap(ctx, proposalTestDoc("Live project", "core", "p0", src), 0, "human:ui"); err != nil {
		t.Fatal(err)
	}
	res := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_schedulescope", SourceKind: RoadmapSourceSchedule, SourceID: "st_task", SourceName: "Maintain roadmap",
		Scope: "", BaseRevision: 1,
		Scopes: []RoadmapProposalScope{
			{Scope: "", BaseRevision: 1, Doc: proposalTestDoc("Project v2", "core", "p1", src)},
			{Scope: "line:x", BaseRevision: 0, Doc: proposalTestDoc("Line v1", "core", "l1", src)},
		},
	})
	if res.Proposal.Scope != "" || len(res.Proposal.Scopes) != 2 || res.Proposal.Scopes[1].Scope != "line:branch:x" {
		t.Fatalf("multi-scope proposal: %+v", res.Proposal)
	}
	// The line changes before acceptance: applying the whole proposal rolls
	// back the project scope write too.
	if _, err := st.SaveScopedRoadmap(ctx, "line:x", proposalTestDoc("Live line", "core", "l0", src), 0, "human:ui"); err != nil {
		t.Fatalf("seed line roadmap: %v", err)
	}
	if _, err := st.ApplyRoadmapProposal(ctx, res.Proposal.ID, "human:ui", Who{}); !errors.Is(err, ErrRoadmapStale) {
		t.Fatalf("multi-scope stale apply error = %v", err)
	}
	live, _ := st.ScopedRoadmap(ctx, "")
	if live.Value("revision") != int64(1) || pyjson.Str(live.Value("roadmap").(*pyjson.Object).Value("goal")) != "Live project" {
		t.Fatalf("stale multi-scope apply wrote project scope: %v", live)
	}
	if p, _, _ := st.GetRoadmapProposal(ctx, res.Proposal.ID); p == nil || p.Status != RoadmapStatusPending {
		t.Fatalf("stale apply changed proposal status: %v", p)
	}
	// Fix the line base: same schedule source+scope updates in place and applies both.
	res2 := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceSchedule, SourceID: "st_task", SourceName: "Maintain roadmap",
		Scope: "", BaseRevision: 1,
		Scopes: []RoadmapProposalScope{
			{Scope: "", BaseRevision: 1, Doc: proposalTestDoc("Project v2", "core", "p1", src)},
			{Scope: "line:x", BaseRevision: 2, Doc: proposalTestDoc("Line v1", "core", "l1", src)},
		},
	})
	if res2.Proposal.ID != res.Proposal.ID || res2.Proposal.ReviewUnit != res.Proposal.ReviewUnit {
		t.Fatalf("schedule dedup did not reuse pending card: %+v", res2.Proposal)
	}
	applied, err := st.ApplyRoadmapProposal(ctx, res.Proposal.ID, "human:ui", Who{})
	if err != nil || applied.AppliedRevision == 0 {
		t.Fatalf("multi-scope apply: %v %+v", err, applied)
	}
	if p, _ := st.ScopedRoadmap(ctx, ""); p.Value("roadmap") == nil || pyjson.Str(p.Value("roadmap").(*pyjson.Object).Value("goal")) != "Project v2" {
		t.Fatalf("project scope not applied: %v", p)
	}
	if l, _ := st.ScopedRoadmap(ctx, "line:x"); l.Value("own") != true || l.Value("roadmap") == nil || pyjson.Str(l.Value("roadmap").(*pyjson.Object).Value("goal")) != "Line v1" {
		t.Fatalf("line scope not applied: %v", l)
	}
}

func TestRoadmapProposalBackfillIdempotent(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed"), "human:ui")
	uid := mkUnit(t, st, pyjson.NewObject("type", "artifact", "title", "Legacy card", "status", "review",
		"meta", pyjson.NewObject("roadmap_proposal", pyjson.NewObject("run", "sr_legacy000001", "task", "st_1",
			"scope", "", "base_revision", int64(0)))), "assistant:schedule:st_1")
	item := &RoadmapProposal{
		ID: "sr_legacy000001", SourceKind: RoadmapSourceSchedule, SourceID: "st_1", SourceName: "Legacy task",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Legacy goal", "core", "p1", src),
		Summary: "legacy summary", ReviewUnit: uid, CreatedAt: "2026-12-19T00:00:00Z",
	}
	if err := st.BackfillRoadmapProposals(ctx, []*RoadmapProposal{item}); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if err := st.BackfillRoadmapProposals(ctx, []*RoadmapProposal{item}); err != nil {
		t.Fatalf("backfill idempotent: %v", err)
	}
	rows, err := st.ListPendingRoadmapProposals(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != item.ID || rows[0].ReviewUnit != uid {
		t.Fatalf("pending after backfill: %v %+v", err, rows)
	}
	// A newer pending row on the same schedule key makes an old legacy row superseded.
	stored := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceSchedule, SourceID: "st_1", SourceName: "Legacy task", Scope: "", BaseRevision: 0,
		Doc: proposalTestDoc("Newer goal", "core", "p1", src),
	})
	item2 := &RoadmapProposal{
		ID: "sr_legacy000002", SourceKind: RoadmapSourceSchedule, SourceID: "st_1", SourceName: "Legacy task",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Older goal", "core", "p1", src),
		ReviewUnit: uid, CreatedAt: "2026-12-18T00:00:00Z",
	}
	if err := st.BackfillRoadmapProposals(ctx, []*RoadmapProposal{item2}); err != nil {
		t.Fatal(err)
	}
	old, ok, _ := st.GetRoadmapProposal(ctx, item2.ID)
	if !ok || old.Status != RoadmapStatusSuperseded {
		t.Fatalf("conflicting legacy row status = %v", old)
	}
	if p, _, _ := st.GetRoadmapProposal(ctx, stored.Proposal.ID); p == nil || p.Status != RoadmapStatusPending {
		t.Fatalf("newer pending row changed: %v", p)
	}
}

func TestRoadmapProposalBackfillNoOpKeepsRevision(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed"), "human:ui")
	uid := mkUnit(t, st, pyjson.NewObject("type", "artifact", "title", "Legacy card", "status", "review",
		"meta", pyjson.NewObject("roadmap_proposal", pyjson.NewObject("run", "sr_nooprev0001", "task", "st_1",
			"scope", "", "base_revision", int64(0)))), "assistant:schedule:st_1")
	item := &RoadmapProposal{
		ID: "sr_nooprev0001", SourceKind: RoadmapSourceSchedule, SourceID: "st_1", SourceName: "Legacy task",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Legacy goal", "core", "p1", src),
		Summary: "legacy summary", ReviewUnit: uid, CreatedAt: "2026-12-19T00:00:00Z",
	}
	if err := st.BackfillRoadmapProposals(ctx, []*RoadmapProposal{item}); err != nil {
		t.Fatalf("first backfill: %v", err)
	}
	revBefore, err := st.Revision(ctx)
	if err != nil {
		t.Fatalf("revision before: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := st.BackfillRoadmapProposals(ctx, []*RoadmapProposal{item}); err != nil {
			t.Fatalf("repeat backfill #%d: %v", i, err)
		}
		revAfter, err := st.Revision(ctx)
		if err != nil {
			t.Fatalf("revision after #%d: %v", i, err)
		}
		if revAfter != revBefore {
			t.Fatalf("no-op backfill #%d changed store revision: %q -> %q", i, revBefore, revAfter)
		}
	}
	// Invalid/nil items also must not trigger a write or bump Revision.
	if err := st.BackfillRoadmapProposals(ctx, []*RoadmapProposal{nil, {ID: "bad", SourceKind: RoadmapSourceSchedule}}); err != nil {
		t.Fatalf("invalid backfill: %v", err)
	}
	if revAfter, err := st.Revision(ctx); err != nil || revAfter != revBefore {
		t.Fatalf("invalid backfill changed revision: %v %q -> %q", err, revBefore, revAfter)
	}
}

func TestRoadmapProposalApplySupersedesCompetingSameScope(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed", "tags", []any{"branch:alpha"}), "human:ui")

	// Proposal A (schedule) and Proposal B (agent session) both target project scope "".
	// Proposal D (multi-scope schedule) targets both "" and "line:alpha".
	// Proposal C (agent session) targets only a different scope "line:alpha".
	propA := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_accept000001", SourceKind: RoadmapSourceSchedule, SourceID: "st_sched", SourceName: "Weekly roadmap",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Accepted goal", "core", "p1", src),
	})
	propB := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_agent0000002", SourceKind: RoadmapSourceAgent, SourceID: "s_20261221agent", SourceName: "Agent session",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Agent goal", "core", "p2", src),
	})
	propC := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_line00000003", SourceKind: RoadmapSourceAgent, SourceID: "s_20261221line", SourceName: "Line agent",
		Scope: "line:alpha", BaseRevision: 0, Doc: proposalTestDoc("Line goal", "core", "l1", src),
	})
	propD := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_multi0000004", SourceKind: RoadmapSourceSchedule, SourceID: "st_multi", SourceName: "Multi-scope task",
		Scope: "", BaseRevision: 0,
		Scopes: []RoadmapProposalScope{
			{Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Multi project", "core", "m1", src)},
			{Scope: "line:alpha", BaseRevision: 0, Doc: proposalTestDoc("Multi line", "core", "m2", src)},
		},
	})

	applied, err := st.ApplyRoadmapProposal(ctx, propA.Proposal.ID, "human:ui", Who{})
	if err != nil || applied.Revision != 1 || applied.Scope != "" {
		t.Fatalf("apply A: %v %+v", err, applied)
	}
	if len(applied.SupersededIDs) != 2 || len(applied.SupersededUnits) != 2 {
		t.Fatalf("expected 2 superseded proposals/units, got ids=%v units=%v", applied.SupersededIDs, applied.SupersededUnits)
	}

	// A is applied and its review unit is done.
	gotA, ok, _ := st.GetRoadmapProposal(ctx, propA.Proposal.ID)
	if !ok || gotA.Status != RoadmapStatusApplied {
		t.Fatalf("proposal A status = %v", gotA)
	}
	if uA, _ := st.GetUnit(ctx, propA.Proposal.ReviewUnit); !strings.EqualFold(pyjson.Str(uA.Value("status")), "done") {
		t.Fatalf("unit A status = %v, want done", uA.Value("status"))
	}

	// B and D are auto-superseded and their review units retired from "review".
	for _, item := range []*RoadmapProposalStageResult{propB, propD} {
		got, ok, _ := st.GetRoadmapProposal(ctx, item.Proposal.ID)
		if !ok || got.Status != RoadmapStatusSuperseded {
			t.Fatalf("competing proposal %s status = %v, want superseded", item.Proposal.ID, got)
		}
		u, err := st.GetUnit(ctx, item.Proposal.ReviewUnit)
		if err != nil || strings.EqualFold(pyjson.Str(u.Value("status")), "review") {
			t.Fatalf("competing review unit %s should be retired from review: err=%v status=%v",
				item.Proposal.ReviewUnit, err, u.Value("status"))
		}
		if !strings.EqualFold(pyjson.Str(u.Value("status")), "archived") {
			t.Fatalf("competing review unit %s status = %v, want archived", item.Proposal.ReviewUnit, u.Value("status"))
		}
		if _, err := st.ApplyRoadmapProposal(ctx, item.Proposal.ID, "human:ui", Who{}); !errors.Is(err, ErrRoadmapProposalSupersededOrRejected) {
			t.Fatalf("applying superseded %s error = %v", item.Proposal.ID, err)
		}
	}

	// Only C (different scope line:branch:alpha) remains pending and untouched.
	pending, err := st.ListPendingRoadmapProposals(ctx)
	if err != nil || len(pending) != 1 || pending[0].ID != propC.Proposal.ID {
		t.Fatalf("pending after apply A = %v (err=%v), want only %s", pending, err, propC.Proposal.ID)
	}
	uC, err := st.GetUnit(ctx, propC.Proposal.ReviewUnit)
	if err != nil || !strings.EqualFold(pyjson.Str(uC.Value("status")), "review") {
		t.Fatalf("other-scope review unit C changed: err=%v status=%v", err, uC.Value("status"))
	}
}

// T-0987: in-place roadmap proposal update advances the open review round's
// opened_at (so NeedsCards since advances and seen.Opened becomes false) and
// populates assignee when empty without clobbering an existing assignee.
func TestRoadmapProposalInPlaceUpdateRefreshesRoundAndAssignee(t *testing.T) {
	ctx := context.Background()
	st := reviewStore(t)
	src := mkUnit(t, st, pyjson.NewObject("type", "experiment", "title", "Seed"), "human:ui")

	t1 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	clock.SetReplay(&t1)
	t.Cleanup(func() { clock.SetReplay(nil) })

	readNeeds := func() []NeedsCard {
		t.Helper()
		var cards []NeedsCard
		if err := st.read(ctx, func(q sqlitedb.Querier) error {
			var rerr error
			cards, rerr = NeedsCards(ctx, q)
			return rerr
		}); err != nil {
			t.Fatalf("read needs cards: %v", err)
		}
		return cards
	}

	res1 := stageTestProposal(t, st, RoadmapProposalStage{
		ID: "sr_t0987round01", SourceKind: RoadmapSourceSchedule, SourceID: "st_rm", SourceName: "Roadmap",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Goal v1", "core", "p1", src),
	})
	uid := res1.Proposal.ReviewUnit
	cards1 := readNeeds()
	var mark1 NeedsMark
	for _, c := range cards1 {
		if c.Ref == uid && len(c.Items) > 0 {
			mark1 = c.Items[0]
		}
	}
	if mark1.Key != "u:"+uid || mark1.Since == "" || mark1.Assignee != "" {
		t.Fatalf("mark1 = %+v", mark1)
	}
	seen := NeedsSeen{Items: map[string]string{OpenedPrefix + mark1.Key: mark1.Since}}
	if !seen.Opened(mark1) {
		t.Fatalf("mark1 should be opened after marking seen: %+v", mark1)
	}

	// Advance clock and restage in place with an assignee -> round opened_at advances and assignee backfills.
	t2 := t1.Add(3 * time.Minute)
	clock.SetReplay(&t2)
	res2 := stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceSchedule, SourceID: "st_rm", SourceName: "Roadmap",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Goal v2", "core", "p1", src),
		Assignee: "owner",
	})
	if res2.Created || res2.Proposal.ID != res1.Proposal.ID || res2.Proposal.ReviewUnit != uid {
		t.Fatalf("expected in-place update: %+v", res2.Proposal)
	}
	cards2 := readNeeds()
	var mark2 NeedsMark
	for _, c := range cards2 {
		if c.Ref == uid && len(c.Items) > 0 {
			mark2 = c.Items[0]
		}
	}
	if mark2.Since <= mark1.Since {
		t.Fatalf("expected since to advance on in-place update: before=%q after=%q", mark1.Since, mark2.Since)
	}
	if seen.Opened(mark2) {
		t.Fatalf("refreshed roadmap proposal must no longer be considered opened: mark2=%+v seen=%+v", mark2, seen)
	}
	if mark2.Assignee != "owner" {
		t.Fatalf("expected empty assignee to backfill to owner, got %q", mark2.Assignee)
	}

	// Subsequent update with a different assignee preserves existing non-empty assignee.
	t3 := t2.Add(2 * time.Minute)
	clock.SetReplay(&t3)
	stageTestProposal(t, st, RoadmapProposalStage{
		SourceKind: RoadmapSourceSchedule, SourceID: "st_rm", SourceName: "Roadmap",
		Scope: "", BaseRevision: 0, Doc: proposalTestDoc("Goal v3", "core", "p1", src),
		Assignee: "other",
	})
	u3, err := st.GetUnit(ctx, uid)
	if err != nil || pyjson.Str(u3.Value("assignee")) != "owner" {
		t.Fatalf("existing assignee should be preserved, got %v (err=%v)", u3.Value("assignee"), err)
	}
}
